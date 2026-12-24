package verifyevidence

import (
	"bytes"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/djshellshoxxx/circula/internal/domain"
	"github.com/djshellshoxxx/circula/internal/integrity"
)

func buildAuditChain(netID string, count int, startMs int64) []AuditEventSnapshot {
	out := make([]AuditEventSnapshot, 0, count)
	prev := ""
	for i := 1; i <= count; i++ {
		ev := AuditEventSnapshot{
			ID:               "ev-" + scopeLabel(netID) + "-" + string(rune('0'+i)),
			NetworkID:        netID,
			Seq:              int64(i),
			OccurredAtUnixMs: startMs + int64(i)*1000,
			ActorType:        string(domain.ActorMember),
			ActorID:          "mem-1",
			Action:           domain.ActTxCompleted,
			TargetType:       "transaction",
			TargetID:         "tx-1",
			PrevHash:         prev,
		}
		ev.Hash = integrity.AuditHash(ev.toDomain())
		prev = ev.Hash
		out = append(out, ev)
	}
	return out
}

func marshalAnchor(t *testing.T, a AuditAnchorV2) []byte {
	t.Helper()
	b, err := json.Marshal(a)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func TestVerifyAuditAnchorV2KeyedUnkeyedAndAttacks(t *testing.T) {
	key := []byte("synthetic-anchor-key-for-unit-test")
	netEvents := buildAuditChain("net-1", 3, 1765843200000)
	platEvents := buildAuditChain("", 2, 1765843200500)
	allEvents := append(append([]AuditEventSnapshot(nil), netEvents...), platEvents...)
	dbID := ComputeAnchorDBID(allEvents)

	anchor := AuditAnchorV2{
		Version:   2,
		CreatedAt: "2026-12-20T12:00:00Z",
		DBID:      dbID,
		Networks: []AnchorNetwork{
			{NetworkID: "net-1", Slug: "net-one", Seq: 2, Hash: netEvents[1].Hash}, // legitimate growth to seq 3!
		},
		Platform: &AnchorCheckpoint{Seq: 2, Hash: platEvents[1].Hash},
	}
	mac, err := ComputeAnchorMAC(anchor, key)
	if err != nil {
		t.Fatal(err)
	}
	anchor.MAC = mac
	raw := marshalAnchor(t, anchor)

	t.Run("valid_keyed_with_post_anchor_growth", func(t *testing.T) {
		res := VerifyAuditAnchorV2(raw, key, dbID, allEvents)
		if !res.OK {
			t.Fatalf("expected valid keyed anchor, got failures: %+v", res.Failures)
		}
		if res.GuaranteeLevel != GuaranteeHMACAnchored {
			t.Errorf("guarantee_level = %q, want %q", res.GuaranteeLevel, GuaranteeHMACAnchored)
		}
		if !strings.Contains(strings.Join(res.TrustAssumptions, "\n"), "key-holding operator") {
			t.Errorf("missing symmetric-key holder limitation in TrustAssumptions: %v", res.TrustAssumptions)
		}
	})

	t.Run("unkeyed_warns_explicitly_and_never_claims_hmac_anchored", func(t *testing.T) {
		unkeyed := anchor
		unkeyed.MAC = ""
		res := VerifyAuditAnchorV2(marshalAnchor(t, unkeyed), nil, dbID, allEvents)
		if !res.OK {
			t.Fatalf("expected unkeyed anchor to verify self-consistency, got %+v", res.Failures)
		}
		if res.GuaranteeLevel != GuaranteeSelfConsistentOnly {
			t.Errorf("guarantee_level = %q, want self_consistent_only", res.GuaranteeLevel)
		}
		if !strings.Contains(strings.Join(res.ResidualRisks, "\n"), "unauthenticated") {
			t.Errorf("expected explicit unkeyed warning, got %v", res.ResidualRisks)
		}
	})

	t.Run("keyed_missing_mac_fails_closed", func(t *testing.T) {
		missing := anchor
		missing.MAC = ""
		res := VerifyAuditAnchorV2(marshalAnchor(t, missing), key, dbID, allEvents)
		if res.OK || res.FailureSummary[ErrAnchorMACInvalid] == 0 {
			t.Fatalf("expected E_ANCHOR_MAC_INVALID, got %+v", res)
		}
	})

	t.Run("wrong_key_fails_closed", func(t *testing.T) {
		res := VerifyAuditAnchorV2(raw, []byte("different-key"), dbID, allEvents)
		if res.OK || res.FailureSummary[ErrAnchorMACInvalid] == 0 {
			t.Fatalf("expected E_ANCHOR_MAC_INVALID, got %+v", res)
		}
	})

	t.Run("unknown_json_field_rejected", func(t *testing.T) {
		bad := append(raw[:len(raw)-1], []byte(`,"extra":true}`)...)
		res := VerifyAuditAnchorV2(bad, key, dbID, allEvents)
		if res.OK || res.FailureSummary[ErrInputInvalid] == 0 {
			t.Fatalf("expected E_INPUT_INVALID for unknown field, got %+v", res)
		}
	})

	t.Run("trailing_json_tokens_rejected", func(t *testing.T) {
		trailing := append(append([]byte(nil), raw...), []byte(" {}")...)
		res := VerifyAuditAnchorV2(trailing, key, dbID, allEvents)
		if res.OK || res.FailureSummary[ErrInputInvalid] == 0 {
			t.Fatalf("expected E_INPUT_INVALID for trailing tokens, got %+v", res)
		}
	})

	t.Run("db_id_mismatch_rejected", func(t *testing.T) {
		res := VerifyAuditAnchorV2(raw, key, "deadbeefdeadbeef", allEvents)
		if res.OK || res.FailureSummary[ErrAnchorDBIDMismatch] == 0 {
			t.Fatalf("expected E_ANCHOR_DBID_MISMATCH, got %+v", res)
		}
	})

	t.Run("tail_truncation_detected", func(t *testing.T) {
		truncated := append([]AuditEventSnapshot{netEvents[0]}, platEvents...) // seq 2 missing in net-1
		res := VerifyAuditAnchorV2(raw, key, dbID, truncated)
		if res.OK || res.FailureSummary[ErrAnchorHistoryMismatch] == 0 {
			t.Fatalf("expected E_ANCHOR_HISTORY_MISMATCH on truncation, got %+v", res)
		}
	})

	t.Run("history_rewrite_detected", func(t *testing.T) {
		rewritten := append([]AuditEventSnapshot(nil), allEvents...)
		rewritten[1].Hash = strings.Repeat("b", 64)
		res := VerifyAuditAnchorV2(raw, key, dbID, rewritten)
		if res.OK || res.FailureSummary[ErrAnchorHistoryMismatch] == 0 {
			t.Fatalf("expected E_ANCHOR_HISTORY_MISMATCH on rewrite, got %+v", res)
		}
	})
}

type stubSigVerifier struct {
	quorum bool
	reject map[string]error
}

func (s stubSigVerifier) VerifyCheckpoint(obs CheckpointObservation) (CheckpointSignatureResult, error) {
	if err := s.reject[obs.Source]; err != nil {
		return CheckpointSignatureResult{Verified: false, Detail: err.Error()}, err
	}
	if s.quorum {
		return CheckpointSignatureResult{Verified: true, Quorum: true, VerifiedSigners: 2, Threshold: 2}, nil
	}
	return CheckpointSignatureResult{Verified: true, Quorum: false, VerifiedSigners: 1, Threshold: 1}, nil
}

func TestCanonicalCheckpointBytesDomainPrefix(t *testing.T) {
	p := CheckpointPayload{
		NetworkID:   "net-1",
		AuditSeq:    42,
		AuditHash:   strings.Repeat("a", 64),
		LedgerSeq:   17,
		BackupSeq:   3,
		CreatedAtMs: 1765886400000,
	}
	b := CanonicalCheckpointBytes(p)
	if !bytes.HasPrefix(b, []byte(CheckpointDomainV1)) {
		t.Fatalf("missing raw domain prefix %q", CheckpointDomainV1)
	}
	wantLen := len(CheckpointDomainV1) + 8 + len(p.NetworkID) + 8 + 8 + len(p.AuditHash) + 8 + 8 + 8
	if len(b) != wantLen {
		t.Fatalf("canonical length = %d, want %d", len(b), wantLen)
	}
}

func TestDetectInconsistentHistories(t *testing.T) {
	h1 := strings.Repeat("1", 64)
	h2 := strings.Repeat("2", 64)
	h2Fork := strings.Repeat("f", 64)

	obs1 := CheckpointObservation{
		Source:  "witness-t1",
		Payload: CheckpointPayload{NetworkID: "net-1", AuditSeq: 1, AuditHash: h1, LedgerSeq: 1, BackupSeq: 1, CreatedAtMs: 1000},
	}
	obs2 := CheckpointObservation{
		Source:  "witness-t2",
		Payload: CheckpointPayload{NetworkID: "net-1", AuditSeq: 2, AuditHash: h2, LedgerSeq: 2, BackupSeq: 2, CreatedAtMs: 2000},
	}

	t.Run("monotonic_quorum_attested", func(t *testing.T) {
		res := DetectInconsistentHistories([]CheckpointObservation{obs1, obs2}, stubSigVerifier{quorum: true})
		if !res.OK || res.GuaranteeLevel != GuaranteeQuorumAttested {
			t.Fatalf("got ok=%v level=%q failures=%+v", res.OK, res.GuaranteeLevel, res.Failures)
		}
	})

	t.Run("monotonic_single_witness", func(t *testing.T) {
		res := DetectInconsistentHistories([]CheckpointObservation{obs1, obs2}, stubSigVerifier{quorum: false})
		if !res.OK || res.GuaranteeLevel != GuaranteeExternallyCheckpointed {
			t.Fatalf("got ok=%v level=%q failures=%+v", res.OK, res.GuaranteeLevel, res.Failures)
		}
	})

	t.Run("monotonic_unsigned_warns", func(t *testing.T) {
		res := DetectInconsistentHistories([]CheckpointObservation{obs1, obs2}, nil)
		if !res.OK || res.GuaranteeLevel != GuaranteeSelfConsistentOnly {
			t.Fatalf("got ok=%v level=%q failures=%+v", res.OK, res.GuaranteeLevel, res.Failures)
		}
	})

	t.Run("idle_network_backup_advance_allowed", func(t *testing.T) {
		obs2Idle := obs2
		obs2Idle.Source = "witness-t3"
		obs2Idle.Payload.BackupSeq = 3
		res := DetectInconsistentHistories([]CheckpointObservation{obs2, obs2Idle}, stubSigVerifier{quorum: true})
		if !res.OK {
			t.Fatalf("consecutive backup of idle network should pass: %+v", res.Failures)
		}
	})

	t.Run("invalid_signature_fails_closed", func(t *testing.T) {
		res := DetectInconsistentHistories([]CheckpointObservation{obs1, obs2}, stubSigVerifier{
			reject: map[string]error{"witness-t2": errors.New("forged ed25519 signature")},
		})
		if res.OK || res.FailureSummary[ErrCheckpointSignatureInvalid] == 0 {
			t.Fatalf("expected E_CHECKPOINT_SIGNATURE_INVALID, got %+v", res)
		}
	})

	t.Run("split_view_equivocation_equal_audit_seq", func(t *testing.T) {
		fork := obs2
		fork.Source = "client-b"
		fork.Payload.AuditHash = h2Fork
		res := DetectInconsistentHistories([]CheckpointObservation{obs2, fork}, stubSigVerifier{quorum: true})
		if res.OK || res.FailureSummary[ErrEquivocationDetected] == 0 {
			t.Fatalf("expected E_EQUIVOCATION_DETECTED, got %+v", res)
		}
	})

	t.Run("rollback_audit_seq_regression", func(t *testing.T) {
		res := DetectInconsistentHistories([]CheckpointObservation{obs2, obs1}, stubSigVerifier{quorum: true})
		if res.OK || res.FailureSummary[ErrRollbackDetected] == 0 {
			t.Fatalf("expected E_ROLLBACK_DETECTED, got %+v", res)
		}
	})

	t.Run("cross_sequence_higher_audit_lower_ledger", func(t *testing.T) {
		bad := obs2
		bad.Payload.LedgerSeq = 0 // lower than obs1.LedgerSeq == 1
		res := DetectInconsistentHistories([]CheckpointObservation{obs1, bad}, stubSigVerifier{quorum: true})
		if res.OK || res.FailureSummary[ErrRollbackDetected] == 0 {
			t.Fatalf("expected E_ROLLBACK_DETECTED for lower ledger_seq at higher audit_seq, got %+v", res)
		}
	})

	t.Run("cross_sequence_conflicting_ledger_at_same_audit_hash", func(t *testing.T) {
		bad := obs2
		bad.Source = "witness-conflict"
		bad.Payload.LedgerSeq = 99
		res := DetectInconsistentHistories([]CheckpointObservation{obs2, bad}, stubSigVerifier{quorum: true})
		if res.OK || res.FailureSummary[ErrEquivocationDetected] == 0 {
			t.Fatalf("expected E_EQUIVOCATION_DETECTED for conflicting ledger_seq at same audit_seq, got %+v", res)
		}
	})

	t.Run("split_view_against_audit_chain", func(t *testing.T) {
		chain := buildAuditChain("net-1", 2, 1765843200000)
		cp := CheckpointObservation{
			Source:  "witness-x",
			Payload: CheckpointPayload{NetworkID: "net-1", AuditSeq: 2, AuditHash: h2Fork, LedgerSeq: 2, BackupSeq: 1},
		}
		res := DetectInconsistentHistoriesWithChain([]CheckpointObservation{cp}, chain, stubSigVerifier{quorum: true})
		if res.OK || res.FailureSummary[ErrEquivocationDetected] == 0 {
			t.Fatalf("expected E_EQUIVOCATION_DETECTED against chain, got %+v", res)
		}
	})
}

func TestVerifyMirrorConsistency(t *testing.T) {
	chain := buildAuditChain("net-1", 3, 1765843200000)
	mkLine := func(ev AuditEventSnapshot) []byte {
		b, err := json.Marshal(MirrorRecord{
			NetworkID:  ev.NetworkID,
			Seq:        ev.Seq,
			ID:         ev.ID,
			OccurredAt: time.UnixMilli(ev.OccurredAtUnixMs).UTC().Format(time.RFC3339Nano),
			ActorType:  ev.ActorType,
			ActorID:    ev.ActorID,
			Action:     ev.Action,
			TargetType: ev.TargetType,
			TargetID:   ev.TargetID,
			PrevHash:   ev.PrevHash,
			Hash:       ev.Hash,
		})
		if err != nil {
			t.Fatal(err)
		}
		return b
	}

	cp := CheckpointObservation{
		Source:  "witness-1",
		Payload: CheckpointPayload{NetworkID: "net-1", AuditSeq: 3, AuditHash: chain[2].Hash, LedgerSeq: 3, BackupSeq: 1},
	}

	t.Run("valid_contiguous_and_best_effort_gap", func(t *testing.T) {
		// Drop seq 2 to simulate best-effort mirror drop -> must pass with residual risk & gap stat!
		lines := [][]byte{mkLine(chain[0]), mkLine(chain[2])}
		res := VerifyMirrorConsistency(lines, chain, []CheckpointObservation{cp})
		if !res.OK {
			t.Fatalf("expected mirror with best-effort gap to pass, got %+v", res.Failures)
		}
		if res.Stats["mirror_gaps"] != 1 {
			t.Errorf("mirror_gaps = %d, want 1", res.Stats["mirror_gaps"])
		}
		if !strings.Contains(strings.Join(res.ResidualRisks, "\n"), "best-effort") {
			t.Errorf("missing best-effort warning in ResidualRisks: %v", res.ResidualRisks)
		}
	})

	t.Run("contiguous_prev_hash_mismatch", func(t *testing.T) {
		badEv := chain[1]
		badEv.PrevHash = strings.Repeat("e", 64)
		res := VerifyMirrorConsistency([][]byte{mkLine(chain[0]), mkLine(badEv)}, nil, nil)
		if res.OK || res.FailureSummary[ErrMirrorDivergence] == 0 {
			t.Fatalf("expected E_MIRROR_DIVERGENCE on contiguous prev_hash break, got %+v", res)
		}
	})

	t.Run("divergence_against_chain_and_checkpoint", func(t *testing.T) {
		tampered := chain[2]
		tampered.Hash = strings.Repeat("c", 64)
		res := VerifyMirrorConsistency([][]byte{mkLine(tampered)}, chain, []CheckpointObservation{cp})
		if res.OK || res.FailureSummary[ErrMirrorDivergence] < 2 {
			t.Fatalf("expected E_MIRROR_DIVERGENCE against both chain and checkpoint, got %+v", res)
		}
	})

	t.Run("mirror_sequence_regression", func(t *testing.T) {
		res := VerifyMirrorConsistency([][]byte{mkLine(chain[2]), mkLine(chain[0])}, chain, nil)
		if res.OK || res.FailureSummary[ErrRollbackDetected] == 0 {
			t.Fatalf("expected E_ROLLBACK_DETECTED on mirror regression, got %+v", res)
		}
	})
}
