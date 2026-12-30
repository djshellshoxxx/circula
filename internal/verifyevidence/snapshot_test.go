package verifyevidence

import (
	"strings"
	"testing"

	"github.com/djshellshoxxx/circula/internal/domain"
	"github.com/djshellshoxxx/circula/internal/integrity"
)

func i64p(v int64) *int64 { return &v }
func intp(v int) *int     { return &v }
func boolp(v bool) *bool  { return &v }

func buildValidSnapshot() LedgerSnapshot {
	const netID = "01950000-0000-7000-8000-000000000010"
	const at int64 = 1765843200000

	ev1 := AuditEventSnapshot{
		ID:               "01950000-0000-7000-8000-000000000001",
		NetworkID:        netID,
		Seq:              1,
		OccurredAtUnixMs: at,
		ActorType:        string(domain.ActorMember),
		ActorID:          "mem-b",
		Action:           domain.ActTxCompleted,
		TargetType:       "transaction",
		TargetID:         "tx-1",
		RequestID:        "req-1",
		SummaryAfter:     `{"amount":100,"ledger_seq":1,"status":"completed"}`,
		SubjectIDs:       []string{"mem-b", "mem-a"},
		PrevHash:         "",
	}
	ev1.Hash = integrity.AuditHash(ev1.toDomain())

	accounts := []AccountSnapshot{
		{ID: "acct-sys", NetworkID: netID, IsSystem: true, Balance: 0},
		{ID: "acct-a", NetworkID: netID, MemberID: "mem-a", IsSystem: false, Balance: -100},
		{ID: "acct-b", NetworkID: netID, MemberID: "mem-b", IsSystem: false, Balance: 100},
	}
	digest := ComputeAccountDigest(accounts)

	return LedgerSnapshot{
		SchemaVersion:    EvidenceSchemaVersion,
		NetworkID:        netID,
		NetworkLedgerSeq: 1,
		PolicyVersion:    1,
		Policies: []PolicySnapshot{
			{Version: 1, Decimals: 2, DefaultCreditLimit: 500, MaxTxAmount: 100000},
		},
		Accounts: accounts,
		Transactions: []TransactionSnapshot{
			{
				ID: "tx-1", NetworkID: netID, Kind: string(domain.KindTrade), Status: string(domain.TxCompleted),
				PayerAccountID: "acct-a", PayeeAccountID: "acct-b", Amount: 100, LedgerSeq: 1, CompletedAtUnixMs: i64p(at),
			},
		},
		Entries: []EntrySnapshot{
			{ID: "ent-1", NetworkID: netID, TxID: "tx-1", AccountID: "acct-a", Amount: -100, LedgerSeq: 1, PostedAtUnixMs: at},
			{ID: "ent-2", NetworkID: netID, TxID: "tx-1", AccountID: "acct-b", Amount: 100, LedgerSeq: 1, PostedAtUnixMs: at},
		},
		CreditWitnesses: []CreditWitnessSnapshot{
			{
				EntryID: "ent-1", NetworkID: netID, CheckedAtUnixMs: i64p(at), PolicyVersion: intp(1),
				BalanceBefore: i64p(0), IsSystem: boolp(false), EffectiveLimit: i64p(500),
			},
		},
		AuditEvents:           []AuditEventSnapshot{ev1},
		AuditHead:             &AuditHeadSnapshot{NetworkID: netID, Seq: 1, Hash: ev1.Hash},
		ExpectedAccountDigest: &digest,
	}
}

func TestVerifySnapshotValidAndHonestGuarantee(t *testing.T) {
	snap := buildValidSnapshot()
	res := VerifySnapshot(snap)
	if !res.OK {
		t.Fatalf("expected valid snapshot to pass, got failures: %+v", res.Failures)
	}
	if res.SchemaVersion != ResultSchemaVersion {
		t.Errorf("schema_version = %q, want %q", res.SchemaVersion, ResultSchemaVersion)
	}
	if res.GuaranteeLevel != GuaranteeSelfConsistentOnly {
		t.Errorf("guarantee_level = %q, want %q", res.GuaranteeLevel, GuaranteeSelfConsistentOnly)
	}
	if !strings.Contains(strings.Join(res.TrustAssumptions, "\n"), "does not prevent a malicious operator") {
		t.Errorf("missing honest operator-rewrite warning in TrustAssumptions: %v", res.TrustAssumptions)
	}
	if res.AccountDigest == nil || res.AccountDigest.NonZero != 2 || len(res.AccountDigest.SHA256) != 64 {
		t.Errorf("unexpected AccountDigest: %+v", res.AccountDigest)
	}
}

func TestVerifySnapshotLargeExactBigIntConservation(t *testing.T) {
	const netID = "net-big"
	const at int64 = 1765843200000
	const b = domain.MaxBalance // 2^62; three +2^62 balances overflow int64 before cancelling!

	snap := LedgerSnapshot{
		NetworkID:                        netID,
		NetworkLedgerSeq:                 3,
		PolicyVersion:                    1,
		LegacyAuditWithoutHead:           true,
		LegacyCreditLimitsWithoutWitness: true,
		Policies:                         []PolicySnapshot{{Version: 1, Decimals: 2, DefaultCreditLimit: 0, MaxTxAmount: domain.MaxPolicyAmount}},
		Accounts: []AccountSnapshot{
			{ID: "acct-sys", NetworkID: netID, IsSystem: true, Balance: 0},
			{ID: "a1", NetworkID: netID, MemberID: "m1", Balance: b},
			{ID: "a2", NetworkID: netID, MemberID: "m2", Balance: b},
			{ID: "a3", NetworkID: netID, MemberID: "m3", Balance: b},
			{ID: "a4", NetworkID: netID, MemberID: "m4", Balance: -b},
			{ID: "a5", NetworkID: netID, MemberID: "m5", Balance: -b},
			{ID: "a6", NetworkID: netID, MemberID: "m6", Balance: -b},
		},
		Transactions: []TransactionSnapshot{
			{ID: "t1", NetworkID: netID, Kind: "trade", Status: "completed", PayerAccountID: "a4", PayeeAccountID: "a1", Amount: b, LedgerSeq: 1},
			{ID: "t2", NetworkID: netID, Kind: "trade", Status: "completed", PayerAccountID: "a5", PayeeAccountID: "a2", Amount: b, LedgerSeq: 2},
			{ID: "t3", NetworkID: netID, Kind: "trade", Status: "completed", PayerAccountID: "a6", PayeeAccountID: "a3", Amount: b, LedgerSeq: 3},
		},
		Entries: []EntrySnapshot{
			{ID: "e1", NetworkID: netID, TxID: "t1", AccountID: "a4", Amount: -b, LedgerSeq: 1, PostedAtUnixMs: at},
			{ID: "e2", NetworkID: netID, TxID: "t1", AccountID: "a1", Amount: b, LedgerSeq: 1, PostedAtUnixMs: at},
			{ID: "e3", NetworkID: netID, TxID: "t2", AccountID: "a5", Amount: -b, LedgerSeq: 2, PostedAtUnixMs: at},
			{ID: "e4", NetworkID: netID, TxID: "t2", AccountID: "a2", Amount: b, LedgerSeq: 2, PostedAtUnixMs: at},
			{ID: "e5", NetworkID: netID, TxID: "t3", AccountID: "a6", Amount: -b, LedgerSeq: 3, PostedAtUnixMs: at},
			{ID: "e6", NetworkID: netID, TxID: "t3", AccountID: "a3", Amount: b, LedgerSeq: 3, PostedAtUnixMs: at},
		},
	}

	res := VerifySnapshot(snap)
	if !res.OK {
		t.Fatalf("large cancelling ±2^62 snapshot failed: %+v", res.Failures)
	}
}

func TestVerifySnapshotFailureModes(t *testing.T) {
	cases := []struct {
		name     string
		mutate   func(*LedgerSnapshot)
		wantCode FailureCode
	}{
		{
			name:     "unsupported_schema",
			mutate:   func(s *LedgerSnapshot) { s.SchemaVersion = "circula.verification.evidence.v99" },
			wantCode: ErrSchemaUnsupported,
		},
		{
			name:     "balance_mismatch",
			mutate:   func(s *LedgerSnapshot) { s.Accounts[1].Balance = -99 },
			wantCode: ErrBalanceMismatch,
		},
		{
			name:     "balance_bound_exceeded",
			mutate:   func(s *LedgerSnapshot) { s.Accounts[2].Balance = domain.MaxBalance + 1 },
			wantCode: ErrBalanceBoundExceeded,
		},
		{
			name:     "conservation_violation",
			mutate:   func(s *LedgerSnapshot) { s.Accounts[0].Balance = 1 },
			wantCode: ErrConservationViolation,
		},
		{
			name:     "missing_system_account",
			mutate:   func(s *LedgerSnapshot) { s.Accounts[0].IsSystem = false; s.Accounts[0].MemberID = "mem-sys" },
			wantCode: ErrSystemAccountViolation,
		},
		{
			name: "persisted_accepted_status",
			mutate: func(s *LedgerSnapshot) {
				s.Transactions = append(s.Transactions, TransactionSnapshot{
					ID: "tx-acc", NetworkID: s.NetworkID, Kind: "trade", Status: "accepted",
					PayerAccountID: "acct-a", PayeeAccountID: "acct-b", Amount: 10,
				})
			},
			wantCode: ErrDoubleEntryViolation,
		},
		{
			name: "wrong_posting_legs_summing_to_zero",
			mutate: func(s *LedgerSnapshot) {
				s.Entries[0].Amount = -50
				s.Entries[1].Amount = 50
				s.Accounts[1].Balance = -50
				s.Accounts[2].Balance = 50
			},
			wantCode: ErrDoubleEntryViolation,
		},
		{
			name: "orphaned_entry",
			mutate: func(s *LedgerSnapshot) {
				s.Entries = append(s.Entries, EntrySnapshot{
					ID: "ent-orphan", NetworkID: s.NetworkID, TxID: "tx-ghost", AccountID: "acct-sys", Amount: 10, LedgerSeq: 1, PostedAtUnixMs: 1765843200000,
				})
			},
			wantCode: ErrDoubleEntryViolation,
		},
		{
			name:     "network_ledger_seq_behind",
			mutate:   func(s *LedgerSnapshot) { s.NetworkLedgerSeq = 0 },
			wantCode: ErrLedgerSeqViolation,
		},
		{
			name:     "entry_ledger_seq_mismatch",
			mutate:   func(s *LedgerSnapshot) { s.Entries[0].LedgerSeq = 2; s.NetworkLedgerSeq = 2 },
			wantCode: ErrLedgerSeqViolation,
		},
		{
			name: "reversal_status_mismatch",
			mutate: func(s *LedgerSnapshot) {
				s.Transactions[0].Status = string(domain.TxReversed)
			},
			wantCode: ErrReversalMismatch,
		},
		{
			name: "credit_limit_violation",
			mutate: func(s *LedgerSnapshot) {
				s.Policies[0].DefaultCreditLimit = 50
				s.CreditWitnesses[0].EffectiveLimit = i64p(50)
			},
			wantCode: ErrCreditLimitViolation,
		},
		{
			name: "credit_witness_expiry_boundary_exact",
			mutate: func(s *LedgerSnapshot) {
				// Override expires AT CheckedAtUnixMs -> override is expired; EffectiveLimit=900 is invalid!
				s.Policies[0].DefaultCreditLimit = 50
				s.CreditWitnesses[0].LimitOverride = i64p(900)
				s.CreditWitnesses[0].LimitOverrideUntilUnixMs = i64p(1765843200000)
				s.CreditWitnesses[0].EffectiveLimit = i64p(900)
			},
			wantCode: ErrCreditWitnessInvalid,
		},
		{
			name: "audit_delimiter_injection_unit_separator",
			mutate: func(s *LedgerSnapshot) {
				s.AuditEvents[0].Reason = "bad\x1ffield"
				s.AuditEvents[0].Hash = integrity.AuditHash(s.AuditEvents[0].toDomain())
				s.AuditHead.Hash = s.AuditEvents[0].Hash
			},
			wantCode: ErrAuditDelimiterViolation,
		},
		{
			name: "audit_delimiter_injection_subject_comma",
			mutate: func(s *LedgerSnapshot) {
				s.AuditEvents[0].SubjectIDs = []string{"mem-a,mem-b"}
				s.AuditEvents[0].Hash = integrity.AuditHash(s.AuditEvents[0].toDomain())
				s.AuditHead.Hash = s.AuditEvents[0].Hash
			},
			wantCode: ErrAuditDelimiterViolation,
		},
		{
			name:     "audit_sequence_gap",
			mutate:   func(s *LedgerSnapshot) { s.AuditEvents[0].Seq = 2 },
			wantCode: ErrAuditSequenceGap,
		},
		{
			name:     "audit_chain_broken",
			mutate:   func(s *LedgerSnapshot) { s.AuditEvents[0].PrevHash = strings.Repeat("a", 64) },
			wantCode: ErrAuditChainBroken,
		},
		{
			name:     "audit_hash_mismatch",
			mutate:   func(s *LedgerSnapshot) { s.AuditEvents[0].Hash = strings.Repeat("f", 64) },
			wantCode: ErrAuditHashMismatch,
		},
		{
			name:     "audit_head_mismatch",
			mutate:   func(s *LedgerSnapshot) { s.AuditHead.Seq = 2 },
			wantCode: ErrAuditHeadMismatch,
		},
		{
			name:     "expected_account_digest_mismatch",
			mutate:   func(s *LedgerSnapshot) { s.ExpectedAccountDigest.SHA256 = strings.Repeat("0", 64) },
			wantCode: ErrBalanceMismatch,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			snap := buildValidSnapshot()
			tc.mutate(&snap)
			res := VerifySnapshot(snap)
			if res.OK {
				t.Fatalf("expected failure %s, but snapshot verified OK", tc.wantCode)
			}
			if res.GuaranteeLevel != GuaranteeFailed {
				t.Errorf("guarantee_level = %q, want failed", res.GuaranteeLevel)
			}
			if res.FailureSummary[tc.wantCode] == 0 {
				t.Errorf("expected failure code %s, got summary %v (failures: %+v)", tc.wantCode, res.FailureSummary, res.Failures)
			}
		})
	}
}
