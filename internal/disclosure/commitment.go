package disclosure

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"errors"
	"fmt"
	"math/bits"
	"sort"
	"strings"
)

const (
	// ProtocolVersionV1 identifies the Circula v1 selective disclosure protocol.
	ProtocolVersionV1 = "circula.disclosure.v1"

	// FieldCommitDomainV1 is the domain separation prefix for salted field commitments.
	FieldCommitDomainV1 = "circula.field.commit.v1\n"

	// LeafDomainV1 is the domain separation prefix inside RFC 6962-style Merkle leaves.
	LeafDomainV1 = "circula.disclosure.leaf.v1\n"

	// PseudonymDomainV1 is the domain separation prefix for audience-scoped pseudonyms.
	PseudonymDomainV1 = "circula.pseudonym.v1\n"

	// FieldSaltSize is the required byte length (256 bits) for field commitment salts.
	FieldSaltSize = 32

	// MinScopeKeySize is the minimum byte length (256 bits) for pseudonym scope keys.
	MinScopeKeySize = 32

	// MinNonceSize is the minimum length in bytes/characters for bundle replay nonces.
	MinNonceSize = 16

	// MaxNonceSize bounds replay nonce strings.
	MaxNonceSize = 128

	// MaxCommittedFields bounds the number of committed fields in one Merkle tree.
	MaxCommittedFields = 1024

	// MaxFieldValueBytes bounds individual disclosed field value length.
	MaxFieldValueBytes = 4096
)

var (
	// ErrInvalidFieldName indicates an empty or malformed field identifier.
	ErrInvalidFieldName = errors.New("disclosure: invalid field name")

	// ErrForbiddenField indicates a field on the unconditional global denylist.
	ErrForbiddenField = errors.New("disclosure: field is unconditionally forbidden")

	// ErrFieldNotAllowlisted indicates a field outside the purpose allowlist.
	ErrFieldNotAllowlisted = errors.New("disclosure: field is not allowlisted for purpose")

	// ErrInvalidPurpose indicates an unknown or empty DisclosurePurpose.
	ErrInvalidPurpose = errors.New("disclosure: invalid disclosure purpose")

	// ErrInvalidSaltLength indicates a salt whose length is not 32 bytes.
	ErrInvalidSaltLength = errors.New("disclosure: salt must be exactly 32 bytes")

	// ErrWeakSalt indicates an all-zero salt or zero-entropy key material.
	ErrWeakSalt = errors.New("disclosure: salt or key must not be all zeros")

	// ErrInvalidScopeKey indicates a pseudonym scope key shorter than 32 bytes or all zeros.
	ErrInvalidScopeKey = errors.New("disclosure: scope key must be at least 32 non-zero bytes")

	// ErrInvalidPublicContext indicates a malformed PublicVerificationContext.
	ErrInvalidPublicContext = errors.New("disclosure: invalid public verification context")

	// ErrEmptyFieldSet indicates an attempt to build a Merkle tree over zero fields.
	ErrEmptyFieldSet = errors.New("disclosure: at least one committed field is required")

	// ErrDuplicateField indicates duplicate field names in a committed or disclosed set.
	ErrDuplicateField = errors.New("disclosure: duplicate field name")

	// ErrFieldNotFound indicates a requested field is absent from the FieldTree.
	ErrFieldNotFound = errors.New("disclosure: field not found in tree")

	// ErrInvalidInclusionProof indicates a malformed or failing RFC 6962 inclusion proof.
	ErrInvalidInclusionProof = errors.New("disclosure: invalid Merkle inclusion proof")
)

// DisclosurePurpose constrains which fields may be disclosed and which
// authorization policy governs issuance.
type DisclosurePurpose string

const (
	// PurposeBalanceAttestation discloses minimal balance/credit-limit proof for a subject.
	PurposeBalanceAttestation DisclosurePurpose = "balance_attestation"

	// PurposeSingleTradeProof discloses minimal fields of one completed trade.
	PurposeSingleTradeProof DisclosurePurpose = "single_trade_proof"

	// PurposeAuditInclusionProof discloses metadata-only audit event inclusion.
	PurposeAuditInclusionProof DisclosurePurpose = "audit_inclusion_proof"

	// PurposeConservationProof discloses strictly aggregate zero-sum verification flags/counts.
	PurposeConservationProof DisclosurePurpose = "conservation_proof"

	// PurposeAuthorizedComplianceMinimal discloses minimal structured ledger/audit fields
	// under active network administrator MFA + conflict + dual-control authorization.
	PurposeAuthorizedComplianceMinimal DisclosurePurpose = "authorized_compliance_minimal"
)

// Valid reports whether p is one of the recognized DisclosurePurpose constants.
func (p DisclosurePurpose) Valid() bool {
	_, ok := purposeAllowlists[p]
	return ok
}

// globalForbiddenFields enumerates sensitive or correlating field names that
// are unconditionally rejected across all purposes (fail-closed).
var globalForbiddenFields = map[string]struct{}{
	"password_hash":    {},
	"mfa_secret":       {},
	"recovery_code":    {},
	"session_token":    {},
	"api_token":        {},
	"email":            {},
	"phone":            {},
	"ip_address":       {},
	"request_id":       {},
	"idem_ref":         {},
	"activity_signals": {},
	"raw_person_id":    {},
}

// purposeAllowlists defines the strict data-minimization field allowlist for
// each DisclosurePurpose. No field outside the allowlist may be disclosed.
var purposeAllowlists = map[DisclosurePurpose]map[string]struct{}{
	PurposeBalanceAttestation: {
		"pseudonym":       {},
		"balance":         {},
		"effective_limit": {},
		"ledger_seq":      {},
		"as_of_ms":        {},
	},
	PurposeSingleTradeProof: {
		"trade_ref":              {},
		"pseudonym":              {},
		"counterparty_pseudonym": {},
		"amount":                 {},
		"unit_code":              {},
		"status":                 {},
		"ledger_seq":             {},
		"completed_at_ms":        {},
	},
	PurposeAuditInclusionProof: {
		"audit_seq":         {},
		"audit_hash":        {},
		"prev_hash":         {},
		"action":            {},
		"target_type":       {},
		"occurred_at_ms":    {},
		"subject_pseudonym": {},
	},
	PurposeConservationProof: {
		"network_commitment_id": {},
		"ledger_seq":            {},
		"account_count":         {},
		"entry_count":           {},
		"net_sum_zero":          {},
		"limits_verified":       {},
		"audit_chain_verified":  {},
		"as_of_ms":              {},
	},
	PurposeAuthorizedComplianceMinimal: {
		"pseudonym":       {},
		"trade_ref":       {},
		"amount":          {},
		"unit_code":       {},
		"status":          {},
		"ledger_seq":      {},
		"completed_at_ms": {},
		"audit_seq":       {},
		"audit_hash":      {},
		"action":          {},
		"occurred_at_ms":  {},
		"balance":         {},
		"effective_limit": {},
	},
}

// IsForbiddenField reports whether fieldName is on the unconditional global
// forbidden-field denylist (case- and whitespace-normalized fail-closed check).
func IsForbiddenField(fieldName string) bool {
	norm := strings.ToLower(strings.TrimSpace(fieldName))
	_, forbidden := globalForbiddenFields[norm]
	return forbidden
}

// ForbiddenFields returns a sorted copy of the unconditional global denylist.
func ForbiddenFields() []string {
	out := make([]string, 0, len(globalForbiddenFields))
	for k := range globalForbiddenFields {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

// AllowedFieldsForPurpose returns a sorted copy of the allowlisted field names
// for purpose, or nil if purpose is invalid.
func AllowedFieldsForPurpose(purpose DisclosurePurpose) []string {
	allow, ok := purposeAllowlists[purpose]
	if !ok {
		return nil
	}
	out := make([]string, 0, len(allow))
	for k := range allow {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

// IsFieldAllowedForPurpose reports whether fieldName is valid, not globally
// forbidden, and explicitly present in purpose's data-minimization allowlist.
func IsFieldAllowedForPurpose(purpose DisclosurePurpose, fieldName string) bool {
	return ValidateDisclosedField(purpose, fieldName) == nil
}

// ValidateDisclosedField validates fieldName against the global denylist,
// canonical field-name syntax, and the strict allowlist for purpose.
func ValidateDisclosedField(purpose DisclosurePurpose, fieldName string) error {
	if IsForbiddenField(fieldName) {
		return fmt.Errorf("%w: %q", ErrForbiddenField, fieldName)
	}
	if !isValidFieldName(fieldName) {
		return fmt.Errorf("%w: %q", ErrInvalidFieldName, fieldName)
	}
	allow, ok := purposeAllowlists[purpose]
	if !ok {
		return fmt.Errorf("%w: %q", ErrInvalidPurpose, purpose)
	}
	if _, permitted := allow[fieldName]; !permitted {
		return fmt.Errorf("%w: %q for purpose %q", ErrFieldNotAllowlisted, fieldName, purpose)
	}
	return nil
}

// isValidFieldName checks ^[a-z][a-z0-9_]{0,63}$.
func isValidFieldName(name string) bool {
	if len(name) == 0 || len(name) > 64 {
		return false
	}
	if name[0] < 'a' || name[0] > 'z' {
		return false
	}
	for i := 1; i < len(name); i++ {
		c := name[i]
		isLower := c >= 'a' && c <= 'z'
		isDigit := c >= '0' && c <= '9'
		if !isLower && !isDigit && c != '_' {
			return false
		}
	}
	return true
}

// PublicVerificationContext carries ONLY public verification metadata with
// zero member names, zero raw counterparty IDs, zero notes, and zero individual
// member balances.
type PublicVerificationContext struct {
	ProtocolVersion      string `json:"protocol_version"`
	NetworkCommitmentID  string `json:"network_commitment_id"`
	LedgerSeq            int64  `json:"ledger_seq"`
	AuditSeq             int64  `json:"audit_seq"`
	AuditHash            string `json:"audit_hash"`
	StateRoot            string `json:"state_root"`
	ConservationVerified bool   `json:"conservation_verified"`
}

// Validate checks that PublicVerificationContext contains well-formed,
// non-identifying public verification evidence.
func (c PublicVerificationContext) Validate() error {
	if c.ProtocolVersion != ProtocolVersionV1 {
		return fmt.Errorf("%w: unsupported protocol_version %q", ErrInvalidPublicContext, c.ProtocolVersion)
	}
	if _, err := decodeStrictLowerHex(c.NetworkCommitmentID, sha256.Size); err != nil {
		return fmt.Errorf("%w: network_commitment_id must be 64 lowercase hex", ErrInvalidPublicContext)
	}
	if c.LedgerSeq < 0 {
		return fmt.Errorf("%w: negative ledger_seq", ErrInvalidPublicContext)
	}
	if c.AuditSeq < 0 {
		return fmt.Errorf("%w: negative audit_seq", ErrInvalidPublicContext)
	}
	if c.AuditSeq == 0 {
		if c.AuditHash != "" {
			return fmt.Errorf("%w: audit_hash must be empty when audit_seq is 0", ErrInvalidPublicContext)
		}
	} else {
		if _, err := decodeStrictLowerHex(c.AuditHash, sha256.Size); err != nil {
			return fmt.Errorf("%w: audit_hash must be 64 lowercase hex when audit_seq > 0", ErrInvalidPublicContext)
		}
	}
	if _, err := decodeStrictLowerHex(c.StateRoot, sha256.Size); err != nil {
		return fmt.Errorf("%w: state_root must be 64 lowercase hex", ErrInvalidPublicContext)
	}
	return nil
}

// GenerateSalt generates a 32-byte cryptographically random salt from crypto/rand.
func GenerateSalt() ([]byte, error) {
	salt := make([]byte, FieldSaltSize)
	if _, err := rand.Read(salt); err != nil {
		return nil, fmt.Errorf("disclosure: CSPRNG failure: %w", err)
	}
	if isAllZeroBytes(salt) {
		return nil, ErrWeakSalt
	}
	return salt, nil
}

// CommitField computes the domain-separated salted SHA-256 commitment for one
// field:
//
//	SHA-256("circula.field.commit.v1\n"
//	  || U64_BE(len(fieldName)) || fieldName
//	  || U64_BE(len(value))     || value
//	  || U64_BE(len(salt))      || salt)
//
// It requires len(salt) == 32 (non-zero) and unconditionally rejects fields on
// the global forbidden-field denylist.
func CommitField(fieldName, value string, salt []byte) (string, error) {
	if IsForbiddenField(fieldName) {
		return "", fmt.Errorf("%w: %q", ErrForbiddenField, fieldName)
	}
	if !isValidFieldName(fieldName) {
		return "", fmt.Errorf("%w: %q", ErrInvalidFieldName, fieldName)
	}
	if len(value) > MaxFieldValueBytes {
		return "", fmt.Errorf("disclosure: field value exceeds %d bytes", MaxFieldValueBytes)
	}
	if len(salt) != FieldSaltSize {
		return "", ErrInvalidSaltLength
	}
	if isAllZeroBytes(salt) {
		return "", ErrWeakSalt
	}
	return hex.EncodeToString(commitFieldRaw(fieldName, value, salt)), nil
}

func commitFieldRaw(fieldName, value string, salt []byte) []byte {
	buf := make([]byte, 0, len(FieldCommitDomainV1)+24+len(fieldName)+len(value)+len(salt))
	buf = append(buf, FieldCommitDomainV1...)
	buf = appendLenPrefixedString(buf, fieldName)
	buf = appendLenPrefixedString(buf, value)
	buf = appendLenPrefixed(buf, salt)
	sum := sha256.Sum256(buf)
	return sum[:]
}

// DeriveScopedPseudonym derives an audience-scoped pairwise pseudonym using
// HMAC-SHA256:
//
//	HMAC-SHA256(scopeKey,
//	  "circula.pseudonym.v1\n"
//	  || U64_BE(len(networkID)) || networkID
//	  || U64_BE(len(audience))  || audience
//	  || U64_BE(len(subjectID)) || subjectID)
//
// Distinct audiences receive cryptographically unlinkable 64-hex pseudonyms
// for the same subject without revealing raw UUIDv7 member or account IDs.
func DeriveScopedPseudonym(scopeKey []byte, networkID, audience, subjectID string) (string, error) {
	if len(scopeKey) < MinScopeKeySize || isAllZeroBytes(scopeKey) {
		return "", ErrInvalidScopeKey
	}
	if networkID == "" || hasControlChars(networkID) {
		return "", errors.New("disclosure: networkID must be non-empty without control characters")
	}
	if audience == "" || len(audience) > 256 || hasControlChars(audience) {
		return "", errors.New("disclosure: audience must be 1..256 chars without control characters")
	}
	if subjectID == "" || hasControlChars(subjectID) {
		return "", errors.New("disclosure: subjectID must be non-empty without control characters")
	}
	msg := make([]byte, 0, len(PseudonymDomainV1)+24+len(networkID)+len(audience)+len(subjectID))
	msg = append(msg, PseudonymDomainV1...)
	msg = appendLenPrefixedString(msg, networkID)
	msg = appendLenPrefixedString(msg, audience)
	msg = appendLenPrefixedString(msg, subjectID)

	mac := hmac.New(sha256.New, scopeKey)
	mac.Write(msg)
	return hex.EncodeToString(mac.Sum(nil)), nil
}

// FieldInput describes a plaintext field and its 32-byte salt to commit into a FieldTree.
type FieldInput struct {
	Name  string
	Value string
	Salt  []byte
}

// FieldCommitment describes an already-committed field name and its 64-hex commitment.
type FieldCommitment struct {
	Name       string
	Commitment string
}

// FieldInclusionProof proves that a committed field leaf at LeafIndex belongs
// to an RFC 6962-style SHA-256 Merkle tree of TotalLeaves leaves.
type FieldInclusionProof struct {
	LeafIndex   int      `json:"leaf_index"`
	TotalLeaves int      `json:"total_leaves"`
	AuditPath   []string `json:"audit_path"`
}

// DisclosedField is one selectively revealed field inside a DisclosureBundle.
type DisclosedField struct {
	Name       string              `json:"name"`
	Value      string              `json:"value"`
	SaltHex    string              `json:"salt_hex"`
	Commitment string              `json:"commitment"`
	Proof      FieldInclusionProof `json:"proof"`
}

type treeLeaf struct {
	name          string
	value         string
	saltHex       string
	hasPlaintext  bool
	commitmentHex string
	commitBytes   [sha256.Size]byte
	leafHash      [sha256.Size]byte
}

// FieldTree is an RFC 6962-style SHA-256 Merkle tree over sorted committed fields.
type FieldTree struct {
	leaves []treeLeaf
	index  map[string]int
	root   [sha256.Size]byte
}

// BuildFieldTree computes salted commitments for all fields, sorts them by
// field name ascending, and builds an RFC 6962-style SHA-256 Merkle tree.
func BuildFieldTree(fields []FieldInput) (*FieldTree, error) {
	if len(fields) == 0 {
		return nil, ErrEmptyFieldSet
	}
	if len(fields) > MaxCommittedFields {
		return nil, fmt.Errorf("disclosure: too many fields (%d > %d)", len(fields), MaxCommittedFields)
	}
	leaves := make([]treeLeaf, 0, len(fields))
	seen := make(map[string]struct{}, len(fields))
	for _, f := range fields {
		commitHex, err := CommitField(f.Name, f.Value, f.Salt)
		if err != nil {
			return nil, err
		}
		if _, dup := seen[f.Name]; dup {
			return nil, fmt.Errorf("%w: %q", ErrDuplicateField, f.Name)
		}
		seen[f.Name] = struct{}{}
		raw, err := hex.DecodeString(commitHex)
		if err != nil || len(raw) != sha256.Size {
			return nil, errors.New("disclosure: internal commitment decode error")
		}
		var commitArr [sha256.Size]byte
		copy(commitArr[:], raw)
		leaves = append(leaves, treeLeaf{
			name:          f.Name,
			value:         f.Value,
			saltHex:       hex.EncodeToString(f.Salt),
			hasPlaintext:  true,
			commitmentHex: commitHex,
			commitBytes:   commitArr,
			leafHash:      merkleLeafHash(commitArr[:]),
		})
	}
	return finishFieldTree(leaves), nil
}

// BuildFieldTreeFromCommitments builds an RFC 6962-style Merkle tree over
// pre-computed field commitments without requiring plaintext values or salts.
func BuildFieldTreeFromCommitments(commitments []FieldCommitment) (*FieldTree, error) {
	if len(commitments) == 0 {
		return nil, ErrEmptyFieldSet
	}
	if len(commitments) > MaxCommittedFields {
		return nil, fmt.Errorf("disclosure: too many fields (%d > %d)", len(commitments), MaxCommittedFields)
	}
	leaves := make([]treeLeaf, 0, len(commitments))
	seen := make(map[string]struct{}, len(commitments))
	for _, fc := range commitments {
		if IsForbiddenField(fc.Name) {
			return nil, fmt.Errorf("%w: %q", ErrForbiddenField, fc.Name)
		}
		if !isValidFieldName(fc.Name) {
			return nil, fmt.Errorf("%w: %q", ErrInvalidFieldName, fc.Name)
		}
		if _, dup := seen[fc.Name]; dup {
			return nil, fmt.Errorf("%w: %q", ErrDuplicateField, fc.Name)
		}
		seen[fc.Name] = struct{}{}
		raw, err := decodeStrictLowerHex(fc.Commitment, sha256.Size)
		if err != nil {
			return nil, fmt.Errorf("disclosure: invalid commitment hex for %q: %w", fc.Name, err)
		}
		var commitArr [sha256.Size]byte
		copy(commitArr[:], raw)
		leaves = append(leaves, treeLeaf{
			name:          fc.Name,
			commitmentHex: fc.Commitment,
			commitBytes:   commitArr,
			leafHash:      merkleLeafHash(commitArr[:]),
		})
	}
	return finishFieldTree(leaves), nil
}

func finishFieldTree(leaves []treeLeaf) *FieldTree {
	sort.Slice(leaves, func(i, j int) bool {
		return leaves[i].name < leaves[j].name
	})
	idx := make(map[string]int, len(leaves))
	hashes := make([][sha256.Size]byte, len(leaves))
	for i, l := range leaves {
		idx[l.name] = i
		hashes[i] = l.leafHash
	}
	return &FieldTree{
		leaves: leaves,
		index:  idx,
		root:   merkleTreeHash(hashes),
	}
}

// Root returns the 64-character lowercase hex RFC 6962 Merkle root (FieldsRoot).
func (t *FieldTree) Root() string {
	return hex.EncodeToString(t.root[:])
}

// Len returns the total number of committed leaves in the tree.
func (t *FieldTree) Len() int {
	return len(t.leaves)
}

// Commitment returns the 64-hex commitment for fieldName, if present.
func (t *FieldTree) Commitment(fieldName string) (string, bool) {
	i, ok := t.index[fieldName]
	if !ok {
		return "", false
	}
	return t.leaves[i].commitmentHex, true
}

// InclusionProof computes the RFC 6962 audit path proving fieldName's
// commitment is included in t.Root().
func (t *FieldTree) InclusionProof(fieldName string) (FieldInclusionProof, error) {
	i, ok := t.index[fieldName]
	if !ok {
		return FieldInclusionProof{}, fmt.Errorf("%w: %q", ErrFieldNotFound, fieldName)
	}
	hashes := make([][sha256.Size]byte, len(t.leaves))
	for j, l := range t.leaves {
		hashes[j] = l.leafHash
	}
	rawPath := merkleAuditPath(i, hashes)
	auditPath := make([]string, len(rawPath))
	for j, h := range rawPath {
		auditPath[j] = hex.EncodeToString(h[:])
	}
	return FieldInclusionProof{
		LeafIndex:   i,
		TotalLeaves: len(t.leaves),
		AuditPath:   auditPath,
	}, nil
}

// SelectDisclosedFields extracts a sorted, minimal subset of plaintext fields
// with RFC 6962 inclusion proofs for the specified DisclosurePurpose. Every
// selected field MUST pass the global denylist and purpose allowlist; omitted
// fields remain hidden behind t.Root().
func (t *FieldTree) SelectDisclosedFields(purpose DisclosurePurpose, fieldNames []string) ([]DisclosedField, error) {
	if !purpose.Valid() {
		return nil, fmt.Errorf("%w: %q", ErrInvalidPurpose, purpose)
	}
	if len(fieldNames) == 0 {
		return nil, ErrEmptyFieldSet
	}
	seen := make(map[string]struct{}, len(fieldNames))
	names := make([]string, 0, len(fieldNames))
	for _, name := range fieldNames {
		if err := ValidateDisclosedField(purpose, name); err != nil {
			return nil, err
		}
		if _, dup := seen[name]; dup {
			return nil, fmt.Errorf("%w: %q", ErrDuplicateField, name)
		}
		seen[name] = struct{}{}
		names = append(names, name)
	}
	sort.Strings(names)

	out := make([]DisclosedField, 0, len(names))
	for _, name := range names {
		idx, ok := t.index[name]
		if !ok {
			return nil, fmt.Errorf("%w: %q", ErrFieldNotFound, name)
		}
		leaf := t.leaves[idx]
		if !leaf.hasPlaintext {
			return nil, fmt.Errorf("disclosure: field %q has no plaintext/salt in commitment-only tree", name)
		}
		proof, err := t.InclusionProof(name)
		if err != nil {
			return nil, err
		}
		out = append(out, DisclosedField{
			Name:       leaf.name,
			Value:      leaf.value,
			SaltHex:    leaf.saltHex,
			Commitment: leaf.commitmentHex,
			Proof:      proof,
		})
	}
	return out, nil
}

// VerifyFieldInclusion verifies an RFC 6962-style SHA-256 inclusion proof for
// fieldCommitmentHex against expectedRootHex using constant-time root comparison.
func VerifyFieldInclusion(fieldCommitmentHex string, proof FieldInclusionProof, expectedRootHex string) error {
	commitBytes, err := decodeStrictLowerHex(fieldCommitmentHex, sha256.Size)
	if err != nil {
		return fmt.Errorf("%w: invalid field commitment hex", ErrInvalidInclusionProof)
	}
	expectedRoot, err := decodeStrictLowerHex(expectedRootHex, sha256.Size)
	if err != nil {
		return fmt.Errorf("%w: invalid expected root hex", ErrInvalidInclusionProof)
	}
	if proof.TotalLeaves < 1 || proof.TotalLeaves > MaxCommittedFields {
		return fmt.Errorf("%w: invalid total_leaves %d", ErrInvalidInclusionProof, proof.TotalLeaves)
	}
	if proof.LeafIndex < 0 || proof.LeafIndex >= proof.TotalLeaves {
		return fmt.Errorf("%w: leaf_index %d out of range [0, %d)", ErrInvalidInclusionProof, proof.LeafIndex, proof.TotalLeaves)
	}
	pathBytes := make([][sha256.Size]byte, len(proof.AuditPath))
	for i, hexHash := range proof.AuditPath {
		b, err := decodeStrictLowerHex(hexHash, sha256.Size)
		if err != nil {
			return fmt.Errorf("%w: invalid audit_path[%d]", ErrInvalidInclusionProof, i)
		}
		copy(pathBytes[i][:], b)
	}
	leafHash := merkleLeafHash(commitBytes)
	computed, err := verifyMerklePath(leafHash, proof.LeafIndex, proof.TotalLeaves, pathBytes)
	if err != nil {
		return err
	}
	if subtle.ConstantTimeCompare(computed[:], expectedRoot) != 1 {
		return fmt.Errorf("%w: computed root mismatch", ErrInvalidInclusionProof)
	}
	return nil
}

func merkleLeafHash(fieldCommitBytes []byte) [sha256.Size]byte {
	buf := make([]byte, 0, 1+len(LeafDomainV1)+len(fieldCommitBytes))
	buf = append(buf, 0x00)
	buf = append(buf, LeafDomainV1...)
	buf = append(buf, fieldCommitBytes...)
	return sha256.Sum256(buf)
}

func merkleNodeHash(left, right [sha256.Size]byte) [sha256.Size]byte {
	var buf [1 + 2*sha256.Size]byte
	buf[0] = 0x01
	copy(buf[1:1+sha256.Size], left[:])
	copy(buf[1+sha256.Size:], right[:])
	return sha256.Sum256(buf[:])
}

// largestPowerOfTwoLessThan returns the largest k = 2^j such that k < n (n > 1).
func largestPowerOfTwoLessThan(n int) int {
	return 1 << (bits.Len(uint(n-1)) - 1) //nolint:gosec // n > 1 enforced by callers.
}

// merkleTreeHash implements RFC 6962 §2.1 MTH(D[0:n]) over pre-hashed leaves.
func merkleTreeHash(leaves [][sha256.Size]byte) [sha256.Size]byte {
	n := len(leaves)
	if n == 1 {
		return leaves[0]
	}
	k := largestPowerOfTwoLessThan(n)
	return merkleNodeHash(merkleTreeHash(leaves[:k]), merkleTreeHash(leaves[k:]))
}

// merkleAuditPath implements RFC 6962 §2.1.1 PATH(m, D[0:n]).
func merkleAuditPath(m int, leaves [][sha256.Size]byte) [][sha256.Size]byte {
	n := len(leaves)
	if n <= 1 {
		return nil
	}
	k := largestPowerOfTwoLessThan(n)
	if m < k {
		sub := merkleAuditPath(m, leaves[:k])
		return append(sub, merkleTreeHash(leaves[k:]))
	}
	sub := merkleAuditPath(m-k, leaves[k:])
	return append(sub, merkleTreeHash(leaves[:k]))
}

// verifyMerklePath reconstructs MTH(D[0:n]) from leafHash and PATH(m, D[0:n]),
// rejecting extra or missing path elements.
func verifyMerklePath(leafHash [sha256.Size]byte, m, n int, path [][sha256.Size]byte) ([sha256.Size]byte, error) {
	if n == 1 {
		if m != 0 || len(path) != 0 {
			return [sha256.Size]byte{}, fmt.Errorf("%w: unexpected audit_path length", ErrInvalidInclusionProof)
		}
		return leafHash, nil
	}
	if len(path) == 0 {
		return [sha256.Size]byte{}, fmt.Errorf("%w: truncated audit_path", ErrInvalidInclusionProof)
	}
	k := largestPowerOfTwoLessThan(n)
	sibling := path[len(path)-1]
	rest := path[:len(path)-1]
	if m < k {
		left, err := verifyMerklePath(leafHash, m, k, rest)
		if err != nil {
			return [sha256.Size]byte{}, err
		}
		return merkleNodeHash(left, sibling), nil
	}
	right, err := verifyMerklePath(leafHash, m-k, n-k, rest)
	if err != nil {
		return [sha256.Size]byte{}, err
	}
	return merkleNodeHash(sibling, right), nil
}
