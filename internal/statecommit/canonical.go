package statecommit

import (
	"crypto/subtle"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"fmt"
)

// Domain separation and protocol version constants.
//
// All raw domain strings terminate with '\n' and are prefixed directly onto
// binary preimages (NOT length-prefixed) so different protocol objects can
// never collide across signing or hashing domains.
const (
	// ProtocolVersionV1 is the canonical v1 protocol version bound into
	// DomainContext for commitments, transitions, and state checkpoints.
	ProtocolVersionV1 = "1.0.0"

	// DomainCheckpointV1 is the normative CPS-013 §6.2 domain prefix for
	// externally signed single-scope checkpoints. It matches Rust
	// sdk/rust/crates/circula-crypto/src/checkpoint.rs byte-for-byte.
	DomainCheckpointV1 = "circula.checkpoint.v1\n"

	// DomainStateCommitmentV1 domain-separates canonical StateCommitment hashes.
	DomainStateCommitmentV1 = "circula.state.commitment.v1\n"

	// DomainLedgerTransitionV1 domain-separates LedgerTransition chain hashes.
	DomainLedgerTransitionV1 = "circula.ledger.transition.v1\n"

	// DomainStateCheckpointV1 domain-separates Ed25519 signatures over
	// StateCheckpointPayload envelopes binding full StateCommitment roots.
	DomainStateCheckpointV1 = "circula.state.checkpoint.v1\n"

	// DomainMerkleLeafV1 and DomainMerkleNodeV1 enforce RFC 6962 leaf/node
	// domain separation preventing second-preimage tree-structure attacks.
	DomainMerkleLeafV1 = byte(0x00)
	DomainMerkleNodeV1 = byte(0x01)

	// Sub-domain tags bound into Merkle leaf preimages so account, entry,
	// audit, and empty-tree digests occupy disjoint hash domains.
	MerkleDomainAccountV1 = "circula.merkle.account.v1\n"
	MerkleDomainEntryV1   = "circula.merkle.entry.v1\n"
	MerkleDomainAuditV1   = "circula.merkle.audit.v1\n"
	MerkleDomainEmptyV1   = "circula.merkle.empty.v1\n"
)

// ErrInvalidDomainContext indicates that a DomainContext omitted a mandatory
// binding field (ProtocolVersion or InstanceID).
var ErrInvalidDomainContext = errors.New("statecommit: invalid domain context")

// DomainContext binds commitments, transitions, and state checkpoints to a
// specific protocol version, deployment instance, and network scope to prevent
// cross-protocol, cross-instance, and cross-network replay or substitution.
//
// NetworkID may be empty ("") for platform-wide scope, matching CPS-013 §6.2.
type DomainContext struct {
	ProtocolVersion string `json:"protocol_version"`
	InstanceID      string `json:"instance_id"`
	NetworkID       string `json:"network_id"`
}

// Validate enforces that ProtocolVersion and InstanceID are non-empty.
func (c DomainContext) Validate() error {
	if c.ProtocolVersion == "" {
		return fmt.Errorf("%w: protocol_version must not be empty", ErrInvalidDomainContext)
	}
	if c.InstanceID == "" {
		return fmt.Errorf("%w: instance_id must not be empty", ErrInvalidDomainContext)
	}
	return nil
}

// AppendBytes appends U64_BE(len(b)) || b to dst.
// Length-prefixed framing eliminates delimiter injection and field-boundary
// ambiguity across all variable-length byte slices.
func AppendBytes(dst, b []byte) []byte {
	dst = binary.BigEndian.AppendUint64(dst, uint64(len(b))) //nolint:gosec // G115: len(b) is non-negative
	return append(dst, b...)
}

// AppendString appends U64_BE(len(s)) || UTF-8 bytes of s to dst.
func AppendString(dst []byte, s string) []byte {
	dst = binary.BigEndian.AppendUint64(dst, uint64(len(s))) //nolint:gosec // G115: len(s) is non-negative
	return append(dst, s...)
}

// AppendInt64 appends the 8-byte big-endian two's-complement encoding of v.
func AppendInt64(dst []byte, v int64) []byte {
	return binary.BigEndian.AppendUint64(dst, uint64(v)) //nolint:gosec // G115: canonical two's-complement bit pattern
}

// AppendUint64 appends the 8-byte big-endian encoding of v.
func AppendUint64(dst []byte, v uint64) []byte {
	return binary.BigEndian.AppendUint64(dst, v)
}

// AppendBool appends a single canonical byte (0x00 for false, 0x01 for true).
func AppendBool(dst []byte, v bool) []byte {
	if v {
		return append(dst, 0x01)
	}
	return append(dst, 0x00)
}

// AppendDomainContext appends length-prefixed ProtocolVersion, InstanceID, and
// NetworkID fields in canonical order.
func AppendDomainContext(dst []byte, ctx DomainContext) []byte {
	dst = AppendString(dst, ctx.ProtocolVersion)
	dst = AppendString(dst, ctx.InstanceID)
	dst = AppendString(dst, ctx.NetworkID)
	return dst
}

// EqualBytesConstantTime compares two byte slices in constant time with respect
// to content (length mismatch returns false).
func EqualBytesConstantTime(a, b []byte) bool {
	return subtle.ConstantTimeCompare(a, b) == 1
}

// EqualHexDigestConstantTime compares two hex digest strings in constant time.
func EqualHexDigestConstantTime(a, b string) bool {
	return ConstantTimeEqualStrings(a, b)
}

// ConstantTimeEqualStrings compares two strings in constant time with respect
// to content (length mismatch returns false).
func ConstantTimeEqualStrings(a, b string) bool {
	return subtle.ConstantTimeCompare([]byte(a), []byte(b)) == 1
}

// IsAllZeroBytes reports in constant time whether every byte in b is 0x00.
func IsAllZeroBytes(b []byte) bool {
	var acc byte
	for _, v := range b {
		acc |= v
	}
	return subtle.ConstantTimeByteEq(acc, 0) == 1
}

// IsLowerHex64 reports whether s is exactly 64 lowercase hexadecimal
// characters (the canonical representation of a 32-byte SHA-256 digest).
func IsLowerHex64(s string) bool {
	if len(s) != 64 {
		return false
	}
	for i := 0; i < 64; i++ {
		c := s[i]
		isDigit := c >= '0' && c <= '9'
		isHexLower := c >= 'a' && c <= 'f'
		if !isDigit && !isHexLower {
			return false
		}
	}
	return true
}

// DecodeStrictLowerHex decodes a lowercase-only hexadecimal string of exact
// decoded byte length expectedBytes. Uppercase hex characters are rejected.
func DecodeStrictLowerHex(s string, expectedBytes int) ([]byte, error) {
	if expectedBytes < 0 || len(s) != expectedBytes*2 {
		return nil, errors.New("statecommit: invalid hex length")
	}
	for i := 0; i < len(s); i++ {
		c := s[i]
		if (c < '0' || c > '9') && (c < 'a' || c > 'f') {
			return nil, errors.New("statecommit: non-canonical hex character")
		}
	}
	out := make([]byte, expectedBytes)
	if _, err := hex.Decode(out, []byte(s)); err != nil {
		return nil, err
	}
	return out, nil
}

func isValidLowerHex64(s string) bool {
	return IsLowerHex64(s)
}
