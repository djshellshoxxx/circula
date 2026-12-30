package statecommit

import (
	"crypto/ed25519"
	"crypto/rand"
	"crypto/subtle"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"strings"
)

var (
	// ErrEmptySignerID indicates a checkpoint signer or verifier was given an
	// empty signer_id.
	ErrEmptySignerID = errors.New("statecommit: checkpoint signer_id must not be empty")

	// ErrSignerClosed indicates signing was attempted after Close scrubbed the
	// signer's private key material.
	ErrSignerClosed = errors.New("statecommit: checkpoint signer has been closed")

	// ErrInvalidPublicKey indicates raw bytes or hex did not represent a valid,
	// canonical (y < 2^255 - 19), non-small-order Ed25519 public key.
	ErrInvalidPublicKey = errors.New("statecommit: invalid Ed25519 verifying key")

	// ErrInvalidSignatureEncoding indicates a signature was not valid 64-byte
	// (128-hex-character) encoding.
	ErrInvalidSignatureEncoding = errors.New("statecommit: invalid checkpoint signature encoding")

	// ErrSignerIDMismatch indicates a checkpoint's signer_id did not match the
	// verifier's bound expected signer_id.
	ErrSignerIDMismatch = errors.New("statecommit: checkpoint signer_id mismatch")

	// ErrUnknownSigner indicates a signer_id was not registered in the trusted
	// verifier set.
	ErrUnknownSigner = errors.New("statecommit: unknown checkpoint signer")

	// ErrInvalidSignature indicates strict RFC 8032 Ed25519 signature
	// verification failed (forged, altered, small-order R, or malleable S >= L).
	ErrInvalidSignature = errors.New("statecommit: checkpoint signature verification failed")

	// ErrPayloadMismatch indicates a SignedCheckpoint or SignedStateCheckpoint
	// carried a different payload from the parent quorum envelope.
	ErrPayloadMismatch = errors.New("statecommit: signed checkpoint payload does not match quorum payload")

	// ErrDuplicateTrustedSigner indicates duplicate registration of a trusted
	// signer_id.
	ErrDuplicateTrustedSigner = errors.New("statecommit: duplicate trusted checkpoint signer_id")

	// ErrInvalidThreshold indicates an M-of-N quorum threshold was 0 or > N.
	ErrInvalidThreshold = errors.New("statecommit: invalid quorum threshold")

	// ErrDuplicateTrustedPublicKey indicates two distinct signer_ids in a quorum
	// configuration shared the same Ed25519 public key.
	ErrDuplicateTrustedPublicKey = errors.New("statecommit: duplicate Ed25519 public key in trusted quorum set")

	// ErrDuplicateSigner indicates a quorum envelope contained more than one
	// attestation from the same signer_id.
	ErrDuplicateSigner = errors.New("statecommit: duplicate attestation from signer rejected")

	// ErrInsufficientQuorum indicates fewer than M unique trusted attestations
	// verified.
	ErrInsufficientQuorum = errors.New("statecommit: insufficient checkpoint quorum")

	// ErrInvalidPreviousSignature indicates the previous checkpoint failed
	// cryptographic verification during monotonic progression checking.
	ErrInvalidPreviousSignature = errors.New("statecommit: previous checkpoint signature invalid")

	// ErrInvalidCandidateSignature indicates the candidate checkpoint failed
	// cryptographic verification during monotonic progression checking.
	ErrInvalidCandidateSignature = errors.New("statecommit: candidate checkpoint signature invalid")

	// ErrInvalidPreviousQuorum indicates the previous quorum checkpoint failed
	// M-of-N verification.
	ErrInvalidPreviousQuorum = errors.New("statecommit: previous quorum invalid")

	// ErrInvalidCandidateQuorum indicates the candidate quorum checkpoint failed
	// M-of-N verification.
	ErrInvalidCandidateQuorum = errors.New("statecommit: candidate quorum invalid")

	// ErrNegativeSequence indicates a checkpoint carried a negative sequence or
	// count field.
	ErrNegativeSequence = errors.New("statecommit: checkpoint has negative sequence")

	// ErrInvalidAuditHashState indicates audit_hash presence contradicted
	// audit_seq == 0 vs audit_seq > 0 (or was malformed on state checkpoints).
	ErrInvalidAuditHashState = errors.New("statecommit: checkpoint audit_hash must be empty iff audit_seq == 0")

	// ErrNetworkIDMismatch indicates previous and candidate checkpoints targeted
	// different network_id scopes.
	ErrNetworkIDMismatch = errors.New("statecommit: checkpoint network_id mismatch")

	// ErrAuditSeqRollback indicates candidate audit_seq regressed below previous.
	ErrAuditSeqRollback = errors.New("statecommit: audit_seq rollback detected")

	// ErrLedgerSeqRollback indicates candidate ledger_seq regressed below previous.
	ErrLedgerSeqRollback = errors.New("statecommit: ledger_seq rollback detected")

	// ErrBackupSeqRollback indicates candidate backup_seq regressed below previous.
	ErrBackupSeqRollback = errors.New("statecommit: backup_seq rollback detected")

	// ErrEntryCountRollback indicates candidate entry_count regressed below previous.
	ErrEntryCountRollback = errors.New("statecommit: entry_count rollback detected")

	// ErrAuditHashEquivocation indicates two verified checkpoints at the same
	// audit_seq attested conflicting audit_hash (or audit_root) digests.
	ErrAuditHashEquivocation = errors.New("statecommit: audit_hash equivocation detected")

	// ErrCommitmentEquivocation indicates two verified state checkpoints at the
	// same sequence attested conflicting state commitment roots or digests.
	ErrCommitmentEquivocation = errors.New("statecommit: state commitment equivocation detected")
)

// ed25519OrderL is the prime subgroup order L = 2^252 + 27742317777372353535851937790883648493
// in 32-byte little-endian encoding (RFC 8032 §5.1).
var ed25519OrderL = [32]byte{
	0xed, 0xd3, 0xf5, 0x5c, 0x1a, 0x63, 0x12, 0x58,
	0xd6, 0x9c, 0xf7, 0xa2, 0xde, 0xf9, 0xde, 0x14,
	0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00,
	0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x10,
}

// smallOrderEd25519Points enumerates all 8 canonical compressed Curve25519
// small-order torsion points (orders 1, 2, 4, 8) plus the 2 non-canonical
// x=0, sign=1 encodings of the order-1 and order-2 points.
var smallOrderEd25519Points = [10][32]byte{
	// Order 1: identity (0, 1), canonical sign=0
	{
		0x01, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00,
		0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00,
		0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00,
		0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00,
	},
	// Order 1: non-canonical x=0, sign=1 encoding of identity
	{
		0x01, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00,
		0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00,
		0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00,
		0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x80,
	},
	// Order 2: (0, p-1), canonical sign=0
	{
		0xec, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff,
		0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff,
		0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff,
		0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0x7f,
	},
	// Order 2: non-canonical x=0, sign=1 encoding of (0, p-1)
	{
		0xec, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff,
		0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff,
		0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff,
		0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff,
	},
	// Order 4: (+sqrt(-1), 0)
	{
		0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00,
		0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00,
		0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00,
		0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00,
	},
	// Order 4: (-sqrt(-1), 0)
	{
		0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00,
		0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00,
		0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00,
		0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x80,
	},
	// Order 8 (4 canonical torsion points)
	{
		0x26, 0xe8, 0x95, 0x8f, 0xc2, 0xb2, 0x27, 0xb0,
		0x45, 0xc3, 0xf4, 0x89, 0xf2, 0xef, 0x98, 0xf0,
		0xd5, 0xdf, 0xac, 0x05, 0xd3, 0xc6, 0x33, 0x39,
		0xb1, 0x38, 0x02, 0x88, 0x6d, 0x53, 0xfc, 0x05,
	},
	{
		0x26, 0xe8, 0x95, 0x8f, 0xc2, 0xb2, 0x27, 0xb0,
		0x45, 0xc3, 0xf4, 0x89, 0xf2, 0xef, 0x98, 0xf0,
		0xd5, 0xdf, 0xac, 0x05, 0xd3, 0xc6, 0x33, 0x39,
		0xb1, 0x38, 0x02, 0x88, 0x6d, 0x53, 0xfc, 0x85,
	},
	{
		0xc7, 0x17, 0x6a, 0x70, 0x3d, 0x4d, 0xd8, 0x4f,
		0xba, 0x3c, 0x0b, 0x76, 0x0d, 0x10, 0x67, 0x0f,
		0x2a, 0x20, 0x53, 0xfa, 0x2c, 0x39, 0xcc, 0xc6,
		0x4e, 0xc7, 0xfd, 0x77, 0x92, 0xac, 0x03, 0x7a,
	},
	{
		0xc7, 0x17, 0x6a, 0x70, 0x3d, 0x4d, 0xd8, 0x4f,
		0xba, 0x3c, 0x0b, 0x76, 0x0d, 0x10, 0x67, 0x0f,
		0x2a, 0x20, 0x53, 0xfa, 0x2c, 0x39, 0xcc, 0xc6,
		0x4e, 0xc7, 0xfd, 0x77, 0x92, 0xac, 0x03, 0xfa,
	},
}

// isCanonicalEd25519FieldElement reports whether the 255-bit little-endian y
// coordinate encoded in b (ignoring sign bit b[31]&0x80) satisfies y < 2^255-19.
func isCanonicalEd25519FieldElement(b []byte) bool {
	if len(b) != ed25519.PublicKeySize {
		return false
	}
	if b[31]&0x7f != 0x7f {
		return true
	}
	for i := 1; i <= 30; i++ {
		if b[i] != 0xff {
			return true
		}
	}
	return b[0] < 0xed
}

// isSmallOrderEd25519Point reports whether b matches any of the 8 canonical
// Curve25519 small-order torsion points or the 2 non-canonical x=0, sign=1
// encodings.
func isSmallOrderEd25519Point(b []byte) bool {
	if len(b) != ed25519.PublicKeySize {
		return false
	}
	matched := 0
	for i := range smallOrderEd25519Points {
		matched |= subtle.ConstantTimeCompare(b, smallOrderEd25519Points[i][:])
	}
	return matched == 1
}

// isCanonicalEd25519Scalar reports whether the 32-byte little-endian unsigned
// integer s satisfies s < L (RFC 8032 §5.1.7 non-malleability condition).
func isCanonicalEd25519Scalar(s []byte) bool {
	if len(s) != 32 {
		return false
	}
	for i := 31; i >= 0; i-- {
		if s[i] < ed25519OrderL[i] {
			return true
		}
		if s[i] > ed25519OrderL[i] {
			return false
		}
	}
	return false // s == L is non-canonical
}

// validateEd25519PublicKeyBytes enforces all four strict public-key invariants:
//  1. Length == 32 bytes.
//  2. Canonical RFC 8032 encoding y < 2^255 - 19 (rejects y + p aliasing).
//  3. Not any of the 8 small-order Curve25519 torsion points (nor x=0, sign=1).
//  4. Valid point on Curve25519, verified via Go stdlib crypto/ed25519.VerifyWithOptions.
func validateEd25519PublicKeyBytes(raw []byte) error {
	if len(raw) != ed25519.PublicKeySize {
		return ErrInvalidPublicKey
	}
	if !isCanonicalEd25519FieldElement(raw) {
		return ErrInvalidPublicKey
	}
	if isSmallOrderEd25519Point(raw) {
		return ErrInvalidPublicKey
	}
	// Delegate curve point decompression to Go stdlib without writing custom
	// curve arithmetic. VerifyWithOptions validates the public key point BEFORE
	// checking signature length; a valid curve point with an empty signature
	// fails strictly with "bad signature length", whereas an off-curve point
	// fails with "bad public key". Fail closed on any unexpected result.
	err := ed25519.VerifyWithOptions(ed25519.PublicKey(raw), nil, nil, &ed25519.Options{})
	if err == nil || strings.Contains(err.Error(), "bad public key") || !strings.Contains(err.Error(), "bad signature length") {
		return ErrInvalidPublicKey
	}
	return nil
}

// Ed25519PublicKey is a validated, canonical, non-small-order 32-byte Ed25519
// verifying key. The zero value is invalid and fails closed.
type Ed25519PublicKey struct {
	raw   [ed25519.PublicKeySize]byte
	valid bool
}

// ParseEd25519PublicKey validates raw 32-byte compressed Edwards coordinates
// and returns a canonical non-weak Ed25519PublicKey.
func ParseEd25519PublicKey(raw []byte) (Ed25519PublicKey, error) {
	if err := validateEd25519PublicKeyBytes(raw); err != nil {
		return Ed25519PublicKey{}, err
	}
	var out Ed25519PublicKey
	copy(out.raw[:], raw)
	out.valid = true
	return out, nil
}

// ParseEd25519PublicKeyHex decodes a 64-character hexadecimal string into a
// validated canonical non-weak Ed25519PublicKey.
func ParseEd25519PublicKeyHex(hexStr string) (Ed25519PublicKey, error) {
	if len(hexStr) != ed25519.PublicKeySize*2 {
		return Ed25519PublicKey{}, ErrInvalidPublicKey
	}
	raw, err := hex.DecodeString(hexStr)
	if err != nil {
		return Ed25519PublicKey{}, ErrInvalidPublicKey
	}
	return ParseEd25519PublicKey(raw)
}

// Bytes returns a copy of the 32-byte compressed Ed25519 public key.
func (k Ed25519PublicKey) Bytes() [ed25519.PublicKeySize]byte {
	return k.raw
}

// Hex returns the lowercase 64-character hexadecimal encoding of k.
func (k Ed25519PublicKey) Hex() string {
	return hex.EncodeToString(k.raw[:])
}

// IsValid reports whether k was constructed via validation and passes all
// strict canonical and subgroup checks.
func (k Ed25519PublicKey) IsValid() bool {
	return k.valid && validateEd25519PublicKeyBytes(k.raw[:]) == nil
}

// Equal compares two validated Ed25519PublicKey values in constant time.
func (k Ed25519PublicKey) Equal(other Ed25519PublicKey) bool {
	if !k.valid || !other.valid {
		return false
	}
	return subtle.ConstantTimeCompare(k.raw[:], other.raw[:]) == 1
}

// VerifyStrict verifies sig over message under k using strict RFC 8032 rules.
func (k Ed25519PublicKey) VerifyStrict(message, sig []byte) error {
	return VerifyStrict(k, message, sig)
}

// VerifyStrict performs strict RFC 8032 Ed25519 signature verification matching
// ed25519-dalek's verify_strict semantics:
//   - pub must be a validated canonical non-small-order public key;
//   - sig must be 64 bytes;
//   - R = sig[:32] must be canonically encoded (y_R < 2^255 - 19) and NOT a
//     small-order torsion point;
//   - S = sig[32:64] must be canonically encoded (S < L);
//   - cofactorless equation [S]B == R + [k]A is verified by Go stdlib
//     crypto/ed25519.VerifyWithOptions.
func VerifyStrict(pub Ed25519PublicKey, message, sig []byte) error {
	if !pub.IsValid() {
		return ErrInvalidPublicKey
	}
	if len(sig) != ed25519.SignatureSize {
		return ErrInvalidSignature
	}
	if !isCanonicalEd25519FieldElement(sig[:32]) {
		return ErrInvalidSignature
	}
	if isSmallOrderEd25519Point(sig[:32]) {
		return ErrInvalidSignature
	}
	if !isCanonicalEd25519Scalar(sig[32:64]) {
		return ErrInvalidSignature
	}
	if err := ed25519.VerifyWithOptions(ed25519.PublicKey(pub.raw[:]), message, sig, &ed25519.Options{}); err != nil {
		return ErrInvalidSignature
	}
	return nil
}

// CheckpointPayload is the canonical CPS-013 §6.2 single-scope checkpoint
// payload attested by one or more external signers.
type CheckpointPayload struct {
	NetworkID   string `json:"network_id"`
	AuditSeq    int64  `json:"audit_seq"`
	AuditHash   string `json:"audit_hash"`
	LedgerSeq   int64  `json:"ledger_seq"`
	BackupSeq   int64  `json:"backup_seq"`
	CreatedAtMs int64  `json:"created_at_ms"`
}

// SignedCheckpoint is a single-signer CPS-013 §6.3 checkpoint envelope.
type SignedCheckpoint struct {
	Payload      CheckpointPayload `json:"payload"`
	SignerID     string            `json:"signer_id"`
	SignatureHex string            `json:"signature_hex"`
}

// CheckpointAttestation is one signer's signature inside a quorum checkpoint.
type CheckpointAttestation struct {
	SignerID     string `json:"signer_id"`
	SignatureHex string `json:"signature_hex"`
}

// QuorumCheckpoint is a multi-signer CPS-013 §6.3 M-of-N checkpoint envelope.
type QuorumCheckpoint struct {
	Payload      CheckpointPayload       `json:"payload"`
	Attestations []CheckpointAttestation `json:"attestations"`
}

// NewQuorumCheckpoint creates an empty QuorumCheckpoint for payload.
func NewQuorumCheckpoint(payload CheckpointPayload) QuorumCheckpoint {
	return QuorumCheckpoint{
		Payload:      payload,
		Attestations: make([]CheckpointAttestation, 0),
	}
}

// PushSigned appends signed's attestation after confirming its payload matches
// q.Payload exactly.
func (q *QuorumCheckpoint) PushSigned(signed SignedCheckpoint) error {
	if signed.Payload != q.Payload {
		return ErrPayloadMismatch
	}
	q.Attestations = append(q.Attestations, CheckpointAttestation{
		SignerID:     signed.SignerID,
		SignatureHex: signed.SignatureHex,
	})
	return nil
}

// CanonicalCheckpointBytes encodes p into its CPS-013 §6.2 canonical signing
// preimage, byte-for-byte identical to Rust circula-crypto:
//
//	"circula.checkpoint.v1\n"
//	|| U64_BE(len(network_id)) || UTF8(network_id)
//	|| I64_BE(audit_seq)
//	|| U64_BE(len(audit_hash)) || UTF8(audit_hash)
//	|| I64_BE(ledger_seq)
//	|| I64_BE(backup_seq)
//	|| I64_BE(created_at_ms)
func CanonicalCheckpointBytes(p CheckpointPayload) []byte {
	capHint := len(DomainCheckpointV1) + 8 + len(p.NetworkID) + 8 + 8 + len(p.AuditHash) + 8 + 8 + 8
	out := make([]byte, 0, capHint)
	out = append(out, DomainCheckpointV1...)
	out = AppendString(out, p.NetworkID)
	out = AppendInt64(out, p.AuditSeq)
	out = AppendString(out, p.AuditHash)
	out = AppendInt64(out, p.LedgerSeq)
	out = AppendInt64(out, p.BackupSeq)
	out = AppendInt64(out, p.CreatedAtMs)
	return out
}

// CheckpointSigner signs CPS-013 §6 checkpoints.
type CheckpointSigner interface {
	SignerID() string
	SignCheckpoint(payload CheckpointPayload) (SignedCheckpoint, error)
}

// CheckpointVerifier verifies CPS-013 §6 checkpoints.
type CheckpointVerifier interface {
	VerifyCheckpoint(checkpoint SignedCheckpoint) error
}

// StateCheckpointVerifier verifies state-bound signed checkpoints.
type StateCheckpointVerifier interface {
	VerifyStateCheckpoint(checkpoint SignedStateCheckpoint) error
}

// Ed25519CheckpointSigner signs checkpoints using RFC 8032 Ed25519 with
// redacted String/GoString formatting and explicit private-key scrubbing via Close.
type Ed25519CheckpointSigner struct {
	signerID string
	priv     ed25519.PrivateKey
	pub      Ed25519PublicKey
	closed   bool
}

// NewEd25519CheckpointSignerFromSeed derives a signer from a 32-byte RFC 8032
// seed, using the lowercase hex public key as signer_id.
func NewEd25519CheckpointSignerFromSeed(seed [ed25519.SeedSize]byte) *Ed25519CheckpointSigner {
	priv := ed25519.NewKeyFromSeed(seed[:])
	pubRaw := priv.Public().(ed25519.PublicKey)
	pub, err := ParseEd25519PublicKey(pubRaw)
	if err != nil {
		// Unreachable for RFC 8032 clamped key generation, fail closed if violated.
		clear(priv)
		panic("statecommit: derived Ed25519 public key failed validation: " + err.Error())
	}
	return &Ed25519CheckpointSigner{
		signerID: pub.Hex(),
		priv:     priv,
		pub:      pub,
	}
}

// NewEd25519CheckpointSignerFromSeedWithID derives a signer from a 32-byte seed
// bound to an explicit non-empty signerID.
func NewEd25519CheckpointSignerFromSeedWithID(seed [ed25519.SeedSize]byte, signerID string) (*Ed25519CheckpointSigner, error) {
	if signerID == "" {
		return nil, ErrEmptySignerID
	}
	s := NewEd25519CheckpointSignerFromSeed(seed)
	s.signerID = signerID
	return s, nil
}

// GenerateEd25519CheckpointSigner generates a fresh OS-CSPRNG Ed25519 signer.
// If rng is nil, crypto/rand.Reader is used. If signerID is empty, the
// lowercase hex public key is used as signerID.
func GenerateEd25519CheckpointSigner(rng io.Reader, signerID string) (*Ed25519CheckpointSigner, error) {
	if rng == nil {
		rng = rand.Reader
	}
	var seed [ed25519.SeedSize]byte
	if _, err := io.ReadFull(rng, seed[:]); err != nil {
		return nil, fmt.Errorf("statecommit: generate ed25519 seed: %w", err)
	}
	defer clear(seed[:])
	if signerID == "" {
		return NewEd25519CheckpointSignerFromSeed(seed), nil
	}
	return NewEd25519CheckpointSignerFromSeedWithID(seed, signerID)
}

// String redacts private key material from formatted output.
func (s *Ed25519CheckpointSigner) String() string {
	if s == nil {
		return "<nil Ed25519CheckpointSigner>"
	}
	return fmt.Sprintf("Ed25519CheckpointSigner{signer_id:%q, signing_key:[REDACTED]}", s.signerID)
}

// GoString redacts private key material from %#v formatted output.
func (s *Ed25519CheckpointSigner) GoString() string {
	return s.String()
}

// Close scrubs the signer's private key slice via clear and disables further signing.
func (s *Ed25519CheckpointSigner) Close() {
	if s == nil {
		return
	}
	clear(s.priv)
	s.priv = nil
	s.closed = true
}

// SignerID returns the stable identifier bound to this signer.
func (s *Ed25519CheckpointSigner) SignerID() string {
	return s.signerID
}

// PublicKey returns this signer's validated Ed25519 public key.
func (s *Ed25519CheckpointSigner) PublicKey() Ed25519PublicKey {
	return s.pub
}

// Verifier returns an Ed25519CheckpointVerifier bound to this signer's public
// key and signer_id.
func (s *Ed25519CheckpointSigner) Verifier() *Ed25519CheckpointVerifier {
	return &Ed25519CheckpointVerifier{
		pub:              s.pub,
		expectedSignerID: s.signerID,
		restrictSignerID: true,
	}
}

// SignCheckpoint signs payload under DomainCheckpointV1 using RFC 8032 Ed25519.
func (s *Ed25519CheckpointSigner) SignCheckpoint(payload CheckpointPayload) (SignedCheckpoint, error) {
	if s == nil || s.closed || len(s.priv) != ed25519.PrivateKeySize {
		return SignedCheckpoint{}, ErrSignerClosed
	}
	msg := CanonicalCheckpointBytes(payload)
	sig := ed25519.Sign(s.priv, msg)
	return SignedCheckpoint{
		Payload:      payload,
		SignerID:     s.signerID,
		SignatureHex: hex.EncodeToString(sig),
	}, nil
}

// SignStateCheckpoint signs payload under DomainStateCheckpointV1 using RFC 8032 Ed25519.
func (s *Ed25519CheckpointSigner) SignStateCheckpoint(payload StateCheckpointPayload) (SignedStateCheckpoint, error) {
	if s == nil || s.closed || len(s.priv) != ed25519.PrivateKeySize {
		return SignedStateCheckpoint{}, ErrSignerClosed
	}
	msg := CanonicalStateCheckpointBytes(payload)
	sig := ed25519.Sign(s.priv, msg)
	return SignedStateCheckpoint{
		Payload:      payload,
		SignerID:     s.signerID,
		SignatureHex: hex.EncodeToString(sig),
	}, nil
}

// Ed25519CheckpointVerifier performs strict RFC 8032 verification for single
// checkpoints and state checkpoints.
type Ed25519CheckpointVerifier struct {
	pub              Ed25519PublicKey
	expectedSignerID string
	restrictSignerID bool
}

// NewEd25519CheckpointVerifier binds pub and its lowercase hex representation
// as the expected signer_id.
func NewEd25519CheckpointVerifier(pub Ed25519PublicKey) (*Ed25519CheckpointVerifier, error) {
	if !pub.IsValid() {
		return nil, ErrInvalidPublicKey
	}
	return &Ed25519CheckpointVerifier{
		pub:              pub,
		expectedSignerID: pub.Hex(),
		restrictSignerID: true,
	}, nil
}

// NewEd25519CheckpointVerifierWithID binds pub to an explicit non-empty signerID.
func NewEd25519CheckpointVerifierWithID(pub Ed25519PublicKey, signerID string) (*Ed25519CheckpointVerifier, error) {
	if !pub.IsValid() {
		return nil, ErrInvalidPublicKey
	}
	if signerID == "" {
		return nil, ErrEmptySignerID
	}
	return &Ed25519CheckpointVerifier{
		pub:              pub,
		expectedSignerID: signerID,
		restrictSignerID: true,
	}, nil
}

// NewEd25519CheckpointVerifierAnyID verifies pub without restricting signer_id.
func NewEd25519CheckpointVerifierAnyID(pub Ed25519PublicKey) (*Ed25519CheckpointVerifier, error) {
	if !pub.IsValid() {
		return nil, ErrInvalidPublicKey
	}
	return &Ed25519CheckpointVerifier{
		pub:              pub,
		restrictSignerID: false,
	}, nil
}

// PublicKey returns the verifier's validated Ed25519 public key.
func (v *Ed25519CheckpointVerifier) PublicKey() Ed25519PublicKey {
	return v.pub
}

func decodeSignatureHex(sigHex string) ([]byte, error) {
	if len(sigHex) != ed25519.SignatureSize*2 {
		return nil, ErrInvalidSignatureEncoding
	}
	sig, err := hex.DecodeString(sigHex)
	if err != nil || len(sig) != ed25519.SignatureSize {
		return nil, ErrInvalidSignatureEncoding
	}
	return sig, nil
}

// VerifyCheckpoint verifies a CPS-013 §6 SignedCheckpoint strictly.
func (v *Ed25519CheckpointVerifier) VerifyCheckpoint(checkpoint SignedCheckpoint) error {
	if v == nil || !v.pub.IsValid() {
		return ErrInvalidPublicKey
	}
	if v.restrictSignerID && checkpoint.SignerID != v.expectedSignerID {
		return fmt.Errorf("%w: expected %q, got %q", ErrSignerIDMismatch, v.expectedSignerID, checkpoint.SignerID)
	}
	sig, err := decodeSignatureHex(checkpoint.SignatureHex)
	if err != nil {
		return err
	}
	msg := CanonicalCheckpointBytes(checkpoint.Payload)
	return VerifyStrict(v.pub, msg, sig)
}

// VerifyStateCheckpoint verifies a SignedStateCheckpoint strictly.
func (v *Ed25519CheckpointVerifier) VerifyStateCheckpoint(checkpoint SignedStateCheckpoint) error {
	if v == nil || !v.pub.IsValid() {
		return ErrInvalidPublicKey
	}
	if v.restrictSignerID && checkpoint.SignerID != v.expectedSignerID {
		return fmt.Errorf("%w: expected %q, got %q", ErrSignerIDMismatch, v.expectedSignerID, checkpoint.SignerID)
	}
	sig, err := decodeSignatureHex(checkpoint.SignatureHex)
	if err != nil {
		return err
	}
	msg := CanonicalStateCheckpointBytes(checkpoint.Payload)
	return VerifyStrict(v.pub, msg, sig)
}

// MultiKeyCheckpointVerifier dispatches single-checkpoint verification across
// multiple trusted signer_ids (for example during key rotation) and fails
// closed on duplicate signer registration via TryInsert.
type MultiKeyCheckpointVerifier struct {
	verifiers map[string]*Ed25519CheckpointVerifier
}

// NewMultiKeyCheckpointVerifier constructs an empty MultiKeyCheckpointVerifier.
func NewMultiKeyCheckpointVerifier() *MultiKeyCheckpointVerifier {
	return &MultiKeyCheckpointVerifier{
		verifiers: make(map[string]*Ed25519CheckpointVerifier),
	}
}

// TryInsert registers a trusted signer under signerID, failing closed with
// ErrDuplicateTrustedSigner if signerID is already registered.
func (m *MultiKeyCheckpointVerifier) TryInsert(signerID string, pub Ed25519PublicKey) error {
	if signerID == "" {
		return ErrEmptySignerID
	}
	if _, exists := m.verifiers[signerID]; exists {
		return fmt.Errorf("%w: %q", ErrDuplicateTrustedSigner, signerID)
	}
	v, err := NewEd25519CheckpointVerifierWithID(pub, signerID)
	if err != nil {
		return err
	}
	m.verifiers[signerID] = v
	return nil
}

// VerifyCheckpoint dispatches verification by checkpoint.SignerID.
func (m *MultiKeyCheckpointVerifier) VerifyCheckpoint(checkpoint SignedCheckpoint) error {
	v, ok := m.verifiers[checkpoint.SignerID]
	if !ok {
		return fmt.Errorf("%w: %q", ErrUnknownSigner, checkpoint.SignerID)
	}
	return v.VerifyCheckpoint(checkpoint)
}

// VerifyStateCheckpoint dispatches state checkpoint verification by checkpoint.SignerID.
func (m *MultiKeyCheckpointVerifier) VerifyStateCheckpoint(checkpoint SignedStateCheckpoint) error {
	v, ok := m.verifiers[checkpoint.SignerID]
	if !ok {
		return fmt.Errorf("%w: %q", ErrUnknownSigner, checkpoint.SignerID)
	}
	return v.VerifyStateCheckpoint(checkpoint)
}

// QuorumSigner pairs a unique trusted signer_id with its validated Ed25519 key.
type QuorumSigner struct {
	SignerID  string
	PublicKey Ed25519PublicKey
}

// QuorumVerification summarizes a passing M-of-N quorum check.
type QuorumVerification struct {
	VerifiedSigners []string
	Threshold       int
	TotalTrusted    int
}

// Ed25519QuorumVerifier enforces fail-closed M-of-N threshold verification over
// a set of distinct trusted Ed25519 public keys.
type Ed25519QuorumVerifier struct {
	verifiers map[string]*Ed25519CheckpointVerifier
	threshold int
}

// NewEd25519QuorumVerifier constructs a validated M-of-N quorum verifier,
// rejecting empty signer IDs, invalid keys, duplicate signer IDs, duplicate
// public keys across distinct signer IDs, and thresholds outside 1..N.
func NewEd25519QuorumVerifier(signers []QuorumSigner, threshold int) (*Ed25519QuorumVerifier, error) {
	verifiers := make(map[string]*Ed25519CheckpointVerifier, len(signers))
	seenKeys := make(map[[ed25519.PublicKeySize]byte]struct{}, len(signers))

	for _, s := range signers {
		if s.SignerID == "" {
			return nil, ErrEmptySignerID
		}
		if _, dupID := verifiers[s.SignerID]; dupID {
			return nil, fmt.Errorf("%w: %q", ErrDuplicateTrustedSigner, s.SignerID)
		}
		if !s.PublicKey.IsValid() {
			return nil, ErrInvalidPublicKey
		}
		keyBytes := s.PublicKey.Bytes()
		if _, dupKey := seenKeys[keyBytes]; dupKey {
			return nil, ErrDuplicateTrustedPublicKey
		}
		v, err := NewEd25519CheckpointVerifierWithID(s.PublicKey, s.SignerID)
		if err != nil {
			return nil, err
		}
		seenKeys[keyBytes] = struct{}{}
		verifiers[s.SignerID] = v
	}

	totalTrusted := len(verifiers)
	if threshold <= 0 || threshold > totalTrusted {
		return nil, fmt.Errorf("%w: threshold %d for %d trusted signers", ErrInvalidThreshold, threshold, totalTrusted)
	}

	return &Ed25519QuorumVerifier{
		verifiers: verifiers,
		threshold: threshold,
	}, nil
}

// Verify verifies a CPS-013 §6 QuorumCheckpoint fail-closed: it rejects
// duplicate attestations, unknown signers, ANY invalid attestation signature
// (never silently skipping forged signatures), and fewer than M valid unique
// attestations.
func (q *Ed25519QuorumVerifier) Verify(checkpoint QuorumCheckpoint) (QuorumVerification, error) {
	if q == nil || q.threshold <= 0 || q.threshold > len(q.verifiers) {
		return QuorumVerification{}, ErrInvalidThreshold
	}
	seen := make(map[string]struct{}, len(checkpoint.Attestations))
	verified := make([]string, 0, len(checkpoint.Attestations))

	for _, att := range checkpoint.Attestations {
		if _, dup := seen[att.SignerID]; dup {
			return QuorumVerification{}, fmt.Errorf("%w: %q", ErrDuplicateSigner, att.SignerID)
		}
		seen[att.SignerID] = struct{}{}

		v, ok := q.verifiers[att.SignerID]
		if !ok {
			return QuorumVerification{}, fmt.Errorf("%w: %q", ErrUnknownSigner, att.SignerID)
		}
		signed := SignedCheckpoint{
			Payload:      checkpoint.Payload,
			SignerID:     att.SignerID,
			SignatureHex: att.SignatureHex,
		}
		if err := v.VerifyCheckpoint(signed); err != nil {
			return QuorumVerification{}, fmt.Errorf("signer %q: %w", att.SignerID, err)
		}
		verified = append(verified, att.SignerID)
	}

	if len(verified) < q.threshold {
		return QuorumVerification{}, fmt.Errorf("%w: verified %d, required %d", ErrInsufficientQuorum, len(verified), q.threshold)
	}

	return QuorumVerification{
		VerifiedSigners: verified,
		Threshold:       q.threshold,
		TotalTrusted:    len(q.verifiers),
	}, nil
}

// VerifyStateCheckpoint verifies a QuorumStateCheckpoint under the same
// fail-closed M-of-N rules.
func (q *Ed25519QuorumVerifier) VerifyStateCheckpoint(checkpoint QuorumStateCheckpoint) (QuorumVerification, error) {
	if q == nil || q.threshold <= 0 || q.threshold > len(q.verifiers) {
		return QuorumVerification{}, ErrInvalidThreshold
	}
	seen := make(map[string]struct{}, len(checkpoint.Attestations))
	verified := make([]string, 0, len(checkpoint.Attestations))

	for _, att := range checkpoint.Attestations {
		if _, dup := seen[att.SignerID]; dup {
			return QuorumVerification{}, fmt.Errorf("%w: %q", ErrDuplicateSigner, att.SignerID)
		}
		seen[att.SignerID] = struct{}{}

		v, ok := q.verifiers[att.SignerID]
		if !ok {
			return QuorumVerification{}, fmt.Errorf("%w: %q", ErrUnknownSigner, att.SignerID)
		}
		signed := SignedStateCheckpoint{
			Payload:      checkpoint.Payload,
			SignerID:     att.SignerID,
			SignatureHex: att.SignatureHex,
		}
		if err := v.VerifyStateCheckpoint(signed); err != nil {
			return QuorumVerification{}, fmt.Errorf("signer %q: %w", att.SignerID, err)
		}
		verified = append(verified, att.SignerID)
	}

	if len(verified) < q.threshold {
		return QuorumVerification{}, fmt.Errorf("%w: verified %d, required %d", ErrInsufficientQuorum, len(verified), q.threshold)
	}

	return QuorumVerification{
		VerifiedSigners: verified,
		Threshold:       q.threshold,
		TotalTrusted:    len(q.verifiers),
	}, nil
}

// ValidatePayloadInvariants enforces CPS-013 §6.4 structural invariants:
// non-negative sequence numbers and audit_hash empty iff audit_seq == 0.
func ValidatePayloadInvariants(p CheckpointPayload) error {
	if p.AuditSeq < 0 {
		return fmt.Errorf("%w: audit_seq=%d", ErrNegativeSequence, p.AuditSeq)
	}
	if p.LedgerSeq < 0 {
		return fmt.Errorf("%w: ledger_seq=%d", ErrNegativeSequence, p.LedgerSeq)
	}
	if p.BackupSeq < 0 {
		return fmt.Errorf("%w: backup_seq=%d", ErrNegativeSequence, p.BackupSeq)
	}
	if (p.AuditSeq == 0) != (p.AuditHash == "") {
		return ErrInvalidAuditHashState
	}
	return nil
}

func verifyPayloadProgression(previous, candidate CheckpointPayload) error {
	if err := ValidatePayloadInvariants(previous); err != nil {
		return err
	}
	if err := ValidatePayloadInvariants(candidate); err != nil {
		return err
	}
	if previous.NetworkID != candidate.NetworkID {
		return fmt.Errorf("%w: previous %q, candidate %q", ErrNetworkIDMismatch, previous.NetworkID, candidate.NetworkID)
	}
	if candidate.AuditSeq < previous.AuditSeq {
		return fmt.Errorf("%w: %d -> %d", ErrAuditSeqRollback, previous.AuditSeq, candidate.AuditSeq)
	}
	if candidate.AuditSeq == previous.AuditSeq &&
		!EqualBytesConstantTime([]byte(previous.AuditHash), []byte(candidate.AuditHash)) {
		return fmt.Errorf("%w: at audit_seq %d", ErrAuditHashEquivocation, candidate.AuditSeq)
	}
	if candidate.LedgerSeq < previous.LedgerSeq {
		return fmt.Errorf("%w: %d -> %d", ErrLedgerSeqRollback, previous.LedgerSeq, candidate.LedgerSeq)
	}
	if candidate.BackupSeq < previous.BackupSeq {
		return fmt.Errorf("%w: %d -> %d", ErrBackupSeqRollback, previous.BackupSeq, candidate.BackupSeq)
	}
	return nil
}

// VerifyMonotonicProgression authenticates BOTH checkpoints FIRST, then checks
// CPS-013 §6.4 invariants, network_id match, monotonic audit_seq/ledger_seq/
// backup_seq progression, and constant-time audit_hash non-equivocation.
func VerifyMonotonicProgression(previous, candidate SignedCheckpoint, verifier CheckpointVerifier) error {
	if verifier == nil {
		return fmt.Errorf("%w: nil verifier", ErrInvalidPreviousSignature)
	}
	if err := verifier.VerifyCheckpoint(previous); err != nil {
		return fmt.Errorf("%w: %w", ErrInvalidPreviousSignature, err)
	}
	if err := verifier.VerifyCheckpoint(candidate); err != nil {
		return fmt.Errorf("%w: %w", ErrInvalidCandidateSignature, err)
	}
	return verifyPayloadProgression(previous.Payload, candidate.Payload)
}

// VerifyMonotonicProgression verifies both M-of-N quorum checkpoints FIRST,
// then enforces monotonic progression and constant-time non-equivocation.
func (q *Ed25519QuorumVerifier) VerifyMonotonicProgression(previous, candidate QuorumCheckpoint) error {
	return VerifyQuorumProgression(previous, candidate, q)
}

// VerifyQuorumProgression verifies both M-of-N quorum checkpoints FIRST, then
// enforces CPS-013 §6.4 invariants, monotonicity, and constant-time
// non-equivocation.
func VerifyQuorumProgression(previous, candidate QuorumCheckpoint, quorum *Ed25519QuorumVerifier) error {
	if quorum == nil {
		return fmt.Errorf("%w: nil quorum verifier", ErrInvalidPreviousQuorum)
	}
	if _, err := quorum.Verify(previous); err != nil {
		return fmt.Errorf("%w: %w", ErrInvalidPreviousQuorum, err)
	}
	if _, err := quorum.Verify(candidate); err != nil {
		return fmt.Errorf("%w: %w", ErrInvalidCandidateQuorum, err)
	}
	return verifyPayloadProgression(previous.Payload, candidate.Payload)
}

// StateCheckpointPayload extends CPS-013 checkpoints under domain
// "circula.state.checkpoint.v1\n" to bind full StateCommitment Merkle roots,
// DomainContext (ProtocolVersion, InstanceID, NetworkID), and backup sequence
// under strict Ed25519 single-signer or M-of-N quorum signatures.
type StateCheckpointPayload struct {
	Context        DomainContext `json:"context"`
	LedgerSeq      int64         `json:"ledger_seq"`
	AuditSeq       int64         `json:"audit_seq"`
	AuditHash      string        `json:"audit_hash"`
	BackupSeq      int64         `json:"backup_seq"`
	CreatedAtMs    int64         `json:"created_at_ms"`
	AccountCount   int64         `json:"account_count"`
	EntryCount     int64         `json:"entry_count"`
	AccountsRoot   string        `json:"accounts_root"`
	EntriesRoot    string        `json:"entries_root"`
	AuditRoot      string        `json:"audit_root"`
	CommitmentHash string        `json:"commitment_hash"`
}

// SignedStateCheckpoint is a single-signer envelope over StateCheckpointPayload.
type SignedStateCheckpoint struct {
	Payload      StateCheckpointPayload `json:"payload"`
	SignerID     string                 `json:"signer_id"`
	SignatureHex string                 `json:"signature_hex"`
}

// QuorumStateCheckpoint is an M-of-N threshold envelope over StateCheckpointPayload.
type QuorumStateCheckpoint struct {
	Payload      StateCheckpointPayload  `json:"payload"`
	Attestations []CheckpointAttestation `json:"attestations"`
}

// NewStateCheckpointPayload constructs a validated StateCheckpointPayload from
// a StateCommitment plus monotonic backupSeq and informational createdAtMs.
func NewStateCheckpointPayload(c *StateCommitment, backupSeq, createdAtMs int64) (StateCheckpointPayload, error) {
	if c == nil {
		return StateCheckpointPayload{}, fmt.Errorf("%w: nil state commitment", ErrCommitmentMismatch)
	}
	p := StateCheckpointPayload{
		Context:        c.DomainContext(),
		LedgerSeq:      c.LedgerSeq,
		AuditSeq:       c.AuditSeq,
		AuditHash:      c.AuditHash,
		BackupSeq:      backupSeq,
		CreatedAtMs:    createdAtMs,
		AccountCount:   c.AccountCount,
		EntryCount:     c.EntryCount,
		AccountsRoot:   c.AccountsRoot,
		EntriesRoot:    c.EntriesRoot,
		AuditRoot:      c.AuditRoot,
		CommitmentHash: c.CommitmentHash,
	}
	if err := ValidateStateCheckpointInvariants(p); err != nil {
		return StateCheckpointPayload{}, err
	}
	return p, nil
}

// StateCommitment projects the bound StateCommitment out of p.
func (p StateCheckpointPayload) StateCommitment() *StateCommitment {
	return &StateCommitment{
		ProtocolVersion: p.Context.ProtocolVersion,
		InstanceID:      p.Context.InstanceID,
		NetworkID:       p.Context.NetworkID,
		LedgerSeq:       p.LedgerSeq,
		AuditSeq:        p.AuditSeq,
		AuditHash:       p.AuditHash,
		AccountCount:    p.AccountCount,
		EntryCount:      p.EntryCount,
		AccountsRoot:    p.AccountsRoot,
		EntriesRoot:     p.EntriesRoot,
		AuditRoot:       p.AuditRoot,
		CommitmentHash:  p.CommitmentHash,
	}
}

// NewQuorumStateCheckpoint creates an empty QuorumStateCheckpoint for payload.
func NewQuorumStateCheckpoint(payload StateCheckpointPayload) QuorumStateCheckpoint {
	return QuorumStateCheckpoint{
		Payload:      payload,
		Attestations: make([]CheckpointAttestation, 0),
	}
}

// PushSigned appends signed's attestation after confirming exact payload equality.
func (q *QuorumStateCheckpoint) PushSigned(signed SignedStateCheckpoint) error {
	if signed.Payload != q.Payload {
		return ErrPayloadMismatch
	}
	q.Attestations = append(q.Attestations, CheckpointAttestation{
		SignerID:     signed.SignerID,
		SignatureHex: signed.SignatureHex,
	})
	return nil
}

// CanonicalStateCheckpointBytes encodes p under DomainStateCheckpointV1 with
// length-prefixed canonical binary framing.
func CanonicalStateCheckpointBytes(p StateCheckpointPayload) []byte {
	capHint := len(DomainStateCheckpointV1) +
		24 + len(p.Context.ProtocolVersion) + len(p.Context.InstanceID) + len(p.Context.NetworkID) +
		48 + 8 + len(p.AuditHash) +
		32 + len(p.AccountsRoot) + len(p.EntriesRoot) + len(p.AuditRoot) + len(p.CommitmentHash)
	out := make([]byte, 0, capHint)
	out = append(out, DomainStateCheckpointV1...)
	out = AppendDomainContext(out, p.Context)
	out = AppendInt64(out, p.LedgerSeq)
	out = AppendInt64(out, p.AuditSeq)
	out = AppendString(out, p.AuditHash)
	out = AppendInt64(out, p.BackupSeq)
	out = AppendInt64(out, p.CreatedAtMs)
	out = AppendInt64(out, p.AccountCount)
	out = AppendInt64(out, p.EntryCount)
	out = AppendString(out, p.AccountsRoot)
	out = AppendString(out, p.EntriesRoot)
	out = AppendString(out, p.AuditRoot)
	out = AppendString(out, p.CommitmentHash)
	return out
}

// ValidateStateCheckpointInvariants enforces DomainContext validity,
// non-negative sequences/counts, canonical audit_hash state, valid 64-hex roots,
// and exact self-consistency of CommitmentHash over the embedded commitment fields.
func ValidateStateCheckpointInvariants(p StateCheckpointPayload) error {
	if err := p.Context.Validate(); err != nil {
		return err
	}
	if p.AuditSeq < 0 {
		return fmt.Errorf("%w: audit_seq=%d", ErrNegativeSequence, p.AuditSeq)
	}
	if p.LedgerSeq < 0 {
		return fmt.Errorf("%w: ledger_seq=%d", ErrNegativeSequence, p.LedgerSeq)
	}
	if p.BackupSeq < 0 {
		return fmt.Errorf("%w: backup_seq=%d", ErrNegativeSequence, p.BackupSeq)
	}
	if p.AccountCount < 0 {
		return fmt.Errorf("%w: account_count=%d", ErrNegativeSequence, p.AccountCount)
	}
	if p.EntryCount < 0 {
		return fmt.Errorf("%w: entry_count=%d", ErrNegativeSequence, p.EntryCount)
	}
	if (p.AuditSeq == 0) != (p.AuditHash == "") {
		return ErrInvalidAuditHashState
	}
	if p.AuditSeq > 0 && !isValidLowerHex64(p.AuditHash) {
		return fmt.Errorf("%w: malformed 64-hex audit_hash", ErrInvalidAuditHashState)
	}
	if err := validateStateCommitmentShape(*p.StateCommitment()); err != nil {
		return err
	}
	return nil
}

func verifyStatePayloadProgression(previous, candidate StateCheckpointPayload) error {
	if err := ValidateStateCheckpointInvariants(previous); err != nil {
		return err
	}
	if err := ValidateStateCheckpointInvariants(candidate); err != nil {
		return err
	}
	if previous.Context.ProtocolVersion != candidate.Context.ProtocolVersion {
		return fmt.Errorf("%w: previous %q, candidate %q",
			ErrProtocolVersionMismatch, previous.Context.ProtocolVersion, candidate.Context.ProtocolVersion)
	}
	if previous.Context.InstanceID != candidate.Context.InstanceID {
		return fmt.Errorf("%w: previous %q, candidate %q",
			ErrCrossInstanceReplay, previous.Context.InstanceID, candidate.Context.InstanceID)
	}
	if previous.Context.NetworkID != candidate.Context.NetworkID {
		return fmt.Errorf("%w: previous %q, candidate %q",
			ErrNetworkIDMismatch, previous.Context.NetworkID, candidate.Context.NetworkID)
	}
	if candidate.AuditSeq < previous.AuditSeq {
		return fmt.Errorf("%w: %d -> %d", ErrAuditSeqRollback, previous.AuditSeq, candidate.AuditSeq)
	}
	if candidate.AuditSeq == previous.AuditSeq {
		if !EqualHexDigestConstantTime(previous.AuditHash, candidate.AuditHash) ||
			!EqualHexDigestConstantTime(previous.AuditRoot, candidate.AuditRoot) {
			return fmt.Errorf("%w: at audit_seq %d", ErrAuditHashEquivocation, candidate.AuditSeq)
		}
	}
	if candidate.LedgerSeq < previous.LedgerSeq {
		return fmt.Errorf("%w: %d -> %d", ErrLedgerSeqRollback, previous.LedgerSeq, candidate.LedgerSeq)
	}
	if candidate.EntryCount < previous.EntryCount {
		return fmt.Errorf("%w: %d -> %d", ErrEntryCountRollback, previous.EntryCount, candidate.EntryCount)
	}
	if candidate.LedgerSeq == previous.LedgerSeq {
		if candidate.EntryCount != previous.EntryCount ||
			!EqualHexDigestConstantTime(previous.EntriesRoot, candidate.EntriesRoot) {
			return fmt.Errorf("%w: entries root or count diverged at ledger_seq %d", ErrCommitmentEquivocation, candidate.LedgerSeq)
		}
	}
	if candidate.LedgerSeq == previous.LedgerSeq && candidate.AuditSeq == previous.AuditSeq {
		if candidate.AccountCount != previous.AccountCount ||
			!EqualHexDigestConstantTime(previous.AccountsRoot, candidate.AccountsRoot) ||
			!EqualHexDigestConstantTime(previous.CommitmentHash, candidate.CommitmentHash) {
			return fmt.Errorf("%w: commitment diverged at ledger_seq %d, audit_seq %d",
				ErrCommitmentEquivocation, candidate.LedgerSeq, candidate.AuditSeq)
		}
	}
	if candidate.BackupSeq < previous.BackupSeq {
		return fmt.Errorf("%w: %d -> %d", ErrBackupSeqRollback, previous.BackupSeq, candidate.BackupSeq)
	}
	return nil
}

// VerifyStateCheckpointProgression authenticates BOTH SignedStateCheckpoints
// FIRST, then enforces invariants, DomainContext equality, monotonic
// progression, and constant-time equivocation detection.
func VerifyStateCheckpointProgression(previous, candidate SignedStateCheckpoint, verifier StateCheckpointVerifier) error {
	if verifier == nil {
		return fmt.Errorf("%w: nil verifier", ErrInvalidPreviousSignature)
	}
	if err := verifier.VerifyStateCheckpoint(previous); err != nil {
		return fmt.Errorf("%w: %w", ErrInvalidPreviousSignature, err)
	}
	if err := verifier.VerifyStateCheckpoint(candidate); err != nil {
		return fmt.Errorf("%w: %w", ErrInvalidCandidateSignature, err)
	}
	return verifyStatePayloadProgression(previous.Payload, candidate.Payload)
}

// VerifyStateCheckpointProgression verifies both QuorumStateCheckpoints FIRST,
// then enforces invariants, DomainContext equality, monotonic progression, and
// constant-time equivocation detection.
func (q *Ed25519QuorumVerifier) VerifyStateCheckpointProgression(previous, candidate QuorumStateCheckpoint) error {
	return VerifyQuorumStateCheckpointProgression(previous, candidate, q)
}

// VerifyQuorumStateCheckpointProgression verifies both M-of-N
// QuorumStateCheckpoints FIRST, then enforces state progression invariants.
func VerifyQuorumStateCheckpointProgression(previous, candidate QuorumStateCheckpoint, quorum *Ed25519QuorumVerifier) error {
	if quorum == nil {
		return fmt.Errorf("%w: nil quorum verifier", ErrInvalidPreviousQuorum)
	}
	if _, err := quorum.VerifyStateCheckpoint(previous); err != nil {
		return fmt.Errorf("%w: %w", ErrInvalidPreviousQuorum, err)
	}
	if _, err := quorum.VerifyStateCheckpoint(candidate); err != nil {
		return fmt.Errorf("%w: %w", ErrInvalidCandidateQuorum, err)
	}
	return verifyStatePayloadProgression(previous.Payload, candidate.Payload)
}

// VerifySnapshotAgainstStateCheckpoint authenticates checkpoint FIRST, checks
// payload invariants, and verifies that snapshot recomputes the exact committed
// state (roots, counts, balances, zero-sum conservation, and DomainContext).
func VerifySnapshotAgainstStateCheckpoint(in LedgerSnapshotInput, checkpoint SignedStateCheckpoint, verifier StateCheckpointVerifier) error {
	if verifier == nil {
		return fmt.Errorf("%w: nil verifier", ErrInvalidSignature)
	}
	if err := verifier.VerifyStateCheckpoint(checkpoint); err != nil {
		return err
	}
	if err := ValidateStateCheckpointInvariants(checkpoint.Payload); err != nil {
		return err
	}
	return VerifyStateCommitment(in, checkpoint.Payload.StateCommitment())
}

// VerifySnapshotAgainstQuorumStateCheckpoint authenticates an M-of-N
// QuorumStateCheckpoint FIRST, checks payload invariants, and verifies in
// against the committed StateCommitment.
func VerifySnapshotAgainstQuorumStateCheckpoint(in LedgerSnapshotInput, checkpoint QuorumStateCheckpoint, quorum *Ed25519QuorumVerifier) (QuorumVerification, error) {
	if quorum == nil {
		return QuorumVerification{}, ErrInvalidThreshold
	}
	qv, err := quorum.VerifyStateCheckpoint(checkpoint)
	if err != nil {
		return QuorumVerification{}, err
	}
	if err := ValidateStateCheckpointInvariants(checkpoint.Payload); err != nil {
		return QuorumVerification{}, err
	}
	if err := VerifyStateCommitment(in, checkpoint.Payload.StateCommitment()); err != nil {
		return QuorumVerification{}, err
	}
	return qv, nil
}
