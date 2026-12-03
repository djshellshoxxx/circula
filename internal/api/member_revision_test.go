package api_test

import (
	"context"
	"testing"
	"time"

	"github.com/djshellshoxxx/circula/internal/api"
	"github.com/djshellshoxxx/circula/internal/domain"
	"github.com/djshellshoxxx/circula/internal/service"
	"github.com/djshellshoxxx/circula/internal/store"
	"github.com/djshellshoxxx/circula/internal/testutil"
)

func membershipWorld(t *testing.T, action string) (*world, *memberRevisionStore) {
	t.Helper()
	var wrapped *memberRevisionStore
	env := testutil.NewEnvWith(t, func(st store.Store) store.Store {
		wrapped = &memberRevisionStore{Store: st}
		return wrapped
	})
	w := &world{t: t, env: env, h: api.NewHandlerWithOptions(env.Svc, api.Options{Now: env.Clock.Now})}
	t.Cleanup(func() { api.CloseHandler(w.h) })
	w.admin = env.Person("admin")
	w.net, w.adminM = env.Network(w.admin, "conditional", func(p *domain.Policy) { p.JoinMode = domain.JoinApproval })
	if action == "approve" || action == "deny" {
		w.alice = env.Person("alice")
		w.aliceM = testutil.Must(env.Svc.JoinNetwork(env.Ctx, w.alice, w.net.ID, "Alice"))
	} else {
		w.alice, w.aliceM = env.Member(w.admin, w.net, "alice")
		if action == "reinstate" {
			testutil.Must(0, env.Svc.SuspendMember(env.Ctx, w.admin, w.net.ID, w.aliceM.ID, "initial suspension"))
			w.aliceM.Status = domain.MemberSuspended
		}
	}
	w.adminT = w.token(w.admin, domain.ScopeRead, domain.ScopeWrite)
	wrapped.target = w.aliceM.ID
	return w, wrapped
}

func conditionalMemberRequest(w *world, action, tag string) req {
	h := map[string]string{"Idempotency-Key": w.key()}
	if tag != "" {
		h["If-Match"] = tag
	}
	body := m{"reason": "administrator decision"}
	if action == "remove" {
		body["reason_code"] = "dispute_non_response"
	}
	return req{method: "POST", path: "/api/v1/admin/members/" + w.aliceM.ID + "/" + action, token: w.adminT, body: body, hdr: h}
}

// API-026/027: missing preconditions must cause no status or audit change.
func TestMemberActionsRequireIfMatch(t *testing.T) {
	for _, action := range []string{"approve", "deny", "suspend", "reinstate", "remove"} {
		t.Run(action, func(t *testing.T) {
			w, _ := membershipWorld(t, action)
			before := memberAuditCount(t, w)
			wantProblem(t, w.do(conditionalMemberRequest(w, action, "")), 428, "precondition-required")
			got := testutil.Must(w.env.Svc.GetMember(w.env.Ctx, w.admin, w.net.ID, w.aliceM.ID))
			if got.Status != w.aliceM.Status || memberAuditCount(t, w) != before {
				t.Fatal("missing precondition changed membership or audit")
			}
		})
	}
}

func TestMemberActionETagLifecycle(t *testing.T) {
	for _, action := range []string{"approve", "deny", "suspend", "reinstate", "remove"} {
		t.Run(action, func(t *testing.T) {
			w, _ := membershipWorld(t, action)
			read := w.get(w.adminT, "/members/"+w.aliceM.ID)
			wantStatus(t, read, 200)
			tag := read.Header().Get("ETag")
			if tag == "" {
				t.Fatal("member read has no ETag")
			}
			before := memberAuditCount(t, w)
			for _, bad := range []string{"\"stale\"", "W/" + tag} {
				wantProblem(t, w.do(conditionalMemberRequest(w, action, bad)), 412, "precondition-failed")
			}
			if memberAuditCount(t, w) != before {
				t.Fatal("failed precondition appended an audit event")
			}
			r := conditionalMemberRequest(w, action, "\"unrelated\", "+tag)
			result := w.do(r)
			wantStatus(t, result, 200)
			next := result.Header().Get("ETag")
			if next == "" || next == tag {
				t.Fatal("membership action did not change ETag")
			}
			replay := w.do(r)
			wantStatus(t, replay, 200)
			if replay.Header().Get("Idempotent-Replayed") != "true" || replay.Header().Get("ETag") != next || replay.Body.String() != result.Body.String() || memberAuditCount(t, w) != before+1 {
				t.Fatal("retry did not replay the single action")
			}
			wantProblem(t, w.do(conditionalMemberRequest(w, action, tag)), 412, "precondition-failed")
		})
	}
}

// A real writer commits after the HTTP read but before the service write.
func TestMemberConditionalWriteRejectsInterveningServiceEdit(t *testing.T) {
	for _, action := range []string{"approve", "deny", "suspend", "reinstate", "remove"} {
		t.Run(action, func(t *testing.T) {
			for _, wildcard := range []bool{false, true} {
				t.Run(map[bool]string{false: "explicit", true: "wildcard"}[wildcard], func(t *testing.T) {
					w, wrapped := membershipWorld(t, action)
					read := w.get(w.adminT, "/members/"+w.aliceM.ID)
					wantStatus(t, read, 200)
					tag := read.Header().Get("ETag")
					if tag == "" {
						t.Fatal("member read has no ETag")
					}
					if wildcard {
						tag = "*"
					}
					before := memberAuditCount(t, w)
					intervened := false
					wrapped.afterRead = func() {
						// This command commits in a separate service transaction.
						testutil.Must(0, w.env.Svc.SetDefaultFlag(w.env.Ctx, w.admin, w.net.ID, w.aliceM.ID, true, "another administrator"))
						intervened = true
					}
					result := w.do(conditionalMemberRequest(w, action, tag))
					if wildcard {
						wantStatus(t, result, 200)
					} else {
						wantProblem(t, result, 412, "precondition-failed")
					}
					if !intervened {
						t.Fatal("intervening write was not exercised")
					}
					got := testutil.Must(w.env.Svc.GetMember(w.env.Ctx, w.admin, w.net.ID, w.aliceM.ID))
					wantState, wantAudits := w.aliceM.Status, before+1
					if wildcard {
						wantState = map[string]domain.MemberStatus{"approve": domain.MemberActive, "deny": domain.MemberDeparted, "suspend": domain.MemberSuspended, "reinstate": domain.MemberActive, "remove": domain.MemberDeparted}[action]
						wantAudits++
					}
					if got.Status != wantState || !got.DefaultFlag || memberAuditCount(t, w) != wantAudits {
						t.Fatal("conditional command changed unexpected membership or audit")
					}
				})
			}
		})
	}
}

func TestMemberConditionalWriteChecksRevisionBeforeStatus(t *testing.T) {
	for _, action := range []string{"approve", "deny", "suspend", "reinstate", "remove"} {
		t.Run(action, func(t *testing.T) {
			w, wrapped := membershipWorld(t, action)
			read := w.get(w.adminT, "/members/"+w.aliceM.ID)
			wantStatus(t, read, 200)
			tag := read.Header().Get("ETag")
			if tag == "" {
				t.Fatal("member read has no ETag")
			}
			before := memberAuditCount(t, w)
			wantState := domain.MemberActive
			wrapped.afterRead = func() {
				switch action {
				case "approve", "deny":
					testutil.Must(w.env.Svc.DecideJoinRequest(w.env.Ctx, w.admin, w.net.ID, w.aliceM.ID, true, "other decision"))
				case "reinstate":
					testutil.Must(0, w.env.Svc.RestoreMember(w.env.Ctx, w.admin, w.net.ID, w.aliceM.ID, "other decision"))
				default:
					wantState = domain.MemberSuspended
					testutil.Must(0, w.env.Svc.SuspendMember(w.env.Ctx, w.admin, w.net.ID, w.aliceM.ID, "other decision"))
				}
			}
			wantProblem(t, w.do(conditionalMemberRequest(w, action, tag)), 412, "precondition-failed")
			got := testutil.Must(w.env.Svc.GetMember(w.env.Ctx, w.admin, w.net.ID, w.aliceM.ID))
			if wrapped.afterRead != nil || got.Status != wantState || memberAuditCount(t, w) != before+1 {
				t.Fatal("stale decision changed the concurrent result")
			}
		})
	}
}

func memberAuditCount(t *testing.T, w *world) int {
	t.Helper()
	n := 0
	if err := w.env.Store.DB().QueryRow("SELECT COUNT(*) FROM audit_events").Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

// The existing removal endpoint also accepts the caller's own member id as
// voluntary departure, just like /me/membership/departure.
func TestMemberConditionalRemovalPreservesSelfDeparture(t *testing.T) {
	w := newWorld(t)
	read := w.get(w.aliceT, "/members/"+w.aliceM.ID)
	wantStatus(t, read, 200)
	before := memberAuditCount(t, w)
	r := req{method: "POST", path: "/api/v1/admin/members/" + w.aliceM.ID + "/remove", token: w.aliceT,
		body: m{"reason": "voluntary departure"}, hdr: map[string]string{"If-Match": read.Header().Get("ETag"), "Idempotency-Key": w.key()}}
	result := w.do(r)
	wantStatus(t, result, 200)
	if got := decode[map[string]any](t, result); got["status"] != "departed" {
		t.Fatal("member did not depart")
	}
	replay := w.do(r)
	wantStatus(t, replay, 200)
	if replay.Header().Get("Idempotent-Replayed") != "true" || replay.Body.String() != result.Body.String() || memberAuditCount(t, w) != before+1 {
		t.Fatal("self-departure was not replayed once")
	}
}

// An omitted body is distinct from JSON null: self-departure accepts it, while
// administrator removal of another member still needs a listed reason code.
func TestMemberConditionalRemovalWithoutBody(t *testing.T) {
	w := newWorld(t)
	adminRead := w.get(w.adminT, "/members/"+w.aliceM.ID)
	wantStatus(t, adminRead, 200)
	before := memberAuditCount(t, w)
	p := wantProblem(t, w.do(req{method: "POST", path: "/api/v1/admin/members/" + w.aliceM.ID + "/remove", token: w.adminT,
		hdr: map[string]string{"If-Match": adminRead.Header().Get("ETag"), "Idempotency-Key": w.key()}}), 422, "validation-failed")
	if len(p.Errors) != 1 || p.Errors[0].Pointer != "/reason_code" || memberAuditCount(t, w) != before {
		t.Fatal("bodyless administrator refusal lost its reason field or changed audit")
	}
	member := testutil.Must(w.env.Svc.GetMember(w.env.Ctx, w.admin, w.net.ID, w.aliceM.ID))
	if member.Status != domain.MemberActive {
		t.Fatal("refused removal changed status")
	}
	read := w.get(w.aliceT, "/members/"+w.aliceM.ID)
	wantStatus(t, read, 200)
	if read.Header().Get("ETag") == "" {
		t.Fatal("missing current revision")
	}
	r := req{method: "POST", path: "/api/v1/admin/members/" + w.aliceM.ID + "/remove", token: w.aliceT,
		hdr: map[string]string{"If-Match": read.Header().Get("ETag"), "Idempotency-Key": w.key()}}
	result := w.do(r)
	wantStatus(t, result, 200)
	if decode[map[string]any](t, result)["status"] != "departed" || result.Header().Get("ETag") == "" {
		t.Fatal("bodyless self-departure lost status or revision")
	}
	replay := w.do(r)
	wantStatus(t, replay, 200)
	if replay.Header().Get("Idempotent-Replayed") != "true" || replay.Header().Get("ETag") != result.Header().Get("ETag") || replay.Body.String() != result.Body.String() || memberAuditCount(t, w) != before+1 {
		t.Fatal("bodyless self-departure did not replay exactly once")
	}
}

func TestConditionalSelfRemovalWithTemporaryRecoveryRole(t *testing.T) {
	w := newWorld(t)
	sys := domain.SystemActor("conditional-self-removal-test")
	// Keep two persistent admins so the existing last-admin guard is not the
	// subject of this test. Alice holds only a temporary effective admin role.
	if err := w.env.Svc.AssignRole(w.env.Ctx, sys, w.net.ID, w.bobM.ID, domain.RoleAdmin); err != nil {
		t.Fatal(err)
	}
	testutil.Must(w.env.Svc.OpenBreakGlass(w.env.Ctx, sys, service.OpenBreakGlassInput{
		Network: w.net.ID, Operator: "Test operator", SecondOperator: "Sam Second", Reason: "Conditional self-removal regression", TTL: time.Minute}))
	testutil.Must(w.env.Svc.GrantBreakGlassAdmin(w.env.Ctx, sys, service.GrantBreakGlassInput{
		Network: w.net.ID, Login: "alice", Reason: "Temporary recovery access"}))
	access := testutil.Must(w.env.Svc.GetNetworkAccess(w.env.Ctx, w.alice, w.net.ID))
	if !access.CanAdmin {
		t.Fatal("temporary administrator fixture is not effective")
	}
	read := w.get(w.aliceT, "/members/"+w.aliceM.ID)
	wantStatus(t, read, 200)
	if read.Header().Get("ETag") == "" {
		t.Fatal("missing stored membership revision")
	}
	before := memberAuditCount(t, w)
	r := req{method: "POST", path: "/api/v1/admin/members/" + w.aliceM.ID + "/remove", token: w.aliceT,
		hdr: map[string]string{"If-Match": read.Header().Get("ETag"), "Idempotency-Key": w.key()}}
	wantProblem(t, w.do(req{method: r.method, path: r.path, token: r.token,
		hdr: map[string]string{"If-Match": `"outdated-membership"`, "Idempotency-Key": w.key()}}), 412, "precondition-failed")
	if memberAuditCount(t, w) != before {
		t.Fatal("stale self-departure changed audit")
	}
	result := w.do(r)
	wantStatus(t, result, 200)
	if decode[map[string]any](t, result)["status"] != "departed" {
		t.Fatal("unchanged stored self revision did not permit departure")
	}
	replay := w.do(r)
	wantStatus(t, replay, 200)
	if replay.Header().Get("Idempotent-Replayed") != "true" || replay.Body.String() != result.Body.String() || memberAuditCount(t, w) != before+1 {
		t.Fatal("self-departure did not replay exactly once")
	}
}

type memberRevisionStore struct {
	store.Store
	target    string
	afterRead func()
}

func (s *memberRevisionStore) View(ctx context.Context, fn func(store.Tx) error) error {
	if s.afterRead == nil {
		return s.Store.View(ctx, fn)
	}
	read := false
	err := s.Store.View(ctx, func(tx store.Tx) error {
		return fn(&memberRevisionReadTx{Tx: tx, GovRepo: tx.(store.GovRepo), target: s.target, read: &read})
	})
	if err == nil && read && s.afterRead != nil {
		f := s.afterRead
		s.afterRead = nil
		f()
	}
	return err
}

type memberRevisionReadTx struct {
	store.Tx
	store.GovRepo
	target string
	read   *bool
}

func (t *memberRevisionReadTx) GetMember(net, id string) (*domain.Member, error) {
	m, err := t.Tx.GetMember(net, id)
	if err == nil && id == t.target {
		*t.read = true
	}
	return m, err
}
