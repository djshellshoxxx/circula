package service_test

import (
	"encoding/json"
	"errors"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/djshellshoxxx/circula/internal/domain"
	"github.com/djshellshoxxx/circula/internal/passwordwork"
	"github.com/djshellshoxxx/circula/internal/service"
	"github.com/djshellshoxxx/circula/internal/store"
	tu "github.com/djshellshoxxx/circula/internal/testutil"
)

// WS-1 (A3-F02, DEC-014): break-glass-only administrators cannot reinstate a
// suspended administrator or dispute reviewer, because reinstatement reactivates
// their lasting privileged role. Reinstating an ordinary member stays allowed.
func TestCIRFND03BreakGlassCannotReinstateSuspendedAdminOrReviewer(t *testing.T) {
	d, carol, _ := bgCarol(t)
	// Add a reviewer and a second suspended administrator (keep founder active).
	_, revM := d.Member(d.admin, d.net, "rev@example.org")
	tu.Must(0, d.Svc.AssignRole(d.Ctx, d.admin, d.net.ID, revM.ID, domain.RoleReviewer))
	tu.Must(0, d.Svc.SuspendMember(d.Ctx, d.admin, d.net.ID, d.admin2M.ID, "under review"))
	tu.Must(0, d.Svc.SuspendMember(d.Ctx, d.admin, d.net.ID, revM.ID, "under review"))
	tu.Must(0, d.Svc.SuspendMember(d.Ctx, d.admin, d.net.ID, d.bM.ID, "under review"))

	auditBefore := count(t, d.Env, `SELECT COUNT(*) FROM audit_events WHERE network_id = ?`, d.net.ID)
	for _, tc := range []struct {
		name string
		id   string
	}{
		{"suspended_admin", d.admin2M.ID},
		{"suspended_reviewer", revM.ID},
	} {
		t.Run(tc.name, func(t *testing.T) {
			err := d.Svc.RestoreMember(d.Ctx, carol, d.net.ID, tc.id, "reinstating privileged role")
			wantCode(t, err, domain.ErrForbidden)
			if !strings.Contains(err.Error(), "break-glass") {
				t.Fatalf("refusal must name break-glass: %v", err)
			}
			got := tu.Must(d.Svc.AdminGetMember(d.Ctx, d.admin, d.net.ID, tc.id))
			if got.Status != domain.MemberSuspended {
				t.Fatalf("refused reinstate changed status to %s", got.Status)
			}
		})
	}
	if auditAfter := count(t, d.Env, `SELECT COUNT(*) FROM audit_events WHERE network_id = ?`, d.net.ID); auditAfter != auditBefore {
		t.Fatalf("refused break-glass reinstatements wrote %d audit events", auditAfter-auditBefore)
	}
	// Control: break-glass admin may still reinstate an ordinary suspended member.
	if err := d.Svc.RestoreMember(d.Ctx, carol, d.net.ID, d.bM.ID, "cleared ordinary member"); err != nil {
		t.Fatalf("ordinary member reinstatement refused: %v", err)
	}
	// Control: a lasting administrator can reinstate both suspended privileged members.
	if err := d.Svc.RestoreMember(d.Ctx, d.admin, d.net.ID, d.admin2M.ID, "lasting admin restores admin"); err != nil {
		t.Fatalf("lasting admin restoring admin: %v", err)
	}
	if err := d.Svc.RestoreMember(d.Ctx, d.admin, d.net.ID, revM.ID, "lasting admin restores reviewer"); err != nil {
		t.Fatalf("lasting admin restoring reviewer: %v", err)
	}
	if rep := tu.Must(d.Svc.VerifyLedger(d.Ctx, d.admin, d.net.ID)); !rep.OK {
		t.Fatalf("ledger verify failed: %v", rep.Findings)
	}
}

// Reviewer finding (low): a suspended member whose administrator authority comes
// only from a live break-glass grant has no persisted role, so the reinstate
// guard must apply the live grant to the target before judging it privileged.
func TestCIRFND03BreakGlassCannotReinstateSuspendedBreakGlassGrantee(t *testing.T) {
	d, carol, _ := bgCarol(t)
	_, daveM := d.Member(d.admin, d.net, "dave@example.org")
	tu.Must(d.Svc.GrantBreakGlassAdmin(d.Ctx, sys, service.GrantBreakGlassInput{
		Network: d.net.ID, Login: "dave@example.org", Reason: "Second temporary recovery access"}))
	tu.Must(0, d.Svc.SuspendMember(d.Ctx, d.admin, d.net.ID, daveM.ID, "under review"))

	err := d.Svc.RestoreMember(d.Ctx, carol, d.net.ID, daveM.ID, "reinstating break-glass grantee")
	wantCode(t, err, domain.ErrForbidden)
	got := tu.Must(d.Svc.AdminGetMember(d.Ctx, d.admin, d.net.ID, daveM.ID))
	if got.Status != domain.MemberSuspended {
		t.Fatalf("refused reinstate changed status to %s", got.Status)
	}
	// Control: a lasting administrator may reinstate the grantee.
	if err := d.Svc.RestoreMember(d.Ctx, d.admin, d.net.ID, daveM.ID, "lasting admin restores grantee"); err != nil {
		t.Fatalf("lasting admin restoring grantee: %v", err)
	}
}

// WS-2 (A3-04, DEC-014 d): suspended administrators retain RoleAdmin and can be
// reinstated, so operator credential operations (reset-password, reset-mfa,
// unlock) must also require a live break-glass session for their network.
func TestCIRFND03SuspendedAdminRequiresBreakGlassForOperatorCredentialOps(t *testing.T) {
	d := newDC(t)
	enrol(t, d.Env, d.admin2)
	tu.Must(0, d.Svc.SuspendMember(d.Ctx, d.admin, d.net.ID, d.admin2M.ID, "temporary suspension"))
	// Seed a login throttle entry for the suspended admin.
	if err := d.Store.Update(d.Ctx, func(tx store.Tx) error {
		return tx.PutThrottle("admin2@example.org", 5, d.Clock.Now().Add(time.Hour))
	}); err != nil {
		t.Fatal(err)
	}
	op := domain.SystemActor("test-operator")
	if _, err := d.Svc.OperatorResetPassword(d.Ctx, op, "admin2@example.org", "ticket 101"); domain.CodeOf(err) != domain.CodeForbidden || !strings.Contains(err.Error(), "demo") {
		t.Fatalf("OperatorResetPassword on suspended admin without break-glass: %v", err)
	}
	if err := d.Svc.OperatorResetMFA(d.Ctx, op, "admin2@example.org", "ticket 101"); domain.CodeOf(err) != domain.CodeForbidden || !strings.Contains(err.Error(), "demo") {
		t.Fatalf("OperatorResetMFA on suspended admin without break-glass: %v", err)
	}
	if _, err := d.Svc.OperatorUnlockLogin(d.Ctx, op, "admin2@example.org"); domain.CodeOf(err) != domain.CodeForbidden || !strings.Contains(err.Error(), "demo") {
		t.Fatalf("OperatorUnlockLogin on suspended admin without break-glass: %v", err)
	}
	if n := count(t, d.Env, `SELECT COUNT(*) FROM person_mfa WHERE person_id = ?`, d.admin2.PersonID); n != 1 {
		t.Fatalf("refused reset-mfa modified person_mfa: %d", n)
	}
	if n := count(t, d.Env, `SELECT COUNT(*) FROM login_throttle WHERE login = 'admin2@example.org'`); n != 1 {
		t.Fatalf("refused unlock modified login_throttle: %d", n)
	}
	// With an open break-glass session, all three succeed.
	d.openBG(time.Hour)
	tmpPw := tu.Must(d.Svc.OperatorResetPassword(d.Ctx, op, "admin2@example.org", "ticket 101"))
	if err := d.Svc.OperatorResetMFA(d.Ctx, op, "admin2@example.org", "ticket 101"); err != nil {
		t.Fatalf("OperatorResetMFA with break-glass: %v", err)
	}
	if _, err := d.Svc.OperatorUnlockLogin(d.Ctx, op, "admin2@example.org"); err != nil {
		t.Fatalf("OperatorUnlockLogin with break-glass: %v", err)
	}
	// Re-enrol using the temporary password, then advance past session expiry: all three are refused again.
	tu.Must(0, d.Svc.ChangePassword(d.Ctx, d.admin2, tmpPw, pw))
	enrol(t, d.Env, d.admin2)
	d.Clock.Advance(time.Hour)
	wantCode(t, d.Svc.OperatorResetMFA(d.Ctx, op, "admin2@example.org", "ticket 102"), domain.ErrForbidden)
	if _, err := d.Svc.OperatorResetPassword(d.Ctx, op, "admin2@example.org", "ticket 102"); domain.CodeOf(err) != domain.CodeForbidden {
		t.Fatalf("OperatorResetPassword after expiry: %v", err)
	}
	if _, err := d.Svc.OperatorUnlockLogin(d.Ctx, op, "admin2@example.org"); domain.CodeOf(err) != domain.CodeForbidden {
		t.Fatalf("OperatorUnlockLogin after expiry: %v", err)
	}
}

// WS-4 (SEC-013): when multiple live break-glass sessions are open for the same
// network, omitting an explicit session ID must fail closed rather than silently
// binding to whichever session happens to be newest.
func TestCIRFND03MultipleLiveBreakGlassSessionsFailClosedWithoutSessionID(t *testing.T) {
	w := newWorld(t, nil)
	s1 := w.openBG(time.Hour)
	s2 := tu.Must(w.Svc.OpenBreakGlass(w.Ctx, sys, service.OpenBreakGlassInput{
		Network: "demo", Operator: "Mina", SecondOperator: "Noor", Reason: "ticket 43: parallel audit", TTL: 4 * time.Hour,
	}))
	if s1.ID == s2.ID {
		t.Fatal("expected distinct sessions")
	}
	if _, err := w.Svc.GrantBreakGlassAdmin(w.Ctx, sys, service.GrantBreakGlassInput{
		Network: "demo", Login: "ana@example.org", Reason: "ticket 42",
	}); err == nil || !strings.Contains(strings.ToLower(err.Error()), "session") {
		t.Fatalf("GrantBreakGlassAdmin with ambiguous sessions must fail closed naming session: %v", err)
	}
	if err := w.Svc.OperatorSetDualControl(w.Ctx, sys, "demo", 1000, "ticket 42"); err == nil || !strings.Contains(strings.ToLower(err.Error()), "session") {
		t.Fatalf("OperatorSetDualControl with ambiguous sessions must fail closed: %v", err)
	}
	if err := w.Svc.OperatorSetCreditLimit(w.Ctx, sys, service.OperatorCreditLimitInput{
		Network: "demo", Login: "ana@example.org", Limit: 50000, Reason: "ticket 42",
	}); err == nil || !strings.Contains(strings.ToLower(err.Error()), "session") {
		t.Fatalf("OperatorSetCreditLimit with ambiguous sessions must fail closed: %v", err)
	}
	def := int64(50000)
	if err := w.Svc.OperatorSetNetworkLimits(w.Ctx, sys, service.OperatorNetworkLimitsInput{
		Network: "demo", DefaultCreditLimit: &def, Reason: "ticket 42",
	}); err == nil || !strings.Contains(strings.ToLower(err.Error()), "session") {
		t.Fatalf("OperatorSetNetworkLimits with ambiguous sessions must fail closed: %v", err)
	}
	// Closing s2 leaves one unambiguous live session (s1), so calls without explicit session work again.
	tu.Must(w.Svc.CloseBreakGlass(w.Ctx, sys, s2.ID, "done"))
	got := tu.Must(w.Svc.GrantBreakGlassAdmin(w.Ctx, sys, service.GrantBreakGlassInput{
		Network: "demo", Login: "ana@example.org", Reason: "ticket 42",
	}))
	if got.ID != s1.ID {
		t.Fatalf("bound to session %s, want %s", got.ID, s1.ID)
	}
}

// WS-5 (SEC-013, LED-6): every break-glass lifecycle and break-glass-gated
// operator action must attribute the authorizing break-glass session ID,
// operator and second operator in its audit summary at platform and network scope.
func TestCIRFND03OperatorActionsAttributeBreakGlassSessionAndOperators(t *testing.T) {
	w := newWorld(t, nil)
	enrol(t, w.Env, w.admin)
	b := w.openBG(time.Hour) // Olga + Sam Second

	tu.Must(w.Svc.GrantBreakGlassAdmin(w.Ctx, sys, service.GrantBreakGlassInput{
		Network: "demo", Login: "ana@example.org", Reason: "grant access",
	}))
	tu.Must(0, w.Svc.OperatorSetDualControl(w.Ctx, sys, "demo", 500, "set threshold"))
	tu.Must(0, w.Svc.OperatorSetCreditLimit(w.Ctx, sys, service.OperatorCreditLimitInput{
		Network: "demo", Login: "ana@example.org", Limit: 500000, Reason: "raise member limit",
	}))
	def := int64(500000)
	tu.Must(0, w.Svc.OperatorSetNetworkLimits(w.Ctx, sys, service.OperatorNetworkLimitsInput{
		Network: "demo", DefaultCreditLimit: &def, Reason: "raise network default",
	}))
	tu.Must(w.Svc.OperatorResetPassword(w.Ctx, sys, "admin@example.org", "lost password"))
	tu.Must(0, w.Svc.OperatorResetMFA(w.Ctx, sys, "admin@example.org", "lost authenticator"))
	tu.Must(w.Svc.OperatorUnlockLogin(w.Ctx, sys, "admin@example.org"))
	tu.Must(w.Svc.CloseBreakGlass(w.Ctx, sys, b.ID, "repair complete"))

	checkAttr := func(t *testing.T, netID, action, reason string) {
		t.Helper()
		var evs []*domain.AuditEvent
		if err := w.Store.View(w.Ctx, func(tx store.Tx) error {
			var err error
			evs, err = tx.ListAudit(netID, store.AuditFilter{Action: action, Limit: 50})
			return err
		}); err != nil {
			t.Fatal(err)
		}
		var matched *domain.AuditEvent
		for _, ev := range evs {
			if reason == "" || ev.Reason == reason {
				matched = ev
				break
			}
		}
		if matched == nil {
			t.Fatalf("scope %q missing audit event action=%s reason=%q", netID, action, reason)
		}
		var after map[string]any
		if err := json.Unmarshal([]byte(matched.SummaryAfter), &after); err != nil {
			t.Fatalf("scope %q action=%s invalid summary_after %q: %v", netID, action, matched.SummaryAfter, err)
		}
		raw := matched.SummaryAfter
		for _, want := range []string{"Olga", "Sam Second"} {
			if !strings.Contains(raw, want) {
				t.Errorf("scope %q action=%s (%q) missing %q in summary_after=%s", netID, action, reason, want, raw)
			}
		}
		if action != domain.ActBreakGlassOpened && action != domain.ActBreakGlassClosed && !strings.Contains(raw, b.ID) {
			t.Errorf("scope %q action=%s (%q) missing session id %s in summary_after=%s", netID, action, reason, b.ID, raw)
		}
	}

	// Both platform ("") and network (w.net.ID) audit logs must carry full attribution.
	for _, scope := range []string{"", w.net.ID} {
		checkAttr(t, scope, domain.ActBreakGlassRoleGranted, "grant access")
		checkAttr(t, scope, domain.ActPolicyChanged, "set threshold")
		checkAttr(t, scope, domain.ActLimitChanged, "raise member limit")
		checkAttr(t, scope, domain.ActPolicyChanged, "raise network default")
		checkAttr(t, scope, domain.ActBreakGlassClosed, "repair complete")
		checkAttr(t, scope, domain.ActPersonPasswordReset, "lost password")
		checkAttr(t, scope, domain.ActMFAReset, "lost authenticator")
		checkAttr(t, scope, domain.ActLoginUnlocked, "")
	}
	if rep := tu.Must(w.Svc.VerifyLedger(w.Ctx, w.admin, w.net.ID)); !rep.OK {
		t.Fatalf("ledger/audit chain verify failed: %v", rep.Findings)
	}
}

// WS-6 (SEC-005, DEC-006): a wrong password against a legacy lower-cost Argon2id
// hash must perform equal total Argon2id work to an unknown login so timing does
// not leak account existence during parameter upgrades.
func TestCIRFND03LegacyPasswordHashWrongPasswordMatchesUnknownLoginWork(t *testing.T) {
	current := service.Argon2Params{MemoryKiB: 64, Time: 6, Threads: 1, KeyLen: 16, SaltLen: 8}
	legacy := service.Argon2Params{MemoryKiB: 64, Time: 2, Threads: 1, KeyLen: 16, SaltLen: 8}
	e := tu.NewEnvConfig(t, nil, func(c *service.Config) { c.Argon = current })
	a := e.Person("ana@example.org")
	setHash(t, e, a.PersonID, oldHash(t, pw, legacy))

	measureWork := func(login, password string) (uint64, int32) {
		var work uint64
		var evals atomic.Int32
		stop := service.ObserveArgon2(func(p service.Argon2Params) {
			evals.Add(1)
			atomic.AddUint64(&work, uint64(p.MemoryKiB)*uint64(p.Time))
		})
		defer stop()
		_, err := e.Svc.LoginStep(e.Ctx, login, password)
		wantCode(t, err, domain.ErrUnauthenticated)
		return atomic.LoadUint64(&work), evals.Load()
	}

	unknownWork, unknownEvals := measureWork("ghost@example.org", "wrong-passphrase-12345")
	legacyWrongWork, _ := measureWork("ana@example.org", "wrong-passphrase-12345")
	if unknownEvals != 1 || unknownWork != uint64(current.MemoryKiB)*uint64(current.Time) {
		t.Fatalf("unknown login work=%d evals=%d", unknownWork, unknownEvals)
	}
	if legacyWrongWork != unknownWork {
		t.Fatalf("legacy hash wrong-password work=%d != unknown login work=%d (timing oracle)", legacyWrongWork, unknownWork)
	}
	// Correct password still upgrades cleanly without extra padding beyond verify+rehash.
	var okEvals atomic.Int32
	stop := service.ObserveArgon2(func(service.Argon2Params) { okEvals.Add(1) })
	_, err := e.Svc.LoginStep(e.Ctx, "ana@example.org", pw)
	stop()
	if err != nil {
		t.Fatalf("valid login with legacy hash failed: %v", err)
	}
	if okEvals.Load() != 2 {
		t.Fatalf("valid login argon2 evals = %d, want 2 (verify + rehash)", okEvals.Load())
	}
}

// WS-4 + WS-5 edge cases: explicit session binding rejects cross-network,
// closed, expired, or unknown sessions with uniform forbidden errors; multi-
// network administrator actions require sessions for every administered network
// (active or suspended) and never leak cross-network IDs into tenant audit logs;
// optional operator labels record acted_by cleanly and reject control chars.
func TestCIRFND03ExplicitSessionBindingAndTenantIsolation(t *testing.T) {
	w := newWorld(t, nil)
	// Second network where w.admin is ALSO a suspended administrator (second founder stays active).
	net2, founder2M := tu.Must2(w.Svc.CreateNetwork(w.Ctx, w.a, service.CreateNetworkInput{Name: "Other", Slug: "other", CreatorDisplayName: "Ana"}))
	_ = founder2M
	tu.Must(w.Svc.ActivateNetwork(w.Ctx, w.a, net2.ID))
	invTok, _ := tu.Must2(w.Svc.CreateInvitation(w.Ctx, w.a, net2.ID, service.InviteInput{}))
	adminInNet2 := tu.Must(w.Svc.RedeemInvitation(w.Ctx, w.admin, invTok, "Admin In Net2"))
	tu.Must(0, w.Svc.AssignRole(w.Ctx, sys, net2.ID, adminInNet2.ID, domain.RoleAdmin))
	tu.Must(0, w.Svc.SuspendMember(w.Ctx, w.a, net2.ID, adminInNet2.ID, "suspended in net2"))

	// Two live sessions on demo, one live session on other.
	s1 := w.openBG(time.Hour) // Olga + Sam Second on demo
	s2 := tu.Must(w.Svc.OpenBreakGlass(w.Ctx, sys, service.OpenBreakGlassInput{
		Network: "demo", Operator: "Mina", SecondOperator: "Noor", Reason: "ticket 99", TTL: 2 * time.Hour,
	}))
	sOther := tu.Must(w.Svc.OpenBreakGlass(w.Ctx, sys, service.OpenBreakGlassInput{
		Network: "other", Operator: "Rina", SecondOperator: "Theo", Reason: "ticket 100", TTL: 2 * time.Hour,
	}))

	// Cross-network session ID must be refused uniformly without side effects.
	if _, err := w.Svc.GrantBreakGlassAdmin(w.Ctx, sys, service.GrantBreakGlassInput{
		Network: "demo", SessionID: sOther.ID, Login: "ana@example.org", Reason: "cross-net attempt",
	}); domain.CodeOf(err) != domain.CodeForbidden {
		t.Fatalf("cross-network session on grant-admin: %v", err)
	}
	if err := w.Svc.OperatorSetDualControlWithSession(w.Ctx, sys, service.OperatorDualControlInput{
		Network: "demo", SessionID: sOther.ID, Threshold: 500, Reason: "cross-net",
	}); domain.CodeOf(err) != domain.CodeForbidden {
		t.Fatalf("cross-network session on dual-control: %v", err)
	}
	if err := w.Svc.OperatorSetCreditLimit(w.Ctx, sys, service.OperatorCreditLimitInput{
		Network: "demo", SessionID: sOther.ID, Login: "ana@example.org", Limit: 50000, Reason: "cross-net",
	}); domain.CodeOf(err) != domain.CodeForbidden {
		t.Fatalf("cross-network session on credit-limit: %v", err)
	}
	def := int64(500000)
	if err := w.Svc.OperatorSetNetworkLimits(w.Ctx, sys, service.OperatorNetworkLimitsInput{
		Network: "demo", SessionID: sOther.ID, DefaultCreditLimit: &def, Reason: "cross-net",
	}); domain.CodeOf(err) != domain.CodeForbidden {
		t.Fatalf("cross-network session on network-limits: %v", err)
	}
	// Unknown session ID returns the same uniform forbidden code.
	if _, err := w.Svc.GrantBreakGlassAdmin(w.Ctx, sys, service.GrantBreakGlassInput{
		Network: "demo", SessionID: "00000000-0000-4000-8000-000000000000", Login: "ana@example.org", Reason: "unknown",
	}); domain.CodeOf(err) != domain.CodeForbidden {
		t.Fatalf("unknown session on grant-admin: %v", err)
	}

	// Control characters in OperatorActor label must fail closed with validation error.
	badOp := domain.OperatorActor("req-bad", "Pat\nInjected")
	if _, err := w.Svc.GrantBreakGlassAdmin(w.Ctx, badOp, service.GrantBreakGlassInput{
		Network: "demo", SessionID: s1.ID, Login: "ana@example.org", Reason: "bad label",
	}); domain.CodeOf(err) != domain.CodeValidation {
		t.Fatalf("control-char operator label must fail validation: %v", err)
	}

	// Explicit s1 with distinct OperatorActor("Pat") binds strictly to s1 and records acted_by.
	pat := domain.OperatorActor("req-pat", "Pat")
	bound := tu.Must(w.Svc.GrantBreakGlassAdmin(w.Ctx, pat, service.GrantBreakGlassInput{
		Network: "demo", SessionID: s1.ID, Login: "ana@example.org", Reason: "explicit s1",
	}))
	if bound.ID != s1.ID {
		t.Fatalf("grant bound to %s, want explicit %s (not %s)", bound.ID, s1.ID, s2.ID)
	}
	tu.Must(0, w.Svc.OperatorSetDualControlWithSession(w.Ctx, pat, service.OperatorDualControlInput{
		Network: "demo", SessionID: s1.ID, Threshold: 0, Reason: "explicit dc",
	}))
	tu.Must(0, w.Svc.OperatorSetCreditLimit(w.Ctx, pat, service.OperatorCreditLimitInput{
		Network: "demo", SessionID: s1.ID, Login: "ana@example.org", Limit: 500000, Reason: "explicit limit",
	}))
	tu.Must(0, w.Svc.OperatorSetNetworkLimits(w.Ctx, pat, service.OperatorNetworkLimitsInput{
		Network: "demo", SessionID: s1.ID, DefaultCreditLimit: &def, Reason: "explicit net limit",
	}))

	// Multi-network admin (active in demo, suspended in other): omitting demo's session
	// fails closed on ambiguity, passing only one network's session fails closed,
	// passing duplicate sessions for demo fails validation, and passing s1 + sOther succeeds
	// while keeping tenant audit logs strictly isolated.
	if _, err := w.Svc.OperatorResetPasswordWithSessions(w.Ctx, pat, "admin@example.org", "multi", sOther.ID); domain.CodeOf(err) != domain.CodeValidation {
		t.Fatalf("missing demo session while 2 demo sessions open: %v", err)
	}
	if _, err := w.Svc.OperatorResetPasswordWithSessions(w.Ctx, pat, "admin@example.org", "multi", s1.ID, s2.ID); domain.CodeOf(err) != domain.CodeValidation {
		t.Fatalf("duplicate sessions for same network must fail validation: %v", err)
	}
	tu.Must(w.Svc.OperatorResetPasswordWithSessions(w.Ctx, pat, "admin@example.org", "multi-net reset", s1.ID, sOther.ID))

	// Check strict tenant isolation in network audit logs.
	var demoEvs, otherEvs, platEvs []*domain.AuditEvent
	if err := w.Store.View(w.Ctx, func(tx store.Tx) error {
		var err error
		if demoEvs, err = tx.ListAudit(w.net.ID, store.AuditFilter{Action: domain.ActPersonPasswordReset, Limit: 10}); err != nil {
			return err
		}
		if otherEvs, err = tx.ListAudit(net2.ID, store.AuditFilter{Action: domain.ActPersonPasswordReset, Limit: 10}); err != nil {
			return err
		}
		platEvs, err = tx.ListAudit("", store.AuditFilter{Action: domain.ActPersonPasswordReset, Limit: 10})
		return err
	}); err != nil {
		t.Fatal(err)
	}
	if len(demoEvs) != 1 || len(otherEvs) != 1 || len(platEvs) != 1 {
		t.Fatalf("audit counts demo=%d other=%d plat=%d, want 1 each", len(demoEvs), len(otherEvs), len(platEvs))
	}
	if !strings.Contains(demoEvs[0].SummaryAfter, s1.ID) || !strings.Contains(demoEvs[0].SummaryAfter, "Pat") {
		t.Fatalf("demo audit missing s1/Pat: %s", demoEvs[0].SummaryAfter)
	}
	if strings.Contains(demoEvs[0].SummaryAfter, sOther.ID) || strings.Contains(demoEvs[0].SummaryAfter, net2.ID) || strings.Contains(demoEvs[0].SummaryAfter, "Rina") {
		t.Fatalf("TENANT LEAK: demo audit contains other-network identifiers: %s", demoEvs[0].SummaryAfter)
	}
	if !strings.Contains(otherEvs[0].SummaryAfter, sOther.ID) || !strings.Contains(otherEvs[0].SummaryAfter, "Rina") {
		t.Fatalf("other audit missing sOther/Rina: %s", otherEvs[0].SummaryAfter)
	}
	if strings.Contains(otherEvs[0].SummaryAfter, s1.ID) || strings.Contains(otherEvs[0].SummaryAfter, w.net.ID) || strings.Contains(otherEvs[0].SummaryAfter, "Olga") {
		t.Fatalf("TENANT LEAK: other audit contains demo-network identifiers: %s", otherEvs[0].SummaryAfter)
	}
	if !strings.Contains(platEvs[0].SummaryAfter, s1.ID) || !strings.Contains(platEvs[0].SummaryAfter, sOther.ID) || !strings.Contains(platEvs[0].SummaryAfter, "Pat") {
		t.Fatalf("platform audit missing multi-session attribution: %s", platEvs[0].SummaryAfter)
	}

	// Closing s1 with Pat records acted_by, and then explicit s1 is refused.
	tu.Must(w.Svc.CloseBreakGlass(w.Ctx, pat, s1.ID, "closing s1"))
	if _, err := w.Svc.GrantBreakGlassAdmin(w.Ctx, pat, service.GrantBreakGlassInput{
		Network: "demo", SessionID: s1.ID, Login: "ana@example.org", Reason: "after close",
	}); domain.CodeOf(err) != domain.CodeForbidden {
		t.Fatalf("closed explicit session must fail forbidden: %v", err)
	}
}

// WS-6 edge cases: lower memory, different threads, equal/higher cost (zero extra
// work), corrupt hash marker, and single-slot PasswordWork limiter (no deadlock).
func TestCIRFND03LegacyArgon2EqualizationEdgeCases(t *testing.T) {
	current := service.Argon2Params{MemoryKiB: 64, Time: 6, Threads: 2, KeyLen: 16, SaltLen: 8}
	lim, err := passwordwork.New(1)
	if err != nil {
		t.Fatal(err)
	}
	e := tu.NewEnvConfig(t, nil, func(c *service.Config) {
		c.Argon = current
		c.PasswordWork = lim
	})
	cases := []struct {
		name      string
		stored    *service.Argon2Params
		rawHash   string
		wantEvals int32
		minWork   uint64
		maxWork   uint64
	}{
		{
			name:      "lower_memory_and_threads",
			stored:    &service.Argon2Params{MemoryKiB: 32, Time: 2, Threads: 1, KeyLen: 16, SaltLen: 8},
			wantEvals: 2,
			minWork:   uint64(current.MemoryKiB) * uint64(current.Time),
			maxWork:   uint64(current.MemoryKiB)*uint64(current.Time) + uint64(current.MemoryKiB),
		},
		{
			name:      "higher_cost_no_extra_padding",
			stored:    &service.Argon2Params{MemoryKiB: 128, Time: 6, Threads: 2, KeyLen: 16, SaltLen: 8},
			wantEvals: 1,
			minWork:   128 * 6,
			maxWork:   128 * 6,
		},
		{
			name:      "equal_cost_no_extra_padding",
			stored:    &current,
			wantEvals: 1,
			minWork:   64 * 6,
			maxWork:   64 * 6,
		},
		{
			name:      "corrupt_erased_hash_matches_target",
			rawHash:   "!erased",
			wantEvals: 1,
			minWork:   64 * 6,
			maxWork:   64 * 6,
		},
	}
	for i, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			login := tc.name + "@example.org"
			p := e.Person(login)
			if tc.stored != nil {
				setHash(t, e, p.PersonID, oldHash(t, pw, *tc.stored))
			} else {
				setHash(t, e, p.PersonID, tc.rawHash)
			}
			var work uint64
			var evals atomic.Int32
			stop := service.ObserveArgon2(func(ap service.Argon2Params) {
				evals.Add(1)
				atomic.AddUint64(&work, uint64(ap.MemoryKiB)*uint64(ap.Time))
			})
			_, err := e.Svc.LoginStep(e.Ctx, login, "wrong-passphrase-12345")
			stop()
			wantCode(t, err, domain.ErrUnauthenticated)
			if evals.Load() != tc.wantEvals {
				t.Fatalf("case %d (%s): evals=%d, want %d", i, tc.name, evals.Load(), tc.wantEvals)
			}
			if work < tc.minWork || work > tc.maxWork {
				t.Fatalf("case %d (%s): work=%d outside [%d, %d]", i, tc.name, work, tc.minWork, tc.maxWork)
			}
		})
	}
}

// WS-7 edge cases: durable invitation idempotency across TTL expiry, cross-admin
// key isolation, break-glass refusal leaving zero idempotency records, and
// exact ErrInvitationAlreadyCreated return with existing invitation metadata.
func TestCIRFND03InvitationIdempotencyEdgeCases(t *testing.T) {
	d, carol, _ := bgCarol(t)

	// Break-glass admin refusal must not consume the idempotency key or insert rows.
	bgKey := d.Key()
	if _, _, err := d.Svc.CreateInvitation(d.Ctx, carol, d.net.ID, service.InviteInput{
		TTL: time.Hour, IdempotencyKey: bgKey,
	}); domain.CodeOf(err) != domain.CodeForbidden {
		t.Fatalf("break-glass invite create: %v", err)
	}
	if n := count(t, d.Env, `SELECT COUNT(*) FROM idempotency_keys WHERE key = ?`, bgKey); n != 0 {
		t.Fatalf("refused break-glass invite stored %d idempotency rows", n)
	}

	// Admin1 creates invitation with durable key.
	idemKey := d.Key()
	tok1, inv1 := tu.Must2(d.Svc.CreateInvitation(d.Ctx, d.admin, d.net.ID, service.InviteInput{
		TTL: 2 * time.Hour, IdempotencyKey: idemKey,
	}))
	if tok1 == "" || inv1 == nil {
		t.Fatal("expected token and invitation")
	}
	// Same admin + same key + same TTL -> ErrInvitationAlreadyCreated, zero new token, returns existing inv1.
	tokDup, invDup, err := d.Svc.CreateInvitation(d.Ctx, d.admin, d.net.ID, service.InviteInput{
		TTL: 2 * time.Hour, IdempotencyKey: idemKey,
	})
	if !errors.Is(err, service.ErrInvitationAlreadyCreated) {
		t.Fatalf("duplicate create err = %v, want ErrInvitationAlreadyCreated", err)
	}
	if tokDup != "" {
		t.Fatal("duplicate create returned a token")
	}
	if invDup == nil || invDup.ID != inv1.ID {
		t.Fatalf("duplicate create returned inv=%v, want %s", invDup, inv1.ID)
	}
	// Same admin + same key + different TTL -> CodeKeyReused.
	if _, _, err := d.Svc.CreateInvitation(d.Ctx, d.admin, d.net.ID, service.InviteInput{
		TTL: 3 * time.Hour, IdempotencyKey: idemKey,
	}); domain.CodeOf(err) != domain.CodeKeyReused {
		t.Fatalf("reused key with different TTL: %v", err)
	}
	// Different admin (admin2) with the SAME key string -> isolated, creates a new invitation.
	tok2, inv2 := tu.Must2(d.Svc.CreateInvitation(d.Ctx, d.admin2, d.net.ID, service.InviteInput{
		TTL: 2 * time.Hour, IdempotencyKey: idemKey,
	}))
	if tok2 == "" || inv2.ID == inv1.ID {
		t.Fatalf("admin2 key collided with admin1: inv1=%s inv2=%s", inv1.ID, inv2.ID)
	}
	// After IdempotencyTTL (7 days default, DAT section 9) expires, admin1 may reuse the key string cleanly.
	d.Clock.Advance(7*24*time.Hour + time.Minute)
	tok3, inv3 := tu.Must2(d.Svc.CreateInvitation(d.Ctx, d.admin, d.net.ID, service.InviteInput{
		TTL: 4 * time.Hour, IdempotencyKey: idemKey,
	}))
	if tok3 == "" || inv3.ID == inv1.ID {
		t.Fatalf("expired key was not freed: inv1=%s inv3=%s", inv1.ID, inv3.ID)
	}
	if rep := tu.Must(d.Svc.VerifyLedger(d.Ctx, d.admin, d.net.ID)); !rep.OK {
		t.Fatalf("ledger verify failed: %v", rep.Findings)
	}
}
