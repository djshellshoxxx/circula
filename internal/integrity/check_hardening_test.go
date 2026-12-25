package integrity

import (
	"testing"
	"time"

	"github.com/djshellshoxxx/circula/internal/domain"
	"github.com/djshellshoxxx/circula/internal/repository"
)

type stubLedgerReader struct {
	balanceMismatches []repository.BalanceMismatch
	txProblems        []string
	totalBal          int64
	totalEnt          int64
	reversalProblems  []string
	creditRows        []repository.CreditLimitHistoryRow
	auditEvents       []*domain.AuditEvent
	headSeq           int64
	headHash          string
	headFound         bool
	ledgerSeq         int64
}

func (s *stubLedgerReader) BalanceMismatches(string) ([]repository.BalanceMismatch, error) {
	return s.balanceMismatches, nil
}

func (s *stubLedgerReader) TxProblems(string) ([]string, error) {
	return s.txProblems, nil
}

func (s *stubLedgerReader) Totals(string) (int64, int64, error) {
	return s.totalBal, s.totalEnt, nil
}

func (s *stubLedgerReader) ReversalMismatches(string) ([]string, error) {
	return s.reversalProblems, nil
}

func (s *stubLedgerReader) CreditLimitHistory(_ string, visit func(repository.CreditLimitHistoryRow) error) error {
	for _, r := range s.creditRows {
		if err := visit(r); err != nil {
			return err
		}
	}
	return nil
}

func (s *stubLedgerReader) ListAudit(_ string, f repository.AuditFilter) ([]*domain.AuditEvent, error) {
	var out []*domain.AuditEvent
	for _, e := range s.auditEvents {
		if e.Seq <= f.AfterSeq {
			continue
		}
		out = append(out, e)
		if f.Limit > 0 && len(out) >= f.Limit {
			break
		}
	}
	return out, nil
}

func (s *stubLedgerReader) AuditHead(string) (int64, string, bool, error) {
	return s.headSeq, s.headHash, s.headFound, nil
}

func (s *stubLedgerReader) LedgerSeq(string) (int64, error) {
	return s.ledgerSeq, nil
}

func makeValidAuditEvent(id, netID string, seq int64, prev string, at time.Time) *domain.AuditEvent {
	e := &domain.AuditEvent{
		ID:         id,
		NetworkID:  netID,
		Seq:        seq,
		OccurredAt: at,
		ActorType:  domain.ActorMember,
		ActorID:    "member-01",
		Action:     domain.ActTxCompleted,
		TargetType: "transaction",
		TargetID:   "tx-01",
		PrevHash:   prev,
	}
	e.Hash = AuditHash(e)
	return e
}

func assertFindingsMatchStructured(t *testing.T, rep *StructuredReport) {
	t.Helper()
	if len(rep.Findings) != len(rep.StructuredFindings) {
		t.Fatalf("len(Findings)=%d != len(StructuredFindings)=%d", len(rep.Findings), len(rep.StructuredFindings))
	}
	for i := range rep.Findings {
		if rep.Findings[i] != rep.StructuredFindings[i].Detail {
			t.Errorf("finding[%d] mismatch: legacy=%q structured=%q", i, rep.Findings[i], rep.StructuredFindings[i].Detail)
		}
		if rep.StructuredFindings[i].Severity == "" {
			t.Errorf("finding[%d] missing severity", i)
		}
		if rep.StructuredFindings[i].Invariant == "" {
			t.Errorf("finding[%d] missing invariant", i)
		}
	}
}

func TestStructuredFindingsCoverAllLedgerFailureClasses(t *testing.T) {
	at := time.Date(2026, 12, 1, 12, 0, 0, 0, time.UTC)
	ev1 := makeValidAuditEvent("au-1", "net-01", 1, "", at)

	reader := &stubLedgerReader{
		balanceMismatches: []repository.BalanceMismatch{
			{AccountID: "acct-01", Cached: 100, Summed: 50},
		},
		txProblems: []string{
			"transaction tx-01 (completed) has 1 entries summing to -100",
			"entry ent-orphan references missing transaction tx-missing in network net-01",
		},
		totalBal: 50,
		totalEnt: 0,
		reversalProblems: []string{
			"transaction tx-02 reversed_total 50 but reversals sum to 25",
		},
		creditRows: []repository.CreditLimitHistoryRow{
			{
				// Missing witness -> FailureLedgerCreditWitnessInvalid
				Entry: domain.Entry{ID: "ent-nowit", NetworkID: "net-01", AccountID: "acct-02", Amount: -10, LedgerSeq: 1, PostedAt: at},
			},
			{
				// Exceeds credit limit -> FailureLedgerCreditLimitViolation
				Entry: domain.Entry{ID: "ent-overlim", NetworkID: "net-01", AccountID: "acct-03", Amount: -150, LedgerSeq: 2, PostedAt: at},
				Check: &repository.PostingCreditCheck{
					EntryID: "ent-overlim", NetworkID: "net-01", CheckedAt: at,
					PolicyVersion: 1, BalanceBefore: 0, IsSystem: false, EffectiveLimit: 100,
				},
				Policy: &domain.Policy{DefaultCreditLimit: 100},
			},
			{
				// Exceeds +-MaxBalance -> FailureLedgerBalanceBoundExceeded
				Entry: domain.Entry{ID: "ent-bound-1", NetworkID: "net-01", AccountID: "acct-04", Amount: domain.MaxBalance, LedgerSeq: 3, PostedAt: at},
			},
			{
				Entry: domain.Entry{ID: "ent-bound-2", NetworkID: "net-01", AccountID: "acct-04", Amount: 1, LedgerSeq: 4, PostedAt: at},
			},
		},
		auditEvents: []*domain.AuditEvent{ev1},
		headSeq:     1,
		headHash:    ev1.Hash,
		headFound:   true,
		ledgerSeq:   4,
	}

	rep, err := CheckLedgerStructured(reader, "net-01", Options{})
	if err != nil {
		t.Fatalf("CheckLedgerStructured error: %v", err)
	}
	assertFindingsMatchStructured(t, rep)

	wantClasses := map[FailureClass]int{
		FailureLedgerBalanceMismatch:      1,
		FailureLedgerDoubleEntryViolation: 2,
		FailureLedgerNonzeroTotals:        1,
		FailureLedgerReversalMismatch:     1,
		FailureLedgerCreditWitnessInvalid: 1,
		FailureLedgerCreditLimitViolation: 1,
		FailureLedgerBalanceBoundExceeded: 1,
	}
	gotClasses := make(map[FailureClass]int)
	for _, f := range rep.StructuredFindings {
		gotClasses[f.Class]++
	}
	for class, want := range wantClasses {
		if gotClasses[class] != want {
			t.Errorf("class %q count = %d, want %d (all findings: %+v)", class, gotClasses[class], want, rep.StructuredFindings)
		}
	}

	// Verify entity parsing for orphaned entry vs transaction problem.
	if rep.StructuredFindings[1].EntityType != "transaction" || rep.StructuredFindings[1].EntityID != "tx-01" {
		t.Errorf("unexpected tx finding entity: %+v", rep.StructuredFindings[1])
	}
	if rep.StructuredFindings[2].EntityType != "entry" || rep.StructuredFindings[2].EntityID != "ent-orphan" {
		t.Errorf("unexpected entry finding entity: %+v", rep.StructuredFindings[2])
	}
}

func TestStructuredFindingsCoverAllAuditFailureClasses(t *testing.T) {
	at := time.Date(2026, 12, 1, 12, 0, 0, 0, time.UTC)
	ev1 := makeValidAuditEvent("au-1", "net-01", 1, "", at)
	ev2Gap := makeValidAuditEvent("au-3", "net-01", 3, ev1.Hash, at.Add(time.Second))
	ev2Broken := makeValidAuditEvent("au-2", "net-01", 2, "wrong-prev", at.Add(time.Second))
	ev2BadHash := makeValidAuditEvent("au-2b", "net-01", 2, ev1.Hash, at.Add(time.Second))
	ev2BadHash.Hash = "0000000000000000000000000000000000000000000000000000000000000000"

	cases := []struct {
		name      string
		reader    *stubLedgerReader
		wantClass FailureClass
		wantText  string
	}{
		{
			name: "sequence_gap",
			reader: &stubLedgerReader{
				auditEvents: []*domain.AuditEvent{ev1, ev2Gap},
				headSeq:     3, headHash: ev2Gap.Hash, headFound: true,
			},
			wantClass: FailureAuditSequenceGap,
			wantText:  "audit sequence gap before 3",
		},
		{
			name: "chain_broken",
			reader: &stubLedgerReader{
				auditEvents: []*domain.AuditEvent{ev1, ev2Broken},
				headSeq:     2, headHash: ev2Broken.Hash, headFound: true,
			},
			wantClass: FailureAuditChainBroken,
			wantText:  "audit event 2 breaks the hash chain",
		},
		{
			name: "hash_mismatch",
			reader: &stubLedgerReader{
				auditEvents: []*domain.AuditEvent{ev1, ev2BadHash},
				headSeq:     2, headHash: ev2BadHash.Hash, headFound: true,
			},
			wantClass: FailureAuditHashMismatch,
			wantText:  "audit event 2 content does not match its hash",
		},
		{
			name: "head_missing",
			reader: &stubLedgerReader{
				auditEvents: []*domain.AuditEvent{ev1},
				headFound:   false,
			},
			wantClass: FailureAuditHeadMissing,
			wantText:  "audit head record missing (chain ends at 1)",
		},
		{
			name: "head_invalid",
			reader: &stubLedgerReader{
				auditEvents: nil,
				headSeq:     0, headHash: "", headFound: true,
			},
			wantClass: FailureAuditHeadInvalid,
			wantText:  "recorded audit head has invalid sequence 0",
		},
		{
			name: "head_mismatch",
			reader: &stubLedgerReader{
				auditEvents: []*domain.AuditEvent{ev1},
				headSeq:     2, headHash: "deadbeef", headFound: true,
			},
			wantClass: FailureAuditHeadMismatch,
			wantText:  "audit chain ends at event 1 but the recorded head is 2: events were removed or the head was altered",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			rep, err := CheckAuditStructured(tc.reader, "net-01", Options{})
			if err != nil {
				t.Fatalf("CheckAuditStructured error: %v", err)
			}
			assertFindingsMatchStructured(t, rep)
			if len(rep.StructuredFindings) != 1 {
				t.Fatalf("got %d findings, want 1: %+v", len(rep.StructuredFindings), rep.StructuredFindings)
			}
			got := rep.StructuredFindings[0]
			if got.Class != tc.wantClass {
				t.Errorf("class = %q, want %q", got.Class, tc.wantClass)
			}
			if got.Detail != tc.wantText {
				t.Errorf("detail = %q, want %q", got.Detail, tc.wantText)
			}
			legacy, err := CheckAudit(tc.reader, "net-01", Options{})
			if err != nil {
				t.Fatalf("CheckAudit error: %v", err)
			}
			if len(legacy.Findings) != 1 || legacy.Findings[0] != tc.wantText {
				t.Errorf("legacy CheckAudit findings = %v, want [%q]", legacy.Findings, tc.wantText)
			}
		})
	}
}
