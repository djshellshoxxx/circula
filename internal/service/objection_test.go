package service_test

import (
	"strings"
	"testing"
	"time"

	"github.com/djshellshoxxx/circula/internal/domain"
	"github.com/djshellshoxxx/circula/internal/service"
	tu "github.com/djshellshoxxx/circula/internal/testutil"
)

// announce schedules an adverse change (lower default credit limit) with the
// default 14-day notice and returns its version and effective instant.
func (w *world) announce(t *testing.T) (int, time.Time) {
	t.Helper()
	tu.Must(w.setPolicy(func(p *domain.Policy) { p.DefaultCreditLimit = 1000 }, nil, ""))
	log := tu.Must(w.Svc.PolicyLog(w.Ctx, w.a, w.net.ID))
	if !log[0].Pending {
		t.Fatalf("change not pending: %+v", log[0])
	}
	return log[0].Version, log[0].EffectiveAt
}

func (w *world) object(a domain.Actor, version int, reason string) error {
	_, err := w.Svc.ObjectToPolicyChange(w.Ctx, a, w.net.ID, service.ObjectionInput{Version: version, Reason: reason})
	return err
}

// GOV-006 / GOV-016: an objection is recorded, administrators are told and can
// read it, it is audited without its text, and it never stops the change.
func TestPolicyObjectionRecordedAndNeverBlocks(t *testing.T) {
	w := newWorld(t, func(p *domain.Policy) { p.DefaultCreditLimit = 5000 })
	v, eff := w.announce(t)

	noErr(t, w.object(w.a, v, "  Too sudden for my harvest season.  "))
	noErr(t, w.object(w.b, v, "I rely on the old limit."))

	if !hasKind(w.inbox(w.admin), service.NotifPolicyObjection) {
		t.Error("administrator not told")
	}
	if hasKind(w.inbox(w.a), service.NotifPolicyObjection) {
		t.Error("an ordinary member was told of another member's objection")
	}
	acts := auditActions(w)
	n := 0
	for _, a := range acts {
		if a == service.ActPolicyObjectionRec {
			n++
		}
	}
	if n != 2 {
		t.Fatalf("audit events = %d, want 2 (%v)", n, acts)
	}
	for _, e := range tu.Must(w.Svc.ListAudit(w.Ctx, w.admin, w.net.ID, service.AuditQuery{Limit: 200})) {
		if e.Action == service.ActPolicyObjectionRec && (strings.Contains(e.SummaryAfter, "harvest") || strings.Contains(e.SummaryAfter, "old limit")) {
			t.Fatalf("audit carries the objection text: %s", e.SummaryAfter)
		}
	}
	for _, nt := range tu.Must(w.Svc.ListNotifications(w.Ctx, w.admin, w.net.ID, service.NotificationQuery{})) {
		if nt.Kind == service.NotifPolicyObjection && (strings.Contains(nt.Body, "harvest") || strings.Contains(nt.Body, "old limit")) {
			t.Fatalf("notice carries the objection text: %s", nt.Body)
		}
	}

	// Administrator sees both with names; a member sees only their own.
	all := tu.Must(w.Svc.PolicyObjections(w.Ctx, w.admin, w.net.ID, v, service.Page{}))
	if len(all) != 2 || all[0].Reason != "Too sudden for my harvest season." || all[0].MemberName == "" {
		t.Fatalf("admin view = %+v", all)
	}
	mine := tu.Must(w.Svc.PolicyObjections(w.Ctx, w.a, w.net.ID, v, service.Page{}))
	if len(mine) != 1 || mine[0].MemberID != w.aM.ID {
		t.Fatalf("member view = %+v", mine)
	}
	if other := tu.Must(w.Svc.PolicyObjections(w.Ctx, w.a, w.net.ID, v+1, service.Page{})); len(other) != 0 {
		t.Fatalf("other version = %+v", other)
	}

	// The change still takes effect at its announced instant.
	w.Clock.Advance(eff.Sub(w.Clock.Now()))
	if n := tu.Must(w.Svc.GetNetwork(w.Ctx, w.a, w.net.ID)); n.Policy.DefaultCreditLimit != 1000 || n.PolicyVersion != v {
		t.Fatalf("objections blocked the change: limit %d version %d", n.Policy.DefaultCreditLimit, n.PolicyVersion)
	}
	if again := tu.Must(w.Svc.PolicyObjections(w.Ctx, w.admin, w.net.ID, v, service.Page{})); len(again) != 2 {
		t.Fatalf("objections lost after the change took effect: %d", len(again))
	}
}

// GOV-006: what an objection is refused for.
func TestPolicyObjectionRefusals(t *testing.T) {
	w := newWorld(t, func(p *domain.Policy) { p.DefaultCreditLimit = 5000 })
	v, eff := w.announce(t)

	wantCode(t, w.object(w.a, v, ""), domain.ErrValidation)
	wantCode(t, w.object(w.a, v, " \n\t "), domain.ErrValidation)
	wantCode(t, w.object(w.a, v, "bad\x00text"), domain.ErrValidation)
	wantCode(t, w.object(w.a, v, strings.Repeat("é", 2001)), domain.ErrValidation)
	for _, bad := range []string{"\u202eabc", "a\u200bb", "a\ufeffb", "a\u2028b", "a\u2066b"} {
		wantCode(t, w.object(w.a, v, bad), domain.ErrValidation)
	}
	wantCode(t, w.object(w.a, 0, "x"), domain.ErrValidation)
	wantCode(t, w.object(w.a, v+5, "x"), domain.ErrNotFound)
	wantCode(t, w.object(w.a, 1, "x"), domain.ErrInvalidState) // already in force
	if got := tu.Must(w.Svc.PolicyObjections(w.Ctx, w.admin, w.net.ID, 0, service.Page{})); len(got) != 0 {
		t.Fatalf("a refused objection was stored: %+v", got)
	}

	// A person with no membership and another network's version: refused, nothing stored, no audit event.
	pend := w.Person("pending@example.org")
	other, _ := w.Network(w.admin, "other", nil)
	audits := countRows(t, w.Env, "audit_events")
	if err := w.object(pend, v, "x"); err == nil {
		t.Fatal("a person with no membership objected")
	}
	if _, err := w.Svc.ObjectToPolicyChange(w.Ctx, w.a, other.ID, service.ObjectionInput{Version: v, Reason: "x"}); err == nil {
		t.Fatal("objected in a network the member does not belong to")
	}
	if _, err := w.Svc.ObjectToPolicyChange(w.Ctx, w.admin, other.ID, service.ObjectionInput{Version: v, Reason: "x"}); domain.CodeOf(err) != domain.CodeNotFound {
		t.Fatalf("version of another network = %v", err)
	}
	if got := countRows(t, w.Env, "audit_events"); got != audits {
		t.Fatalf("refusals wrote %d audit events", got-audits)
	}

	// The longest allowed reason, with line breaks, is accepted, once only.
	noErr(t, w.object(w.a, v, strings.Repeat("é", 1990)+"\r\nline two"))
	wantCode(t, w.object(w.a, v, "again"), domain.ErrInvalidState)

	// A person who is not a member of the network, and a departed member.
	stranger := w.Person("stranger@example.org")
	if err := w.object(stranger, v, "x"); err == nil {
		t.Fatal("a non-member objected")
	}
	tu.Must(w.Svc.DepartMember(w.Ctx, w.admin, w.net.ID, service.DepartInput{MemberID: w.bM.ID, ReasonCode: domain.RemovalRuleBreach, Reason: "x"}))
	wantCode(t, w.object(w.b, v, "x"), domain.ErrForbidden)

	// Suspended members are still members and may object.
	c, cM := w.Member2(w.admin, "cy@example.org")
	noErr(t, w.Svc.SuspendMember(w.Ctx, w.admin, w.net.ID, cM.ID, "pause"))
	noErr(t, w.object(c, v, "suspended but affected"))

	// A non-administrator never lists another member's objections.
	if got := tu.Must(w.Svc.PolicyObjections(w.Ctx, c, w.net.ID, v, service.Page{})); len(got) != 1 || got[0].MemberID != cM.ID {
		t.Fatalf("member saw %+v", got)
	}

	// Last instant of the notice period: accepted. The effective instant: refused.
	w.Clock.Advance(eff.Sub(w.Clock.Now()) - time.Millisecond)
	d, _ := w.Member2(w.admin, "dee@example.org")
	noErr(t, w.object(d, v, "one millisecond to go"))
	w.Clock.Advance(time.Millisecond)
	e, _ := w.Member2(w.admin, "eve@example.org")
	wantCode(t, w.object(e, v, "exactly at the effective instant"), domain.ErrInvalidState)
}

// GOV-006: a cancelled (withdrawn) change cannot be objected to.
func TestPolicyObjectionRefusedForWithdrawnChange(t *testing.T) {
	w := newWorld(t, func(p *domain.Policy) { p.DefaultCreditLimit = 5000 })
	v, _ := w.announce(t)
	tu.Must(w.setPolicy(func(p *domain.Policy) {}, nil, "")) // same values as in force: cancels
	wantCode(t, w.object(w.a, v, "too late"), domain.ErrInvalidState)
}

// GOV-006: erasure empties the objection text, keeps the record; the member's
// own export lists their objections and nobody else's.
func TestPolicyObjectionExportAndErasure(t *testing.T) {
	w := newWorld(t, func(p *domain.Policy) { p.DefaultCreditLimit = 5000 })
	v, _ := w.announce(t)
	noErr(t, w.object(w.a, v, "Ana's private worry"))
	noErr(t, w.object(w.b, v, "Ben's private worry"))

	sink := &service.MemSink{}
	tu.Must(w.Svc.Export(w.Ctx, w.a, w.net.ID, service.ExportMine, service.FormatCSV, sink))
	h, rows := readCSV(t, sink, "policy_objections.csv")
	if len(rows) != 1 || rows[0][col(t, h, "reason")] != "Ana's private worry" {
		t.Fatalf("member export = %v %v", h, rows)
	}
	if strings.Contains(string(sink.Bytes("policy_objections.csv")), "Ben") {
		t.Fatal("another member's objection is in the export")
	}
	full := &service.MemSink{}
	tu.Must(w.Svc.Export(w.Ctx, w.admin, w.net.ID, service.ExportFull, service.FormatCSV, full))
	if _, rows := readCSV(t, full, "policy_objections.csv"); len(rows) != 2 {
		t.Fatalf("full export rows = %d", len(rows))
	}

	tu.Must(w.Svc.DepartMember(w.Ctx, w.admin, w.net.ID, service.DepartInput{MemberID: w.aM.ID, ReasonCode: domain.RemovalRuleBreach, Reason: "x"}))
	if rep := tu.Must(w.Svc.AnonymiseMember(w.Ctx, w.admin, w.net.ID, w.aM.ID, "requested")); rep.Objections != 1 {
		t.Fatalf("report objections = %d", rep.Objections)
	}
	got := tu.Must(w.Svc.PolicyObjections(w.Ctx, w.admin, w.net.ID, v, service.Page{}))
	if n := tu.Must(w.Svc.PolicyObjectionCount(w.Ctx, w.admin, w.net.ID, v)); n != 2 {
		t.Fatalf("count = %d", n)
	}
	if len(got) != 2 {
		t.Fatalf("record lost: %+v", got)
	}
	for _, o := range got {
		switch o.MemberID {
		case w.aM.ID:
			if o.Reason != "" {
				t.Errorf("erased member's text kept: %q", o.Reason)
			}
		case w.bM.ID:
			if o.Reason != "Ben's private worry" {
				t.Errorf("another member's text changed: %q", o.Reason)
			}
		}
	}
}

// QA-015 / GOV-003: a scheduled change never takes effect before its notice
// period ends, the notice reaches every active member, and the boundary is the
// effective instant itself (injected clock).
func TestQA015NoticePeriodBoundaryAndReach(t *testing.T) {
	w := newWorld(t, func(p *domain.Policy) { p.DefaultCreditLimit = 5000 })
	var late []domain.Actor
	for _, l := range []string{"c@example.org", "d@example.org", "e@example.org"} {
		a, _ := w.Member2(w.admin, l)
		late = append(late, a)
	}
	start := w.Clock.Now()
	v, eff := w.announce(t)
	if !eff.Equal(start.AddDate(0, 0, domain.DefaultNoticeDays)) {
		t.Fatalf("effective %v, announced %v", eff, start)
	}

	// Every active member and the administrator were told, once, with the effective instant.
	for _, a := range append([]domain.Actor{w.admin, w.a, w.b}, late...) {
		kinds := w.notifKinds(a)
		n := 0
		for _, k := range kinds {
			if k == service.NotifPolicyNotice {
				n++
			}
		}
		if n != 1 {
			t.Fatalf("member got %d policy notices: %v", n, kinds)
		}
		d := w.notificationDates(a, service.NotifPolicyNotice)[domain.NoticePolicyEffective]
		if d == nil || !d.At.Equal(eff) {
			t.Fatalf("notice does not carry the effective instant: %+v", d)
		}
	}

	limit := func() int64 {
		return tu.Must(w.Svc.GetNetwork(w.Ctx, w.a, w.net.ID)).Policy.DefaultCreditLimit
	}
	// Never before: now, one day in, and one millisecond before the end.
	for _, until := range []time.Duration{0, 24 * time.Hour, eff.Sub(start) - time.Millisecond} {
		w.Clock.Advance(start.Add(until).Sub(w.Clock.Now()))
		if limit() != 5000 {
			t.Fatalf("change in force %v after announcement, before its notice ended", until)
		}
	}
	// At the effective instant exactly, it is in force.
	w.Clock.Advance(time.Millisecond)
	if !w.Clock.Now().Equal(eff) {
		t.Fatalf("clock %v is not the effective instant %v", w.Clock.Now(), eff)
	}
	if n := tu.Must(w.Svc.GetNetwork(w.Ctx, w.a, w.net.ID)); n.Policy.DefaultCreditLimit != 1000 || n.PolicyVersion != v {
		t.Fatalf("at the effective instant: limit %d version %d", n.Policy.DefaultCreditLimit, n.PolicyVersion)
	}
}
