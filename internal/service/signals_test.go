package service_test

import (
	"errors"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/djshellshoxxx/circula/internal/domain"
	"github.com/djshellshoxxx/circula/internal/service"
	tu "github.com/djshellshoxxx/circula/internal/testutil"
)

// SEC-026 test thresholds: more than 3 proposals in 60 minutes, more than 2
// completed trades between two members (both directions) in 30 days.
func signalPolicy(p *domain.Policy) {
	p.SignalVelocityThreshold, p.SignalVelocityWindowMinutes = 3, 60
	p.SignalReciprocalThreshold, p.SignalReciprocalWindowDays = 2, 30
}

const (
	velocityWindow   = 60 * time.Minute
	reciprocalWindow = 30 * 24 * time.Hour
)

// toNextWindow moves the injected clock one minute past the start of the next
// fixed window of length win.
func (w *world) toNextWindow(win time.Duration) time.Time {
	now := w.Clock.Now()
	start := service.SignalWindowStart(now, win).Add(win)
	w.Clock.Advance(start.Sub(now) + time.Minute)
	return start
}

func (w *world) proposeN(t *testing.T, from domain.Actor, to *domain.Member, n int) {
	t.Helper()
	for i := 0; i < n; i++ {
		tu.Must(w.propose(from, to, service.ProposerPays, 1))
	}
}

func (w *world) signalsFor(a domain.Actor) []service.ActivitySignalView {
	w.T.Helper()
	return tu.Must(w.Svc.ListActivitySignals(w.Ctx, a, w.net.ID, service.Page{}))
}

func (w *world) runSignals(t *testing.T) int {
	t.Helper()
	return tu.Must(w.Svc.RunActivitySignals(w.Ctx))
}

func signalAudits(t *testing.T, w *world) int {
	t.Helper()
	return count(t, w.Env, `SELECT COUNT(*) FROM audit_events WHERE network_id = ? AND action = ?`, w.net.ID, domain.ActActivitySignal)
}

// SEC-026 acceptance 1: a seeded burst above the velocity threshold raises
// exactly one signal per window (injected clock); a count below or exactly at
// the threshold raises none.
func TestSignalVelocityOnePerWindow(t *testing.T) {
	w := newWorld(t, signalPolicy)
	first := w.toNextWindow(velocityWindow)
	w.proposeN(t, w.a, w.bM, 3) // exactly the threshold
	w.proposeN(t, w.b, w.aM, 2) // below it
	if n := w.runSignals(t); n != 0 {
		t.Fatalf("signals at or below the threshold: %d", n)
	}
	if got := w.signalsFor(w.admin); len(got) != 0 {
		t.Fatalf("listed below the threshold: %+v", got)
	}

	w.Clock.Advance(10 * time.Minute)
	w.proposeN(t, w.a, w.bM, 1) // 4 > 3
	if n := w.runSignals(t); n != 1 {
		t.Fatalf("raised %d, want 1", n)
	}
	w.Clock.Advance(10 * time.Minute)
	w.proposeN(t, w.a, w.bM, 2) // same window, 6 proposals now
	for i := 0; i < 2; i++ {
		if n := w.runSignals(t); n != 0 {
			t.Fatalf("rerun in the same window raised %d more", n)
		}
	}
	got := w.signalsFor(w.admin)
	if len(got) != 1 {
		t.Fatalf("signals = %d, want exactly 1 for the window", len(got))
	}
	s := got[0]
	if s.Kind != service.SignalVelocity || s.MemberID != w.aM.ID || s.OtherMemberID != "" || s.Threshold != 3 || s.Observed != 6 ||
		!s.WindowStart.Equal(first) || !s.WindowEnd.Equal(first.Add(velocityWindow)) || s.MemberName != w.aM.DisplayName {
		t.Fatalf("signal = %+v (window %v)", s, first)
	}
	if !s.UpdatedAt.After(s.CreatedAt) {
		t.Error("observed count rose without a later update time")
	}

	// The next window starts from zero: the old window keeps its one row, and a
	// new burst raises one new signal.
	second := w.toNextWindow(velocityWindow)
	w.proposeN(t, w.a, w.bM, 3)
	if n := w.runSignals(t); n != 0 {
		t.Fatalf("next window at the threshold raised %d", n)
	}
	w.proposeN(t, w.a, w.bM, 1)
	if n := w.runSignals(t); n != 1 {
		t.Fatalf("next window raised %d, want 1", n)
	}
	got = w.signalsFor(w.admin)
	if len(got) != 2 || !got[0].WindowStart.Equal(second) || got[0].Observed != 4 || !got[1].WindowStart.Equal(first) || got[1].Observed != 6 {
		t.Fatalf("signals across windows = %+v", got)
	}
	if n := signalAudits(t, w); n != 2 {
		t.Errorf("activity_signal.raised audit events = %d, want one per new signal", n)
	}
	// Deciders it does not name get one notice per day; the members do not.
	if n := countStr(w.inbox(w.admin), service.NotifActivitySignal); n != 1 {
		t.Errorf("administrator notices = %d, want 1", n)
	}
	if hasKind(w.inbox(w.a), service.NotifActivitySignal) || hasKind(w.inbox(w.b), service.NotifActivitySignal) {
		t.Error("plain members were told about signals")
	}
}

// SEC-026 acceptance 2: a reciprocal pattern above the threshold raises one
// signal and changes no ledger entry; trading in one direction only, or exactly
// at the threshold, raises none; and the signal blocks no later trade.
func TestSignalReciprocalChangesNoLedger(t *testing.T) {
	w := newWorld(t, signalPolicy)
	c, cM := w.Member(w.admin, w.net, "cara@example.org")
	start := w.toNextWindow(reciprocalWindow)
	w.Trade(w.net.ID, w.a, w.b, w.aM, w.bM, 100)
	w.Clock.Advance(24 * time.Hour)
	w.Trade(w.net.ID, w.b, w.a, w.bM, w.aM, 100) // 2 trades, both directions: at the threshold
	for i := 0; i < 3; i++ {
		w.Clock.Advance(time.Hour)
		w.Trade(w.net.ID, c, w.a, cM, w.aM, 100) // 3 trades, one direction only
	}
	if n := w.runSignals(t); n != 0 {
		t.Fatalf("signals at the threshold or one-way: %d", n)
	}

	w.Clock.Advance(24 * time.Hour)
	w.Trade(w.net.ID, w.a, w.b, w.aM, w.bM, 100) // 3 > 2, both directions
	before := tu.Snapshot(t, w.Store.DB())
	balances := map[string]int64{}
	for _, a := range []domain.Actor{w.a, w.b, c} {
		balances[a.PersonID] = w.balance(a).Balance
	}
	if n := w.runSignals(t); n != 1 {
		t.Fatalf("raised %d, want 1", n)
	}
	after := tu.Snapshot(t, w.Store.DB())
	if before.Ledger != after.Ledger {
		t.Fatal("raising a signal changed the ledger")
	}
	allowed := map[string]bool{"activity_signals": true, "audit_events": true, "audit_heads": true, "notifications": true}
	for _, ch := range before.Changed(after) {
		if !allowed[ch] && !strings.HasPrefix(ch, "audit_events (") {
			t.Errorf("raising a signal changed %s", ch)
		}
	}
	for _, a := range []domain.Actor{w.a, w.b, c} {
		if got := w.balance(a).Balance; got != balances[a.PersonID] {
			t.Errorf("balance changed: %d -> %d", balances[a.PersonID], got)
		}
	}
	if rep := tu.Must(w.Svc.VerifyLedger(w.Ctx, w.admin, w.net.ID)); !rep.OK {
		t.Fatalf("ledger inconsistent: %v", rep.Findings)
	}

	got := w.signalsFor(w.admin)
	if len(got) != 1 {
		t.Fatalf("signals = %+v", got)
	}
	pair := []string{w.aM.ID, w.bM.ID}
	sort.Strings(pair)
	s := got[0]
	if s.Kind != service.SignalReciprocal || s.MemberID != pair[0] || s.OtherMemberID != pair[1] || s.Observed != 3 || s.Threshold != 2 ||
		!s.WindowStart.Equal(start) || !s.WindowEnd.Equal(start.Add(reciprocalWindow)) || s.MemberName == "" || s.OtherName == "" {
		t.Fatalf("signal = %+v", s)
	}

	// Signals never block: the same pair trades again, and the rerun only
	// raises the observed count of the same signal.
	if tx := w.Trade(w.net.ID, w.b, w.a, w.bM, w.aM, 100); tx.Status != domain.TxCompleted {
		t.Fatalf("trade after a signal = %s", tx.Status)
	}
	if n := w.runSignals(t); n != 0 {
		t.Fatalf("rerun raised %d", n)
	}
	if got := w.signalsFor(w.admin); len(got) != 1 || got[0].Observed != 4 {
		t.Fatalf("after rerun: %+v", got)
	}
}

// SEC-026 acceptance 3: only the network's administrators and dispute
// reviewers read signals. A plain member is refused, an administrator of
// another network and an outsider get not-found, and nobody sees a signal that
// names them.
func TestSignalVisibility(t *testing.T) {
	w := newWorld(t, signalPolicy)
	rita, ritaM := w.Member(w.admin, w.net, "rita@example.org")
	tu.Must(0, w.Svc.AssignRole(w.Ctx, w.admin, w.net.ID, ritaM.ID, domain.RoleReviewer))
	farAdmin := w.Person("far@example.org")
	far, _ := w.Network(farAdmin, "far", signalPolicy)
	outsider := w.Person("outsider@example.org")
	w.toNextWindow(velocityWindow)

	w.proposeN(t, w.admin, w.aM, 4) // names the administrator only
	if n := w.runSignals(t); n != 1 {
		t.Fatalf("raised %d", n)
	}
	if hasKind(w.inbox(w.admin), service.NotifActivitySignal) {
		t.Error("the administrator was told about a signal that names only them")
	}
	if !hasKind(w.inbox(rita), service.NotifActivitySignal) {
		t.Error("the reviewer was not told")
	}
	if got := w.signalsFor(w.admin); len(got) != 0 {
		t.Fatalf("the administrator sees a signal about themselves: %+v", got)
	}
	if got := w.signalsFor(rita); len(got) != 1 || got[0].MemberID != w.adminM.ID {
		t.Fatalf("reviewer signals = %+v", got)
	}

	w.proposeN(t, w.a, w.bM, 4)
	if n := w.runSignals(t); n != 1 {
		t.Fatalf("raised %d", n)
	}
	if got := w.signalsFor(w.admin); len(got) != 1 || got[0].MemberID != w.aM.ID {
		t.Fatalf("administrator signals = %+v", got)
	}
	// Pages: newest first, one at a time.
	p1 := tu.Must(w.Svc.ListActivitySignals(w.Ctx, rita, w.net.ID, service.Page{Limit: 1}))
	p2 := tu.Must(w.Svc.ListActivitySignals(w.Ctx, rita, w.net.ID, service.Page{Limit: 1, AfterID: p1[0].ID}))
	p3 := tu.Must(w.Svc.ListActivitySignals(w.Ctx, rita, w.net.ID, service.Page{Limit: 1, AfterID: p2[0].ID}))
	if len(p1) != 1 || len(p2) != 1 || len(p3) != 0 || p1[0].MemberID != w.aM.ID || p2[0].MemberID != w.adminM.ID {
		t.Fatalf("pages = %+v / %+v / %+v", p1, p2, p3)
	}
	if _, err := w.Svc.ListActivitySignals(w.Ctx, rita, w.net.ID, service.Page{AfterID: "not an id"}); err == nil {
		t.Error("malformed cursor accepted")
	}

	before := tu.Snapshot(t, w.Store.DB())
	for name, a := range map[string]domain.Actor{"plain member": w.b, "named member": w.a} {
		_, err := w.Svc.ListActivitySignals(w.Ctx, a, w.net.ID, service.Page{})
		if domain.CodeOf(err) != domain.CodeForbidden {
			t.Errorf("%s: err = %v, want forbidden", name, err)
		}
	}
	for name, a := range map[string]domain.Actor{"other network's administrator": farAdmin, "outsider": outsider} {
		_, err := w.Svc.ListActivitySignals(w.Ctx, a, w.net.ID, service.Page{})
		if domain.CodeOf(err) != domain.CodeNotFound {
			t.Errorf("%s: err = %v, want not-found", name, err)
		}
	}
	// The other network has no signals of its own, and its administrator
	// cannot reach ours through it.
	if got := tu.Must(w.Svc.ListActivitySignals(w.Ctx, farAdmin, far.ID, service.Page{})); len(got) != 0 {
		t.Errorf("other network lists %d signals", len(got))
	}
	if ch := before.Changed(tu.Snapshot(t, w.Store.DB())); len(ch) != 0 {
		t.Errorf("reads changed %v", ch)
	}

	// A former reviewer loses access.
	tu.Must(0, w.Svc.RevokeRole(w.Ctx, w.admin, w.net.ID, ritaM.ID, domain.RoleReviewer))
	if _, err := w.Svc.ListActivitySignals(w.Ctx, rita, w.net.ID, service.Page{}); domain.CodeOf(err) != domain.CodeForbidden {
		t.Errorf("revoked reviewer: err = %v", err)
	}
}

// SEC-026: thresholds are network policy, changed through the audited,
// versioned policy path and shown in the members' change log (GOV-002).
func TestSignalThresholdsArePolicy(t *testing.T) {
	w := newWorld(t, nil)
	def := domain.DefaultPolicy()
	if p := w.net.Policy; p.SignalVelocityThreshold != def.SignalVelocityThreshold || p.SignalReciprocalWindowDays != def.SignalReciprocalWindowDays {
		t.Fatalf("new network policy = %+v", p)
	}
	w.Clock.Advance(day)
	pol := w.net.Policy
	pol.SignalVelocityThreshold, pol.SignalVelocityWindowMinutes = 5, 15
	pol.SignalReciprocalThreshold, pol.SignalReciprocalWindowDays = 4, 7
	n := tu.Must(w.Svc.UpdatePolicy(w.Ctx, w.admin, w.net.ID, service.PolicyChange{Policy: pol, Reason: "tune activity signals",
		IdempotencyKey: w.Key()}))
	if n.Policy.SignalVelocityThreshold != 5 || n.Policy.SignalVelocityWindowMinutes != 15 || n.Policy.SignalReciprocalThreshold != 4 ||
		n.Policy.SignalReciprocalWindowDays != 7 || n.PolicyVersion != 2 {
		t.Fatalf("policy after change = v%d %+v", n.PolicyVersion, n.Policy)
	}
	if c := count(t, w.Env, `SELECT COUNT(*) FROM audit_events WHERE network_id = ? AND action = ? AND summary_after LIKE '%signal_velocity_threshold%'`,
		w.net.ID, domain.ActPolicyChanged); c != 1 {
		t.Errorf("audited policy changes naming the threshold = %d", c)
	}
	log := tu.Must(w.Svc.PolicyLog(w.Ctx, w.a, w.net.ID))
	if len(log) != 2 || log[0].Changes["signal_reciprocal_window_days"] != 7 || log[0].Previous["signal_reciprocal_window_days"] != def.SignalReciprocalWindowDays {
		t.Fatalf("change log = %+v", log)
	}
	// Bounds: a zero threshold would signal every trade; it is refused.
	pol.SignalVelocityThreshold = 0
	_, err := w.Svc.UpdatePolicy(w.Ctx, w.admin, w.net.ID, service.PolicyChange{Policy: pol, Reason: "off", IdempotencyKey: w.Key()})
	wantCode(t, err, domain.ErrValidation)
	// A plain member cannot change them.
	pol.SignalVelocityThreshold = 9
	_, err = w.Svc.UpdatePolicy(w.Ctx, w.a, w.net.ID, service.PolicyChange{Policy: pol, Reason: "mine", IdempotencyKey: w.Key()})
	wantCode(t, err, domain.ErrForbidden)
}

// SEC-026 bounds of the four policy fields.
func TestSignalPolicyBounds(t *testing.T) {
	cases := []struct {
		name string
		set  func(*domain.Policy, int)
		max  int
	}{
		{"signal_velocity_threshold", func(p *domain.Policy, v int) { p.SignalVelocityThreshold = v }, domain.MaxSignalThreshold},
		{"signal_velocity_window_minutes", func(p *domain.Policy, v int) { p.SignalVelocityWindowMinutes = v }, domain.MaxSignalVelocityWindowMinutes},
		{"signal_reciprocal_threshold", func(p *domain.Policy, v int) { p.SignalReciprocalThreshold = v }, domain.MaxSignalThreshold},
		{"signal_reciprocal_window_days", func(p *domain.Policy, v int) { p.SignalReciprocalWindowDays = v }, domain.MaxSignalReciprocalWindowDays},
	}
	for _, c := range cases {
		for v, ok := range map[int]bool{-1: false, 0: false, 1: true, c.max: true, c.max + 1: false} {
			p := domain.DefaultPolicy()
			c.set(&p, v)
			err := p.Validate()
			if (err == nil) != ok {
				t.Errorf("%s = %d: err = %v", c.name, v, err)
			}
			var de *domain.Error
			if err != nil && (!errors.As(err, &de) || len(de.Fields) != 1 || de.Fields[0].Field != c.name) {
				t.Errorf("%s = %d: error does not name the field: %+v", c.name, v, de)
			}
		}
	}
}

// SEC-026 / SEC-018: erasing a member a signal names keeps the signal (it holds
// ids and counts only) and leaves no trace of the member's name or login.
func TestSignalSurvivesErasurePseudonymously(t *testing.T) {
	w := newWorld(t, signalPolicy)
	const name = "Ana Signalsubject"
	if _, err := w.Store.DB().Exec(`UPDATE members SET display_name = ? WHERE network_id = ? AND id = ?`, name, w.net.ID, w.aM.ID); err != nil {
		t.Fatal(err)
	}
	w.toNextWindow(velocityWindow)
	w.proposeN(t, w.a, w.bM, 4)
	if n := w.runSignals(t); n != 1 {
		t.Fatalf("raised %d", n)
	}
	if got := w.signalsFor(w.admin); len(got) != 1 || got[0].MemberName != name {
		t.Fatalf("before erasure: %+v", got)
	}
	w.depart(w.admin, w.aM) // cancels the open proposals; the signal stays
	if n := w.runSignals(t); n != 0 {
		t.Fatalf("rerun after departure raised %d", n)
	}
	rep := tu.Must(w.Svc.AnonymiseMember(w.Ctx, domain.SystemActor("cli"), w.net.ID, w.aM.ID, "erasure request"))
	got := w.signalsFor(w.admin)
	if len(got) != 1 || got[0].MemberID != w.aM.ID || got[0].MemberName != rep.DisplayName || !strings.HasPrefix(got[0].MemberName, "Former member") {
		t.Fatalf("after erasure: %+v", got)
	}
	for _, needle := range []string{name, anaLogin} {
		if hits := dbMatches(t, w.Store.DB(), needle); len(hits) > 0 {
			t.Errorf("%q still found in %v", needle, hits)
		}
	}
	// The job keeps working with the departed member: no new signal, no error.
	if n := w.runSignals(t); n != 0 {
		t.Fatalf("rerun after erasure raised %d", n)
	}
}

// SEC-026: frozen and closed networks are skipped; the job raises nothing for
// them and writes nothing.
func TestSignalJobSkipsFrozenAndClosedNetworks(t *testing.T) {
	w := newWorld(t, signalPolicy)
	w.toNextWindow(velocityWindow)
	w.proposeN(t, w.a, w.bM, 4)
	before := tu.Snapshot(t, w.Store.DB())
	w.Svc.FreezeNetwork(w.net.ID, "integrity check")
	if n := w.runSignals(t); n != 0 {
		t.Fatalf("frozen network raised %d", n)
	}
	w.Svc.UnfreezeNetwork(w.net.ID)
	if _, err := w.Store.DB().Exec(`UPDATE networks SET status = 'closed' WHERE id = ?`, w.net.ID); err != nil {
		t.Fatal(err)
	}
	if n := w.runSignals(t); n != 0 {
		t.Fatalf("closed network raised %d", n)
	}
	after := tu.Snapshot(t, w.Store.DB())
	if ch := before.Changed(after); len(ch) != 1 || ch[0] != "networks" {
		t.Fatalf("job wrote to a skipped network: %v", ch)
	}
}
