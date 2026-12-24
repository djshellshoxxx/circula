package service_test

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/djshellshoxxx/circula/internal/domain"
	"github.com/djshellshoxxx/circula/internal/service"
	"github.com/djshellshoxxx/circula/internal/store"
	tu "github.com/djshellshoxxx/circula/internal/testutil"
)

func TestOperatorAccountStatusAuthorizationAndValidation(t *testing.T) {
	w := newWorld(t, nil)
	op := domain.OperatorActor("req-acct", "Olga Operator")

	// Non-system actors are refused.
	for _, a := range []domain.Actor{w.admin, w.a} {
		_, err := w.Svc.OperatorAccountStatus(w.Ctx, a, service.OperatorAccountStatusInput{
			Login: "ana@example.org", Reason: "support ticket 101",
		})
		wantCode(t, err, domain.ErrForbidden)
	}

	// Missing operator label is refused.
	_, err := w.Svc.OperatorAccountStatus(w.Ctx, domain.SystemActor("req-acct"), service.OperatorAccountStatusInput{
		Login: "ana@example.org", Reason: "support ticket 101",
	})
	wantCode(t, err, domain.ErrValidation)

	// Missing or too-short reason is refused.
	for _, r := range []string{"", "  ", "ab"} {
		_, err := w.Svc.OperatorAccountStatus(w.Ctx, op, service.OperatorAccountStatusInput{
			Login: "ana@example.org", Reason: r,
		})
		wantCode(t, err, domain.ErrValidation)
	}

	// Empty login is refused.
	_, err = w.Svc.OperatorAccountStatus(w.Ctx, op, service.OperatorAccountStatusInput{
		Login: "  ", Reason: "support ticket 101",
	})
	wantCode(t, err, domain.ErrValidation)

	// Unknown login fails closed with uniform NotFound.
	_, err = w.Svc.OperatorAccountStatus(w.Ctx, op, service.OperatorAccountStatusInput{
		Login: "nobody@example.org", Reason: "support ticket 101",
	})
	wantCode(t, err, domain.ErrNotFound)
}

func TestOperatorAccountStatusNonAdminMember(t *testing.T) {
	const testPass = "correct horse battery"
	w := newWorld(t, nil)
	op := domain.OperatorActor("req-acct-member", "Olga Operator")

	// Generate account recovery codes for ana.
	codes := tu.Must(w.Svc.GenerateRecoveryCodes(w.Ctx, w.a, testPass))
	if len(codes) != service.RecoveryCodeCount {
		t.Fatalf("codes = %d", len(codes))
	}

	// Create two active sessions and revoke a third.
	s1, _, err := w.Svc.Login(w.Ctx, "ana@example.org", testPass)
	if err != nil {
		t.Fatal(err)
	}
	s2, _, err := w.Svc.Login(w.Ctx, "ana@example.org", testPass)
	if err != nil {
		t.Fatal(err)
	}
	s3, _, err := w.Svc.Login(w.Ctx, "ana@example.org", testPass)
	if err != nil {
		t.Fatal(err)
	}
	if err := w.Svc.Logout(w.Ctx, s3); err != nil {
		t.Fatal(err)
	}

	// Trigger a login lockout via wrong password attempts.
	for range service.DefaultAuthThrottleAttempts {
		_, _, _ = w.Svc.Login(w.Ctx, "ana@example.org", "wrong password value")
	}

	res, err := w.Svc.OperatorAccountStatus(w.Ctx, op, service.OperatorAccountStatusInput{
		Login:  "ana@example.org",
		Reason: "support ticket 202: locked out",
	})
	if err != nil {
		t.Fatalf("OperatorAccountStatus: %v", err)
	}
	if res.PersonID != w.a.PersonID {
		t.Errorf("PersonID = %q, want %q", res.PersonID, w.a.PersonID)
	}
	if res.MustChangePassword {
		t.Errorf("MustChangePassword = true, want false")
	}
	if res.MFAEnabled {
		t.Errorf("MFAEnabled = true, want false")
	}
	if res.RecoveryCodesRemaining != service.RecoveryCodeCount {
		t.Errorf("RecoveryCodesRemaining = %d, want %d", res.RecoveryCodesRemaining, service.RecoveryCodeCount)
	}
	if res.ActiveSessions != 2 {
		t.Errorf("ActiveSessions = %d, want 2", res.ActiveSessions)
	}
	if !res.LoginLocked || res.LockedUntil == nil || !res.LockedUntil.After(w.Clock.Now()) {
		t.Errorf("LoginLocked=%v LockedUntil=%v, want locked in future", res.LoginLocked, res.LockedUntil)
	}
	if res.AdminNetworkCount != 0 || res.BreakGlassRequiredForRecovery || len(res.AdministeredNetworkIDs) != 0 {
		t.Errorf("admin fields = count:%d bg:%v ids:%v, want zero", res.AdminNetworkCount, res.BreakGlassRequiredForRecovery, res.AdministeredNetworkIDs)
	}
	if res.MembershipSummary.Total != 1 || res.MembershipSummary.Active != 1 {
		t.Errorf("MembershipSummary = %+v, want total=1 active=1", res.MembershipSummary)
	}
	if len(res.RecoveryReadinessNotes) == 0 {
		t.Errorf("expected recovery readiness notes")
	}

	// Must not leak credentials, session tokens, or other members' PII.
	b, err := json.Marshal(res)
	if err != nil {
		t.Fatal(err)
	}
	body := string(b)
	for _, secret := range []string{s1, s2, s3, codes[0], testPass, "$argon2id$", "ben@example.org"} {
		if strings.Contains(body, secret) {
			t.Fatalf("account status leaked %q", secret)
		}
	}

	// Platform audit event written; no network-scope audit event for non-admin.
	if got := countStr(w.auditActions(""), domain.ActOperatorAccountInspected); got != 1 {
		t.Errorf("platform audit count = %d, want 1", got)
	}
	if got := countStr(w.auditActions(w.net.ID), domain.ActOperatorAccountInspected); got != 0 {
		t.Errorf("network audit count = %d, want 0 for non-admin", got)
	}
}

func TestOperatorAccountStatusAdminRequiresBreakGlassAndDualAudit(t *testing.T) {
	w := newWorld(t, nil)
	op := domain.OperatorActor("req-acct-admin", "Olga Operator")

	// Make w.admin also administrator of a second network, and suspend them there
	// (suspended admins still retain RoleAdmin and require break-glass).
	net2, adminM2 := w.Network(w.admin, "demo-two", nil)
	otherAdmin, otherAdminM := w.Member(w.admin, net2, "co-admin@example.org")
	if err := w.Svc.AssignRole(w.Ctx, w.admin, net2.ID, otherAdminM.ID, domain.RoleAdmin); err != nil {
		t.Fatal(err)
	}
	if err := w.Svc.SuspendMember(w.Ctx, otherAdmin, net2.ID, adminM2.ID, "temporary review"); err != nil {
		t.Fatal(err)
	}

	// Without any break-glass session -> Forbidden.
	_, err := w.Svc.OperatorAccountStatus(w.Ctx, op, service.OperatorAccountStatusInput{
		Login:  "admin@example.org",
		Reason: "ticket 303: inspect admin lockout",
	})
	wantCode(t, err, domain.ErrForbidden)

	// With break-glass only on net1 -> still Forbidden (net2 is missing).
	bg1 := tu.Must(w.Svc.OpenBreakGlass(w.Ctx, sys, service.OpenBreakGlassInput{
		Network: "demo", Operator: "Olga Operator", SecondOperator: "Sam Approver", Reason: "ticket 303", TTL: time.Hour,
	}))
	_, err = w.Svc.OperatorAccountStatus(w.Ctx, op, service.OperatorAccountStatusInput{
		Login:              "admin@example.org",
		Reason:             "ticket 303: inspect admin lockout",
		BreakGlassSessions: []string{bg1.ID},
	})
	wantCode(t, err, domain.ErrForbidden)

	// Open break-glass on net2 too -> succeeds!
	bg2 := tu.Must(w.Svc.OpenBreakGlass(w.Ctx, sys, service.OpenBreakGlassInput{
		Network: "demo-two", Operator: "Olga Operator", SecondOperator: "Sam Approver", Reason: "ticket 303", TTL: time.Hour,
	}))

	// Multiple live sessions on net1 without explicit session -> fails closed.
	bg1Extra := tu.Must(w.Svc.OpenBreakGlass(w.Ctx, sys, service.OpenBreakGlassInput{
		Network: "demo", Operator: "Olga Operator", SecondOperator: "Sam Approver", Reason: "ticket 304", TTL: time.Hour,
	}))
	_, err = w.Svc.OperatorAccountStatus(w.Ctx, op, service.OperatorAccountStatusInput{
		Login:  "admin@example.org",
		Reason: "ticket 303: inspect admin lockout",
	})
	wantCode(t, err, domain.ErrValidation)

	// Passing explicit session IDs succeeds.
	res, err := w.Svc.OperatorAccountStatus(w.Ctx, op, service.OperatorAccountStatusInput{
		Login:              "admin@example.org",
		Reason:             "ticket 303: inspect admin lockout",
		BreakGlassSessions: []string{bg1.ID, bg2.ID},
	})
	if err != nil {
		t.Fatalf("OperatorAccountStatus with dual break-glass: %v", err)
	}
	if res.AdminNetworkCount != 2 || !res.BreakGlassRequiredForRecovery || len(res.AdministeredNetworkIDs) != 2 {
		t.Errorf("admin status = count:%d bg:%v ids:%v, want 2", res.AdminNetworkCount, res.BreakGlassRequiredForRecovery, res.AdministeredNetworkIDs)
	}
	if res.MembershipSummary.Active != 1 || res.MembershipSummary.Suspended != 1 || res.MembershipSummary.Total != 2 {
		t.Errorf("MembershipSummary = %+v, want active=1 suspended=1 total=2", res.MembershipSummary)
	}

	// Verify dual-scope audit and ZERO cross-tenant ID leakage between net1 and net2.
	if got := countStr(w.auditActions(""), domain.ActOperatorAccountInspected); got != 1 {
		t.Errorf("platform audit count = %d, want 1", got)
	}
	checkNetAudit := func(netID, wantBG, forbidNetID, forbidBG string) {
		t.Helper()
		var evs []*domain.AuditEvent
		if err := w.Store.View(w.Ctx, func(tx store.Tx) error {
			var err error
			evs, err = tx.ListAudit(netID, store.AuditFilter{Action: domain.ActOperatorAccountInspected, Limit: 10})
			return err
		}); err != nil {
			t.Fatal(err)
		}
		if len(evs) != 1 {
			t.Fatalf("net %s audit events = %d, want 1", netID, len(evs))
		}
		after := evs[0].SummaryAfter
		if !strings.Contains(after, wantBG) || !strings.Contains(after, "Sam Approver") {
			t.Errorf("net %s audit missing attribution: %s", netID, after)
		}
		if strings.Contains(after, forbidNetID) || strings.Contains(after, forbidBG) || strings.Contains(after, bg1Extra.ID) {
			t.Errorf("net %s audit leaked cross-tenant or unrelated session ID: %s", netID, after)
		}
	}
	checkNetAudit(w.net.ID, bg1.ID, net2.ID, bg2.ID)
	checkNetAudit(net2.ID, bg2.ID, w.net.ID, bg1.ID)

	// After break-glass expires, inspection fails closed again.
	w.Clock.Advance(2 * time.Hour)
	_, err = w.Svc.OperatorAccountStatus(w.Ctx, op, service.OperatorAccountStatusInput{
		Login:              "admin@example.org",
		Reason:             "ticket 305: after expiry",
		BreakGlassSessions: []string{bg1.ID, bg2.ID},
	})
	wantCode(t, err, domain.ErrForbidden)
}
