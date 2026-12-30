package privacyapp

import (
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/ecdh"
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"time"

	"golang.org/x/crypto/hkdf"

	"github.com/djshellshoxxx/circula/internal/statecommit"
)

const (
	// EphemeralMsgDomainV1 domain-separates HKDF-SHA256 key derivation and AAD
	// binding for forward-secret ephemeral member messages.
	EphemeralMsgDomainV1 = "circula.ephemeral.msg.v1\x00"

	// MaxEphemeralMessageBytes caps plaintext payload size (64 KiB).
	MaxEphemeralMessageBytes = 64 * 1024

	ephemeralKeySize = 32
	gcmNonceSize     = 12
)

var (
	// ErrMessageExpired indicates decryption was attempted at or after ExpiresAtMs.
	ErrMessageExpired = errors.New("privacyapp: encrypted message has expired")

	// ErrAADVerificationFailed indicates the message metadata digest does not
	// match its bound context (network, sender, recipient, expires_at).
	ErrAADVerificationFailed = errors.New("privacyapp: encrypted message AAD verification failed")

	// ErrMessageDecryptionFailed indicates AES-256-GCM authentication failed
	// (wrong key, tampered ciphertext, or cross-context replay).
	ErrMessageDecryptionFailed = errors.New("privacyapp: encrypted message decryption failed")

	// ErrInvalidRecipientKey indicates a missing, non-X25519, or zero-entropy key.
	ErrInvalidRecipientKey = errors.New("privacyapp: invalid X25519 key")
)

// SendMessageRequest supplies inputs for SendEncryptedMessage. Plaintext is
// encrypted transiently using a fresh ephemeral X25519 key pair and never
// persisted to SQLite.
type SendMessageRequest struct {
	NetworkID         string
	SenderMemberID    string
	RecipientMemberID string
	RecipientPubKey   *ecdh.PublicKey
	Plaintext         []byte
	TTL               time.Duration // optional; 0 means no expiration
}

// EncryptedMessage holds the metadata-minimized ciphertext row persisted in
// encrypted_ephemeral_messages.
type EncryptedMessage struct {
	ID                string `json:"id"`
	NetworkID         string `json:"network_id"`
	SenderMemberID    string `json:"sender_member_id"`
	RecipientMemberID string `json:"recipient_member_id"`
	EphemeralPubHex   string `json:"ephemeral_pub_hex"`
	NonceHex          string `json:"nonce_hex"`
	CiphertextB64     string `json:"ciphertext_b64"`
	AADHashHex        string `json:"aad_hash_hex"`
	ExpiresAtMs       int64  `json:"expires_at_ms"`
	CreatedAtMs       int64  `json:"created_at_ms"`
}

// SendEncryptedMessage encrypts req.Plaintext with a fresh per-message X25519
// ephemeral key pair, ECDH shared secret, HKDF-SHA256 ("circula.ephemeral.msg.v1\x00"),
// and AES-256-GCM with AAD bound to (network_id, sender_member_id,
// recipient_member_id, expires_at), stores ONLY ciphertext and minimal metadata
// in encrypted_ephemeral_messages, and scrubs ephemeral/derived key slices with
// clear().
func SendEncryptedMessage(
	ctx context.Context,
	db *sql.DB,
	req SendMessageRequest,
	now time.Time,
) (*EncryptedMessage, error) {
	if db == nil {
		return nil, fmt.Errorf("%w: nil database handle", ErrInvalidRequest)
	}
	nowMs := now.UTC().UnixMilli()
	if nowMs <= 0 {
		return nil, fmt.Errorf("%w: timestamp must be positive UTC", ErrInvalidRequest)
	}
	if req.NetworkID == "" || hasControlChars(req.NetworkID) {
		return nil, fmt.Errorf("%w: invalid network ID", ErrInvalidRequest)
	}
	if req.SenderMemberID == "" || hasControlChars(req.SenderMemberID) ||
		req.RecipientMemberID == "" || hasControlChars(req.RecipientMemberID) {
		return nil, fmt.Errorf("%w: sender and recipient member IDs are required", ErrInvalidRequest)
	}
	if req.SenderMemberID == req.RecipientMemberID {
		return nil, fmt.Errorf("%w: sender and recipient must differ", ErrInvalidRequest)
	}
	if len(req.Plaintext) == 0 || len(req.Plaintext) > MaxEphemeralMessageBytes {
		return nil, fmt.Errorf("%w: plaintext length must be 1..%d bytes", ErrInvalidRequest, MaxEphemeralMessageBytes)
	}
	if req.RecipientPubKey == nil || req.RecipientPubKey.Curve() != ecdh.X25519() {
		return nil, ErrInvalidRecipientKey
	}
	recipientPubBytes := req.RecipientPubKey.Bytes()
	if statecommit.IsAllZeroBytes(recipientPubBytes) {
		return nil, ErrInvalidRecipientKey
	}
	if req.TTL < 0 {
		return nil, fmt.Errorf("%w: negative TTL", ErrInvalidRequest)
	}

	var expiresAtMs int64
	if req.TTL > 0 {
		ttlMs := req.TTL.Milliseconds()
		if ttlMs <= 0 {
			return nil, fmt.Errorf("%w: TTL must be at least 1ms when positive", ErrInvalidRequest)
		}
		if nowMs > (1<<62)-ttlMs {
			return nil, fmt.Errorf("%w: TTL overflow", ErrInvalidRequest)
		}
		expiresAtMs = nowMs + ttlMs
	}

	// Verify both members exist in the target network and are not erased.
	if err := verifyActiveOrRetainedMember(ctx, db, req.NetworkID, req.SenderMemberID); err != nil {
		return nil, err
	}
	if err := verifyActiveOrRetainedMember(ctx, db, req.NetworkID, req.RecipientMemberID); err != nil {
		return nil, err
	}

	// Generate fresh per-message ephemeral X25519 key pair in a scrubbable slice.
	ephPrivRaw := make([]byte, ephemeralKeySize)
	if _, err := rand.Read(ephPrivRaw); err != nil {
		return nil, fmt.Errorf("privacyapp: CSPRNG failure: %w", err)
	}
	defer clear(ephPrivRaw)

	ephPriv, err := ecdh.X25519().NewPrivateKey(ephPrivRaw)
	if err != nil {
		return nil, fmt.Errorf("privacyapp: generate ephemeral X25519 key: %w", err)
	}
	ephPubBytes := ephPriv.PublicKey().Bytes()

	sharedSecret, err := ephPriv.ECDH(req.RecipientPubKey)
	clear(ephPrivRaw)
	if err != nil {
		return nil, fmt.Errorf("%w: ECDH failed", ErrInvalidRecipientKey)
	}
	defer clear(sharedSecret)

	symKey, err := deriveMessageKey(sharedSecret, ephPubBytes, recipientPubBytes)
	clear(sharedSecret)
	if err != nil {
		return nil, err
	}
	defer clear(symKey)

	block, err := aes.NewCipher(symKey)
	clear(symKey)
	if err != nil {
		return nil, err
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return nil, err
	}

	nonce := make([]byte, gcmNonceSize)
	if _, err := rand.Read(nonce); err != nil {
		return nil, fmt.Errorf("privacyapp: CSPRNG failure: %w", err)
	}

	aad := buildMessageAAD(req.NetworkID, req.SenderMemberID, req.RecipientMemberID, expiresAtMs)
	aadSum := sha256.Sum256(aad)
	ciphertext := gcm.Seal(nil, nonce, req.Plaintext, aad)

	msgID, err := newRecordID()
	if err != nil {
		return nil, err
	}

	msg := &EncryptedMessage{
		ID:                msgID,
		NetworkID:         req.NetworkID,
		SenderMemberID:    req.SenderMemberID,
		RecipientMemberID: req.RecipientMemberID,
		EphemeralPubHex:   hex.EncodeToString(ephPubBytes),
		NonceHex:          hex.EncodeToString(nonce),
		CiphertextB64:     base64.StdEncoding.EncodeToString(ciphertext),
		AADHashHex:        hex.EncodeToString(aadSum[:]),
		ExpiresAtMs:       expiresAtMs,
		CreatedAtMs:       nowMs,
	}

	if _, err := db.ExecContext(ctx, `
		INSERT INTO encrypted_ephemeral_messages (
			id, network_id, sender_member_id, recipient_member_id,
			ephemeral_pub_hex, nonce_hex, ciphertext_b64, aad_hash_hex,
			expires_at, created_at
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		msg.ID,
		msg.NetworkID,
		msg.SenderMemberID,
		msg.RecipientMemberID,
		msg.EphemeralPubHex,
		msg.NonceHex,
		msg.CiphertextB64,
		msg.AADHashHex,
		msg.ExpiresAtMs,
		msg.CreatedAtMs,
	); err != nil {
		return nil, fmt.Errorf("privacyapp: store encrypted ephemeral message: %w", err)
	}
	return msg, nil
}

// DecryptEncryptedMessage enforces expiration, verifies context-bound AAD
// integrity, re-derives the AES-256-GCM key via X25519 ECDH + HKDF-SHA256,
// decrypts msg, and zeroizes derived key material with clear().
func DecryptEncryptedMessage(
	msg *EncryptedMessage,
	recipientPriv *ecdh.PrivateKey,
	now time.Time,
) ([]byte, error) {
	if msg == nil {
		return nil, fmt.Errorf("%w: nil message", ErrInvalidRequest)
	}
	if recipientPriv == nil || recipientPriv.Curve() != ecdh.X25519() {
		return nil, ErrInvalidRecipientKey
	}
	nowMs := now.UTC().UnixMilli()
	if nowMs <= 0 {
		return nil, fmt.Errorf("%w: timestamp must be positive UTC", ErrInvalidRequest)
	}
	if msg.ExpiresAtMs > 0 && nowMs >= msg.ExpiresAtMs {
		return nil, ErrMessageExpired
	}

	ephPubBytes, err := statecommit.DecodeStrictLowerHex(msg.EphemeralPubHex, ephemeralKeySize)
	if err != nil || statecommit.IsAllZeroBytes(ephPubBytes) {
		return nil, ErrInvalidRecipientKey
	}
	nonce, err := statecommit.DecodeStrictLowerHex(msg.NonceHex, gcmNonceSize)
	if err != nil {
		return nil, fmt.Errorf("%w: invalid nonce encoding", ErrMessageDecryptionFailed)
	}
	expectedAADHash, err := statecommit.DecodeStrictLowerHex(msg.AADHashHex, sha256.Size)
	if err != nil {
		return nil, ErrAADVerificationFailed
	}
	ciphertext, err := base64.StdEncoding.DecodeString(msg.CiphertextB64)
	if err != nil || len(ciphertext) == 0 {
		return nil, fmt.Errorf("%w: invalid ciphertext encoding", ErrMessageDecryptionFailed)
	}

	aad := buildMessageAAD(msg.NetworkID, msg.SenderMemberID, msg.RecipientMemberID, msg.ExpiresAtMs)
	actualAADHash := sha256.Sum256(aad)
	if !statecommit.EqualBytesConstantTime(actualAADHash[:], expectedAADHash) {
		return nil, ErrAADVerificationFailed
	}

	ephPub, err := ecdh.X25519().NewPublicKey(ephPubBytes)
	if err != nil {
		return nil, ErrInvalidRecipientKey
	}
	sharedSecret, err := recipientPriv.ECDH(ephPub)
	if err != nil {
		return nil, ErrMessageDecryptionFailed
	}
	defer clear(sharedSecret)

	symKey, err := deriveMessageKey(sharedSecret, ephPubBytes, recipientPriv.PublicKey().Bytes())
	clear(sharedSecret)
	if err != nil {
		return nil, err
	}
	defer clear(symKey)

	block, err := aes.NewCipher(symKey)
	clear(symKey)
	if err != nil {
		return nil, err
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return nil, err
	}

	plaintext, err := gcm.Open(nil, nonce, ciphertext, aad)
	if err != nil {
		return nil, ErrMessageDecryptionFailed
	}
	return plaintext, nil
}

// PurgeExpiredMessages deterministically deletes all expired rows from
// encrypted_ephemeral_messages as of now and returns the number of deleted rows.
func PurgeExpiredMessages(ctx context.Context, db *sql.DB, now time.Time) (int64, error) {
	if db == nil {
		return 0, fmt.Errorf("%w: nil database handle", ErrInvalidRequest)
	}
	nowMs := now.UTC().UnixMilli()
	if nowMs <= 0 {
		return 0, fmt.Errorf("%w: timestamp must be positive UTC", ErrInvalidRequest)
	}
	res, err := db.ExecContext(ctx, `
		DELETE FROM encrypted_ephemeral_messages
		WHERE expires_at > 0 AND expires_at <= ?`, nowMs)
	if err != nil {
		return 0, fmt.Errorf("privacyapp: purge expired messages: %w", err)
	}
	return res.RowsAffected()
}

// ListEncryptedMessagesForRecipient lists unexpired ciphertext envelopes for
// recipientMemberID in networkID without decrypting payloads.
func ListEncryptedMessagesForRecipient(
	ctx context.Context,
	db *sql.DB,
	networkID, recipientMemberID string,
	now time.Time,
) ([]EncryptedMessage, error) {
	if db == nil {
		return nil, fmt.Errorf("%w: nil database handle", ErrInvalidRequest)
	}
	nowMs := now.UTC().UnixMilli()
	if nowMs <= 0 {
		return nil, fmt.Errorf("%w: timestamp must be positive UTC", ErrInvalidRequest)
	}
	rows, err := db.QueryContext(ctx, `
		SELECT id, network_id, sender_member_id, recipient_member_id,
		       ephemeral_pub_hex, nonce_hex, ciphertext_b64, aad_hash_hex,
		       expires_at, created_at
		FROM encrypted_ephemeral_messages
		WHERE network_id = ? AND recipient_member_id = ?
		  AND (expires_at = 0 OR expires_at > ?)
		ORDER BY created_at, id`,
		networkID, recipientMemberID, nowMs)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()

	var out []EncryptedMessage
	for rows.Next() {
		var m EncryptedMessage
		if err := rows.Scan(
			&m.ID, &m.NetworkID, &m.SenderMemberID, &m.RecipientMemberID,
			&m.EphemeralPubHex, &m.NonceHex, &m.CiphertextB64, &m.AADHashHex,
			&m.ExpiresAtMs, &m.CreatedAtMs,
		); err != nil {
			return nil, err
		}
		out = append(out, m)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return out, nil
}

func deriveMessageKey(sharedSecret, ephPubBytes, recipientPubBytes []byte) ([]byte, error) {
	salt := make([]byte, 0, len(ephPubBytes)+len(recipientPubBytes))
	salt = append(salt, ephPubBytes...)
	salt = append(salt, recipientPubBytes...)
	kdf := hkdf.New(sha256.New, sharedSecret, salt, []byte(EphemeralMsgDomainV1))
	key := make([]byte, 32)
	if _, err := io.ReadFull(kdf, key); err != nil {
		clear(key)
		return nil, fmt.Errorf("privacyapp: HKDF key derivation failed: %w", err)
	}
	return key, nil
}

func buildMessageAAD(networkID, senderMemberID, recipientMemberID string, expiresAtMs int64) []byte {
	buf := make([]byte, 0, len(EphemeralMsgDomainV1)+24+len(networkID)+len(senderMemberID)+len(recipientMemberID)+8)
	buf = append(buf, EphemeralMsgDomainV1...)
	buf = statecommit.AppendString(buf, networkID)
	buf = statecommit.AppendString(buf, senderMemberID)
	buf = statecommit.AppendString(buf, recipientMemberID)
	buf = statecommit.AppendInt64(buf, expiresAtMs)
	return buf
}

func verifyActiveOrRetainedMember(ctx context.Context, db *sql.DB, networkID, memberID string) error {
	var erased sql.NullString
	err := db.QueryRowContext(ctx, `
		SELECT me.member_id
		FROM members m
		LEFT JOIN member_erasures me ON me.member_id = m.id
		WHERE m.network_id = ? AND m.id = ? AND m.status = 'active'`,
		networkID, memberID).Scan(&erased)
	if errors.Is(err, sql.ErrNoRows) {
		return fmt.Errorf("%w: active member in network", ErrNotFound)
	}
	if err != nil {
		return err
	}
	if erased.Valid {
		return fmt.Errorf("%w: member erased", ErrNotFound)
	}
	return nil
}
