package sdkbridge

import (
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"strings"

	"github.com/djshellshoxxx/circula/internal/domain"
	"github.com/djshellshoxxx/circula/internal/statecommit"
)

// Versioned protocol and artifact identifiers matching CPS-017 §1.2 and Rust crates.
const (
	DomainCheckpointV1           = statecommit.DomainCheckpointV1
	SchemaVerificationResultV1   = "circula.verification.result.v1"
	SchemaVerificationEvidenceV1 = "circula.verification.evidence.v1"
	SchemaCheckpointV1           = "circula.checkpoint.v1"
	BackupFormatV1               = 1
	BackupManifestHMACV2         = 2
	BackupDomainV2               = "circula-backup-v2\n"
	AnchorVersionV2              = 2
	CIRCBK1Magic                 = "CIRCBK1"
	EconInputVersionV2           = "econ.input.v2"
)

// CurrentProtocolVersion is the normative Circula wire protocol version (1.0.0).
var CurrentProtocolVersion = ProtocolVersion{Major: 1, Minor: 0, Patch: 0}

// Version and envelope errors.
var (
	ErrInvalidVersion      = errors.New("sdkbridge: invalid semantic protocol version")
	ErrIncompatibleVersion = errors.New("sdkbridge: incompatible protocol version")
	ErrInvalidEnvelope     = errors.New("sdkbridge: invalid wire envelope")
)

// ProtocolVersion mirrors sdk/rust/crates/circula-core/src/version.rs.
type ProtocolVersion struct {
	Major uint16 `json:"major"`
	Minor uint16 `json:"minor"`
	Patch uint16 `json:"patch"`
}

// String renders v as strict "MAJOR.MINOR.PATCH".
func (v ProtocolVersion) String() string {
	return fmt.Sprintf("%d.%d.%d", v.Major, v.Minor, v.Patch)
}

// ParseProtocolVersion strictly parses "MAJOR.MINOR.PATCH" ASCII with no
// whitespace, signs, or leading zeros on multi-digit components.
func ParseProtocolVersion(s string) (ProtocolVersion, error) {
	parts := strings.Split(s, ".")
	if len(parts) != 3 {
		return ProtocolVersion{}, fmt.Errorf("%w: %q", ErrInvalidVersion, s)
	}
	major, err := parseVersionComponent(parts[0])
	if err != nil {
		return ProtocolVersion{}, fmt.Errorf("%w: %q", ErrInvalidVersion, s)
	}
	minor, err := parseVersionComponent(parts[1])
	if err != nil {
		return ProtocolVersion{}, fmt.Errorf("%w: %q", ErrInvalidVersion, s)
	}
	patch, err := parseVersionComponent(parts[2])
	if err != nil {
		return ProtocolVersion{}, fmt.Errorf("%w: %q", ErrInvalidVersion, s)
	}
	return ProtocolVersion{Major: major, Minor: minor, Patch: patch}, nil
}

func parseVersionComponent(s string) (uint16, error) {
	if s == "" || (len(s) > 1 && s[0] == '0') || !allASCIIDigits(s) {
		return 0, ErrInvalidVersion
	}
	v, err := strconv.ParseUint(s, 10, 16)
	if err != nil {
		return 0, ErrInvalidVersion
	}
	return uint16(v), nil
}

// IsWireCompatible matches circula-core::version::ProtocolVersion::is_wire_compatible:
//   - For major 0, both major and minor must match exactly.
//   - For major >= 1, matching major versions are wire-compatible across minor/patch.
func (v ProtocolVersion) IsWireCompatible(peer ProtocolVersion) bool {
	if v.Major == 0 || peer.Major == 0 {
		return v.Major == 0 && peer.Major == 0 && v.Minor == peer.Minor
	}
	return v.Major == peer.Major
}

// Compare compares v against other returning -1, 0, or +1.
func (v ProtocolVersion) Compare(other ProtocolVersion) int {
	switch {
	case v.Major != other.Major:
		if v.Major < other.Major {
			return -1
		}
		return 1
	case v.Minor != other.Minor:
		if v.Minor < other.Minor {
			return -1
		}
		return 1
	case v.Patch != other.Patch:
		if v.Patch < other.Patch {
			return -1
		}
		return 1
	default:
		return 0
	}
}

// SatisfiesMinimum reports whether v is wire-compatible with and >= minSupported.
func (v ProtocolVersion) SatisfiesMinimum(minSupported ProtocolVersion) bool {
	return v.IsWireCompatible(minSupported) && v.Compare(minSupported) >= 0
}

// NegotiateVersion verifies wire compatibility between local and peer and that
// peer meets minSupported, returning the negotiated common version (min of local, peer).
func NegotiateVersion(local, peer, minSupported ProtocolVersion) (ProtocolVersion, error) {
	if !local.IsWireCompatible(peer) {
		return ProtocolVersion{}, fmt.Errorf("%w: local %s vs peer %s", ErrIncompatibleVersion, local, peer)
	}
	if !peer.SatisfiesMinimum(minSupported) {
		return ProtocolVersion{}, fmt.Errorf("%w: peer %s below minimum %s", ErrIncompatibleVersion, peer, minSupported)
	}
	if local.Compare(peer) <= 0 {
		return local, nil
	}
	return peer, nil
}

// TransactionWireRecord is the versioned, canonical CPS-017 / CPS-002 wire
// representation of a persisted Circula transaction. Monetary fields use
// canonical base-10 integer minor-unit strings.
type TransactionWireRecord struct {
	ProtocolVersion    string `json:"protocol_version"`
	NetworkID          string `json:"network_id"`
	ID                 string `json:"id"`
	Kind               string `json:"kind"`
	Status             string `json:"status"`
	PayerAccountID     string `json:"payer_account_id"`
	PayeeAccountID     string `json:"payee_account_id"`
	AmountMinor        string `json:"amount_minor"`
	ReversedTotalMinor string `json:"reversed_total_minor"`
	OriginalTxID       string `json:"original_tx_id,omitempty"`
	LedgerSeq          int64  `json:"ledger_seq"`
	CompletedAtMs      *int64 `json:"completed_at_ms,omitempty"`
}

// NewTransactionWireRecord converts a domain.Transaction into a validated
// canonical TransactionWireRecord using CurrentProtocolVersion.
func NewTransactionWireRecord(tx *domain.Transaction) (TransactionWireRecord, error) {
	if tx == nil {
		return TransactionWireRecord{}, fmt.Errorf("%w: nil transaction", ErrInvalidEnvelope)
	}
	var completedMs *int64
	if tx.CompletedAt != nil {
		ms := tx.CompletedAt.UnixMilli()
		completedMs = &ms
	}
	rec := TransactionWireRecord{
		ProtocolVersion:    CurrentProtocolVersion.String(),
		NetworkID:          tx.NetworkID,
		ID:                 tx.ID,
		Kind:               string(tx.Kind),
		Status:             string(tx.Status),
		PayerAccountID:     tx.PayerAccountID,
		PayeeAccountID:     tx.PayeeAccountID,
		AmountMinor:        FormatCanonicalMinor(tx.Amount),
		ReversedTotalMinor: FormatCanonicalMinor(tx.ReversedTotal),
		OriginalTxID:       tx.OriginalTxID,
		LedgerSeq:          tx.LedgerSeq,
		CompletedAtMs:      completedMs,
	}
	if err := rec.Validate(); err != nil {
		return TransactionWireRecord{}, err
	}
	return rec, nil
}

// Validate checks CPS-002 / CPS-017 invariants on rec, rejecting transient
// "accepted" status (CPS-002 §4.1), invalid kinds, non-canonical money strings,
// and reversals missing original_tx_id.
func (r TransactionWireRecord) Validate() error {
	ver, err := ParseProtocolVersion(r.ProtocolVersion)
	if err != nil {
		return err
	}
	if !CurrentProtocolVersion.IsWireCompatible(ver) {
		return fmt.Errorf("%w: transaction version %s", ErrIncompatibleVersion, ver)
	}
	if r.NetworkID == "" || r.ID == "" {
		return fmt.Errorf("%w: network_id and id must be non-empty", ErrInvalidEnvelope)
	}
	if r.PayerAccountID == "" || r.PayeeAccountID == "" {
		return fmt.Errorf("%w: payer_account_id and payee_account_id must be non-empty", ErrInvalidEnvelope)
	}
	switch domain.TxKind(r.Kind) {
	case domain.KindTrade, domain.KindReversal, domain.KindAdjustment, domain.KindGrant:
	default:
		return fmt.Errorf("%w: unknown tx kind %q", ErrInvalidEnvelope, r.Kind)
	}
	switch domain.TxStatus(r.Status) {
	case domain.TxProposed, domain.TxCompleted, domain.TxDeclined, domain.TxCancelled, domain.TxExpired, domain.TxDisputed, domain.TxReversed:
	case domain.TxAccepted:
		return fmt.Errorf("%w: transient status %q is never persisted", ErrInvalidEnvelope, r.Status)
	default:
		return fmt.Errorf("%w: unknown tx status %q", ErrInvalidEnvelope, r.Status)
	}
	if _, err := ParseCanonicalMinorString(r.AmountMinor, ProfilePositive); err != nil {
		return fmt.Errorf("%w: amount_minor: %v", ErrInvalidEnvelope, err)
	}
	if _, err := ParseCanonicalMinorString(r.ReversedTotalMinor, ProfileNonNegative); err != nil {
		return fmt.Errorf("%w: reversed_total_minor: %v", ErrInvalidEnvelope, err)
	}
	if domain.TxKind(r.Kind) == domain.KindReversal && r.OriginalTxID == "" {
		return fmt.Errorf("%w: reversal requires original_tx_id", ErrInvalidEnvelope)
	}
	if r.LedgerSeq < 0 {
		return fmt.Errorf("%w: ledger_seq must be non-negative", ErrInvalidEnvelope)
	}
	return nil
}

// MarshalCanonicalTransaction validates and marshals r as compact canonical JSON.
func MarshalCanonicalTransaction(r TransactionWireRecord) ([]byte, error) {
	if err := r.Validate(); err != nil {
		return nil, err
	}
	return json.Marshal(r)
}

// CheckpointPayloadWire matches docs/protocols/checkpoint-v1.schema.json
// #/$defs/CheckpointPayload, statecommit.CheckpointPayload, and Rust
// circula-crypto::checkpoint::CheckpointPayload byte-for-byte.
type CheckpointPayloadWire struct {
	NetworkID   string `json:"network_id"`
	AuditSeq    int64  `json:"audit_seq"`
	AuditHash   string `json:"audit_hash"`
	LedgerSeq   int64  `json:"ledger_seq"`
	BackupSeq   int64  `json:"backup_seq"`
	CreatedAtMs int64  `json:"created_at_ms"`
}

// CheckpointWireRecord matches checkpoint-v1.schema.json #/$defs/SignedCheckpoint.
type CheckpointWireRecord struct {
	Payload      CheckpointPayloadWire `json:"payload"`
	SignerID     string                `json:"signer_id"`
	SignatureHex string                `json:"signature_hex"`
}

// CheckpointAttestationWire matches checkpoint-v1.schema.json #/$defs/CheckpointAttestation.
type CheckpointAttestationWire struct {
	SignerID     string `json:"signer_id"`
	SignatureHex string `json:"signature_hex"`
}

// QuorumCheckpointWireRecord matches checkpoint-v1.schema.json #/$defs/QuorumCheckpoint.
type QuorumCheckpointWireRecord struct {
	Payload      CheckpointPayloadWire       `json:"payload"`
	Attestations []CheckpointAttestationWire `json:"attestations"`
}

// ValidateCheckpointPayloadWire enforces CPS-013 §6.4 payload invariants.
func ValidateCheckpointPayloadWire(p CheckpointPayloadWire) error {
	if p.AuditSeq < 0 || p.LedgerSeq < 0 || p.BackupSeq < 0 {
		return fmt.Errorf("%w: checkpoint sequences must be non-negative", ErrInvalidEnvelope)
	}
	if (p.AuditSeq == 0) != (p.AuditHash == "") {
		return fmt.Errorf("%w: audit_hash must be empty iff audit_seq == 0", ErrInvalidEnvelope)
	}
	return nil
}

// ValidateSignedCheckpointWire enforces checkpoint-v1.schema.json #/$defs/SignedCheckpoint rules.
func ValidateSignedCheckpointWire(cp CheckpointWireRecord) error {
	if err := ValidateCheckpointPayloadWire(cp.Payload); err != nil {
		return err
	}
	if cp.SignerID == "" {
		return fmt.Errorf("%w: signer_id must be non-empty", ErrInvalidEnvelope)
	}
	if !isLowerHexLen(cp.SignatureHex, 128) {
		return fmt.Errorf("%w: signature_hex must be 128 lowercase hex characters", ErrInvalidEnvelope)
	}
	return nil
}

// ValidateQuorumCheckpointWire enforces checkpoint-v1.schema.json #/$defs/QuorumCheckpoint rules.
func ValidateQuorumCheckpointWire(qc QuorumCheckpointWireRecord) error {
	if err := ValidateCheckpointPayloadWire(qc.Payload); err != nil {
		return err
	}
	seen := make(map[string]struct{}, len(qc.Attestations))
	for i, att := range qc.Attestations {
		if att.SignerID == "" {
			return fmt.Errorf("%w: attestation[%d] signer_id must be non-empty", ErrInvalidEnvelope, i)
		}
		if _, dup := seen[att.SignerID]; dup {
			return fmt.Errorf("%w: duplicate signer_id %q", ErrInvalidEnvelope, att.SignerID)
		}
		seen[att.SignerID] = struct{}{}
		if !isLowerHexLen(att.SignatureHex, 128) {
			return fmt.Errorf("%w: attestation[%d] signature_hex must be 128 lowercase hex characters", ErrInvalidEnvelope, i)
		}
	}
	return nil
}

// CheckpointEvalRequest builds the exact JSON input consumed by circula-wasm's
// verify_checkpoint_ed25519 operation.
type CheckpointEvalRequest struct {
	Op               string               `json:"op"`
	PublicKeyHex     string               `json:"public_key_hex"`
	ExpectedSignerID string               `json:"expected_signer_id,omitempty"`
	Checkpoint       CheckpointWireRecord `json:"checkpoint"`
}

// MarshalCheckpointEvalRequest produces the compact JSON request for circula-wasm.
func MarshalCheckpointEvalRequest(pubKeyHex, expectedSignerID string, cp statecommit.SignedCheckpoint) ([]byte, error) {
	wire := ExportSignedCheckpoint(cp)
	if err := ValidateSignedCheckpointWire(wire); err != nil {
		return nil, err
	}
	if !isLowerHexLen(pubKeyHex, 64) {
		return nil, fmt.Errorf("%w: public_key_hex must be 64 lowercase hex characters", ErrInvalidEnvelope)
	}
	return json.Marshal(CheckpointEvalRequest{
		Op:               "verify_checkpoint_ed25519",
		PublicKeyHex:     pubKeyHex,
		ExpectedSignerID: expectedSignerID,
		Checkpoint:       wire,
	})
}

func isLowerHexLen(s string, wantLen int) bool {
	if len(s) != wantLen {
		return false
	}
	for i := 0; i < len(s); i++ {
		c := s[i]
		if !((c >= '0' && c <= '9') || (c >= 'a' && c <= 'f')) {
			return false
		}
	}
	return true
}
