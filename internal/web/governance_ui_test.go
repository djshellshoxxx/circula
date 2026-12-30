package web

import (
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/djshellshoxxx/circula/internal/domain"
	"github.com/djshellshoxxx/circula/internal/service"
	"github.com/djshellshoxxx/circula/internal/testutil"
)

// Governance hub: accessible by active, suspended, and departed members;
// truthfully discloses dual control and single-administrator limitations;
// shows role authority table, role-appropriate links, and privacy-safe history.
func TestGovernanceHubPageAndDisclosures(t *testing.T) {
	w := newWorld(t)
	b := w.base()
	ctx := w.env.Ctx

	// Anonymous redirects to /login.
	anon := w.browser(t)
	anonRes := anon.get(b + "/governance")
	if anonRes.URL != "/login" {
		t.Fatalf("anonymous GET /governance landed at %q, want /login", anonRes.URL)
	}

	// Plain active member view (single admin, dual control disabled).
	alice := w.browser(t)
	alice.login("alice@example.org")
	mg := alice.get(b + "/governance")
	if mg.Status != http.StatusOK {
		t.Fatalf("member GET /governance = %d", mg.Status)
	}
	checkPage(t, "governance hub member", mg)
	alice.mustContain(mg,
		`<h1 id="page-title">Governance</h1>`,
		`href="/n/town/governance" aria-current="page"`,
		"Disabled (threshold is 0)",
		"GOV-003", "GOV-002", "GOV-016", "GOV-021",
		"Lasting network administrator",
		"Temporary 14-day recovery administrator",
		"Platform operator break-glass",
		`href="/n/town/policy"`, `href="/n/town/terms"`, `href="/n/town/challenges"`,
		`href="/n/town/admin-recovery"`, `href="/n/town/audit"`,
	)
	for _, hidden := range []string{"/admin/policy", "/admin/challenges", "/admin/break-glass", "/admin/adjustments/pending"} {
		if strings.Contains(mg.Body, `href="`+b+hidden+`"`) {
			t.Errorf("plain member saw privileged link %s", hidden)
		}
	}

	// Single-admin view explicitly discloses single-administrator limitation.
	adm := w.browser(t)
	adm.login("admin@example.org")
	ag1 := adm.get(b + "/governance")
	checkPage(t, "governance hub single admin", ag1)
	adm.mustContain(ag1, "currently has only one active administrator",
		`href="/n/town/admin/policy"`, `href="/n/town/admin/challenges"`,
		`href="/n/town/admin/adjustments/pending"`, `href="/n/town/admin/break-glass"`,
		`href="/n/town/review"`,
	)
	// Admin home links to governance hub and decision challenges.
	adminHome := adm.get(b + "/admin")
	adm.mustContain(adminHome, `href="/n/town/governance"`, `href="/n/town/admin/challenges"`)

	// Reviewer sees reviewer links but not admin-only links.
	_, revM := w.env.Member(w.admin, w.net, "rev@example.org")
	testutil.Must(0, w.env.Svc.AssignRole(ctx, w.admin, w.net.ID, revM.ID, domain.RoleReviewer))
	rev := w.browser(t)
	rev.login("rev@example.org")
	rg := rev.get(b + "/governance")
	checkPage(t, "governance hub reviewer", rg)
	rev.mustContain(rg, `href="/n/town/review"`, `href="/n/town/admin/challenges"`, `href="/n/town/review/activity-signals"`)
	if strings.Contains(rg.Body, `href="`+b+`/admin/policy"`) || strings.Contains(rg.Body, `href="`+b+`/admin/break-glass"`) {
		t.Error("reviewer saw admin-only governance links")
	}

	// Appoint a second active admin and enable dual control at 10.00 credits.
	_, adm2M := w.env.Member(w.admin, w.net, "admin2@example.org")
	testutil.Must(0, w.env.Svc.AssignRole(ctx, w.admin, w.net.ID, adm2M.ID, domain.RoleAdmin))
	pol := w.net.Policy
	pol.DualControlThreshold = 1000
	pol.ProposalExpiryDays = 10
	testutil.Must(w.env.Svc.UpdatePolicy(ctx, w.admin, w.net.ID, service.PolicyChange{
		Policy: pol, Reason: "enable dual control and update expiry", IdempotencyKey: w.env.Key(),
	}))

	ag2 := adm.get(b + "/governance")
	checkPage(t, "governance hub multi admin dual control", ag2)
	adm.mustContain(ag2, "Active above 10.00 credits (2 active administrators)", "enable dual control and update expiry")

	// Member sees configured dual control disclosure and policy history (without leaking private identities).
	mg2 := alice.get(b + "/governance")
	alice.mustContain(mg2, "Configured above 10.00 credits", "enable dual control and update expiry")

	// Suspend second admin: admin view truthfully discloses single-admin restriction.
	testutil.Must(0, w.env.Svc.SuspendMember(ctx, w.admin, w.net.ID, adm2M.ID, "away"))
	ag3 := adm.get(b + "/governance")
	adm.mustContain(ag3, "Configured above 10.00 credits, but this network currently has only one active administrator")

	// Suspended and departed members still access /governance cleanly with main nav marker.
	testutil.Must(0, w.env.Svc.SuspendMember(ctx, w.admin, w.net.ID, w.bobM.ID, "review"))
	bob := w.browser(t)
	bob.login("bob@example.org")
	bg := bob.get(b + "/governance")
	if bg.Status != http.StatusOK {
		t.Fatalf("suspended member GET /governance = %d", bg.Status)
	}
	checkPage(t, "governance hub suspended member", bg)
	bob.mustContain(bg, `href="/n/town/governance" aria-current="page"`)

	_, doraM := w.env.Member(w.admin, w.net, "dora@example.org")
	testutil.Must(w.env.Svc.DepartMember(ctx, w.admin, w.net.ID, service.DepartInput{
		MemberID: doraM.ID, ReasonCode: domain.RemovalRuleBreach, Reason: "left",
	}))
	dora := w.browser(t)
	dora.login("dora@example.org")
	dg := dora.get(b + "/governance")
	if dg.Status != http.StatusOK {
		t.Fatalf("departed member GET /governance = %d", dg.Status)
	}
	checkPage(t, "governance hub departed member", dg)
	dora.mustContain(dg, `href="/n/town/governance" aria-current="page"`)

	// Privacy-safe recovery history: trigger admin recovery and ensure operator labels/reasons stay hidden.
	if _, err := w.env.Store.DB().Exec(`UPDATE members SET status = 'suspended' WHERE id = ?`, w.adminM.ID); err != nil {
		t.Fatal(err)
	}
	req := testutil.Must(w.env.Svc.RequestAdminRecovery(ctx, w.alice, w.net.ID, service.AdminRecoveryInput{IdempotencyKey: w.env.Key()}))
	op := domain.SystemActor("cli-admin-recovery")
	testutil.Must(w.env.Svc.ApproveAdminRecovery(ctx, op, service.AdminRecoveryDecision{
		Network: "town", RequestID: req.ID, Operator: "SecretOperatorOlga", Reason: "private ticket 99",
	}))
	mgRec := alice.get(b + "/governance")
	checkPage(t, "governance hub with recovery history", mgRec)
	alice.mustContain(mgRec, "no active administrator", "A member asked to be appointed administrator", "First approval")
	for _, secret := range []string{"SecretOperatorOlga", "private ticket 99"} {
		if strings.Contains(mgRec.Body, secret) {
			t.Errorf("governance hub leaked %q", secret)
		}
	}
}

// SEC-011 web policy form: enabling dual control requires 2 active admins,
// tightening succeeds, loosening or disabling is refused with operator CLI hint,
// omitting the field preserves the stored value, and select errors render inline.
func TestAdminPolicyDualControlAndSelectErrors(t *testing.T) {
	w := newWorld(t)
	b := w.base()
	ctx := w.env.Ctx

	adm := w.browser(t)
	adm.login("admin@example.org")

	baseForm := func(overrides map[string]string) url.Values {
		v := url.Values{
			"currency_name":                  {"credit"},
			"default_credit_limit":           {"100.00"},
			"max_tx_amount":                  {"1000.00"},
			"signup_grant":                   {"0.00"},
			"dual_control_threshold":         {"0.00"},
			"proposal_expiry_days":           {"7"},
			"dispute_window_days":            {"30"},
			"limit_warning_days":             {"0"},
			"response_period_days":           {"7"},
			"re_review_window_days":          {"14"},
			"limit_warning_percent":          {"80"},
			"inactivity_days":                {""},
			"join_mode":                      {"invite"},
			"departure_rule":                 {"retain"},
			"activity_signals_form":          {"1"},
			"velocity_signal_proposals":      {"20"},
			"velocity_signal_window_minutes": {"60"},
			"reciprocal_signal_trades":       {"10"},
			"reciprocal_signal_window_days":  {"30"},
			"reason":                         {"governance update"},
		}
		for k, val := range overrides {
			if val == "<delete>" {
				v.Del(k)
			} else {
				v.Set(k, val)
			}
		}
		return v
	}

	pf := adm.get(b + "/admin/policy")
	checkPage(t, "admin policy form with dual control", pf)
	adm.mustContain(pf, `id="f-dual_control_threshold"`, `inputmode="decimal"`, "circula dual-control")

	// 1. Enabling dual control with only 1 active admin is refused with 422.
	oneAdmin := adm.post(b+"/admin/policy", pf, baseForm(map[string]string{"dual_control_threshold": "25.00"}))
	if oneAdmin.Status != http.StatusUnprocessableEntity {
		t.Fatalf("enable dual control with 1 admin = %d, want 422", oneAdmin.Status)
	}
	checkPage(t, "admin policy 1-admin refusal", oneAdmin)
	adm.mustContain(oneAdmin, `id="error-summary"`, `href="#f-dual_control_threshold"`, "two active administrators")

	// 2. Invalid select values render inline errors with aria-invalid/aria-describedby.
	badSel := adm.post(b+"/admin/policy", pf, baseForm(map[string]string{"join_mode": "bogus", "departure_rule": "invalid"}))
	if badSel.Status != http.StatusUnprocessableEntity {
		t.Fatalf("invalid selects = %d, want 422", badSel.Status)
	}
	checkPage(t, "admin policy invalid selects", badSel)
	adm.mustContain(badSel, `id="e-join_mode"`, `id="f-join_mode" name="join_mode" aria-invalid="true" aria-describedby="e-join_mode"`,
		`id="e-departure_rule"`, `id="f-departure_rule" name="departure_rule" aria-invalid="true" aria-describedby="e-departure_rule"`)

	// 3. Appoint second active admin and enable dual control at 25.00.
	_, adm2M := w.env.Member(w.admin, w.net, "admin2@example.org")
	testutil.Must(0, w.env.Svc.AssignRole(ctx, w.admin, w.net.ID, adm2M.ID, domain.RoleAdmin))
	w.env.Clock.Advance(time.Millisecond)
	pf = adm.get(b + "/admin/policy")
	enabled := adm.post(b+"/admin/policy", pf, baseForm(map[string]string{"dual_control_threshold": "25.00"}))
	if enabled.Status != http.StatusOK {
		t.Fatalf("enable dual control with 2 admins = %d", enabled.Status)
	}
	adm.mustContain(enabled, "Policy saved as a new version", `name="dual_control_threshold" type="text" value="25.00"`)
	if got := testutil.Must(w.env.Svc.GetNetwork(ctx, w.admin, w.net.ID)).Policy.DualControlThreshold; got != 2500 {
		t.Fatalf("DualControlThreshold = %d, want 2500", got)
	}

	// 4. Tightening to 10.00 succeeds.
	w.env.Clock.Advance(time.Millisecond)
	pf = adm.get(b + "/admin/policy")
	tightened := adm.post(b+"/admin/policy", pf, baseForm(map[string]string{"dual_control_threshold": "10.00"}))
	if tightened.Status != http.StatusOK {
		t.Fatalf("tighten dual control = %d", tightened.Status)
	}
	if got := testutil.Must(w.env.Svc.GetNetwork(ctx, w.admin, w.net.ID)).Policy.DualControlThreshold; got != 1000 {
		t.Fatalf("DualControlThreshold after tighten = %d, want 1000", got)
	}

	// 5. Loosening (50.00) or disabling (0.00) is refused (403) with #error-summary and operator CLI hint.
	for _, attempt := range []string{"50.00", "0.00"} {
		pf = adm.get(b + "/admin/policy")
		refused := adm.post(b+"/admin/policy", pf, baseForm(map[string]string{"dual_control_threshold": attempt}))
		if refused.Status != http.StatusForbidden {
			t.Fatalf("loosen/disable dual control (%s) = %d, want 403", attempt, refused.Status)
		}
		checkPage(t, "admin policy weaken refusal "+attempt, refused)
		adm.mustContain(refused, `id="error-summary"`, `href="#f-dual_control_threshold"`, "circula dual-control")
		if got := testutil.Must(w.env.Svc.GetNetwork(ctx, w.admin, w.net.ID)).Policy.DualControlThreshold; got != 1000 {
			t.Fatalf("weakening attempt %s changed threshold to %d", attempt, got)
		}
	}

	// 6. Omitting dual_control_threshold preserves stored value (1000).
	w.env.Clock.Advance(time.Millisecond)
	pf = adm.get(b + "/admin/policy")
	preserved := adm.post(b+"/admin/policy", pf, baseForm(map[string]string{
		"dual_control_threshold": "<delete>",
		"proposal_expiry_days":   "9",
	}))
	if preserved.Status != http.StatusOK {
		t.Fatalf("policy update omitting threshold = %d", preserved.Status)
	}
	if got := testutil.Must(w.env.Svc.GetNetwork(ctx, w.admin, w.net.ID)).Policy.DualControlThreshold; got != 1000 {
		t.Fatalf("omitted threshold changed to %d, want 1000", got)
	}
}

// Governance template A11y & usability fixes:
// - admin_recovery #f-confirm on <input> and objection error visibility when CanRequest=false
// - admin_break_glass read-and-stabilise limits explanation
// - review_signals novalidate + 422/409 #error-summary re-render
// - dispute_view outcome select inline error / aria-invalid / aria-describedby
// - touch target sizing in style.css
func TestGovernanceTemplatesA11yAndUsabilityFixes(t *testing.T) {
	t.Run("admin recovery input id and objection error when CanRequest is false", func(t *testing.T) {
		w := newWorld(t)
		b := w.base()
		ctx := w.env.Ctx

		if _, err := w.env.Store.DB().Exec(`UPDATE members SET status = 'suspended' WHERE id = ?`, w.adminM.ID); err != nil {
			t.Fatal(err)
		}
		alice := w.browser(t)
		alice.login("alice@example.org")
		form := alice.get(b + "/admin-recovery")
		badReq := alice.post(b+"/admin-recovery", form, url.Values{})
		if badReq.Status != http.StatusUnprocessableEntity {
			t.Fatalf("unconfirmed recovery request = %d, want 422", badReq.Status)
		}
		checkPage(t, "admin recovery request error", badReq)
		alice.mustContain(badReq,
			`<input type="checkbox" id="f-confirm" name="confirm" value="1" aria-invalid="true" aria-describedby="e-confirm">`,
			`id="e-confirm"`,
		)

		// Submit Alice's request and advance through two approvals into the 48h objection period.
		req := testutil.Must(w.env.Svc.RequestAdminRecovery(ctx, w.alice, w.net.ID, service.AdminRecoveryInput{IdempotencyKey: w.env.Key()}))
		op := domain.SystemActor("cli-admin-recovery")
		for _, label := range []string{"Olga", "Piet"} {
			testutil.Must(w.env.Svc.ApproveAdminRecovery(ctx, op, service.AdminRecoveryDecision{
				Network: "town", RequestID: req.ID, Operator: label, Reason: "verified",
			}))
		}

		// Bob has CanRequest=false (open request exists), CanObject=true.
		bob := w.browser(t)
		bob.login("bob@example.org")
		objPage := bob.get(b + "/admin-recovery")
		badObj := bob.post(b+"/admin-recovery/"+req.ID+"/objection", objPage, url.Values{})
		if badObj.Status != http.StatusUnprocessableEntity {
			t.Fatalf("unconfirmed objection = %d, want 422", badObj.Status)
		}
		checkPage(t, "admin recovery objection error", badObj)
		fieldID := "objection-" + req.ID
		bob.mustContain(badObj,
			`id="error-summary"`,
			`href="#f-`+fieldID+`"`,
			`id="e-`+fieldID+`"`,
			`<input type="checkbox" id="f-`+fieldID+`" name="confirm" value="1" aria-invalid="true" aria-describedby="e-`+fieldID+`">`,
		)
	})

	t.Run("break-glass limits explanation", func(t *testing.T) {
		w := newWorld(t)
		adm := w.browser(t)
		adm.login("admin@example.org")
		p := adm.get(w.base() + "/admin/break-glass")
		checkPage(t, "admin break glass limits", p)
		adm.mustContain(p, "read-and-stabilise operations only", "no authority to move balances", "time-limited and audited at both platform and network scope")
	})

	t.Run("signals novalidate and 422 error-summary re-render", func(t *testing.T) {
		w := newWorld(t)
		b := w.base()
		pol := w.net.Policy
		pol.ActivitySignalsEnabled = true
		testutil.Must(w.env.Svc.UpdatePolicy(w.env.Ctx, w.admin, w.net.ID, service.PolicyChange{
			Policy: pol, Reason: "enable signals", IdempotencyKey: w.env.Key(),
		}))
		for i := 0; i < domain.DefaultVelocitySignalProposals+1; i++ {
			testutil.Must(w.env.Svc.ProposeTransaction(w.env.Ctx, w.alice, w.net.ID, service.ProposeInput{
				CounterpartyID: w.bobM.ID, Direction: service.ProposerPays, Amount: 1, IdempotencyKey: w.env.Key(),
			}))
		}
		adm := w.browser(t)
		adm.login("admin@example.org")
		open := adm.get(b + "/review/activity-signals")
		checkPage(t, "signals open", open)
		adm.mustContain(open, `resolve" novalidate>`)
		m := regexp.MustCompile(`action="(/n/town/review/activity-signals/([^"]+)/resolve)"`).FindStringSubmatch(open.Body)
		if m == nil {
			t.Fatalf("resolve form missing: %s", snippet(open.Body))
		}
		action, sigID := m[1], m[2]

		// Missing outcome and blank reason return 422 with #error-summary and inline errors.
		bad := adm.post(action, open, url.Values{"outcome": {""}, "reason": {"   "}})
		if bad.Status != http.StatusUnprocessableEntity {
			t.Fatalf("signals empty submit = %d, want 422", bad.Status)
		}
		checkPage(t, "signals 422 error summary", bad)
		adm.mustContain(bad, `id="error-summary"`, `aria-invalid="true"`, `id="e-outcome-`+sigID+`"`, `href="#f-outcome-`+sigID+`"`)

		// Valid outcome with empty reason returns 422 on reason and retains selected radio.
		badReason := adm.post(action, open, url.Values{"outcome": {"no-action"}, "reason": {"  "}})
		if badReason.Status != http.StatusUnprocessableEntity {
			t.Fatalf("signals missing reason = %d, want 422", badReason.Status)
		}
		checkPage(t, "signals 422 missing reason", badReason)
		adm.mustContain(badReason, `id="error-summary"`, `id="e-reason-`+sigID+`"`, `href="#f-reason-`+sigID+`"`)
	})

	t.Run("dispute outcome select inline error", func(t *testing.T) {
		w := newWorld(t)
		b := w.base()
		tx := w.env.Trade(w.net.ID, w.alice, w.bob, w.aliceM, w.bobM, 500)
		d := testutil.Must(w.env.Svc.OpenDispute(w.env.Ctx, w.alice, w.net.ID, service.OpenDisputeInput{
			TxID: tx.ID, Category: "quality", Statement: "broken", IdempotencyKey: w.env.Key(),
		}))
		adm := w.browser(t)
		adm.login("admin@example.org")
		dv := adm.get(b + "/disputes/" + d.ID)
		bad := adm.post(b+"/disputes/"+d.ID+"/resolve", dv, url.Values{
			"outcome": {"bogus"}, "rationale": {"test"}, "step": {"confirm"},
		})
		if bad.Status != http.StatusUnprocessableEntity {
			t.Fatalf("invalid dispute outcome = %d, want 422", bad.Status)
		}
		checkPage(t, "dispute outcome select error", bad)
		adm.mustContain(bad, `id="e-outcome"`, `<select id="f-outcome" name="outcome" aria-invalid="true" aria-describedby="e-outcome">`)
	})

	t.Run("touch target sizing in stylesheet", func(t *testing.T) {
		w := newWorld(t)
		css := w.browser(t).get("/static/style.css")
		if css.Status != http.StatusOK {
			t.Fatalf("GET /static/style.css = %d", css.Status)
		}
		if !strings.Contains(css.Body, ".member-actions a,.gov-actions a{") || !strings.Contains(css.Body, "min-height:44px;min-width:44px") {
			t.Errorf("style.css lacks 44px touch targets for member/governance action links")
		}
	})
}
