package verifyevidence_test

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"strings"
	"testing"

	"github.com/djshellshoxxx/circula/internal/domain"
	"github.com/djshellshoxxx/circula/internal/statecommit"
	"github.com/djshellshoxxx/circula/internal/verifyevidence"
)

func makeSyntheticAuditChain(netID, branchTag string, count int) []verifyevidence.AuditEventSnapshot {
	out := make([]verifyevidence.AuditEventSnapshot, 0, count)
	prev := ""
	for i := 1; i <= count; i++ {
		sum := sha256.Sum256([]byte(fmt.Sprintf("%s:%s:%d:%s", netID, branchTag, i, prev)))
		h := hex.EncodeToString(sum[:])
		out = append(out, verifyevidence.AuditEventSnapshot{
			ID:               fmt.Sprintf("au-%s-%d", branchTag, i),
			NetworkID:        netID,
			Seq:              int64(i),
			OccurredAtUnixMs: 1772366400000 + int64(i)*1000,
			ActorType:        string(domain.ActorMember),
			ActorID:          "mem-1",
			Action:           domain.ActTxCompleted,
			TargetType:       "transaction",
			TargetID:         fmt.Sprintf("tx-%d", i),
			PrevHash:         prev,
			Hash:             h,
		})
		prev = h
	}
	return out
}

func TestAnalyzeCheckpointForksUnorderedQuorumAndContradictions(t *testing.T) {
	sch := compileVerificationResultSchema(t)

	s1, _ := statecommit.NewEd25519CheckpointSignerFromSeedWithID(exportSeed(0x71), "witness-1")
	defer s1.Close()
	s2, _ := statecommit.NewEd25519CheckpointSignerFromSeedWithID(exportSeed(0x72), "witness-2")
	defer s2.Close()
	s3, _ := statecommit.NewEd25519CheckpointSignerFromSeedWithID(exportSeed(0x73), "witness-3")
	defer s3.Close()

	quorumV, err := verifyevidence.NewQuorumCheckpointVerifier(2, map[string]string{
		s1.SignerID(): s1.PublicKey().Hex(),
		s2.SignerID(): s2.PublicKey().Hex(),
		s3.SignerID(): s3.PublicKey().Hex(),
	})
	if err != nil {
		t.Fatal(err)
	}

	makeQuorumObs := func(source string, p statecommit.CheckpointPayload, a, b *statecommit.Ed25519CheckpointSigner) verifyevidence.CheckpointObservation {
		sigA, err := a.SignCheckpoint(p)
		if err != nil {
			t.Fatal(err)
		}
		sigB, err := b.SignCheckpoint(p)
		if err != nil {
			t.Fatal(err)
		}
		return verifyevidence.CheckpointObservation{
			Source: source,
			Payload: verifyevidence.CheckpointPayload{
				NetworkID:   p.NetworkID,
				AuditSeq:    p.AuditSeq,
				AuditHash:   p.AuditHash,
				LedgerSeq:   p.LedgerSeq,
				BackupSeq:   p.BackupSeq,
				CreatedAtMs: p.CreatedAtMs,
			},
			Attestations: []verifyevidence.CheckpointAttestation{
				{SignerID: sigA.SignerID, SignatureHex: sigA.SignatureHex},
				{SignerID: sigB.SignerID, SignatureHex: sigB.SignatureHex},
			},
		}
	}

	h1 := strings.Repeat("1", 64)
	h3 := strings.Repeat("3", 64)
	h5 := strings.Repeat("5", 64)
	h5Fork := strings.Repeat("f", 64)
	hPlat := strings.Repeat("a", 64)

	// 1. Unordered compatible multi-scope observations (seq 5 before seq 1, plus identical seq with higher backup_seq).
	obsUnorderedOK := []verifyevidence.CheckpointObservation{
		makeQuorumObs("mirror-b", statecommit.CheckpointPayload{NetworkID: "net-1", AuditSeq: 5, AuditHash: h5, LedgerSeq: 4, BackupSeq: 3, CreatedAtMs: 1003}, s1, s2),
		makeQuorumObs("platform-w", statecommit.CheckpointPayload{NetworkID: "", AuditSeq: 2, AuditHash: hPlat, LedgerSeq: 0, BackupSeq: 2, CreatedAtMs: 1002}, s2, s3),
		makeQuorumObs("client-a", statecommit.CheckpointPayload{NetworkID: "net-1", AuditSeq: 1, AuditHash: h1, LedgerSeq: 1, BackupSeq: 1, CreatedAtMs: 1001}, s1, s3),
		makeQuorumObs("client-c", statecommit.CheckpointPayload{NetworkID: "net-1", AuditSeq: 3, AuditHash: h3, LedgerSeq: 2, BackupSeq: 2, CreatedAtMs: 1002}, s1, s2),
		makeQuorumObs("backup-idle", statecommit.CheckpointPayload{NetworkID: "net-1", AuditSeq: 5, AuditHash: h5, LedgerSeq: 4, BackupSeq: 4, CreatedAtMs: 1004}, s2, s3),
	}
	okRes := verifyevidence.AnalyzeCheckpointForks(obsUnorderedOK, quorumV)
	assertSchemaValidResult(t, sch, "fork-unordered-ok", okRes.Result)
	if !okRes.Compatible || okRes.ForkDetected || !okRes.Result.OK || okRes.Result.GuaranteeLevel != verifyevidence.GuaranteeQuorumAttested {
		t.Fatalf("expected compatible quorum-attested result, got %+v (result=%+v)", okRes, okRes.Result)
	}

	// 2. Fail-closed signature check BEFORE trusting payloads.
	badSigObs := append([]verifyevidence.CheckpointObservation(nil), obsUnorderedOK...)
	badSigObs[0].Attestations[0].SignatureHex = strings.Repeat("0", 128)
	sigFail := verifyevidence.AnalyzeCheckpointForks(badSigObs, quorumV)
	assertSchemaValidResult(t, sch, "fork-bad-sig", sigFail.Result)
	if sigFail.Compatible || sigFail.Result.OK || sigFail.Result.FailureSummary[verifyevidence.ErrCheckpointSignatureInvalid] == 0 {
		t.Fatalf("expected E_CHECKPOINT_SIGNATURE_INVALID, got %+v", sigFail.Result)
	}

	// 3. Pairwise equivocation at equal (network_id, audit_seq=5) with differing audit_hash.
	obsEquiv := []verifyevidence.CheckpointObservation{
		obsUnorderedOK[2], // seq 1
		obsUnorderedOK[0], // seq 5 (h5)
		makeQuorumObs("client-fork", statecommit.CheckpointPayload{NetworkID: "net-1", AuditSeq: 5, AuditHash: h5Fork, LedgerSeq: 4, BackupSeq: 3, CreatedAtMs: 1003}, s2, s3),
	}
	eqRes := verifyevidence.AnalyzeCheckpointForks(obsEquiv, quorumV)
	assertSchemaValidResult(t, sch, "fork-equivocation", eqRes.Result)
	if !eqRes.ForkDetected || eqRes.Compatible || eqRes.Result.OK || eqRes.ForkSeq != 5 {
		t.Fatalf("expected fork detected at seq 5, got %+v", eqRes)
	}
	if eqRes.Result.FailureSummary[verifyevidence.ErrEquivocationDetected] == 0 {
		t.Fatalf("expected E_EQUIVOCATION_DETECTED, got %+v", eqRes.Result.FailureSummary)
	}
	if len(eqRes.Forks) != 1 || eqRes.Forks[0].Kind != verifyevidence.ForkKindAuditHashEquivocation ||
		eqRes.Forks[0].IndexA != 1 || eqRes.Forks[0].IndexB != 2 || len(eqRes.Forks[0].SignersA) != 2 || len(eqRes.Forks[0].SignersB) != 2 {
		t.Fatalf("unexpected ForkEvidence: %+v", eqRes.Forks)
	}

	// 4. Conflicting ledger_seq at identical (audit_seq, audit_hash).
	obsLedgerConflict := []verifyevidence.CheckpointObservation{
		obsUnorderedOK[0], // audit=5, hash=h5, ledger=4
		makeQuorumObs("alt-ledger", statecommit.CheckpointPayload{NetworkID: "net-1", AuditSeq: 5, AuditHash: h5, LedgerSeq: 9, BackupSeq: 3, CreatedAtMs: 1005}, s1, s3),
	}
	lcRes := verifyevidence.AnalyzeCheckpointForks(obsLedgerConflict, quorumV)
	assertSchemaValidResult(t, sch, "fork-ledger-conflict", lcRes.Result)
	if !lcRes.ForkDetected || lcRes.Result.FailureSummary[verifyevidence.ErrEquivocationDetected] == 0 ||
		len(lcRes.Forks) != 1 || lcRes.Forks[0].Kind != verifyevidence.ForkKindLedgerSeqConflict {
		t.Fatalf("expected ForkKindLedgerSeqConflict, got %+v", lcRes)
	}

	// 5. Cross-sequence inversion: audit_seq_A < audit_seq_B while ledger_seq_A > ledger_seq_B (even when arrived unordered!).
	obsLedgerInv := []verifyevidence.CheckpointObservation{
		makeQuorumObs("higher-audit-lower-ledger", statecommit.CheckpointPayload{NetworkID: "net-1", AuditSeq: 5, AuditHash: h5, LedgerSeq: 2, BackupSeq: 5, CreatedAtMs: 1005}, s1, s2),
		makeQuorumObs("lower-audit-higher-ledger", statecommit.CheckpointPayload{NetworkID: "net-1", AuditSeq: 3, AuditHash: h3, LedgerSeq: 6, BackupSeq: 2, CreatedAtMs: 1003}, s2, s3),
	}
	liRes := verifyevidence.AnalyzeCheckpointForks(obsLedgerInv, quorumV)
	assertSchemaValidResult(t, sch, "fork-ledger-inversion", liRes.Result)
	if !liRes.ForkDetected || liRes.Result.FailureSummary[verifyevidence.ErrRollbackDetected] == 0 ||
		len(liRes.Forks) != 1 || liRes.Forks[0].Kind != verifyevidence.ForkKindLedgerSeqInversion {
		t.Fatalf("expected ForkKindLedgerSeqInversion, got %+v", liRes)
	}

	// 6. Cross-sequence inversion on backup_seq (unsigned mode -> honest warning, still detects contradiction).
	obsBackupInv := []verifyevidence.CheckpointObservation{
		{Source: "w1", Payload: verifyevidence.CheckpointPayload{NetworkID: "net-1", AuditSeq: 1, AuditHash: h1, LedgerSeq: 1, BackupSeq: 10}},
		{Source: "w2", Payload: verifyevidence.CheckpointPayload{NetworkID: "net-1", AuditSeq: 3, AuditHash: h3, LedgerSeq: 3, BackupSeq: 4}},
	}
	biRes := verifyevidence.AnalyzeCheckpointForks(obsBackupInv, nil)
	assertSchemaValidResult(t, sch, "fork-backup-inversion", biRes.Result)
	if !biRes.ForkDetected || biRes.Result.FailureSummary[verifyevidence.ErrRollbackDetected] == 0 ||
		len(biRes.Forks) != 1 || biRes.Forks[0].Kind != verifyevidence.ForkKindBackupSeqInversion {
		t.Fatalf("expected ForkKindBackupSeqInversion, got %+v", biRes)
	}
	if !strings.Contains(strings.Join(biRes.Result.ResidualRisks, "\n"), verifyevidence.WarnUnsignedCheckpoint) {
		t.Errorf("expected WarnUnsignedCheckpoint in ResidualRisks: %v", biRes.Result.ResidualRisks)
	}

	// 7. Empty observations fails closed.
	emptyRes := verifyevidence.AnalyzeCheckpointForks(nil, nil)
	assertSchemaValidResult(t, sch, "fork-empty", emptyRes.Result)
	if emptyRes.Result.OK || emptyRes.Result.FailureSummary[verifyevidence.ErrInputInvalid] == 0 {
		t.Fatalf("expected E_INPUT_INVALID for empty observations, got %+v", emptyRes.Result)
	}
}

func TestDetectChainForkFullPartialPrefixAndDivergence(t *testing.T) {
	sch := compileVerificationResultSchema(t)
	const netID = "net-fork-chain"

	base := makeSyntheticAuditChain(netID, "main", 6)

	// 1. Strict prefix-extension compatibility (chainA 1..6 extends chainB 1..3).
	t.Run("strict_prefix_extension", func(t *testing.T) {
		res := verifyevidence.DetectChainFork(base, base[:3])
		assertSchemaValidResult(t, sch, "chain-prefix-ok", res.Result)
		if !res.Compatible || res.ForkDetected || !res.Result.OK {
			t.Fatalf("expected compatible prefix extension, got %+v", res)
		}
		if res.CommonPrefixSeq != 3 || res.ForkSeq != 0 {
			t.Fatalf("CommonPrefixSeq=%d ForkSeq=%d, want 3 and 0", res.CommonPrefixSeq, res.ForkSeq)
		}
	})

	// 2. Overlapping partial slice (chainA 2..5 vs chainB 1..6).
	t.Run("partial_overlapping_compatible", func(t *testing.T) {
		res := verifyevidence.DetectChainFork(base[1:5], base)
		assertSchemaValidResult(t, sch, "chain-partial-ok", res.Result)
		if !res.Compatible || res.ForkDetected || res.CommonPrefixSeq != 5 || res.ForkSeq != 0 {
			t.Fatalf("unexpected partial overlap result: %+v", res)
		}
	})

	// 3. Fork after seq 3 (agree on 1..3, diverge at seq 4..6).
	t.Run("exact_fork_after_seq_3", func(t *testing.T) {
		forked := append([]verifyevidence.AuditEventSnapshot(nil), base[:3]...)
		prev := base[2].Hash
		for seq := 4; seq <= 6; seq++ {
			sum := sha256.Sum256([]byte(fmt.Sprintf("%s:alt:%d:%s", netID, seq, prev)))
			h := hex.EncodeToString(sum[:])
			forked = append(forked, verifyevidence.AuditEventSnapshot{
				ID:        fmt.Sprintf("au-alt-%d", seq),
				NetworkID: netID,
				Seq:       int64(seq),
				PrevHash:  prev,
				Hash:      h,
			})
			prev = h
		}
		res := verifyevidence.DetectChainFork(base, forked)
		assertSchemaValidResult(t, sch, "chain-fork-seq4", res.Result)
		if !res.ForkDetected || res.Compatible || res.Result.OK {
			t.Fatalf("expected fork detected, got %+v", res)
		}
		if res.CommonPrefixSeq != 3 || res.ForkSeq != 4 {
			t.Fatalf("CommonPrefixSeq=%d ForkSeq=%d, want 3 and 4", res.CommonPrefixSeq, res.ForkSeq)
		}
		if res.Result.FailureSummary[verifyevidence.ErrEquivocationDetected] == 0 {
			t.Fatalf("expected E_EQUIVOCATION_DETECTED, got %+v", res.Result.FailureSummary)
		}
		if len(res.Forks) == 0 || res.Forks[0].SeqA != 4 || res.Forks[0].Kind != verifyevidence.ForkKindChainHashDivergence {
			t.Fatalf("unexpected ForkEvidence: %+v", res.Forks)
		}
	})

	// 4. Genesis fork at seq 1.
	t.Run("genesis_fork_seq_1", func(t *testing.T) {
		alt := makeSyntheticAuditChain(netID, "other-genesis", 3)
		res := verifyevidence.DetectChainFork(base[:3], alt)
		assertSchemaValidResult(t, sch, "chain-genesis-fork", res.Result)
		if !res.ForkDetected || res.CommonPrefixSeq != 0 || res.ForkSeq != 1 ||
			res.Result.FailureSummary[verifyevidence.ErrEquivocationDetected] == 0 {
			t.Fatalf("expected genesis fork at seq 1, got %+v", res)
		}
	})

	// 5. Same Hash claimed at seq 3 with differing PrevHash.
	t.Run("prev_hash_divergence_at_same_seq", func(t *testing.T) {
		alt := append([]verifyevidence.AuditEventSnapshot(nil), base[:4]...)
		alt[2].PrevHash = strings.Repeat("c", 64)
		// Keep internal chainA vs chainB test focused on partial slice starting at seq 3 to isolate PrevHash divergence.
		res := verifyevidence.DetectChainFork(base[:4], alt[2:4])
		assertSchemaValidResult(t, sch, "chain-prevhash-fork", res.Result)
		if !res.ForkDetected || res.ForkSeq != 3 || res.Result.FailureSummary[verifyevidence.ErrEquivocationDetected] == 0 {
			t.Fatalf("expected prev_hash fork at seq 3, got %+v", res)
		}
		if len(res.Forks) == 0 || res.Forks[0].Kind != verifyevidence.ForkKindChainPrevHashDiverge {
			t.Fatalf("expected ForkKindChainPrevHashDiverge, got %+v", res.Forks)
		}
	})

	// 6. Adjacent disjoint partial chains (1..3 vs 4..6): mismatched boundary PrevHash caught!
	t.Run("disjoint_adjacent_boundary_mismatch", func(t *testing.T) {
		altSuffix := append([]verifyevidence.AuditEventSnapshot(nil), base[3:6]...)
		altSuffix[0].PrevHash = strings.Repeat("9", 64)
		res := verifyevidence.DetectChainFork(base[:3], altSuffix)
		assertSchemaValidResult(t, sch, "chain-boundary-mismatch", res.Result)
		if !res.ForkDetected || res.ForkSeq != 4 || res.Result.FailureSummary[verifyevidence.ErrEquivocationDetected] == 0 {
			t.Fatalf("expected boundary fork at seq 4, got %+v", res)
		}
	})

	// 7. Adjacent disjoint partial chains with valid boundary link -> compatible with honest residual risk.
	t.Run("disjoint_adjacent_boundary_compatible", func(t *testing.T) {
		res := verifyevidence.DetectChainFork(base[:3], base[3:6])
		assertSchemaValidResult(t, sch, "chain-boundary-ok", res.Result)
		if !res.Compatible || res.ForkDetected || !res.Result.OK {
			t.Fatalf("expected compatible adjacent chains, got %+v", res)
		}
		if !strings.Contains(strings.Join(res.Result.ResidualRisks, "\n"), "disjoint sequence ranges") {
			t.Errorf("expected disjoint residual risk disclosure, got %v", res.Result.ResidualRisks)
		}
	})

	// 8. Cross-network chains rejected with E_INPUT_INVALID.
	t.Run("different_network_ids_rejected", func(t *testing.T) {
		otherNet := makeSyntheticAuditChain("net-other", "main", 2)
		res := verifyevidence.DetectChainFork(base[:2], otherNet)
		assertSchemaValidResult(t, sch, "chain-cross-net", res.Result)
		if res.Compatible || res.Result.OK || res.Result.FailureSummary[verifyevidence.ErrInputInvalid] == 0 {
			t.Fatalf("expected E_INPUT_INVALID on mismatched network_ids, got %+v", res.Result)
		}
	})
}
