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

func opActor(label string) domain.Actor {
	return domain.OperatorActor("test-op-auth", label)
}

func paramsHash(t *testing.T, m map[string]any) string {
	t.Helper()
	h, err := domain.HashOperatorAuthParams(m)
	if err != nil {
		t.Fatal(err)
	}
	return h
}

func auditEventsOf(t *testing.T, e *tu.Env, netID, action string) []*domain.AuditEvent {
	t.Helper()
	var evs []*domain.AuditEvent
	rows, err := e.Store.DB().Query(`SELECT id, network_id, actor_type, action, target_type, target_id, summary_after, reason FROM audit_events WHERE network_id = ? AND action = ? ORDER BY seq ASC`, netID, action)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = rows.Close() }()
	for rows.Next() {
		var ev domain.AuditEvent
		var at string
		if err := rows.Scan(&ev.ID, &ev.NetworkID, &at, &ev.Action, &ev.TargetType, &ev.TargetID, &ev.SummaryAfter, &ev.Reason); err != nil {
			t.Fatal(err)
		}
		ev.ActorType = domain.ActorType(at)
		evs = append(evs, &ev)
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	return evs
}

func TestOperatorAuthPolicyValidationAndTrustDisclosure(t *testing.T) {
	// Default policy is 2-of-3 collective approval.
	def := domain.DefaultOperatorAuthPolicy()
	if def.RequiredApprovals != 2 || def.TotalOperators != 3 || def.SingleOperatorMode || def.RequestTTL != 24*time.Hour {
		t.Fatalf("unexpected default policy: %+v", def)
	}
	if err := def.Validate(); err != nil {
		t.Fatalf("default policy invalid: %v", err)
	}
	if sum := def.TrustSummary(); !strings.Contains(sum, "2-of-3") || !strings.Contains(strings.ToLower(sum), "collective") {
		t.Errorf("default trust summary unclear: %q", sum)
	}

	// Refuse silent downgrade to 1-of-N without SingleOperatorMode.
	for _, bad := range []domain.OperatorAuthPolicy{
		{RequiredApprovals: 1, TotalOperators: 1, SingleOperatorMode: false, RequestTTL: 24 * time.Hour},
		{RequiredApprovals: 1, TotalOperators: 3, SingleOperatorMode: false, RequestTTL: 24 * time.Hour},
		{RequiredApprovals: 2, TotalOperators: 3, SingleOperatorMode: true, RequestTTL: 24 * time.Hour},
		{RequiredApprovals: 3, TotalOperators: 2, SingleOperatorMode: false, RequestTTL: 24 * time.Hour},
		{RequiredApprovals: 2, TotalOperators: 16, SingleOperatorMode: false, RequestTTL: 24 * time.Hour},
		{RequiredApprovals: 0, TotalOperators: 3, SingleOperatorMode: false, RequestTTL: 24 * time.Hour},
		{RequiredApprovals: 2, TotalOperators: 0, SingleOperatorMode: false, RequestTTL: 24 * time.Hour},
		{RequiredApprovals: 2, TotalOperators: 3, SingleOperatorMode: false, RequestTTL: 59 * time.Minute},
		{RequiredApprovals: 2, TotalOperators: 3, SingleOperatorMode: false, RequestTTL: 169 * time.Hour},
	} {
		if err := bad.Validate(); err == nil {
			t.Errorf("expected Validate error for %+v", bad)
		}
	}

	// Explicit single-operator mode (1-of-1) is preserved and transparently disclosed.
	single := domain.OperatorAuthPolicy{RequiredApprovals: 1, TotalOperators: 1, SingleOperatorMode: true, RequestTTL: 24 * time.Hour}
	if err := single.Validate(); err != nil {
		t.Fatalf("single-operator mode invalid: %v", err)
	}
	if sum := single.TrustSummary(); !strings.Contains(sum, "1-of-1") || !strings.Contains(strings.ToLower(sum), "single-operator") {
		t.Errorf("single-operator trust summary unclear: %q", sum)
	}

	// service.New fails fast on invalid policy (e.g. 1-of-3 without SingleOperatorMode).
	st := tu.NewEnv(t).Store
	_, err := service.New(st, service.Config{
		OperatorAuth: domain.OperatorAuthPolicy{RequiredApprovals: 1, TotalOperators: 3, SingleOperatorMode: false},
	})
	wantCode(t, err, domain.ErrValidation)
}

func TestOperatorAuthDefaultTwoOfThreeWorkflow(t *testing.T) {
	w := newWorld(t, nil)
	sys := opActor("Alice One")

	status := tu.Must(w.Svc.OperatorAuthStatus(w.Ctx, sys))
	if status.Policy.RequiredApprovals != 2 || status.Policy.TotalOperators != 3 || status.Policy.SingleOperatorMode {
		t.Fatalf("unexpected default status: %+v", status)
	}
	if status.RosterEnforced || status.ActiveOperators != 0 {
		t.Fatalf("expected optional roster unenforced initially: %+v", status)
	}

	// Non-system actors are refused on all operator authorization methods.
	_, err := w.Svc.OperatorAuthStatus(w.Ctx, w.admin)
	wantCode(t, err, domain.ErrForbidden)

	pHash := paramsHash(t, map[string]any{"ttl_seconds": 7200, "ticket": "INC-42"})
	req := tu.Must(w.Svc.ProposeOperatorAuth(w.Ctx, sys, service.ProposeOperatorAuthInput{
		NetworkID:  w.net.ID,
		Operation:  domain.OpBreakGlassOpen,
		TargetRef:  "break-glass:demo",
		ParamsHash: pHash,
		Reason:     "incident triage",
		Operator:   "Alice One",
	}))
	if req.Status != domain.OpAuthPending {
		t.Fatalf("after propose: status = %s, want pending", req.Status)
	}
	if req.RequiredApprovals != 2 || req.TotalOperators != 3 || req.SingleOperatorMode {
		t.Fatalf("request policy snapshot mismatch: %+v", req)
	}

	// Duplicate/unilateral approval (exact, case, whitespace) refused.
	for _, dup := range []string{"Alice One", "alice one", "  ALICE   ONE  "} {
		_, err = w.Svc.ApproveOperatorAuth(w.Ctx, opActor(dup), req.ID, dup, "self approve")
		wantCode(t, err, domain.ErrForbidden)
	}

	// Consuming while still pending refused.
	_, err = w.Svc.ConsumeOperatorAuth(w.Ctx, sys, service.ConsumeOperatorAuthInput{
		RequestID:  req.ID,
		NetworkID:  w.net.ID,
		Operation:  domain.OpBreakGlassOpen,
		TargetRef:  "break-glass:demo",
		ParamsHash: pHash,
		ConsumedBy: "Alice One",
	})
	wantCode(t, err, domain.ErrInvalidState)

	// Second distinct operator approves -> transitions to approved.
	w.Clock.Advance(time.Minute)
	req = tu.Must(w.Svc.ApproveOperatorAuth(w.Ctx, opActor("Bob Two"), req.ID, "Bob Two", "verified ticket"))
	if req.Status != domain.OpAuthApproved || req.DecidedAt == nil {
		t.Fatalf("after 2nd approval: %+v", req)
	}

	// Mismatched operation, network, target, or params_hash refused without consuming.
	otherNet, _ := w.Network(w.admin, "other", nil)
	for _, bad := range []service.ConsumeOperatorAuthInput{
		{RequestID: req.ID, NetworkID: otherNet.ID, Operation: domain.OpBreakGlassOpen, TargetRef: "break-glass:demo", ParamsHash: pHash, ConsumedBy: "Alice One"},
		{RequestID: req.ID, NetworkID: w.net.ID, Operation: domain.OpPlatformSuspend, TargetRef: "break-glass:demo", ParamsHash: pHash, ConsumedBy: "Alice One"},
		{RequestID: req.ID, NetworkID: w.net.ID, Operation: domain.OpBreakGlassOpen, TargetRef: "break-glass:other", ParamsHash: pHash, ConsumedBy: "Alice One"},
		{RequestID: req.ID, NetworkID: w.net.ID, Operation: domain.OpBreakGlassOpen, TargetRef: "break-glass:demo", ParamsHash: paramsHash(t, map[string]any{"ttl_seconds": 9999}), ConsumedBy: "Alice One"},
	} {
		_, err = w.Svc.ConsumeOperatorAuth(w.Ctx, sys, bad)
		wantCode(t, err, domain.ErrForbidden)
	}

	// Matching consume succeeds once; replay is refused.
	consumed := tu.Must(w.Svc.ConsumeOperatorAuth(w.Ctx, sys, service.ConsumeOperatorAuthInput{
		RequestID:  req.ID,
		NetworkID:  w.net.ID,
		Operation:  domain.OpBreakGlassOpen,
		TargetRef:  "break-glass:demo",
		ParamsHash: pHash,
		ConsumedBy: "Carol Three",
	}))
	if consumed.Status != domain.OpAuthConsumed || consumed.ConsumedAt == nil || consumed.ConsumedBy != "Carol Three" {
		t.Fatalf("consumed = %+v", consumed)
	}
	_, err = w.Svc.ConsumeOperatorAuth(w.Ctx, sys, service.ConsumeOperatorAuthInput{
		RequestID:  req.ID,
		NetworkID:  w.net.ID,
		Operation:  domain.OpBreakGlassOpen,
		TargetRef:  "break-glass:demo",
		ParamsHash: pHash,
		ConsumedBy: "Carol Three",
	})
	wantCode(t, err, domain.ErrInvalidState)

	// Verify audit trail at both platform and network scopes.
	for _, act := range []string{
		domain.ActOperatorAuthPolicyChecked,
		domain.ActOperatorAuthProposed,
		domain.ActOperatorAuthApproved,
		domain.ActOperatorAuthConsumed,
	} {
		if got := len(auditEventsOf(t, w.Env, "", act)); got < 1 {
			t.Errorf("platform audit missing %s", act)
		}
		if got := len(auditEventsOf(t, w.Env, w.net.ID, act)); got < 1 {
			t.Errorf("network audit missing %s", act)
		}
	}

	gotReq, apps := tu.Must2(w.Svc.GetOperatorAuthRequest(w.Ctx, sys, req.ID))
	if gotReq.Status != domain.OpAuthConsumed || len(apps) != 2 {
		t.Fatalf("get request = %+v apps=%d", gotReq, len(apps))
	}
}

func TestOperatorAuthExpiryRejectionCancelAndDuplicateSecondApprover(t *testing.T) {
	e := tu.NewEnvConfig(t, nil, func(cfg *service.Config) {
		cfg.OperatorAuth = domain.OperatorAuthPolicy{
			RequiredApprovals: 3, TotalOperators: 4, SingleOperatorMode: false, RequestTTL: 2 * time.Hour,
		}
	})
	admin := e.Person("admin@example.org")
	net, _ := e.Network(admin, "demo", nil)
	sys := opActor("Alice")
	h := paramsHash(t, map[string]any{"limit": 50000})

	// 3-of-4: duplicate 2nd approver (case/space-insensitive) refused.
	r1 := tu.Must(e.Svc.ProposeOperatorAuth(e.Ctx, sys, service.ProposeOperatorAuthInput{
		NetworkID: net.ID, Operation: domain.OpNetworkLimitsRaise, TargetRef: net.ID, ParamsHash: h, Reason: "grow limit", Operator: "Alice",
	}))
	r1 = tu.Must(e.Svc.ApproveOperatorAuth(e.Ctx, opActor("Bob Smith"), r1.ID, "Bob Smith", "ok"))
	if r1.Status != domain.OpAuthPending {
		t.Fatalf("2-of-3 approvals should still be pending: %s", r1.Status)
	}
	_, err := e.Svc.ApproveOperatorAuth(e.Ctx, opActor("  bob   smith "), r1.ID, "  bob   smith ", "retry")
	wantCode(t, err, domain.ErrForbidden)

	// Rejecting prevents consumption and approval.
	r1 = tu.Must(e.Svc.RejectOperatorAuth(e.Ctx, opActor("Carol"), r1.ID, "Carol", "too high"))
	if r1.Status != domain.OpAuthRejected {
		t.Fatalf("status = %s, want rejected", r1.Status)
	}
	_, err = e.Svc.ApproveOperatorAuth(e.Ctx, opActor("Dana"), r1.ID, "Dana", "late approve")
	wantCode(t, err, domain.ErrInvalidState)
	_, err = e.Svc.ConsumeOperatorAuth(e.Ctx, sys, service.ConsumeOperatorAuthInput{
		RequestID: r1.ID, NetworkID: net.ID, Operation: domain.OpNetworkLimitsRaise, TargetRef: net.ID, ParamsHash: h, ConsumedBy: "Alice",
	})
	wantCode(t, err, domain.ErrInvalidState)
	if len(auditEventsOf(t, e, net.ID, domain.ActOperatorAuthRejected)) != 1 {
		t.Error("expected operator_auth.rejected audit event")
	}

	// Cancel: non-proposer refused; proposer succeeds.
	r2 := tu.Must(e.Svc.ProposeOperatorAuth(e.Ctx, sys, service.ProposeOperatorAuthInput{
		NetworkID: net.ID, Operation: domain.OpCreditLimitRaise, TargetRef: "m1", ParamsHash: h, Reason: "raise", Operator: "Alice",
	}))
	_, err = e.Svc.CancelOperatorAuth(e.Ctx, opActor("Bob"), r2.ID, "Bob", "not mine")
	wantCode(t, err, domain.ErrForbidden)
	r2 = tu.Must(e.Svc.CancelOperatorAuth(e.Ctx, sys, r2.ID, "Alice", "mistake"))
	if r2.Status != domain.OpAuthCancelled {
		t.Fatalf("status = %s, want cancelled", r2.Status)
	}
	if len(auditEventsOf(t, e, net.ID, domain.ActOperatorAuthCancelled)) != 1 {
		t.Error("expected operator_auth.cancelled audit event")
	}

	// Expiry boundary: valid at expires_at - 1s, expired at expires_at.
	r3 := tu.Must(e.Svc.ProposeOperatorAuth(e.Ctx, sys, service.ProposeOperatorAuthInput{
		NetworkID: net.ID, Operation: domain.OpPlatformSuspend, TargetRef: net.ID, ParamsHash: h, Reason: "abuse", Operator: "Alice",
	}))
	e.Clock.Advance(2*time.Hour - time.Second)
	r3 = tu.Must(e.Svc.ApproveOperatorAuth(e.Ctx, opActor("Bob"), r3.ID, "Bob", "second"))
	if r3.Status != domain.OpAuthPending {
		t.Fatalf("expected still pending at TTL-1s, got %s", r3.Status)
	}
	e.Clock.Advance(time.Second) // exact expiry boundary
	_, err = e.Svc.ApproveOperatorAuth(e.Ctx, opActor("Carol"), r3.ID, "Carol", "third")
	wantCode(t, err, domain.ErrInvalidState)
	got3, _ := tu.Must2(e.Svc.GetOperatorAuthRequest(e.Ctx, sys, r3.ID))
	if got3.Status != domain.OpAuthExpired {
		t.Fatalf("lazy expiry status = %s, want expired", got3.Status)
	}
	if len(auditEventsOf(t, e, net.ID, domain.ActOperatorAuthExpired)) != 1 {
		t.Error("expected operator_auth.expired audit event")
	}
	// Sweep is idempotent.
	if n := tu.Must(e.Svc.ExpireOperatorAuthRequests(e.Ctx, sys)); n != 0 {
		t.Errorf("second expire sweep closed %d, want 0", n)
	}
}

func TestOperatorAuthSingleOperatorModeDisclosure(t *testing.T) {
	e := tu.NewEnvConfig(t, nil, func(cfg *service.Config) {
		cfg.OperatorAuth = domain.OperatorAuthPolicy{
			RequiredApprovals: 1, TotalOperators: 1, SingleOperatorMode: true, RequestTTL: 4 * time.Hour,
		}
	})
	admin := e.Person("admin@example.org")
	net, _ := e.Network(admin, "solo", nil)
	sys := opActor("Solo Operator")
	h := paramsHash(t, map[string]any{"reset": true})

	st := tu.Must(e.Svc.OperatorAuthStatus(e.Ctx, sys))
	if !st.Policy.SingleOperatorMode || !strings.Contains(st.TrustSummary, "1-of-1") {
		t.Fatalf("single-operator status not disclosed: %+v", st)
	}
	req := tu.Must(e.Svc.ProposeOperatorAuth(e.Ctx, sys, service.ProposeOperatorAuthInput{
		NetworkID: net.ID, Operation: domain.OpAdminCredentialReset, TargetRef: "admin-1", ParamsHash: h, Reason: "locked out", Operator: "Solo Operator",
	}))
	if req.Status != domain.OpAuthApproved || !req.SingleOperatorMode {
		t.Fatalf("expected immediate approval in single-operator mode: %+v", req)
	}
	// Platform and network audits both flag single_operator_mode=true and trust_warning.
	for _, scope := range []string{"", net.ID} {
		evs := auditEventsOf(t, e, scope, domain.ActOperatorAuthProposed)
		if len(evs) != 1 {
			t.Fatalf("scope %q proposed events = %d, want 1", scope, len(evs))
		}
		var after map[string]any
		if err := json.Unmarshal([]byte(evs[0].SummaryAfter), &after); err != nil {
			t.Fatal(err)
		}
		if after["single_operator_mode"] != true {
			t.Errorf("scope %q missing single_operator_mode=true: %v", scope, after)
		}
		if warn, ok := after["trust_warning"].(string); !ok || !strings.Contains(warn, "Single-operator") {
			t.Errorf("scope %q missing trust_warning: %v", scope, after)
		}
	}
	// Still single-use (replay refused).
	tu.Must(e.Svc.ConsumeOperatorAuth(e.Ctx, sys, service.ConsumeOperatorAuthInput{
		RequestID: req.ID, NetworkID: net.ID, Operation: domain.OpAdminCredentialReset, TargetRef: "admin-1", ParamsHash: h, ConsumedBy: "Solo Operator",
	}))
	_, err := e.Svc.ConsumeOperatorAuth(e.Ctx, sys, service.ConsumeOperatorAuthInput{
		RequestID: req.ID, NetworkID: net.ID, Operation: domain.OpAdminCredentialReset, TargetRef: "admin-1", ParamsHash: h, ConsumedBy: "Solo Operator",
	})
	wantCode(t, err, domain.ErrInvalidState)
}

func TestOperatorAuthRosterEnforcementAndFailClosed(t *testing.T) {
	w := newWorld(t, nil)
	sys := opActor("Alice")
	alice := tu.Must(w.Svc.RegisterOperatorIdentity(w.Ctx, sys, "Alice"))
	bob := tu.Must(w.Svc.RegisterOperatorIdentity(w.Ctx, sys, "Bob"))
	// Duplicate with different case/whitespace refused.
	_, err := w.Svc.RegisterOperatorIdentity(w.Ctx, sys, "  alice  ")
	wantCode(t, err, domain.ErrConflict)

	st := tu.Must(w.Svc.OperatorAuthStatus(w.Ctx, sys))
	if !st.RosterEnforced || st.ActiveOperators != 2 {
		t.Fatalf("unexpected roster status: %+v", st)
	}

	h := paramsHash(t, map[string]any{"op": "suspend"})
	// Unregistered operator cannot propose.
	_, err = w.Svc.ProposeOperatorAuth(w.Ctx, opActor("Mallory"), service.ProposeOperatorAuthInput{
		NetworkID: w.net.ID, Operation: domain.OpPlatformSuspend, TargetRef: w.net.ID, ParamsHash: h, Reason: "rogue", Operator: "Mallory",
	})
	wantCode(t, err, domain.ErrForbidden)

	req := tu.Must(w.Svc.ProposeOperatorAuth(w.Ctx, sys, service.ProposeOperatorAuthInput{
		NetworkID: w.net.ID, Operation: domain.OpPlatformSuspend, TargetRef: w.net.ID, ParamsHash: h, Reason: "incident", Operator: "Alice",
	}))
	// Unregistered operator cannot approve or reject.
	_, err = w.Svc.ApproveOperatorAuth(w.Ctx, opActor("Mallory"), req.ID, "Mallory", "spoof")
	wantCode(t, err, domain.ErrForbidden)
	_, err = w.Svc.RejectOperatorAuth(w.Ctx, opActor("Mallory"), req.ID, "Mallory", "spoof")
	wantCode(t, err, domain.ErrForbidden)

	// Revoke Bob -> Bob can no longer approve.
	tu.Must(w.Svc.RevokeOperatorIdentity(w.Ctx, sys, bob.Label, "left team"))
	_, err = w.Svc.ApproveOperatorAuth(w.Ctx, opActor("Bob"), req.ID, "Bob", "stale")
	wantCode(t, err, domain.ErrForbidden)

	// Revoke Alice too -> roster remains enforced (fails closed even with 0 active operators!).
	tu.Must(w.Svc.RevokeOperatorIdentity(w.Ctx, sys, alice.ID, "rotated out"))
	st = tu.Must(w.Svc.OperatorAuthStatus(w.Ctx, sys))
	if !st.RosterEnforced || st.ActiveOperators != 0 {
		t.Fatalf("roster must stay enforced after all revoked: %+v", st)
	}
	_, err = w.Svc.ProposeOperatorAuth(w.Ctx, opActor("Stranger"), service.ProposeOperatorAuthInput{
		NetworkID: w.net.ID, Operation: domain.OpPlatformSuspend, TargetRef: w.net.ID, ParamsHash: h, Reason: "bypass", Operator: "Stranger",
	})
	wantCode(t, err, domain.ErrForbidden)
}

func TestAuthorityDBTriggersAndConstraints(t *testing.T) {
	w := newWorld(t, nil)
	sys := opActor("Alice")
	op := tu.Must(w.Svc.RegisterOperatorIdentity(w.Ctx, sys, "Alice"))
	h := paramsHash(t, map[string]any{"x": 1})
	req := tu.Must(w.Svc.ProposeOperatorAuth(w.Ctx, sys, service.ProposeOperatorAuthInput{
		NetworkID: w.net.ID, Operation: domain.OpBreakGlassOpen, TargetRef: "bg", ParamsHash: h, Reason: "check", Operator: "Alice",
	}))
	del := tu.Must(w.Svc.GrantDelegation(w.Ctx, w.admin, w.net.ID, service.GrantDelegationInput{
		GranteeMemberID: w.aM.ID, Scope: domain.ScopeAnnouncements, Reason: "news editor", TTL: 24 * time.Hour,
	}))
	db := w.Store.DB()

	for name, q := range map[string]string{
		"delete operator":        `DELETE FROM operator_identities WHERE id = '` + op.ID + `'`,
		"delete request":         `DELETE FROM operator_auth_requests WHERE id = '` + req.ID + `'`,
		"update request body":    `UPDATE operator_auth_requests SET target_ref = 'tampered' WHERE id = '` + req.ID + `'`,
		"update approval":        `UPDATE operator_auth_approvals SET decision = 'reject' WHERE request_id = '` + req.ID + `'`,
		"delete approval":        `DELETE FROM operator_auth_approvals WHERE request_id = '` + req.ID + `'`,
		"delete delegation":      `DELETE FROM authority_delegations WHERE id = '` + del.ID + `'`,
		"self delegation":        `INSERT INTO authority_delegations(id,network_id,grantee_member_id,granted_by_member_id,scope,reason,granted_at,expires_at) VALUES ('bad-1','` + w.net.ID + `','` + w.aM.ID + `','` + w.aM.ID + `','announcements','self',1000,2000)`,
		"over 30d delegation":    `INSERT INTO authority_delegations(id,network_id,grantee_member_id,granted_by_member_id,scope,reason,granted_at,expires_at) VALUES ('bad-2','` + w.net.ID + `','` + w.aM.ID + `','` + w.adminM.ID + `','audit_observer','long',1000,2592001001)`,
		"silent 1-of-3 request":  `INSERT INTO operator_auth_requests(id,network_id,operation,target_ref,params_hash,reason,proposed_by,required_approvals,total_operators,single_operator_mode,status,created_at,expires_at) VALUES ('bad-3','','break_glass_open','bg','h','r','op',1,3,0,'pending',1000,86401000)`,
		"misleading single mode": `INSERT INTO operator_auth_requests(id,network_id,operation,target_ref,params_hash,reason,proposed_by,required_approvals,total_operators,single_operator_mode,status,created_at,expires_at) VALUES ('bad-4','','break_glass_open','bg','h','r','op',2,3,1,'pending',1000,86401000)`,
	} {
		if _, err := db.Exec(q); err == nil {
			t.Errorf("DB allowed forbidden statement: %s", name)
		}
	}
}

func TestDelegationScopedActionsAndStrictNonEscalation(t *testing.T) {
	w := newWorld(t, func(p *domain.Policy) { p.JoinMode = domain.JoinApproval })
	c, cM := w.Member(w.admin, w.net, "cara@example.org")

	// Grant narrow scopes to A (announcements), B (dispute_moderation), and C (membership_review).
	dAnn := tu.Must(w.Svc.GrantDelegation(w.Ctx, w.admin, w.net.ID, service.GrantDelegationInput{
		GranteeMemberID: w.aM.ID, Scope: domain.ScopeAnnouncements, Reason: "publish notices", TTL: 48 * time.Hour,
	}))
	tu.Must(w.Svc.GrantDelegation(w.Ctx, w.admin, w.net.ID, service.GrantDelegationInput{
		GranteeMemberID: w.bM.ID, Scope: domain.ScopeDisputeModeration, Reason: "review reports", TTL: 48 * time.Hour,
	}))
	tu.Must(w.Svc.GrantDelegation(w.Ctx, w.admin, w.net.ID, service.GrantDelegationInput{
		GranteeMemberID: cM.ID, Scope: domain.ScopeMembershipReview, Reason: "welcome members", TTL: 48 * time.Hour,
	}))

	// Duplicate live delegation refused; invalid inputs refused.
	_, err := w.Svc.GrantDelegation(w.Ctx, w.admin, w.net.ID, service.GrantDelegationInput{
		GranteeMemberID: w.aM.ID, Scope: domain.ScopeAnnouncements, Reason: "duplicate", TTL: 24 * time.Hour,
	})
	wantCode(t, err, domain.ErrConflict)
	_, err = w.Svc.GrantDelegation(w.Ctx, w.admin, w.net.ID, service.GrantDelegationInput{
		GranteeMemberID: w.adminM.ID, Scope: domain.ScopeAnnouncements, Reason: "self", TTL: 24 * time.Hour,
	})
	wantCode(t, err, domain.ErrForbidden)
	_, err = w.Svc.GrantDelegation(w.Ctx, w.admin, w.net.ID, service.GrantDelegationInput{
		GranteeMemberID: w.aM.ID, Scope: domain.ScopeAuditObserver, Reason: "too long", TTL: 31 * 24 * time.Hour,
	})
	wantCode(t, err, domain.ErrValidation)

	// SEC-012 inbox notice delivered to delegate.
	if !hasKind(w.inbox(w.a), service.NotifDelegationGranted) {
		t.Error("grantee did not receive delegation.granted notice")
	}

	// 1. announcements delegate can create and delete announcements (audited as member + delegated_scope).
	ann := tu.Must(w.Svc.CreateAnnouncement(w.Ctx, w.a, w.net.ID, service.AnnouncementInput{
		Title: "Market Day", Body: "Saturday at 10:00", IdempotencyKey: w.Key(),
	}))
	if err := w.Svc.DeleteAnnouncement(w.Ctx, w.a, w.net.ID, ann.ID); err != nil {
		t.Fatalf("announcements delegate delete failed: %v", err)
	}
	annEvs := auditEventsOf(t, w.Env, w.net.ID, domain.ActAnnouncementCreated)
	if len(annEvs) != 1 || annEvs[0].ActorType != domain.ActorMember || !strings.Contains(annEvs[0].SummaryAfter, `"delegated_scope":"announcements"`) {
		t.Fatalf("unexpected announcement audit event: %+v", annEvs)
	}
	// Out-of-scope actions refused for announcements delegate.
	_, err = w.Svc.ListReports(w.Ctx, w.a, w.net.ID, "", service.Page{})
	wantCode(t, err, domain.ErrForbidden)
	_, _, err = w.Svc.CreateInvitation(w.Ctx, w.a, w.net.ID, service.InviteInput{})
	wantCode(t, err, domain.ErrForbidden)
	_, err = w.Svc.AdminListAnnouncements(w.Ctx, w.a, w.net.ID, service.Page{})
	wantCode(t, err, domain.ErrForbidden)

	// 2. dispute_moderation delegate can list/handle independent reports, but NOT reports about themselves.
	listingA := w.listing(w.a, "Chairs")
	repOnA := tu.Must(w.report(c, "listing", listingA, "spam", "test"))
	repOnB := tu.Must(w.report(w.a, "member", w.bM.ID, "other", "about delegate"))
	queue := tu.Must(w.Svc.ListReports(w.Ctx, w.b, w.net.ID, "open", service.Page{}))
	if len(queue) != 1 || queue[0].ID != repOnA {
		t.Fatalf("delegate queue should only show independent report: %+v", queue)
	}
	_, err = w.Svc.HandleReport(w.Ctx, w.b, w.net.ID, service.HandleReportInput{ReportID: repOnB, IdempotencyKey: w.Key()})
	wantCode(t, err, domain.ErrNotFound)
	handled := tu.Must(w.Svc.HandleReport(w.Ctx, w.b, w.net.ID, service.HandleReportInput{ReportID: repOnA, Note: "reviewed", IdempotencyKey: w.Key()}))
	if handled.Status != "handled" {
		t.Fatalf("report status = %s", handled.Status)
	}
	_, err = w.Svc.CreateAnnouncement(w.Ctx, w.b, w.net.ID, service.AnnouncementInput{Title: "No", Body: "No", IdempotencyKey: w.Key()})
	wantCode(t, err, domain.ErrForbidden)

	// 3. membership_review delegate can create invitations and decide join requests.
	_, inv := tu.Must2(w.Svc.CreateInvitation(w.Ctx, c, w.net.ID, service.InviteInput{}))
	if inv.ID == "" {
		t.Fatal("expected invitation id")
	}
	_, pendM := w.joinPending("dana@example.org")
	approved := tu.Must(w.Svc.DecideJoinRequest(w.Ctx, c, w.net.ID, pendM.ID, true, "verified neighbour"))
	if approved.Status != domain.MemberActive {
		t.Fatalf("expected active member, got %s", approved.Status)
	}

	// STRICT non-escalation: even with all 3 scopes, member CANNOT perform privileged admin actions!
	tu.Must(w.Svc.GrantDelegation(w.Ctx, w.admin, w.net.ID, service.GrantDelegationInput{
		GranteeMemberID: w.aM.ID, Scope: domain.ScopeDisputeModeration, Reason: "extra", TTL: 48 * time.Hour,
	}))
	tu.Must(w.Svc.GrantDelegation(w.Ctx, w.admin, w.net.ID, service.GrantDelegationInput{
		GranteeMemberID: w.aM.ID, Scope: domain.ScopeMembershipReview, Reason: "extra", TTL: 48 * time.Hour,
	}))
	lim := int64(50000)
	_, err = w.Svc.CreateAdjustment(w.Ctx, w.a, w.net.ID, service.AdjustInput{MemberID: w.bM.ID, Amount: 100, Direction: service.AdjustCredit, Reason: "bad", IdempotencyKey: w.Key()})
	wantCode(t, err, domain.ErrForbidden)
	err = w.Svc.SetCreditLimit(w.Ctx, w.a, w.net.ID, service.SetLimitInput{MemberID: w.bM.ID, Limit: &lim, Reason: "bad"})
	wantCode(t, err, domain.ErrForbidden)
	pol := w.net.Policy
	pol.DefaultCreditLimit = 99999
	_, err = w.Svc.UpdatePolicy(w.Ctx, w.a, w.net.ID, service.PolicyChange{Policy: pol, Reason: "bad"})
	wantCode(t, err, domain.ErrForbidden)
	err = w.Svc.AssignRole(w.Ctx, w.a, w.net.ID, w.bM.ID, domain.RoleAdmin)
	wantCode(t, err, domain.ErrForbidden)
	err = w.Svc.SuspendMember(w.Ctx, w.a, w.net.ID, w.bM.ID, "bad")
	wantCode(t, err, domain.ErrForbidden)
	_, err = w.Svc.DepartMember(w.Ctx, w.a, w.net.ID, service.DepartInput{MemberID: w.bM.ID, Reason: "bad"})
	wantCode(t, err, domain.ErrForbidden)
	_, err = w.Svc.GrantDelegation(w.Ctx, w.a, w.net.ID, service.GrantDelegationInput{
		GranteeMemberID: w.bM.ID, Scope: domain.ScopeAuditObserver, Reason: "sub-delegate", TTL: 24 * time.Hour,
	})
	wantCode(t, err, domain.ErrForbidden)
	// Cannot revoke someone else's delegation.
	_, err = w.Svc.RevokeDelegation(w.Ctx, w.b, w.net.ID, dAnn.ID, "not mine")
	wantCode(t, err, domain.ErrForbidden)

	// Privacy by default: member lists only their own; admin lists all.
	aList := tu.Must(w.Svc.ListDelegations(w.Ctx, w.a, w.net.ID, true, service.Page{}))
	if len(aList) != 3 {
		t.Fatalf("a own delegations = %d, want 3", len(aList))
	}
	for _, d := range aList {
		if d.GranteeMemberID != w.aM.ID {
			t.Errorf("member saw another member's delegation: %+v", d)
		}
	}
	adminList := tu.Must(w.Svc.ListDelegations(w.Ctx, w.admin, w.net.ID, true, service.Page{}))
	if len(adminList) != 5 {
		t.Fatalf("admin delegations = %d, want 5", len(adminList))
	}

	// membership_review delegate refused while network is suspended.
	if err := w.Svc.SuspendNetwork(w.Ctx, w.admin, w.net.ID, "pause"); err != nil {
		t.Fatal(err)
	}
	_, _, err = w.Svc.CreateInvitation(w.Ctx, c, w.net.ID, service.InviteInput{})
	wantCode(t, err, domain.ErrInvalidState)
}

func TestDelegationAntiEscalationBGAndTempAdmin(t *testing.T) {
	// Break-glass admin cannot grant or revoke delegations.
	w1 := newWorld(t, nil)
	d := tu.Must(w1.Svc.GrantDelegation(w1.Ctx, w1.admin, w1.net.ID, service.GrantDelegationInput{
		GranteeMemberID: w1.bM.ID, Scope: domain.ScopeAnnouncements, Reason: "news", TTL: 24 * time.Hour,
	}))
	sys := opActor("Olga")
	tu.Must(w1.Svc.OpenBreakGlass(w1.Ctx, sys, service.OpenBreakGlassInput{
		Network: w1.net.ID, Operator: "Olga", SecondOperator: "Sam", Reason: "support",
	}))
	tu.Must(w1.Svc.GrantBreakGlassAdmin(w1.Ctx, sys, service.GrantBreakGlassInput{
		Network: w1.net.ID, Login: "ana@example.org", Reason: "temporary support",
	}))
	_, err := w1.Svc.GrantDelegation(w1.Ctx, w1.a, w1.net.ID, service.GrantDelegationInput{
		GranteeMemberID: w1.bM.ID, Scope: domain.ScopeDisputeModeration, Reason: "escalate", TTL: 24 * time.Hour,
	})
	wantCode(t, err, domain.ErrForbidden)
	_, err = w1.Svc.RevokeDelegation(w1.Ctx, w1.a, w1.net.ID, d.ID, "bg revoke")
	wantCode(t, err, domain.ErrForbidden)

	// GOV-021 temporary admin cannot grant or revoke delegations.
	w2 := newWorld(t, nil)
	d2 := tu.Must(w2.Svc.GrantDelegation(w2.Ctx, w2.admin, w2.net.ID, service.GrantDelegationInput{
		GranteeMemberID: w2.bM.ID, Scope: domain.ScopeAnnouncements, Reason: "news", TTL: 24 * time.Hour,
	}))
	w2.appointed(t) // w2.a is now a GOV-021 tempAdmin
	_, err = w2.Svc.GrantDelegation(w2.Ctx, w2.a, w2.net.ID, service.GrantDelegationInput{
		GranteeMemberID: w2.bM.ID, Scope: domain.ScopeDisputeModeration, Reason: "temp escalate", TTL: 24 * time.Hour,
	})
	wantCode(t, err, domain.ErrForbidden)
	_, err = w2.Svc.RevokeDelegation(w2.Ctx, w2.a, w2.net.ID, d2.ID, "temp revoke")
	wantCode(t, err, domain.ErrForbidden)
}

func TestDelegationExpiryBoundaryRevocationAndSelfRenunciation(t *testing.T) {
	w := newWorld(t, nil)

	// 1. Exact clock boundary expiry: works at expires_at - 1s, refused immediately at expires_at.
	dExp := tu.Must(w.Svc.GrantDelegation(w.Ctx, w.admin, w.net.ID, service.GrantDelegationInput{
		GranteeMemberID: w.aM.ID, Scope: domain.ScopeAnnouncements, Reason: "week duty", TTL: 2 * time.Hour,
	}))
	w.Clock.Advance(2*time.Hour - time.Second)
	tu.Must(w.Svc.CreateAnnouncement(w.Ctx, w.a, w.net.ID, service.AnnouncementInput{
		Title: "Still Active", Body: "1s before expiry", IdempotencyKey: w.Key(),
	}))
	w.Clock.Advance(time.Second) // exact expiry instant
	_, err := w.Svc.CreateAnnouncement(w.Ctx, w.a, w.net.ID, service.AnnouncementInput{
		Title: "Too Late", Body: "at expiry", IdempotencyKey: w.Key(),
	})
	wantCode(t, err, domain.ErrForbidden)

	// Sweep audits delegation.expired and notifies grantee (and is idempotent).
	if n := tu.Must(w.Svc.ExpireDelegations(w.Ctx, opActor("sys"))); n != 1 {
		t.Fatalf("expired count = %d, want 1", n)
	}
	if n := tu.Must(w.Svc.ExpireDelegations(w.Ctx, opActor("sys"))); n != 0 {
		t.Fatalf("second expire count = %d, want 0", n)
	}
	if len(auditEventsOf(t, w.Env, w.net.ID, domain.ActDelegationExpired)) != 1 {
		t.Error("expected delegation.expired audit event")
	}
	if !hasKind(w.inbox(w.a), service.NotifDelegationExpired) {
		t.Error("grantee missing delegation.expired notice")
	}
	// Already expired delegation cannot be revoked.
	_, err = w.Svc.RevokeDelegation(w.Ctx, w.admin, w.net.ID, dExp.ID, "late")
	wantCode(t, err, domain.ErrInvalidState)

	// 2. Admin revocation stops access immediately.
	dAdmin := tu.Must(w.Svc.GrantDelegation(w.Ctx, w.admin, w.net.ID, service.GrantDelegationInput{
		GranteeMemberID: w.aM.ID, Scope: domain.ScopeAnnouncements, Reason: "re-granted", TTL: 24 * time.Hour,
	}))
	tu.Must(w.Svc.RevokeDelegation(w.Ctx, w.admin, w.net.ID, dAdmin.ID, "rotation"))
	_, err = w.Svc.CreateAnnouncement(w.Ctx, w.a, w.net.ID, service.AnnouncementInput{
		Title: "Blocked", Body: "revoked", IdempotencyKey: w.Key(),
	})
	wantCode(t, err, domain.ErrForbidden)
	if !hasKind(w.inbox(w.a), service.NotifDelegationRevoked) {
		t.Error("grantee missing delegation.revoked notice")
	}

	// 3. Member self-renunciation stops access immediately and audits self_renounced=true.
	dSelf := tu.Must(w.Svc.GrantDelegation(w.Ctx, w.admin, w.net.ID, service.GrantDelegationInput{
		GranteeMemberID: w.bM.ID, Scope: domain.ScopeAnnouncements, Reason: "volunteer", TTL: 24 * time.Hour,
	}))
	rev := tu.Must(w.Svc.RevokeDelegation(w.Ctx, w.b, w.net.ID, dSelf.ID, ""))
	if rev.RevokedAt == nil || rev.RevokedBy != w.bM.ID {
		t.Fatalf("unexpected self-renounce record: %+v", rev)
	}
	_, err = w.Svc.CreateAnnouncement(w.Ctx, w.b, w.net.ID, service.AnnouncementInput{
		Title: "Blocked", Body: "renounced", IdempotencyKey: w.Key(),
	})
	wantCode(t, err, domain.ErrForbidden)
	revEvs := auditEventsOf(t, w.Env, w.net.ID, domain.ActDelegationRevoked)
	if len(revEvs) != 2 || !strings.Contains(revEvs[1].SummaryAfter, `"self_renounced":true`) {
		t.Fatalf("expected self_renounced=true in audit: %+v", revEvs)
	}
}
