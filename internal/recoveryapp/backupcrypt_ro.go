package recoveryapp

import (
	"bufio"
	"bytes"
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/hkdf"
	"crypto/sha256"
	"encoding/base64"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"

	"github.com/djshellshoxxx/circula/internal/passwordwork"
	"golang.org/x/crypto/argon2"
)

// Encrypted backup container parameters matching cmd/circula/backupcrypt.go.
const (
	backupMagic     = "CIRCBK1"
	saltLen         = 16
	noncePrefixLen  = 8
	backupHeaderLen = len(backupMagic) + 1 + 4 + saltLen + noncePrefixLen
	gcmTagLen       = 16
	defaultChunk    = 64 << 10
	maxChunk        = 16 << 20

	kdfHKDF   byte = 1
	kdfArgon2 byte = 2
)

var (
	// ErrBackupNotEncrypted indicates the file lacks the CIRCBK1 magic header.
	ErrBackupNotEncrypted = errors.New("recoveryapp: file is not an encrypted CIRCBK1 backup")
	// ErrBackupWrongKey indicates decryption failed due to wrong key or altered ciphertext.
	ErrBackupWrongKey = errors.New("recoveryapp: backup decryption failed (wrong key or altered ciphertext)")
	// ErrBackupTruncated indicates a truncated CIRCBK1 container.
	ErrBackupTruncated = errors.New("recoveryapp: encrypted backup is truncated")
	// ErrBackupTrailing indicates trailing bytes after the final authenticated chunk.
	ErrBackupTrailing = errors.New("recoveryapp: encrypted backup has trailing data after final chunk")
)

// IsEncryptedBackup reports whether path begins with the CIRCBK1 container header.
func IsEncryptedBackup(path string) bool {
	fi, err := os.Lstat(path)
	if err != nil || !fi.Mode().IsRegular() {
		return false
	}
	f, err := os.Open(path)
	if err != nil {
		return false
	}
	defer func() { _ = f.Close() }()
	buf := make([]byte, len(backupMagic))
	_, err = io.ReadFull(f, buf)
	return err == nil && string(buf) == backupMagic
}

func parseBackupSecret(secret []byte) (kind byte, ikm []byte) {
	s := strings.TrimSpace(string(secret))
	for _, enc := range []*base64.Encoding{base64.StdEncoding, base64.RawStdEncoding, base64.URLEncoding, base64.RawURLEncoding} {
		if b, err := enc.DecodeString(s); err == nil && len(b) == 32 {
			return kdfHKDF, b
		}
	}
	return kdfArgon2, []byte(s)
}

func deriveBackupKey(ctx context.Context, secret []byte, kdf byte, salt []byte) ([]byte, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	kind, ikm := parseBackupSecret(secret)
	defer clear(ikm)
	if len(ikm) == 0 || kind != kdf {
		return nil, ErrBackupWrongKey
	}
	switch kdf {
	case kdfHKDF:
		return hkdf.Key(sha256.New, ikm, salt, "circula backup encryption v1", 32)
	case kdfArgon2:
		work, err := passwordwork.Process().Acquire(ctx)
		if err != nil {
			return nil, err
		}
		defer work.Release()
		return work.Run(ctx, func() []byte {
			return argon2.IDKey(ikm, salt, 3, 64<<10, 4, 32)
		})
	default:
		return nil, fmt.Errorf("recoveryapp: unknown backup KDF %d", kdf)
	}
}

func chunkNonce(prefix []byte, idx uint32) []byte {
	n := make([]byte, 12)
	copy(n, prefix)
	binary.BigEndian.PutUint32(n[noncePrefixLen:], idx)
	return n
}

func chunkAAD(header []byte, idx uint32, final bool) []byte {
	aad := make([]byte, 0, len(header)+9)
	aad = append(aad, header...)
	aad = binary.BigEndian.AppendUint64(aad, uint64(idx))
	if final {
		return append(aad, 1)
	}
	return append(aad, 0)
}

// DecryptCIRCBK1File decrypts a CIRCBK1 encrypted backup container from src
// into a newly created 0600 file dst, returning the plaintext SHA-256 hex digest.
// On any error dst is zeroed and removed.
func DecryptCIRCBK1File(ctx context.Context, src, dst string, secret []byte) (string, int64, error) {
	in, err := os.Open(src)
	if err != nil {
		return "", 0, err
	}
	defer func() { _ = in.Close() }()
	br := bufio.NewReaderSize(in, 2*defaultChunk)
	header := make([]byte, backupHeaderLen)
	if _, err := io.ReadFull(br, header); err != nil {
		if errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF) {
			if bytes.HasPrefix(header, []byte(backupMagic)) {
				return "", 0, ErrBackupTruncated
			}
			return "", 0, ErrBackupNotEncrypted
		}
		return "", 0, err
	}
	if !bytes.HasPrefix(header, []byte(backupMagic)) {
		return "", 0, ErrBackupNotEncrypted
	}
	chunkSize := int(binary.BigEndian.Uint32(header[len(backupMagic)+1:]))
	if chunkSize < 1 || chunkSize > maxChunk {
		return "", 0, errors.New("recoveryapp: encrypted backup header has invalid chunk size")
	}
	salt := header[len(backupMagic)+5 : len(backupMagic)+5+saltLen]
	prefix := header[len(backupMagic)+5+saltLen:]
	key, err := deriveBackupKey(ctx, secret, header[len(backupMagic)], salt)
	if err != nil {
		return "", 0, err
	}
	defer clear(key)
	blk, err := aes.NewCipher(key)
	if err != nil {
		return "", 0, err
	}
	aead, err := cipher.NewGCM(blk)
	if err != nil {
		return "", 0, err
	}

	out, err := os.OpenFile(dst, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if err != nil {
		return "", 0, err
	}
	ok := false
	defer func() {
		if !ok {
			_ = out.Close()
			secureZeroRemove(dst)
		}
	}()

	h := sha256.New()
	var total int64
	var idx uint32
	for {
		ct := make([]byte, chunkSize+gcmTagLen)
		n, rerr := io.ReadFull(br, ct)
		switch {
		case rerr == nil:
		case errors.Is(rerr, io.EOF) || errors.Is(rerr, io.ErrUnexpectedEOF):
			ct = ct[:n]
		default:
			return "", 0, rerr
		}
		_, peekErr := br.Peek(1)
		final := errors.Is(peekErr, io.EOF)
		if len(ct) < gcmTagLen {
			return "", 0, ErrBackupTruncated
		}
		nonce := chunkNonce(prefix, idx)
		pt, oerr := aead.Open(nil, nonce, ct, chunkAAD(header, idx, final))
		if oerr != nil {
			if _, oerr2 := aead.Open(nil, nonce, ct, chunkAAD(header, idx, !final)); oerr2 == nil {
				if final {
					return "", 0, ErrBackupTruncated
				}
				return "", 0, ErrBackupTrailing
			}
			return "", 0, ErrBackupWrongKey
		}
		if _, werr := out.Write(pt); werr != nil {
			return "", 0, werr
		}
		h.Write(pt)
		total += int64(len(pt))
		idx++
		if final {
			break
		}
	}
	if err := out.Sync(); err != nil {
		return "", 0, err
	}
	if err := out.Close(); err != nil {
		return "", 0, err
	}
	ok = true
	return hex.EncodeToString(h.Sum(nil)), total, nil
}
