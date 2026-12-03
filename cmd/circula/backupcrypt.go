package main

import (
	"bufio"
	"bytes"
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/hkdf"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"fmt"
	"hash"
	"io"
	"os"
	"strings"

	"github.com/djshellshoxxx/circula/internal/passwordwork"
	"golang.org/x/crypto/argon2"
)

// Encrypted backup container (OPS-019, SEC-028).
//
//	header  = magic "CIRCBK1" | kdf (1) | chunk size (4, BE) | salt (16) | nonce prefix (8)
//	chunk i = AES-256-GCM(key, nonce = prefix | i (4, BE), aad = header | i (8, BE) | final (1))
//
// Every chunk but the last carries exactly chunkSize plaintext bytes; the last
// carries 0..chunkSize and has final=1 in its AAD. Binding the header, the
// index and the final flag into each chunk's tag means a flipped bit, a
// reordered or dropped chunk, a truncation at a chunk boundary and appended
// data are all detected.
const (
	backupMagic     = "CIRCBK1"
	backupHeaderLen = len(backupMagic) + 1 + 4 + saltLen + noncePrefixLen
	saltLen         = 16
	noncePrefixLen  = 8
	gcmTagLen       = 16
	defaultChunk    = 64 << 10
	maxChunk        = 16 << 20

	kdfHKDF   byte = 1 // secret is a raw key (32 random bytes): HKDF-SHA256
	kdfArgon2 byte = 2 // secret is a passphrase: Argon2id

	// backupRawKeyPrefix marks a raw key printed by `circula keygen`. Only a
	// value with this prefix is a raw key; every other value is a passphrase
	// (SEC-028 M1: the kind is never guessed from the value's shape).
	backupRawKeyPrefix = "circula-backup-key-v1:"
)

// Errors reported to the operator by decryption.
var (
	errBackupNotEncrypted = errors.New("file is not an encrypted circula backup (missing CIRCBK1 header)")
	errBackupWrongKey     = errors.New("decryption failed: wrong backup-encryption-key, or the backup was altered")
	errBackupTruncated    = errors.New("encrypted backup is truncated (a final chunk is missing)")
	errBackupTrailing     = errors.New("encrypted backup has data after its final chunk (chunks appended or reordered)")

	// The header records which kind of secret wrote a file. A secret of the
	// other kind is refused before any key derivation runs.
	errBackupNeedsRawKey = fmt.Errorf("%w (this backup was written under a raw key from `circula keygen`; configure that key)", errBackupWrongKey)
	errBackupNeedsPhrase = fmt.Errorf("%w (this backup was written under a passphrase, or under a key from an older `circula keygen` without the %s prefix; configure that value unchanged)", errBackupWrongKey, backupRawKeyPrefix)
)

// errMalformedBackupKey is a value that carries the raw-key prefix but is not
// a key `circula keygen` printed. It is refused, never used as a passphrase.
var errMalformedBackupKey = errors.New("backup-encryption-key starts with " + backupRawKeyPrefix +
	" but is not followed by exactly 32 bytes in padded standard base64; generate a key with `circula keygen`")

// parseBackupSecret classifies the configured secret by its explicit form:
// a value with backupRawKeyPrefix is a raw key (its body must be strict padded
// base64 of 32 bytes), anything else is a passphrase. Surrounding whitespace
// is ignored.
func parseBackupSecret(secret []byte) (kind byte, ikm []byte, err error) {
	s := strings.TrimSpace(string(secret))
	if body, ok := strings.CutPrefix(s, backupRawKeyPrefix); ok {
		b, err := base64.StdEncoding.Strict().DecodeString(body)
		if err != nil || len(b) != 32 {
			return kdfHKDF, nil, errMalformedBackupKey
		}
		return kdfHKDF, b, nil
	}
	if s == "" {
		return kdfArgon2, nil, errBlankBackupSecret
	}
	return kdfArgon2, []byte(s), nil
}

// legacyRawKey decodes a raw key as releases before the explicit prefix
// printed and accepted it: 32 bytes in standard, unpadded, URL-safe or
// unpadded URL-safe base64. It is used only to open files whose header
// records HKDF (kdf 1), never to decide how a new backup is written.
func legacyRawKey(s string) ([]byte, bool) {
	for _, enc := range []*base64.Encoding{base64.StdEncoding, base64.RawStdEncoding, base64.URLEncoding, base64.RawURLEncoding} {
		if b, err := enc.DecodeString(s); err == nil && len(b) == 32 {
			return b, true
		}
	}
	return nil, false
}

// backupIKM returns the key material for a file whose header records kdf.
// The header, not the secret's shape, decides: kdf 1 takes a prefixed raw key
// or a legacy unprefixed one; kdf 2 takes any value without the prefix.
func backupIKM(secret []byte, kdf byte) ([]byte, error) {
	kind, ikm, err := parseBackupSecret(secret)
	if err != nil {
		return nil, err
	}
	switch kdf {
	case kdfHKDF:
		if kind == kdfHKDF {
			return ikm, nil
		}
		if b, ok := legacyRawKey(string(ikm)); ok {
			return b, nil
		}
		return nil, errBackupNeedsRawKey
	case kdfArgon2:
		if kind != kdfArgon2 {
			return nil, errBackupNeedsPhrase
		}
		return ikm, nil
	}
	return nil, fmt.Errorf("unknown key derivation %d", kdf)
}

// deriveBackupKey turns the configured secret and the per-file salt into the
// AES-256 key.
func deriveBackupKey(secret []byte, kdf byte, salt []byte) ([]byte, error) {
	return deriveBackupKeyContext(context.Background(), secret, kdf, salt)
}

// deriveBackupKeyContext shares authentication's process budget. Existing
// backup streaming APIs have no request context; their synchronous derivation
// retains its admission until it finishes and still refuses overload promptly.
func deriveBackupKeyContext(ctx context.Context, secret []byte, kdf byte, salt []byte) ([]byte, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	ikm, err := backupIKM(secret, kdf)
	if err != nil {
		return nil, err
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
	}
	return nil, fmt.Errorf("unknown key derivation %d", kdf)
}

// newBackupKey returns a fresh recommended key: the raw-key prefix and 32
// random bytes in padded standard base64.
func newBackupKey() (string, error) {
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return backupRawKeyPrefix + base64.StdEncoding.EncodeToString(b), nil
}

// looksLikeLegacyRawKey reports a value without the prefix that an older
// `circula keygen` could have printed. It only selects an operator hint;
// such a value is a passphrase for every new backup.
func looksLikeLegacyRawKey(secret []byte) bool {
	s := strings.TrimSpace(string(secret))
	if strings.HasPrefix(s, backupRawKeyPrefix) || (len(s) != 43 && len(s) != 44) {
		return false
	}
	_, ok := legacyRawKey(s)
	return ok
}

// canonicalBackupSecret normalises a secret for the "encryption key differs
// from backup-key" check (L3): surrounding whitespace and the raw-key prefix
// are dropped, and a value that decodes to 32 bytes in any base64 alphabet is
// compared as those bytes.
func canonicalBackupSecret(secret []byte) string {
	s := strings.TrimPrefix(strings.TrimSpace(string(secret)), backupRawKeyPrefix)
	if b, ok := legacyRawKey(s); ok {
		return "raw:" + hex.EncodeToString(b)
	}
	return "text:" + s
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

// encryptWriter streams plaintext into the encrypted container.
type encryptWriter struct {
	w      io.Writer
	aead   cipher.AEAD
	header []byte
	prefix []byte
	size   int
	buf    []byte
	idx    uint32
	closed bool
	err    error // first flush failure; sticky, so a chunk is never sealed twice under one nonce
}

// errBlankBackupSecret is returned when the configured secret is empty once
// surrounding whitespace is trimmed (a file of spaces passes the length check
// of the configuration). Deriving a key from the empty passphrase would give
// every attacker the key.
var errBlankBackupSecret = errors.New("backup-encryption-key is blank (only whitespace); configure a real key or passphrase")

// newEncryptWriter writes the header to w and returns the writer. chunk <= 0
// selects the default chunk size. The caller must Close it to emit the final chunk.
func newEncryptWriter(w io.Writer, secret []byte, chunk int) (io.WriteCloser, error) {
	if chunk <= 0 {
		chunk = defaultChunk
	}
	kdf, _, err := parseBackupSecret(secret)
	if err != nil {
		return nil, err
	}
	header := make([]byte, backupHeaderLen)
	copy(header, backupMagic)
	header[len(backupMagic)] = kdf
	binary.BigEndian.PutUint32(header[len(backupMagic)+1:], uint32(chunk))
	salt := header[len(backupMagic)+5 : len(backupMagic)+5+saltLen]
	prefix := header[len(backupMagic)+5+saltLen:]
	if _, err := rand.Read(salt); err != nil {
		return nil, err
	}
	if _, err := rand.Read(prefix); err != nil {
		return nil, err
	}
	key, err := deriveBackupKey(secret, kdf, salt)
	if err != nil {
		return nil, err
	}
	aead, err := newGCM(key)
	if err != nil {
		return nil, err
	}
	if _, err := w.Write(header); err != nil {
		return nil, err
	}
	return &encryptWriter{w: w, aead: aead, header: header, prefix: prefix, size: chunk, buf: make([]byte, 0, chunk)}, nil
}

func newGCM(key []byte) (cipher.AEAD, error) {
	blk, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	return cipher.NewGCM(blk)
}

// Write buffers p and flushes a full chunk only when more data arrives, so
// the last chunk (possibly a full one) is always held back for Close.
func (e *encryptWriter) Write(p []byte) (int, error) {
	if e.closed {
		return 0, errors.New("write to closed encrypt writer")
	}
	if e.err != nil {
		return 0, e.err
	}
	n := len(p)
	for len(p) > 0 {
		if len(e.buf) == e.size {
			if err := e.flush(false); err != nil {
				return n - len(p), err
			}
		}
		take := min(e.size-len(e.buf), len(p))
		e.buf = append(e.buf, p[:take]...)
		p = p[take:]
	}
	return n, nil
}

func (e *encryptWriter) flush(final bool) error {
	if e.err != nil {
		return e.err
	}
	if e.idx == ^uint32(0) {
		e.err = errors.New("backup too large for the chunk counter")
		return e.err
	}
	ct := e.aead.Seal(nil, chunkNonce(e.prefix, e.idx), e.buf, chunkAAD(e.header, e.idx, final))
	// A failed (possibly partial) write must not be retried: Close would seal
	// the same index again with a different AAD under the same nonce, which
	// leaks the GCM authentication key.
	if _, err := e.w.Write(ct); err != nil {
		e.err = err
		return err
	}
	e.idx++
	e.buf = e.buf[:0]
	return nil
}

// Close writes the final chunk. It does not close the underlying writer. A
// later Close reports the first failure again (nil after a clean Close).
func (e *encryptWriter) Close() error {
	if e.closed {
		return e.err
	}
	e.closed = true
	return e.flush(true)
}

// decryptReader streams plaintext out of the encrypted container.
type decryptReader struct {
	r      *bufio.Reader
	aead   cipher.AEAD
	header []byte
	prefix []byte
	size   int
	idx    uint32
	out    []byte
	done   bool
	err    error
}

// newDecryptReader reads and checks the header. It returns errBackupWrongKey
// when the secret is of the wrong kind for the file; a wrong secret of the
// right kind surfaces when the first chunk fails authentication.
func newDecryptReader(r io.Reader, secret []byte) (io.Reader, error) {
	br := bufio.NewReaderSize(r, 2*defaultChunk)
	header := make([]byte, backupHeaderLen)
	if _, err := io.ReadFull(br, header); err != nil {
		if errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF) {
			if bytes.HasPrefix(header, []byte(backupMagic)) {
				return nil, errBackupTruncated
			}
			return nil, errBackupNotEncrypted
		}
		return nil, err
	}
	if !bytes.HasPrefix(header, []byte(backupMagic)) {
		return nil, errBackupNotEncrypted
	}
	size := int(binary.BigEndian.Uint32(header[len(backupMagic)+1:]))
	if size < 1 || size > maxChunk {
		return nil, errors.New("encrypted backup header is corrupt (chunk size)")
	}
	salt := header[len(backupMagic)+5 : len(backupMagic)+5+saltLen]
	key, err := deriveBackupKey(secret, header[len(backupMagic)], salt)
	if err != nil {
		return nil, err
	}
	aead, err := newGCM(key)
	if err != nil {
		return nil, err
	}
	return &decryptReader{r: br, aead: aead, header: header, prefix: header[len(backupMagic)+5+saltLen:], size: size}, nil
}

func (d *decryptReader) Read(p []byte) (int, error) {
	for len(d.out) == 0 {
		if d.err != nil {
			return 0, d.err
		}
		if d.done {
			return 0, io.EOF
		}
		d.err = d.next()
	}
	n := copy(p, d.out)
	d.out = d.out[n:]
	return n, nil
}

// next authenticates and decrypts one chunk.
func (d *decryptReader) next() error {
	ct := make([]byte, d.size+gcmTagLen)
	n, err := io.ReadFull(d.r, ct)
	switch {
	case err == nil:
	case errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF):
		ct = ct[:n]
	default:
		return err
	}
	// A chunk is final when the file ends right after it.
	_, peekErr := d.r.Peek(1)
	final := errors.Is(peekErr, io.EOF)
	if len(ct) < gcmTagLen {
		return errBackupTruncated
	}
	nonce := chunkNonce(d.prefix, d.idx)
	pt, err := d.aead.Open(nil, nonce, ct, chunkAAD(d.header, d.idx, final))
	if err != nil {
		// Explain the failure: does the chunk verify with the other final flag?
		if _, err2 := d.aead.Open(nil, nonce, ct, chunkAAD(d.header, d.idx, !final)); err2 == nil {
			if final {
				return errBackupTruncated
			}
			return errBackupTrailing
		}
		return errBackupWrongKey
	}
	d.idx++
	d.out = pt
	d.done = final
	return nil
}

// encryptFile encrypts src into dst (created exclusively, 0600, synced) and
// returns the SHA-256 and size of the ciphertext.
func encryptFile(src, dst string, secret []byte) (sum string, size int64, err error) {
	in, err := os.Open(src)
	if err != nil {
		return "", 0, err
	}
	defer func() { _ = in.Close() }()
	out, err := os.OpenFile(dst, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if err != nil {
		return "", 0, err
	}
	defer func() {
		if err != nil {
			_ = out.Close()
			_ = os.Remove(dst)
		}
	}()
	h := sha256.New()
	cw := &countHash{w: out, h: h}
	ew, err := newEncryptWriter(cw, secret, 0)
	if err != nil {
		return "", 0, err
	}
	if _, err = io.Copy(ew, in); err != nil {
		return "", 0, err
	}
	if err = ew.Close(); err != nil {
		return "", 0, err
	}
	if err = out.Sync(); err != nil {
		return "", 0, err
	}
	if err = out.Close(); err != nil {
		return "", 0, err
	}
	return hex.EncodeToString(h.Sum(nil)), cw.n, nil
}

// countHash writes to w while hashing and counting the bytes.
type countHash struct {
	w io.Writer
	h hash.Hash
	n int64
}

func (c *countHash) Write(p []byte) (int, error) {
	n, err := c.w.Write(p)
	c.h.Write(p[:n])
	c.n += int64(n)
	return n, err
}

// decryptTo decrypts the container in src into w and returns the SHA-256 and
// size of the plaintext. Plaintext released to w before an error is reported
// must be discarded by the caller.
func decryptTo(src string, w io.Writer, secret []byte) (sum string, size int64, err error) {
	in, err := os.Open(src)
	if err != nil {
		return "", 0, err
	}
	defer func() { _ = in.Close() }()
	dr, err := newDecryptReader(in, secret)
	if err != nil {
		return "", 0, err
	}
	cw := &countHash{w: w, h: sha256.New()}
	if _, err := io.Copy(cw, dr); err != nil {
		return "", 0, err
	}
	return hex.EncodeToString(cw.h.Sum(nil)), cw.n, nil
}

// decryptFile decrypts src into dst (0600, synced). On any error dst is
// securely removed, so no partial plaintext is left behind.
func decryptFile(src, dst string, secret []byte) (sum string, size int64, err error) {
	out, err := os.OpenFile(dst, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if err != nil {
		return "", 0, err
	}
	defer func() {
		if err != nil {
			_ = out.Close()
			secureRemove(dst)
		}
	}()
	if sum, size, err = decryptTo(src, out, secret); err != nil {
		return "", 0, err
	}
	if err = out.Sync(); err != nil {
		return "", 0, err
	}
	if err = out.Close(); err != nil {
		return "", 0, err
	}
	return sum, size, nil
}

// isEncryptedBackup reports whether the file starts with the container magic.
func isEncryptedBackup(path string) bool {
	f, err := os.Open(path)
	if err != nil {
		return false
	}
	defer func() { _ = f.Close() }()
	b := make([]byte, len(backupMagic))
	_, err = io.ReadFull(f, b)
	return err == nil && string(b) == backupMagic
}

// secureRemove overwrites a file with zeros, syncs and deletes it. On
// copy-on-write or journaling file systems and SSDs an overwrite does not
// guarantee the old blocks are gone; the file is in a 0700 directory and the
// disk should be encrypted too (docs/ops/backup-restore.md).
func secureRemove(path string) {
	if fi, err := os.Lstat(path); err == nil && fi.Mode().IsRegular() && singleLink(fi) { // #nosec G703 -- operator-controlled backup/restore staging or owned work entries; Lstat does not follow symlinks.
		zeroFile(path, fi)
	}
	_ = os.Remove(path) // #nosec G703 -- removes the operator-controlled staging file or owned directory entry inspected above; Remove unlinks a final symlink itself.
}

// zeroFile overwrites path with want.Size() zero bytes, but only while path
// still names the file that was inspected (want). A name replaced by a
// symlink, FIFO or another file between inspection and open is left
// untouched, so cleanup never writes through a substituted name (AUD4-D02).
func zeroFile(path string, want os.FileInfo) {
	f, err := os.OpenFile(path, os.O_WRONLY|overwriteOpenFlags, 0) // #nosec G304 G703 -- path was inspected with Lstat by the caller; identity is re-checked on the open handle below.
	if err != nil {
		return
	}
	defer func() { _ = f.Close() }()
	got, err := f.Stat()
	if err != nil || !got.Mode().IsRegular() || !os.SameFile(want, got) || !singleLink(got) {
		return
	}
	zero := make([]byte, 64<<10)
	for left := want.Size(); left > 0; {
		n := int64(len(zero))
		if left < n {
			n = left
		}
		if _, err := f.Write(zero[:n]); err != nil {
			break
		}
		left -= n
	}
	_ = f.Sync()
}

// secureRemoveAll securely removes every file under dir and then dir itself.
func secureRemoveAll(dir string) {
	// ReadDir follows symlinks. A directory replaced by a symlink is only
	// unlinked, never descended into (AUD4-D02).
	if fi, err := os.Lstat(dir); err != nil || !fi.IsDir() { // #nosec G703 -- dir is private backup work or a ReadDir descendant; Lstat does not follow symlinks.
		_ = os.Remove(dir) // #nosec G703 -- unlinks the non-directory name itself; Remove does not follow a final symlink.
		return
	}
	ents, err := os.ReadDir(dir)
	if err == nil {
		for _, e := range ents {
			p := dir + string(os.PathSeparator) + e.Name()
			if e.IsDir() {
				secureRemoveAll(p)
			} else {
				secureRemove(p)
			}
		}
	}
	_ = os.Remove(dir) // #nosec G703 -- dir is private backup work or a descendant obtained from ReadDir; Remove only removes the emptied directory.
}
