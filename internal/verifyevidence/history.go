package verifyevidence

import (
	"bytes"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"sort"
	"time"
)

// CheckpointDomainV1 is the raw 22-byte domain separation prefix for
// CPS-013 §6.2 single-scope external signed checkpoints.
const CheckpointDomainV1 = "circula.checkpoint.v1\n"

// AnchorCheckpoint represents one scope head inside a CPS-013 v2 audit anchor.
type AnchorCheckpoint struct {
	Seq  int64  `json:"seq"`
	Hash string `json:"hash"`
}

// AnchorNetwork represents one network head inside a CPS-013 v2 audit anchor.
type AnchorNetwork struct {
	NetworkID string `json:"network_id"`
	Slug      string `json:"slug"`
	Seq       int64  `json:"seq"`
	Hash      string `json:"hash"`
}

// AuditAnchorV2 mirrors cmd/circula/auditanchor.go's auditAnchor struct field
// order byte-for-byte so HMAC-SHA256 verification matches the reference CLI.
type AuditAnchorV2 struct {
	Version   int               `json:"version"`
	CreatedAt string            `json:"created_at"`
	DBID      string            `json:"db_id"`
	Networks  []AnchorNetwork   `json:"networks"`
	Platform  *AnchorCheckpoint `json:"platform,omitempty"`
	MAC       string            `json:"mac,omitempty"`
}

// ComputeAnchorMAC computes the lowercase hex HMAC-SHA256 over anchor with
// MAC cleared, matching cmd/circula/auditanchor.go byte-for-byte.
func ComputeAnchorMAC(anchor AuditAnchorV2, hmacKey []byte) (string, error) {
	anchor.MAC = ""
	b, err := json.Marshal(anchor)
	if err != nil {
		return "", err
	}
	m := hmac.New(sha256.New, hmacKey)
	_, _ = m.Write(b)
	return hex.EncodeToString(m.Sum(nil)), nil
}

// ComputeAnchorDBID derives the 16-char lowercase hex database identity from
// the earliest audit event ordered by (occurred_at, network_id, seq), matching
// cmd/circula/auditanchor.go's anchorDBID.
func ComputeAnchorDBID(events []AuditEventSnapshot) string {
	if len(events) == 0 {
		return ""
	}
	first := events[0]
	for _, e := range events[1:] {
		if e.OccurredAtUnixMs < first.OccurredAtUnixMs ||
			(e.OccurredAtUnixMs == first.OccurredAtUnixMs && e.NetworkID < first.NetworkID) ||
			(e.OccurredAtUnixMs == first.OccurredAtUnixMs && e.NetworkID == first.NetworkID && e.Seq < first.Seq) {
			first = e
		}
	}
	sum := sha256.Sum256([]byte("circula-db-id:" + first.ID))
	return hex.EncodeToString(sum[:8])
}

// CheckpointPayload is the CPS-013 §6.2 single-scope checkpoint payload.
type CheckpointPayload struct {
	NetworkID   string `json:"network_id"`
	AuditSeq    int64  `json:"audit_seq"`
	AuditHash   string `json:"audit_hash"`
	LedgerSeq   int64  `json:"ledger_seq"`
	BackupSeq   int64  `json:"backup_seq"`
	CreatedAtMs int64  `json:"created_at_ms"`
}

// CheckpointAttestation is one witness signature in a CPS-013 §6.3 quorum envelope.
type CheckpointAttestation struct {
	SignerID     string `json:"signer_id"`
	SignatureHex string `json:"signature_hex"`
}

// CheckpointObservation carries one externally retained checkpoint (either a
// single-signer or M-of-N quorum envelope, or an unsigned observation).
type CheckpointObservation struct {
	Source       string                  `json:"source,omitempty"`
	ObservedAtMs int64                   `json:"observed_at_ms,omitempty"`
	Payload      CheckpointPayload       `json:"payload"`
	SignerID     string                  `json:"signer_id,omitempty"`
	SignatureHex string                  `json:"signature_hex,omitempty"`
	Attestations []CheckpointAttestation `json:"attestations,omitempty"`
}

// CanonicalCheckpointBytes encodes p into the exact CPS-013 §6.2 binary
// signing preimage used by circula-crypto / circula-wasm.
func CanonicalCheckpointBytes(p CheckpointPayload) []byte {
	size := len(CheckpointDomainV1) + 8 + len(p.NetworkID) + 8 + 8 + len(p.AuditHash) + 8 + 8 + 8
	buf := make([]byte, 0, size)
	buf = append(buf, CheckpointDomainV1...)
	buf = binary.BigEndian.AppendUint64(buf, uint64(len(p.NetworkID)))
	buf = append(buf, p.NetworkID...)
	buf = binary.BigEndian.AppendUint64(buf, uint64(p.AuditSeq))
	buf = binary.BigEndian.AppendUint64(buf, uint64(len(p.AuditHash)))
	buf = append(buf, p.AuditHash...)
	buf = binary.BigEndian.AppendUint64(buf, uint64(p.LedgerSeq))
	buf = binary.BigEndian.AppendUint64(buf, uint64(p.BackupSeq))
	buf = binary.BigEndian.AppendUint64(buf, uint64(p.CreatedAtMs))
	return buf
}

// MirrorRecord matches cmd/circula/auditmirror.go's metadata-only JSONL record.
type MirrorRecord struct {
	NetworkID  string `json:"network_id"`
	Seq        int64  `json:"seq"`
	ID         string `json:"id"`
	OccurredAt string `json:"occurred_at"`
	ActorType  string `json:"actor_type"`
	ActorID    string `json:"actor_id"`
	Action     string `json:"action"`
	TargetType string `json:"target_type"`
	TargetID   string `json:"target_id"`
	RequestID  string `json:"request_id"`
	PrevHash   string `json:"prev_hash"`
	Hash       string `json:"hash"`
}

func decodeStrictJSON(raw []byte, dst any) error {
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	if err := dec.Decode(dst); err != nil {
		return err
	}
	if _, err := dec.Token(); err != io.EOF {
		return fmt.Errorf("unexpected trailing JSON content")
	}
	return nil
}

func validAnchorCheckpoint(c AnchorCheckpoint) bool {
	if c.Seq == 0 {
		return c.Hash == ""
	}
	return c.Seq > 0 && validLowerHex64(c.Hash)
}

// VerifyAuditAnchorV2 strictly verifies a CPS-013 §4.1 v2 audit-anchor JSON
// document against an optional symmetric HMAC key, optional expected db_id,
// and supplied audit history events.
func VerifyAuditAnchorV2(anchorRaw []byte, hmacKey []byte, expectedDBID string, events []AuditEventSnapshot) *VerificationResult {
	res := newResult()
	res.addCheck("anchor.v2_decode_and_schema")

	var anchor *AuditAnchorV2
	if err := decodeStrictJSON(anchorRaw, &anchor); err != nil || anchor == nil {
		msg := "audit anchor is not a valid JSON object"
		if err != nil {
			msg = fmt.Sprintf("audit anchor JSON decode failed: %v", err)
		}
		res.addFailure(ErrInputInvalid, "anchor", "critical", "anchor", "audit_anchor", "", "CPS-013§4.1", msg)
		return res.finalize(GuaranteeFailed)
	}

	if anchor.Version != 2 {
		res.addFailure(ErrSchemaUnsupported, "anchor", "critical", "anchor", "audit_anchor", "", "CPS-013§4.1",
			fmt.Sprintf("unsupported audit anchor version %d (expected 2)", anchor.Version))
		return res.finalize(GuaranteeFailed)
	}
	if anchor.Platform == nil {
		res.addFailure(ErrInputInvalid, "anchor", "critical", "platform", "audit_anchor", "", "CPS-013§4.1",
			"version 2 audit anchor is missing required platform checkpoint")
	} else if !validAnchorCheckpoint(*anchor.Platform) {
		res.addFailure(ErrInputInvalid, "anchor", "critical", "platform", "audit_anchor", "", "CPS-013§4.1",
			"platform checkpoint must be either (seq=0, hash=\"\") or positive seq with 64-char lowercase hex hash")
	}

	seenNets := make(map[string]bool, len(anchor.Networks))
	nonEmpty := anchor.Platform != nil && anchor.Platform.Seq > 0
	for _, n := range anchor.Networks {
		if n.NetworkID == "" {
			res.addFailure(ErrInputInvalid, "anchor", "critical", "anchor", "audit_anchor", "", "CPS-013§4.1",
				"anchor network checkpoint has empty network_id")
			continue
		}
		if seenNets[n.NetworkID] {
			res.addFailure(ErrInputInvalid, "anchor", "critical", n.NetworkID, "audit_anchor", n.NetworkID, "CPS-013§4.1",
				fmt.Sprintf("duplicate network_id %q in audit anchor", n.NetworkID))
			continue
		}
		seenNets[n.NetworkID] = true
		if !validAnchorCheckpoint(AnchorCheckpoint{Seq: n.Seq, Hash: n.Hash}) {
			res.addFailure(ErrInputInvalid, "anchor", "critical", n.NetworkID, "audit_anchor", n.NetworkID, "CPS-013§4.1",
				fmt.Sprintf("network %q checkpoint has invalid seq/hash pair", n.NetworkID))
		}
		if n.Seq > 0 {
			nonEmpty = true
		}
	}

	if nonEmpty && anchor.DBID == "" {
		res.addFailure(ErrAnchorDBIDMismatch, "anchor", "critical", "anchor", "audit_anchor", "", "CPS-013§4.1",
			"non-empty version 2 audit anchor requires a non-empty db_id")
	}

	// HMAC verification: fail-closed when hmacKey is supplied; explicit warning when unkeyed.
	res.addCheck("anchor.v2_hmac_authentication")
	keyedOK := false
	if len(hmacKey) > 0 {
		if anchor.MAC == "" {
			res.addFailure(ErrAnchorMACInvalid, "anchor", "critical", "anchor", "audit_anchor", "", "CPS-013§4.1",
				"audit anchor has no MAC while an HMAC key was supplied")
		} else {
			wantMAC, err := ComputeAnchorMAC(*anchor, hmacKey)
			if err != nil {
				res.addFailure(ErrAnchorMACInvalid, "anchor", "critical", "anchor", "audit_anchor", "", "CPS-013§4.1",
					fmt.Sprintf("failed to compute anchor MAC: %v", err))
			} else if !validLowerHex64(anchor.MAC) || !hmac.Equal([]byte(wantMAC), []byte(anchor.MAC)) {
				res.addFailure(ErrAnchorMACInvalid, "anchor", "critical", "anchor", "audit_anchor", "", "CPS-013§4.1",
					"audit anchor HMAC-SHA256 verification failed: anchor altered or key differs")
			} else {
				keyedOK = true
			}
		}
		res.addTrustAssumption(WarnHMACKeyHolderRisk)
		res.addResidualRisk("an operator holding the symmetric audit-anchor HMAC key could rewrite both the database and anchor file")
	} else {
		res.addTrustAssumption(WarnUnkeyedAnchor)
		res.addTrustAssumption(WarnLocalHashChainOnly)
		res.addResidualRisk(WarnUnkeyedAnchor)
		if anchor.MAC != "" {
			res.addResidualRisk("anchor carries a mac field that was NOT verified because no HMAC key was supplied")
		}
	}

	// Database ID verification.
	res.addCheck("anchor.v2_db_id")
	if expectedDBID != "" && anchor.DBID != "" && !ctEqualString(anchor.DBID, expectedDBID) {
		res.addFailure(ErrAnchorDBIDMismatch, "anchor", "critical", "anchor", "audit_anchor", anchor.DBID, "CPS-013§4.1",
			fmt.Sprintf("anchor db_id %q does not match expected %q", anchor.DBID, expectedDBID))
	} else if expectedDBID != "" && nonEmpty && anchor.DBID == "" {
		res.addFailure(ErrAnchorDBIDMismatch, "anchor", "critical", "anchor", "audit_anchor", "", "CPS-013§4.1",
			fmt.Sprintf("non-empty anchor missing db_id (expected %q)", expectedDBID))
	}

	// Index supplied audit events by (scope, seq) and detect internal equivocation.
	res.addCheck("anchor.v2_history_crosscheck")
	type scopeSeq struct {
		scope string
		seq   int64
	}
	eventHashes := make(map[scopeSeq]string, len(events))
	maxSeqByScope := make(map[string]int64)
	for _, ev := range events {
		k := scopeSeq{scope: ev.NetworkID, seq: ev.Seq}
		if prevHash, exists := eventHashes[k]; exists {
			if !ctEqualString(prevHash, ev.Hash) {
				res.addFailure(ErrEquivocationDetected, "history", "critical", scopeLabel(ev.NetworkID), "audit_event", ev.ID, "CPS-013",
					fmt.Sprintf("conflicting audit hashes supplied for scope %q at seq %d", scopeLabel(ev.NetworkID), ev.Seq))
			}
			continue
		}
		eventHashes[k] = ev.Hash
		if ev.Seq > maxSeqByScope[ev.NetworkID] {
			maxSeqByScope[ev.NetworkID] = ev.Seq
		}
	}

	checkScope := func(scopeID, label string, cp AnchorCheckpoint) {
		if cp.Seq == 0 {
			return
		}
		gotHash, exists := eventHashes[scopeSeq{scope: scopeID, seq: cp.Seq}]
		if !exists {
			res.addFailure(ErrAnchorHistoryMismatch, "anchor", "critical", scopeLabel(scopeID), "audit_anchor", label, "CPS-013§4.1",
				fmt.Sprintf("%s: anchored event seq %d is missing from supplied history (max seq %d): rollback, truncation, or missing scope",
					label, cp.Seq, maxSeqByScope[scopeID]))
			return
		}
		if !ctEqualString(gotHash, cp.Hash) {
			res.addFailure(ErrAnchorHistoryMismatch, "anchor", "critical", scopeLabel(scopeID), "audit_anchor", label, "CPS-013§4.1",
				fmt.Sprintf("%s: event seq %d hash differs from anchor: history was rewritten", label, cp.Seq))
		}
	}

	for _, n := range anchor.Networks {
		label := "network " + n.NetworkID
		if n.Slug != "" {
			label = "network " + n.Slug
		}
		checkScope(n.NetworkID, label, AnchorCheckpoint{Seq: n.Seq, Hash: n.Hash})
	}
	if anchor.Platform != nil {
		checkScope("", "platform", *anchor.Platform)
	}

	res.Stats["anchored_networks"] = int64(len(anchor.Networks))
	res.Stats["supplied_audit_events"] = int64(len(events))

	if keyedOK {
		return res.finalize(GuaranteeHMACAnchored)
	}
	return res.finalize(GuaranteeSelfConsistentOnly)
}

// DetectInconsistentHistories inspects externally retained checkpoint
// observations across time, clients, exports, or witnesses and detects
// signature failures, rollback regressions, cross-sequence contradictions,
// and split-view equivocation.
func DetectInconsistentHistories(observations []CheckpointObservation, sigVerifier CheckpointSignatureVerifier) *VerificationResult {
	return DetectInconsistentHistoriesWithChain(observations, nil, sigVerifier)
}

// DetectInconsistentHistoriesWithChain performs all DetectInconsistentHistories
// checks and additionally cross-checks every observation against a supplied
// audit event history to catch split views or truncation relative to the chain.
func DetectInconsistentHistoriesWithChain(
	observations []CheckpointObservation,
	auditEvents []AuditEventSnapshot,
	sigVerifier CheckpointSignatureVerifier,
) *VerificationResult {
	res := newResult()
	res.addCheck("history.checkpoint_payload_invariants")

	if len(observations) == 0 {
		res.addFailure(ErrInputInvalid, "history", "critical", "checkpoints", "checkpoint", "", "CPS-013§6.4",
			"at least one checkpoint observation is required")
		return res.finalize(GuaranteeFailed)
	}

	allSigned := sigVerifier != nil
	allQuorum := sigVerifier != nil

	// Step 1: Verify cryptographic signatures FIRST (fail-closed) before trusting payloads.
	if sigVerifier != nil {
		res.addCheck("history.checkpoint_signatures")
		for i, obs := range observations {
			id := checkpointLabel(obs, i)
			sr, err := sigVerifier.VerifyCheckpoint(obs)
			if err != nil || !sr.Verified {
				detail := sr.Detail
				if err != nil {
					detail = err.Error()
				}
				if detail == "" {
					detail = "checkpoint signature verification failed"
				}
				res.addFailure(ErrCheckpointSignatureInvalid, "history", "critical", scopeLabel(obs.Payload.NetworkID), "checkpoint", id, "CPS-013§6.3",
					fmt.Sprintf("checkpoint %s failed signature verification: %s", id, detail))
				allSigned = false
				allQuorum = false
				continue
			}
			if !sr.Quorum {
				allQuorum = false
			}
		}
	} else {
		res.addTrustAssumption(WarnUnsignedCheckpoint)
		res.addResidualRisk(WarnUnsignedCheckpoint)
	}

	// Step 2: Validate CPS-013 §6.4 payload invariants.
	type indexedObs struct {
		idx int
		obs CheckpointObservation
	}
	byScope := make(map[string][]indexedObs)
	scopeOrder := make([]string, 0)
	for i, obs := range observations {
		p := obs.Payload
		scope := scopeLabel(p.NetworkID)
		id := checkpointLabel(obs, i)
		valid := true
		if p.AuditSeq < 0 || p.LedgerSeq < 0 || p.BackupSeq < 0 {
			res.addFailure(ErrInputInvalid, "history", "critical", scope, "checkpoint", id, "CPS-013§6.4",
				fmt.Sprintf("checkpoint %s has negative sequence (audit=%d ledger=%d backup=%d)", id, p.AuditSeq, p.LedgerSeq, p.BackupSeq))
			valid = false
		}
		if (p.AuditSeq == 0) != (p.AuditHash == "") {
			res.addFailure(ErrInputInvalid, "history", "critical", scope, "checkpoint", id, "CPS-013§6.4",
				fmt.Sprintf("checkpoint %s violates (audit_seq == 0) == (audit_hash == \"\")", id))
			valid = false
		}
		if p.AuditSeq > 0 && !validLowerHex64(p.AuditHash) {
			res.addFailure(ErrInputInvalid, "history", "critical", scope, "checkpoint", id, "CPS-013§6.2",
				fmt.Sprintf("checkpoint %s audit_hash must be 64 lowercase hex characters", id))
			valid = false
		}
		if p.NetworkID == "" && p.LedgerSeq != 0 {
			res.addFailure(ErrInputInvalid, "history", "critical", scope, "checkpoint", id, "CPS-013§6.2",
				fmt.Sprintf("platform checkpoint %s must have ledger_seq 0, got %d", id, p.LedgerSeq))
			valid = false
		}
		if valid {
			if _, exists := byScope[p.NetworkID]; !exists {
				scopeOrder = append(scopeOrder, p.NetworkID)
			}
			byScope[p.NetworkID] = append(byScope[p.NetworkID], indexedObs{idx: i, obs: obs})
		}
	}

	sort.Strings(scopeOrder)

	// Step 3: Monotonic progression (rollback) and all-pairs equivocation & cross-sequence checks.
	res.addCheck("history.monotonic_rollback_detection")
	res.addCheck("history.split_view_equivocation_detection")
	for _, netID := range scopeOrder {
		items := byScope[netID]
		scope := scopeLabel(netID)
		if len(items) < 2 {
			res.addResidualRisk(fmt.Sprintf("scope %s has only %d checkpoint observation; supply >= 2 observations across time or witnesses to detect rollback and split-view equivocation", scope, len(items)))
		}

		// Ordered monotonicity check across consecutive observations.
		for i := 1; i < len(items); i++ {
			prev := items[i-1]
			curr := items[i]
			p1, p2 := prev.obs.Payload, curr.obs.Payload
			id1, id2 := checkpointLabel(prev.obs, prev.idx), checkpointLabel(curr.obs, curr.idx)
			if p2.AuditSeq < p1.AuditSeq {
				res.addFailure(ErrRollbackDetected, "history", "critical", scope, "checkpoint", id2, "CPS-013§6.4",
					fmt.Sprintf("audit_seq regressed from %d (%s) to %d (%s)", p1.AuditSeq, id1, p2.AuditSeq, id2))
			}
			if p2.LedgerSeq < p1.LedgerSeq {
				res.addFailure(ErrRollbackDetected, "history", "critical", scope, "checkpoint", id2, "CPS-013§6.4",
					fmt.Sprintf("ledger_seq regressed from %d (%s) to %d (%s)", p1.LedgerSeq, id1, p2.LedgerSeq, id2))
			}
			if p2.BackupSeq < p1.BackupSeq {
				res.addFailure(ErrRollbackDetected, "history", "critical", scope, "checkpoint", id2, "CPS-013§6.4",
					fmt.Sprintf("backup_seq regressed from %d (%s) to %d (%s)", p1.BackupSeq, id1, p2.BackupSeq, id2))
			}
		}

		// All-pairs equivocation and cross-sequence consistency checks.
		for i := 0; i < len(items); i++ {
			for j := i + 1; j < len(items); j++ {
				a, b := items[i], items[j]
				pa, pb := a.obs.Payload, b.obs.Payload
				ida, idb := checkpointLabel(a.obs, a.idx), checkpointLabel(b.obs, b.idx)

				switch {
				case pa.AuditSeq == pb.AuditSeq:
					if !ctEqualString(pa.AuditHash, pb.AuditHash) {
						res.addFailure(ErrEquivocationDetected, "history", "critical", scope, "checkpoint", idb, "CPS-013§6.4",
							fmt.Sprintf("split-view equivocation at audit_seq=%d: %s and %s attest different audit_hash values", pa.AuditSeq, ida, idb))
					} else if pa.LedgerSeq != pb.LedgerSeq {
						res.addFailure(ErrEquivocationDetected, "history", "critical", scope, "checkpoint", idb, "LED-6",
							fmt.Sprintf("cross-sequence inconsistency at identical (audit_seq=%d, audit_hash): ledger_seq differs (%d in %s vs %d in %s)",
								pa.AuditSeq, pa.LedgerSeq, ida, pb.LedgerSeq, idb))
					}
				case pa.AuditSeq < pb.AuditSeq:
					checkOrderedPair(res, scope, pa, ida, pb, idb)
				default:
					checkOrderedPair(res, scope, pb, idb, pa, ida)
				}
			}
		}
	}

	// Step 4: Cross-check observations against a supplied audit event chain.
	if len(auditEvents) > 0 {
		res.addCheck("history.audit_chain_checkpoint_binding")
		type scopeSeq struct {
			scope string
			seq   int64
		}
		chainMap := make(map[scopeSeq]string, len(auditEvents))
		maxSeq := make(map[string]int64)
		for _, ev := range auditEvents {
			k := scopeSeq{scope: ev.NetworkID, seq: ev.Seq}
			if prev, dup := chainMap[k]; dup && !ctEqualString(prev, ev.Hash) {
				res.addFailure(ErrEquivocationDetected, "history", "critical", scopeLabel(ev.NetworkID), "audit_event", ev.ID, "CPS-013",
					fmt.Sprintf("audit chain contains conflicting hashes at seq %d", ev.Seq))
				continue
			}
			chainMap[k] = ev.Hash
			if ev.Seq > maxSeq[ev.NetworkID] {
				maxSeq[ev.NetworkID] = ev.Seq
			}
		}
		for i, obs := range observations {
			p := obs.Payload
			if p.AuditSeq <= 0 {
				continue
			}
			scope := scopeLabel(p.NetworkID)
			id := checkpointLabel(obs, i)
			gotHash, ok := chainMap[scopeSeq{scope: p.NetworkID, seq: p.AuditSeq}]
			if !ok {
				res.addFailure(ErrRollbackDetected, "history", "critical", scope, "checkpoint", id, "CPS-013§6.4",
					fmt.Sprintf("checkpoint %s attests audit_seq=%d which is missing from supplied audit chain (chain max=%d)",
						id, p.AuditSeq, maxSeq[p.NetworkID]))
				continue
			}
			if !ctEqualString(gotHash, p.AuditHash) {
				res.addFailure(ErrEquivocationDetected, "history", "critical", scope, "checkpoint", id, "CPS-013§6.4",
					fmt.Sprintf("split-view detected: checkpoint %s audit_hash at seq=%d differs from supplied audit chain", id, p.AuditSeq))
			}
		}
	}

	res.Stats["observations"] = int64(len(observations))
	res.Stats["scopes"] = int64(len(scopeOrder))

	switch {
	case allQuorum:
		res.addTrustAssumption("quorum checkpoint attestations were verified via the supplied CheckpointSignatureVerifier; security assumes fewer than M witnesses collude with the operator")
		return res.finalize(GuaranteeQuorumAttested)
	case allSigned:
		res.addTrustAssumption("external checkpoint signatures were verified via the supplied CheckpointSignatureVerifier; security assumes the checkpoint witness key is independent of the database operator")
		res.addResidualRisk("single-witness checkpointing trusts that the witness key was not compromised alongside the operator; use an M-of-N quorum for stronger trust minimization")
		return res.finalize(GuaranteeExternallyCheckpointed)
	default:
		return res.finalize(GuaranteeSelfConsistentOnly)
	}
}

// checkOrderedPair checks cross-sequence invariants when earlier.AuditSeq < later.AuditSeq.
func checkOrderedPair(res *VerificationResult, scope string, earlier CheckpointPayload, earlierID string, later CheckpointPayload, laterID string) {
	if later.LedgerSeq < earlier.LedgerSeq {
		res.addFailure(ErrRollbackDetected, "history", "critical", scope, "checkpoint", laterID, "CPS-013§6.4",
			fmt.Sprintf("cross-sequence inconsistency: %s has higher audit_seq (%d > %d in %s) but lower ledger_seq (%d < %d)",
				laterID, later.AuditSeq, earlier.AuditSeq, earlierID, later.LedgerSeq, earlier.LedgerSeq))
	}
	if later.BackupSeq < earlier.BackupSeq {
		res.addFailure(ErrRollbackDetected, "history", "critical", scope, "checkpoint", laterID, "CPS-013§6.4",
			fmt.Sprintf("cross-sequence inconsistency: %s has higher audit_seq (%d > %d in %s) but lower backup_seq (%d < %d)",
				laterID, later.AuditSeq, earlier.AuditSeq, earlierID, later.BackupSeq, earlier.BackupSeq))
	}
}

func checkpointLabel(obs CheckpointObservation, idx int) string {
	if obs.Source != "" {
		return fmt.Sprintf("%s#%d", obs.Source, idx)
	}
	if obs.SignerID != "" {
		return fmt.Sprintf("%s#%d", obs.SignerID, idx)
	}
	return fmt.Sprintf("obs#%d", idx)
}

// VerifyMirrorConsistency parses CPS-013 §4.2 auditMirror JSONL records,
// checks monotonic sequences and prev_hash linkage across contiguous runs,
// and detects any hash or metadata divergence against an expected audit chain
// and/or externally retained checkpoints.
func VerifyMirrorConsistency(
	mirrorLines [][]byte,
	expectedChain []AuditEventSnapshot,
	checkpoints []CheckpointObservation,
) *VerificationResult {
	res := newResult()
	res.addCheck("mirror.parse_and_continuity")
	res.addTrustAssumption(WarnMirrorBestEffort)
	res.addResidualRisk(WarnMirrorBestEffort)

	var records []MirrorRecord
	for i, raw := range mirrorLines {
		trimmed := bytes.TrimSpace(raw)
		if len(trimmed) == 0 {
			continue
		}
		var rec MirrorRecord
		if err := decodeStrictJSON(trimmed, &rec); err != nil {
			res.addFailure(ErrInputInvalid, "mirror", "critical", "mirror", "mirror_record", fmt.Sprintf("line:%d", i+1), "CPS-013§4.2",
				fmt.Sprintf("mirror line %d invalid JSON: %v", i+1, err))
			continue
		}
		scope := scopeLabel(rec.NetworkID)
		entityID := rec.ID
		if entityID == "" {
			entityID = fmt.Sprintf("%s:%d", scope, rec.Seq)
		}
		if rec.Seq <= 0 {
			res.addFailure(ErrInputInvalid, "mirror", "critical", scope, "mirror_record", entityID, "CPS-013§4.2",
				fmt.Sprintf("mirror line %d has non-positive seq %d", i+1, rec.Seq))
			continue
		}
		if !validLowerHex64(rec.Hash) {
			res.addFailure(ErrMirrorDivergence, "mirror", "critical", scope, "mirror_record", entityID, "CPS-013§4.2",
				fmt.Sprintf("mirror record %s has invalid 64-char lowercase hex hash", entityID))
		}
		if rec.Seq == 1 && rec.PrevHash != "" {
			res.addFailure(ErrMirrorDivergence, "mirror", "critical", scope, "mirror_record", entityID, "CPS-013§4.2",
				fmt.Sprintf("mirror genesis record %s (seq 1) must have empty prev_hash", entityID))
		}
		if rec.Seq > 1 && !validLowerHex64(rec.PrevHash) {
			res.addFailure(ErrMirrorDivergence, "mirror", "critical", scope, "mirror_record", entityID, "CPS-013§4.2",
				fmt.Sprintf("mirror record %s (seq %d) has invalid prev_hash", entityID, rec.Seq))
		}
		if rec.OccurredAt != "" {
			if _, err := time.Parse(time.RFC3339Nano, rec.OccurredAt); err != nil {
				res.addFailure(ErrInputInvalid, "mirror", "error", scope, "mirror_record", entityID, "CPS-013§4.2",
					fmt.Sprintf("mirror record %s has invalid occurred_at timestamp: %v", entityID, err))
			}
		}
		records = append(records, rec)
	}

	// Group by scope preserving mirror emission order to validate monotonicity and contiguous prev_hash links.
	type scopeSeq struct {
		scope string
		seq   int64
	}
	mirrorByScopeSeq := make(map[scopeSeq]MirrorRecord, len(records))
	lastByScope := make(map[string]MirrorRecord)
	var mirrorGaps int64

	for _, rec := range records {
		scope := scopeLabel(rec.NetworkID)
		entityID := rec.ID
		if entityID == "" {
			entityID = fmt.Sprintf("%s:%d", scope, rec.Seq)
		}
		if prev, seen := lastByScope[rec.NetworkID]; seen {
			switch {
			case rec.Seq < prev.Seq:
				res.addFailure(ErrRollbackDetected, "mirror", "critical", scope, "mirror_record", entityID, "CPS-013§4.2",
					fmt.Sprintf("mirror sequence regressed from %d to %d", prev.Seq, rec.Seq))
			case rec.Seq == prev.Seq:
				if !ctEqualString(rec.Hash, prev.Hash) {
					res.addFailure(ErrEquivocationDetected, "mirror", "critical", scope, "mirror_record", entityID, "CPS-013§4.2",
						fmt.Sprintf("mirror records conflicting hashes at seq %d", rec.Seq))
				} else {
					res.addFailure(ErrMirrorDivergence, "mirror", "error", scope, "mirror_record", entityID, "CPS-013§4.2",
						fmt.Sprintf("duplicate mirror record at seq %d", rec.Seq))
				}
			case rec.Seq == prev.Seq+1:
				if !ctEqualString(rec.PrevHash, prev.Hash) {
					res.addFailure(ErrMirrorDivergence, "mirror", "critical", scope, "mirror_record", entityID, "CPS-013§4.2",
						fmt.Sprintf("contiguous mirror record seq %d prev_hash does not link to seq %d hash", rec.Seq, prev.Seq))
				}
			default:
				// Best-effort mirror may legitimately drop lines on queue overflow/I/O error (CPS-013 §4.2).
				mirrorGaps++
			}
		}
		k := scopeSeq{scope: rec.NetworkID, seq: rec.Seq}
		if existing, dup := mirrorByScopeSeq[k]; dup && !ctEqualString(existing.Hash, rec.Hash) {
			res.addFailure(ErrEquivocationDetected, "mirror", "critical", scope, "mirror_record", entityID, "CPS-013§4.2",
				fmt.Sprintf("mirror contains conflicting hashes for scope %s at seq %d", scope, rec.Seq))
		}
		mirrorByScopeSeq[k] = rec
		lastByScope[rec.NetworkID] = rec
	}

	if mirrorGaps > 0 {
		res.addResidualRisk(fmt.Sprintf("mirror stream contains %d sequence gap(s) consistent with best-effort drops; omitted events could not be cross-checked via mirror", mirrorGaps))
	}

	// Cross-check mirror records against expected audit chain.
	if len(expectedChain) > 0 {
		res.addCheck("mirror.audit_chain_crosscheck")
		chainMap := make(map[scopeSeq]AuditEventSnapshot, len(expectedChain))
		for _, ev := range expectedChain {
			chainMap[scopeSeq{scope: ev.NetworkID, seq: ev.Seq}] = ev
		}
		for _, rec := range records {
			scope := scopeLabel(rec.NetworkID)
			entityID := rec.ID
			ev, exists := chainMap[scopeSeq{scope: rec.NetworkID, seq: rec.Seq}]
			if !exists {
				res.addFailure(ErrMirrorDivergence, "mirror", "critical", scope, "mirror_record", entityID, "CPS-013§4.2",
					fmt.Sprintf("mirror record seq %d (%s) is absent from supplied audit chain (possible truncation or rollback)", rec.Seq, entityID))
				continue
			}
			if !ctEqualString(rec.Hash, ev.Hash) || !ctEqualString(rec.PrevHash, ev.PrevHash) ||
				rec.ID != ev.ID || rec.Action != ev.Action || rec.ActorID != ev.ActorID ||
				rec.TargetType != ev.TargetType || rec.TargetID != ev.TargetID {
				res.addFailure(ErrMirrorDivergence, "mirror", "critical", scope, "mirror_record", entityID, "CPS-013§4.2",
					fmt.Sprintf("mirror record seq %d diverges from supplied audit chain event %s", rec.Seq, ev.ID))
			}
		}
	}

	// Cross-check mirror records against externally retained checkpoints.
	if len(checkpoints) > 0 {
		res.addCheck("mirror.checkpoint_crosscheck")
		for i, cp := range checkpoints {
			p := cp.Payload
			if p.AuditSeq <= 0 {
				continue
			}
			rec, exists := mirrorByScopeSeq[scopeSeq{scope: p.NetworkID, seq: p.AuditSeq}]
			if !exists {
				continue // best-effort mirror may not have captured that exact line
			}
			if !ctEqualString(rec.Hash, p.AuditHash) {
				res.addFailure(ErrMirrorDivergence, "mirror", "critical", scopeLabel(p.NetworkID), "mirror_record", rec.ID, "CPS-013§4.2",
					fmt.Sprintf("mirror record seq %d hash diverges from checkpoint %s", p.AuditSeq, checkpointLabel(cp, i)))
			}
		}
	}

	res.Stats["mirror_records"] = int64(len(records))
	res.Stats["mirror_gaps"] = mirrorGaps

	return res.finalize(GuaranteeSelfConsistentOnly)
}
