package api_test

import (
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/djshellshoxxx/circula/internal/domain"
	"github.com/djshellshoxxx/circula/internal/service"
	"github.com/djshellshoxxx/circula/internal/testutil"
)

type signalPage struct {
	Data []struct {
		ID, Kind, MemberID, MemberName string
		OtherMemberID                  *string `json:"other_member_id"`
		ObservedCount                  int     `json:"observed_count"`
		Threshold                      int     `json:"threshold"`
		WindowMinutes                  int     `json:"window_minutes"`
		PeriodStart                    string  `json:"period_start"`
		PeriodEnd                      string  `json:"period_end"`
	} `json:"data"`
	Next *string `json:"next_cursor"`
}

// SEC-026: GET /activity-signals pages with the signed keyset cursor, bound
// to the filter that produced it; the policy route exposes the thresholds to
// administrators and PATCH changes them under the policy rules. Signals of
// another network never appear, and members of it get not-found.
func TestSEC026ActivitySignalsAPI(t *testing.T) {
	w := newWorld(t)
	initialPolicy := w.net.Policy
	initialPolicy.ActivitySignalsEnabled = true
	testutil.Must(w.env.Svc.UpdatePolicy(w.env.Ctx, w.admin, w.net.ID, service.PolicyChange{
		Policy: initialPolicy, Reason: "explicitly enable activity signals", IdempotencyKey: w.env.Key()}))
	burst := func(by domain.Actor, to *domain.Member) {
		for i := 0; i <= domain.DefaultVelocitySignalProposals; i++ {
			testutil.Must(w.env.Svc.ProposeTransaction(w.env.Ctx, by, w.net.ID, service.ProposeInput{CounterpartyID: to.ID,
				Direction: service.ProposerPays, Amount: 1, IdempotencyKey: w.key()}))
		}
	}
	carol, _ := w.env.Member(w.admin, w.net, "carol")
	burst(w.alice, w.bobM)
	burst(w.bob, w.aliceM)
	burst(carol, w.aliceM)
	fran := w.env.Person("fran")
	w.env.Network(fran, "other", nil)
	franT := w.token(fran, domain.ScopeRead)

	var seen []string
	path := "/activity-signals?limit=1"
	for i := 0; i < 5; i++ {
		rec := w.get(w.adminT, path)
		if rec.Code != 200 {
			t.Fatalf("page %d: %d %s", i, rec.Code, rec.Body.String())
		}
		p := decode[signalPage](t, rec)
		for _, s := range p.Data {
			seen = append(seen, s.ID)
			if s.Kind != domain.SignalVelocity || s.OtherMemberID != nil || s.ObservedCount != 21 || s.Threshold != 20 || s.WindowMinutes != 60 {
				t.Errorf("signal %+v", s)
			}
			start, err1 := time.Parse(time.RFC3339, s.PeriodStart)
			end, err2 := time.Parse(time.RFC3339, s.PeriodEnd)
			if err1 != nil || err2 != nil || end.Sub(start) != time.Hour {
				t.Errorf("period %s..%s", s.PeriodStart, s.PeriodEnd)
			}
		}
		if p.Next == nil {
			break
		}
		path = "/activity-signals?limit=1&cursor=" + url.QueryEscape(*p.Next)
	}
	if len(seen) != 3 || seen[0] < seen[1] || seen[1] < seen[2] {
		t.Fatalf("pages returned %v, want three signals newest first", seen)
	}
	first := decode[signalPage](t, w.get(w.adminT, "/activity-signals?limit=1"))
	wantProblem(t, w.get(w.adminT, "/activity-signals?kind=velocity&limit=1&cursor="+url.QueryEscape(*first.Next)), 400, "invalid-cursor")
	wantProblem(t, w.get(w.adminT, "/activity-signals?kind=everything"), 400, "invalid-query")
	wantProblem(t, w.get(w.adminT, "/activity-signals?status=everything"), 400, "invalid-query")
	// The subjects see none of their own signals; plain members are refused.
	testutil.Must(0, w.env.Svc.AssignRole(w.env.Ctx, w.admin, w.net.ID, w.aliceM.ID, domain.RoleReviewer))
	if p := decode[signalPage](t, w.get(w.aliceT, "/activity-signals")); len(p.Data) != 2 {
		t.Fatalf("reviewer alice sees %d signals, want the two not about her", len(p.Data))
	}
	wantProblem(t, w.get(w.bobT, "/activity-signals"), 403, "forbidden")
	// Another network's administrator naming this network gets not-found, and
	// sees only her own network's (empty) list.
	wantProblem(t, w.do(req{method: "GET", path: "/api/v1/activity-signals", token: franT, hdr: map[string]string{"X-Network": "acme"}}), 404, "not-found")
	if p := decode[signalPage](t, w.get(franT, "/activity-signals")); len(p.Data) != 0 {
		t.Fatalf("other network's administrator sees %d signals", len(p.Data))
	}
	wantProblem(t, w.get(w.token(w.env.Person("guest"), domain.ScopeRead), "/activity-signals"), 404, "not-found")

	// Policy: thresholds are visible to administrators and patched like any policy field.
	rec := w.get(w.adminT, "/admin/policy")
	pol := decode[struct {
		Policy map[string]any `json:"policy"`
	}](t, rec)
	for k, want := range map[string]any{"activity_signals_enabled": true, "velocity_signal_proposals": 20.0,
		"velocity_signal_window_minutes": 60.0, "reciprocal_signal_trades": 10.0, "reciprocal_signal_window_days": 30.0} {
		if pol.Policy[k] != want {
			t.Errorf("policy %s = %v, want %v", k, pol.Policy[k], want)
		}
	}
	etag := rec.Header().Get("ETag")
	bad := w.do(req{method: "PATCH", path: "/api/v1/admin/policy", token: w.adminT, hdr: map[string]string{"If-Match": etag},
		body: m{"reason": "tune", "reciprocal_signal_window_days": 366}})
	if p := wantProblem(t, bad, 422, "validation-failed"); len(p.Errors) != 1 || p.Errors[0].Pointer != "/reciprocal_signal_window_days" {
		t.Fatalf("errors %+v", p.Errors)
	}
	ok := w.do(req{method: "PATCH", path: "/api/v1/admin/policy", token: w.adminT, hdr: map[string]string{"If-Match": etag},
		body: m{"reason": "tune", "activity_signals_enabled": false, "velocity_signal_proposals": 50}})
	if ok.Code != 200 {
		t.Fatalf("patch: %d %s", ok.Code, ok.Body.String())
	}
	if n := testutil.Must(w.env.Svc.GetNetwork(w.env.Ctx, w.admin, w.net.ID)); n.Policy.ActivitySignalsEnabled || n.Policy.VelocitySignalProposals != 50 {
		t.Fatalf("patched policy %+v", n.Policy)
	}
	wantProblem(t, w.do(req{method: "PATCH", path: "/api/v1/admin/policy", token: w.aliceT, hdr: map[string]string{"If-Match": "*"},
		body: m{"reason": "x", "activity_signals_enabled": true}}), 403, "forbidden")
}

// SEC-026: POST /activity-signals/{id}/resolve closes a signal with a required
// outcome and reason, once. It needs an idempotency key; a replay returns the
// stored result; a second resolution is 409; plain members are refused; a
// reader named in the signal gets not-found; other networks get not-found.
func TestSEC026ResolveSignalAPI(t *testing.T) {
	w := newWorld(t)
	pol := w.net.Policy
	pol.ActivitySignalsEnabled = true
	testutil.Must(w.env.Svc.UpdatePolicy(w.env.Ctx, w.admin, w.net.ID, service.PolicyChange{
		Policy: pol, Reason: "explicitly enable activity signals", IdempotencyKey: w.env.Key()}))
	for i := 0; i <= domain.DefaultVelocitySignalProposals; i++ {
		testutil.Must(w.env.Svc.ProposeTransaction(w.env.Ctx, w.alice, w.net.ID, service.ProposeInput{CounterpartyID: w.bobM.ID,
			Direction: service.ProposerPays, Amount: 1, IdempotencyKey: w.key()}))
	}
	list := decode[signalPage](t, w.get(w.adminT, "/activity-signals?status=open"))
	if len(list.Data) != 1 {
		t.Fatalf("open signals %+v", list.Data)
	}
	path := "/api/v1/activity-signals/" + list.Data[0].ID + "/resolve"
	post := func(token string, body any, key string) *httptest.ResponseRecorder {
		h := map[string]string{}
		if key != "" {
			h["Idempotency-Key"] = key
		}
		return w.do(req{method: "POST", path: path, token: token, hdr: h, body: body})
	}
	wantProblem(t, post(w.adminT, m{"outcome": "no-action", "reason": "ok"}, ""), 400, "idempotency-key-required")
	wantProblem(t, post(w.adminT, m{"outcome": "dismissed", "reason": "ok"}, "k-1"), 422, "validation-failed")
	wantProblem(t, post(w.adminT, m{"outcome": "no-action", "reason": ""}, "k-2"), 422, "validation-failed")
	wantProblem(t, post(w.adminT, m{"outcome": "no-action"}, "k-3"), 422, "validation-failed")
	bobW := w.token(w.bob, domain.ScopeRead, domain.ScopeWrite)
	aliceW := w.token(w.alice, domain.ScopeRead, domain.ScopeWrite)
	wantProblem(t, post(bobW, m{"outcome": "no-action", "reason": "ok"}, "k-4"), 403, "forbidden")
	wantProblem(t, post(aliceW, m{"outcome": "no-action", "reason": "ok"}, "k-5"), 403, "forbidden")
	wantProblem(t, post(w.token(w.admin, domain.ScopeRead), m{"outcome": "no-action", "reason": "ok"}, "k-5b"), 403, "forbidden")
	// A reviewer named in the signal does not find it.
	testutil.Must(0, w.env.Svc.AssignRole(w.env.Ctx, w.admin, w.net.ID, w.aliceM.ID, domain.RoleReviewer))
	wantProblem(t, post(aliceW, m{"outcome": "no-action", "reason": "ok"}, "k-6"), 404, "not-found")
	fran := w.env.Person("fran")
	w.env.Network(fran, "other", nil)
	franT := w.token(fran, domain.ScopeRead, domain.ScopeWrite)
	wantProblem(t, post(franT, m{"outcome": "no-action", "reason": "ok"}, "k-7"), 404, "not-found")

	rec := post(w.adminT, m{"outcome": "action-taken", "reason": "asked her to slow down"}, "k-8")
	if rec.Code != 200 {
		t.Fatalf("resolve: %d %s", rec.Code, rec.Body.String())
	}
	body := rec.Body.String()
	for _, want := range []string{`"status":"resolved"`, `"outcome":"action-taken"`, `"resolution_reason":"asked her to slow down"`, `"resolved_at":"`} {
		if !strings.Contains(body, want) {
			t.Errorf("resolve body lacks %s: %s", want, body)
		}
	}
	replay := post(w.adminT, m{"outcome": "action-taken", "reason": "asked her to slow down"}, "k-8")
	if replay.Code != 200 || replay.Body.String() != body {
		t.Fatalf("replay: %d %s", replay.Code, replay.Body.String())
	}
	wantProblem(t, post(w.adminT, m{"outcome": "no-action", "reason": "again"}, "k-9"), 409, "invalid-transaction-state")
	if open := decode[signalPage](t, w.get(w.adminT, "/activity-signals?status=open")); len(open.Data) != 0 {
		t.Fatalf("still open: %+v", open.Data)
	}
	if res := decode[signalPage](t, w.get(w.adminT, "/activity-signals?status=resolved")); len(res.Data) != 1 {
		t.Fatalf("resolved: %+v", res.Data)
	}
}

// SEC-026 with A3-F02 / DEC-014: an administrator only through a break-glass
// grant cannot resolve an activity signal, nor replay a cached API resolution
// response after losing a lasting role.
func TestSEC026BreakGlassAdminCannotReplaySignalResolve(t *testing.T) {
	w := newWorld(t)
	pol := w.net.Policy
	pol.ActivitySignalsEnabled = true
	testutil.Must(w.env.Svc.UpdatePolicy(w.env.Ctx, w.admin, w.net.ID, service.PolicyChange{
		Policy: pol, Reason: "explicitly enable activity signals", IdempotencyKey: w.env.Key()}))
	for i := 0; i <= domain.DefaultVelocitySignalProposals; i++ {
		testutil.Must(w.env.Svc.ProposeTransaction(w.env.Ctx, w.alice, w.net.ID, service.ProposeInput{
			CounterpartyID: w.bobM.ID, Direction: service.ProposerPays, Amount: 1, IdempotencyKey: w.key()}))
	}
	list := decode[signalPage](t, w.get(w.adminT, "/activity-signals?status=open"))
	if len(list.Data) != 1 {
		t.Fatalf("open signals %+v", list.Data)
	}
	path := "/api/v1/activity-signals/" + list.Data[0].ID + "/resolve"
	carol, carolM := w.env.Member(w.admin, w.net, "carol")
	testutil.Must(0, w.env.Svc.AssignRole(w.env.Ctx, w.admin, w.net.ID, carolM.ID, domain.RoleReviewer))
	carolT := w.token(carol, domain.ScopeRead, domain.ScopeWrite)

	// While holding a lasting reviewer role, carol resolves the signal and caches the response.
	body := m{"outcome": "no-action", "reason": "checked"}
	rec := w.do(req{method: "POST", path: path, token: carolT, hdr: map[string]string{"Idempotency-Key": "k-bg-replay"}, body: body})
	if rec.Code != 200 {
		t.Fatalf("resolve as lasting reviewer: %d %s", rec.Code, rec.Body.String())
	}

	// Revoke carol's lasting reviewer role and grant temporary break-glass admin only.
	testutil.Must(0, w.env.Svc.RevokeRole(w.env.Ctx, w.admin, w.net.ID, carolM.ID, domain.RoleReviewer))
	sys := domain.SystemActor("ops")
	testutil.Must(w.env.Svc.OpenBreakGlass(w.env.Ctx, sys, service.OpenBreakGlassInput{
		Network: w.net.ID, Operator: "Alice Ops", SecondOperator: "Bob Ops", Reason: "incident 42", TTL: time.Hour}))
	testutil.Must(w.env.Svc.GrantBreakGlassAdmin(w.env.Ctx, sys, service.GrantBreakGlassInput{
		Network: w.net.ID, Login: "carol", Reason: "temporary stabilization"}))

	// Replaying the cached response with only break-glass authority must be refused (403).
	replay := w.do(req{method: "POST", path: path, token: carolT, hdr: map[string]string{"Idempotency-Key": "k-bg-replay"}, body: body})
	wantProblem(t, replay, 403, "forbidden")
}
