package disclosure

import (
	"crypto/ed25519"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"fmt"
	"sync"
)

// BundleDomainV1 is the raw domain separation prefix prepended to the canonical
// binary signing preimage of a circula.disclosure.v1 DisclosureBundle.
const BundleDomainV1 = "circula.disclosure.v1\n"

var (
	// ErrInvalidBundle indicates structural or framing invalidity in a DisclosureBundle.
	ErrInvalidBundle = errors.New("disclosure: invalid disclosure bundle")

	// ErrExpiredBundle indicates verification occurred after ExpiresAtMs.
	ErrExpiredBundle = errors.New("disclosure: bundle has expired")

	// ErrBundleNotYetValid indicates verification occurred before IssuedAtMs.
	ErrBundleNotYetValid = errors.New("disclosure: bundle is not yet valid")

	// ErrAudienceMismatch indicates bundle.Audience did not match expected verifier audience.
	ErrAudienceMismatch = errors.New("disclosure: bundle audience mismatch")

	// ErrNetworkCommitmentMismatch indicates bundle.NetworkCommitmentID did not match expected scope.
	ErrNetworkCommitmentMismatch = errors.New("disclosure: network commitment mismatch")

	// ErrIssuerMismatch indicates bundle.IssuerID did not match expected issuer.
	ErrIssuerMismatch = errors.New("disclosure: issuer ID mismatch")

	// ErrCommitmentMismatch indicates a disclosed field's value/salt did not match its commitment.
	ErrCommitmentMismatch = errors.New("disclosure: disclosed field commitment mismatch")
)

// DisclosureBundle is a cryptographically authenticated, audience-bound,
// selective disclosure artifact conforming to circula.disclosure.v1.
type DisclosureBundle struct {
	SchemaVersion       string                    `json:"schema_version"`
	ProtocolVersion     string                    `json:"protocol_version"`
	NetworkCommitmentID string                    `json:"network_commitment_id"`
	Purpose             DisclosurePurpose         `json:"purpose"`
	Audience            string                    `json:"audience"`
	IssuedAtMs          int64                     `json:"issued_at_ms"`
	ExpiresAtMs         int64                     `json:"expires_at_ms"`
	Nonce               string                    `json:"nonce"`
	PublicContext       PublicVerificationContext `json:"public_context"`
	FieldsRoot          string                    `json:"fields_root"`
	DisclosedFields     []DisclosedField          `json:"disclosed_fields"`
	IssuerID            string                    `json:"issuer_id"`
	SignatureHex        string                    `json:"signature_hex"`
}

// VerifyBundleOptions defines the expected verification context for VerifyBundle.
type VerifyBundleOptions struct {
	ExpectedAudience            string
	ExpectedNetworkCommitmentID string
	ExpectedIssuerID            string
	NowMs                       int64
	PublicKey                   [ed25519.PublicKeySize]byte
}

// BundleSigner signs circula.disclosure.v1 bundles with Ed25519 and supports
// explicit Close() zeroization of its private key buffer via clear().
type BundleSigner struct {
	mu       sync.RWMutex
	issuerID string
	priv     ed25519.PrivateKey
	pub      [ed25519.PublicKeySize]byte
	closed   bool
}

// NewBundleSigner derives an Ed25519 BundleSigner from a 32-byte seed.
func NewBundleSigner(issuerID string, seed []byte) (*BundleSigner, error) {
	if issuerID == "" || len(issuerID) > 128 || hasControlChars(issuerID) {
		return nil, errors.New("disclosure: issuerID must be 1..128 chars without control characters")
	}
	if len(seed) != ed25519.SeedSize {
		return nil, ErrInvalidSeed
	}
	if isAllZeroBytes(seed) {
		return nil, ErrWeakSalt
	}
	seedCopy := make([]byte, ed25519.SeedSize)
	copy(seedCopy, seed)
	priv := ed25519.NewKeyFromSeed(seedCopy)
	clear(seedCopy)

	pubBytes := priv.Public().(ed25519.PublicKey)
	if err := ValidateEd25519PublicKey(pubBytes); err != nil {
		clear(priv)
		return nil, err
	}
	var pubArr [ed25519.PublicKeySize]byte
	copy(pubArr[:], pubBytes)

	return &BundleSigner{
		issuerID: issuerID,
		priv:     priv,
		pub:      pubArr,
	}, nil
}

// IssuerID returns the signer's stable issuer identifier.
func (s *BundleSigner) IssuerID() string {
	return s.issuerID
}

// PublicKey returns a copy of the signer's 32-byte Ed25519 public key.
func (s *BundleSigner) PublicKey() [ed25519.PublicKeySize]byte {
	return s.pub
}

// PublicKeyHex returns the lowercase 64-hex encoding of the signer's public key.
func (s *BundleSigner) PublicKeyHex() string {
	return hex.EncodeToString(s.pub[:])
}

// String returns a redacted representation that never prints private key bytes.
func (s *BundleSigner) String() string {
	return fmt.Sprintf("BundleSigner{issuer_id:%q, public_key:%s, private_key:[REDACTED]}", s.issuerID, s.PublicKeyHex())
}

// Close zeroizes the signer's private key buffer using clear() and permanently
// disables further signing. Note that Go's GC cannot guarantee scrubbing of
// transient stack/heap copies created inside stdlib routines (documented under TA-3).
func (s *BundleSigner) Close() {
	s.mu.Lock()
	defer s.mu.Unlock()
	clear(s.priv)
	s.priv = nil
	s.closed = true
}

// SignBundle validates bundle fail-closed (fields, salts, commitments, Merkle
// inclusion proofs, window, nonce, and public context) and returns a signed
// deep copy carrying IssuerID and SignatureHex.
func (s *BundleSigner) SignBundle(bundle *DisclosureBundle) (*DisclosureBundle, error) {
	if bundle == nil {
		return nil, ErrInvalidBundle
	}
	out := cloneBundle(bundle)
	out.IssuerID = s.issuerID
	out.SignatureHex = ""

	if err := validateBundleStructureAndProofs(out); err != nil {
		return nil, err
	}
	preimage, err := CanonicalBundleSigningBytes(out)
	if err != nil {
		return nil, err
	}

	s.mu.RLock()
	defer s.mu.RUnlock()
	if s.closed || len(s.priv) != ed25519.PrivateKeySize {
		return nil, ErrSignerClosed
	}
	sig := ed25519.Sign(s.priv, preimage)
	out.SignatureHex = hex.EncodeToString(sig)
	return out, nil
}

// CanonicalBundleSigningBytes encodes the canonical length-prefixed binary
// signing preimage for bundle:
//
//	"circula.disclosure.v1\n"
//	|| lp(protocol_version)
//	|| lp(network_commitment_id)
//	|| lp(purpose)
//	|| lp(audience)
//	|| I64_BE(issued_at_ms)
//	|| I64_BE(expires_at_ms)
//	|| lp(nonce)
//	|| lp(public_context.protocol_version)
//	|| lp(public_context.network_commitment_id)
//	|| I64_BE(public_context.ledger_seq)
//	|| I64_BE(public_context.audit_seq)
//	|| lp(public_context.audit_hash)
//	|| lp(public_context.state_root)
//	|| U8(public_context.conservation_verified)
//	|| lp(fields_root)
//	|| U64_BE(len(disclosed_fields))
//	|| [lp(f.name) || lp(f.commitment) for f in sorted disclosed_fields]
func CanonicalBundleSigningBytes(bundle *DisclosureBundle) ([]byte, error) {
	if bundle == nil {
		return nil, ErrInvalidBundle
	}
	if err := checkSortedUniqueDisclosedFields(bundle.DisclosedFields); err != nil {
		return nil, err
	}
	buf := make([]byte, 0, 512)
	buf = append(buf, BundleDomainV1...)
	buf = appendLenPrefixedString(buf, bundle.ProtocolVersion)
	buf = appendLenPrefixedString(buf, bundle.NetworkCommitmentID)
	buf = appendLenPrefixedString(buf, string(bundle.Purpose))
	buf = appendLenPrefixedString(buf, bundle.Audience)
	buf = appendInt64BE(buf, bundle.IssuedAtMs)
	buf = appendInt64BE(buf, bundle.ExpiresAtMs)
	buf = appendLenPrefixedString(buf, bundle.Nonce)

	// PublicVerificationContext fields in fixed canonical order.
	buf = appendLenPrefixedString(buf, bundle.PublicContext.ProtocolVersion)
	buf = appendLenPrefixedString(buf, bundle.PublicContext.NetworkCommitmentID)
	buf = appendInt64BE(buf, bundle.PublicContext.LedgerSeq)
	buf = appendInt64BE(buf, bundle.PublicContext.AuditSeq)
	buf = appendLenPrefixedString(buf, bundle.PublicContext.AuditHash)
	buf = appendLenPrefixedString(buf, bundle.PublicContext.StateRoot)
	if bundle.PublicContext.ConservationVerified {
		buf = append(buf, 1)
	} else {
		buf = append(buf, 0)
	}

	buf = appendLenPrefixedString(buf, bundle.FieldsRoot)
	buf = binary.BigEndian.AppendUint64(buf, uint64(len(bundle.DisclosedFields)))
	for _, f := range bundle.DisclosedFields {
		buf = appendLenPrefixedString(buf, f.Name)
		buf = appendLenPrefixedString(buf, f.Commitment)
	}
	return buf, nil
}

// VerifyBundle verifies a DisclosureBundle fail-closed against opts:
//   - strict Ed25519 public key and signature validation (rejecting non-canonical
//     y >= 2^255-19, all 8 small-order torsion keys/R points, and S >= L),
//   - protocol/schema versions, public context validity, and network commitment match,
//   - expected audience, expected issuer (if set), validity window (NowMs), and nonce,
//   - global forbidden-field denylist and purpose allowlist enforcement,
//   - per-field salted SHA-256 commitment recomputation (constant-time comparison),
//   - RFC 6962 Merkle inclusion proof verification against FieldsRoot.
func VerifyBundle(bundle *DisclosureBundle, opts VerifyBundleOptions) error {
	if bundle == nil {
		return ErrInvalidBundle
	}
	if err := ValidateEd25519PublicKey(opts.PublicKey[:]); err != nil {
		return err
	}
	if err := validateBundleHeaderAndContext(bundle); err != nil {
		return err
	}
	if _, err := decodeStrictLowerHex(opts.ExpectedNetworkCommitmentID, sha256.Size); err != nil {
		return fmt.Errorf("%w: invalid expected network commitment ID", ErrNetworkCommitmentMismatch)
	}
	if subtle.ConstantTimeCompare([]byte(bundle.NetworkCommitmentID), []byte(opts.ExpectedNetworkCommitmentID)) != 1 {
		return ErrNetworkCommitmentMismatch
	}
	if opts.ExpectedAudience == "" || subtle.ConstantTimeCompare([]byte(bundle.Audience), []byte(opts.ExpectedAudience)) != 1 {
		return ErrAudienceMismatch
	}
	if bundle.IssuerID == "" || len(bundle.IssuerID) > 128 || hasControlChars(bundle.IssuerID) {
		return fmt.Errorf("%w: invalid issuer_id", ErrInvalidBundle)
	}
	if opts.ExpectedIssuerID != "" && subtle.ConstantTimeCompare([]byte(bundle.IssuerID), []byte(opts.ExpectedIssuerID)) != 1 {
		return ErrIssuerMismatch
	}
	if opts.NowMs <= 0 {
		return fmt.Errorf("%w: verifier now_ms must be positive", ErrInvalidBundle)
	}
	if opts.NowMs < bundle.IssuedAtMs {
		return ErrBundleNotYetValid
	}
	if opts.NowMs > bundle.ExpiresAtMs {
		return ErrExpiredBundle
	}

	if err := validateDisclosedFieldsAndProofs(bundle); err != nil {
		return err
	}

	sigBytes, err := decodeStrictLowerHex(bundle.SignatureHex, ed25519.SignatureSize)
	if err != nil {
		return ErrInvalidSignature
	}
	preimage, err := CanonicalBundleSigningBytes(bundle)
	if err != nil {
		return err
	}
	return VerifyEd25519Strict(opts.PublicKey[:], preimage, sigBytes)
}

func validateBundleStructureAndProofs(bundle *DisclosureBundle) error {
	if err := validateBundleHeaderAndContext(bundle); err != nil {
		return err
	}
	return validateDisclosedFieldsAndProofs(bundle)
}

func validateBundleHeaderAndContext(bundle *DisclosureBundle) error {
	if bundle.SchemaVersion != ProtocolVersionV1 || bundle.ProtocolVersion != ProtocolVersionV1 {
		return fmt.Errorf("%w: unsupported schema/protocol version", ErrInvalidBundle)
	}
	if !bundle.Purpose.Valid() {
		return fmt.Errorf("%w: %q", ErrInvalidPurpose, bundle.Purpose)
	}
	if _, err := decodeStrictLowerHex(bundle.NetworkCommitmentID, sha256.Size); err != nil {
		return fmt.Errorf("%w: invalid network_commitment_id", ErrInvalidBundle)
	}
	if err := bundle.PublicContext.Validate(); err != nil {
		return err
	}
	if subtle.ConstantTimeCompare([]byte(bundle.PublicContext.NetworkCommitmentID), []byte(bundle.NetworkCommitmentID)) != 1 {
		return fmt.Errorf("%w: public_context.network_commitment_id mismatch", ErrNetworkCommitmentMismatch)
	}
	if bundle.Audience == "" || len(bundle.Audience) > 256 || hasControlChars(bundle.Audience) {
		return fmt.Errorf("%w: invalid audience", ErrInvalidBundle)
	}
	if bundle.IssuedAtMs <= 0 || bundle.ExpiresAtMs <= bundle.IssuedAtMs {
		return fmt.Errorf("%w: invalid validity window", ErrInvalidBundle)
	}
	if !isValidNonce(bundle.Nonce) {
		return fmt.Errorf("%w: invalid nonce", ErrInvalidBundle)
	}
	if _, err := decodeStrictLowerHex(bundle.FieldsRoot, sha256.Size); err != nil {
		return fmt.Errorf("%w: invalid fields_root", ErrInvalidBundle)
	}
	return nil
}

func checkSortedUniqueDisclosedFields(fields []DisclosedField) error {
	if len(fields) == 0 {
		return ErrEmptyFieldSet
	}
	if len(fields) > MaxCommittedFields {
		return fmt.Errorf("%w: too many disclosed fields", ErrInvalidBundle)
	}
	for i := 1; i < len(fields); i++ {
		if fields[i].Name == fields[i-1].Name {
			return fmt.Errorf("%w: %q", ErrDuplicateField, fields[i].Name)
		}
		if fields[i].Name < fields[i-1].Name {
			return fmt.Errorf("%w: disclosed_fields must be sorted ascending by name", ErrInvalidBundle)
		}
	}
	return nil
}

func validateDisclosedFieldsAndProofs(bundle *DisclosureBundle) error {
	if err := checkSortedUniqueDisclosedFields(bundle.DisclosedFields); err != nil {
		return err
	}
	expectedTotalLeaves := bundle.DisclosedFields[0].Proof.TotalLeaves
	if expectedTotalLeaves < len(bundle.DisclosedFields) || expectedTotalLeaves > MaxCommittedFields {
		return fmt.Errorf("%w: inconsistent total_leaves %d", ErrInvalidInclusionProof, expectedTotalLeaves)
	}
	prevLeafIndex := -1
	for _, f := range bundle.DisclosedFields {
		if err := ValidateDisclosedField(bundle.Purpose, f.Name); err != nil {
			return err
		}
		saltBytes, err := decodeStrictLowerHex(f.SaltHex, FieldSaltSize)
		if err != nil {
			return fmt.Errorf("%w: invalid salt_hex for %q", ErrInvalidSaltLength, f.Name)
		}
		if isAllZeroBytes(saltBytes) {
			return fmt.Errorf("%w: zero salt for %q", ErrWeakSalt, f.Name)
		}
		if _, err := decodeStrictLowerHex(f.Commitment, sha256.Size); err != nil {
			return fmt.Errorf("%w: invalid commitment hex for %q", ErrCommitmentMismatch, f.Name)
		}
		recomputed, err := CommitField(f.Name, f.Value, saltBytes)
		if err != nil {
			return err
		}
		if subtle.ConstantTimeCompare([]byte(recomputed), []byte(f.Commitment)) != 1 {
			return fmt.Errorf("%w: field %q", ErrCommitmentMismatch, f.Name)
		}
		if f.Proof.TotalLeaves != expectedTotalLeaves {
			return fmt.Errorf("%w: mismatched total_leaves across disclosed fields", ErrInvalidInclusionProof)
		}
		if f.Proof.LeafIndex <= prevLeafIndex {
			return fmt.Errorf("%w: leaf_index must strictly increase with sorted field names", ErrInvalidInclusionProof)
		}
		prevLeafIndex = f.Proof.LeafIndex
		if err := VerifyFieldInclusion(f.Commitment, f.Proof, bundle.FieldsRoot); err != nil {
			return err
		}
	}
	return nil
}

func cloneBundle(b *DisclosureBundle) *DisclosureBundle {
	cp := *b
	if b.DisclosedFields != nil {
		cp.DisclosedFields = make([]DisclosedField, len(b.DisclosedFields))
		for i, f := range b.DisclosedFields {
			fc := f
			if f.Proof.AuditPath != nil {
				fc.Proof.AuditPath = append([]string(nil), f.Proof.AuditPath...)
			} else {
				fc.Proof.AuditPath = []string{}
			}
			cp.DisclosedFields[i] = fc
		}
	}
	return &cp
}
