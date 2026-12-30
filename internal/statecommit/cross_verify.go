package statecommit

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"math"
	"slices"
	"strconv"
	"strings"
)

var (
	// ErrAuditChainInvalid indicates VerifyAuditChain detected one or more
	// sequence, prev_hash, content hash, or audit_heads findings.
	ErrAuditChainInvalid = errors.New("statecommit: audit chain verification failed")

	// ErrAuditScopeMismatch indicates an audit event belonged to a different
	// network_id scope than the checkpoint being cross-checked.
	ErrAuditScopeMismatch = errors.New("statecommit: audit event scope does not match checkpoint network_id")

	// ErrNegativeLiveLedgerSeq indicates the caller supplied a negative
	// live_ledger_seq during checkpoint-against-audit-chain verification.
	ErrNegativeLiveLedgerSeq = errors.New("statecommit: live_ledger_seq must be non-negative")

	// ErrLedgerSeqBehind indicates live_ledger_seq regressed behind the
	// checkpoint's attested ledger_seq.
	ErrLedgerSeqBehind = errors.New("statecommit: live ledger_seq is behind checkpoint ledger_seq")

	// ErrAuditSeqMissing indicates the checkpoint's audit_seq is absent from
	// the live audit chain (truncation or rollback).
	ErrAuditSeqMissing = errors.New("statecommit: checkpoint audit_seq missing from live audit chain")

	// ErrAuditHashMismatch indicates the live audit event at checkpoint
	// audit_seq has a different hash than checkpoint audit_hash.
	ErrAuditHashMismatch = errors.New("statecommit: live audit event hash does not match checkpoint audit_hash")

	// ErrInvalidCommitmentHistory indicates VerifyStateCommitmentHistory was
	// given an empty or structurally invalid commitment history.
	ErrInvalidCommitmentHistory = errors.New("statecommit: invalid state commitment history")
)

// AuditEventRecord is a stdlib-only mirror of CPS-013 §1.2 (domain.AuditEvent)
// matching Rust circula-crypto's AuditEventRecord wire model.
type AuditEventRecord struct {
	PrevHash      string   `json:"prev_hash"`
	ID            string   `json:"id"`
	NetworkID     string   `json:"network_id"`
	Seq           int64    `json:"seq"`
	OccurredAtMs  int64    `json:"occurred_at_ms"`
	ActorType     string   `json:"actor_type"`
	ActorID       string   `json:"actor_id"`
	Action        string   `json:"action"`
	TargetType    string   `json:"target_type"`
	TargetID      string   `json:"target_id"`
	RequestID     string   `json:"request_id"`
	IdemRef       string   `json:"idem_ref"`
	SummaryBefore string   `json:"summary_before"`
	SummaryAfter  string   `json:"summary_after"`
	Reason        string   `json:"reason"`
	SubjectIDs    []string `json:"subject_ids"`
	Hash          string   `json:"hash"`
}

// AuditFindingKind classifies a specific CPS-013 §3.2 audit chain finding.
type AuditFindingKind string

const (
	// AuditFindingSequenceGap indicates event.Seq != previous_seq + 1.
	AuditFindingSequenceGap AuditFindingKind = "sequence_gap"
	// AuditFindingBrokenPrevHash indicates event.PrevHash != previous event.Hash.
	AuditFindingBrokenPrevHash AuditFindingKind = "broken_prev_hash"
	// AuditFindingContentHashMismatch indicates ComputeAuditHash(event) != event.Hash.
	AuditFindingContentHashMismatch AuditFindingKind = "content_hash_mismatch"
	// AuditFindingMissingAuditHead indicates non-empty events lacked an audit_heads anchor.
	AuditFindingMissingAuditHead AuditFindingKind = "missing_audit_head"
	// AuditFindingInvalidAuditHeadSeq indicates audit_heads carried seq <= 0.
	AuditFindingInvalidAuditHeadSeq AuditFindingKind = "invalid_audit_head_seq"
	// AuditFindingHeadMismatch indicates audit_heads (seq, hash) disagreed with the chain tail.
	AuditFindingHeadMismatch AuditFindingKind = "head_mismatch"
)

// AuditFinding describes one integrity violation detected by VerifyAuditChain.
type AuditFinding struct {
	Kind        AuditFindingKind `json:"kind"`
	Seq         int64            `json:"seq,omitempty"`
	ExpectedSeq *int64           `json:"expected_seq,omitempty"`
	ChainEndSeq int64            `json:"chain_end_seq,omitempty"`
	HeadSeq     int64            `json:"head_seq,omitempty"`
	Message     string           `json:"message"`
}

// String returns the CPS-013 §3.2 human-readable finding message.
func (f AuditFinding) String() string {
	return f.Message
}

// AuditChainReport summarizes the result of VerifyAuditChain.
type AuditChainReport struct {
	EventsChecked int64          `json:"events_checked"`
	LastSeq       int64          `json:"last_seq"`
	LastHash      string         `json:"last_hash"`
	Findings      []AuditFinding `json:"findings,omitempty"`
}

// IsValid reports whether verification produced zero integrity findings.
func (r *AuditChainReport) IsValid() bool {
	return r != nil && len(r.Findings) == 0
}

// AuditChainError is a structured error wrapping ErrAuditChainInvalid that
// exposes the exact slice of AuditFinding entries detected.
type AuditChainError struct {
	Findings []AuditFinding
}

// Error implements error.
func (e *AuditChainError) Error() string {
	if e == nil || len(e.Findings) == 0 {
		return ErrAuditChainInvalid.Error()
	}
	return fmt.Sprintf("%s (%d finding(s)): %s", ErrAuditChainInvalid.Error(), len(e.Findings), e.Findings[0].Message)
}

// Unwrap allows errors.Is(err, ErrAuditChainInvalid) to match AuditChainError.
func (e *AuditChainError) Unwrap() error {
	return ErrAuditChainInvalid
}

// AuditVerifyOptions configures VerifyAuditChain and checkpoint cross-checks.
//
// Ordinary verification MUST use the zero value (LegacyAuditWithoutHead: false),
// which fails closed when a non-empty chain lacks a matching audit_heads record
// (SA-09). Setting LegacyAuditWithoutHead: true is intended ONLY for
// pre-migration-0002 schema v1 databases lacking the audit_heads table (SA-13).
type AuditVerifyOptions struct {
	LegacyAuditWithoutHead bool
}

// ComputeAuditHash computes the canonical CPS-013 §2.1 SHA-256 chain hash for e.
//
// It frames the 16 fields separated by ASCII Unit Separator (0x1F) with no
// leading or trailing separator, sorting a cloned copy of e.SubjectIDs in
// ascending UTF-8 / ASCII byte order and joining them with ",". e.SubjectIDs
// is never mutated and e.Hash is ignored.
func ComputeAuditHash(e AuditEventRecord) string {
	const sep = "\x1f"
	subj := slices.Clone(e.SubjectIDs)
	slices.Sort(subj)

	h := sha256.New()
	writeField := func(s string) {
		_, _ = h.Write([]byte(s))
	}
	writeField(e.PrevHash)
	writeField(sep)
	writeField(e.ID)
	writeField(sep)
	writeField(e.NetworkID)
	writeField(sep)
	writeField(strconv.FormatInt(e.Seq, 10))
	writeField(sep)
	writeField(strconv.FormatInt(e.OccurredAtMs, 10))
	writeField(sep)
	writeField(e.ActorType)
	writeField(sep)
	writeField(e.ActorID)
	writeField(sep)
	writeField(e.Action)
	writeField(sep)
	writeField(e.TargetType)
	writeField(sep)
	writeField(e.TargetID)
	writeField(sep)
	writeField(e.RequestID)
	writeField(sep)
	writeField(e.IdemRef)
	writeField(sep)
	writeField(e.SummaryBefore)
	writeField(sep)
	writeField(e.SummaryAfter)
	writeField(sep)
	writeField(e.Reason)
	writeField(sep)
	writeField(strings.Join(subj, ","))

	var sum [sha256.Size]byte
	h.Sum(sum[:0])
	return hex.EncodeToString(sum[:])
}

// VerifyAuditChain verifies an ordered audit event chain and its recorded
// audit_heads anchor per CPS-013 §3.2 and SA-13.
//
// All hash comparisons use constant-time equality. VerifyAuditChain always
// returns the populated *AuditChainReport; when one or more findings are
// detected, it also returns a non-nil *AuditChainError wrapping
// ErrAuditChainInvalid so callers fail closed.
func VerifyAuditChain(events []AuditEventRecord, head *AuditAnchorPoint, opts AuditVerifyOptions) (*AuditChainReport, error) {
	var findings []AuditFinding
	var after int64
	prev := ""
	var checked int64

	for _, ev := range events {
		checked++
		hasExpected := after < math.MaxInt64
		var wantSeq int64
		if hasExpected {
			wantSeq = after + 1
		}

		switch {
		case !hasExpected || ev.Seq != wantSeq:
			var expPtr *int64
			if hasExpected {
				v := wantSeq
				expPtr = &v
			}
			findings = append(findings, AuditFinding{
				Kind:        AuditFindingSequenceGap,
				Seq:         ev.Seq,
				ExpectedSeq: expPtr,
				Message:     fmt.Sprintf("audit sequence gap before %d", ev.Seq),
			})
		case !ConstantTimeEqualStrings(ev.PrevHash, prev):
			findings = append(findings, AuditFinding{
				Kind:    AuditFindingBrokenPrevHash,
				Seq:     ev.Seq,
				Message: fmt.Sprintf("audit event %d breaks the hash chain", ev.Seq),
			})
		case !ConstantTimeEqualStrings(ComputeAuditHash(ev), ev.Hash):
			findings = append(findings, AuditFinding{
				Kind:    AuditFindingContentHashMismatch,
				Seq:     ev.Seq,
				Message: fmt.Sprintf("audit event %d content does not match its hash", ev.Seq),
			})
		}

		after = ev.Seq
		prev = ev.Hash
	}

	if !opts.LegacyAuditWithoutHead {
		switch {
		case head == nil && checked > 0:
			findings = append(findings, AuditFinding{
				Kind:        AuditFindingMissingAuditHead,
				ChainEndSeq: after,
				Message:     fmt.Sprintf("audit head record missing (chain ends at %d)", after),
			})
		case head != nil && head.Seq <= 0:
			findings = append(findings, AuditFinding{
				Kind:    AuditFindingInvalidAuditHeadSeq,
				HeadSeq: head.Seq,
				Message: fmt.Sprintf("recorded audit head has invalid sequence %d", head.Seq),
			})
		case head != nil && (head.Seq != after || !ConstantTimeEqualStrings(head.Hash, prev)):
			findings = append(findings, AuditFinding{
				Kind:        AuditFindingHeadMismatch,
				ChainEndSeq: after,
				HeadSeq:     head.Seq,
				Message: fmt.Sprintf(
					"audit chain ends at event %d but the recorded head is %d: events were removed or the head was altered",
					after, head.Seq,
				),
			})
		}
	}

	report := &AuditChainReport{
		EventsChecked: checked,
		LastSeq:       after,
		LastHash:      prev,
		Findings:      findings,
	}
	if len(findings) > 0 {
		return report, &AuditChainError{Findings: findings}
	}
	return report, nil
}

// VerifyQuorumCheckpointWithMap verifies an M-of-N QuorumCheckpoint against a
// caller-supplied trusted verifier map, matching Rust PR #220's
// verify_quorum_checkpoint rules:
//   - rejects any empty "" key inside trusted (ErrEmptySignerID);
//   - rejects nil verifiers inside trusted (ErrInvalidPublicKey);
//   - rejects thresholds outside 1..len(trusted) (ErrInvalidThreshold);
//   - rejects empty attestation signer_ids (ErrEmptySignerID);
//   - rejects duplicate signers, unknown signers, ANY forged signature, and
//     fewer than threshold unique valid attestations.
func VerifyQuorumCheckpointWithMap(
	cp QuorumCheckpoint,
	trusted map[string]CheckpointVerifier,
	threshold int,
) (*QuorumVerification, error) {
	if _, hasEmpty := trusted[""]; hasEmpty {
		return nil, ErrEmptySignerID
	}
	for id, v := range trusted {
		if v == nil {
			return nil, fmt.Errorf("%w: nil verifier for signer %q", ErrInvalidPublicKey, id)
		}
	}
	totalTrusted := len(trusted)
	if threshold <= 0 || threshold > totalTrusted {
		return nil, fmt.Errorf("%w: threshold %d for %d trusted signers", ErrInvalidThreshold, threshold, totalTrusted)
	}

	seen := make(map[string]struct{}, len(cp.Attestations))
	verified := make([]string, 0, len(cp.Attestations))

	for _, att := range cp.Attestations {
		if att.SignerID == "" {
			return nil, ErrEmptySignerID
		}
		if _, dup := seen[att.SignerID]; dup {
			return nil, fmt.Errorf("%w: %q", ErrDuplicateSigner, att.SignerID)
		}
		seen[att.SignerID] = struct{}{}

		v, ok := trusted[att.SignerID]
		if !ok {
			return nil, fmt.Errorf("%w: %q", ErrUnknownSigner, att.SignerID)
		}
		signed := SignedCheckpoint{
			Payload:      cp.Payload,
			SignerID:     att.SignerID,
			SignatureHex: att.SignatureHex,
		}
		if err := v.VerifyCheckpoint(signed); err != nil {
			return nil, fmt.Errorf("signer %q: %w", att.SignerID, err)
		}
		verified = append(verified, att.SignerID)
	}

	if len(verified) < threshold {
		return nil, fmt.Errorf("%w: verified %d, required %d", ErrInsufficientQuorum, len(verified), threshold)
	}

	return &QuorumVerification{
		VerifiedSigners: verified,
		Threshold:       threshold,
		TotalTrusted:    totalTrusted,
	}, nil
}

// VerifyPayloadAgainstAuditChain cross-checks an already-authenticated
// CheckpointPayload against a live audit chain and liveLedgerSeq per
// CPS-013 §6.4(4).
//
// Prefer VerifyCheckpointAgainstAuditChain or
// VerifyQuorumCheckpointAgainstAuditChain so cryptographic authentication is
// enforced BEFORE inspecting payload, events, head, or liveLedgerSeq.
func VerifyPayloadAgainstAuditChain(
	payload CheckpointPayload,
	events []AuditEventRecord,
	head *AuditAnchorPoint,
	liveLedgerSeq int64,
	opts AuditVerifyOptions,
) (*AuditChainReport, error) {
	if err := ValidatePayloadInvariants(payload); err != nil {
		return nil, err
	}
	if liveLedgerSeq < 0 {
		return nil, fmt.Errorf("%w: got %d", ErrNegativeLiveLedgerSeq, liveLedgerSeq)
	}

	for _, ev := range events {
		if ev.NetworkID != payload.NetworkID {
			return nil, fmt.Errorf("%w: event seq %d has %q, expected %q",
				ErrAuditScopeMismatch, ev.Seq, ev.NetworkID, payload.NetworkID)
		}
	}

	report, err := VerifyAuditChain(events, head, opts)
	if err != nil {
		return report, err
	}

	// Enforce liveLedgerSeq >= payload.LedgerSeq unconditionally, including
	// when payload.AuditSeq == 0 && payload.LedgerSeq > 0 (fail-closed on
	// ledger rollback even when audit_seq == 0).
	if liveLedgerSeq < payload.LedgerSeq {
		return report, fmt.Errorf("%w: live %d < checkpoint %d",
			ErrLedgerSeqBehind, liveLedgerSeq, payload.LedgerSeq)
	}

	if payload.AuditSeq > 0 {
		if report.LastSeq < payload.AuditSeq {
			return report, fmt.Errorf("%w: checkpoint audit_seq %d missing from live chain ending at %d",
				ErrAuditSeqMissing, payload.AuditSeq, report.LastSeq)
		}
		var target *AuditEventRecord
		for i := range events {
			if events[i].Seq == payload.AuditSeq {
				target = &events[i]
				break
			}
		}
		if target == nil {
			return report, fmt.Errorf("%w: checkpoint audit_seq %d missing from live chain ending at %d",
				ErrAuditSeqMissing, payload.AuditSeq, report.LastSeq)
		}
		if !ConstantTimeEqualStrings(target.Hash, payload.AuditHash) {
			return report, fmt.Errorf("%w: at audit_seq %d", ErrAuditHashMismatch, payload.AuditSeq)
		}
	}

	return report, nil
}

// VerifyCheckpointAgainstAuditChain authenticates cp's Ed25519 signature FIRST
// (per CPS-013 §6.4(1)), before inspecting events, head, liveLedgerSeq, or
// payload invariants, and then cross-checks cp.Payload against the live audit
// chain and liveLedgerSeq per CPS-013 §6.4(4).
func VerifyCheckpointAgainstAuditChain(
	cp *SignedCheckpoint,
	verifier CheckpointVerifier,
	events []AuditEventRecord,
	head *AuditAnchorPoint,
	liveLedgerSeq int64,
	opts AuditVerifyOptions,
) (*AuditChainReport, error) {
	if cp == nil {
		return nil, fmt.Errorf("%w: nil checkpoint", ErrInvalidSignature)
	}
	if verifier == nil {
		return nil, fmt.Errorf("%w: nil verifier", ErrInvalidSignature)
	}
	if err := verifier.VerifyCheckpoint(*cp); err != nil {
		return nil, err
	}
	return VerifyPayloadAgainstAuditChain(cp.Payload, events, head, liveLedgerSeq, opts)
}

func verifyQuorumCheckpointStrict(quorum *Ed25519QuorumVerifier, cp QuorumCheckpoint) (*QuorumVerification, error) {
	if quorum == nil || quorum.threshold <= 0 || quorum.threshold > len(quorum.verifiers) {
		return nil, ErrInvalidThreshold
	}
	seen := make(map[string]struct{}, len(cp.Attestations))
	verified := make([]string, 0, len(cp.Attestations))

	for _, att := range cp.Attestations {
		if att.SignerID == "" {
			return nil, ErrEmptySignerID
		}
		if _, dup := seen[att.SignerID]; dup {
			return nil, fmt.Errorf("%w: %q", ErrDuplicateSigner, att.SignerID)
		}
		seen[att.SignerID] = struct{}{}

		v, ok := quorum.verifiers[att.SignerID]
		if !ok {
			return nil, fmt.Errorf("%w: %q", ErrUnknownSigner, att.SignerID)
		}
		signed := SignedCheckpoint{
			Payload:      cp.Payload,
			SignerID:     att.SignerID,
			SignatureHex: att.SignatureHex,
		}
		if err := v.VerifyCheckpoint(signed); err != nil {
			return nil, fmt.Errorf("signer %q: %w", att.SignerID, err)
		}
		verified = append(verified, att.SignerID)
	}

	if len(verified) < quorum.threshold {
		return nil, fmt.Errorf("%w: verified %d, required %d", ErrInsufficientQuorum, len(verified), quorum.threshold)
	}

	return &QuorumVerification{
		VerifiedSigners: verified,
		Threshold:       quorum.threshold,
		TotalTrusted:    len(quorum.verifiers),
	}, nil
}

// VerifyQuorumCheckpointAgainstAuditChain authenticates cp's M-of-N threshold
// quorum FIRST (per CPS-013 §6.4(1)), before inspecting events, head,
// liveLedgerSeq, or payload invariants, and then cross-checks cp.Payload
// against the live audit chain and liveLedgerSeq per CPS-013 §6.4(4).
func VerifyQuorumCheckpointAgainstAuditChain(
	cp *QuorumCheckpoint,
	quorum *Ed25519QuorumVerifier,
	events []AuditEventRecord,
	head *AuditAnchorPoint,
	liveLedgerSeq int64,
	opts AuditVerifyOptions,
) (*QuorumVerification, *AuditChainReport, error) {
	if cp == nil {
		return nil, nil, fmt.Errorf("%w: nil quorum checkpoint", ErrInvalidSignature)
	}
	if quorum == nil {
		return nil, nil, ErrInvalidThreshold
	}
	qv, err := verifyQuorumCheckpointStrict(quorum, *cp)
	if err != nil {
		return nil, nil, err
	}
	report, err := VerifyPayloadAgainstAuditChain(cp.Payload, events, head, liveLedgerSeq, opts)
	if err != nil {
		return nil, report, err
	}
	return qv, report, nil
}

func decodeRoot32(rootHex string) ([32]byte, error) {
	var out [32]byte
	raw, err := DecodeStrictLowerHex(rootHex, 32)
	if err != nil {
		return out, fmt.Errorf("%w: malformed 64-hex merkle root", ErrCommitmentMismatch)
	}
	copy(out[:], raw)
	return out, nil
}

// verifyTransitionSubchain validates transitions starting from an arbitrary
// verified anchor snapshot (used when snapshots[0].LedgerSeq > 0) with the exact
// same invariants as VerifyTransitionChain.
func verifyTransitionSubchain(start StateCommitment, ctx DomainContext, transitions []LedgerTransition) error {
	expectedPrevHash := start.CommitmentHash
	prevLedgerSeq := start.LedgerSeq
	prevAuditSeq := start.AuditSeq
	prevAuditHash := start.AuditHash
	seenTxIDs := make(map[string]struct{}, len(transitions))
	seenHashes := make(map[string]struct{}, len(transitions))

	for i, tr := range transitions {
		if tr.Context.ProtocolVersion != ctx.ProtocolVersion {
			return fmt.Errorf("%w: transition[%d] protocol_version %q != %q",
				ErrProtocolVersionMismatch, i, tr.Context.ProtocolVersion, ctx.ProtocolVersion)
		}
		if tr.Context.InstanceID != ctx.InstanceID {
			return fmt.Errorf("%w: transition[%d] instance_id %q != %q",
				ErrCrossInstanceReplay, i, tr.Context.InstanceID, ctx.InstanceID)
		}
		if tr.Context.NetworkID != ctx.NetworkID {
			return fmt.Errorf("%w: transition[%d] network_id %q != %q",
				ErrCrossNetworkReplay, i, tr.Context.NetworkID, ctx.NetworkID)
		}
		if tr.TxID == "" || tr.TxKind == "" ||
			tr.PayerAccountID == "" || tr.PayeeAccountID == "" ||
			tr.PayerAccountID == tr.PayeeAccountID || tr.Amount <= 0 {
			return fmt.Errorf("%w: transition[%d] has invalid tx fields", ErrTransitionInvalid, i)
		}
		if !isValidLowerHex64(tr.PrevCommitmentHash) ||
			!isValidLowerHex64(tr.NextCommitmentHash) ||
			!isValidLowerHex64(tr.EntriesDigest) ||
			!isValidLowerHex64(tr.TransitionHash) {
			return fmt.Errorf("%w: transition[%d] has malformed 64-hex digest", ErrTransitionInvalid, i)
		}
		if tr.AuditSeq < 0 {
			return fmt.Errorf("%w: transition[%d] negative audit_seq %d", ErrSequenceViolation, i, tr.AuditSeq)
		}
		if (tr.AuditSeq == 0) != (tr.AuditHash == "") {
			return fmt.Errorf("%w: transition[%d] audit_hash must be empty iff audit_seq == 0", ErrInvalidAuditHash, i)
		}
		if tr.AuditSeq > 0 && !isValidLowerHex64(tr.AuditHash) {
			return fmt.Errorf("%w: transition[%d] invalid 64-hex audit_hash", ErrInvalidAuditHash, i)
		}
		if _, dup := seenTxIDs[tr.TxID]; dup {
			return fmt.Errorf("%w: transition[%d] repeats tx_id %q", ErrDuplicateTransition, i, tr.TxID)
		}
		if _, dup := seenHashes[tr.TransitionHash]; dup {
			return fmt.Errorf("%w: transition[%d] repeats transition_hash", ErrDuplicateTransition, i)
		}

		wantHash := ComputeTransitionHash(tr)
		if !EqualHexDigestConstantTime(tr.TransitionHash, wantHash) {
			return fmt.Errorf("%w: transition[%d] hash mismatch", ErrTransitionHashMismatch, i)
		}
		if !EqualHexDigestConstantTime(tr.PrevCommitmentHash, expectedPrevHash) {
			return fmt.Errorf("%w: transition[%d] prev_commitment_hash does not match prior commitment", ErrTransitionChainBroken, i)
		}
		if EqualHexDigestConstantTime(tr.PrevCommitmentHash, tr.NextCommitmentHash) {
			return fmt.Errorf("%w: transition[%d] did not advance commitment hash", ErrTransitionChainBroken, i)
		}
		if prevLedgerSeq == math.MaxInt64 || tr.LedgerSeq <= prevLedgerSeq {
			return fmt.Errorf("%w: transition[%d] ledger_seq rollback or repeat %d -> %d", ErrSequenceViolation, i, prevLedgerSeq, tr.LedgerSeq)
		}
		if tr.LedgerSeq != prevLedgerSeq+1 {
			return fmt.Errorf("%w: transition[%d] ledger_seq gap %d -> %d", ErrSequenceViolation, i, prevLedgerSeq, tr.LedgerSeq)
		}
		if tr.AuditSeq < prevAuditSeq {
			return fmt.Errorf("%w: transition[%d] audit_seq rollback %d -> %d", ErrSequenceViolation, i, prevAuditSeq, tr.AuditSeq)
		}
		if tr.AuditSeq == prevAuditSeq && prevAuditSeq > 0 && !EqualHexDigestConstantTime(tr.AuditHash, prevAuditHash) {
			return fmt.Errorf("%w: transition[%d] audit_hash equivocation at audit_seq %d", ErrAuditHashEquivocation, i, tr.AuditSeq)
		}

		seenTxIDs[tr.TxID] = struct{}{}
		seenHashes[tr.TransitionHash] = struct{}{}
		expectedPrevHash = tr.NextCommitmentHash
		prevLedgerSeq = tr.LedgerSeq
		prevAuditSeq = tr.AuditSeq
		prevAuditHash = tr.AuditHash
	}

	return nil
}

// VerifyStateCommitmentHistory verifies an ordered sequence of StateCommitments
// from snapshots[0] to snapshots[k]:
//   - validates every snapshot's structural invariants and CommitmentHash;
//   - enforces consistent DomainContext (ProtocolVersion, InstanceID, NetworkID)
//     across all snapshots;
//   - enforces monotonic LedgerSeq, AuditSeq, and EntryCount, plus
//     non-equivocation when consecutive snapshots share LedgerSeq or AuditSeq;
//   - verifies at every step i -> i+1 an RFC 6962 ConsistencyProof proving
//     snapshots[i].EntriesRoot (EntryCount_i) is an exact append-only prefix of
//     snapshots[i+1].EntriesRoot (EntryCount_{i+1});
//   - when transitions is non-empty, verifies VerifyTransitionChain (or exact
//     anchored subchain continuity when snapshots[0].LedgerSeq > 0) links
//     snapshots[0].CommitmentHash through every intermediate snapshot to
//     snapshots[k].CommitmentHash.
func VerifyStateCommitmentHistory(
	snapshots []StateCommitment,
	consistencyProofs []ConsistencyProof,
	transitions []LedgerTransition,
) error {
	if len(snapshots) == 0 {
		return fmt.Errorf("%w: snapshots must not be empty", ErrInvalidCommitmentHistory)
	}
	if len(consistencyProofs) != len(snapshots)-1 {
		return fmt.Errorf("%w: expected %d consistency proof(s) for %d snapshot(s), got %d",
			ErrInvalidMerkleProof, len(snapshots)-1, len(snapshots), len(consistencyProofs))
	}

	emptyHex := hex.EncodeToString(emptyMerkleRoot[:])
	baseCtx := snapshots[0].DomainContext()

	roots := make([][32]byte, len(snapshots))
	entryCounts := make([]int, len(snapshots))

	for i, snap := range snapshots {
		if err := validateStateCommitmentShape(snap); err != nil {
			return fmt.Errorf("snapshot[%d]: %w", i, err)
		}
		if snap.EntryCount > math.MaxInt {
			return fmt.Errorf("%w: snapshot[%d] entry_count %d overflows int", ErrSequenceViolation, i, snap.EntryCount)
		}
		if snap.EntryCount == 0 && !EqualHexDigestConstantTime(snap.EntriesRoot, emptyHex) {
			return fmt.Errorf("%w: snapshot[%d] entry_count 0 entries_root does not match empty merkle root",
				ErrCommitmentMismatch, i)
		}

		if i > 0 {
			if snap.ProtocolVersion != baseCtx.ProtocolVersion {
				return fmt.Errorf("%w: snapshot[%d] protocol_version %q != %q",
					ErrProtocolVersionMismatch, i, snap.ProtocolVersion, baseCtx.ProtocolVersion)
			}
			if snap.InstanceID != baseCtx.InstanceID {
				return fmt.Errorf("%w: snapshot[%d] instance_id %q != %q",
					ErrCrossInstanceReplay, i, snap.InstanceID, baseCtx.InstanceID)
			}
			if snap.NetworkID != baseCtx.NetworkID {
				return fmt.Errorf("%w: snapshot[%d] network_id %q != %q",
					ErrCrossNetworkReplay, i, snap.NetworkID, baseCtx.NetworkID)
			}
		}

		root, err := decodeRoot32(snap.EntriesRoot)
		if err != nil {
			return fmt.Errorf("snapshot[%d]: %w", i, err)
		}
		roots[i] = root
		entryCounts[i] = int(snap.EntryCount)
	}

	for i := 0; i < len(snapshots)-1; i++ {
		prev := snapshots[i]
		next := snapshots[i+1]

		if next.LedgerSeq < prev.LedgerSeq {
			return fmt.Errorf("%w: snapshot[%d->%d] %d -> %d", ErrLedgerSeqRollback, i, i+1, prev.LedgerSeq, next.LedgerSeq)
		}
		if next.AuditSeq < prev.AuditSeq {
			return fmt.Errorf("%w: snapshot[%d->%d] %d -> %d", ErrAuditSeqRollback, i, i+1, prev.AuditSeq, next.AuditSeq)
		}
		if next.EntryCount < prev.EntryCount {
			return fmt.Errorf("%w: snapshot[%d->%d] %d -> %d", ErrEntryCountRollback, i, i+1, prev.EntryCount, next.EntryCount)
		}
		if next.AuditSeq == prev.AuditSeq {
			if !EqualHexDigestConstantTime(prev.AuditHash, next.AuditHash) ||
				!EqualHexDigestConstantTime(prev.AuditRoot, next.AuditRoot) {
				return fmt.Errorf("%w: snapshot[%d->%d] at audit_seq %d", ErrAuditHashEquivocation, i, i+1, next.AuditSeq)
			}
		}
		if next.LedgerSeq == prev.LedgerSeq {
			if next.EntryCount != prev.EntryCount ||
				!EqualHexDigestConstantTime(prev.EntriesRoot, next.EntriesRoot) {
				return fmt.Errorf("%w: snapshot[%d->%d] entries diverged at ledger_seq %d",
					ErrCommitmentEquivocation, i, i+1, next.LedgerSeq)
			}
		}
		if next.LedgerSeq == prev.LedgerSeq && next.AuditSeq == prev.AuditSeq {
			if next.AccountCount != prev.AccountCount ||
				!EqualHexDigestConstantTime(prev.AccountsRoot, next.AccountsRoot) ||
				!EqualHexDigestConstantTime(prev.CommitmentHash, next.CommitmentHash) {
				return fmt.Errorf("%w: snapshot[%d->%d] commitment diverged at ledger_seq %d, audit_seq %d",
					ErrCommitmentEquivocation, i, i+1, next.LedgerSeq, next.AuditSeq)
			}
		}

		proof := consistencyProofs[i]
		if err := VerifyConsistencyProofAgainst(&proof, entryCounts[i], entryCounts[i+1], roots[i], roots[i+1]); err != nil {
			return fmt.Errorf("snapshot[%d->%d] consistency proof: %w", i, i+1, err)
		}
	}

	if len(transitions) > 0 {
		start := snapshots[0]
		if start.LedgerSeq == 0 {
			if err := VerifyTransitionChain(start.CommitmentHash, baseCtx, transitions); err != nil {
				return err
			}
			if transitions[0].AuditSeq < start.AuditSeq {
				return fmt.Errorf("%w: transition[0] audit_seq %d regressed below initial snapshot %d",
					ErrSequenceViolation, transitions[0].AuditSeq, start.AuditSeq)
			}
			if transitions[0].AuditSeq == start.AuditSeq && start.AuditSeq > 0 &&
				!EqualHexDigestConstantTime(transitions[0].AuditHash, start.AuditHash) {
				return fmt.Errorf("%w: transition[0] audit_hash equivocation at audit_seq %d",
					ErrAuditHashEquivocation, transitions[0].AuditSeq)
			}
		} else {
			if err := verifyTransitionSubchain(start, baseCtx, transitions); err != nil {
				return err
			}
		}

		lastSnap := snapshots[len(snapshots)-1]
		lastTr := transitions[len(transitions)-1]
		if lastTr.LedgerSeq != lastSnap.LedgerSeq ||
			!EqualHexDigestConstantTime(lastTr.NextCommitmentHash, lastSnap.CommitmentHash) {
			return fmt.Errorf("%w: transition chain ends at ledger_seq=%d hash=%s, want final snapshot ledger_seq=%d",
				ErrTransitionChainBroken, lastTr.LedgerSeq, lastTr.NextCommitmentHash, lastSnap.LedgerSeq)
		}

		for j := 1; j < len(snapshots); j++ {
			snap := snapshots[j]
			if snap.LedgerSeq == start.LedgerSeq {
				if !EqualHexDigestConstantTime(snap.CommitmentHash, start.CommitmentHash) {
					return fmt.Errorf("%w: snapshot[%d] at starting ledger_seq %d does not match initial commitment",
						ErrTransitionChainBroken, j, snap.LedgerSeq)
				}
				continue
			}
			offset := snap.LedgerSeq - start.LedgerSeq - 1
			if offset < 0 || offset >= int64(len(transitions)) {
				return fmt.Errorf("%w: snapshot[%d] ledger_seq %d outside verified transition range",
					ErrTransitionChainBroken, j, snap.LedgerSeq)
			}
			if !EqualHexDigestConstantTime(transitions[offset].NextCommitmentHash, snap.CommitmentHash) {
				return fmt.Errorf("%w: snapshot[%d] commitment_hash does not match transition at ledger_seq %d",
					ErrTransitionChainBroken, j, snap.LedgerSeq)
			}
		}
	}

	return nil
}
