package service_test

import (
	"testing"
	"time"

	"github.com/djshellshoxxx/circula/internal/domain"
	"github.com/djshellshoxxx/circula/internal/service"
	tu "github.com/djshellshoxxx/circula/internal/testutil"
)

// DOM-025: setting and clearing the default flag each write one audit event
// naming the member and the reason, and post no entry and change no balance.
func TestDOM025DefaultFlagAuditEvents(t *testing.T) {
	w := newWorld(t, nil)
	w.Trade(w.net.ID, w.a, w.b, w.aM, w.bM, 700)
	balBefore, entriesBefore := w.balance(w.a).Balance, countRows(t, w.Env, "entries")

	tu.Must(0, w.Svc.SetDefaultFlag(w.Ctx, w.admin, w.net.ID, w.aM.ID, true, "missed settlement"))
	w.Clock.Advance(time.Hour)
	tu.Must(0, w.Svc.SetDefaultFlag(w.Ctx, w.admin, w.net.ID, w.aM.ID, false, "settled outside"))

	var set, cleared []*domain.AuditEvent
	for _, e := range tu.Must(w.Svc.ListAudit(w.Ctx, w.admin, w.net.ID, service.AuditQuery{TargetID: w.aM.ID, Limit: 100})) {
		switch e.Action {
		case domain.ActDefaultFlagSet:
			set = append(set, e)
		case domain.ActDefaultFlagCleared:
			cleared = append(cleared, e)
		}
	}
	if len(set) != 1 || len(cleared) != 1 {
		t.Fatalf("audit events: %d set, %d cleared", len(set), len(cleared))
	}
	if set[0].Reason != "missed settlement" || cleared[0].Reason != "settled outside" ||
		set[0].ActorID != w.adminM.ID || cleared[0].ActorID != w.adminM.ID ||
		set[0].TargetType != "member" || !cleared[0].OccurredAt.After(set[0].OccurredAt) {
		t.Errorf("event content: %+v / %+v", set[0], cleared[0])
	}
	if set[0].SummaryAfter == cleared[0].SummaryAfter {
		t.Errorf("set and cleared events record the same state: %q", set[0].SummaryAfter)
	}
	if got := w.balance(w.a).Balance; got != balBefore || countRows(t, w.Env, "entries") != entriesBefore {
		t.Errorf("default flag changed the ledger: balance %d -> %d", balBefore, got)
	}
	// A refused repeat (flag already clear) writes no further event.
	wantCode(t, w.Svc.SetDefaultFlag(w.Ctx, w.admin, w.net.ID, w.aM.ID, false, "again"), domain.ErrInvalidState)
	n := 0
	for _, e := range tu.Must(w.Svc.ListAudit(w.Ctx, w.admin, w.net.ID, service.AuditQuery{TargetID: w.aM.ID, Limit: 100})) {
		if e.Action == domain.ActDefaultFlagCleared {
			n++
		}
	}
	if n != 1 {
		t.Errorf("refused repeat wrote an event: %d cleared events", n)
	}
}

// QA-022 (network default limit): a reduction is announced to members at once
// and takes effect only after the notice period, on the injected clock.
func TestQA022DefaultLimitReductionNoticeBeforeEffect(t *testing.T) {
	w := newWorld(t, func(p *domain.Policy) { p.DefaultCreditLimit = 5000 })
	announced := w.Clock.Now()
	tu.Must(w.setPolicy(func(p *domain.Policy) { p.DefaultCreditLimit = 1000 }, nil, ""))

	if !hasNotifKind(w.notifKinds(w.a), service.NotifPolicyNotice) {
		t.Fatal("member not told when the reduction was announced")
	}
	dates := w.notificationDates(w.a, service.NotifPolicyNotice)
	eff := dates[domain.NoticePolicyEffective]
	if eff == nil || !eff.At.Equal(announced.AddDate(0, 0, 14)) {
		t.Fatalf("announced effective date = %+v", eff)
	}
	if got := w.balance(w.a).CreditLimit; got != 5000 {
		t.Fatalf("limit before the notice has run = %d", got)
	}
	w.Clock.Advance(14*24*time.Hour - time.Minute)
	if got := w.balance(w.a).CreditLimit; got != 5000 {
		t.Fatalf("limit one minute before the effective date = %d", got)
	}
	w.Clock.Advance(2 * time.Minute)
	if got := w.balance(w.a).CreditLimit; got != 1000 {
		t.Fatalf("limit after the effective date = %d", got)
	}
}

// QA-022 (per-member limit): documents what is built. The reduction takes
// effect at once, in the same unit of work as the member's inbox notice, so
// the member is told at the moment of effect, not before it. The scenario
// text "notice to member before effect" is therefore met only for the network
// default limit (GOV-003), not for per-member overrides; see the status row.
func TestQA022MemberLimitReductionNoticeAndEffect(t *testing.T) {
	w := newWorld(t, func(p *domain.Policy) { p.DefaultCreditLimit = 5000 })
	w.Trade(w.net.ID, w.a, w.b, w.aM, w.bM, 4000)
	before := w.balance(w.a).Balance
	low := int64(1000)
	changed := w.Clock.Now()
	tu.Must(0, w.Svc.SetCreditLimit(w.Ctx, w.admin, w.net.ID, service.SetLimitInput{MemberID: w.aM.ID, Limit: &low, Reason: "risk"}))

	if got := w.balance(w.a); got.CreditLimit != 1000 || got.Balance != before {
		t.Fatalf("reduction not effective at once or balance moved: %+v", got)
	}
	var notice time.Time
	for _, n := range tu.Must(w.Svc.ListNotifications(w.Ctx, w.a, w.net.ID, service.NotificationQuery{})) {
		if n.Kind == service.NotifAdminLimit {
			notice = n.CreatedAt
		}
	}
	if notice.IsZero() || !notice.Equal(changed) {
		t.Fatalf("notice time %v, change time %v: want the same instant", notice, changed)
	}
	_, err := w.propose(w.a, w.bM, service.ProposerPays, 1)
	wantCode(t, err, domain.ErrInsufficientCredit)
	var logged bool
	for _, e := range tu.Must(w.Svc.ListAudit(w.Ctx, w.admin, w.net.ID, service.AuditQuery{Action: domain.ActLimitChanged, Limit: 10})) {
		logged = logged || (e.Reason == "risk" && e.TargetType == "account")
	}
	if !logged {
		t.Error("limit change not in the change log")
	}
}
