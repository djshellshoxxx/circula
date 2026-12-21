package service_test

import (
	"encoding/json"
	"errors"
	"os"
	"slices"
	"testing"
	"time"

	"github.com/djshellshoxxx/circula/internal/domain"
	"github.com/djshellshoxxx/circula/internal/service"
	"github.com/djshellshoxxx/circula/internal/store"
	tu "github.com/djshellshoxxx/circula/internal/testutil"
)

type acceptanceTrace struct {
	ID, Proposer string
	Limit        int64 `json:"limit,string"`
	Expires      int64 `json:"expires_ms"`
	Steps        []struct {
		Now                             int64 `json:"now_ms"`
		Actor, Tx, Key, Guard, Expected string
	}
	Posted []string
}

// CPS-002 §§6–7.1. Replay the shared protocol traces through real service
// commands and SQLite, including a failure after both legs were written.
func TestCPSAcceptance(t *testing.T) {
	var vectors struct{ Scenarios []acceptanceTrace }
	raw, err := os.ReadFile("../../docs/protocols/acceptance-vectors.json")
	noErr(t, err)
	noErr(t, json.Unmarshal(raw, &vectors))
	if len(vectors.Scenarios) == 0 {
		t.Fatal("no acceptance traces")
	}
	for _, trace := range vectors.Scenarios {
		t.Run(trace.ID, func(t *testing.T) { runAcceptanceTrace(t, trace) })
	}
}

func runAcceptanceTrace(t *testing.T, trace acceptanceTrace) {
	var faults *tu.FaultStore
	e := tu.NewEnvWith(t, func(s store.Store) store.Store {
		faults = tu.NewFaultStore(s)
		return faults
	})
	admin := e.Person("admin@example.org")
	net, _ := e.Network(admin, "acceptance", func(p *domain.Policy) {
		p.DefaultCreditLimit = 120
		p.ProposalExpiryDays = 10
		p.DefaultFlagBlocksPayer = true
	})
	a, ma := e.Member(admin, net, "a@example.org")
	b, mb := e.Member(admin, net, "b@example.org")
	actors := map[string]domain.Actor{"A": a, "B": b, "C": admin}
	input := service.ProposeInput{CounterpartyID: mb.ID, Direction: service.ProposerPays, Amount: 60}
	if trace.Proposer == "B" {
		input.CounterpartyID, input.Direction = ma.ID, service.ProposerIsPaid
	}
	ids := map[string]string{"missing": net.ID}
	for _, name := range []string{"T", "U"} {
		input.IdempotencyKey = e.Key()
		ids[name] = tu.Must(e.Svc.ProposeTransaction(e.Ctx, actors[trace.Proposer], net.ID, input)).ID
	}
	if trace.Limit != 120 {
		noErr(t, e.Svc.SetCreditLimit(e.Ctx, admin, net.ID, service.SetLimitInput{MemberID: ma.ID, Limit: &trace.Limit, Reason: "capacity boundary"}))
	}

	// Network policy expresses expiry in whole days. Translate trace time
	// zero so the proposal expires exactly at expires_ms on the fake clock.
	if trace.Expires < 1 || trace.Expires > (10*24*time.Hour).Milliseconds() {
		t.Fatal("trace expiry outside ten-day proposal lifetime")
	}
	e.Clock.Advance(10*24*time.Hour - time.Duration(trace.Expires)*time.Millisecond)
	var now int64
	var posted []string
	for i, step := range trace.Steps {
		if step.Now < now || step.Now > (365*24*time.Hour).Milliseconds() {
			t.Fatalf("step %d: invalid trace time %d", i, step.Now)
		}
		e.Clock.Advance(time.Duration(step.Now-now) * time.Millisecond)
		now = step.Now
		restore := acceptanceGuard(t, e, faults, admin, net.ID, ma.ID, mb.ID, step.Actor, step.Guard)
		tx, err := e.Svc.AcceptTransaction(e.Ctx, actors[step.Actor], net.ID, service.TxRef{TxID: ids[step.Tx], IdempotencyKey: step.Key})
		restore()
		got := string(domain.CodeOf(err))
		if errors.Is(err, tu.ErrInjected) {
			got = "rolled-back"
		} else if err == nil {
			if tx.ID != ids[step.Tx] || tx.Status != domain.TxCompleted {
				t.Fatalf("step %d: wrong result %+v", i, tx)
			}
			got = "replayed"
			if !slices.Contains(posted, step.Tx) {
				got = "posted"
				posted = append(posted, step.Tx)
			}
			if tx.LedgerSeq != int64(slices.Index(posted, step.Tx)+1) {
				t.Fatalf("step %d: wrong sequence %d", i, tx.LedgerSeq)
			}
		}
		if got != step.Expected {
			t.Fatalf("step %d: got %s (%v), want %s", i, got, err, step.Expected)
		}
		n := len(posted)
		var audits, completions int
		noErr(t, e.Store.DB().QueryRow("SELECT COUNT(*) FROM transaction_status_events WHERE to_status = ?", domain.TxCompleted).Scan(&completions))
		noErr(t, e.Store.DB().QueryRow("SELECT COUNT(*) FROM audit_events WHERE action = ?", domain.ActTxCompleted).Scan(&audits))
		if completions != n || audits != n || countRows(t, e, "entries") != 2*n || countRows(t, e, "posting_credit_checks") != n {
			t.Fatalf("step %d: expected exactly %d committed posting units", i, n)
		}
	}
	if !slices.Equal(posted, trace.Posted) {
		t.Fatalf("posted %v, want %v", posted, trace.Posted)
	}
	amount := int64(len(posted)) * 60
	if tu.Must(e.Svc.GetBalance(e.Ctx, a, net.ID)).Balance != -amount || tu.Must(e.Svc.GetBalance(e.Ctx, b, net.ID)).Balance != amount {
		t.Fatal("incorrect settlement balances")
	}
	if report := tu.Must(e.Svc.VerifyLedger(e.Ctx, admin, net.ID)); !report.OK {
		t.Fatal(report.Findings)
	}
}

func acceptanceGuard(t *testing.T, e *tu.Env, faults *tu.FaultStore, admin domain.Actor, net, a, b, actor, guard string) func() {
	t.Helper()
	switch guard {
	case "":
		return func() {}
	case "frozen":
		e.Svc.FreezeNetwork(net, "integrity")
		return func() { e.Svc.UnfreezeNetwork(net) }
	case "suspended":
		noErr(t, e.Svc.SuspendNetwork(e.Ctx, admin, net, "pause"))
		return func() { noErr(t, e.Svc.ResumeNetwork(e.Ctx, admin, net, "resume")) }
	case "inactive-actor", "inactive-counterparty":
		if actor != "A" && actor != "B" {
			t.Fatal("membership guards require a party")
		}
		member := a
		if (actor == "B") == (guard == "inactive-actor") {
			member = b
		}
		noErr(t, e.Svc.SuspendMember(e.Ctx, admin, net, member, "pause"))
		return func() { noErr(t, e.Svc.RestoreMember(e.Ctx, admin, net, member, "resume")) }
	case "payer-blocked":
		noErr(t, e.Svc.SetDefaultFlag(e.Ctx, admin, net, a, true, "hold"))
		return func() { noErr(t, e.Svc.SetDefaultFlag(e.Ctx, admin, net, a, false, "clear")) }
	case "audit-failure":
		faults.Arm("InsertAudit", 1)
		return faults.Disarm
	default:
		t.Fatalf("unknown guard %q", guard)
		return nil
	}
}
