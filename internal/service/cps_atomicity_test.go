package service_test

import (
	"encoding/json"
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/djshellshoxxx/circula/internal/domain"
	"github.com/djshellshoxxx/circula/internal/service"
	"github.com/djshellshoxxx/circula/internal/store"
	tu "github.com/djshellshoxxx/circula/internal/testutil"
)

// CPS-016 injects failures after real writes, including the commit itself.
// The earlier repository fault test covers errors before method execution.
func TestCPSSettlementAtomicity(t *testing.T) {
	var trace struct {
		Amount     int64    `json:"amount_minor,string"`
		FailAfter  []string `json:"fail_after"`
		FailCommit bool     `json:"fail_commit"`
		Expected   struct {
			Failed, Retry string
			Replay        string `json:"reopen_replay"`
		}
	}
	raw, err := os.ReadFile("../../docs/protocols/atomicity-vectors.json")
	noErr(t, err)
	noErr(t, json.Unmarshal(raw, &trace))
	// Only these fixed fragments may enter the trigger, never fixture text.
	points := map[string]string{
		"ledger-sequence":         "UPDATE OF ledger_seq ON networks",
		"debit-entry":             "INSERT ON entries WHEN NEW.amount < 0",
		"credit-evidence":         "INSERT ON posting_credit_checks",
		"payer-balance":           "UPDATE OF balance ON accounts WHEN NEW.balance < OLD.balance",
		"credit-entry":            "INSERT ON entries WHEN NEW.amount > 0",
		"payee-balance":           "UPDATE OF balance ON accounts WHEN NEW.balance > OLD.balance",
		"transaction-completion":  "UPDATE OF status ON transactions",
		"status-event":            "INSERT ON transaction_status_events",
		"acceptance-notification": "INSERT ON notifications",
		"audit-event":             "INSERT ON audit_events",
		"first-audit-subject":     "INSERT ON audit_subjects WHEN (SELECT count(*) FROM audit_subjects WHERE audit_id=NEW.audit_id)=1",
		"second-audit-subject":    "INSERT ON audit_subjects WHEN (SELECT count(*) FROM audit_subjects WHERE audit_id=NEW.audit_id)=2",
		"audit-head":              "UPDATE ON audit_heads",
		"retry-record":            "INSERT ON idempotency_keys",
	}
	if !trace.FailCommit || len(trace.FailAfter) != len(points) || trace.Expected.Failed != "unchanged" || trace.Expected.Retry != "posted" || trace.Expected.Replay != "unchanged" {
		t.Fatal("incomplete atomicity trace")
	}
	f := tu.NewFixture(t)
	db := f.Store.DB()
	var path string
	noErr(t, db.QueryRow("SELECT file FROM pragma_database_list WHERE name='main'").Scan(&path))
	proposal := tu.Must(f.Svc.ProposeTransaction(f.Ctx, f.Alice, f.Net.ID, service.ProposeInput{
		CounterpartyID: f.BobM.ID, Direction: service.ProposerPays, Amount: trace.Amount, IdempotencyKey: f.Key(),
	}))
	request := service.TxRef{TxID: proposal.ID, IdempotencyKey: f.Key()}
	accept := func() (*domain.Transaction, error) { return f.Svc.AcceptTransaction(f.Ctx, f.Bob, f.Net.ID, request) }
	exec := func(query string) {
		t.Helper()
		_, err := db.Exec(query)
		noErr(t, err)
	}
	// A deferred FK leaves every statement successful and fails only COMMIT.
	exec("CREATE TABLE cps_commit_fault (network TEXT REFERENCES networks(id) DEFERRABLE INITIALLY DEFERRED)")
	published := 0
	var event *domain.AuditEvent
	sink := func(e *domain.AuditEvent) {
		event = e
		published++
	}
	f.Store.SetAuditSink(sink)
	before := tu.Snapshot(t, db)
	expectedRows := map[string]int{
		"entries": 2, "posting_credit_checks": 1, "transaction_status_events": 1,
		"notifications": 1, "audit_events": 1, "audit_subjects": 2, "idempotency_keys": 1,
	}
	for table, added := range expectedRows {
		expectedRows[table] = countRows(t, &tu.Env{Store: f.Store}, table) + added
	}
	unchanged := func(want tu.State, events int) {
		t.Helper()
		if changes := want.Changed(tu.Snapshot(t, db)); len(changes) != 0 || published != events {
			t.Fatalf("changed tables %v, published %d, expected %d", changes, published, events)
		}
	}
	inject := func(name, trigger, message string) {
		t.Helper()
		exec("CREATE TRIGGER cps_fault AFTER " + trigger + " END")
		_, err := accept()
		exec("DROP TRIGGER cps_fault")
		if err == nil || !strings.Contains(err.Error(), message) {
			t.Fatalf("%s: expected injected failure, got %v", name, err)
		}
		unchanged(before, 0)
	}
	for _, point := range trace.FailAfter {
		fragment, ok := points[point]
		if !ok {
			t.Fatalf("unknown or repeated failure point %q", point)
		}
		delete(points, point)
		inject(point, fragment+" BEGIN SELECT RAISE(FAIL, 'CPS016 fault');", "CPS016 fault")
	}
	inject("commit", "INSERT ON idempotency_keys BEGIN INSERT INTO cps_commit_fault VALUES ('missing');", "store: commit:")
	reopen := func() {
		t.Helper()
		noErr(t, f.Store.Close())
		st := tu.Must(store.Open(f.Ctx, path))
		t.Cleanup(func() { _ = st.Close() })
		st.SetAuditSink(sink)
		f.Store, db = st, st.DB()
		f.Svc = tu.Must(service.New(st, service.Config{Clock: f.Clock}))
	}
	reopen()
	unchanged(before, 0)
	posted := tu.Must(accept())
	if posted.ID != proposal.ID || posted.Status != domain.TxCompleted || posted.LedgerSeq != 1 || published != 1 {
		t.Fatal("retry must post exactly once")
	}
	for table, want := range expectedRows {
		if got := countRows(t, &tu.Env{Store: f.Store}, table); got != want {
			t.Fatalf("retry: %s has %d rows, expected %d", table, got, want)
		}
	}
	committed := tu.Snapshot(t, db)
	reopen()
	unchanged(committed, 1)
	if event == nil || event.NetworkID != f.Net.ID || event.Action != domain.ActTxCompleted ||
		event.ActorType != domain.ActorMember || event.ActorID != f.BobM.ID ||
		event.TargetType != "transaction" || event.TargetID != posted.ID ||
		len(event.SubjectIDs) != 2 || !slices.Contains(event.SubjectIDs, f.AliceM.ID) || !slices.Contains(event.SubjectIDs, f.BobM.ID) {
		t.Fatal("published completion must identify the accepting member, transaction and both parties")
	}
	var parties int
	noErr(t, db.QueryRow(`SELECT COUNT(DISTINCT s.member_id)
        FROM audit_events e
        JOIN audit_heads h ON h.network_id=e.network_id AND h.seq=e.seq AND h.hash=e.hash
        JOIN audit_subjects s ON s.audit_id=e.id AND s.network_id=e.network_id
        WHERE e.network_id=? AND e.id=? AND e.seq=? AND e.hash=?
          AND e.action=? AND e.actor_type=? AND e.actor_id=? AND e.target_type=? AND e.target_id=?
          AND s.member_id IN (?,?)`, event.NetworkID, event.ID, event.Seq, event.Hash,
		event.Action, event.ActorType, event.ActorID, event.TargetType, event.TargetID, f.AliceM.ID, f.BobM.ID).Scan(&parties))
	if parties != 2 {
		t.Fatal("reopened audit head or party links do not match the published completion")
	}
	replay := tu.Must(accept())
	if replay.ID != posted.ID || replay.LedgerSeq != posted.LedgerSeq || replay.Status != posted.Status {
		t.Fatal("retry returned a different result")
	}
	unchanged(committed, 1)
	payer := tu.Must(f.Svc.GetBalance(f.Ctx, f.Alice, f.Net.ID))
	payee := tu.Must(f.Svc.GetBalance(f.Ctx, f.Bob, f.Net.ID))
	if payer.Balance != -trace.Amount || payee.Balance != trace.Amount || payer.ReservedOutgoing != 0 ||
		!tu.Must(f.Svc.VerifyLedger(f.Ctx, f.Admin, f.Net.ID)).OK {
		t.Fatal("reopened settlement failed reconciliation")
	}
}
