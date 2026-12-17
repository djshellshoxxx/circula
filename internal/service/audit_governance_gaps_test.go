package service_test

import (
	"strings"
	"testing"
	"time"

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

// QA-022 / GOV-002 / GOV-003 / GOV-019: an administrator reduces a credit limit.
// The network-wide default is reduced after the notice period: the member's inbox
// holds the notice, and the change log lists the pending version, from the day it
// is announced; the old limit applies until the effective instant. At that
// instant the existing negative balance is unchanged, new debits beyond the
// limit are refused, and credit incoming still works.
func TestQA022LimitReductionNoticeReachesMemberBeforeItTakesEffect(t *testing.T) {
	w := newWorld(t, func(p *domain.Policy) { p.DefaultCreditLimit = 5000 })
	w.Trade(w.net.ID, w.a, w.b, w.aM, w.bM, 3000) // a at -3000
	if kinds := w.notifKinds(w.a); hasNotifKind(kinds, service.NotifPolicyNotice) {
		t.Fatalf("a rule notice exists before any change: %v", kinds)
	}

	announced := w.Clock.Now()
	tu.Must(w.setPolicy(func(p *domain.Policy) { p.DefaultCreditLimit = 1000 }, nil, ""))

	// Before the effective instant: the notice is there, the old limit still applies.
	dates := w.notificationDates(w.a, service.NotifPolicyNotice)
	effective := announced.AddDate(0, 0, 14)
	if d := dates[domain.NoticePolicyEffective]; d == nil || !d.At.Equal(effective) {
		t.Fatalf("the member's notice does not carry the effective instant %v: %+v", effective, dates)
	}
	if !w.Clock.Now().Before(effective) {
		t.Fatal("test clock is not before the effective instant")
	}
	log := tu.Must(w.Svc.PolicyLog(w.Ctx, w.a, w.net.ID))
	if len(log) < 2 || !log[0].Pending || log[0].Changes["default_credit_limit"] != int64(1000) || log[0].Previous["default_credit_limit"] != int64(5000) ||
		!log[0].AnnouncedAt.Equal(announced) || !log[0].EffectiveAt.Equal(effective) {
		t.Fatalf("change log entry for the reduction = %+v", log)
	}
	if got := w.balance(w.a); got.CreditLimit != 5000 || got.Balance != -3000 {
		t.Fatalf("before the effective instant: limit %d balance %d, want 5000 and -3000", got.CreditLimit, got.Balance)
	}
	w.Trade(w.net.ID, w.a, w.b, w.aM, w.bM, 1000) // still allowed under the old limit: a at -4000
	w.Clock.Advance(14*24*time.Hour - time.Minute)
	if got := w.balance(w.a).CreditLimit; got != 5000 {
		t.Fatalf("one minute before the effective instant the limit is %d", got)
	}

	// After it: the balance is unchanged, new debits are refused, incoming credit is accepted.
	w.Clock.Advance(2 * time.Minute)
	got := w.balance(w.a)
	if got.CreditLimit != 1000 || got.Balance != -4000 {
		t.Fatalf("after the effective instant: limit %d balance %d, want 1000 and -4000", got.CreditLimit, got.Balance)
	}
	_, err := w.propose(w.a, w.bM, service.ProposerPays, 1)
	wantCode(t, err, domain.ErrInsufficientCredit)
	w.Trade(w.net.ID, w.b, w.a, w.bM, w.aM, 500)
	if got := w.balance(w.a).Balance; got != -3500 {
		t.Errorf("incoming credit after the reduction left balance %d, want -3500", got)
	}
}

// QA-022 / SEC-012: a reduction of one member's limit (the per-member override) takes
// effect at once, as the code stands, and the member gets the fixed-text inbox
// notice in the same unit of work, with the reason withheld. The member's own
// audit trail shows the effective limit before and after. A reduction with no
// notice period is a gap against the scenario's "notice before effect": it
// is reported, not built here.
func TestQA022MemberLimitReductionNoticeAndChangeLogEntry(t *testing.T) {
	w := newWorld(t, func(p *domain.Policy) { p.DefaultCreditLimit = 5000 })
	w.Trade(w.net.ID, w.a, w.b, w.aM, w.bM, 3000)
	if hasKind(w.inbox(w.a), service.NotifAdminLimit) {
		t.Fatal("a limit notice exists before the change")
	}
	const secret = "SECRET-REASON-TEXT"
	low := int64(1000)
	tu.Must(0, w.Svc.SetCreditLimit(w.Ctx, w.admin, w.net.ID, service.SetLimitInput{MemberID: w.aM.ID, Limit: &low, Reason: secret}))

	if !hasKind(w.inbox(w.a), service.NotifAdminLimit) {
		t.Fatal("the member has no notice of the limit reduction")
	}
	for _, n := range tu.Must(w.Svc.ListNotifications(w.Ctx, w.a, w.net.ID, service.NotificationQuery{})) {
		if n.Kind == service.NotifAdminLimit && (strings.Contains(n.Title+n.Body, secret) || !strings.Contains(n.Body, "Your balance is unchanged")) {
			t.Errorf("limit notice %q / %q: not the fixed text", n.Title, n.Body)
		}
	}
	if got := w.balance(w.a); got.CreditLimit != 1000 || got.Balance != -3000 {
		t.Errorf("limit %d balance %d, want 1000 and -3000", got.CreditLimit, got.Balance)
	}
	_, err := w.propose(w.a, w.bM, service.ProposerPays, 1)
	wantCode(t, err, domain.ErrInsufficientCredit)

	// The member's own change log: the limit change with effective limits before and after, no reason.
	evs := tu.Must(w.Svc.ListAudit(w.Ctx, w.a, w.net.ID, service.AuditQuery{Action: domain.ActLimitChanged}))
	if len(evs) != 1 || !strings.Contains(evs[0].SummaryBefore, `"effective_limit":5000`) || !strings.Contains(evs[0].SummaryAfter, `"effective_limit":1000`) {
		t.Fatalf("member's change log entries = %+v", evs)
	}
	if strings.Contains(evs[0].Reason, secret) {
		t.Errorf("member's change log shows the administrator's reason: %q", evs[0].Reason)
	}
}

// GOV-018 / SEC-011 / DEC-010: a write-off is an administrator adjustment. It is
// refused without a reason, goes to a second administrator above the dual-control
// threshold, and once approved appears in the administrators' change log (with
// the reason) and in the member's own change log and ledger history.
func TestGOV018WriteOffAppearsInChangeLogAndMemberHistory(t *testing.T) {
	d := newDC(t)
	d.Trade(d.net.ID, d.a, d.b, d.aM, d.bM, 5000) // a at -5000, the amount to write off
	const why = "write-off: unrecoverable negative balance"
	request := func(reason string) (*service.AdjustResult, error) {
		return d.Svc.CreateAdjustmentRequest(d.Ctx, d.admin, d.net.ID, service.AdjustInput{MemberID: d.aM.ID, Amount: 5000,
			Direction: service.AdjustCredit, Reason: reason, IdempotencyKey: d.Key()})
	}

	d.refused(t, "write-off without a reason", domain.ErrValidation, func() error { _, err := request(""); return err })
	pending := tu.Must(request(why)).Pending
	if got := d.balance(d.a).Balance; got != -5000 {
		t.Fatalf("balance %d before approval, want -5000", got)
	}
	if evs := tu.Must(d.Svc.ListAudit(d.Ctx, d.a, d.net.ID, service.AuditQuery{Action: domain.ActAdjustment})); len(evs) != 0 {
		t.Fatalf("the member's change log lists %d posted adjustments before approval", len(evs))
	}

	tx := tu.Must(d.Svc.ApproveAdjustment(d.Ctx, d.admin2, d.net.ID, pending.ID))
	if got := d.balance(d.a).Balance; got != 0 {
		t.Fatalf("balance %d after the write-off, want 0", got)
	}

	// Administrators' change log: the posted adjustment with its reason, amount and actor.
	admin := tu.Must(d.Svc.ListAudit(d.Ctx, d.admin, d.net.ID, service.AuditQuery{Action: domain.ActAdjustment}))
	if len(admin) != 1 || admin[0].TargetID != tx.ID || admin[0].Reason != why || admin[0].ActorID != d.admin2M.ID ||
		!strings.Contains(admin[0].SummaryAfter, `"amount":5000`) || !strings.Contains(admin[0].SummaryAfter, `"direction":"credit"`) {
		t.Fatalf("administrators' change log = %+v", admin)
	}
	// The member's own change log: the same event, amount visible, administrator's identity and reason withheld (FR-015).
	own := tu.Must(d.Svc.ListAudit(d.Ctx, d.a, d.net.ID, service.AuditQuery{Action: domain.ActAdjustment}))
	if len(own) != 1 || own[0].TargetID != tx.ID || !strings.Contains(own[0].SummaryAfter, `"amount":5000`) || own[0].ActorID != "" || own[0].Reason != "" {
		t.Fatalf("member's change log = %+v", own)
	}
	// The member's ledger history carries the adjustment as a transaction of kind adjustment.
	var found bool
	for _, row := range tu.Must(d.Svc.ListEntries(d.Ctx, d.a, d.net.ID, service.EntryQuery{})) {
		if row.Tx.ID == tx.ID && row.Tx.Kind == domain.KindAdjustment && row.Entry.Amount == 5000 {
			found = true
		}
	}
	if !found {
		t.Error("the write-off is not in the member's ledger history")
	}
	if rep := tu.Must(d.Svc.VerifyLedger(d.Ctx, d.admin, d.net.ID)); !rep.OK {
		t.Error(rep.Findings)
	}
}
