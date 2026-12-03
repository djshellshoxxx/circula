package api_test

import (
	"net/url"
	"strings"
	"testing"

	"github.com/djshellshoxxx/circula/internal/service"
	"github.com/djshellshoxxx/circula/internal/testutil"
)

// GOV-006 / GOV-016 API contract: POST and GET /policy-objections.
func TestPolicyObjectionAPI(t *testing.T) {
	w := newWorld(t)
	pol := w.net.Policy
	pol.DefaultCreditLimit = 1
	testutil.Must(w.env.Svc.UpdatePolicy(w.env.Ctx, w.admin, w.net.ID, service.PolicyChange{Policy: pol, Reason: "tighten", IdempotencyKey: w.key()}))
	log := testutil.Must(w.env.Svc.PolicyLog(w.env.Ctx, w.alice, w.net.ID))
	v := log[0].Version
	if !log[0].Pending {
		t.Fatalf("no pending change: %+v", log[0])
	}

	// Unauthenticated, bad bodies and unknown versions.
	wantProblem(t, w.post("", "/policy-objections", m{"version": v, "reason": "x"}, w.key()), 401, "unauthenticated")
	wantProblem(t, w.post(w.aliceT, "/policy-objections", m{"version": v, "reason": "x", "extra": 1}, w.key()), 400, "invalid-body")
	wantProblem(t, w.post(w.aliceT, "/policy-objections", m{"version": v, "reason": " "}, w.key()), 422, "validation-failed")
	wantProblem(t, w.post(w.aliceT, "/policy-objections", m{"version": v, "reason": strings.Repeat("x", 2001)}, w.key()), 422, "validation-failed")
	wantProblem(t, w.post(w.aliceT, "/policy-objections", m{"version": v + 9, "reason": "x"}, w.key()), 404, "not-found")
	wantProblem(t, w.post(w.aliceT, "/policy-objections", m{"version": 1, "reason": "x"}, w.key()), 409, "invalid-transaction-state")

	key := w.key()
	r := w.post(w.aliceT, "/policy-objections", m{"version": v, "reason": "Too fast for me"}, key)
	wantStatus(t, r, 201)
	got := decode[m](t, r)
	if got["policy_version"] != float64(v) || got["reason"] != "Too fast for me" || got["member_id"] != w.aliceM.ID || got["created_at"] == "" || got["id"] == "" {
		t.Fatalf("created = %v", got)
	}
	if loc := r.Header().Get("Location"); !strings.Contains(loc, "/policy-objections?version=") {
		t.Fatalf("location = %q", loc)
	}
	// Same key: replayed, not a second row.
	wantStatus(t, w.post(w.aliceT, "/policy-objections", m{"version": v, "reason": "Too fast for me"}, key), 201)
	// A new key for the same version: one objection per member.
	wantProblem(t, w.post(w.aliceT, "/policy-objections", m{"version": v, "reason": "again"}, w.key()), 409, "invalid-transaction-state")
	wantStatus(t, w.post(w.bobT, "/policy-objections", m{"version": v, "reason": "me too"}, w.key()), 201)

	// Administrators see all; members only their own.
	adm := decode[page](t, w.get(w.adminT, "/policy-objections?version="+itoa(v)))
	if len(adm.Data) != 2 || adm.NextCursor != nil {
		t.Fatalf("admin list = %+v", adm)
	}
	if adm.Data[0]["member_name"] == "" || adm.Data[0]["reason"] == "" {
		t.Fatalf("admin row = %v", adm.Data[0])
	}
	mine := decode[page](t, w.get(w.aliceT, "/policy-objections"))
	if len(mine.Data) != 1 || mine.Data[0]["member_id"] != w.aliceM.ID {
		t.Fatalf("member list = %+v", mine)
	}
	// Paging and strict query validation.
	first := decode[page](t, w.get(w.adminT, "/policy-objections?limit=1"))
	if len(first.Data) != 1 || first.NextCursor == nil {
		t.Fatalf("first page = %+v", first)
	}
	second := decode[page](t, w.get(w.adminT, "/policy-objections?limit=1&cursor="+url.QueryEscape(*first.NextCursor)))
	if len(second.Data) != 1 || second.Data[0]["id"] == first.Data[0]["id"] {
		t.Fatalf("second page = %+v", second)
	}
	for _, q := range []string{"limit=0", "version=x", "version=-1", "unexpected=1"} {
		wantProblem(t, w.get(w.adminT, "/policy-objections?"+q), 400, "invalid-query")
	}
	wantProblem(t, w.get(w.aliceT, "/policy-objections?cursor="+url.QueryEscape(*first.NextCursor)), 400, "invalid-cursor")
}

// GOV-006: replaying a cached objection needs the membership the command needs; a
// departed member gets 403. A token for another network cannot reach this network's versions.
func TestPolicyObjectionReplayAndNetworkScope(t *testing.T) {
	w := newWorld(t)
	pol := w.net.Policy
	pol.DefaultCreditLimit = 1
	testutil.Must(w.env.Svc.UpdatePolicy(w.env.Ctx, w.admin, w.net.ID, service.PolicyChange{Policy: pol, Reason: "tighten", IdempotencyKey: w.key()}))
	body := m{"version": 2, "reason": "no"}
	key := w.key()
	wantStatus(t, w.post(w.bobT, "/policy-objections", body, key), 201)
	wantStatus(t, w.post(w.bobT, "/policy-objections", body, key), 201)
	wantStatus(t, w.post(w.bobT, "/me/membership/departure", m{"reason": "moving"}, w.key()), 200)
	wantProblem(t, w.post(w.bobT, "/policy-objections", body, key), 403, "forbidden")

	// Another network: the same version number does not exist there.
	other, _ := w.env.Network(w.admin, "other", nil)
	r := w.do(req{method: "POST", path: "/api/v1/policy-objections", token: w.adminT, body: body,
		hdr: map[string]string{"X-Network": other.ID, "Idempotency-Key": w.key()}})
	wantProblem(t, r, 404, "not-found")
}
