package disclosure

import (
	"crypto/ed25519"
	"encoding/hex"
	"errors"
	"fmt"
	"sort"

	"github.com/djshellshoxxx/circula/internal/statecommit"
)

const (
	// WitnessGossipSchemaV1 identifies the schema version of WitnessGossipObservation.
	WitnessGossipSchemaV1 = "circula.witness.gossip.v1"

	// WitnessEquivocationSchemaV1 identifies the schema version of EquivocationProof.
	WitnessEquivocationSchemaV1 = "circula.witness.equivocation.v1"

	// DomainWitnessGossipV1 is the raw domain separation prefix for peer witness
	// gossip observations. It is strictly disjoint from WitnessAnchorDomainV1
	// ("circula.witness.anchor.v1\n") and statecommit.DomainCheckpointV1
	// ("circula.checkpoint.v1\n").
	DomainWitnessGossipV1 = "circula.witness.gossip.v1\n"

	// EquivocationKindAuditHash indicates two quorum-signed records at equal
	// audit_seq attested conflicting audit_hash digests.
	EquivocationKindAuditHash = "audit_hash_equivocation"

	// EquivocationKindStateRoot indicates two quorum-signed records at equal
	// (audit_seq, ledger_seq) attested conflicting state_root digests.
	EquivocationKindStateRoot = "state_root_equivocation"

	// EquivocationKindRollback indicates two quorum-signed records provably
	// contradict monotonic progression via cross-counter inversion or strictly
	// later signed created_at_ms paired with a regressed sequence counter.
	EquivocationKindRollback = "rollback_regression"

	// maxWitnessAttestations bounds attestations inside a WitnessRecord.
	maxWitnessAttestations = 64
)

var (
	// ErrInvalidGossipObservation indicates a structurally malformed WitnessGossipObservation.
	ErrInvalidGossipObservation = errors.New("disclosure: invalid witness gossip observation")

	// ErrInvalidEquivocationProof indicates a structurally malformed EquivocationProof.
	ErrInvalidEquivocationProof = errors.New("disclosure: invalid witness equivocation proof")

	// ErrNoEquivocationContradiction indicates two verified WitnessRecords do not
	// provably contradict each other under the claimed equivocation kind.
	ErrNoEquivocationContradiction = errors.New("disclosure: records do not prove claimed equivocation")
)

// WitnessGossipObservation is a peer-witness-signed observation carrying a
// blinded WitnessRecord (zero network UUIDv7, zero member/tx data) under
// schema circula.witness.gossip.v1.
type WitnessGossipObservation struct {
	SchemaVersion      string        `json:"schema_version"`
	PeerWitnessID      string        `json:"peer_witness_id"`
	ObservedAtMs       int64         `json:"observed_at_ms"`
	Record             WitnessRecord `json:"record"`
	GossipSignatureHex string        `json:"gossip_signature_hex"`
}

// EquivocationProof is a portable, third-party-verifiable cryptographic proof
// that two M-of-N witness-quorum-signed WitnessRecords for the same
// BlindedScopeID provably contradict each other.
type EquivocationProof struct {
	SchemaVersion  string        `json:"schema_version"`
	BlindedScopeID string        `json:"blinded_scope_id"`
	Kind           string        `json:"kind"`
	RecordA        WitnessRecord `json:"record_a"`
	RecordB        WitnessRecord `json:"record_b"`
	DetectedAtMs   int64         `json:"detected_at_ms"`
}

// GossipReconciliationResult summarizes fail-closed verification and
// cross-observation equivocation detection across blinded witness gossip.
type GossipReconciliationResult struct {
	VerifiedObservations int                       `json:"verified_observations"`
	Scopes               map[string]*WitnessRecord `json:"scopes"`
	Equivocations        []EquivocationProof       `json:"equivocations,omitempty"`
	Consistent           bool                      `json:"consistent"`
}

// CanonicalGossipObservationBytes encodes the canonical length-prefixed binary
// signing preimage for obs (excluding GossipSignatureHex):
//
//	"circula.witness.gossip.v1\n"
//	|| lp(schema_version)
//	|| lp(peer_witness_id)
//	|| I64_BE(observed_at_ms)
//	|| lp(record.summary.schema_version)
//	|| lp(record.summary.blinded_scope_id)
//	|| I64_BE(record.summary.audit_seq)
//	|| lp(record.summary.audit_hash)
//	|| I64_BE(record.summary.ledger_seq)
//	|| I64_BE(record.summary.backup_seq)
//	|| lp(record.summary.state_root)
//	|| I64_BE(record.summary.created_at_ms)
//	|| U64_BE(len(record.attestations))
//	|| [lp(att.witness_id) || lp(att.signature_hex) for att in sorted record.attestations]
func CanonicalGossipObservationBytes(obs WitnessGossipObservation) ([]byte, error) {
	if obs.SchemaVersion != WitnessGossipSchemaV1 {
		return nil, fmt.Errorf("%w: unsupported schema_version %q", ErrInvalidGossipObservation, obs.SchemaVersion)
	}
	if obs.PeerWitnessID == "" || len(obs.PeerWitnessID) > 128 || hasControlChars(obs.PeerWitnessID) {
		return nil, fmt.Errorf("%w: invalid peer_witness_id %q", ErrInvalidGossipObservation, obs.PeerWitnessID)
	}
	if obs.ObservedAtMs <= 0 {
		return nil, fmt.Errorf("%w: observed_at_ms must be positive", ErrInvalidGossipObservation)
	}
	if err := obs.Record.Summary.Validate(); err != nil {
		return nil, err
	}
	if err := validateCanonicalAttestations(obs.Record.Attestations); err != nil {
		return nil, err
	}

	s := obs.Record.Summary
	buf := make([]byte, 0, 512)
	buf = append(buf, DomainWitnessGossipV1...)
	buf = statecommit.AppendString(buf, obs.SchemaVersion)
	buf = statecommit.AppendString(buf, obs.PeerWitnessID)
	buf = statecommit.AppendInt64(buf, obs.ObservedAtMs)

	buf = statecommit.AppendString(buf, s.SchemaVersion)
	buf = statecommit.AppendString(buf, s.BlindedScopeID)
	buf = statecommit.AppendInt64(buf, s.AuditSeq)
	buf = statecommit.AppendString(buf, s.AuditHash)
	buf = statecommit.AppendInt64(buf, s.LedgerSeq)
	buf = statecommit.AppendInt64(buf, s.BackupSeq)
	buf = statecommit.AppendString(buf, s.StateRoot)
	buf = statecommit.AppendInt64(buf, s.CreatedAtMs)

	buf = statecommit.AppendUint64(buf, uint64(len(obs.Record.Attestations))) //nolint:gosec // G115: len is non-negative
	for _, att := range obs.Record.Attestations {
		buf = statecommit.AppendString(buf, att.WitnessID)
		buf = statecommit.AppendString(buf, att.SignatureHex)
	}
	return buf, nil
}

func validateCanonicalAttestations(atts []WitnessAttestation) error {
	if len(atts) == 0 || len(atts) > maxWitnessAttestations {
		return fmt.Errorf("%w: attestations count %d outside 1..%d", ErrInvalidGossipObservation, len(atts), maxWitnessAttestations)
	}
	for i, att := range atts {
		if att.WitnessID == "" || len(att.WitnessID) > 128 || hasControlChars(att.WitnessID) {
			return fmt.Errorf("%w: invalid attestation witness_id %q", ErrInvalidGossipObservation, att.WitnessID)
		}
		if _, err := statecommit.DecodeStrictLowerHex(att.SignatureHex, ed25519.SignatureSize); err != nil {
			return fmt.Errorf("%w: invalid attestation signature_hex for %q", ErrInvalidSignature, att.WitnessID)
		}
		if i > 0 {
			if att.WitnessID == atts[i-1].WitnessID {
				return fmt.Errorf("%w: %q", ErrDuplicateWitness, att.WitnessID)
			}
			if att.WitnessID < atts[i-1].WitnessID {
				return fmt.Errorf("%w: attestations must be sorted ascending by witness_id", ErrInvalidGossipObservation)
			}
		}
	}
	return nil
}

// SignGossipObservation signs record under DomainWitnessGossipV1 using cosigner's
// Ed25519 key. Attestations are defensively cloned and sorted ascending by
// WitnessID before signing.
func SignGossipObservation(
	cosigner *Ed25519WitnessCosigner,
	record WitnessRecord,
	observedAtMs int64,
) (WitnessGossipObservation, error) {
	if cosigner == nil {
		return WitnessGossipObservation{}, fmt.Errorf("%w: nil witness cosigner", ErrInvalidGossipObservation)
	}
	if observedAtMs <= 0 {
		return WitnessGossipObservation{}, fmt.Errorf("%w: observed_at_ms must be positive", ErrInvalidGossipObservation)
	}
	if err := record.Summary.Validate(); err != nil {
		return WitnessGossipObservation{}, err
	}

	cloned := cloneWitnessRecord(record)
	sort.Slice(cloned.Attestations, func(i, j int) bool {
		return cloned.Attestations[i].WitnessID < cloned.Attestations[j].WitnessID
	})
	if err := validateCanonicalAttestations(cloned.Attestations); err != nil {
		return WitnessGossipObservation{}, err
	}

	obs := WitnessGossipObservation{
		SchemaVersion: WitnessGossipSchemaV1,
		PeerWitnessID: cosigner.WitnessID(),
		ObservedAtMs:  observedAtMs,
		Record:        cloned,
	}
	preimage, err := CanonicalGossipObservationBytes(obs)
	if err != nil {
		return WitnessGossipObservation{}, err
	}

	cosigner.mu.RLock()
	defer cosigner.mu.RUnlock()
	if cosigner.closed || len(cosigner.priv) != ed25519.PrivateKeySize {
		return WitnessGossipObservation{}, ErrSignerClosed
	}
	sig := ed25519.Sign(cosigner.priv, preimage)
	obs.GossipSignatureHex = hex.EncodeToString(sig)
	return obs, nil
}

// VerifyGossipObservation verifies obs fail-closed against the pinned witness
// roster and quorum threshold:
//  1. Validates witnessKeys and quorumThreshold (rejecting invalid/small-order or duplicate keys).
//  2. Verifies obs.GossipSignatureHex strictly under witnessKeys[obs.PeerWitnessID]
//     over CanonicalGossipObservationBytes(obs).
//  3. Verifies obs.Record carries a valid M-of-N witness quorum under witnessKeys.
func VerifyGossipObservation(
	obs WitnessGossipObservation,
	witnessKeys map[string]statecommit.Ed25519PublicKey,
	quorumThreshold int,
) error {
	coord, err := coordinatorFromWitnessKeys(witnessKeys, quorumThreshold)
	if err != nil {
		return err
	}
	return verifyGossipWithCoordinator(obs, coord, witnessKeys)
}

func verifyGossipWithCoordinator(
	obs WitnessGossipObservation,
	coord *QuorumWitnessCoordinator,
	witnessKeys map[string]statecommit.Ed25519PublicKey,
) error {
	preimage, err := CanonicalGossipObservationBytes(obs)
	if err != nil {
		return err
	}
	peerPub, ok := witnessKeys[obs.PeerWitnessID]
	if !ok {
		return fmt.Errorf("%w: peer_witness_id %q", ErrUnknownWitness, obs.PeerWitnessID)
	}
	sigBytes, err := statecommit.DecodeStrictLowerHex(obs.GossipSignatureHex, ed25519.SignatureSize)
	if err != nil {
		return fmt.Errorf("%w: malformed gossip_signature_hex", ErrInvalidSignature)
	}
	if err := peerPub.VerifyStrict(preimage, sigBytes); err != nil {
		return fmt.Errorf("%w: peer %q gossip signature failed: %w", ErrInvalidSignature, obs.PeerWitnessID, err)
	}
	if err := coord.VerifyRecord(obs.Record); err != nil {
		return err
	}
	return nil
}

// ReconcileWitnessGossip verifies EVERY gossip observation's peer signature AND
// underlying M-of-N witness quorum FIRST (fail-closed), then reconciles all
// verified observations per BlindedScopeID to detect conflicting audit_hash,
// conflicting state_root at equal (audit_seq, ledger_seq), or sequence rollback
// regressions and construct portable, third-party-verifiable EquivocationProofs.
func ReconcileWitnessGossip(
	observations []WitnessGossipObservation,
	witnessKeys map[string]statecommit.Ed25519PublicKey,
	quorumThreshold int,
) (*GossipReconciliationResult, error) {
	coord, err := coordinatorFromWitnessKeys(witnessKeys, quorumThreshold)
	if err != nil {
		return nil, err
	}

	// 1. Fail-closed verification of EVERY gossip signature AND M-of-N quorum FIRST.
	byScope := make(map[string][]WitnessGossipObservation)
	for i, obs := range observations {
		if err := verifyGossipWithCoordinator(obs, coord, witnessKeys); err != nil {
			return nil, fmt.Errorf("observation[%d]: %w", i, err)
		}
		scope := obs.Record.Summary.BlindedScopeID
		byScope[scope] = append(byScope[scope], obs)
	}

	scopeIDs := make([]string, 0, len(byScope))
	for scope := range byScope {
		scopeIDs = append(scopeIDs, scope)
	}
	sort.Strings(scopeIDs)

	res := &GossipReconciliationResult{
		VerifiedObservations: len(observations),
		Scopes:               make(map[string]*WitnessRecord, len(scopeIDs)),
		Consistent:           true,
	}

	type proofDedupKey struct {
		scope string
		kind  string
		sA    WitnessCheckpointSummary
		sB    WitnessCheckpointSummary
	}
	seenProofs := make(map[proofDedupKey]struct{})

	// 2. Detect split-view equivocations and rollbacks per blinded scope.
	for _, scope := range scopeIDs {
		scopeObs := byScope[scope]
		var latest WitnessRecord
		hasLatest := false

		for i := range scopeObs {
			rec := cloneWitnessRecord(scopeObs[i].Record)
			if !hasLatest || compareSummaryRank(rec.Summary, latest.Summary) > 0 {
				latest = rec
				hasLatest = true
			}
			for j := i + 1; j < len(scopeObs); j++ {
				recA := cloneWitnessRecord(scopeObs[i].Record)
				recB := cloneWitnessRecord(scopeObs[j].Record)
				kind := classifyEquivocationKind(recA.Summary, recB.Summary)
				if kind == "" {
					continue
				}
				if compareSummaryCanonical(recA.Summary, recB.Summary) > 0 {
					recA, recB = recB, recA
				}
				dk := proofDedupKey{
					scope: scope,
					kind:  kind,
					sA:    recA.Summary,
					sB:    recB.Summary,
				}
				if _, dup := seenProofs[dk]; dup {
					continue
				}
				seenProofs[dk] = struct{}{}

				detectedAt := scopeObs[i].ObservedAtMs
				if scopeObs[j].ObservedAtMs > detectedAt {
					detectedAt = scopeObs[j].ObservedAtMs
				}
				res.Equivocations = append(res.Equivocations, EquivocationProof{
					SchemaVersion:  WitnessEquivocationSchemaV1,
					BlindedScopeID: scope,
					Kind:           kind,
					RecordA:        recA,
					RecordB:        recB,
					DetectedAtMs:   detectedAt,
				})
			}
		}
		if hasLatest {
			latestCopy := cloneWitnessRecord(latest)
			res.Scopes[scope] = &latestCopy
		}
	}

	sort.Slice(res.Equivocations, func(i, j int) bool {
		if res.Equivocations[i].BlindedScopeID != res.Equivocations[j].BlindedScopeID {
			return res.Equivocations[i].BlindedScopeID < res.Equivocations[j].BlindedScopeID
		}
		if res.Equivocations[i].Kind != res.Equivocations[j].Kind {
			return res.Equivocations[i].Kind < res.Equivocations[j].Kind
		}
		if c := compareSummaryCanonical(res.Equivocations[i].RecordA.Summary, res.Equivocations[j].RecordA.Summary); c != 0 {
			return c < 0
		}
		return compareSummaryCanonical(res.Equivocations[i].RecordB.Summary, res.Equivocations[j].RecordB.Summary) < 0
	})

	res.Consistent = len(res.Equivocations) == 0
	return res, nil
}

// VerifyEquivocationProof independently verifies a portable EquivocationProof:
//  1. Validates proof envelope, BlindedScopeID, Kind, and DetectedAtMs.
//  2. Verifies BOTH RecordA and RecordB carry valid M-of-N witness quorums
//     under pinned witnessKeys.
//  3. Verifies both records share proof.BlindedScopeID.
//  4. Verifies the two records provably contradict each other under proof.Kind,
//     rejecting false-accusation or forged equivocation proofs fail-closed.
func VerifyEquivocationProof(
	proof EquivocationProof,
	witnessKeys map[string]statecommit.Ed25519PublicKey,
	quorumThreshold int,
) error {
	if proof.SchemaVersion != WitnessEquivocationSchemaV1 {
		return fmt.Errorf("%w: unsupported schema_version %q", ErrInvalidEquivocationProof, proof.SchemaVersion)
	}
	if !statecommit.IsLowerHex64(proof.BlindedScopeID) {
		return fmt.Errorf("%w: invalid blinded_scope_id", ErrInvalidEquivocationProof)
	}
	if proof.DetectedAtMs <= 0 {
		return fmt.Errorf("%w: detected_at_ms must be positive", ErrInvalidEquivocationProof)
	}
	switch proof.Kind {
	case EquivocationKindAuditHash, EquivocationKindStateRoot, EquivocationKindRollback:
	default:
		return fmt.Errorf("%w: unsupported equivocation kind %q", ErrInvalidEquivocationProof, proof.Kind)
	}

	coord, err := coordinatorFromWitnessKeys(witnessKeys, quorumThreshold)
	if err != nil {
		return err
	}
	if err := coord.VerifyRecord(proof.RecordA); err != nil {
		return fmt.Errorf("record_a quorum verification failed: %w", err)
	}
	if err := coord.VerifyRecord(proof.RecordB); err != nil {
		return fmt.Errorf("record_b quorum verification failed: %w", err)
	}

	sA := proof.RecordA.Summary
	sB := proof.RecordB.Summary
	if !statecommit.ConstantTimeEqualStrings(sA.BlindedScopeID, proof.BlindedScopeID) ||
		!statecommit.ConstantTimeEqualStrings(sB.BlindedScopeID, proof.BlindedScopeID) {
		return ErrScopeMismatch
	}

	switch proof.Kind {
	case EquivocationKindAuditHash:
		if sA.AuditSeq == sB.AuditSeq && !statecommit.ConstantTimeEqualStrings(sA.AuditHash, sB.AuditHash) {
			return nil
		}
		return fmt.Errorf("%w: records do not have conflicting audit_hash at equal audit_seq", ErrNoEquivocationContradiction)

	case EquivocationKindStateRoot:
		if sA.AuditSeq == sB.AuditSeq && sA.LedgerSeq == sB.LedgerSeq &&
			!statecommit.ConstantTimeEqualStrings(sA.StateRoot, sB.StateRoot) {
			return nil
		}
		return fmt.Errorf("%w: records do not have conflicting state_root at equal (audit_seq, ledger_seq)", ErrNoEquivocationContradiction)

	case EquivocationKindRollback:
		if isRollbackContradiction(sA, sB) {
			return nil
		}
		return fmt.Errorf("%w: records are monotonically consistent and do not prove rollback", ErrNoEquivocationContradiction)
	}

	return ErrNoEquivocationContradiction
}

func coordinatorFromWitnessKeys(
	witnessKeys map[string]statecommit.Ed25519PublicKey,
	quorumThreshold int,
) (*QuorumWitnessCoordinator, error) {
	if len(witnessKeys) == 0 {
		return nil, fmt.Errorf("%w: empty witness roster", ErrInvalidQuorumConfig)
	}
	ids := make([]string, 0, len(witnessKeys))
	for id := range witnessKeys {
		ids = append(ids, id)
	}
	sort.Strings(ids)

	trusted := make([]TrustedWitness, 0, len(ids))
	for _, id := range ids {
		pk := witnessKeys[id]
		if !pk.IsValid() {
			return nil, fmt.Errorf("%w: witness %q: %w", ErrInvalidQuorumConfig, id, ErrInvalidPublicKey)
		}
		trusted = append(trusted, TrustedWitness{
			WitnessID: id,
			PublicKey: pk.Bytes(),
		})
	}
	return NewQuorumWitnessCoordinator(quorumThreshold, trusted)
}

func classifyEquivocationKind(sA, sB WitnessCheckpointSummary) string {
	if sA.AuditSeq == sB.AuditSeq && !statecommit.ConstantTimeEqualStrings(sA.AuditHash, sB.AuditHash) {
		return EquivocationKindAuditHash
	}
	if sA.AuditSeq == sB.AuditSeq && sA.LedgerSeq == sB.LedgerSeq &&
		!statecommit.ConstantTimeEqualStrings(sA.StateRoot, sB.StateRoot) {
		return EquivocationKindStateRoot
	}
	if isRollbackContradiction(sA, sB) {
		return EquivocationKindRollback
	}
	return ""
}

// isRollbackContradiction reports whether two summaries provably violate
// monotonic sequence progression without false-positiving on honest earlier vs.
// later checkpoints:
//  1. Cross-counter vector-clock inversion: neither sA <= sB nor sB <= sA
//     componentwise across (AuditSeq, LedgerSeq, BackupSeq).
//  2. Signed timestamp sequence regression: one summary carries a strictly
//     greater CreatedAtMs while regressing at least one sequence counter below
//     the other summary.
func isRollbackContradiction(sA, sB WitnessCheckpointSummary) bool {
	aLeqB := sA.AuditSeq <= sB.AuditSeq && sA.LedgerSeq <= sB.LedgerSeq && sA.BackupSeq <= sB.BackupSeq
	bLeqA := sB.AuditSeq <= sA.AuditSeq && sB.LedgerSeq <= sA.LedgerSeq && sB.BackupSeq <= sA.BackupSeq
	if !aLeqB && !bLeqA {
		return true
	}
	if sB.CreatedAtMs > sA.CreatedAtMs &&
		(sB.AuditSeq < sA.AuditSeq || sB.LedgerSeq < sA.LedgerSeq || sB.BackupSeq < sA.BackupSeq) {
		return true
	}
	if sA.CreatedAtMs > sB.CreatedAtMs &&
		(sA.AuditSeq < sB.AuditSeq || sA.LedgerSeq < sB.LedgerSeq || sA.BackupSeq < sB.BackupSeq) {
		return true
	}
	return false
}

func compareSummaryRank(a, b WitnessCheckpointSummary) int {
	if a.AuditSeq != b.AuditSeq {
		if a.AuditSeq < b.AuditSeq {
			return -1
		}
		return 1
	}
	if a.LedgerSeq != b.LedgerSeq {
		if a.LedgerSeq < b.LedgerSeq {
			return -1
		}
		return 1
	}
	if a.BackupSeq != b.BackupSeq {
		if a.BackupSeq < b.BackupSeq {
			return -1
		}
		return 1
	}
	if a.CreatedAtMs != b.CreatedAtMs {
		if a.CreatedAtMs < b.CreatedAtMs {
			return -1
		}
		return 1
	}
	return 0
}

func compareSummaryCanonical(a, b WitnessCheckpointSummary) int {
	if c := compareSummaryRank(a, b); c != 0 {
		return c
	}
	if a.AuditHash != b.AuditHash {
		if a.AuditHash < b.AuditHash {
			return -1
		}
		return 1
	}
	if a.StateRoot != b.StateRoot {
		if a.StateRoot < b.StateRoot {
			return -1
		}
		return 1
	}
	return 0
}
