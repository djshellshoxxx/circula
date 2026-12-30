package statecommit

import (
	"cmp"
	"errors"
	"fmt"
	"math"
	"slices"
	"strings"
	"testing"
)

func buildTestAuditChain(scope string, count int, startMs int64, idPrefix, action string) []AuditEventRecord {
	out := make([]AuditEventRecord, 0, count)
	prev := ""
	for i := 1; i <= count; i++ {
		actorType := "member"
		if scope == "" {
			actorType = "platform_operator"
		}
		ev := AuditEventRecord{
			PrevHash:      prev,
			ID:            fmt.Sprintf("%s-%04d", idPrefix, i),
			NetworkID:     scope,
			Seq:           int64(i),
			OccurredAtMs:  startMs + int64(i)*1000,
			ActorType:     actorType,
			ActorID:       fmt.Sprintf("actor-%d", i),
			Action:        action,
			TargetType:    "transaction",
			TargetID:      fmt.Sprintf("target-%d", i),
			RequestID:     fmt.Sprintf("req-%d", i),
			SummaryBefore: "{}",
			SummaryAfter:  fmt.Sprintf(`{"seq":%d}`, i),
			SubjectIDs:    []string{"subj-b", "subj-a"},
		}
		h := ComputeAuditHash(ev)
		ev.Hash = h
		prev = h
		out = append(out, ev)
	}
	return out
}

func TestComputeAuditHashVectorsAndProperties(t *testing.T) {
	// CPS-013 §2.3 normative vector.
	cpsVec := AuditEventRecord{
		PrevHash:      "",
		ID:            "01950000-0000-7000-8000-000000000001",
		NetworkID:     "01950000-0000-7000-8000-000000000010",
		Seq:           1,
		OccurredAtMs:  1765843200000,
		ActorType:     "member",
		ActorID:       "01950000-0000-7000-8000-000000000101",
		Action:        "transaction.completed",
		TargetType:    "transaction",
		TargetID:      "01950000-0000-7000-8000-000000000201",
		RequestID:     "req-00000001",
		IdemRef:       "c684dd39a241cdbb",
		SummaryBefore: `{"status":"proposed"}`,
		SummaryAfter:  `{"amount":1000,"ledger_seq":1,"status":"completed"}`,
		Reason:        "",
		SubjectIDs:    []string{"01950000-0000-7000-8000-000000000102", "01950000-0000-7000-8000-000000000101"},
	}
	const wantCPS = "34ce8d98fb38b81d527b745794a56576be2eaf77b4e23ce93961b1329117ce2c"
	if got := ComputeAuditHash(cpsVec); got != wantCPS {
		t.Fatalf("CPS-013 §2.3 ComputeAuditHash = %s, want %s", got, wantCPS)
	}
	// Must not mutate SubjectIDs.
	if cpsVec.SubjectIDs[0] != "01950000-0000-7000-8000-000000000102" {
		t.Fatalf("ComputeAuditHash mutated SubjectIDs: %v", cpsVec.SubjectIDs)
	}

	// Go/Rust pinned legacy fixture vector.
	legacyVec := AuditEventRecord{
		PrevHash:      "previous-hash",
		ID:            "event-legacy",
		NetworkID:     "network-legacy",
		Seq:           17,
		OccurredAtMs:  1700000000123,
		ActorType:     "network_administrator",
		ActorID:       "member-admin",
		Action:        "transaction.completed",
		TargetType:    "transaction",
		TargetID:      "transaction-legacy",
		RequestID:     "request-legacy",
		IdemRef:       "idem-legacy",
		SummaryBefore: `{"status":"proposed"}`,
		SummaryAfter:  `{"amount":2500,"status":"completed"}`,
		Reason:        "fixed audit fixture",
		SubjectIDs:    []string{"member-z", "member-a"},
		Hash:          "ignored-persisted-hash",
	}
	const wantLegacy = "b38fd6df574433218ca26bb7d39853153800e7a748e0ba914aa64932c141a706"
	if got := ComputeAuditHash(legacyVec); got != wantLegacy {
		t.Fatalf("legacy ComputeAuditHash = %s, want %s", got, wantLegacy)
	}

	// ASCII byte-order sort invariance ("B" < "a" < "b").
	e1 := legacyVec
	e1.SubjectIDs = []string{"b", "a", "B"}
	e2 := legacyVec
	e2.SubjectIDs = []string{"B", "a", "b"}
	if ComputeAuditHash(e1) != ComputeAuditHash(e2) {
		t.Fatalf("subject sorting not order-invariant")
	}
}

func TestVerifyAuditChainAndSA13Options(t *testing.T) {
	// Empty scope without head passes.
	repEmpty, err := VerifyAuditChain(nil, nil, AuditVerifyOptions{})
	if err != nil || !repEmpty.IsValid() || repEmpty.EventsChecked != 0 || repEmpty.LastSeq != 0 || repEmpty.LastHash != "" {
		t.Fatalf("empty chain: rep=%+v err=%v", repEmpty, err)
	}

	chain := buildTestAuditChain("net-1", 4, 1700000000000, "ev", "transaction.completed")
	head := &AuditAnchorPoint{Seq: 4, Hash: chain[3].Hash}

	// Valid chain + matching head passes.
	repOK, err := VerifyAuditChain(chain, head, AuditVerifyOptions{})
	if err != nil || !repOK.IsValid() || repOK.EventsChecked != 4 || repOK.LastSeq != 4 || repOK.LastHash != chain[3].Hash {
		t.Fatalf("valid chain: rep=%+v err=%v", repOK, err)
	}

	// Default options fail closed when head is missing (SA-09).
	repMissing, err := VerifyAuditChain(chain, nil, AuditVerifyOptions{})
	if !errors.Is(err, ErrAuditChainInvalid) || repMissing.IsValid() {
		t.Fatalf("missing head: rep=%+v err=%v", repMissing, err)
	}
	var chainErr *AuditChainError
	if !errors.As(err, &chainErr) || len(chainErr.Findings) != 1 || chainErr.Findings[0].Kind != AuditFindingMissingAuditHead {
		t.Fatalf("expected AuditFindingMissingAuditHead, got %+v", err)
	}
	if chainErr.Findings[0].String() != "audit head record missing (chain ends at 4)" {
		t.Fatalf("unexpected finding string: %q", chainErr.Findings[0].String())
	}

	// SA-13 legacy mode accepts valid chain without head and skips mismatched/invalid heads.
	legacy := AuditVerifyOptions{LegacyAuditWithoutHead: true}
	repLegacy, err := VerifyAuditChain(chain, nil, legacy)
	if err != nil || !repLegacy.IsValid() || repLegacy.LastSeq != 4 || repLegacy.LastHash != chain[3].Hash {
		t.Fatalf("legacy without head: rep=%+v err=%v", repLegacy, err)
	}
	repLegacyBadHead, err := VerifyAuditChain(chain, &AuditAnchorPoint{Seq: 1, Hash: "wrong"}, legacy)
	if err != nil || !repLegacyBadHead.IsValid() {
		t.Fatalf("legacy with mismatched head: rep=%+v err=%v", repLegacyBadHead, err)
	}
	repLegacyZeroHead, err := VerifyAuditChain(chain, &AuditAnchorPoint{Seq: 0, Hash: ""}, legacy)
	if err != nil || !repLegacyZeroHead.IsValid() {
		t.Fatalf("legacy with zero head: rep=%+v err=%v", repLegacyZeroHead, err)
	}

	// SA-13 legacy mode STILL catches content tamper without emitting MissingAuditHead.
	tampered := slices.Clone(chain)
	tampered[1].SummaryAfter = `{"seq":999}`
	repTampered, err := VerifyAuditChain(tampered, nil, legacy)
	if !errors.Is(err, ErrAuditChainInvalid) || len(repTampered.Findings) != 1 ||
		repTampered.Findings[0].Kind != AuditFindingContentHashMismatch || repTampered.Findings[0].Seq != 2 {
		t.Fatalf("legacy tampered: rep=%+v err=%v", repTampered, err)
	}

	// Invalid head seq (0 on empty chain, -1 on non-empty chain).
	repZero, err := VerifyAuditChain(nil, &AuditAnchorPoint{Seq: 0, Hash: ""}, AuditVerifyOptions{})
	if !errors.Is(err, ErrAuditChainInvalid) || len(repZero.Findings) != 1 || repZero.Findings[0].Kind != AuditFindingInvalidAuditHeadSeq {
		t.Fatalf("zero head seq: rep=%+v err=%v", repZero, err)
	}
	repNeg, err := VerifyAuditChain(chain, &AuditAnchorPoint{Seq: -1, Hash: "abc"}, AuditVerifyOptions{})
	if !errors.Is(err, ErrAuditChainInvalid) || len(repNeg.Findings) != 1 || repNeg.Findings[0].Kind != AuditFindingInvalidAuditHeadSeq {
		t.Fatalf("negative head seq: rep=%+v err=%v", repNeg, err)
	}

	// Tail truncation, full wipe, altered head hash, stale head -> HeadMismatch.
	repTrunc, err := VerifyAuditChain(chain[:3], head, AuditVerifyOptions{})
	if !errors.Is(err, ErrAuditChainInvalid) || len(repTrunc.Findings) != 1 || repTrunc.Findings[0].Kind != AuditFindingHeadMismatch {
		t.Fatalf("truncation: rep=%+v err=%v", repTrunc, err)
	}
	repWipe, err := VerifyAuditChain(nil, head, AuditVerifyOptions{})
	if !errors.Is(err, ErrAuditChainInvalid) || len(repWipe.Findings) != 1 || repWipe.Findings[0].Kind != AuditFindingHeadMismatch {
		t.Fatalf("full wipe: rep=%+v err=%v", repWipe, err)
	}
	badHashHead := &AuditAnchorPoint{Seq: 4, Hash: strings.Repeat("0", 64)}
	repBadHash, err := VerifyAuditChain(chain, badHashHead, AuditVerifyOptions{})
	if !errors.Is(err, ErrAuditChainInvalid) || len(repBadHash.Findings) != 1 || repBadHash.Findings[0].Kind != AuditFindingHeadMismatch {
		t.Fatalf("altered head hash: rep=%+v err=%v", repBadHash, err)
	}

	// Mutually exclusive per-event precedence: deleting event 2 triggers ONLY SequenceGap (not BrokenPrevHash).
	missingMid := []AuditEventRecord{chain[0], chain[2]}
	repGap, err := VerifyAuditChain(missingMid, &AuditAnchorPoint{Seq: 3, Hash: chain[2].Hash}, AuditVerifyOptions{})
	if !errors.Is(err, ErrAuditChainInvalid) || len(repGap.Findings) != 1 || repGap.Findings[0].Kind != AuditFindingSequenceGap {
		t.Fatalf("missing middle: rep=%+v err=%v", repGap, err)
	}
	if repGap.Findings[0].ExpectedSeq == nil || *repGap.Findings[0].ExpectedSeq != 2 {
		t.Fatalf("expected ExpectedSeq=2, got %v", repGap.Findings[0].ExpectedSeq)
	}

	// Contiguous seq with BOTH broken prev_hash AND tampered content reports ONLY BrokenPrevHash.
	brokenAndTampered := buildTestAuditChain("net-1", 2, 1700000000000, "ev", "tx")
	brokenAndTampered[1].PrevHash = strings.Repeat("0", 64)
	brokenAndTampered[1].Reason = "tampered"
	repBroken, err := VerifyAuditChain(brokenAndTampered, &AuditAnchorPoint{Seq: 2, Hash: brokenAndTampered[1].Hash}, AuditVerifyOptions{})
	if !errors.Is(err, ErrAuditChainInvalid) || len(repBroken.Findings) != 1 || repBroken.Findings[0].Kind != AuditFindingBrokenPrevHash {
		t.Fatalf("broken+tampered: rep=%+v err=%v", repBroken, err)
	}

	// math.MaxInt64 overflow safety.
	eMax := AuditEventRecord{ID: "ev-max", Seq: math.MaxInt64}
	eMax.Hash = ComputeAuditHash(eMax)
	eAfter := AuditEventRecord{PrevHash: eMax.Hash, ID: "ev-after", Seq: 1}
	eAfter.Hash = ComputeAuditHash(eAfter)
	repMax, err := VerifyAuditChain([]AuditEventRecord{eMax, eAfter}, &AuditAnchorPoint{Seq: 1, Hash: eAfter.Hash}, AuditVerifyOptions{})
	if !errors.Is(err, ErrAuditChainInvalid) || len(repMax.Findings) < 2 {
		t.Fatalf("max int64 chain: rep=%+v err=%v", repMax, err)
	}
	if repMax.Findings[1].Kind != AuditFindingSequenceGap || repMax.Findings[1].ExpectedSeq != nil {
		t.Fatalf("expected ExpectedSeq=nil after MaxInt64, got %+v", repMax.Findings[1])
	}
}

func TestVerifyQuorumCheckpointWithMapEmptySignerIDsAndPolicies(t *testing.T) {
	op1 := testSigner(t, 0x41, "op-1")
	op2 := testSigner(t, 0x42, "op-2")
	rogue := testSigner(t, 0x99, "rogue")
	defer op1.Close()
	defer op2.Close()
	defer rogue.Close()

	payload := baseCheckpointPayload()
	s1, _ := op1.SignCheckpoint(payload)
	s2, _ := op2.SignCheckpoint(payload)
	sRogue, _ := rogue.SignCheckpoint(payload)

	q := NewQuorumCheckpoint(payload)
	_ = q.PushSigned(s1)
	_ = q.PushSigned(s2)

	trusted := map[string]CheckpointVerifier{
		"op-1": op1.Verifier(),
		"op-2": op2.Verifier(),
	}
	qv, err := VerifyQuorumCheckpointWithMap(q, trusted, 2)
	if err != nil || len(qv.VerifiedSigners) != 2 || qv.Threshold != 2 || qv.TotalTrusted != 2 {
		t.Fatalf("valid quorum map failed: qv=%+v err=%v", qv, err)
	}

	// Empty key in trusted map rejected even when threshold == 1 and valid op-1 attests!
	anyV, _ := NewEd25519CheckpointVerifierAnyID(op1.PublicKey())
	badMap := map[string]CheckpointVerifier{
		"":     anyV,
		"op-1": op1.Verifier(),
	}
	q1 := NewQuorumCheckpoint(payload)
	_ = q1.PushSigned(s1)
	if _, err := VerifyQuorumCheckpointWithMap(q1, badMap, 1); !errors.Is(err, ErrEmptySignerID) {
		t.Fatalf("empty trusted key err = %v, want ErrEmptySignerID", err)
	}

	// Nil verifier in trusted map rejected.
	nilMap := map[string]CheckpointVerifier{"op-1": nil}
	if _, err := VerifyQuorumCheckpointWithMap(q1, nilMap, 1); !errors.Is(err, ErrInvalidPublicKey) {
		t.Fatalf("nil verifier in map err = %v, want ErrInvalidPublicKey", err)
	}

	// Invalid thresholds rejected.
	if _, err := VerifyQuorumCheckpointWithMap(q1, trusted, 0); !errors.Is(err, ErrInvalidThreshold) {
		t.Fatalf("threshold 0 err = %v, want ErrInvalidThreshold", err)
	}
	if _, err := VerifyQuorumCheckpointWithMap(q1, trusted, 3); !errors.Is(err, ErrInvalidThreshold) {
		t.Fatalf("threshold > N err = %v, want ErrInvalidThreshold", err)
	}

	// Empty attestation signer_id rejected with ErrEmptySignerID (not ErrUnknownSigner).
	qEmptyAtt := NewQuorumCheckpoint(payload)
	qEmptyAtt.Attestations = append(qEmptyAtt.Attestations, CheckpointAttestation{
		SignerID:     "",
		SignatureHex: s1.SignatureHex,
	})
	if _, err := VerifyQuorumCheckpointWithMap(qEmptyAtt, trusted, 1); !errors.Is(err, ErrEmptySignerID) {
		t.Fatalf("empty attestation signer_id err = %v, want ErrEmptySignerID", err)
	}

	// Duplicate, unknown, forged, insufficient.
	qDup := NewQuorumCheckpoint(payload)
	_ = qDup.PushSigned(s1)
	_ = qDup.PushSigned(s1)
	if _, err := VerifyQuorumCheckpointWithMap(qDup, trusted, 2); !errors.Is(err, ErrDuplicateSigner) {
		t.Fatalf("dup signer err = %v, want ErrDuplicateSigner", err)
	}
	qUnk := NewQuorumCheckpoint(payload)
	_ = qUnk.PushSigned(s1)
	_ = qUnk.PushSigned(sRogue)
	if _, err := VerifyQuorumCheckpointWithMap(qUnk, trusted, 2); !errors.Is(err, ErrUnknownSigner) {
		t.Fatalf("unknown signer err = %v, want ErrUnknownSigner", err)
	}
	qBadSig := NewQuorumCheckpoint(payload)
	_ = qBadSig.PushSigned(s1)
	badS2 := s2
	badS2.SignatureHex = strings.Repeat("00", 64)
	_ = qBadSig.PushSigned(badS2)
	if _, err := VerifyQuorumCheckpointWithMap(qBadSig, trusted, 2); !errors.Is(err, ErrInvalidSignature) {
		t.Fatalf("forged sig err = %v, want ErrInvalidSignature", err)
	}
	if _, err := VerifyQuorumCheckpointWithMap(q1, trusted, 2); !errors.Is(err, ErrInsufficientQuorum) {
		t.Fatalf("insufficient quorum err = %v, want ErrInsufficientQuorum", err)
	}
}

func TestVerifyCheckpointAndQuorumAgainstAuditChain(t *testing.T) {
	chain := buildTestAuditChain("net-alpha", 5, 1700000000000, "ev", "transaction.completed")
	head := &AuditAnchorPoint{Seq: 5, Hash: chain[4].Hash}

	op1 := testSigner(t, 0x11, "witness-1")
	op2 := testSigner(t, 0x22, "witness-2")
	op3 := testSigner(t, 0x33, "witness-3")
	defer op1.Close()
	defer op2.Close()
	defer op3.Close()

	quorum, err := NewEd25519QuorumVerifier([]QuorumSigner{
		{SignerID: "witness-1", PublicKey: op1.PublicKey()},
		{SignerID: "witness-2", PublicKey: op2.PublicKey()},
		{SignerID: "witness-3", PublicKey: op3.PublicKey()},
	}, 2)
	if err != nil {
		t.Fatal(err)
	}

	payload := CheckpointPayload{
		NetworkID:   "net-alpha",
		AuditSeq:    3,
		AuditHash:   chain[2].Hash,
		LedgerSeq:   20,
		BackupSeq:   4,
		CreatedAtMs: 1700000003000,
	}
	s1, _ := op1.SignCheckpoint(payload)
	s2, _ := op2.SignCheckpoint(payload)
	qValid := NewQuorumCheckpoint(payload)
	_ = qValid.PushSigned(s1)
	_ = qValid.PushSigned(s2)

	// 1. Valid post-checkpoint growth (audit 3 -> 5, ledger 20 -> 25).
	rep, err := VerifyCheckpointAgainstAuditChain(&s1, op1.Verifier(), chain, head, 25, AuditVerifyOptions{})
	if err != nil || !rep.IsValid() || rep.EventsChecked != 5 || rep.LastSeq != 5 {
		t.Fatalf("valid post-checkpoint growth: rep=%+v err=%v", rep, err)
	}
	qv, qrep, err := VerifyQuorumCheckpointAgainstAuditChain(&qValid, quorum, chain, head, 25, AuditVerifyOptions{})
	if err != nil || len(qv.VerifiedSigners) != 2 || qrep.LastSeq != 5 {
		t.Fatalf("valid quorum growth: qv=%+v qrep=%+v err=%v", qv, qrep, err)
	}

	// 2. Valid exact match (audit 5 == 5, ledger 20 == 20).
	exactP := payload
	exactP.AuditSeq = 5
	exactP.AuditHash = chain[4].Hash
	exactS, _ := op1.SignCheckpoint(exactP)
	if _, err := VerifyCheckpointAgainstAuditChain(&exactS, op1.Verifier(), chain, head, 20, AuditVerifyOptions{}); err != nil {
		t.Fatalf("exact match failed: %v", err)
	}

	// 3. Valid genesis checkpoint (audit_seq == 0, ledger_seq == 0) on empty AND grown chain.
	genP := CheckpointPayload{
		NetworkID:   "net-alpha",
		AuditSeq:    0,
		AuditHash:   "",
		LedgerSeq:   0,
		BackupSeq:   1,
		CreatedAtMs: 1700000000000,
	}
	genS, _ := op1.SignCheckpoint(genP)
	if _, err := VerifyCheckpointAgainstAuditChain(&genS, op1.Verifier(), nil, nil, 0, AuditVerifyOptions{}); err != nil {
		t.Fatalf("genesis on empty chain failed: %v", err)
	}
	if _, err := VerifyCheckpointAgainstAuditChain(&genS, op1.Verifier(), chain, head, 25, AuditVerifyOptions{}); err != nil {
		t.Fatalf("genesis on grown chain failed: %v", err)
	}

	// 4. Ledger rollback MUST fail closed even when audit_seq == 0 && ledger_seq > 0!
	genWithLedger := genP
	genWithLedger.LedgerSeq = 5
	genWithLedgerS, _ := op1.SignCheckpoint(genWithLedger)
	if _, err := VerifyCheckpointAgainstAuditChain(&genWithLedgerS, op1.Verifier(), nil, nil, 4, AuditVerifyOptions{}); !errors.Is(err, ErrLedgerSeqBehind) {
		t.Fatalf("audit_seq==0 ledger rollback err = %v, want ErrLedgerSeqBehind", err)
	}
	if _, err := VerifyCheckpointAgainstAuditChain(&genWithLedgerS, op1.Verifier(), nil, nil, 5, AuditVerifyOptions{}); err != nil {
		t.Fatalf("audit_seq==0 matching ledger_seq failed: %v", err)
	}

	// 5. Auth-first: forged sig / nil inputs / short quorum / empty signer MUST fail BEFORE payload/chain/negative ledger!
	forged := s1
	forged.Payload.AuditSeq = -99
	if _, err := VerifyCheckpointAgainstAuditChain(&forged, op1.Verifier(), nil, nil, -5, AuditVerifyOptions{}); !errors.Is(err, ErrInvalidSignature) {
		t.Fatalf("forged single sig err = %v, want ErrInvalidSignature", err)
	}
	if _, err := VerifyCheckpointAgainstAuditChain(nil, op1.Verifier(), nil, nil, -5, AuditVerifyOptions{}); !errors.Is(err, ErrInvalidSignature) {
		t.Fatalf("nil cp err = %v, want ErrInvalidSignature", err)
	}
	if _, err := VerifyCheckpointAgainstAuditChain(&s1, nil, nil, nil, -5, AuditVerifyOptions{}); !errors.Is(err, ErrInvalidSignature) {
		t.Fatalf("nil verifier err = %v, want ErrInvalidSignature", err)
	}

	forgedQ := qValid
	forgedQ.Attestations = slices.Clone(qValid.Attestations)
	forgedQ.Attestations[1].SignatureHex = strings.Repeat("00", 64)
	if _, _, err := VerifyQuorumCheckpointAgainstAuditChain(&forgedQ, quorum, nil, nil, -5, AuditVerifyOptions{}); !errors.Is(err, ErrInvalidSignature) {
		t.Fatalf("forged quorum sig err = %v, want ErrInvalidSignature", err)
	}
	shortQ := NewQuorumCheckpoint(payload)
	_ = shortQ.PushSigned(s1)
	if _, _, err := VerifyQuorumCheckpointAgainstAuditChain(&shortQ, quorum, nil, nil, -5, AuditVerifyOptions{}); !errors.Is(err, ErrInsufficientQuorum) {
		t.Fatalf("short quorum err = %v, want ErrInsufficientQuorum", err)
	}
	emptyIDQ := NewQuorumCheckpoint(payload)
	emptyIDQ.Attestations = append(emptyIDQ.Attestations, CheckpointAttestation{SignerID: "", SignatureHex: s1.SignatureHex})
	if _, _, err := VerifyQuorumCheckpointAgainstAuditChain(&emptyIDQ, quorum, nil, nil, -5, AuditVerifyOptions{}); !errors.Is(err, ErrEmptySignerID) {
		t.Fatalf("empty signer_id quorum err = %v, want ErrEmptySignerID", err)
	}
	if _, _, err := VerifyQuorumCheckpointAgainstAuditChain(nil, quorum, nil, nil, 0, AuditVerifyOptions{}); !errors.Is(err, ErrInvalidSignature) {
		t.Fatalf("nil quorum cp err = %v, want ErrInvalidSignature", err)
	}
	if _, _, err := VerifyQuorumCheckpointAgainstAuditChain(&qValid, nil, nil, nil, 0, AuditVerifyOptions{}); !errors.Is(err, ErrInvalidThreshold) {
		t.Fatalf("nil quorum verifier err = %v, want ErrInvalidThreshold", err)
	}
	dupQ := NewQuorumCheckpoint(payload)
	_ = dupQ.PushSigned(s1)
	_ = dupQ.PushSigned(s1)
	if _, _, err := VerifyQuorumCheckpointAgainstAuditChain(&dupQ, quorum, chain, head, 25, AuditVerifyOptions{}); !errors.Is(err, ErrDuplicateSigner) {
		t.Fatalf("duplicate signer quorum err = %v, want ErrDuplicateSigner", err)
	}
	rogueSigner := testSigner(t, 0x99, "rogue")
	defer rogueSigner.Close()
	rogueS, _ := rogueSigner.SignCheckpoint(payload)
	unkQ := NewQuorumCheckpoint(payload)
	_ = unkQ.PushSigned(s1)
	_ = unkQ.PushSigned(rogueS)
	if _, _, err := VerifyQuorumCheckpointAgainstAuditChain(&unkQ, quorum, chain, head, 25, AuditVerifyOptions{}); !errors.Is(err, ErrUnknownSigner) {
		t.Fatalf("unknown signer quorum err = %v, want ErrUnknownSigner", err)
	}
	// Quorum passes auth, then fails post-auth live ledger check.
	if _, _, err := VerifyQuorumCheckpointAgainstAuditChain(&qValid, quorum, chain, head, 19, AuditVerifyOptions{}); !errors.Is(err, ErrLedgerSeqBehind) {
		t.Fatalf("quorum post-auth ledger rollback err = %v, want ErrLedgerSeqBehind", err)
	}
	// AuditChainError.Error() formatting check (both non-empty and empty).
	var emptyACE AuditChainError
	if emptyACE.Error() == "" {
		t.Fatalf("empty AuditChainError.Error() should not be empty")
	}
	if _, err := VerifyAuditChain(chain, nil, AuditVerifyOptions{}); err == nil || !strings.Contains(err.Error(), "missing") {
		t.Fatalf("unexpected AuditChainError.Error(): %v", err)
	}

	// 6. Invalid payload invariants after valid signature.
	badPayload := payload
	badPayload.AuditHash = ""
	badSigned, _ := op1.SignCheckpoint(badPayload)
	if _, err := VerifyCheckpointAgainstAuditChain(&badSigned, op1.Verifier(), chain, head, 25, AuditVerifyOptions{}); !errors.Is(err, ErrInvalidAuditHashState) {
		t.Fatalf("invalid payload err = %v, want ErrInvalidAuditHashState", err)
	}

	// 7. Negative live_ledger_seq.
	if _, err := VerifyCheckpointAgainstAuditChain(&s1, op1.Verifier(), chain, head, -1, AuditVerifyOptions{}); !errors.Is(err, ErrNegativeLiveLedgerSeq) {
		t.Fatalf("negative live_ledger_seq err = %v, want ErrNegativeLiveLedgerSeq", err)
	}

	// 8. Ledger rollback.
	if _, err := VerifyCheckpointAgainstAuditChain(&s1, op1.Verifier(), chain, head, 19, AuditVerifyOptions{}); !errors.Is(err, ErrLedgerSeqBehind) {
		t.Fatalf("ledger rollback err = %v, want ErrLedgerSeqBehind", err)
	}

	// 9. Audit truncation.
	shortHead := &AuditAnchorPoint{Seq: 2, Hash: chain[1].Hash}
	if _, err := VerifyCheckpointAgainstAuditChain(&s1, op1.Verifier(), chain[:2], shortHead, 25, AuditVerifyOptions{}); !errors.Is(err, ErrAuditSeqMissing) {
		t.Fatalf("audit truncation err = %v, want ErrAuditSeqMissing", err)
	}

	// 10. Full history rewrite (valid chain, different hash at seq 3).
	rewritten := buildTestAuditChain("net-alpha", 5, 1700000000000, "ev", "transaction.rewritten")
	rewrittenHead := &AuditAnchorPoint{Seq: 5, Hash: rewritten[4].Hash}
	if _, err := VerifyCheckpointAgainstAuditChain(&s1, op1.Verifier(), rewritten, rewrittenHead, 25, AuditVerifyOptions{}); !errors.Is(err, ErrAuditHashMismatch) {
		t.Fatalf("rewritten history err = %v, want ErrAuditHashMismatch", err)
	}

	// 11. Scope mismatch.
	otherNet := buildTestAuditChain("net-beta", 5, 1700000000000, "ev", "transaction.completed")
	otherHead := &AuditAnchorPoint{Seq: 5, Hash: otherNet[4].Hash}
	if _, err := VerifyCheckpointAgainstAuditChain(&s1, op1.Verifier(), otherNet, otherHead, 25, AuditVerifyOptions{}); !errors.Is(err, ErrAuditScopeMismatch) {
		t.Fatalf("scope mismatch err = %v, want ErrAuditScopeMismatch", err)
	}

	// 12. Missing audit head fails closed under default opts, passes under SA-13 LegacyAuditWithoutHead.
	if _, err := VerifyCheckpointAgainstAuditChain(&s1, op1.Verifier(), chain, nil, 25, AuditVerifyOptions{}); !errors.Is(err, ErrAuditChainInvalid) {
		t.Fatalf("missing head default err = %v, want ErrAuditChainInvalid", err)
	}
	if _, err := VerifyCheckpointAgainstAuditChain(&s1, op1.Verifier(), chain, nil, 25, AuditVerifyOptions{LegacyAuditWithoutHead: true}); err != nil {
		t.Fatalf("missing head legacy mode failed: %v", err)
	}
}

func sortedEntryLeaves(entries []EntryRecord) [][32]byte {
	sorted := slices.Clone(entries)
	slices.SortFunc(sorted, func(a, b EntryRecord) int {
		if c := cmp.Compare(a.LedgerSeq, b.LedgerSeq); c != 0 {
			return c
		}
		if c := cmp.Compare(a.TxID, b.TxID); c != 0 {
			return c
		}
		return cmp.Compare(a.EntryID, b.EntryID)
	})
	leaves := make([][32]byte, len(sorted))
	for i, e := range sorted {
		leaves[i] = HashEntryLeaf(e)
	}
	return leaves
}

func buildEvolutionFixture(t *testing.T) ([]StateCommitment, []ConsistencyProof, []LedgerTransition, [][]EntryRecord) {
	t.Helper()
	ctx := testContext()

	// Step 0: genesis accounts with 0 balances, 0 entries, 0 audit.
	snap0 := LedgerSnapshotInput{
		Context:   ctx,
		LedgerSeq: 0,
		Accounts: []AccountState{
			{AccountID: "acct-sys", IsSystem: true, Balance: 0},
			{AccountID: "acct-alice", IsSystem: false, Balance: 0},
			{AccountID: "acct-bob", IsSystem: false, Balance: 0},
		},
	}
	// Step 1: tx-1 sys -> alice 500
	e1d := EntryRecord{EntryID: "ent-1d", TxID: "tx-1", AccountID: "acct-sys", LedgerSeq: 1, Amount: -500, PostedAtMs: 1700000001000}
	e1c := EntryRecord{EntryID: "ent-1c", TxID: "tx-1", AccountID: "acct-alice", LedgerSeq: 1, Amount: 500, PostedAtMs: 1700000001000}
	snap1 := LedgerSnapshotInput{
		Context:   ctx,
		LedgerSeq: 1,
		Accounts: []AccountState{
			{AccountID: "acct-sys", IsSystem: true, Balance: -500},
			{AccountID: "acct-alice", IsSystem: false, Balance: 500},
			{AccountID: "acct-bob", IsSystem: false, Balance: 0},
		},
		Entries: []EntryRecord{e1d, e1c},
		Audit:   []AuditAnchorPoint{{Seq: 1, Hash: testAuditHash("a1")}},
	}
	// Step 2: tx-2 alice -> bob 200
	e2d := EntryRecord{EntryID: "ent-2d", TxID: "tx-2", AccountID: "acct-alice", LedgerSeq: 2, Amount: -200, PostedAtMs: 1700000002000}
	e2c := EntryRecord{EntryID: "ent-2c", TxID: "tx-2", AccountID: "acct-bob", LedgerSeq: 2, Amount: 200, PostedAtMs: 1700000002000}
	snap2 := LedgerSnapshotInput{
		Context:   ctx,
		LedgerSeq: 2,
		Accounts: []AccountState{
			{AccountID: "acct-sys", IsSystem: true, Balance: -500},
			{AccountID: "acct-alice", IsSystem: false, Balance: 300},
			{AccountID: "acct-bob", IsSystem: false, Balance: 200},
		},
		Entries: []EntryRecord{e1d, e1c, e2d, e2c},
		Audit: []AuditAnchorPoint{
			{Seq: 1, Hash: testAuditHash("a1")},
			{Seq: 2, Hash: testAuditHash("a2")},
		},
	}
	// Step 3: tx-3 bob -> alice 50
	e3d := EntryRecord{EntryID: "ent-3d", TxID: "tx-3", AccountID: "acct-bob", LedgerSeq: 3, Amount: -50, PostedAtMs: 1700000003000}
	e3c := EntryRecord{EntryID: "ent-3c", TxID: "tx-3", AccountID: "acct-alice", LedgerSeq: 3, Amount: 50, PostedAtMs: 1700000003000}
	snap3 := LedgerSnapshotInput{
		Context:   ctx,
		LedgerSeq: 3,
		Accounts: []AccountState{
			{AccountID: "acct-sys", IsSystem: true, Balance: -500},
			{AccountID: "acct-alice", IsSystem: false, Balance: 350},
			{AccountID: "acct-bob", IsSystem: false, Balance: 150},
		},
		Entries: []EntryRecord{e1d, e1c, e2d, e2c, e3d, e3c},
		Audit: []AuditAnchorPoint{
			{Seq: 1, Hash: testAuditHash("a1")},
			{Seq: 2, Hash: testAuditHash("a2")},
			{Seq: 3, Hash: testAuditHash("a3")},
		},
	}

	inputs := []LedgerSnapshotInput{snap0, snap1, snap2, snap3}
	commits := make([]StateCommitment, len(inputs))
	allEntries := make([][]EntryRecord, len(inputs))
	for i, in := range inputs {
		c, err := BuildStateCommitment(in)
		if err != nil {
			t.Fatalf("BuildStateCommitment[%d]: %v", i, err)
		}
		commits[i] = *c
		allEntries[i] = in.Entries
	}

	proofs := make([]ConsistencyProof, len(inputs)-1)
	for i := 0; i < len(inputs)-1; i++ {
		nextLeaves := sortedEntryLeaves(allEntries[i+1])
		pr, err := ComputeConsistencyProof(nextLeaves, len(allEntries[i]))
		if err != nil {
			t.Fatalf("ComputeConsistencyProof[%d]: %v", i, err)
		}
		proofs[i] = *pr
	}

	makeTr := func(prev, next StateCommitment, txID, payer, payee string, amt int64, ea, eb EntryRecord) LedgerTransition {
		dig, err := ComputeTransitionEntriesDigest(ea, eb)
		if err != nil {
			t.Fatalf("ComputeTransitionEntriesDigest(%s): %v", txID, err)
		}
		tr := LedgerTransition{
			Context:            ctx,
			PrevCommitmentHash: prev.CommitmentHash,
			NextCommitmentHash: next.CommitmentHash,
			TxID:               txID,
			TxKind:             "transfer",
			LedgerSeq:          next.LedgerSeq,
			PayerAccountID:     payer,
			PayeeAccountID:     payee,
			Amount:             amt,
			EntriesDigest:      dig,
			AuditSeq:           next.AuditSeq,
			AuditHash:          next.AuditHash,
		}
		tr.TransitionHash = ComputeTransitionHash(tr)
		return tr
	}

	transitions := []LedgerTransition{
		makeTr(commits[0], commits[1], "tx-1", "acct-sys", "acct-alice", 500, e1d, e1c),
		makeTr(commits[1], commits[2], "tx-2", "acct-alice", "acct-bob", 200, e2d, e2c),
		makeTr(commits[2], commits[3], "tx-3", "acct-bob", "acct-alice", 50, e3d, e3c),
	}

	return commits, proofs, transitions, allEntries
}

func TestVerifyStateCommitmentHistoryPositiveAndAdversarial(t *testing.T) {
	commits, proofs, transitions, allEntries := buildEvolutionFixture(t)

	// 1. Full history without transitions (consistency proofs only).
	if err := VerifyStateCommitmentHistory(commits, proofs, nil); err != nil {
		t.Fatalf("history without transitions failed: %v", err)
	}

	// 2. Full history with transitions linking S0 -> S1 -> S2 -> S3.
	if err := VerifyStateCommitmentHistory(commits, proofs, transitions); err != nil {
		t.Fatalf("history with transitions failed: %v", err)
	}

	// 3. Sparse snapshots [S0, S2, S3] with full transitions [tr1, tr2, tr3] and matching consistency proofs.
	pr0to2, err := ComputeConsistencyProof(sortedEntryLeaves(allEntries[2]), 0)
	if err != nil {
		t.Fatal(err)
	}
	pr2to3, err := ComputeConsistencyProof(sortedEntryLeaves(allEntries[3]), 4)
	if err != nil {
		t.Fatal(err)
	}
	if err := VerifyStateCommitmentHistory(
		[]StateCommitment{commits[0], commits[2], commits[3]},
		[]ConsistencyProof{*pr0to2, *pr2to3},
		transitions,
	); err != nil {
		t.Fatalf("sparse history with full transitions failed: %v", err)
	}

	// 4. Non-genesis sub-history [S1, S2, S3] with subchain [tr2, tr3].
	if err := VerifyStateCommitmentHistory(commits[1:], proofs[1:], transitions[1:]); err != nil {
		t.Fatalf("sub-history S1..S3 failed: %v", err)
	}

	// 5. Single-snapshot history [S0] with 0 proofs and 0 transitions passes.
	if err := VerifyStateCommitmentHistory(commits[:1], nil, nil); err != nil {
		t.Fatalf("single-snapshot history failed: %v", err)
	}

	// --- Adversarial & Error Cases ---

	// Empty snapshots rejected.
	if err := VerifyStateCommitmentHistory(nil, nil, nil); !errors.Is(err, ErrInvalidCommitmentHistory) {
		t.Fatalf("empty snapshots err = %v, want ErrInvalidCommitmentHistory", err)
	}

	// Wrong proof count rejected.
	if err := VerifyStateCommitmentHistory(commits, proofs[:1], nil); !errors.Is(err, ErrInvalidMerkleProof) {
		t.Fatalf("wrong proof count err = %v, want ErrInvalidMerkleProof", err)
	}

	// Tampered snapshot CommitmentHash rejected.
	badSnap := slices.Clone(commits)
	badSnap[1].CommitmentHash = strings.Repeat("f", 64)
	if err := VerifyStateCommitmentHistory(badSnap, proofs, nil); !errors.Is(err, ErrCommitmentMismatch) {
		t.Fatalf("tampered commitment hash err = %v, want ErrCommitmentMismatch", err)
	}

	// DomainContext drift: ProtocolVersion, InstanceID, NetworkID.
	recomputeCommit := func(c StateCommitment) StateCommitment {
		c.CommitmentHash = ComputeCommitmentHash(c)
		return c
	}
	badProto := slices.Clone(commits)
	badProto[2].ProtocolVersion = "2.0.0"
	badProto[2] = recomputeCommit(badProto[2])
	if err := VerifyStateCommitmentHistory(badProto, proofs, nil); !errors.Is(err, ErrProtocolVersionMismatch) {
		t.Fatalf("protocol mismatch err = %v, want ErrProtocolVersionMismatch", err)
	}

	badInst := slices.Clone(commits)
	badInst[2].InstanceID = "inst-other.example.test"
	badInst[2] = recomputeCommit(badInst[2])
	if err := VerifyStateCommitmentHistory(badInst, proofs, nil); !errors.Is(err, ErrCrossInstanceReplay) {
		t.Fatalf("instance mismatch err = %v, want ErrCrossInstanceReplay", err)
	}

	badNet := slices.Clone(commits)
	badNet[2].NetworkID = "net-other"
	badNet[2] = recomputeCommit(badNet[2])
	if err := VerifyStateCommitmentHistory(badNet, proofs, nil); !errors.Is(err, ErrCrossNetworkReplay) {
		t.Fatalf("network mismatch err = %v, want ErrCrossNetworkReplay", err)
	}

	// LedgerSeq rollback (S2 -> S1).
	if err := VerifyStateCommitmentHistory(
		[]StateCommitment{commits[2], commits[1]},
		[]ConsistencyProof{proofs[1]},
		nil,
	); !errors.Is(err, ErrLedgerSeqRollback) {
		t.Fatalf("ledger rollback err = %v, want ErrLedgerSeqRollback", err)
	}

	// AuditSeq rollback (with advancing LedgerSeq).
	auditRB0 := commits[1]
	auditRB1 := commits[2]
	auditRB1.AuditSeq = 0
	auditRB1.AuditHash = ""
	auditRB1 = recomputeCommit(auditRB1)
	if err := VerifyStateCommitmentHistory([]StateCommitment{auditRB0, auditRB1}, []ConsistencyProof{proofs[1]}, nil); !errors.Is(err, ErrAuditSeqRollback) {
		t.Fatalf("audit rollback err = %v, want ErrAuditSeqRollback", err)
	}

	// EntryCount rollback (same LedgerSeq but smaller EntryCount).
	entryRB1 := commits[2]
	entryRB1.EntryCount = commits[1].EntryCount - 1
	entryRB1 = recomputeCommit(entryRB1)
	if err := VerifyStateCommitmentHistory([]StateCommitment{commits[1], entryRB1}, []ConsistencyProof{proofs[1]}, nil); !errors.Is(err, ErrEntryCountRollback) {
		t.Fatalf("entry_count rollback err = %v, want ErrEntryCountRollback", err)
	}

	// EntryCount == 0 with non-empty EntriesRoot rejected.
	badEmptyRoot := commits[0]
	badEmptyRoot.EntriesRoot = commits[1].EntriesRoot
	badEmptyRoot = recomputeCommit(badEmptyRoot)
	if err := VerifyStateCommitmentHistory([]StateCommitment{badEmptyRoot}, nil, nil); !errors.Is(err, ErrCommitmentMismatch) {
		t.Fatalf("non-empty root at entry_count 0 err = %v, want ErrCommitmentMismatch", err)
	}

	// Equivocation at equal AuditSeq.
	eqAudit := commits[2]
	eqAudit.AuditSeq = commits[1].AuditSeq
	eqAudit.AuditHash = testAuditHash("forked-a1")
	eqAudit = recomputeCommit(eqAudit)
	if err := VerifyStateCommitmentHistory([]StateCommitment{commits[1], eqAudit}, []ConsistencyProof{proofs[1]}, nil); !errors.Is(err, ErrAuditHashEquivocation) {
		t.Fatalf("audit equivocation err = %v, want ErrAuditHashEquivocation", err)
	}

	// Equivocation at equal LedgerSeq (different EntriesRoot) and equal (LedgerSeq, AuditSeq) (different AccountsRoot).
	eqLedger := commits[1]
	eqLedger.EntriesRoot = commits[2].EntriesRoot
	eqLedger = recomputeCommit(eqLedger)
	if err := VerifyStateCommitmentHistory([]StateCommitment{commits[1], eqLedger}, []ConsistencyProof{{}}, nil); !errors.Is(err, ErrCommitmentEquivocation) {
		t.Fatalf("ledger equivocation err = %v, want ErrCommitmentEquivocation", err)
	}
	eqAccounts := commits[1]
	eqAccounts.AccountsRoot = commits[2].AccountsRoot
	eqAccounts = recomputeCommit(eqAccounts)
	if err := VerifyStateCommitmentHistory([]StateCommitment{commits[1], eqAccounts}, []ConsistencyProof{{}}, nil); !errors.Is(err, ErrCommitmentEquivocation) {
		t.Fatalf("accounts equivocation err = %v, want ErrCommitmentEquivocation", err)
	}

	// Historical prefix rewrite: S2' rewrites entry 1 while keeping S1's root -> consistency proof fails!
	tamperedProofs := slices.Clone(proofs)
	tamperedProofs[1].ProofPath = slices.Clone(proofs[1].ProofPath)
	tamperedProofs[1].ProofPath[0][0] ^= 0x01
	if err := VerifyStateCommitmentHistory(commits, tamperedProofs, nil); !errors.Is(err, ErrMerkleProofFailed) {
		t.Fatalf("corrupted consistency proof err = %v, want ErrMerkleProofFailed", err)
	}

	// Transition chain failures: truncated transitions, trailing transition on single snapshot, broken intermediate link.
	if err := VerifyStateCommitmentHistory(commits, proofs, transitions[:2]); !errors.Is(err, ErrTransitionChainBroken) {
		t.Fatalf("truncated transitions err = %v, want ErrTransitionChainBroken", err)
	}
	if err := VerifyStateCommitmentHistory(commits[:1], nil, transitions[:1]); !errors.Is(err, ErrTransitionChainBroken) {
		t.Fatalf("extraneous transition on single snapshot err = %v, want ErrTransitionChainBroken", err)
	}

	// Tampered transition hash rejected.
	badTrs := slices.Clone(transitions)
	badTrs[1].Amount = 999
	if err := VerifyStateCommitmentHistory(commits, proofs, badTrs); !errors.Is(err, ErrTransitionHashMismatch) {
		t.Fatalf("tampered transition err = %v, want ErrTransitionHashMismatch", err)
	}

	// Sub-history negative paths (domain mismatch, invalid tx, duplicate tx, seq gap, audit rollback, audit equivocation).
	badSubTrs := slices.Clone(transitions[1:])
	badSubTrs[0].PrevCommitmentHash = strings.Repeat("a", 64)
	badSubTrs[0].TransitionHash = ComputeTransitionHash(badSubTrs[0])
	if err := VerifyStateCommitmentHistory(commits[1:], proofs[1:], badSubTrs); !errors.Is(err, ErrTransitionChainBroken) {
		t.Fatalf("broken subchain prev hash err = %v, want ErrTransitionChainBroken", err)
	}

	subProto := slices.Clone(transitions[1:])
	subProto[0].Context.ProtocolVersion = "2.0.0"
	if err := VerifyStateCommitmentHistory(commits[1:], proofs[1:], subProto); !errors.Is(err, ErrProtocolVersionMismatch) {
		t.Fatalf("subchain protocol mismatch err = %v, want ErrProtocolVersionMismatch", err)
	}
	subInst := slices.Clone(transitions[1:])
	subInst[0].Context.InstanceID = "other.example.test"
	if err := VerifyStateCommitmentHistory(commits[1:], proofs[1:], subInst); !errors.Is(err, ErrCrossInstanceReplay) {
		t.Fatalf("subchain instance mismatch err = %v, want ErrCrossInstanceReplay", err)
	}
	subNet := slices.Clone(transitions[1:])
	subNet[0].Context.NetworkID = "net-other"
	if err := VerifyStateCommitmentHistory(commits[1:], proofs[1:], subNet); !errors.Is(err, ErrCrossNetworkReplay) {
		t.Fatalf("subchain network mismatch err = %v, want ErrCrossNetworkReplay", err)
	}
	subBadTx := slices.Clone(transitions[1:])
	subBadTx[0].Amount = 0
	if err := VerifyStateCommitmentHistory(commits[1:], proofs[1:], subBadTx); !errors.Is(err, ErrTransitionInvalid) {
		t.Fatalf("subchain invalid tx err = %v, want ErrTransitionInvalid", err)
	}
	subDupTx := slices.Clone(transitions[1:])
	subDupTx[1].TxID = subDupTx[0].TxID
	subDupTx[1].TransitionHash = ComputeTransitionHash(subDupTx[1])
	if err := VerifyStateCommitmentHistory(commits[1:], proofs[1:], subDupTx); !errors.Is(err, ErrDuplicateTransition) {
		t.Fatalf("subchain duplicate tx err = %v, want ErrDuplicateTransition", err)
	}
	subGap := slices.Clone(transitions[1:])
	subGap[0].LedgerSeq = 9
	subGap[0].TransitionHash = ComputeTransitionHash(subGap[0])
	if err := VerifyStateCommitmentHistory(commits[1:], proofs[1:], subGap); !errors.Is(err, ErrSequenceViolation) {
		t.Fatalf("subchain ledger seq gap err = %v, want ErrSequenceViolation", err)
	}
	subAuditRB := slices.Clone(transitions[1:])
	subAuditRB[0].AuditSeq = 0
	subAuditRB[0].AuditHash = ""
	subAuditRB[0].TransitionHash = ComputeTransitionHash(subAuditRB[0])
	if err := VerifyStateCommitmentHistory(commits[1:], proofs[1:], subAuditRB); !errors.Is(err, ErrSequenceViolation) {
		t.Fatalf("subchain audit rollback err = %v, want ErrSequenceViolation", err)
	}
	subAuditEq := slices.Clone(transitions[1:])
	subAuditEq[0].AuditSeq = commits[1].AuditSeq
	subAuditEq[0].AuditHash = testAuditHash("forked-sub")
	subAuditEq[0].TransitionHash = ComputeTransitionHash(subAuditEq[0])
	if err := VerifyStateCommitmentHistory(commits[1:], proofs[1:], subAuditEq); !errors.Is(err, ErrAuditHashEquivocation) {
		t.Fatalf("subchain audit equivocation err = %v, want ErrAuditHashEquivocation", err)
	}
}
