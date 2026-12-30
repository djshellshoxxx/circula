package statecommit

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"math/rand/v2"
	"slices"
	"strings"
	"testing"
)

func testAuditHash(tag string) string {
	sum := sha256.Sum256([]byte("audit:" + tag))
	return hex.EncodeToString(sum[:])
}

func testContext() DomainContext {
	return DomainContext{
		ProtocolVersion: ProtocolVersionV1,
		InstanceID:      "inst-alpha.example.test",
		NetworkID:       "net-alpha",
	}
}

func makeValidSnapshot() LedgerSnapshotInput {
	return LedgerSnapshotInput{
		Context:   testContext(),
		LedgerSeq: 2,
		Accounts: []AccountState{
			{AccountID: "acct-sys", IsSystem: true, Balance: -500},
			{AccountID: "acct-alice", IsSystem: false, Balance: 300},
			{AccountID: "acct-bob", IsSystem: false, Balance: 200},
		},
		Entries: []EntryRecord{
			{EntryID: "ent-1d", TxID: "tx-1", AccountID: "acct-sys", LedgerSeq: 1, Amount: -500, PostedAtMs: 1700000001000},
			{EntryID: "ent-1c", TxID: "tx-1", AccountID: "acct-alice", LedgerSeq: 1, Amount: 500, PostedAtMs: 1700000001000},
			{EntryID: "ent-2d", TxID: "tx-2", AccountID: "acct-alice", LedgerSeq: 2, Amount: -200, PostedAtMs: 1700000002000},
			{EntryID: "ent-2c", TxID: "tx-2", AccountID: "acct-bob", LedgerSeq: 2, Amount: 200, PostedAtMs: 1700000002000},
		},
		Audit: []AuditAnchorPoint{
			{Seq: 1, Hash: testAuditHash("1")},
			{Seq: 2, Hash: testAuditHash("2")},
			{Seq: 3, Hash: testAuditHash("3")},
		},
	}
}

func TestCanonicalFramingNoBoundaryCollision(t *testing.T) {
	b1 := AppendString(AppendString(nil, "ab"), "c")
	b2 := AppendString(AppendString(nil, "a"), "bc")
	if bytes.Equal(b1, b2) {
		t.Fatalf("length-prefixed strings collided across boundary")
	}

	bBytes1 := AppendBytes(AppendBytes(nil, []byte{0x01, 0x02}), []byte{0x03})
	bBytes2 := AppendBytes(AppendBytes(nil, []byte{0x01}), []byte{0x02, 0x03})
	if bytes.Equal(bBytes1, bBytes2) {
		t.Fatalf("length-prefixed bytes collided across boundary")
	}

	neg := AppendInt64(nil, -8)
	wantNeg := []byte{0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0xf8}
	if !bytes.Equal(neg, wantNeg) {
		t.Fatalf("AppendInt64(-8) = %x, want %x", neg, wantNeg)
	}

	u := AppendUint64(nil, 0x0102030405060708)
	wantU := []byte{0x01, 0x02, 0x03, 0x04, 0x05, 0x06, 0x07, 0x08}
	if !bytes.Equal(u, wantU) {
		t.Fatalf("AppendUint64 = %x, want %x", u, wantU)
	}

	bf := AppendBool(nil, false)
	bt := AppendBool(nil, true)
	if !bytes.Equal(bf, []byte{0x00}) || !bytes.Equal(bt, []byte{0x01}) {
		t.Fatalf("AppendBool produced false=%x true=%x", bf, bt)
	}
}

func TestBuildAndVerifyStateCommitmentCanonicalizationAndGenesis(t *testing.T) {
	// Empty genesis snapshot is valid.
	genesis := LedgerSnapshotInput{
		Context:   testContext(),
		LedgerSeq: 0,
	}
	genCommit, err := BuildStateCommitment(genesis)
	if err != nil {
		t.Fatalf("genesis BuildStateCommitment: %v", err)
	}
	emptyRoot := EmptyMerkleRoot()
	emptyHex := hex.EncodeToString(emptyRoot[:])
	if genCommit.AccountsRoot != emptyHex || genCommit.EntriesRoot != emptyHex || genCommit.AuditRoot != emptyHex {
		t.Fatalf("expected empty Merkle roots on genesis snapshot")
	}
	if genCommit.AuditSeq != 0 || genCommit.AuditHash != "" {
		t.Fatalf("expected audit_seq=0 and empty audit_hash on genesis")
	}
	if err := VerifyStateCommitment(genesis, genCommit); err != nil {
		t.Fatalf("VerifyStateCommitment(genesis): %v", err)
	}

	// Non-empty snapshot canonicalizes account & entry ordering without mutating caller slices.
	snap1 := makeValidSnapshot()
	c1, err := BuildStateCommitment(snap1)
	if err != nil {
		t.Fatalf("BuildStateCommitment(snap1): %v", err)
	}
	if err := VerifyStateCommitment(snap1, c1); err != nil {
		t.Fatalf("VerifyStateCommitment(snap1): %v", err)
	}

	snapPermuted := makeValidSnapshot()
	slices.Reverse(snapPermuted.Accounts)
	slices.Reverse(snapPermuted.Entries)
	origFirstAcct := snapPermuted.Accounts[0].AccountID
	origFirstEntry := snapPermuted.Entries[0].EntryID

	c2, err := BuildStateCommitment(snapPermuted)
	if err != nil {
		t.Fatalf("BuildStateCommitment(permuted): %v", err)
	}
	if *c1 != *c2 {
		t.Fatalf("canonical commitment differed under input slice permutation:\n  c1=%+v\n  c2=%+v", c1, c2)
	}
	if snapPermuted.Accounts[0].AccountID != origFirstAcct || snapPermuted.Entries[0].EntryID != origFirstEntry {
		t.Fatalf("BuildStateCommitment mutated caller slices")
	}
}

func TestBuildStateCommitmentExactBigIntLargeBalances(t *testing.T) {
	// Sum of positive balances exceeds math.MaxInt64 (3 * MaxBalance > 2^63 - 1)
	// while every individual account stays within ±MaxBalance. Proves exact
	// big.Int accounting with zero int64 overflow!
	halfMax := MaxBalance / 2
	snap := LedgerSnapshotInput{
		Context:   testContext(),
		LedgerSeq: 4,
		Accounts: []AccountState{
			{AccountID: "acct-sys", IsSystem: true, Balance: -MaxBalance},
			{AccountID: "acct-neg", IsSystem: false, Balance: -MaxBalance},
			{AccountID: "acct-pos-1", IsSystem: false, Balance: MaxBalance},
			{AccountID: "acct-pos-2", IsSystem: false, Balance: MaxBalance},
		},
		Entries: []EntryRecord{
			{EntryID: "e1a", TxID: "t1", AccountID: "acct-sys", LedgerSeq: 1, Amount: -halfMax, PostedAtMs: 1},
			{EntryID: "e1b", TxID: "t1", AccountID: "acct-pos-1", LedgerSeq: 1, Amount: halfMax, PostedAtMs: 1},
			{EntryID: "e2a", TxID: "t2", AccountID: "acct-sys", LedgerSeq: 2, Amount: -halfMax, PostedAtMs: 2},
			{EntryID: "e2b", TxID: "t2", AccountID: "acct-pos-1", LedgerSeq: 2, Amount: halfMax, PostedAtMs: 2},
			{EntryID: "e3a", TxID: "t3", AccountID: "acct-neg", LedgerSeq: 3, Amount: -halfMax, PostedAtMs: 3},
			{EntryID: "e3b", TxID: "t3", AccountID: "acct-pos-2", LedgerSeq: 3, Amount: halfMax, PostedAtMs: 3},
			{EntryID: "e4a", TxID: "t4", AccountID: "acct-neg", LedgerSeq: 4, Amount: -halfMax, PostedAtMs: 4},
			{EntryID: "e4b", TxID: "t4", AccountID: "acct-pos-2", LedgerSeq: 4, Amount: halfMax, PostedAtMs: 4},
		},
	}
	c, err := BuildStateCommitment(snap)
	if err != nil {
		t.Fatalf("large-balance exact big.Int snapshot failed: %v", err)
	}
	if err := VerifyStateCommitment(snap, c); err != nil {
		t.Fatalf("VerifyStateCommitment(large-balance): %v", err)
	}
}

func TestStateCommitmentRejectsAllTamperAndInvariantViolations(t *testing.T) {
	base := makeValidSnapshot()
	validCommit, err := BuildStateCommitment(base)
	if err != nil {
		t.Fatalf("base commitment: %v", err)
	}

	t.Run("invalid_domain_context", func(t *testing.T) {
		s := makeValidSnapshot()
		s.Context.ProtocolVersion = ""
		if _, err := BuildStateCommitment(s); !errors.Is(err, ErrInvalidDomainContext) {
			t.Fatalf("empty protocol_version err = %v, want ErrInvalidDomainContext", err)
		}
		s2 := makeValidSnapshot()
		s2.Context.InstanceID = ""
		if _, err := BuildStateCommitment(s2); !errors.Is(err, ErrInvalidDomainContext) {
			t.Fatalf("empty instance_id err = %v, want ErrInvalidDomainContext", err)
		}
	})

	t.Run("negative_ledger_seq", func(t *testing.T) {
		s := makeValidSnapshot()
		s.LedgerSeq = -1
		if _, err := BuildStateCommitment(s); !errors.Is(err, ErrSequenceViolation) {
			t.Fatalf("negative ledger_seq err = %v, want ErrSequenceViolation", err)
		}
	})

	t.Run("duplicate_and_empty_account", func(t *testing.T) {
		s := makeValidSnapshot()
		s.Accounts = append(s.Accounts, AccountState{AccountID: "acct-alice", Balance: 0})
		if _, err := BuildStateCommitment(s); !errors.Is(err, ErrDuplicateAccount) {
			t.Fatalf("duplicate account err = %v, want ErrDuplicateAccount", err)
		}
		s2 := makeValidSnapshot()
		s2.Accounts[1].AccountID = ""
		if _, err := BuildStateCommitment(s2); !errors.Is(err, ErrInvalidAccount) {
			t.Fatalf("empty account err = %v, want ErrInvalidAccount", err)
		}
	})

	t.Run("missing_or_multiple_system_accounts", func(t *testing.T) {
		s := makeValidSnapshot()
		s.Accounts[0].IsSystem = false
		if _, err := BuildStateCommitment(s); !errors.Is(err, ErrInvalidSystemAccount) {
			t.Fatalf("missing system account err = %v, want ErrInvalidSystemAccount", err)
		}
		s2 := makeValidSnapshot()
		s2.Accounts[1].IsSystem = true
		if _, err := BuildStateCommitment(s2); !errors.Is(err, ErrInvalidSystemAccount) {
			t.Fatalf("multiple system accounts err = %v, want ErrInvalidSystemAccount", err)
		}
	})

	t.Run("balance_out_of_bounds", func(t *testing.T) {
		s := makeValidSnapshot()
		s.Accounts[1].Balance = MaxBalance + 1
		if _, err := BuildStateCommitment(s); !errors.Is(err, ErrBalanceOutOfBounds) {
			t.Fatalf("balance > MaxBalance err = %v, want ErrBalanceOutOfBounds", err)
		}
		s2 := makeValidSnapshot()
		s2.Accounts[0].Balance = -MaxBalance - 1
		if _, err := BuildStateCommitment(s2); !errors.Is(err, ErrBalanceOutOfBounds) {
			t.Fatalf("balance < -MaxBalance err = %v, want ErrBalanceOutOfBounds", err)
		}
	})

	t.Run("unauthorized_balance_adjustment_single_and_paired", func(t *testing.T) {
		// Single-account unauthorized credit.
		s1 := makeValidSnapshot()
		s1.Accounts[1].Balance += 1
		if err := VerifyStateCommitment(s1, validCommit); !errors.Is(err, ErrBalanceAdjustment) {
			t.Fatalf("single balance tamper err = %v, want ErrBalanceAdjustment", err)
		}
		// Zero-sum-preserving paired unauthorized adjustment (+50 / -50 without entries).
		s2 := makeValidSnapshot()
		s2.Accounts[1].Balance += 50
		s2.Accounts[2].Balance -= 50
		if err := VerifyStateCommitment(s2, validCommit); !errors.Is(err, ErrBalanceAdjustment) {
			t.Fatalf("paired balance tamper err = %v, want ErrBalanceAdjustment", err)
		}
	})

	t.Run("deleted_entry_and_deleted_tx", func(t *testing.T) {
		// Deleting one entry of a transaction leaves an unbalanced single-sided tx.
		s1 := makeValidSnapshot()
		s1.Entries = s1.Entries[:3]
		if err := VerifyStateCommitment(s1, validCommit); !errors.Is(err, ErrEntryTampered) {
			t.Fatalf("deleted single entry err = %v, want ErrEntryTampered", err)
		}

		// Deleting both entries of tx-1 while keeping LedgerSeq=2 leaves a sequence gap.
		s2 := makeValidSnapshot()
		s2.Entries = s2.Entries[2:]
		s2.Accounts[0].Balance = 0
		s2.Accounts[1].Balance = -200
		if err := VerifyStateCommitment(s2, validCommit); !errors.Is(err, ErrSequenceViolation) {
			t.Fatalf("deleted tx leaving gap err = %v, want ErrSequenceViolation", err)
		}

		// Deleting tail tx-2 and decrementing LedgerSeq + rolling back balances
		// is still caught by VerifyStateCommitment against validCommit!
		s3 := makeValidSnapshot()
		s3.LedgerSeq = 1
		s3.Entries = s3.Entries[:2]
		s3.Accounts[1].Balance = 500
		s3.Accounts[2].Balance = 0
		if err := VerifyStateCommitment(s3, validCommit); !errors.Is(err, ErrCommitmentMismatch) {
			t.Fatalf("deleted tail tx err = %v, want ErrCommitmentMismatch", err)
		}
	})

	t.Run("reordered_entries_by_swapping_ledger_seq", func(t *testing.T) {
		s := makeValidSnapshot()
		// Swap LedgerSeq 1 <-> 2 between tx-1 and tx-2 while preserving balances.
		s.Entries[0].LedgerSeq, s.Entries[1].LedgerSeq = 2, 2
		s.Entries[2].LedgerSeq, s.Entries[3].LedgerSeq = 1, 1
		if err := VerifyStateCommitment(s, validCommit); !errors.Is(err, ErrCommitmentMismatch) {
			t.Fatalf("reordered entries err = %v, want ErrCommitmentMismatch", err)
		}
	})

	t.Run("duplicated_entry_and_duplicate_ledger_seq", func(t *testing.T) {
		s1 := makeValidSnapshot()
		s1.Entries = append(s1.Entries, s1.Entries[0])
		if _, err := BuildStateCommitment(s1); !errors.Is(err, ErrEntryTampered) {
			t.Fatalf("duplicate entry_id err = %v, want ErrEntryTampered", err)
		}

		// Two distinct TxIDs claiming the same LedgerSeq.
		s2 := makeValidSnapshot()
		s2.Entries[2].LedgerSeq = 1
		s2.Entries[3].LedgerSeq = 1
		if _, err := BuildStateCommitment(s2); !errors.Is(err, ErrSequenceViolation) {
			t.Fatalf("duplicate ledger_seq across txs err = %v, want ErrSequenceViolation", err)
		}
	})

	t.Run("substituted_entry_and_entry_invariants", func(t *testing.T) {
		// Substituted PostedAtMs preserves all accounting invariants but changes EntriesRoot.
		sSub := makeValidSnapshot()
		sSub.Entries[0].PostedAtMs += 1
		if err := VerifyStateCommitment(sSub, validCommit); !errors.Is(err, ErrCommitmentMismatch) {
			t.Fatalf("substituted entry timestamp err = %v, want ErrCommitmentMismatch", err)
		}

		// Zero amount entry.
		sZero := makeValidSnapshot()
		sZero.Entries[0].Amount = 0
		if _, err := BuildStateCommitment(sZero); !errors.Is(err, ErrEntryTampered) {
			t.Fatalf("zero amount entry err = %v, want ErrEntryTampered", err)
		}

		// Entry referencing unknown account.
		sUnknown := makeValidSnapshot()
		sUnknown.Entries[3].AccountID = "acct-ghost"
		if _, err := BuildStateCommitment(sUnknown); !errors.Is(err, ErrUnknownAccount) {
			t.Fatalf("unknown account entry err = %v, want ErrUnknownAccount", err)
		}

		// Entry LedgerSeq <= 0 or > snapshot.LedgerSeq.
		sSeq0 := makeValidSnapshot()
		sSeq0.Entries[0].LedgerSeq = 0
		if _, err := BuildStateCommitment(sSeq0); !errors.Is(err, ErrSequenceViolation) {
			t.Fatalf("entry seq 0 err = %v, want ErrSequenceViolation", err)
		}
		sSeqHigh := makeValidSnapshot()
		sSeqHigh.Entries[2].LedgerSeq = 3
		if _, err := BuildStateCommitment(sSeqHigh); !errors.Is(err, ErrSequenceViolation) {
			t.Fatalf("entry seq > head err = %v, want ErrSequenceViolation", err)
		}

		// Mismatched LedgerSeq within same TxID.
		sMismatch := makeValidSnapshot()
		sMismatch.Entries[1].LedgerSeq = 2
		if _, err := BuildStateCommitment(sMismatch); !errors.Is(err, ErrSequenceViolation) {
			t.Fatalf("mismatched tx ledger_seq err = %v, want ErrSequenceViolation", err)
		}

		// Self-loop tx (both entries on same account).
		sSelf := makeValidSnapshot()
		sSelf.Entries[3].AccountID = sSelf.Entries[2].AccountID
		if _, err := BuildStateCommitment(sSelf); !errors.Is(err, ErrEntryTampered) {
			t.Fatalf("self-loop tx err = %v, want ErrEntryTampered", err)
		}

		// Unbalanced tx (non-zero sum).
		sUnbal := makeValidSnapshot()
		sUnbal.Entries[3].Amount = 201
		if _, err := BuildStateCommitment(sUnbal); !errors.Is(err, ErrEntryTampered) {
			t.Fatalf("unbalanced tx err = %v, want ErrEntryTampered", err)
		}
	})

	t.Run("audit_ordering_duplicates_gaps_and_bad_hex", func(t *testing.T) {
		sUnordered := makeValidSnapshot()
		sUnordered.Audit[0], sUnordered.Audit[1] = sUnordered.Audit[1], sUnordered.Audit[0]
		if _, err := BuildStateCommitment(sUnordered); !errors.Is(err, ErrSequenceViolation) {
			t.Fatalf("unordered audit err = %v, want ErrSequenceViolation", err)
		}

		sDup := makeValidSnapshot()
		sDup.Audit[1].Seq = 1
		if _, err := BuildStateCommitment(sDup); !errors.Is(err, ErrSequenceViolation) {
			t.Fatalf("duplicate audit seq err = %v, want ErrSequenceViolation", err)
		}

		sGap := makeValidSnapshot()
		sGap.Audit[2].Seq = 4
		if _, err := BuildStateCommitment(sGap); !errors.Is(err, ErrSequenceViolation) {
			t.Fatalf("gapped audit seq err = %v, want ErrSequenceViolation", err)
		}

		sUpper := makeValidSnapshot()
		sUpper.Audit[0].Hash = strings.ToUpper(sUpper.Audit[0].Hash)
		if _, err := BuildStateCommitment(sUpper); !errors.Is(err, ErrInvalidAuditHash) {
			t.Fatalf("uppercase audit hash err = %v, want ErrInvalidAuditHash", err)
		}

		sShort := makeValidSnapshot()
		sShort.Audit[0].Hash = "abcd"
		if _, err := BuildStateCommitment(sShort); !errors.Is(err, ErrInvalidAuditHash) {
			t.Fatalf("short audit hash err = %v, want ErrInvalidAuditHash", err)
		}
	})

	t.Run("cross_network_instance_protocol_replay", func(t *testing.T) {
		sNet := makeValidSnapshot()
		sNet.Context.NetworkID = "net-beta"
		if err := VerifyStateCommitment(sNet, validCommit); !errors.Is(err, ErrCrossNetworkReplay) {
			t.Fatalf("cross-network replay err = %v, want ErrCrossNetworkReplay", err)
		}

		sInst := makeValidSnapshot()
		sInst.Context.InstanceID = "inst-beta.example.test"
		if err := VerifyStateCommitment(sInst, validCommit); !errors.Is(err, ErrCrossInstanceReplay) {
			t.Fatalf("cross-instance replay err = %v, want ErrCrossInstanceReplay", err)
		}

		sProto := makeValidSnapshot()
		sProto.Context.ProtocolVersion = "2.0.0"
		if err := VerifyStateCommitment(sProto, validCommit); !errors.Is(err, ErrProtocolVersionMismatch) {
			t.Fatalf("cross-protocol replay err = %v, want ErrProtocolVersionMismatch", err)
		}

		// Forged expected commitment with mismatched CommitmentHash.
		forged := *validCommit
		forged.AccountsRoot = testAuditHash("forged-root")
		if err := VerifyStateCommitment(base, &forged); !errors.Is(err, ErrCommitmentMismatch) {
			t.Fatalf("tampered expected commitment err = %v, want ErrCommitmentMismatch", err)
		}
		if err := VerifyStateCommitment(base, nil); !errors.Is(err, ErrCommitmentMismatch) {
			t.Fatalf("nil expected commitment err = %v, want ErrCommitmentMismatch", err)
		}
	})
}

func TestAppendOnlyEntriesAndAuditConsistencyAcrossSnapshots(t *testing.T) {
	ctx := testContext()
	snap1 := LedgerSnapshotInput{
		Context:   ctx,
		LedgerSeq: 1,
		Accounts: []AccountState{
			{AccountID: "acct-sys", IsSystem: true, Balance: -500},
			{AccountID: "acct-alice", IsSystem: false, Balance: 500},
			{AccountID: "acct-bob", IsSystem: false, Balance: 0},
		},
		Entries: []EntryRecord{
			{EntryID: "e-1a", TxID: "tx-1", AccountID: "acct-sys", LedgerSeq: 1, Amount: -500, PostedAtMs: 1000},
			{EntryID: "e-1b", TxID: "tx-1", AccountID: "acct-alice", LedgerSeq: 1, Amount: 500, PostedAtMs: 1000},
		},
		Audit: []AuditAnchorPoint{
			{Seq: 1, Hash: testAuditHash("a1")},
		},
	}
	snap2 := LedgerSnapshotInput{
		Context:   ctx,
		LedgerSeq: 2,
		Accounts: []AccountState{
			{AccountID: "acct-sys", IsSystem: true, Balance: -500},
			{AccountID: "acct-alice", IsSystem: false, Balance: 300},
			{AccountID: "acct-bob", IsSystem: false, Balance: 200},
		},
		Entries: append(slices.Clone(snap1.Entries),
			EntryRecord{EntryID: "e-2a", TxID: "tx-2", AccountID: "acct-alice", LedgerSeq: 2, Amount: -200, PostedAtMs: 2000},
			EntryRecord{EntryID: "e-2b", TxID: "tx-2", AccountID: "acct-bob", LedgerSeq: 2, Amount: 200, PostedAtMs: 2000},
		),
		Audit: append(slices.Clone(snap1.Audit),
			AuditAnchorPoint{Seq: 2, Hash: testAuditHash("a2")},
			AuditAnchorPoint{Seq: 3, Hash: testAuditHash("a3")},
		),
	}

	c1, err := BuildStateCommitment(snap1)
	if err != nil {
		t.Fatalf("c1: %v", err)
	}
	c2, err := BuildStateCommitment(snap2)
	if err != nil {
		t.Fatalf("c2: %v", err)
	}

	// EntriesRoot in snap2 is a strict RFC 6962 append-only extension of snap1's EntriesRoot.
	leaves2 := make([][32]byte, len(snap2.Entries))
	for i, e := range snap2.Entries {
		leaves2[i] = HashEntryLeaf(e)
	}
	cp, err := ComputeConsistencyProof(leaves2, len(snap1.Entries))
	if err != nil {
		t.Fatalf("ComputeConsistencyProof(entries): %v", err)
	}
	if hex.EncodeToString(cp.OldRoot[:]) != c1.EntriesRoot || hex.EncodeToString(cp.NewRoot[:]) != c2.EntriesRoot {
		t.Fatalf("entries consistency proof roots do not match StateCommitment roots")
	}
	if err := VerifyConsistencyProof(cp); err != nil {
		t.Fatalf("VerifyConsistencyProof(entries): %v", err)
	}

	// Inclusion proof for entry index 1 inside c2.EntriesRoot.
	ip, err := ComputeInclusionProof(leaves2, 1)
	if err != nil {
		t.Fatalf("ComputeInclusionProof: %v", err)
	}
	if err := VerifyInclusionProof(ip, cp.NewRoot); err != nil {
		t.Fatalf("VerifyInclusionProof: %v", err)
	}
}

func buildValidTransitionChain(t *testing.T) (string, DomainContext, []LedgerTransition) {
	t.Helper()
	ctx := testContext()
	accounts := []AccountState{
		{AccountID: "acct-sys", IsSystem: true, Balance: 0},
		{AccountID: "acct-alice", IsSystem: false, Balance: 0},
		{AccountID: "acct-bob", IsSystem: false, Balance: 0},
	}
	var entries []EntryRecord
	var audit []AuditAnchorPoint

	genCommit, err := BuildStateCommitment(LedgerSnapshotInput{
		Context:   ctx,
		LedgerSeq: 0,
		Accounts:  slices.Clone(accounts),
	})
	if err != nil {
		t.Fatalf("genesis commitment: %v", err)
	}

	steps := []struct {
		txID, kind, payer, payee string
		amount                   int64
		addAudit                 bool
	}{
		{"tx-1", "grant", "acct-sys", "acct-alice", 1000, true},
		{"tx-2", "trade", "acct-alice", "acct-bob", 250, true},
		{"tx-3", "trade", "acct-bob", "acct-alice", 100, false}, // audit stays at same seq+hash
		{"tx-4", "trade", "acct-alice", "acct-bob", 50, true},
	}

	prevCommit := genCommit
	transitions := make([]LedgerTransition, 0, len(steps))
	for i, st := range steps {
		seq := int64(i + 1)
		e1 := EntryRecord{EntryID: fmt.Sprintf("e-%d-d", seq), TxID: st.txID, AccountID: st.payer, LedgerSeq: seq, Amount: -st.amount, PostedAtMs: 1700000000000 + seq*1000}
		e2 := EntryRecord{EntryID: fmt.Sprintf("e-%d-c", seq), TxID: st.txID, AccountID: st.payee, LedgerSeq: seq, Amount: st.amount, PostedAtMs: 1700000000000 + seq*1000}
		entries = append(entries, e1, e2)
		for idx := range accounts {
			if accounts[idx].AccountID == st.payer {
				accounts[idx].Balance -= st.amount
			}
			if accounts[idx].AccountID == st.payee {
				accounts[idx].Balance += st.amount
			}
		}
		if st.addAudit {
			audit = append(audit, AuditAnchorPoint{
				Seq:  int64(len(audit) + 1),
				Hash: testAuditHash(fmt.Sprintf("step-%d", seq)),
			})
		}

		nextCommit, err := BuildStateCommitment(LedgerSnapshotInput{
			Context:   ctx,
			LedgerSeq: seq,
			Accounts:  slices.Clone(accounts),
			Entries:   slices.Clone(entries),
			Audit:     slices.Clone(audit),
		})
		if err != nil {
			t.Fatalf("step %d commitment: %v", seq, err)
		}
		entriesDigest, err := ComputeTransitionEntriesDigest(e1, e2)
		if err != nil {
			t.Fatalf("step %d entries digest: %v", seq, err)
		}
		// Order-independence of ComputeTransitionEntriesDigest.
		revDigest, err := ComputeTransitionEntriesDigest(e2, e1)
		if err != nil || revDigest != entriesDigest {
			t.Fatalf("entries digest not order-independent")
		}

		tr := LedgerTransition{
			Context:            ctx,
			PrevCommitmentHash: prevCommit.CommitmentHash,
			NextCommitmentHash: nextCommit.CommitmentHash,
			TxID:               st.txID,
			TxKind:             st.kind,
			LedgerSeq:          seq,
			PayerAccountID:     st.payer,
			PayeeAccountID:     st.payee,
			Amount:             st.amount,
			EntriesDigest:      entriesDigest,
			AuditSeq:           nextCommit.AuditSeq,
			AuditHash:          nextCommit.AuditHash,
		}
		tr.TransitionHash = ComputeTransitionHash(tr)
		transitions = append(transitions, tr)
		prevCommit = nextCommit
	}
	return genCommit.CommitmentHash, ctx, transitions
}

func TestVerifyTransitionChainValidAndAllTamperModes(t *testing.T) {
	genesisHash, ctx, chain := buildValidTransitionChain(t)

	// Empty chain from valid genesis succeeds.
	if err := VerifyTransitionChain(genesisHash, ctx, nil); err != nil {
		t.Fatalf("empty chain: %v", err)
	}
	// Full chain succeeds.
	if err := VerifyTransitionChain(genesisHash, ctx, chain); err != nil {
		t.Fatalf("valid transition chain: %v", err)
	}

	// 1. Deleted middle transition.
	deleted := append(slices.Clone(chain[:1]), chain[2:]...)
	if err := VerifyTransitionChain(genesisHash, ctx, deleted); !errors.Is(err, ErrTransitionChainBroken) {
		t.Fatalf("deleted transition err = %v, want ErrTransitionChainBroken", err)
	}

	// 2. Reordered transitions.
	reordered := slices.Clone(chain)
	reordered[0], reordered[1] = reordered[1], reordered[0]
	if err := VerifyTransitionChain(genesisHash, ctx, reordered); !errors.Is(err, ErrTransitionChainBroken) {
		t.Fatalf("reordered transitions err = %v, want ErrTransitionChainBroken", err)
	}

	// 3. Duplicated transition.
	duplicated := append([]LedgerTransition{chain[0]}, chain...)
	if err := VerifyTransitionChain(genesisHash, ctx, duplicated); !errors.Is(err, ErrDuplicateTransition) {
		t.Fatalf("duplicated transition err = %v, want ErrDuplicateTransition", err)
	}

	// 4. Substituted field (Amount) without recomputing TransitionHash.
	substituted := slices.Clone(chain)
	substituted[1].Amount += 1
	if err := VerifyTransitionChain(genesisHash, ctx, substituted); !errors.Is(err, ErrTransitionHashMismatch) {
		t.Fatalf("substituted field err = %v, want ErrTransitionHashMismatch", err)
	}

	// 5. Cross-network / cross-instance / cross-protocol replay.
	wrongNet := slices.Clone(chain)
	wrongNet[2].Context.NetworkID = "net-other"
	if err := VerifyTransitionChain(genesisHash, ctx, wrongNet); !errors.Is(err, ErrCrossNetworkReplay) {
		t.Fatalf("cross-network replay err = %v, want ErrCrossNetworkReplay", err)
	}
	wrongInst := slices.Clone(chain)
	wrongInst[2].Context.InstanceID = "inst-other.example.test"
	if err := VerifyTransitionChain(genesisHash, ctx, wrongInst); !errors.Is(err, ErrCrossInstanceReplay) {
		t.Fatalf("cross-instance replay err = %v, want ErrCrossInstanceReplay", err)
	}
	wrongProto := slices.Clone(chain)
	wrongProto[2].Context.ProtocolVersion = "2.0.0"
	if err := VerifyTransitionChain(genesisHash, ctx, wrongProto); !errors.Is(err, ErrProtocolVersionMismatch) {
		t.Fatalf("cross-protocol replay err = %v, want ErrProtocolVersionMismatch", err)
	}

	// 6. LedgerSeq rollback (even with recomputed TransitionHash and matching PrevCommitmentHash).
	rbLedger := slices.Clone(chain[:2])
	rbLedger[1].LedgerSeq = 1
	rbLedger[1].TransitionHash = ComputeTransitionHash(rbLedger[1])
	if err := VerifyTransitionChain(genesisHash, ctx, rbLedger); !errors.Is(err, ErrSequenceViolation) {
		t.Fatalf("ledger_seq rollback err = %v, want ErrSequenceViolation", err)
	}

	// 7. AuditSeq rollback.
	rbAudit := slices.Clone(chain[:2])
	rbAudit[1].AuditSeq = 0
	rbAudit[1].AuditHash = ""
	rbAudit[1].TransitionHash = ComputeTransitionHash(rbAudit[1])
	if err := VerifyTransitionChain(genesisHash, ctx, rbAudit); !errors.Is(err, ErrSequenceViolation) {
		t.Fatalf("audit_seq rollback err = %v, want ErrSequenceViolation", err)
	}

	// 8. AuditHash equivocation at equal AuditSeq (step 3 keeps AuditSeq=2, mutate AuditHash).
	equivAudit := slices.Clone(chain[:3])
	equivAudit[2].AuditHash = testAuditHash("equivocated")
	equivAudit[2].TransitionHash = ComputeTransitionHash(equivAudit[2])
	if err := VerifyTransitionChain(genesisHash, ctx, equivAudit); !errors.Is(err, ErrAuditHashEquivocation) {
		t.Fatalf("audit_hash equivocation err = %v, want ErrAuditHashEquivocation", err)
	}

	// 9. Stagnant transition (PrevCommitmentHash == NextCommitmentHash).
	stagnant := slices.Clone(chain[:1])
	stagnant[0].NextCommitmentHash = stagnant[0].PrevCommitmentHash
	stagnant[0].TransitionHash = ComputeTransitionHash(stagnant[0])
	if err := VerifyTransitionChain(genesisHash, ctx, stagnant); !errors.Is(err, ErrTransitionChainBroken) {
		t.Fatalf("stagnant commitment err = %v, want ErrTransitionChainBroken", err)
	}
}

func TestStateCommitmentRandomizedPropertyConservationAndTamperDetection(t *testing.T) {
	rng := rand.New(rand.NewPCG(20261224, 1337))
	ctx := testContext()

	for trial := 0; trial < 30; trial++ {
		numMembers := 2 + rng.IntN(6)
		accounts := make([]AccountState, 0, numMembers+1)
		accounts = append(accounts, AccountState{AccountID: "acct-sys", IsSystem: true})
		for m := 0; m < numMembers; m++ {
			accounts = append(accounts, AccountState{AccountID: fmt.Sprintf("acct-m-%02d", m)})
		}

		txCount := 1 + rng.IntN(12)
		entries := make([]EntryRecord, 0, txCount*2)
		audit := make([]AuditAnchorPoint, 0, txCount)

		for s := 1; s <= txCount; s++ {
			payerIdx := rng.IntN(len(accounts))
			payeeIdx := (payerIdx + 1 + rng.IntN(len(accounts)-1)) % len(accounts)
			amt := int64(1 + rng.IntN(100000))
			accounts[payerIdx].Balance -= amt
			accounts[payeeIdx].Balance += amt

			txID := fmt.Sprintf("tx-%02d-%02d", trial, s)
			entries = append(entries,
				EntryRecord{EntryID: txID + "-d", TxID: txID, AccountID: accounts[payerIdx].AccountID, LedgerSeq: int64(s), Amount: -amt, PostedAtMs: int64(s * 1000)},
				EntryRecord{EntryID: txID + "-c", TxID: txID, AccountID: accounts[payeeIdx].AccountID, LedgerSeq: int64(s), Amount: amt, PostedAtMs: int64(s * 1000)},
			)
			audit = append(audit, AuditAnchorPoint{
				Seq:  int64(s),
				Hash: testAuditHash(fmt.Sprintf("%d:%d", trial, s)),
			})
		}

		snap := LedgerSnapshotInput{
			Context:   ctx,
			LedgerSeq: int64(txCount),
			Accounts:  accounts,
			Entries:   entries,
			Audit:     audit,
		}
		commit, err := BuildStateCommitment(snap)
		if err != nil {
			t.Fatalf("trial %d BuildStateCommitment: %v", trial, err)
		}
		if err := VerifyStateCommitment(snap, commit); err != nil {
			t.Fatalf("trial %d VerifyStateCommitment: %v", trial, err)
		}

		// Permuting accounts & entries MUST produce identical CommitmentHash.
		shufAccts := slices.Clone(accounts)
		rng.Shuffle(len(shufAccts), func(i, j int) { shufAccts[i], shufAccts[j] = shufAccts[j], shufAccts[i] })
		shufEntries := slices.Clone(entries)
		rng.Shuffle(len(shufEntries), func(i, j int) { shufEntries[i], shufEntries[j] = shufEntries[j], shufEntries[i] })
		shufSnap := snap
		shufSnap.Accounts = shufAccts
		shufSnap.Entries = shufEntries
		if err := VerifyStateCommitment(shufSnap, commit); err != nil {
			t.Fatalf("trial %d shuffled VerifyStateCommitment: %v", trial, err)
		}

		// Tampering any random account's balance by +1 MUST fail with ErrBalanceAdjustment.
		tampered := snap
		tampered.Accounts = slices.Clone(accounts)
		tampered.Accounts[rng.IntN(len(tampered.Accounts))].Balance++
		if err := VerifyStateCommitment(tampered, commit); !errors.Is(err, ErrBalanceAdjustment) {
			t.Fatalf("trial %d balance tamper err = %v, want ErrBalanceAdjustment", trial, err)
		}
	}
}
