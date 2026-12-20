package service_test

import (
	"strings"
	"testing"

	"github.com/djshellshoxxx/circula/internal/domain"
	"github.com/djshellshoxxx/circula/internal/service"
	tu "github.com/djshellshoxxx/circula/internal/testutil"
)

// DOM-025: setting and clearing the default flag each write one audit event
// naming the administrator, the member and the stated reason, with the flag's
// before and after value, and neither posts a ledger entry. Refused attempts
// (no reason, not an administrator, flag already in that state) write nothing.
//
// The spec says an administrator notice follows N days beyond the limit; the
// code instead warns the member at a policy percentage (TestRunLimitWarnings).
// That is a spec correction, not built here.
func TestDOM025DefaultFlagSetAndClearWriteAuditEvents(t *testing.T) {
	w := newWorld(t, nil)
	w.Trade(w.net.ID, w.a, w.b, w.aM, w.bM, 700)
	ledger, balance := w.ledgerState(t), w.balance(w.a).Balance
	events := func(action string) []*domain.AuditEvent {
		return tu.Must(w.Svc.ListAudit(w.Ctx, w.admin, w.net.ID, service.AuditQuery{Action: action, TargetID: w.aM.ID, Limit: 50}))
	}
	flag := func(by domain.Actor, v bool, why string) error {
		return w.Svc.SetDefaultFlag(w.Ctx, by, w.net.ID, w.aM.ID, v, why)
	}

	// Refusals write no event.
	wantCode(t, flag(w.admin, true, ""), domain.ErrValidation)
	wantCode(t, flag(w.b, true, "not an administrator"), domain.ErrForbidden)
	wantCode(t, flag(w.admin, false, "nothing to clear"), domain.ErrInvalidState)
	if n := len(events(domain.ActDefaultFlagSet)) + len(events(domain.ActDefaultFlagCleared)); n != 0 {
		t.Fatalf("refused flag changes wrote %d events", n)
	}

	const setWhy, clearWhy = "repayment plan missed", "repayment plan agreed"
	tu.Must(0, flag(w.admin, true, setWhy))
	set := events(domain.ActDefaultFlagSet)
	if len(set) != 1 {
		t.Fatalf("setting the flag wrote %d %s events, want 1", len(set), domain.ActDefaultFlagSet)
	}
	e := set[0]
	if e.ActorType != domain.ActorAdmin || e.ActorID != w.adminM.ID || e.NetworkID != w.net.ID || e.TargetType != "member" || e.TargetID != w.aM.ID {
		t.Errorf("set event %+v: actor, network or target wrong", e)
	}
	if e.Reason != setWhy || !strings.Contains(e.SummaryBefore, `"default_flag":false`) || !strings.Contains(e.SummaryAfter, `"default_flag":true`) {
		t.Errorf("set event reason %q, summaries %q -> %q", e.Reason, e.SummaryBefore, e.SummaryAfter)
	}
	if len(e.SubjectIDs) != 1 || e.SubjectIDs[0] != w.aM.ID {
		t.Errorf("set event subjects %v, want the member", e.SubjectIDs)
	}
	wantCode(t, flag(w.admin, true, "again"), domain.ErrInvalidState) // already set: still one event
	if n := len(events(domain.ActDefaultFlagSet)); n != 1 {
		t.Fatalf("a repeated set wrote %d events in all, want 1", n)
	}

	tu.Must(0, flag(w.admin, false, clearWhy))
	cleared := events(domain.ActDefaultFlagCleared)
	if len(cleared) != 1 {
		t.Fatalf("clearing the flag wrote %d %s events, want 1", len(cleared), domain.ActDefaultFlagCleared)
	}
	c := cleared[0]
	if c.ActorType != domain.ActorAdmin || c.ActorID != w.adminM.ID || c.TargetID != w.aM.ID || c.Reason != clearWhy ||
		!strings.Contains(c.SummaryBefore, `"default_flag":true`) || !strings.Contains(c.SummaryAfter, `"default_flag":false`) {
		t.Errorf("clear event %+v", c)
	}
	if n := len(events(domain.ActDefaultFlagSet)); n != 1 {
		t.Errorf("clearing changed the set events to %d", n)
	}
	// No ledger effect at any point.
	if got := w.ledgerState(t); got != ledger {
		t.Errorf("the default flag moved the ledger: %s -> %s", ledger, got)
	}
	if got := w.balance(w.a).Balance; got != balance {
		t.Errorf("balance %d -> %d", balance, got)
	}
}
