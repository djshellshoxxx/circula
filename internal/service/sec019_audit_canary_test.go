package service_test

// SEC-019: audit records and audit views MUST NOT contain passwords, API/invite
// tokens, MFA secrets, recovery codes, or session secrets.

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/djshellshoxxx/circula/internal/domain"
	"github.com/djshellshoxxx/circula/internal/service"
	tu "github.com/djshellshoxxx/circula/internal/testutil"
)

func TestSEC019_AuditStorageAndViewsContainNoCanarySecrets(t *testing.T) {
	e := tu.NewEnvConfig(t, nil, func(c *service.Config) {
		c.SecretKey = []byte("0123456789abcdef0123456789abcdef")
	})

	canaries := map[string]string{}
	addCanary := func(label, val string) {
		if val == "" {
			t.Fatalf("canary %q is empty", label)
		}
		canaries[label] = val
	}

	const (
		adminPass    = "Zq81canaryVault-4d8e2f1a!"
		alicePass    = "Zq81canaryPass-9f3a7c1e!"
		aliceNewPass = "Zq81canaryNewPass-8b2d4e6f!"
		aliceRecPass = "Zq81canaryRecPass-7e5c3a1b!"
		wrongPass    = "Zq81canaryWrongPass-1a2b3c4d!"
		bobPass      = "Zq81canaryBeacon-5c9e1a3d!"
	)
	addCanary("admin password", adminPass)
	addCanary("alice initial password", alicePass)
	addCanary("alice changed password", aliceNewPass)
	addCanary("alice recovered password", aliceRecPass)
	addCanary("wrong password", wrongPass)
	addCanary("bob password", bobPass)
	addCanary("argon2id password hash prefix", "$argon2id$")

	// 1. Password registration (including duplicate registration attempt).
	adminP := tu.Must(e.Svc.RegisterPerson(e.Ctx, service.RegisterInput{Login: "admin@example.org", Password: adminPass}))
	admin := domain.Actor{PersonID: adminP.ID, Scopes: []domain.Scope{domain.ScopeRead, domain.ScopeWrite}}
	net, _ := e.Network(admin, "canarynet", nil)

	aliceP := tu.Must(e.Svc.RegisterPerson(e.Ctx, service.RegisterInput{Login: "alice@example.org", Password: alicePass}))
	_ = tu.Must(e.Svc.RegisterPerson(e.Ctx, service.RegisterInput{Login: "alice@example.org", Password: alicePass}))
	alice := domain.Actor{PersonID: aliceP.ID, Scopes: []domain.Scope{domain.ScopeRead, domain.ScopeWrite}}

	bobP := tu.Must(e.Svc.RegisterPerson(e.Ctx, service.RegisterInput{Login: "bob@example.org", Password: bobPass}))
	bob := domain.Actor{PersonID: bobP.ID, Scopes: []domain.Scope{domain.ScopeRead, domain.ScopeWrite}}

	// Invitation creation & redemption.
	invAliceTok, _ := tu.Must2(e.Svc.CreateInvitation(e.Ctx, admin, net.ID, service.InviteInput{}))
	addCanary("alice invitation token", invAliceTok)
	aliceM := tu.Must(e.Svc.RedeemInvitation(e.Ctx, alice, invAliceTok, "Alice Canary"))

	invBobTok, _ := tu.Must2(e.Svc.CreateInvitation(e.Ctx, admin, net.ID, service.InviteInput{}))
	addCanary("bob invitation token", invBobTok)
	bobM := tu.Must(e.Svc.RedeemInvitation(e.Ctx, bob, invBobTok, "Bob Canary"))

	// Reviewer member for scoped audit view check.
	rev, revM := e.Member(admin, net, "reviewer@example.org")
	if err := e.Svc.AssignRole(e.Ctx, admin, net.ID, revM.ID, domain.RoleReviewer); err != nil {
		t.Fatal(err)
	}

	// 2. Sign-in and failed sign-in.
	loginOK := tu.Must(e.Svc.LoginStep(e.Ctx, "alice@example.org", alicePass))
	addCanary("alice login session 1", loginOK.Token)
	if _, err := e.Svc.LoginStep(e.Ctx, "alice@example.org", wrongPass); err == nil {
		t.Fatal("expected failed login with wrong password")
	}

	// 3. API token creation & revocation.
	apiTokPlain, apiTokRec, err := e.Svc.CreateAPIToken(e.Ctx, alice, service.TokenInput{
		Name: "canary-api-token", Scopes: []domain.Scope{domain.ScopeRead, domain.ScopeWrite},
	})
	if err != nil {
		t.Fatal(err)
	}
	addCanary("api token plaintext", apiTokPlain)
	if err := e.Svc.RevokeAPIToken(e.Ctx, alice, apiTokRec.ID); err != nil {
		t.Fatal(err)
	}

	// 4. Password change.
	if _, err := e.Svc.ChangePasswordWith(e.Ctx, alice, service.PasswordChange{Current: alicePass, New: aliceNewPass}); err != nil {
		t.Fatal(err)
	}

	// 5. Account recovery codes & password reset (self-service recovery, admin reset, operator reset).
	acctRecCodes := tu.Must(e.Svc.GenerateRecoveryCodes(e.Ctx, alice, aliceNewPass))
	for i, c := range acctRecCodes {
		addCanary(fmt.Sprintf("account recovery code %d", i), c)
	}
	if err := e.Svc.RecoverPassword(e.Ctx, "alice@example.org", acctRecCodes[0], aliceRecPass); err != nil {
		t.Fatal(err)
	}

	// Admin password reset on bob (produces a one-time temporary password).
	adminTempPW := tu.Must(e.Svc.AdminResetPassword(e.Ctx, admin, net.ID, bobM.ID, "member requested reset"))
	addCanary("admin reset temp password", adminTempPW)

	// Operator password reset on bob.
	opTempPW := tu.Must(e.Svc.OperatorResetPassword(e.Ctx, domain.OperatorActor("op-req", "op-alice"), "bob@example.org", "operator reset check"))
	addCanary("operator reset temp password", opTempPW)

	// 6. MFA enrollment, TOTP challenge completion, recovery code use, regeneration & disable.
	enrolRes := tu.Must(e.Svc.BeginMFAEnrolment(e.Ctx, alice, aliceRecPass))
	addCanary("totp base32 secret", enrolRes.Secret)
	addCanary("totp provisioning URI", enrolRes.URI)
	mfaCodes := tu.Must(e.Svc.ConfirmMFAEnrolment(e.Ctx, alice, aliceRecPass, totpAt(t, enrolRes.Secret, e.Clock.Now())))
	for i, c := range mfaCodes {
		addCanary(fmt.Sprintf("mfa recovery code %d", i), c)
	}
	e.Clock.Advance(31 * time.Second)

	// Sign-in with MFA TOTP code.
	mfaStep1 := tu.Must(e.Svc.LoginStep(e.Ctx, "alice@example.org", aliceRecPass))
	addCanary("mfa challenge 1", mfaStep1.MFAChallenge)
	mfaSess1, _, err := e.Svc.CompleteMFA(e.Ctx, mfaStep1.MFAChallenge, totpAt(t, enrolRes.Secret, e.Clock.Now()))
	if err != nil {
		t.Fatal(err)
	}
	addCanary("mfa session 1", mfaSess1)
	e.Clock.Advance(31 * time.Second)

	// Sign-in with MFA recovery code plaintext.
	mfaStep2 := tu.Must(e.Svc.LoginStep(e.Ctx, "alice@example.org", aliceRecPass))
	addCanary("mfa challenge 2", mfaStep2.MFAChallenge)
	mfaSess2, _, err := e.Svc.CompleteMFA(e.Ctx, mfaStep2.MFAChallenge, mfaCodes[0])
	if err != nil {
		t.Fatal(err)
	}
	addCanary("mfa session 2", mfaSess2)

	// Regenerate MFA recovery codes & disable MFA using a regenerated recovery code.
	regenCodes := tu.Must(e.Svc.RegenerateRecoveryCodes(e.Ctx, alice, totpAt(t, enrolRes.Secret, e.Clock.Now())))
	for i, c := range regenCodes {
		addCanary(fmt.Sprintf("mfa regenerated recovery code %d", i), c)
	}
	if err := e.Svc.DisableMFA(e.Ctx, alice, aliceRecPass, regenCodes[0]); err != nil {
		t.Fatal(err)
	}

	// 7. Break-glass open, grant, and close.
	bg := tu.Must(e.Svc.OpenBreakGlass(e.Ctx, domain.SystemActor("bg-open"), service.OpenBreakGlassInput{
		Network: net.Slug, Operator: "ops-primary", SecondOperator: "ops-secondary", Reason: "emergency audit check",
	}))
	tu.Must(e.Svc.GrantBreakGlassAdmin(e.Ctx, domain.SystemActor("bg-grant"), service.GrantBreakGlassInput{
		Network: net.Slug, SessionID: bg.ID, Login: "alice@example.org", Reason: "temporary admin for review",
	}))
	tu.Must(e.Svc.CloseBreakGlass(e.Ctx, domain.SystemActor("bg-close"), bg.ID, "completed emergency check"))

	// Seed a trade & dispute so member/reviewer audit views also exercise non-empty network rows.
	tx := e.Trade(net.ID, alice, bob, aliceM, bobM, 500)
	_ = tu.Must(e.Svc.OpenDispute(e.Ctx, bob, net.ID, service.OpenDisputeInput{
		TxID: tx.ID, Category: "quality", Statement: "dispute statement", IdempotencyKey: e.Key(),
	}))

	// 8. Scan ALL rows of audit_events and audit_subjects directly in SQLite (both platform scope and network scope).
	rows, err := e.Store.DB().Query(`
		SELECT id, network_id, seq, actor_type, actor_id, action, target_type, target_id,
		       request_id, idem_ref, summary_before, summary_after, reason, prev_hash, hash
		FROM audit_events
		ORDER BY network_id, seq`)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = rows.Close() }()

	seenActions := map[string]bool{}
	rawRowCount := 0
	for rows.Next() {
		var id, netID, actorType, actorID, action, targetType, targetID, reqID, idemRef, sb, sa, reason, prevH, hash string
		var seq int64
		if err := rows.Scan(&id, &netID, &seq, &actorType, &actorID, &action, &targetType, &targetID,
			&reqID, &idemRef, &sb, &sa, &reason, &prevH, &hash); err != nil {
			t.Fatal(err)
		}
		rawRowCount++
		seenActions[action] = true
		fields := map[string]string{
			"id": id, "network_id": netID, "actor_type": actorType, "actor_id": actorID,
			"action": action, "target_type": targetType, "target_id": targetID,
			"request_id": reqID, "idem_ref": idemRef, "summary_before": sb,
			"summary_after": sa, "reason": reason,
			"prev_hash": prevH, "hash": hash,
		}
		for col, val := range fields {
			for label, secret := range canaries {
				if strings.Contains(val, secret) {
					t.Errorf("SEC-019: canary %q leaked into audit_events.%s (action=%s seq=%d): %q", label, col, action, seq, val)
				}
			}
		}
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}

	srows, err := e.Store.DB().Query(`SELECT audit_id, network_id, member_id FROM audit_subjects`)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = srows.Close() }()
	for srows.Next() {
		var aid, nid, mid string
		if err := srows.Scan(&aid, &nid, &mid); err != nil {
			t.Fatal(err)
		}
		for label, secret := range canaries {
			if strings.Contains(aid, secret) || strings.Contains(nid, secret) || strings.Contains(mid, secret) {
				t.Errorf("SEC-019: canary %q leaked into audit_subjects (%q, %q, %q)", label, aid, nid, mid)
			}
		}
	}
	if err := srows.Err(); err != nil {
		t.Fatal(err)
	}

	// Ensure expected lifecycle audit events were actually written so scan is non-vacuous.
	mustActions := []string{
		domain.ActPersonRegistered,
		domain.ActRegisterDuplicate,
		domain.ActPasswordChanged,
		domain.ActRecoveryCodesGenerated,
		domain.ActPersonRecovered,
		domain.ActMemberPasswordReset,
		domain.ActPersonPasswordReset,
		domain.ActMFAEnrolBegun,
		domain.ActMFAEnabled,
		domain.ActMFARecoveryCodeUsed,
		domain.ActMFARecoveryRegen,
		domain.ActMFADisabled,
		domain.ActTokenCreated,
		domain.ActTokenRevoked,
		domain.ActInviteCreated,
		domain.ActInviteRedeemed,
		domain.ActBreakGlassOpened,
		domain.ActBreakGlassRoleGranted,
		domain.ActBreakGlassClosed,
	}
	for _, act := range mustActions {
		if !seenActions[act] {
			t.Errorf("expected audit action %q was not recorded; SEC-019 scan incomplete", act)
		}
	}

	// 9. Scan ALL service audit views (admin, member, reviewer, admin-recovery events).
	checkEvents := func(scope string, evs []*domain.AuditEvent) {
		t.Helper()
		for _, ev := range evs {
			joined := strings.Join([]string{
				ev.ID, ev.NetworkID, string(ev.ActorType), ev.ActorID, ev.Action,
				ev.TargetType, ev.TargetID, ev.RequestID, ev.IdemRef,
				ev.SummaryBefore, ev.SummaryAfter, ev.Reason, strings.Join(ev.SubjectIDs, ","),
				ev.PrevHash, ev.Hash,
			}, "\n")
			for label, secret := range canaries {
				if strings.Contains(joined, secret) {
					t.Errorf("SEC-019: canary %q leaked into %s audit view (action=%s)", label, scope, ev.Action)
				}
			}
		}
	}

	adminEvs := tu.Must(e.Svc.ListAudit(e.Ctx, admin, net.ID, service.AuditQuery{Limit: 500}))
	aliceEvs := tu.Must(e.Svc.ListAudit(e.Ctx, alice, net.ID, service.AuditQuery{Limit: 500}))
	bobEvs := tu.Must(e.Svc.ListAudit(e.Ctx, bob, net.ID, service.AuditQuery{Limit: 500}))
	revEvs := tu.Must(e.Svc.ListAudit(e.Ctx, rev, net.ID, service.AuditQuery{Limit: 500}))
	recEvs := tu.Must(e.Svc.ListAdminRecoveryEvents(e.Ctx, alice, net.ID, service.AuditQuery{Limit: 500}))

	if len(adminEvs) == 0 || len(aliceEvs) == 0 || len(revEvs) == 0 {
		t.Fatalf("unexpected empty audit view: admin=%d alice=%d rev=%d", len(adminEvs), len(aliceEvs), len(revEvs))
	}
	checkEvents("admin", adminEvs)
	checkEvents("alice_member", aliceEvs)
	checkEvents("bob_member", bobEvs)
	checkEvents("reviewer", revEvs)
	checkEvents("admin_recovery", recEvs)

	t.Logf("SEC-019: scanned %d raw audit_events rows and %d view rows against %d canary secrets with zero leaks",
		rawRowCount, len(adminEvs)+len(aliceEvs)+len(bobEvs)+len(revEvs)+len(recEvs), len(canaries))
}
