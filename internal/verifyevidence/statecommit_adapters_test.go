package verifyevidence

import (
	"crypto/sha256"
	"encoding/hex"
	"strings"
	"testing"

	"github.com/djshellshoxxx/circula/internal/disclosure"
	"github.com/djshellshoxxx/circula/internal/statecommit"
)

func testSeed(tag byte) [32]byte {
	var s [32]byte
	for i := range s {
		s[i] = tag
	}
	return s
}

func makeTestStateSnapshot(netID string, ledgerSeq int64, auditSeq int64) statecommit.LedgerSnapshotInput {
	audit := make([]statecommit.AuditAnchorPoint, 0, auditSeq)
	for i := int64(1); i <= auditSeq; i++ {
		h := sha256.Sum256([]byte{byte(i), byte(ledgerSeq), 0x55})
		audit = append(audit, statecommit.AuditAnchorPoint{
			Seq:  i,
			Hash: hex.EncodeToString(h[:]),
		})
	}
	return statecommit.LedgerSnapshotInput{
		Context: statecommit.DomainContext{
			ProtocolVersion: statecommit.ProtocolVersionV1,
			InstanceID:      "inst-test-01",
			NetworkID:       netID,
		},
		LedgerSeq: ledgerSeq,
		Accounts: []statecommit.AccountState{
			{AccountID: "acct-sys", IsSystem: true, Balance: 0},
			{AccountID: "acct-a", IsSystem: false, Balance: -100 * ledgerSeq},
			{AccountID: "acct-b", IsSystem: false, Balance: 100 * ledgerSeq},
		},
		Entries: func() []statecommit.EntryRecord {
			out := make([]statecommit.EntryRecord, 0, ledgerSeq*2)
			for seq := int64(1); seq <= ledgerSeq; seq++ {
				out = append(out,
					statecommit.EntryRecord{EntryID: "e-d-" + string(rune('0'+seq)), TxID: "tx-" + string(rune('0'+seq)), AccountID: "acct-a", LedgerSeq: seq, Amount: -100, PostedAtMs: 1765886400000 + seq*1000},
					statecommit.EntryRecord{EntryID: "e-c-" + string(rune('0'+seq)), TxID: "tx-" + string(rune('0'+seq)), AccountID: "acct-b", LedgerSeq: seq, Amount: 100, PostedAtMs: 1765886400000 + seq*1000},
				)
			}
			return out
		}(),
		Audit: audit,
	}
}

func TestSingleKeyAndQuorumCheckpointAdapters(t *testing.T) {
	s1, err := statecommit.NewEd25519CheckpointSignerFromSeedWithID(testSeed(0x11), "witness-1")
	if err != nil {
		t.Fatal(err)
	}
	defer s1.Close()
	s2, err := statecommit.NewEd25519CheckpointSignerFromSeedWithID(testSeed(0x22), "witness-2")
	if err != nil {
		t.Fatal(err)
	}
	defer s2.Close()
	s3, err := statecommit.NewEd25519CheckpointSignerFromSeedWithID(testSeed(0x33), "witness-3")
	if err != nil {
		t.Fatal(err)
	}
	defer s3.Close()

	// Single-key adapter.
	singleV, err := NewSingleKeyCheckpointVerifier(s1.SignerID(), s1.PublicKey().Hex())
	if err != nil {
		t.Fatalf("NewSingleKeyCheckpointVerifier: %v", err)
	}
	p1 := statecommit.CheckpointPayload{
		NetworkID:   "net-adapter",
		AuditSeq:    1,
		AuditHash:   strings.Repeat("a", 64),
		LedgerSeq:   1,
		BackupSeq:   1,
		CreatedAtMs: 1765886400000,
	}
	signed1, err := s1.SignCheckpoint(p1)
	if err != nil {
		t.Fatal(err)
	}
	obs1 := CheckpointObservation{
		Source: "witness-1",
		Payload: CheckpointPayload{
			NetworkID:   p1.NetworkID,
			AuditSeq:    p1.AuditSeq,
			AuditHash:   p1.AuditHash,
			LedgerSeq:   p1.LedgerSeq,
			BackupSeq:   p1.BackupSeq,
			CreatedAtMs: p1.CreatedAtMs,
		},
		SignerID:     signed1.SignerID,
		SignatureHex: signed1.SignatureHex,
	}
	res := DetectInconsistentHistories([]CheckpointObservation{obs1}, singleV)
	if !res.OK || res.GuaranteeLevel != GuaranteeExternallyCheckpointed || len(res.TrustAssumptions) == 0 {
		t.Fatalf("single-key verified history unexpected result: %+v", res)
	}

	// Tampered signature rejected fail-closed.
	badObs := obs1
	badObs.SignatureHex = strings.Repeat("0", 128)
	badRes := DetectInconsistentHistories([]CheckpointObservation{badObs}, singleV)
	if badRes.OK || badRes.FailureSummary[ErrCheckpointSignatureInvalid] == 0 || len(badRes.TrustAssumptions) == 0 {
		t.Fatalf("expected signature failure, got %+v", badRes)
	}

	// 2-of-3 quorum adapter.
	quorumV, err := NewQuorumCheckpointVerifier(2, map[string]string{
		s1.SignerID(): s1.PublicKey().Hex(),
		s2.SignerID(): s2.PublicKey().Hex(),
		s3.SignerID(): s3.PublicKey().Hex(),
	})
	if err != nil {
		t.Fatalf("NewQuorumCheckpointVerifier: %v", err)
	}
	signed2, err := s2.SignCheckpoint(p1)
	if err != nil {
		t.Fatal(err)
	}
	qObs := CheckpointObservation{
		Source:  "quorum-1",
		Payload: obs1.Payload,
		Attestations: []CheckpointAttestation{
			{SignerID: signed1.SignerID, SignatureHex: signed1.SignatureHex},
			{SignerID: signed2.SignerID, SignatureHex: signed2.SignatureHex},
		},
	}
	qRes := DetectInconsistentHistories([]CheckpointObservation{qObs}, quorumV)
	if !qRes.OK || qRes.GuaranteeLevel != GuaranteeQuorumAttested || len(qRes.TrustAssumptions) == 0 {
		t.Fatalf("quorum verified history unexpected result: %+v", qRes)
	}

	// Insufficient quorum (1 of 2) fails closed.
	shortObs := qObs
	shortObs.Attestations = shortObs.Attestations[:1]
	shortRes := DetectInconsistentHistories([]CheckpointObservation{shortObs}, quorumV)
	if shortRes.OK || shortRes.FailureSummary[ErrCheckpointSignatureInvalid] == 0 {
		t.Fatalf("short quorum should fail, got %+v", shortRes)
	}

	// Reject weak torsion key in constructors.
	weakKeyHex := "01" + strings.Repeat("00", 31)
	if _, err := NewSingleKeyCheckpointVerifier("weak", weakKeyHex); err == nil {
		t.Fatal("expected torsion public key to be rejected")
	}
}

func TestVerifyStateCheckpointsAndDisclosureHelpers(t *testing.T) {
	s1, _ := statecommit.NewEd25519CheckpointSignerFromSeedWithID(testSeed(0x41), "w-1")
	defer s1.Close()
	s2, _ := statecommit.NewEd25519CheckpointSignerFromSeedWithID(testSeed(0x42), "w-2")
	defer s2.Close()

	snap1 := makeTestStateSnapshot("net-sc", 1, 1)
	c1, err := statecommit.BuildStateCommitment(snap1)
	if err != nil {
		t.Fatal(err)
	}
	p1, err := statecommit.NewStateCheckpointPayload(c1, 1, 1765886401000)
	if err != nil {
		t.Fatal(err)
	}
	snap2 := makeTestStateSnapshot("net-sc", 2, 2)
	c2, err := statecommit.BuildStateCommitment(snap2)
	if err != nil {
		t.Fatal(err)
	}
	p2, err := statecommit.NewStateCheckpointPayload(c2, 2, 1765886402000)
	if err != nil {
		t.Fatal(err)
	}

	sc1, _ := s1.SignStateCheckpoint(p1)
	sc2, _ := s1.SignStateCheckpoint(p2)

	res := VerifySignedStateCheckpoints([]statecommit.SignedStateCheckpoint{sc1, sc2}, s1.Verifier(), &snap2)
	if !res.OK || res.GuaranteeLevel != GuaranteeExternallyCheckpointed {
		t.Fatalf("signed state checkpoints progression failed: %+v", res)
	}

	// Rollback (sc2 -> sc1) fails with E_ROLLBACK_DETECTED.
	rbRes := VerifySignedStateCheckpoints([]statecommit.SignedStateCheckpoint{sc2, sc1}, s1.Verifier(), nil)
	if rbRes.OK || rbRes.FailureSummary[ErrRollbackDetected] == 0 {
		t.Fatalf("expected rollback failure, got %+v", rbRes)
	}

	// 2-of-2 quorum state checkpoints.
	qv, err := statecommit.NewEd25519QuorumVerifier([]statecommit.QuorumSigner{
		{SignerID: s1.SignerID(), PublicKey: s1.PublicKey()},
		{SignerID: s2.SignerID(), PublicKey: s2.PublicKey()},
	}, 2)
	if err != nil {
		t.Fatal(err)
	}
	qc1 := statecommit.NewQuorumStateCheckpoint(p1)
	_ = qc1.PushSigned(sc1)
	s2c1, _ := s2.SignStateCheckpoint(p1)
	_ = qc1.PushSigned(s2c1)

	qc2 := statecommit.NewQuorumStateCheckpoint(p2)
	_ = qc2.PushSigned(sc2)
	s2c2, _ := s2.SignStateCheckpoint(p2)
	_ = qc2.PushSigned(s2c2)

	qRes := VerifyQuorumStateCheckpoints([]statecommit.QuorumStateCheckpoint{qc1, qc2}, qv, 2, &snap2)
	if !qRes.OK || qRes.GuaranteeLevel != GuaranteeQuorumAttested {
		t.Fatalf("quorum state checkpoints failed: %+v", qRes)
	}

	// VerifyStatecommitInclusionVerifier adapter.
	leaf0 := HashMerkleLeaf("circula.entry.v1", []byte("row-0"))
	leaf1 := HashMerkleLeaf("circula.entry.v1", []byte("row-1"))
	root, path, err := BuildMerkleInclusionProof([][32]byte{leaf0, leaf1}, 1)
	if err != nil {
		t.Fatal(err)
	}
	selRes := VerifySelectiveInclusion(SelectiveInclusionBundle{
		Scope:            "net-sc",
		CommittedRoot:    hex.EncodeToString(root[:]),
		LeafIndex:        1,
		TreeSize:         2,
		LeafDomain:       "circula.entry.v1",
		DisclosedPayload: []byte("row-1"),
		AuditPath:        path,
	}, NewStatecommitInclusionVerifier())
	if !selRes.OK {
		t.Fatalf("statecommit inclusion verifier failed: %+v", selRes)
	}

	// VerifyDisclosureBundle helper.
	seed := testSeed(0x55)
	bs, err := disclosure.NewBundleSigner("issuer-1", seed[:])
	if err != nil {
		t.Fatal(err)
	}
	defer bs.Close()
	salt := testSeed(0x66)
	netCommit, err := disclosure.BlindedScopeID("net-sc", salt[:])
	if err != nil {
		t.Fatal(err)
	}
	tree, err := disclosure.BuildFieldTree([]disclosure.FieldInput{
		{Name: "balance", Value: "-100", Salt: salt[:]},
		{Name: "ledger_seq", Value: "1", Salt: salt[:]},
	})
	if err != nil {
		t.Fatal(err)
	}
	disclosed, err := tree.SelectDisclosedFields(disclosure.PurposeBalanceAttestation, []string{"balance"})
	if err != nil {
		t.Fatal(err)
	}
	signedBundle, err := bs.SignBundle(&disclosure.DisclosureBundle{
		SchemaVersion:       disclosure.ProtocolVersionV1,
		ProtocolVersion:     disclosure.ProtocolVersionV1,
		NetworkCommitmentID: netCommit,
		Purpose:             disclosure.PurposeBalanceAttestation,
		Audience:            "verifier.example.test",
		IssuedAtMs:          1765886400000,
		ExpiresAtMs:         1765890000000,
		Nonce:               "nonce-adapter-test-0001",
		PublicContext: disclosure.PublicVerificationContext{
			ProtocolVersion:      disclosure.ProtocolVersionV1,
			NetworkCommitmentID:  netCommit,
			LedgerSeq:            1,
			AuditSeq:             1,
			AuditHash:            c1.AuditHash,
			StateRoot:            c1.CommitmentHash,
			ConservationVerified: true,
		},
		FieldsRoot:      tree.Root(),
		DisclosedFields: disclosed,
	})
	if err != nil {
		t.Fatal(err)
	}
	dOpts := disclosure.VerifyBundleOptions{
		ExpectedAudience:            "verifier.example.test",
		ExpectedNetworkCommitmentID: netCommit,
		ExpectedIssuerID:            "issuer-1",
		NowMs:                       1765887000000,
		PublicKey:                   bs.PublicKey(),
	}
	dRes := VerifyDisclosureBundle(signedBundle, dOpts)
	if !dRes.OK || dRes.GuaranteeLevel != GuaranteeExternallyCheckpointed {
		t.Fatalf("VerifyDisclosureBundle ok failed: %+v", dRes)
	}
	dOpts.ExpectedAudience = "wrong.example.test"
	dFail := VerifyDisclosureBundle(signedBundle, dOpts)
	if dFail.OK || dFail.FailureSummary[ErrDisclosureInvalid] == 0 {
		t.Fatalf("expected E_DISCLOSURE_INVALID on audience mismatch, got %+v", dFail)
	}
}
