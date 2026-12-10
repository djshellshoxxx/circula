package api_test

import (
	"testing"
	"time"

	"github.com/djshellshoxxx/circula/internal/api"
	"github.com/djshellshoxxx/circula/internal/domain"
	"github.com/djshellshoxxx/circula/internal/service"
	"github.com/djshellshoxxx/circula/internal/testutil"
)

// WS-1 + WS-3 (A3-F02, DEC-014, A2-03):
//  1. A break-glass-only administrator cannot reinstate a suspended admin or reviewer.
//  2. Replaying a cached reinstate response for a privileged member also requires
//     lasting administrator authority, never break-glass-only authority.
func TestCIRFND03APIReinstateAndReplayForPrivilegedMembers(t *testing.T) {
	w := newWorld(t)
	t.Cleanup(func() { api.CloseHandler(w.h) })
	sys := domain.SystemActor("cir-fnd-03-test")

	// Create a second lasting administrator (alice) and a reviewer (bob).
	testutil.Must(0, w.env.Svc.AssignRole(w.env.Ctx, sys, w.net.ID, w.aliceM.ID, domain.RoleAdmin))
	testutil.Must(0, w.env.Svc.AssignRole(w.env.Ctx, sys, w.net.ID, w.bobM.ID, domain.RoleReviewer))
	carol, _ := w.env.Member(w.admin, w.net, "carol")
	carolT := w.token(carol, domain.ScopeRead, domain.ScopeWrite)
	dave, daveM := w.env.Member(w.admin, w.net, "dave")
	_ = dave

	// Suspend reviewer (bob) and ordinary member (dave).
	testutil.Must(0, w.env.Svc.SuspendMember(w.env.Ctx, w.admin, w.net.ID, w.bobM.ID, "review"))
	testutil.Must(0, w.env.Svc.SuspendMember(w.env.Ctx, w.admin, w.net.ID, daveM.ID, "review"))

	// Grant carol break-glass-only admin.
	testutil.Must(w.env.Svc.OpenBreakGlass(w.env.Ctx, sys, service.OpenBreakGlassInput{
		Network: w.net.ID, Operator: "Olga", SecondOperator: "Sam Second", Reason: "incident", TTL: time.Hour,
	}))
	testutil.Must(w.env.Svc.GrantBreakGlassAdmin(w.env.Ctx, sys, service.GrantBreakGlassInput{
		Network: w.net.ID, Login: "carol", Reason: "stabilise",
	}))

	// Break-glass admin carol cannot reinstate suspended reviewer bob.
	wantProblem(t, w.do(req{
		method: "POST", path: "/api/v1/admin/members/" + w.bobM.ID + "/reinstate",
		token: carolT, body: m{"reason": "trying to reinstate reviewer"},
		hdr: map[string]string{"Idempotency-Key": w.key(), "If-Match": "*"},
	}), 403, "forbidden")

	// Control: break-glass admin carol CAN reinstate ordinary member dave and replay it while live.
	daveKey := w.key()
	daveFirst := w.do(req{
		method: "POST", path: "/api/v1/admin/members/" + daveM.ID + "/reinstate",
		token: carolT, body: m{"reason": "restore ordinary member"},
		hdr: map[string]string{"Idempotency-Key": daveKey, "If-Match": "*"},
	})
	wantStatus(t, daveFirst, 200)
	assertOriginalReplay(t, daveFirst, w.do(req{
		method: "POST", path: "/api/v1/admin/members/" + daveM.ID + "/reinstate",
		token: carolT, body: m{"reason": "restore ordinary member"},
		hdr: map[string]string{"Idempotency-Key": daveKey, "If-Match": "*"},
	}))

	// Lasting admin alice reinstates reviewer bob (cached under bobKey).
	bobKey := w.key()
	bobFirst := w.do(req{
		method: "POST", path: "/api/v1/admin/members/" + w.bobM.ID + "/reinstate",
		token: w.aliceT, body: m{"reason": "lasting admin restores reviewer"},
		hdr: map[string]string{"Idempotency-Key": bobKey, "If-Match": "*"},
	})
	wantStatus(t, bobFirst, 200)

	// Revoke alice's lasting admin role and give her break-glass-only admin instead.
	testutil.Must(0, w.env.Svc.RevokeRole(w.env.Ctx, sys, w.net.ID, w.aliceM.ID, domain.RoleAdmin))
	testutil.Must(w.env.Svc.GrantBreakGlassAdmin(w.env.Ctx, sys, service.GrantBreakGlassInput{
		Network: w.net.ID, Login: "alice", Reason: "temporary access",
	}))
	// Replaying the cached privileged-member reinstatement as break-glass-only must be refused!
	wantProblem(t, w.do(req{
		method: "POST", path: "/api/v1/admin/members/" + w.bobM.ID + "/reinstate",
		token: w.aliceT, body: m{"reason": "lasting admin restores reviewer"},
		hdr: map[string]string{"Idempotency-Key": bobKey, "If-Match": "*"},
	}), 403, "forbidden")

	// If ordinary member dave is later granted RoleReviewer, break-glass admin carol
	// must ALSO lose replay permission on dave's cached reinstate response.
	testutil.Must(0, w.env.Svc.AssignRole(w.env.Ctx, sys, w.net.ID, daveM.ID, domain.RoleReviewer))
	wantProblem(t, w.do(req{
		method: "POST", path: "/api/v1/admin/members/" + daveM.ID + "/reinstate",
		token: carolT, body: m{"reason": "restore ordinary member"},
		hdr: map[string]string{"Idempotency-Key": daveKey, "If-Match": "*"},
	}), 403, "forbidden")

	// Control: a lasting admin replaying their own reinstate of a privileged member still succeeds.
	adminKey := w.key()
	testutil.Must(0, w.env.Svc.SuspendMember(w.env.Ctx, w.admin, w.net.ID, w.bobM.ID, "review2"))
	adminFirst := w.do(req{
		method: "POST", path: "/api/v1/admin/members/" + w.bobM.ID + "/reinstate",
		token: w.adminT, body: m{"reason": "founder restores reviewer"},
		hdr: map[string]string{"Idempotency-Key": adminKey, "If-Match": "*"},
	})
	wantStatus(t, adminFirst, 200)
	assertOriginalReplay(t, adminFirst, w.do(req{
		method: "POST", path: "/api/v1/admin/members/" + w.bobM.ID + "/reinstate",
		token: w.adminT, body: m{"reason": "founder restores reviewer"},
		hdr: map[string]string{"Idempotency-Key": adminKey, "If-Match": "*"},
	}))
}

// WS-7 (API-061, DAT-025..028, A3-10): CreateInvitation must enforce durable
// service-layer idempotency so retries after server restart or API cache eviction
// never duplicate bearer invitation credentials, and plaintext tokens are never
// stored in SQLite.
func TestCIRFND03InvitationCreateDoesNotDuplicateAcrossRestartOrEviction(t *testing.T) {
	w := newWorld(t)
	t.Cleanup(func() { api.CloseHandler(w.h) })

	var invBefore int
	if err := w.env.Store.DB().QueryRow(`SELECT COUNT(*) FROM invitations WHERE network_id = ?`, w.net.ID).Scan(&invBefore); err != nil {
		t.Fatal(err)
	}

	key := w.key()
	body := m{"ttl_seconds": 3600}
	first := w.post(w.adminT, "/admin/invitations", body, key)
	wantStatus(t, first, 201)
	created := decode[struct {
		ID    string `json:"id"`
		Token string `json:"token"`
	}](t, first)
	if created.ID == "" || created.Token == "" {
		t.Fatalf("expected created invitation id and token: %+v", created)
	}
	// Same-process retry still replays cached 201 with original token.
	assertOriginalReplay(t, first, w.post(w.adminT, "/admin/invitations", body, key))

	// Simulate server restart / in-memory cache eviction by building a new API handler over the same Service/DB.
	h2 := api.NewHandler(w.env.Svc)
	t.Cleanup(func() { api.CloseHandler(h2) })
	w.h = h2

	// Retry with a different payload must fail 422 idempotency-key-reused.
	wantProblem(t, w.post(w.adminT, "/admin/invitations", m{"ttl_seconds": 7200}, key), 422, "idempotency-key-reused")
	// Retry with the same payload must NOT create a duplicate invitation; one-time token cannot be shown again -> 409.
	wantProblem(t, w.post(w.adminT, "/admin/invitations", body, key), 409, "conflict")

	var invAfter int
	if err := w.env.Store.DB().QueryRow(`SELECT COUNT(*) FROM invitations WHERE network_id = ?`, w.net.ID).Scan(&invAfter); err != nil || invAfter != invBefore+1 {
		t.Fatalf("invitation retry after restart created duplicate rows: before=%d after=%d err=%v", invBefore, invAfter, err)
	}
	// Verify plaintext invitation token is never persisted in idempotency_keys.
	var leaked int
	if err := w.env.Store.DB().QueryRow(`SELECT COUNT(*) FROM idempotency_keys WHERE result_ref LIKE ? OR key LIKE ? OR fingerprint LIKE ?`,
		"%"+created.Token+"%", "%"+created.Token+"%", "%"+created.Token+"%").Scan(&leaked); err != nil || leaked != 0 {
		t.Fatalf("plaintext invitation token leaked into idempotency_keys: count=%d err=%v", leaked, err)
	}
}
