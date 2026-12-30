package web

import (
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/djshellshoxxx/circula/internal/domain"
	"github.com/djshellshoxxx/circula/internal/service"
	"github.com/djshellshoxxx/circula/internal/testutil"
)

func openBGForTest(t *testing.T, w *world, operator, second, reason string) *domain.BreakGlassSession {
	t.Helper()
	return testutil.Must(w.env.Svc.OpenBreakGlass(w.env.Ctx, domain.SystemActor("bg-test"), service.OpenBreakGlassInput{
		Network:        w.net.ID,
		Operator:       operator,
		SecondOperator: second,
		Reason:         reason,
		TTL:            30 * time.Minute,
	}))
}

func grantBGAdminForTest(t *testing.T, w *world, sessionID, login, reason string) {
	t.Helper()
	testutil.Must(w.env.Svc.GrantBreakGlassAdmin(w.env.Ctx, domain.SystemActor("bg-test"), service.GrantBreakGlassInput{
		SessionID: sessionID,
		Network:   w.net.ID,
		Login:     login,
		Reason:    reason,
	}))
}

func TestPolicyObjectionsUIAndPrivacy(t *testing.T) {
	w := newWorld(t)
	b := w.base()
	ctx := w.env.Ctx

	// Schedule an adverse policy change (lower default credit limit -> 14d notice).
	pol := w.net.Policy
	pol.DefaultCreditLimit = 5000
	testutil.Must(w.env.Svc.UpdatePolicy(ctx, w.admin, w.net.ID, service.PolicyChange{
		Policy: pol, Reason: "scheduled reduction for test", IdempotencyKey: w.env.Key(),
	}))
	log := testutil.Must(w.env.Svc.PolicyLog(ctx, w.admin, w.net.ID))
	pendVer := 0
	for _, e := range log {
		if e.Pending {
			pendVer = e.Version
			break
		}
	}
	if pendVer == 0 {
		t.Fatal("expected pending scheduled policy version")
	}

	// Alice submits an objection through the web form.
	alice := w.browser(t)
	alice.login("alice@example.org")
	rp := alice.get(b + "/policy")
	checkPage(t, "rules with pending policy", rp)
	alice.mustContain(rp, `action="/n/town/policy/object"`, "Objections to scheduled policy version "+strconv.Itoa(pendVer))

	// Empty reason returns 422 with error summary.
	bad := alice.post(b+"/policy/object", rp, url.Values{"policy_version": {strconv.Itoa(pendVer)}, "reason": {"  "}})
	if bad.Status != http.StatusUnprocessableEntity {
		t.Fatalf("empty objection reason = %d, want 422", bad.Status)
	}
	checkPage(t, "policy objection 422", bad)
	alice.mustContain(bad, `id="error-summary"`, `href="#f-reason"`)

	submitted := alice.post(b+"/policy/object", rp, url.Values{
		"policy_version": {strconv.Itoa(pendVer)},
		"reason":         {"Please keep the current credit limit while seasonal demand peaks."},
	})
	if submitted.Status != http.StatusOK {
		t.Fatalf("submit policy objection = %d", submitted.Status)
	}
	alice.mustContain(submitted, "Your objection to scheduled policy version", "Your objection", "Withdraw objection")

	// Extract Alice's objection ID from her withdraw form.
	wm := regexp.MustCompile(`action="(/n/town/policy/objections/([^"]+)/withdraw)"`).FindStringSubmatch(submitted.Body)
	if wm == nil {
		t.Fatalf("withdraw form missing from Alice's policy view: %s", snippet(submitted.Body))
	}
	withdrawURL, objID := wm[1], wm[2]

	// Bob sees aggregate count and reason, NEVER Alice's identity or objection ID.
	bob := w.browser(t)
	bob.login("bob@example.org")
	bp := bob.get(b + "/policy")
	checkPage(t, "rules objection privacy view", bp)
	bob.mustContain(bp, "1 total (1 active, 0 withdrawn).", "Member objection (identity hidden)", "Please keep the current credit limit")
	for _, secret := range []string{"Alice", w.aliceM.ID, objID, "Withdraw objection"} {
		if strings.Contains(bp.Body, secret) {
			t.Errorf("Bob's policy view leaked %q", secret)
		}
	}

	// Break-glass admin sees the objection but cannot respond (no form, 403 on POST).
	_, bgM := w.env.Member(w.admin, w.net, "bgop@example.org")
	bg := openBGForTest(t, w, "OpOne", "OpTwo", "incident triage")
	grantBGAdminForTest(t, w, bg.ID, "bgop@example.org", "investigate")
	bgB := w.browser(t)
	bgB.login("bgop@example.org")
	bgPol := bgB.get(b + "/admin/policy")
	checkPage(t, "admin policy bgAdmin view", bgPol)
	bgB.mustContain(bgPol, "Break-glass administrator access is read-and-stabilise only", "Please keep the current credit limit")
	if strings.Contains(bgPol.Body, "/admin/policy/objections/"+objID+"/respond") {
		t.Error("bgAdmin saw objection response form")
	}
	bgResp := bgB.post(b+"/admin/policy/objections/"+objID+"/respond", bgPol, url.Values{"response": {"bg attempt"}})
	if bgResp.Status != http.StatusForbidden {
		t.Fatalf("bgAdmin respond policy objection = %d, want 403", bgResp.Status)
	}
	_ = bgM
	testutil.Must(w.env.Svc.CloseBreakGlass(ctx, domain.SystemActor("bg-test"), bg.ID, "done"))

	// Lasting admin records a written governance response.
	adm := w.browser(t)
	adm.login("admin@example.org")
	ap := adm.get(b + "/admin/policy")
	checkPage(t, "admin policy with objection", ap)
	adm.mustContain(ap, "Recorded objections for scheduled policy version", "Please keep the current credit limit",
		"/admin/policy/objections/"+objID+"/respond")

	badResp := adm.post(b+"/admin/policy/objections/"+objID+"/respond", ap, url.Values{"response": {""}})
	if badResp.Status != http.StatusUnprocessableEntity {
		t.Fatalf("empty admin objection response = %d, want 422", badResp.Status)
	}
	respOK := adm.post(b+"/admin/policy/objections/"+objID+"/respond", ap, url.Values{
		"response": {"We reviewed seasonal usage and will re-check limits next month."},
	})
	if respOK.Status != http.StatusOK {
		t.Fatalf("admin respond policy objection = %d", respOK.Status)
	}
	adm.mustContain(respOK, "Your governance response was recorded", "We reviewed seasonal usage")

	// Alice sees the admin response and withdraws her own objection.
	apAlice := alice.get(b + "/policy")
	alice.mustContain(apAlice, "We reviewed seasonal usage")
	wdOK := alice.post(withdrawURL, apAlice, url.Values{})
	if wdOK.Status != http.StatusOK {
		t.Fatalf("withdraw policy objection = %d", wdOK.Status)
	}
	alice.mustContain(wdOK, "Your objection was withdrawn.", "1 total (0 active, 1 withdrawn).")
}

func TestGovernanceProposalsUIFullFlow(t *testing.T) {
	w := newWorld(t)
	b := w.base()
	_, revM := w.env.Member(w.admin, w.net, "rev@example.org")
	testutil.Must(0, w.env.Svc.AssignRole(w.env.Ctx, w.admin, w.net.ID, revM.ID, domain.RoleReviewer))

	// Alice submits proposal 1 (full flow) and proposal 2 (withdraw).
	alice := w.browser(t)
	alice.login("alice@example.org")
	lp := alice.get(b + "/governance/proposals")
	checkPage(t, "governance proposals list", lp)
	alice.mustContain(lp, "voluntary and non-binding")

	bad := alice.post(b+"/governance/proposals", lp, url.Values{})
	if bad.Status != http.StatusUnprocessableEntity {
		t.Fatalf("empty proposal submit = %d, want 422", bad.Status)
	}
	checkPage(t, "governance proposals 422", bad)
	alice.mustContain(bad, `id="error-summary"`)

	created := alice.post(b+"/governance/proposals", lp, url.Values{
		"category":  {string(domain.ProposalCommunityRule)},
		"title":     {"Publish monthly totals"},
		"body":      {"Post aggregate trade counts at the end of each month."},
		"rationale": {"Gives members visibility without sharing personal balances."},
	})
	if created.Status != http.StatusOK || !strings.HasPrefix(created.URL, b+"/governance/proposals/") {
		t.Fatalf("create proposal landed at %d %s", created.Status, created.URL)
	}
	propID := strings.TrimPrefix(created.URL, b+"/governance/proposals/")
	checkPage(t, "governance proposal detail author", created)
	alice.mustContain(created, "Publish monthly totals", "Withdraw proposal")

	// Independent reviewer reviews with mandatory conflict attestation.
	rev := w.browser(t)
	rev.login("rev@example.org")
	rd := rev.get(b + "/governance/proposals/" + propID)
	checkPage(t, "governance proposal detail reviewer", rd)
	badRev := rev.post(b+"/governance/proposals/"+propID+"/review", rd, url.Values{
		"recommendation": {"support"},
		"rationale":      {"Looks reasonable."},
	})
	if badRev.Status != http.StatusUnprocessableEntity {
		t.Fatalf("review without conflict attestation = %d, want 422", badRev.Status)
	}
	rev.mustContain(badRev, `href="#f-conflict_attested"`)

	revOK := rev.post(b+"/governance/proposals/"+propID+"/review", rd, url.Values{
		"recommendation":    {"support"},
		"rationale":         {"Aggregate totals keep member privacy intact."},
		"conflict_attested": {"1"},
	})
	if revOK.Status != http.StatusOK {
		t.Fatalf("proposal review = %d", revOK.Status)
	}
	rev.mustContain(revOK, "Your independent review was recorded.", "Open 48-hour objection period")

	// Open 48h objection window.
	opened := rev.post(b+"/governance/proposals/"+propID+"/open-objection", revOK, url.Values{})
	if opened.Status != http.StatusOK {
		t.Fatalf("open objection period = %d", opened.Status)
	}
	rev.mustContain(opened, "The 48-hour community objection period is now open.")

	// Bob objects during the 48h window.
	bob := w.browser(t)
	bob.login("bob@example.org")
	bd := bob.get(b + "/governance/proposals/" + propID)
	checkPage(t, "governance proposal detail objection open", bd)
	objOK := bob.post(b+"/governance/proposals/"+propID+"/object", bd, url.Values{
		"reason": {"Please clarify how small networks stay anonymous."},
	})
	if objOK.Status != http.StatusOK {
		t.Fatalf("proposal objection = %d", objOK.Status)
	}
	bob.mustContain(objOK, "Your objection to this proposal was recorded.")

	// Advance past 48h window; lasting admin finalizes non-binding disposition.
	w.env.Clock.Advance(domain.GovernanceObjectionWindow + time.Minute)
	adm := w.browser(t)
	adm.login("admin@example.org")
	ad := adm.get(b + "/governance/proposals/" + propID)
	checkPage(t, "governance proposal detail finalize ready", ad)
	adm.mustContain(ad, "Final non-binding disposition", "Record final disposition")
	finOK := adm.post(b+"/governance/proposals/"+propID+"/finalize", ad, url.Values{
		"decision":  {string(domain.ProposalApprovedForAdoption)},
		"rationale": {"Approved with minimum-member-count threshold note."},
	})
	if finOK.Status != http.StatusOK {
		t.Fatalf("finalize proposal = %d", finOK.Status)
	}
	adm.mustContain(finOK, "The proposal&#39;s final disposition was recorded.", "Approved for adoption")

	// Proposal 2: author withdraws.
	created2 := alice.post(b+"/governance/proposals", alice.get(b+"/governance/proposals"), url.Values{
		"category":  {string(domain.ProposalOperationalChange)},
		"title":     {"Draft change to withdraw"},
		"body":      {"Temporary suggestion."},
		"rationale": {"Testing withdrawal flow."},
	})
	prop2ID := strings.TrimPrefix(created2.URL, b+"/governance/proposals/")
	wd := alice.post(b+"/governance/proposals/"+prop2ID+"/withdraw", created2, url.Values{})
	if wd.Status != http.StatusOK {
		t.Fatalf("withdraw proposal = %d", wd.Status)
	}
	alice.mustContain(wd, "Your governance proposal was withdrawn.", "Withdrawn")

	// Status filter works.
	filtered := bob.get(b + "/governance/proposals?status=approved_for_adoption")
	bob.mustContain(filtered, "Publish monthly totals")
	if strings.Contains(filtered.Body, "Draft change to withdraw") {
		t.Error("status filter leaked withdrawn proposal")
	}
}

func TestReviewerNominationsAndRecusalUI(t *testing.T) {
	w := newWorld(t)
	b := w.base()
	ctx := w.env.Ctx
	_, carolM := w.env.Member(w.admin, w.net, "carol@example.org")

	// Alice nominates Bob (unobjected -> accept -> 48h -> confirm).
	alice := w.browser(t)
	alice.login("alice@example.org")
	gp := alice.get(b + "/governance/reviewers")
	checkPage(t, "reviewer nominations member", gp)
	nom1Res := alice.post(b+"/governance/reviewers/nominate", gp, url.Values{
		"nominee_id": {w.bobM.ID},
		"rationale":  {"Balanced mediator in past trades."},
	})
	if nom1Res.Status != http.StatusOK {
		t.Fatalf("nominate Bob = %d", nom1Res.Status)
	}
	alice.mustContain(nom1Res, "Your reviewer nomination was submitted.", "Nominee: bob@example.org")
	noms := testutil.Must(w.env.Svc.ListReviewerNominations(ctx, w.admin, w.net.ID, service.Page{}))
	if len(noms) != 1 {
		t.Fatalf("got %d nominations, want 1", len(noms))
	}
	nom1ID := noms[0].Nomination.ID

	// Bob accepts voluntarily.
	bob := w.browser(t)
	bob.login("bob@example.org")
	bp := bob.get(b + "/governance/reviewers")
	bob.mustContain(bp, "Accept nomination", "Decline nomination")
	accRes := bob.post(b+"/governance/reviewers/nominations/"+nom1ID+"/respond", bp, url.Values{"decision": {"accept"}})
	if accRes.Status != http.StatusOK {
		t.Fatalf("accept nomination = %d", accRes.Status)
	}
	bob.mustContain(accRes, "You accepted the reviewer nomination.")

	// Advance past 48h objection window and confirm as lasting admin.
	w.env.Clock.Advance(domain.GovernanceObjectionWindow + time.Minute)
	adm := w.browser(t)
	adm.login("admin@example.org")
	ap := adm.get(b + "/governance/reviewers")
	checkPage(t, "reviewer nominations admin ready to confirm", ap)
	adm.mustContain(ap, "Confirm and grant reviewer role")
	confRes := adm.post(b+"/governance/reviewers/nominations/"+nom1ID+"/confirm", ap, url.Values{})
	if confRes.Status != http.StatusOK {
		t.Fatalf("confirm nomination = %d", confRes.Status)
	}
	adm.mustContain(confRes, "The reviewer nomination was confirmed", "Confirmed")

	bobMember := testutil.Must(w.env.Svc.GetMember(ctx, w.admin, w.net.ID, w.bobM.ID))
	if !bobMember.HasRole(domain.RoleReviewer) {
		t.Fatal("confirmed nominee did not receive RoleReviewer")
	}

	// Second nomination: Carol nominated -> accepts -> Alice objects (stops confirmation).
	nom2Res := bob.post(b+"/governance/reviewers/nominate", bob.get(b+"/governance/reviewers"), url.Values{
		"nominee_id": {carolM.ID},
		"rationale":  {"Active member."},
	})
	if nom2Res.Status != http.StatusOK {
		t.Fatalf("nominate Carol = %d", nom2Res.Status)
	}
	noms2 := testutil.Must(w.env.Svc.ListReviewerNominations(ctx, w.admin, w.net.ID, service.Page{}))
	nom2ID := ""
	for _, n := range noms2 {
		if n.Nomination.NomineeMemberID == carolM.ID {
			nom2ID = n.Nomination.ID
		}
	}
	carol := w.browser(t)
	carol.login("carol@example.org")
	carol.post(b+"/governance/reviewers/nominations/"+nom2ID+"/respond", carol.get(b+"/governance/reviewers"), url.Values{"decision": {"accept"}})

	apObj := alice.get(b + "/governance/reviewers")
	objRes := alice.post(b+"/governance/reviewers/nominations/"+nom2ID+"/object", apObj, url.Values{"reason": {"Prior unresolved conflict."}})
	if objRes.Status != http.StatusOK {
		t.Fatalf("object to nomination = %d", objRes.Status)
	}
	alice.mustContain(objRes, "Your objection was recorded.", "Stopped by objection")

	// Conflict-of-interest self-recusal with optional empty reason (SEC-014).
	doneTx := w.env.Trade(w.net.ID, w.alice, w.bob, w.aliceM, w.bobM, 200)
	dis := testutil.Must(w.env.Svc.OpenDispute(ctx, w.alice, w.net.ID, service.OpenDisputeInput{
		TxID: doneTx.ID, Category: "quality", Statement: "issue", IdempotencyKey: w.env.Key(),
	}))
	apRec := adm.get(b + "/governance/reviewers")
	adm.mustContain(apRec, "Conflict-of-interest self-recusal", "Reason (optional)")
	recRes := adm.post(b+"/governance/reviewers/recuse", apRec, url.Values{
		"target_type": {string(domain.RecusalTargetDispute)},
		"target_id":   {dis.ID},
		"reason":      {""},
	})
	if recRes.Status != http.StatusOK {
		t.Fatalf("self-recusal with empty reason = %d", recRes.Status)
	}
	adm.mustContain(recRes, "Your permanent self-recusal was recorded.", dis.ID, "No reason given")
}

func TestDelegationsUIAndGovernanceHub(t *testing.T) {
	w := newWorld(t)
	b := w.base()
	ctx := w.env.Ctx

	adm := w.browser(t)
	adm.login("admin@example.org")
	dp := adm.get(b + "/admin/delegations")
	checkPage(t, "admin delegations", dp)
	adm.mustContain(dp, "never allow moving credit", "1 to 30 days", "Audit observer")

	// Check admin_home links to /admin/delegations.
	ah := adm.get(b + "/admin")
	adm.mustContain(ah, `href="/n/town/admin/delegations"`)

	// Lasting admin grants audit_observer to Alice for 7 days.
	granted := adm.post(b+"/admin/delegations", dp, url.Values{
		"grantee_member_id": {w.aliceM.ID},
		"scope":             {string(domain.ScopeAuditObserver)},
		"duration_days":     {"7"},
		"reason":            {"Quarterly accountability check."},
	})
	if granted.Status != http.StatusOK {
		t.Fatalf("grant delegation = %d", granted.Status)
	}
	adm.mustContain(granted, "Delegated scope granted.", "alice@example.org", "Audit observer")

	// Alice sees her active delegation on /governance with renounce button + unified history + OperatorAuthDisclosure.
	alice := w.browser(t)
	alice.login("alice@example.org")
	gh := alice.get(b + "/governance")
	checkPage(t, "governance hub with delegation", gh)
	alice.mustContain(gh,
		"Your active delegated responsibilities", "Audit observer", "Renounce scope",
		"Collective operator authorization",
		"Recent unified governance history",
		`href="/n/town/governance/proposals"`,
		`href="/n/town/governance/reviewers"`,
	)
	rm := regexp.MustCompile(`action="(/n/town/delegations/([^"]+)/renounce)"`).FindStringSubmatch(gh.Body)
	if rm == nil {
		t.Fatalf("renounce form missing from governance hub: %s", snippet(gh.Body))
	}
	renRes := alice.post(rm[1], gh, url.Values{"reason": {""}})
	if renRes.Status != http.StatusOK {
		t.Fatalf("self-renounce delegation = %d", renRes.Status)
	}
	alice.mustContain(renRes, "You renounced your delegated scope.")

	// Grant another delegation and revoke by lasting admin.
	adm.post(b+"/admin/delegations", adm.get(b+"/admin/delegations"), url.Values{
		"grantee_member_id": {w.bobM.ID},
		"scope":             {string(domain.ScopeAnnouncements)},
		"duration_days":     {"5"},
		"reason":            {"Cover holiday notices."},
	})
	dp2 := adm.get(b + "/admin/delegations")
	rvm := regexp.MustCompile(`action="(/n/town/admin/delegations/([^"]+)/revoke)"`).FindStringSubmatch(dp2.Body)
	if rvm == nil {
		t.Fatalf("revoke form missing: %s", snippet(dp2.Body))
	}
	revOK := adm.post(rvm[1], dp2, url.Values{"reason": {"Coverage ended early."}})
	if revOK.Status != http.StatusOK {
		t.Fatalf("admin revoke delegation = %d", revOK.Status)
	}
	adm.mustContain(revOK, "Delegation revoked.", "Revoked")

	// Break-glass admin sees read-only note and POST is refused with 403.
	w.env.Member(w.admin, w.net, "bgdel@example.org")
	bg := openBGForTest(t, w, "OpOne", "OpTwo", "support review")
	grantBGAdminForTest(t, w, bg.ID, "bgdel@example.org", "inspect")
	bgB := w.browser(t)
	bgB.login("bgdel@example.org")
	bgDP := bgB.get(b + "/admin/delegations")
	bgB.mustContain(bgDP, "Break-glass administrator access is read-and-stabilise only")
	if bgB.post(b+"/admin/delegations", bgDP, url.Values{
		"grantee_member_id": {w.aliceM.ID},
		"scope":             {string(domain.ScopeAnnouncements)},
		"duration_days":     {"3"},
		"reason":            {"should fail"},
	}).Status != http.StatusForbidden {
		t.Fatal("expected 403 when bgAdmin grants delegation")
	}
	testutil.Must(w.env.Svc.CloseBreakGlass(ctx, domain.SystemActor("bg-test"), bg.ID, "done"))

	// GOV-021 14-day tempAdmin sees read-only note, cannot grant delegation (403), and is badged on admin_members.html.
	if _, err := w.env.Store.DB().Exec(`UPDATE members SET status = 'suspended' WHERE id = ?`, w.adminM.ID); err != nil {
		t.Fatal(err)
	}
	req := testutil.Must(w.env.Svc.RequestAdminRecovery(ctx, w.alice, w.net.ID, service.AdminRecoveryInput{IdempotencyKey: w.env.Key()}))
	op := domain.SystemActor("cli-admin-recovery")
	testutil.Must(w.env.Svc.ApproveAdminRecovery(ctx, op, service.AdminRecoveryDecision{Network: w.net.Slug, RequestID: req.ID, Operator: "OpA", Reason: "ok"}))
	testutil.Must(w.env.Svc.ApproveAdminRecovery(ctx, op, service.AdminRecoveryDecision{Network: w.net.Slug, RequestID: req.ID, Operator: "OpB", Reason: "ok"}))
	w.env.Clock.Advance(domain.AdminRecoveryObjectionWindow + time.Minute)
	testutil.Must(w.env.Svc.FinalizeAdminRecovery(ctx, op, service.AdminRecoveryDecision{Network: w.net.Slug, RequestID: req.ID, Operator: "OpC", Reason: "ok"}))

	tempDP := alice.get(b + "/admin/delegations")
	alice.mustContain(tempDP, "Temporary 14-day recovery administrators (GOV-021) cannot grant or revoke delegations.")
	if alice.post(b+"/admin/delegations", tempDP, url.Values{
		"grantee_member_id": {w.bobM.ID},
		"scope":             {string(domain.ScopeAnnouncements)},
		"duration_days":     {"3"},
		"reason":            {"should fail"},
	}).Status != http.StatusForbidden {
		t.Fatal("expected 403 when tempAdmin grants delegation")
	}

	membersPage := alice.get(b + "/admin/members")
	checkPage(t, "admin members temp admin badge", membersPage)
	alice.mustContain(membersPage, "Temporary administrator (GOV-021, ends ")
}

func TestBreakGlassAccountabilityAndAdminReviewUI(t *testing.T) {
	w := newWorld(t)
	b := w.base()
	ctx := w.env.Ctx

	bg := openBGForTest(t, w, "OpAlpha", "OpBeta", "database integrity investigation")
	testutil.Must(w.env.Svc.CloseBreakGlass(ctx, domain.SystemActor("bg-test"), bg.ID, "completed investigation"))

	// Advance >24h without report so overdue badge displays.
	w.env.Clock.Advance(domain.BreakGlassReportSLA + time.Hour)
	adm := w.browser(t)
	adm.login("admin@example.org")
	bpOverdue := adm.get(b + "/admin/break-glass")
	checkPage(t, "break glass overdue accountability", bpOverdue)
	adm.mustContain(bpOverdue,
		"Operator authorization mode",
		"Collective multi-party authorization: 2-of-3",
		"Report overdue (&gt;24h)",
		"Record administrator review",
	)

	// Submit accountability report and independent operator review.
	testutil.Must(w.env.Svc.SubmitBreakGlassReport(ctx, domain.SystemActor("bg-report"), service.BreakGlassReportInput{
		SessionID:           bg.ID,
		AuthorOperator:      "OpAlpha",
		ActionsSummary:      "Verified ledger totals and inspected error logs.",
		DataAccessedSummary: "Aggregate table row counts only.",
		RemediationStatus:   domain.RemediationResolved,
		FollowUpNotes:       "No follow-up needed.",
	}))
	testutil.Must(w.env.Svc.ReviewBreakGlassSession(ctx, domain.SystemActor("bg-review"), service.BreakGlassReviewInput{
		SessionID:        bg.ID,
		ReviewerOperator: "OpGamma",
		Outcome:          domain.ReviewOutcomeCompliant,
		Findings:         "Scope matched ticket.",
	}))

	bp := adm.get(b + "/admin/break-glass")
	checkPage(t, "break glass report and operator review", bp)
	adm.mustContain(bp,
		"Verified ledger totals and inspected error logs.",
		"Aggregate table row counts only.",
		"Operator OpGamma",
		"Scope matched ticket.",
	)

	// Validation failure on empty findings.
	bad := adm.post(b+"/admin/break-glass/"+bg.ID+"/review", bp, url.Values{
		"outcome":  {domain.ReviewOutcomeCompliant},
		"findings": {""},
	})
	if bad.Status != http.StatusUnprocessableEntity {
		t.Fatalf("empty break-glass review findings = %d, want 422", bad.Status)
	}
	adm.mustContain(bad, `id="error-summary"`, `href="#f-findings-`+bg.ID+`"`)

	// Lasting admin records independent review.
	okRes := adm.post(b+"/admin/break-glass/"+bg.ID+"/review", bp, url.Values{
		"outcome":  {domain.ReviewOutcomeConcernsNoted},
		"findings": {"Request follow-up note on log retention."},
	})
	if okRes.Status != http.StatusOK {
		t.Fatalf("admin break-glass review = %d", okRes.Status)
	}
	adm.mustContain(okRes, "Your independent administrator review was recorded.", "Request follow-up note on log retention.")

	// bgAdmin cannot submit independent break-glass review (403).
	w.env.Member(w.admin, w.net, "bgrev@example.org")
	bg2 := openBGForTest(t, w, "OpOne", "OpTwo", "second session")
	grantBGAdminForTest(t, w, bg2.ID, "bgrev@example.org", "review check")
	bgB := w.browser(t)
	bgB.login("bgrev@example.org")
	bgPage := bgB.get(b + "/admin/break-glass")
	bgB.mustContain(bgPage, "Break-glass administrator access cannot record independent reviews")
	if bgB.post(b+"/admin/break-glass/"+bg.ID+"/review", bgPage, url.Values{
		"outcome":  {domain.ReviewOutcomeCompliant},
		"findings": {"should be refused"},
	}).Status != http.StatusForbidden {
		t.Fatal("expected 403 when bgAdmin submits break-glass review")
	}
}
