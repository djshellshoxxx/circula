package statecommit

import (
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"math"
	"slices"
)

// DomainCheckpointBundleV1 is the normative CPS-013 §6.5 raw domain separation
// tag for multi-scope aggregated witness bundles.
//
// This additive multi-scope witness wire format does NOT alter single-scope
// circula.checkpoint.v1 checkpoints (DomainCheckpointV1) or wire cmd/circula.
// Because its prefix is strictly disjoint from DomainCheckpointV1
// ("circula.checkpoint.v1\n") and DomainStateCheckpointV1
// ("circula.state.checkpoint.v1\n"), signatures produced over one domain cannot
// be replayed across the others.
const DomainCheckpointBundleV1 = "circula.checkpoint.bundle.v1\n"

var (
	// ErrInvalidBundlePayload indicates a CheckpointBundlePayload violated
	// structural CPS-013 §6.5 invariants (for example empty protocol_version).
	ErrInvalidBundlePayload = errors.New("statecommit: invalid checkpoint bundle payload")

	// ErrInvalidBundleDBID indicates db_id was neither valid 16-char lowercase
	// hex (CPS-013 §4.1) nor empty on an all-empty genesis bundle.
	ErrInvalidBundleDBID = errors.New("statecommit: invalid checkpoint bundle db_id")

	// ErrInvalidPrevBundleHash indicates prev_bundle_hash did not satisfy
	// (checkpoint_seq == 0) == (prev_bundle_hash == "") or was not 64-char
	// lowercase hex when non-empty.
	ErrInvalidPrevBundleHash = errors.New("statecommit: invalid prev_bundle_hash")

	// ErrUnsortedBundleScopes indicates bundle scopes were not sorted strictly
	// ascending by scope_id.
	ErrUnsortedBundleScopes = errors.New("statecommit: checkpoint bundle scopes must be sorted ascending by scope_id")

	// ErrDuplicateBundleScope indicates two BundleScopeCommitment entries shared
	// the same scope_id.
	ErrDuplicateBundleScope = errors.New("statecommit: duplicate scope_id in checkpoint bundle")

	// ErrInvalidPlatformLedgerSeq indicates the platform scope (scope_id == "")
	// carried a non-zero ledger_seq.
	ErrInvalidPlatformLedgerSeq = errors.New("statecommit: platform scope must have ledger_seq == 0")

	// ErrInvalidStateCommitmentHash indicates a non-empty state_commitment_hash
	// was not 64 lowercase hexadecimal characters.
	ErrInvalidStateCommitmentHash = errors.New("statecommit: invalid state_commitment_hash")

	// ErrBundleDBIDMismatch indicates previous and candidate bundles targeted
	// different database identities.
	ErrBundleDBIDMismatch = errors.New("statecommit: checkpoint bundle db_id mismatch")

	// ErrCheckpointSeqRollback indicates candidate checkpoint_seq regressed
	// below previous checkpoint_seq.
	ErrCheckpointSeqRollback = errors.New("statecommit: checkpoint_seq rollback detected")

	// ErrBundleEquivocation indicates two verified bundles attested conflicting
	// payloads at the same checkpoint_seq or conflicting state_commitment_hash
	// values for a scope at equal (audit_seq, ledger_seq).
	ErrBundleEquivocation = errors.New("statecommit: checkpoint bundle equivocation detected")

	// ErrBundleChainBroken indicates candidate.prev_bundle_hash at
	// checkpoint_seq == prev.checkpoint_seq + 1 did not match
	// ComputeBundleHash(prev).
	ErrBundleChainBroken = errors.New("statecommit: checkpoint bundle hash chain broken")

	// ErrBundleScopeDeleted indicates a scope_id present in the previous bundle
	// disappeared from the candidate bundle (tenant deletion defense).
	ErrBundleScopeDeleted = errors.New("statecommit: scope deleted from checkpoint bundle")
)

// BundleScopeCommitment anchors one audit/ledger scope inside a multi-scope
// CPS-013 §6.5 witness bundle.
//
// ScopeID is "" for the platform scope or the network UUIDv7 for a tenant
// network scope. StateCommitmentHash is optional ("") when only audit/ledger
// heads are anchored, or a 64-char lowercase hex StateCommitment digest.
type BundleScopeCommitment struct {
	ScopeID             string `json:"scope_id"`
	AuditSeq            int64  `json:"audit_seq"`
	AuditHash           string `json:"audit_hash"`
	LedgerSeq           int64  `json:"ledger_seq"`
	StateCommitmentHash string `json:"state_commitment_hash,omitempty"`
}

// CheckpointBundlePayload is the canonical CPS-013 §6.5 multi-scope witness
// bundle payload covering an entire multi-tenant database.
type CheckpointBundlePayload struct {
	ProtocolVersion string                  `json:"protocol_version"`
	DBID            string                  `json:"db_id"`
	CheckpointSeq   int64                   `json:"checkpoint_seq"`
	PrevBundleHash  string                  `json:"prev_bundle_hash"`
	BackupSeq       int64                   `json:"backup_seq"`
	CreatedAtMs     int64                   `json:"created_at_ms"`
	Scopes          []BundleScopeCommitment `json:"scopes"`
}

// SignedCheckpointBundle is a single-signer CPS-013 §6.5 bundle envelope.
type SignedCheckpointBundle struct {
	Payload      CheckpointBundlePayload `json:"payload"`
	SignerID     string                  `json:"signer_id"`
	SignatureHex string                  `json:"signature_hex"`
}

// QuorumCheckpointBundle is an M-of-N threshold CPS-013 §6.5 bundle envelope.
type QuorumCheckpointBundle struct {
	Payload      CheckpointBundlePayload `json:"payload"`
	Attestations []CheckpointAttestation `json:"attestations"`
}

// CheckpointBundleVerifier verifies single-signer CPS-013 §6.5 checkpoint bundles.
type CheckpointBundleVerifier interface {
	VerifyBundle(b *SignedCheckpointBundle) error
}

type bundleSignatureOnlyVerifier interface {
	verifyBundleSignature(b *SignedCheckpointBundle) error
}

// IsLowerHex16 reports whether s is exactly 16 lowercase hexadecimal characters
// (the canonical CPS-013 §4.1 representation of an 8-byte truncated SHA-256 db_id).
func IsLowerHex16(s string) bool {
	if len(s) != 16 {
		return false
	}
	for i := 0; i < 16; i++ {
		c := s[i]
		isDigit := c >= '0' && c <= '9'
		isHexLower := c >= 'a' && c <= 'f'
		if !isDigit && !isHexLower {
			return false
		}
	}
	return true
}

func cloneBundlePayload(p CheckpointBundlePayload) CheckpointBundlePayload {
	cp := p
	if p.Scopes != nil {
		cp.Scopes = slices.Clone(p.Scopes)
	}
	return cp
}

func bundlePayloadsEqual(a, b CheckpointBundlePayload) bool {
	return a.ProtocolVersion == b.ProtocolVersion &&
		a.DBID == b.DBID &&
		a.CheckpointSeq == b.CheckpointSeq &&
		a.PrevBundleHash == b.PrevBundleHash &&
		a.BackupSeq == b.BackupSeq &&
		a.CreatedAtMs == b.CreatedAtMs &&
		slices.Equal(a.Scopes, b.Scopes)
}

// NewQuorumCheckpointBundle constructs an empty QuorumCheckpointBundle for payload
// without retaining a mutable alias to payload.Scopes.
func NewQuorumCheckpointBundle(payload CheckpointBundlePayload) QuorumCheckpointBundle {
	return QuorumCheckpointBundle{
		Payload:      cloneBundlePayload(payload),
		Attestations: make([]CheckpointAttestation, 0),
	}
}

// PushSigned appends signed's attestation after confirming exact payload equality.
func (q *QuorumCheckpointBundle) PushSigned(signed *SignedCheckpointBundle) error {
	if q == nil || signed == nil || !bundlePayloadsEqual(signed.Payload, q.Payload) {
		return ErrPayloadMismatch
	}
	q.Attestations = append(q.Attestations, CheckpointAttestation{
		SignerID:     signed.SignerID,
		SignatureHex: signed.SignatureHex,
	})
	return nil
}

// ValidateBundlePayload enforces all CPS-013 §6.5 structural invariants on p:
//   - non-empty ProtocolVersion;
//   - CheckpointSeq >= 0 and BackupSeq >= 0;
//   - (CheckpointSeq == 0) == (PrevBundleHash == ""), with 64-char lowercase hex
//     PrevBundleHash whenever non-empty;
//   - DBID is either "" (ONLY permitted when CheckpointSeq == 0 and all scopes
//     have AuditSeq == 0 && LedgerSeq == 0) or strict 16-char lowercase hex;
//   - Scopes sorted strictly ascending by ScopeID with zero duplicates;
//   - per-scope AuditSeq >= 0, LedgerSeq >= 0, platform scope (ScopeID == "")
//     has LedgerSeq == 0, (AuditSeq == 0) == (AuditHash == ""), 64-char
//     lowercase hex AuditHash when non-empty, and StateCommitmentHash either ""
//     or 64-char lowercase hex.
func ValidateBundlePayload(p CheckpointBundlePayload) error {
	if p.ProtocolVersion == "" {
		return fmt.Errorf("%w: protocol_version must not be empty", ErrInvalidBundlePayload)
	}
	if p.CheckpointSeq < 0 {
		return fmt.Errorf("%w: checkpoint_seq=%d", ErrNegativeSequence, p.CheckpointSeq)
	}
	if p.BackupSeq < 0 {
		return fmt.Errorf("%w: backup_seq=%d", ErrNegativeSequence, p.BackupSeq)
	}
	if (p.CheckpointSeq == 0) != (p.PrevBundleHash == "") {
		return fmt.Errorf("%w: prev_bundle_hash must be empty iff checkpoint_seq == 0", ErrInvalidPrevBundleHash)
	}
	if p.PrevBundleHash != "" && !IsLowerHex64(p.PrevBundleHash) {
		return fmt.Errorf("%w: prev_bundle_hash must be 64 lowercase hex chars", ErrInvalidPrevBundleHash)
	}

	allScopesEmpty := true
	for i, sc := range p.Scopes {
		if i > 0 {
			prevID := p.Scopes[i-1].ScopeID
			if sc.ScopeID == prevID {
				return fmt.Errorf("%w: %q", ErrDuplicateBundleScope, sc.ScopeID)
			}
			if sc.ScopeID < prevID {
				return fmt.Errorf("%w: %q precedes %q", ErrUnsortedBundleScopes, prevID, sc.ScopeID)
			}
		}
		if sc.AuditSeq < 0 {
			return fmt.Errorf("%w: scope %q audit_seq=%d", ErrNegativeSequence, sc.ScopeID, sc.AuditSeq)
		}
		if sc.LedgerSeq < 0 {
			return fmt.Errorf("%w: scope %q ledger_seq=%d", ErrNegativeSequence, sc.ScopeID, sc.LedgerSeq)
		}
		if sc.ScopeID == "" && sc.LedgerSeq != 0 {
			return fmt.Errorf("%w: ledger_seq=%d", ErrInvalidPlatformLedgerSeq, sc.LedgerSeq)
		}
		if (sc.AuditSeq == 0) != (sc.AuditHash == "") {
			return fmt.Errorf("%w: scope %q", ErrInvalidAuditHashState, sc.ScopeID)
		}
		if sc.AuditHash != "" && !IsLowerHex64(sc.AuditHash) {
			return fmt.Errorf("%w: scope %q malformed 64-hex audit_hash", ErrInvalidAuditHashState, sc.ScopeID)
		}
		if sc.StateCommitmentHash != "" && !IsLowerHex64(sc.StateCommitmentHash) {
			return fmt.Errorf("%w: scope %q", ErrInvalidStateCommitmentHash, sc.ScopeID)
		}
		if sc.AuditSeq != 0 || sc.LedgerSeq != 0 {
			allScopesEmpty = false
		}
	}

	if p.DBID == "" {
		if p.CheckpointSeq != 0 || !allScopesEmpty {
			return fmt.Errorf("%w: empty db_id is only allowed when checkpoint_seq == 0 and all scopes are empty", ErrInvalidBundleDBID)
		}
	} else if !IsLowerHex16(p.DBID) {
		return fmt.Errorf("%w: db_id must be 16 lowercase hex chars", ErrInvalidBundleDBID)
	}

	return nil
}

// CanonicalBundleBytes encodes p into its CPS-013 §6.5 domain-separated,
// length-prefixed binary signing preimage:
//
//	"circula.checkpoint.bundle.v1\n"
//	|| AppendString(ProtocolVersion)
//	|| AppendString(DBID)
//	|| AppendInt64(CheckpointSeq)
//	|| AppendString(PrevBundleHash)
//	|| AppendInt64(BackupSeq)
//	|| AppendInt64(CreatedAtMs)
//	|| AppendUint64(uint64(len(Scopes)))
//	|| for each scope:
//	     AppendString(ScopeID)
//	     || AppendInt64(AuditSeq)
//	     || AppendString(AuditHash)
//	     || AppendInt64(LedgerSeq)
//	     || AppendString(StateCommitmentHash)
func CanonicalBundleBytes(p CheckpointBundlePayload) []byte {
	capHint := len(DomainCheckpointBundleV1) +
		8 + len(p.ProtocolVersion) +
		8 + len(p.DBID) +
		8 +
		8 + len(p.PrevBundleHash) +
		8 + 8 + 8
	for _, sc := range p.Scopes {
		capHint += 8 + len(sc.ScopeID) + 8 + 8 + len(sc.AuditHash) + 8 + 8 + len(sc.StateCommitmentHash)
	}

	out := make([]byte, 0, capHint)
	out = append(out, DomainCheckpointBundleV1...)
	out = AppendString(out, p.ProtocolVersion)
	out = AppendString(out, p.DBID)
	out = AppendInt64(out, p.CheckpointSeq)
	out = AppendString(out, p.PrevBundleHash)
	out = AppendInt64(out, p.BackupSeq)
	out = AppendInt64(out, p.CreatedAtMs)
	out = AppendUint64(out, uint64(len(p.Scopes))) //nolint:gosec // G115: len(p.Scopes) is non-negative
	for _, sc := range p.Scopes {
		out = AppendString(out, sc.ScopeID)
		out = AppendInt64(out, sc.AuditSeq)
		out = AppendString(out, sc.AuditHash)
		out = AppendInt64(out, sc.LedgerSeq)
		out = AppendString(out, sc.StateCommitmentHash)
	}
	return out
}

// ComputeBundleHash computes the lowercase 64-char hexadecimal SHA-256 digest
// over CanonicalBundleBytes(p).
func ComputeBundleHash(p CheckpointBundlePayload) string {
	sum := sha256.Sum256(CanonicalBundleBytes(p))
	return hex.EncodeToString(sum[:])
}

// SignBundle validates p against CPS-013 §6.5 invariants and signs
// CanonicalBundleBytes(p) using RFC 8032 Ed25519 under DomainCheckpointBundleV1.
func (s *Ed25519CheckpointSigner) SignBundle(p CheckpointBundlePayload) (*SignedCheckpointBundle, error) {
	if s == nil || s.closed || len(s.priv) != ed25519.PrivateKeySize {
		return nil, ErrSignerClosed
	}
	if err := ValidateBundlePayload(p); err != nil {
		return nil, err
	}
	msg := CanonicalBundleBytes(p)
	sig := ed25519.Sign(s.priv, msg)
	return &SignedCheckpointBundle{
		Payload:      cloneBundlePayload(p),
		SignerID:     s.signerID,
		SignatureHex: hex.EncodeToString(sig),
	}, nil
}

func (v *Ed25519CheckpointVerifier) verifyBundleSignature(b *SignedCheckpointBundle) error {
	if v == nil || !v.pub.IsValid() {
		return ErrInvalidPublicKey
	}
	if b == nil {
		return fmt.Errorf("%w: nil checkpoint bundle", ErrInvalidSignature)
	}
	if v.restrictSignerID && b.SignerID != v.expectedSignerID {
		return fmt.Errorf("%w: expected %q, got %q", ErrSignerIDMismatch, v.expectedSignerID, b.SignerID)
	}
	sig, err := decodeSignatureHex(b.SignatureHex)
	if err != nil {
		return err
	}
	msg := CanonicalBundleBytes(b.Payload)
	return VerifyStrict(v.pub, msg, sig)
}

// VerifyBundle verifies b's strict RFC 8032 Ed25519 signature FIRST, and only
// then enforces ValidateBundlePayload(b.Payload).
func (v *Ed25519CheckpointVerifier) VerifyBundle(b *SignedCheckpointBundle) error {
	if err := v.verifyBundleSignature(b); err != nil {
		return err
	}
	return ValidateBundlePayload(b.Payload)
}

func (m *MultiKeyCheckpointVerifier) verifyBundleSignature(b *SignedCheckpointBundle) error {
	if b == nil {
		return fmt.Errorf("%w: nil checkpoint bundle", ErrInvalidSignature)
	}
	if b.SignerID == "" {
		return ErrEmptySignerID
	}
	if m == nil {
		return fmt.Errorf("%w: %q", ErrUnknownSigner, b.SignerID)
	}
	v, ok := m.verifiers[b.SignerID]
	if !ok {
		return fmt.Errorf("%w: %q", ErrUnknownSigner, b.SignerID)
	}
	return v.verifyBundleSignature(b)
}

// VerifyBundle dispatches single-signer bundle verification by b.SignerID
// (strict signature verification FIRST, then payload validation).
func (m *MultiKeyCheckpointVerifier) VerifyBundle(b *SignedCheckpointBundle) error {
	if err := m.verifyBundleSignature(b); err != nil {
		return err
	}
	return ValidateBundlePayload(b.Payload)
}

func (q *Ed25519QuorumVerifier) verifyQuorumBundleSignatures(b *QuorumCheckpointBundle) (*QuorumVerification, error) {
	if q == nil || q.threshold <= 0 || q.threshold > len(q.verifiers) {
		return nil, ErrInvalidThreshold
	}
	if b == nil {
		return nil, fmt.Errorf("%w: nil quorum checkpoint bundle", ErrInvalidSignature)
	}
	seen := make(map[string]struct{}, len(b.Attestations))
	verified := make([]string, 0, len(b.Attestations))

	for _, att := range b.Attestations {
		if att.SignerID == "" {
			return nil, ErrEmptySignerID
		}
		if _, dup := seen[att.SignerID]; dup {
			return nil, fmt.Errorf("%w: %q", ErrDuplicateSigner, att.SignerID)
		}
		seen[att.SignerID] = struct{}{}

		v, ok := q.verifiers[att.SignerID]
		if !ok {
			return nil, fmt.Errorf("%w: %q", ErrUnknownSigner, att.SignerID)
		}
		signed := &SignedCheckpointBundle{
			Payload:      b.Payload,
			SignerID:     att.SignerID,
			SignatureHex: att.SignatureHex,
		}
		if err := v.verifyBundleSignature(signed); err != nil {
			return nil, fmt.Errorf("signer %q: %w", att.SignerID, err)
		}
		verified = append(verified, att.SignerID)
	}

	if len(verified) < q.threshold {
		return nil, fmt.Errorf("%w: verified %d, required %d", ErrInsufficientQuorum, len(verified), q.threshold)
	}

	return &QuorumVerification{
		VerifiedSigners: verified,
		Threshold:       q.threshold,
		TotalTrusted:    len(q.verifiers),
	}, nil
}

// VerifyQuorumBundle verifies b's M-of-N attestations fail-closed (rejecting
// empty signer IDs, duplicate signers, unknown signers, ANY forged signature,
// and fewer than M valid attestations) FIRST, and only then validates
// b.Payload via ValidateBundlePayload.
func (q *Ed25519QuorumVerifier) VerifyQuorumBundle(b *QuorumCheckpointBundle) (*QuorumVerification, error) {
	qv, err := q.verifyQuorumBundleSignatures(b)
	if err != nil {
		return nil, err
	}
	if err := ValidateBundlePayload(b.Payload); err != nil {
		return nil, err
	}
	return qv, nil
}

func verifyBundlePayloadProgression(prev, cand CheckpointBundlePayload) error {
	if err := ValidateBundlePayload(prev); err != nil {
		return err
	}
	if err := ValidateBundlePayload(cand); err != nil {
		return err
	}
	if prev.ProtocolVersion != cand.ProtocolVersion {
		return fmt.Errorf("%w: previous %q, candidate %q",
			ErrProtocolVersionMismatch, prev.ProtocolVersion, cand.ProtocolVersion)
	}
	// Allow genesis empty prev.DBID transitioning to a non-empty cand.DBID; once
	// DBID is bound, it must match in constant time forever.
	if prev.DBID != "" && !ConstantTimeEqualStrings(prev.DBID, cand.DBID) {
		return fmt.Errorf("%w: previous %q, candidate %q", ErrBundleDBIDMismatch, prev.DBID, cand.DBID)
	}
	if cand.CheckpointSeq < prev.CheckpointSeq {
		return fmt.Errorf("%w: %d -> %d", ErrCheckpointSeqRollback, prev.CheckpointSeq, cand.CheckpointSeq)
	}
	if cand.BackupSeq < prev.BackupSeq {
		return fmt.Errorf("%w: %d -> %d", ErrBackupSeqRollback, prev.BackupSeq, cand.BackupSeq)
	}

	prevHash := ComputeBundleHash(prev)
	if cand.CheckpointSeq == prev.CheckpointSeq {
		candHash := ComputeBundleHash(cand)
		if !EqualHexDigestConstantTime(prevHash, candHash) {
			return fmt.Errorf("%w: conflicting bundles at checkpoint_seq %d", ErrBundleEquivocation, cand.CheckpointSeq)
		}
	} else if prev.CheckpointSeq < math.MaxInt64 && cand.CheckpointSeq == prev.CheckpointSeq+1 {
		if !EqualHexDigestConstantTime(cand.PrevBundleHash, prevHash) {
			return fmt.Errorf("%w: checkpoint_seq %d prev_bundle_hash does not match checkpoint_seq %d hash",
				ErrBundleChainBroken, cand.CheckpointSeq, prev.CheckpointSeq)
		}
	}

	// Tenant deletion & selective rollback defense: every scope present in prev
	// MUST remain present in cand with monotonic sequences and non-equivocating
	// digests.
	candScopes := make(map[string]BundleScopeCommitment, len(cand.Scopes))
	for _, cs := range cand.Scopes {
		candScopes[cs.ScopeID] = cs
	}
	for _, ps := range prev.Scopes {
		cs, ok := candScopes[ps.ScopeID]
		if !ok {
			return fmt.Errorf("%w: scope %q missing from candidate bundle", ErrBundleScopeDeleted, ps.ScopeID)
		}
		if cs.AuditSeq < ps.AuditSeq {
			return fmt.Errorf("%w: scope %q %d -> %d", ErrAuditSeqRollback, ps.ScopeID, ps.AuditSeq, cs.AuditSeq)
		}
		if cs.LedgerSeq < ps.LedgerSeq {
			return fmt.Errorf("%w: scope %q %d -> %d", ErrLedgerSeqRollback, ps.ScopeID, ps.LedgerSeq, cs.LedgerSeq)
		}
		if cs.AuditSeq == ps.AuditSeq && !EqualHexDigestConstantTime(ps.AuditHash, cs.AuditHash) {
			return fmt.Errorf("%w (%w): scope %q at audit_seq %d",
				ErrAuditHashEquivocation, ErrBundleEquivocation, ps.ScopeID, cs.AuditSeq)
		}
		if cs.AuditSeq == ps.AuditSeq && cs.LedgerSeq == ps.LedgerSeq &&
			ps.StateCommitmentHash != "" && cs.StateCommitmentHash != "" &&
			!EqualHexDigestConstantTime(ps.StateCommitmentHash, cs.StateCommitmentHash) {
			return fmt.Errorf("%w (%w): scope %q state_commitment_hash diverged at audit_seq=%d ledger_seq=%d",
				ErrBundleEquivocation, ErrCommitmentEquivocation, ps.ScopeID, cs.AuditSeq, cs.LedgerSeq)
		}
	}

	return nil
}

// VerifyBundleProgression authenticates cryptographic signatures on BOTH prev
// and cand FIRST, then validates both payloads and enforces protocol/DBID
// continuity, monotonic checkpoint_seq/backup_seq, hash-chain continuity at
// checkpoint_seq == prev.checkpoint_seq + 1, same-sequence non-equivocation,
// tenant non-deletion, and per-scope monotonicity/non-equivocation.
func VerifyBundleProgression(prev, cand *SignedCheckpointBundle, verifier CheckpointBundleVerifier) error {
	if verifier == nil {
		return fmt.Errorf("%w: nil verifier", ErrInvalidPreviousSignature)
	}
	if prev == nil {
		return fmt.Errorf("%w: nil previous bundle", ErrInvalidPreviousSignature)
	}
	if cand == nil {
		return fmt.Errorf("%w: nil candidate bundle", ErrInvalidCandidateSignature)
	}
	if sigOnly, ok := verifier.(bundleSignatureOnlyVerifier); ok {
		if err := sigOnly.verifyBundleSignature(prev); err != nil {
			return fmt.Errorf("%w: %w", ErrInvalidPreviousSignature, err)
		}
		if err := sigOnly.verifyBundleSignature(cand); err != nil {
			return fmt.Errorf("%w: %w", ErrInvalidCandidateSignature, err)
		}
	} else {
		if err := verifier.VerifyBundle(prev); err != nil {
			return fmt.Errorf("%w: %w", ErrInvalidPreviousSignature, err)
		}
		if err := verifier.VerifyBundle(cand); err != nil {
			return fmt.Errorf("%w: %w", ErrInvalidCandidateSignature, err)
		}
	}
	return verifyBundlePayloadProgression(prev.Payload, cand.Payload)
}

// VerifyQuorumBundleProgression verifies M-of-N quorums on BOTH prev and cand
// FIRST, then enforces all CPS-013 §6.5 bundle progression, chain continuity,
// tenant non-deletion, and equivocation invariants.
func VerifyQuorumBundleProgression(prev, cand *QuorumCheckpointBundle, quorum *Ed25519QuorumVerifier) error {
	if quorum == nil {
		return fmt.Errorf("%w: nil quorum verifier", ErrInvalidPreviousQuorum)
	}
	if prev == nil {
		return fmt.Errorf("%w: nil previous quorum bundle", ErrInvalidPreviousQuorum)
	}
	if cand == nil {
		return fmt.Errorf("%w: nil candidate quorum bundle", ErrInvalidCandidateQuorum)
	}
	if _, err := quorum.verifyQuorumBundleSignatures(prev); err != nil {
		return fmt.Errorf("%w: %w", ErrInvalidPreviousQuorum, err)
	}
	if _, err := quorum.verifyQuorumBundleSignatures(cand); err != nil {
		return fmt.Errorf("%w: %w", ErrInvalidCandidateQuorum, err)
	}
	return verifyBundlePayloadProgression(prev.Payload, cand.Payload)
}

// VerifyQuorumBundleProgression verifies M-of-N quorums on BOTH prev and cand
// FIRST, then enforces CPS-013 §6.5 bundle progression invariants.
func (q *Ed25519QuorumVerifier) VerifyQuorumBundleProgression(prev, cand *QuorumCheckpointBundle) error {
	return VerifyQuorumBundleProgression(prev, cand, q)
}
