package web

import (
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/djshellshoxxx/circula/internal/domain"
	"github.com/djshellshoxxx/circula/internal/service"
	"github.com/djshellshoxxx/circula/internal/testutil"
)

// GOV-016: active, suspended, and departed members can reach /challenges,
// submit challenges, inspect detail pages, and independent reviewers/admins
// decide them through /admin/challenges while conflicted deciders are excluded.
func TestChallengeWebFlowAndAccessControl(t *testing.T) {
	w := newWorld(t)
	b := w.base()
	ctx := w.env.Ctx

	// Create an independent reviewer, a departed member, and a second network.
	_, revM := w.env.Member(w.admin, w.net, "rita@example.org")
	testutil.Must(0, w.env.Svc.AssignRole(ctx, w.admin, w.net.ID, revM.ID, domain.RoleReviewer))
	_, doraM := w.env.Member(w.admin, w.net, "dora@example.org")
	fran := w.env.Person("fran@example.org")
	otherNet, _ := w.env.Network(fran, "other", nil)
	_ = otherNet

	// Admin lowers Alice's credit limit (active member), suspends Bob, and removes Dora.
	lim := int64(2500)
	testutil.Must(0, w.env.Svc.SetCreditLimit(ctx, w.admin, w.net.ID, service.SetLimitInput{
		MemberID: w.aliceM.ID, Limit: &lim, Reason: "lower limit",
	}))
	testutil.Must(0, w.env.Svc.SuspendMember(ctx, w.admin, w.net.ID, w.bobM.ID, "paused for review"))
	testutil.Must(w.env.Svc.DepartMember(ctx, w.admin, w.net.ID, service.DepartInput{
		MemberID: doraM.ID, ReasonCode: domain.RemovalRuleBreach, Reason: "removed",
	}))

	// 1. Active member (Alice): validation, CSRF, state refusals, and valid credit_limit challenge.
	alice := w.browser(t)
	alice.login("alice@example.org")
	f := alice.get(b + "/challenges")
	if f.Status != http.StatusOK {
		t.Fatalf("active member GET /challenges = %d", f.Status)
	}
	checkPage(t, "challenges form", f)
	sec014VerifyOptionalPostFields(t, "GET "+b+"/challenges", f.Body)
	alice.mustContain(f, "Challenge a decision", "Listing reference (optional)", "An upheld challenge instructs administrators to reverse")

	// Missing CSRF rejected with 403.
	if r := alice.post(b+"/challenges", nil, url.Values{"kind": {"credit_limit"}, "reason": {"no csrf"}}); r.Status != http.StatusForbidden {
		t.Fatalf("POST /challenges without CSRF = %d, want 403", r.Status)
	}

	// Empty submission returns 422 with #error-summary and retains nothing lost.
	bad := alice.post(b+"/challenges", f, url.Values{"kind": {""}, "reason": {"   "}})
	if bad.Status != http.StatusUnprocessableEntity {
		t.Fatalf("empty challenge submit = %d, want 422", bad.Status)
	}
	checkPage(t, "challenges empty 422", bad)
	alice.mustContain(bad, `id="error-summary"`, `href="#f-kind"`, `href="#f-reason"`, `aria-invalid="true"`)

	// listing_removal with invalid listing id returns 422 on subject_id and keeps reason.
	badList := alice.post(b+"/challenges", f, url.Values{
		"kind": {"listing_removal"}, "subject_id": {"not-a-valid-id"}, "reason": {"Please restore my bike listing"},
	})
	if badList.Status != http.StatusUnprocessableEntity {
		t.Fatalf("listing_removal bad subject = %d, want 422", badList.Status)
	}
	checkPage(t, "challenges bad subject 422", badList)
	alice.mustContain(badList, `id="error-summary"`, `href="#f-subject_id"`, "Please restore my bike listing")

	// Active member challenging membership removal returns 409 and preserves input.
	badState := alice.post(b+"/challenges", f, url.Values{
		"kind": {"removal"}, "reason": {"I am still active"},
	})
	if badState.Status != http.StatusConflict {
		t.Fatalf("active member removal challenge = %d, want 409", badState.Status)
	}
	checkPage(t, "challenges invalid state 409", badState)
	alice.mustContain(badState, `id="error-summary"`, "Only a removed or suspended membership", "I am still active")

	// Valid credit_limit challenge succeeds and redirects to /challenges.
	submitted := alice.post(b+"/challenges", f, url.Values{
		"kind": {"credit_limit"}, "reason": {"Limit cut was based on an outdated dispute"},
	})
	if submitted.Status != http.StatusOK || submitted.URL != b+"/challenges" {
		t.Fatalf("valid challenge submit = %d %s", submitted.Status, submitted.URL)
	}
	checkPage(t, "challenges after submit", submitted)
	alice.mustContain(submitted, "Your challenge was submitted", "Credit-limit reduction", "Awaiting decision", "Limit cut was based on an outdated dispute")

	aliceChs := testutil.Must(w.env.Svc.ListChallenges(ctx, w.alice, w.net.ID, ""))
	if len(aliceChs) != 1 {
		t.Fatalf("alice challenges = %d, want 1", len(aliceChs))
	}
	aliceChID := aliceChs[0].ID

	// 2. Suspended member (Bob) can view /challenges, submit a removal challenge, and view detail.
	bob := w.browser(t)
	bob.login("bob@example.org")
	bf := bob.get(b + "/challenges")
	if bf.Status != http.StatusOK {
		t.Fatalf("suspended member GET /challenges = %d", bf.Status)
	}
	checkPage(t, "suspended member challenges", bf)
	bDone := bob.post(b+"/challenges", bf, url.Values{
		"kind": {"removal"}, "reason": {"Suspension was issued without notice"},
	})
	if bDone.Status != http.StatusOK {
		t.Fatalf("suspended member POST /challenges = %d", bDone.Status)
	}
	bob.mustContain(bDone, "Your challenge was submitted", "Membership removal or suspension")
	bobChs := testutil.Must(w.env.Svc.ListChallenges(ctx, w.bob, w.net.ID, ""))
	if len(bobChs) != 1 {
		t.Fatalf("bob challenges = %d, want 1", len(bobChs))
	}
	bobChID := bobChs[0].ID

	// 3. Departed member (Dora) can view /challenges, submit a removal challenge, and view detail.
	dora := w.browser(t)
	dora.login("dora@example.org")
	df := dora.get(b + "/challenges")
	if df.Status != http.StatusOK {
		t.Fatalf("departed member GET /challenges = %d", df.Status)
	}
	checkPage(t, "departed member challenges", df)
	dDone := dora.post(b+"/challenges", df, url.Values{
		"kind": {"removal"}, "reason": {"Removal reason was inaccurate"},
	})
	if dDone.Status != http.StatusOK {
		t.Fatalf("departed member POST /challenges = %d", dDone.Status)
	}
	dora.mustContain(dDone, "Your challenge was submitted", "Removal reason was inaccurate")

	// 4. Detail visibility & cross-member / cross-network 404 privacy.
	alDet := alice.get(b + "/challenges/" + aliceChID)
	if alDet.Status != http.StatusOK {
		t.Fatalf("alice own detail = %d", alDet.Status)
	}
	checkPage(t, "alice challenge detail open", alDet)
	alice.mustContain(alDet, "Credit-limit reduction", "Awaiting decision", "Limit cut was based on an outdated dispute")

	// Alice cannot view Bob's challenge (404); Bob cannot view Alice's challenge (404).
	if r := alice.get(b + "/challenges/" + bobChID); r.Status != http.StatusNotFound {
		t.Fatalf("alice viewing bob challenge = %d, want 404", r.Status)
	}
	if r := bob.get(b + "/challenges/" + aliceChID); r.Status != http.StatusNotFound {
		t.Fatalf("bob viewing alice challenge = %d, want 404", r.Status)
	}
	if r := alice.get(b + "/challenges/not-an-id"); r.Status != http.StatusNotFound {
		t.Fatalf("invalid challenge id = %d, want 404", r.Status)
	}
	// Cross-network admin gets 404 for another network's challenge id.
	franB := w.browser(t)
	franB.login("fran@example.org")
	if r := franB.get("/n/other/challenges/" + aliceChID); r.Status != http.StatusNotFound {
		t.Fatalf("cross-network detail = %d, want 404", r.Status)
	}

	// 5. Reviewer/admin queue access & conflict-of-interest exclusion.
	if r := alice.get(b + "/admin/challenges"); r.Status != http.StatusForbidden {
		t.Fatalf("plain member GET /admin/challenges = %d, want 403", r.Status)
	}
	if r := bob.get(b + "/admin/challenges"); r.Status != http.StatusForbidden {
		t.Fatalf("suspended member GET /admin/challenges = %d, want 403", r.Status)
	}
	if r := dora.get(b + "/admin/challenges"); r.Status != http.StatusForbidden {
		t.Fatalf("departed member GET /admin/challenges = %d, want 403", r.Status)
	}

	// Admin took all three original decisions, so admin sees the queue without decision forms (no disabled buttons).
	adm := w.browser(t)
	adm.login("admin@example.org")
	admQ := adm.get(b + "/admin/challenges")
	if admQ.Status != http.StatusOK {
		t.Fatalf("admin GET /admin/challenges = %d", admQ.Status)
	}
	checkPage(t, "admin challenges conflicted view", admQ)
	if probs := ux027CheckDisabledControls(admQ.Body); len(probs) > 0 {
		t.Fatalf("admin challenges queue has disabled controls: %v", probs)
	}
	adm.mustContain(admQ, "AUD4-F02", "72 hours", "You cannot decide this challenge because you took the original decision")
	if strings.Contains(admQ.Body, "/decide") {
		t.Error("conflicted administrator was rendered a decision form")
	}
	// Direct POST by conflicted administrator returns 403 with #error-summary.
	conflictPost := adm.post(b+"/admin/challenges/"+aliceChID+"/decide", admQ, url.Values{
		"outcome": {"rejected"}, "rationale": {"I stand by my own decision"},
	})
	if conflictPost.Status != http.StatusForbidden {
		t.Fatalf("conflicted admin POST decide = %d, want 403", conflictPost.Status)
	}
	checkPage(t, "conflicted admin POST refusal", conflictPost)
	adm.mustContain(conflictPost, `id="error-summary"`, "Conflict-of-interest")

	// Admin can still read any network challenge detail.
	if r := adm.get(b + "/challenges/" + aliceChID); r.Status != http.StatusOK {
		t.Fatalf("admin viewing member challenge detail = %d", r.Status)
	}

	// 6. Independent reviewer (Rita) decides challenges.
	rita := w.browser(t)
	rita.login("rita@example.org")
	rq := rita.get(b + "/admin/challenges")
	if rq.Status != http.StatusOK {
		t.Fatalf("reviewer GET /admin/challenges = %d", rq.Status)
	}
	checkPage(t, "reviewer challenges queue", rq)
	sec014VerifyOptionalPostFields(t, "GET "+b+"/admin/challenges", rq.Body)
	rita.mustContain(rq, "/admin/challenges/"+aliceChID+"/decide", "/admin/challenges/"+bobChID+"/decide")

	// Missing CSRF on decide returns 403.
	if r := rita.post(b+"/admin/challenges/"+aliceChID+"/decide", nil, url.Values{"outcome": {"upheld"}, "rationale": {"ok"}}); r.Status != http.StatusForbidden {
		t.Fatalf("decide without CSRF = %d, want 403", r.Status)
	}

	// Validation 422 on missing rationale renders #error-summary and retains outcome.
	decBad := rita.post(b+"/admin/challenges/"+aliceChID+"/decide", rq, url.Values{
		"outcome": {"upheld"}, "rationale": {"  "},
	})
	if decBad.Status != http.StatusUnprocessableEntity {
		t.Fatalf("decide missing rationale = %d, want 422", decBad.Status)
	}
	checkPage(t, "decide missing rationale 422", decBad)
	rita.mustContain(decBad, `id="error-summary"`, `href="#f-rationale-`+aliceChID+`"`, `aria-invalid="true"`)

	// Valid uphold decision succeeds, flashes, moves challenge to Decided, notifies member.
	upheld := rita.post(b+"/admin/challenges/"+aliceChID+"/decide", rq, url.Values{
		"outcome": {"upheld"}, "rationale": {"The underlying dispute was already dismissed; restore the limit."},
	})
	if upheld.Status != http.StatusOK || upheld.URL != b+"/admin/challenges" {
		t.Fatalf("valid uphold = %d %s", upheld.Status, upheld.URL)
	}
	checkPage(t, "queue after uphold", upheld)
	rita.mustContain(upheld, "Challenge upheld", "The underlying dispute was already dismissed; restore the limit.")

	// Double decide returns 409 with #error-summary.
	again := rita.post(b+"/admin/challenges/"+aliceChID+"/decide", rq, url.Values{
		"outcome": {"rejected"}, "rationale": {"second attempt"},
	})
	if again.Status != http.StatusConflict {
		t.Fatalf("double decide = %d, want 409", again.Status)
	}
	checkPage(t, "double decide 409", again)
	rita.mustContain(again, `id="error-summary"`, "already been decided")

	// Alice sees the decided challenge on /challenges and /challenges/{id} (privacy-safe decider label).
	alDetDone := alice.get(b + "/challenges/" + aliceChID)
	checkPage(t, "alice challenge detail decided", alDetDone)
	alice.mustContain(alDetDone, "Decided", "Upheld", "The underlying dispute was already dismissed; restore the limit.",
		"Administrators are instructed to reverse the original decision", "An independent reviewer or administrator")
	if strings.Contains(alDetDone.Body, "rita@example.org") {
		t.Error("plain member detail leaked decider display name")
	}

	// Reviewer's inbox and member's inbox links both resolve to 200 (fixing the old 404!).
	aliceInbox := alice.get(b + "/inbox")
	alice.mustContain(aliceInbox, `href="/n/town/challenges/`+aliceChID+`"`)
	ritaInbox := rita.get(b + "/inbox")
	rita.mustContain(ritaInbox, `href="/n/town/admin/challenges"`)

	// 7. Reviewer cannot decide their own challenge (self-exclusion in UI and POST).
	limRev := int64(2000)
	testutil.Must(0, w.env.Svc.SetCreditLimit(ctx, w.admin, w.net.ID, service.SetLimitInput{
		MemberID: revM.ID, Limit: &limRev, Reason: "temp review",
	}))
	rf := rita.get(b + "/challenges")
	rita.post(b+"/challenges", rf, url.Values{"kind": {"credit_limit"}, "reason": {"My own limit cut"}})
	ritaChs := testutil.Must(w.env.Svc.ListChallenges(ctx, w.admin, w.net.ID, "requested"))
	var selfChID string
	for _, ch := range ritaChs {
		if ch.MemberID == revM.ID {
			selfChID = ch.ID
		}
	}
	if selfChID == "" {
		t.Fatal("reviewer self challenge not created")
	}
	rq2 := rita.get(b + "/admin/challenges")
	checkPage(t, "reviewer self challenge excluded", rq2)
	rita.mustContain(rq2, "You cannot decide this challenge because you submitted it")
	if strings.Contains(rq2.Body, "/admin/challenges/"+selfChID+"/decide") {
		t.Error("reviewer was offered a decision form for their own challenge")
	}
	// Verify reviewer's /challenges shows ONLY their own challenge, not Alice/Bob/Dora's.
	ritaOwn := rita.get(b + "/challenges")
	rita.mustContain(ritaOwn, "My own limit cut")
	if strings.Contains(ritaOwn.Body, "Suspension was issued without notice") {
		t.Error("reviewer /challenges leaked another member's challenge")
	}

	// 8. AUD4-F02 72-hour credential recovery cooldown refusal renders 403 with #error-summary.
	codes := testutil.Must(w.env.Svc.GenerateRecoveryCodes(ctx, w.env.Person("cdrev@example.org"), testPW))
	_ = codes
	cdRev, cdRevM := w.env.Member(w.admin, w.net, "cdrev2@example.org")
	testutil.Must(0, w.env.Svc.AssignRole(ctx, w.admin, w.net.ID, cdRevM.ID, domain.RoleReviewer))
	cdCodes := testutil.Must(w.env.Svc.GenerateRecoveryCodes(ctx, cdRev, testPW))
	if err := w.env.Svc.RecoverPassword(ctx, "cdrev2@example.org", cdCodes[0], testPW); err != nil {
		t.Fatal(err)
	}
	cdBrowser := w.browser(t)
	cdBrowser.login("cdrev2@example.org")
	cdQ := cdBrowser.get(b + "/admin/challenges")
	cdRefused := cdBrowser.post(b+"/admin/challenges/"+bobChID+"/decide", cdQ, url.Values{
		"outcome": {"rejected"}, "rationale": {"During cooldown"},
	})
	if cdRefused.Status != http.StatusForbidden {
		t.Fatalf("cooldown decide = %d, want 403", cdRefused.Status)
	}
	checkPage(t, "cooldown decide 403", cdRefused)
	cdBrowser.mustContain(cdRefused, `id="error-summary"`, "72 hours")

	// After 73 hours the cooldown ends and cdRev can decide cleanly.
	w.env.Clock.Advance(73 * time.Hour)
	cdBrowser = w.browser(t)
	cdBrowser.login("cdrev2@example.org")
	cdQ = cdBrowser.get(b + "/admin/challenges")
	cdOK := cdBrowser.post(b+"/admin/challenges/"+bobChID+"/decide", cdQ, url.Values{
		"outcome": {"rejected"}, "rationale": {"Suspension followed documented notice."},
	})
	if cdOK.Status != http.StatusOK {
		t.Fatalf("post-cooldown decide = %d", cdOK.Status)
	}
	cdBrowser.mustContain(cdOK, "Challenge rejected", "Suspension followed documented notice.")
}
