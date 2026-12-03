package service_test

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/djshellshoxxx/circula/internal/domain"
	"github.com/djshellshoxxx/circula/internal/service"
	tu "github.com/djshellshoxxx/circula/internal/testutil"
)

// signalWorld is a network with signals on and low thresholds, one signal
// about ana (velocity, 4 proposals) and a second administrator and a reviewer.
type signalWorld struct {
	*world
	admin2, rev domain.Actor
	admin2M     *domain.Member
	revM        *domain.Member
	sigID       string
}

func newSignalWorld(t *testing.T) *signalWorld {
	t.Helper()
	w := newWorld(t, lowSignalThresholds)
	sw := &signalWorld{world: w}
	sw.admin2, sw.admin2M = w.Member(w.admin, w.net, "admin2@example.org")
	tu.Must(0, w.Svc.AssignRole(w.Ctx, w.admin, w.net.ID, sw.admin2M.ID, domain.RoleAdmin))
	sw.rev, sw.revM = w.Member(w.admin, w.net, "rev@example.org")
	tu.Must(0, w.Svc.AssignRole(w.Ctx, w.admin, w.net.ID, sw.revM.ID, domain.RoleReviewer))
	w.atPeriodStart(t, time.Hour)
	for i := 0; i < 4; i++ {
		w.proposeSmall(t, w.a, w.bM)
	}
	rows := signalRows(t, w.Env, w.net.ID)
	if len(rows) != 1 {
		t.Fatalf("fixture signals %+v", rows)
	}
	sw.sigID = rows[0].ID
	return sw
}

func (sw *signalWorld) resolve(by domain.Actor, id, outcome, reason, key string) (*service.ActivitySignalView, error) {
	return sw.Svc.ResolveActivitySignal(sw.Ctx, by, sw.net.ID, service.ResolveSignalInput{SignalID: id, Outcome: outcome,
		Reason: reason, IdempotencyKey: key})
}

// SEC-026 owner decision 1: a network starts with signals off. Ordinary use,
// and a burst far above the recommended thresholds, raise nothing until an
// administrator enables them.
func TestSEC026ShipsDefaultOff(t *testing.T) {
	if domain.DefaultPolicy().ActivitySignalsEnabled {
		t.Fatal("the default policy enables activity signals")
	}
	w := newWorld(t, nil) // the policy a new network gets unless it is changed
	for i := 0; i <= domain.DefaultVelocitySignalProposals+2; i++ {
		w.proposeSmall(t, w.a, w.bM)
	}
	if got := signalRows(t, w.Env, w.net.ID); len(got) != 0 {
		t.Fatalf("a default network raised %+v", got)
	}
}

// SEC-026 owner decision 1: the thresholds are bounds-checked on every policy
// change, and each change is audited as policy.changed with the signal keys.
func TestSEC026ThresholdBoundsAndAudit(t *testing.T) {
	w := newWorld(t, nil)
	change := func(mod func(*domain.Policy)) error {
		pol := tu.Must(w.Svc.GetNetwork(w.Ctx, w.admin, w.net.ID)).Policy
		mod(&pol)
		_, err := w.Svc.UpdatePolicy(w.Ctx, w.admin, w.net.ID, service.PolicyChange{Policy: pol, Reason: "tune", IdempotencyKey: w.Key()})
		return err
	}
	for name, mod := range map[string]func(*domain.Policy){
		"velocity proposals zero":    func(p *domain.Policy) { p.VelocitySignalProposals = 0 },
		"velocity proposals too big": func(p *domain.Policy) { p.VelocitySignalProposals = domain.MaxSignalThreshold + 1 },
		"velocity window zero":       func(p *domain.Policy) { p.VelocitySignalWindowMinutes = 0 },
		"velocity window too long":   func(p *domain.Policy) { p.VelocitySignalWindowMinutes = domain.MaxVelocityWindowMinutes + 1 },
		"reciprocal trades zero":     func(p *domain.Policy) { p.ReciprocalSignalTrades = 0 },
		"reciprocal window zero":     func(p *domain.Policy) { p.ReciprocalSignalWindowDays = 0 },
		"reciprocal window too long": func(p *domain.Policy) { p.ReciprocalSignalWindowDays = domain.MaxReciprocalWindowDays + 1 },
	} {
		if err := change(mod); domain.CodeOf(err) != domain.CodeValidation {
			t.Errorf("%s: %v, want a validation error", name, err)
		}
	}
	if err := change(func(p *domain.Policy) {
		p.ActivitySignalsEnabled, p.VelocitySignalProposals = true, domain.MaxSignalThreshold
	}); err != nil {
		t.Fatal(err)
	}
	var changed *domain.AuditEvent
	for _, ev := range tu.Must(w.Svc.ListAudit(w.Ctx, w.admin, w.net.ID, service.AuditQuery{Limit: 500})) {
		if ev.Action == domain.ActPolicyChanged {
			changed = ev
		}
	}
	if changed == nil || !strings.Contains(changed.SummaryAfter, "activity_signals_enabled") ||
		!strings.Contains(changed.SummaryAfter, "velocity_signal_proposals") {
		t.Fatalf("policy.changed does not record the signal settings: %+v", changed)
	}
	logged := tu.Must(w.Svc.PolicyLog(w.Ctx, w.a, w.net.ID)) // the members' rules log (GOV-002)
	if len(logged) == 0 || logged[0].Changes["activity_signals_enabled"] != true {
		t.Fatalf("the members' change log lacks the signal settings: %+v", logged)
	}
}

// SEC-026 owner decision 4: an administrator or reviewer not named in the
// signal resolves it with a required outcome and reason; it is audited
// without member subjects and without the reason text, idempotent for the same
// key, and refused with a conflict the second time.
func TestSEC026ResolveSignal(t *testing.T) {
	sw := newSignalWorld(t)
	// Required fields.
	for name, c := range map[string]struct{ outcome, reason string }{
		"no outcome": {"", "ok"}, "bad outcome": {"dismissed", "ok"}, "no reason": {domain.SignalNoAction, "  "},
		"reason too long": {domain.SignalNoAction, strings.Repeat("x", domain.MaxSignalReason+1)},
	} {
		if _, err := sw.resolve(sw.admin, sw.sigID, c.outcome, c.reason, sw.Key()); domain.CodeOf(err) != domain.CodeValidation {
			t.Errorf("%s: %v, want a validation error", name, err)
		}
	}
	// Who may not.
	for name, c := range map[string]struct {
		by   domain.Actor
		want domain.Code
	}{
		"plain member (the one named)": {sw.a, domain.CodeForbidden},
		"plain member":                 {sw.b, domain.CodeForbidden},
		"person of no network":         {sw.Person("nobody@example.org"), domain.CodeNotFound},
	} {
		if _, err := sw.resolve(c.by, sw.sigID, domain.SignalNoAction, "ok", sw.Key()); domain.CodeOf(err) != c.want {
			t.Errorf("%s: %v, want %s", name, err, c.want)
		}
	}
	if _, err := sw.resolve(sw.admin, "not-an-id", domain.SignalNoAction, "ok", sw.Key()); domain.CodeOf(err) != domain.CodeNotFound {
		t.Errorf("unknown signal: %v", err)
	}
	if _, err := sw.resolve(sw.admin, sw.sigID, domain.SignalNoAction, "ok", ""); err == nil {
		t.Error("resolve without an idempotency key accepted")
	}
	// Resolve.
	key := sw.Key()
	v := tu.Must(sw.resolve(sw.rev, sw.sigID, domain.SignalActionTaken, "  suspended the listing  ", key))
	if v.Open() || v.Outcome != domain.SignalActionTaken || v.ResolutionReason != "suspended the listing" ||
		v.ResolvedBy != sw.revM.ID || v.ResolvedByName == "" || !v.ResolvedAt.Equal(sw.Clock.Now()) {
		t.Fatalf("resolved view %+v", v.ActivitySignal)
	}
	// Idempotent replay with the same key and body; a different body is refused.
	again := tu.Must(sw.resolve(sw.rev, sw.sigID, domain.SignalActionTaken, "  suspended the listing  ", key))
	if again.ID != v.ID || again.ResolvedAt != v.ResolvedAt {
		t.Fatalf("replay returned %+v", again.ActivitySignal)
	}
	if _, err := sw.resolve(sw.rev, sw.sigID, domain.SignalNoAction, "other", key); domain.CodeOf(err) != domain.CodeKeyReused {
		t.Errorf("same key, different request: %v", err)
	}
	// A second resolution with a new key conflicts and changes nothing.
	if _, err := sw.resolve(sw.admin, sw.sigID, domain.SignalNoAction, "later", sw.Key()); domain.CodeOf(err) != domain.CodeInvalidState {
		t.Errorf("second resolution: %v, want a conflict", err)
	}
	rows := tu.Must(sw.Svc.ListActivitySignals(sw.Ctx, sw.admin, sw.net.ID, service.ActivitySignalQuery{}))
	if len(rows) != 1 || rows[0].Outcome != domain.SignalActionTaken || rows[0].ResolutionReason != "suspended the listing" {
		t.Fatalf("stored resolution changed: %+v", rows)
	}
	// Status filter.
	for status, want := range map[string]int{"open": 0, "resolved": 1, "": 1} {
		got := tu.Must(sw.Svc.ListActivitySignals(sw.Ctx, sw.admin, sw.net.ID, service.ActivitySignalQuery{Status: status}))
		if len(got) != want {
			t.Errorf("status %q lists %d, want %d", status, len(got), want)
		}
	}
	if _, err := sw.Svc.ListActivitySignals(sw.Ctx, sw.admin, sw.net.ID, service.ActivitySignalQuery{Status: "bogus"}); domain.CodeOf(err) != domain.CodeValidation {
		t.Errorf("unknown status: %v", err)
	}
	// Audit: one event with the outcome; no member subjects, no reason text.
	var ev *domain.AuditEvent
	for _, e := range tu.Must(sw.Svc.ListAudit(sw.Ctx, sw.admin, sw.net.ID, service.AuditQuery{Limit: 500})) {
		if e.Action == domain.ActActivitySignalResolved {
			if ev != nil {
				t.Fatal("more than one resolution event")
			}
			ev = e
		}
	}
	if ev == nil || ev.ActorID != sw.revM.ID || ev.ActorType != domain.ActorReviewer || len(ev.SubjectIDs) != 0 ||
		ev.TargetID != sw.sigID || strings.Contains(ev.SummaryAfter+ev.Reason, "suspended") ||
		!strings.Contains(ev.SummaryAfter, `"outcome":"action-taken"`) {
		t.Fatalf("resolution audit event %+v", ev)
	}
	for _, a := range []domain.Actor{sw.a, sw.b} { // members never see it in their audit view
		for _, e := range tu.Must(sw.Svc.ListAudit(sw.Ctx, a, sw.net.ID, service.AuditQuery{Limit: 500})) {
			if e.Action == domain.ActActivitySignalResolved || e.Action == domain.ActActivitySignalRaised {
				t.Fatalf("a member's audit view shows %s", e.Action)
			}
		}
	}
}

// SEC-026 owner decision 2: a reader named in a signal does not see it and
// cannot resolve it, even as an administrator; the signal is not found.
func TestSEC026NamedAdministratorCannotResolve(t *testing.T) {
	w := newWorld(t, lowSignalThresholds)
	admin2, admin2M := w.Member(w.admin, w.net, "admin2@example.org")
	tu.Must(0, w.Svc.AssignRole(w.Ctx, w.admin, w.net.ID, admin2M.ID, domain.RoleAdmin))
	w.atPeriodStart(t, time.Hour)
	for i := 0; i < 4; i++ {
		w.proposeSmall(t, admin2, w.bM)
	}
	rows := signalRows(t, w.Env, w.net.ID)
	if len(rows) != 1 || rows[0].MemberID != admin2M.ID {
		t.Fatalf("fixture %+v", rows)
	}
	if got := tu.Must(w.Svc.ListActivitySignals(w.Ctx, admin2, w.net.ID, service.ActivitySignalQuery{})); len(got) != 0 {
		t.Fatalf("the named administrator sees %+v", got)
	}
	_, err := w.Svc.ResolveActivitySignal(w.Ctx, admin2, w.net.ID, service.ResolveSignalInput{SignalID: rows[0].ID,
		Outcome: domain.SignalNoAction, Reason: "mine", IdempotencyKey: w.Key()})
	if domain.CodeOf(err) != domain.CodeNotFound {
		t.Fatalf("named administrator resolving: %v, want not-found", err)
	}
	tu.Must(w.Svc.ResolveActivitySignal(w.Ctx, w.admin, w.net.ID, service.ResolveSignalInput{SignalID: rows[0].ID,
		Outcome: domain.SignalNoAction, Reason: "checked", IdempotencyKey: w.Key()}))
}

// SEC-026 owner decision 4: the purge job deletes signals resolved more than 90
// days ago, keeps younger ones and every unresolved signal however old, and
// records one system audit event per run with a count only; a run that deletes
// nothing records nothing.
func TestSEC026PurgeDeletesResolvedSignalsAfterRetention(t *testing.T) {
	sw := newSignalWorld(t)
	// A second, older-resolved signal: ben proposes in a later period.
	oldID := sw.sigID
	tu.Must(sw.resolve(sw.admin, oldID, domain.SignalNoAction, "checked", sw.Key()))
	sw.Clock.Advance(60 * 24 * time.Hour)
	sw.atPeriodStart(t, time.Hour)
	for i := 0; i < 4; i++ {
		sw.proposeSmall(t, sw.b, sw.aM)
	}
	rows := signalRows(t, sw.Env, sw.net.ID)
	if len(rows) != 2 {
		t.Fatalf("fixture %+v", rows)
	}
	var recentID, openID string
	for _, r := range rows {
		if r.ID != oldID {
			recentID = r.ID
		}
	}
	tu.Must(sw.resolve(sw.admin, recentID, domain.SignalNoAction, "checked too", sw.Key()))
	// A third signal stays open for the whole test.
	sw.Clock.Advance(2 * time.Hour)
	sw.atPeriodStart(t, time.Hour)
	for i := 0; i < 4; i++ {
		sw.proposeSmall(t, sw.rev, sw.aM)
	}
	for _, r := range signalRows(t, sw.Env, sw.net.ID) {
		if r.ID != oldID && r.ID != recentID {
			openID = r.ID
		}
	}
	if openID == "" {
		t.Fatal("fixture: no open signal")
	}
	// 91 days after the first resolution only that one is past retention.
	sw.Clock.Advance(31 * 24 * time.Hour)
	rep := tu.Must(sw.Svc.Purge(sw.Ctx))
	if rep.ActivitySignals != 1 {
		t.Fatalf("purged %d signals, want 1", rep.ActivitySignals)
	}
	ids := map[string]bool{}
	for _, r := range signalRows(t, sw.Env, sw.net.ID) {
		ids[r.ID] = true
	}
	if ids[oldID] || !ids[recentID] || !ids[openID] {
		t.Fatalf("after purge: %v (old %s recent %s open %s)", ids, oldID, recentID, openID)
	}
	if again := tu.Must(sw.Svc.Purge(sw.Ctx)); again.ActivitySignals != 0 {
		t.Fatalf("second run purged %d", again.ActivitySignals)
	}
	// One system event with a count only; none for the run that deleted nothing.
	var purged []*domain.AuditEvent
	for _, e := range tu.Must(sw.Svc.ListAudit(sw.Ctx, sw.admin, sw.net.ID, service.AuditQuery{Limit: 500})) {
		if e.Action == domain.ActActivitySignalsPurged {
			purged = append(purged, e)
		}
	}
	if len(purged) != 1 || purged[0].ActorType != domain.ActorSystem || len(purged[0].SubjectIDs) != 0 ||
		!strings.Contains(purged[0].SummaryAfter, `"count":1`) || strings.Contains(purged[0].SummaryAfter+purged[0].Reason, sw.aM.ID) {
		t.Fatalf("purge audit events %+v", purged)
	}
	// Later the second resolved signal goes too; the open one never does.
	sw.Clock.Advance(60 * 24 * time.Hour)
	if rep := tu.Must(sw.Svc.Purge(sw.Ctx)); rep.ActivitySignals != 1 {
		t.Fatalf("later run purged %d, want 1", rep.ActivitySignals)
	}
	sw.Clock.Advance(3650 * 24 * time.Hour)
	tu.Must(sw.Svc.Purge(sw.Ctx))
	if got := signalRows(t, sw.Env, sw.net.ID); len(got) != 1 || got[0].ID != openID {
		t.Fatalf("an unresolved signal must stay: %+v", got)
	}
}

// SEC-026 owner decision 3: signals are not in a member's self-export but are
// in the administrators' full export, so a formal data-access request can be
// answered; a signal naming the exporting administrator is left out of theirs.
func TestSEC026ExportScopes(t *testing.T) {
	sw := newSignalWorld(t)
	tu.Must(sw.resolve(sw.admin, sw.sigID, domain.SignalActionTaken, "looked at the trades", sw.Key()))
	// Self-export of the member the signal names: nothing of signals anywhere.
	for _, format := range []service.ExportFormat{service.FormatCSV, service.FormatJSON} {
		sink := &service.MemSink{}
		man := tu.Must(sw.Svc.Export(sw.Ctx, sw.a, sw.net.ID, service.ExportMine, format, sink))
		for _, f := range man.Files {
			if strings.Contains(f.Name, "signal") {
				t.Errorf("member export lists %s", f.Name)
			}
		}
		for _, name := range sink.Names() {
			body := string(sink.Bytes(name))
			if strings.Contains(body, sw.sigID) || strings.Contains(body, "activity_signals") || strings.Contains(body, "looked at") {
				t.Errorf("member export file %s mentions the signal", name)
			}
		}
	}
	// Administrators' scopes other than full carry no signals; full does.
	for _, scope := range []service.ExportScope{service.ExportLedger, service.ExportMembers, service.ExportAudit} {
		sink := &service.MemSink{}
		tu.Must(sw.Svc.Export(sw.Ctx, sw.admin, sw.net.ID, scope, service.FormatCSV, sink))
		if len(sink.Bytes("activity_signals.csv")) != 0 {
			t.Errorf("%s export has signals", scope)
		}
	}
	// Full export, JSON and CSV.
	sink := &service.MemSink{}
	tu.Must(sw.Svc.Export(sw.Ctx, sw.admin, sw.net.ID, service.ExportFull, service.FormatJSON, sink))
	var doc struct {
		Tables map[string][]map[string]any `json:"tables"`
	}
	if err := json.Unmarshal(sink.Bytes("full.json"), &doc); err != nil {
		t.Fatal(err)
	}
	sig := doc.Tables["activity_signals"]
	if len(sig) != 1 || sig[0]["id"] != sw.sigID || sig[0]["kind"] != "velocity" || sig[0]["member_id"] != sw.aM.ID ||
		sig[0]["outcome"] != "action-taken" || sig[0]["resolution_reason"] != "looked at the trades" ||
		sig[0]["resolved_by"] != sw.adminM.ID || sig[0]["other_member_id"] != "" {
		t.Fatalf("full export signals %+v", sig)
	}
	cs := &service.MemSink{}
	cman := tu.Must(sw.Svc.Export(sw.Ctx, sw.admin, sw.net.ID, service.ExportFull, service.FormatCSV, cs))
	h, rows := readCSV(t, cs, "activity_signals.csv")
	if len(rows) != 1 || rows[0][col(t, h, "id")] != sw.sigID {
		t.Fatalf("csv signals %v %v", h, rows)
	}
	found := false
	for _, f := range cman.Files {
		if f.Name == "activity_signals.csv" && f.Rows == 1 {
			found = true
		}
	}
	if !found {
		t.Errorf("manifest %+v lacks activity_signals.csv with one row", cman.Files)
	}
	// The administrator named in a signal does not get it in their own export.
	w2 := newWorld(t, lowSignalThresholds)
	w2.atPeriodStart(t, time.Hour)
	for i := 0; i < 4; i++ {
		w2.proposeSmall(t, w2.b, w2.aM)
	}
	tu.Must(0, w2.Svc.AssignRole(w2.Ctx, w2.admin, w2.net.ID, w2.bM.ID, domain.RoleAdmin))
	if len(signalRows(t, w2.Env, w2.net.ID)) != 1 {
		t.Fatal("fixture: want one signal naming ben")
	}
	named := &service.MemSink{}
	tu.Must(w2.Svc.Export(w2.Ctx, w2.b, w2.net.ID, service.ExportFull, service.FormatCSV, named))
	if _, rows := readCSV(t, named, "activity_signals.csv"); len(rows) != 0 {
		t.Fatalf("the named administrator's export holds %d signals", len(rows))
	}
	other := &service.MemSink{}
	tu.Must(w2.Svc.Export(w2.Ctx, w2.admin, w2.net.ID, service.ExportFull, service.FormatCSV, other))
	if _, rows := readCSV(t, other, "activity_signals.csv"); len(rows) != 1 {
		t.Fatalf("the other administrator's export holds %d signals", len(rows))
	}
}

// SEC-026 owner decision 5: a failing signal store never fails the trade
// (see also TestSEC026SignalFailureDoesNotBlockTrade). Resolution and purge
// are separate commands and touch no ledger row.
func TestSEC026ResolveAndPurgeLeaveLedgerUntouched(t *testing.T) {
	sw := newSignalWorld(t)
	before := ledgerFingerprint(t, sw.Env, sw.net.ID)
	tu.Must(sw.resolve(sw.admin, sw.sigID, domain.SignalNoAction, "fine", sw.Key()))
	sw.Clock.Advance(100 * 24 * time.Hour)
	tu.Must(sw.Svc.Purge(sw.Ctx))
	if after := ledgerFingerprint(t, sw.Env, sw.net.ID); after != before {
		t.Fatal("resolving or purging a signal changed the ledger")
	}
	if rep := tu.Must(sw.Svc.VerifyLedger(sw.Ctx, sw.admin, sw.net.ID)); !rep.OK {
		t.Fatalf("ledger verification failed: %v", rep.Findings)
	}
}
