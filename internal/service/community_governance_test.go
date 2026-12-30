package service_test

import (
	"strings"
	"testing"
	"time"

	"github.com/djshellshoxxx/circula/internal/domain"
	"github.com/djshellshoxxx/circula/internal/service"
	tu "github.com/djshellshoxxx/circula/internal/testutil"
)

func hasAuditAction(evs []*domain.AuditEvent, action string) bool {
	for _, e := range evs {
		if e.Action == action {
			return true
		}
	}
	return false
}

// TestPolicyObjectionLifecycle covers GOV-006 / GOV-016 policy-change objection
// rights during the notice period: notice-window validation, admin visibility
// and notification, privacy-preserving member summary, admin response,
// member withdrawal, non-blocking activation, and lasting-admin enforcement.
func TestPolicyObjectionLifecycle(t *testing.T) {
	w := newWorld(t, func(p *domain.Policy) { p.DefaultCreditLimit = 5000 })
	c, cM := w.Member2(w.admin, "carol@example.org")
	_ = cM

	// Refused when no pending scheduled policy exists.
	_, err := w.Svc.SubmitPolicyObjection(w.Ctx, w.a, w.net.ID, service.PolicyObjectionInput{
		PolicyVersion: 1,
		Reason:        "no pending change",
	})
	wantCode(t, err, domain.ErrInvalidState)

	// Schedule an adverse policy change with the default 14-day notice period.
	tu.Must(w.setPolicy(func(p *domain.Policy) { p.DefaultCreditLimit = 1000 }, nil, ""))
	log := tu.Must(w.Svc.PolicyLog(w.Ctx, w.a, w.net.ID))
	var pendingVer int
	for _, e := range log {
		if e.Pending {
			pendingVer = e.Version
		}
	}
	if pendingVer == 0 {
		t.Fatal("expected a pending scheduled policy version")
	}

	// Wrong policy version refused.
	_, err = w.Svc.SubmitPolicyObjection(w.Ctx, w.a, w.net.ID, service.PolicyObjectionInput{
		PolicyVersion: pendingVer + 99,
		Reason:        "wrong version",
	})
	wantCode(t, err, domain.ErrValidation)

	// Empty and overlong reasons refused.
	_, err = w.Svc.SubmitPolicyObjection(w.Ctx, w.a, w.net.ID, service.PolicyObjectionInput{
		PolicyVersion: pendingVer,
		Reason:        "   ",
	})
	wantCode(t, err, domain.ErrValidation)
	_, err = w.Svc.SubmitPolicyObjection(w.Ctx, w.a, w.net.ID, service.PolicyObjectionInput{
		PolicyVersion: pendingVer,
		Reason:        strings.Repeat("x", 501),
	})
	wantCode(t, err, domain.ErrValidation)

	// Member A submits objection (with idempotency key).
	key := w.Key()
	objA := tu.Must(w.Svc.SubmitPolicyObjection(w.Ctx, w.a, w.net.ID, service.PolicyObjectionInput{
		PolicyVersion:  pendingVer,
		Reason:         "credit reduction hurts seasonal trades",
		IdempotencyKey: key,
	}))
	if objA.Status != domain.PolicyObjectionRecorded || objA.PolicyVersion != pendingVer {
		t.Fatalf("unexpected objection: %+v", objA)
	}
	// Idempotent replay returns same objection.
	objAReplay := tu.Must(w.Svc.SubmitPolicyObjection(w.Ctx, w.a, w.net.ID, service.PolicyObjectionInput{
		PolicyVersion:  pendingVer,
		Reason:         "credit reduction hurts seasonal trades",
		IdempotencyKey: key,
	}))
	if objAReplay.ID != objA.ID {
		t.Fatalf("idempotent replay returned %s, want %s", objAReplay.ID, objA.ID)
	}

	// Duplicate active objection refused with conflict.
	_, err = w.Svc.SubmitPolicyObjection(w.Ctx, w.a, w.net.ID, service.PolicyObjectionInput{
		PolicyVersion: pendingVer,
		Reason:        "second try",
	})
	wantCode(t, err, domain.ErrConflict)

	// Admin receives notification and sees full objection record.
	if !hasKind(w.inbox(w.admin), service.NotifPolicyObjectionReceived) {
		t.Fatalf("admin inbox missing %s: %v", service.NotifPolicyObjectionReceived, w.inbox(w.admin))
	}
	adminView := tu.Must(w.Svc.ListPolicyObjections(w.Ctx, w.admin, w.net.ID, pendingVer))
	if len(adminView.Objections) != 1 || adminView.Objections[0].MemberID != w.aM.ID {
		t.Fatalf("admin should see full objection with MemberID, got %+v", adminView)
	}
	if !hasAuditAction(tu.Must(w.Svc.ListAudit(w.Ctx, w.admin, w.net.ID, service.AuditQuery{Limit: 100})), domain.ActPolicyObjectionRecorded) {
		t.Fatal("missing policy.objection_recorded audit event for admin")
	}

	// Member B gets privacy-preserving summary: zero member IDs, no ID for A's objection.
	bView := tu.Must(w.Svc.ListPolicyObjections(w.Ctx, w.b, w.net.ID, pendingVer))
	if len(bView.Objections) != 0 {
		t.Fatalf("ordinary member must not receive full objections: %+v", bView.Objections)
	}
	if bView.Summary.TotalCount != 1 || bView.Summary.RecordedCount != 1 || bView.Summary.WithdrawnCount != 0 {
		t.Fatalf("unexpected summary counts: %+v", bView.Summary)
	}
	if len(bView.Summary.Objections) != 1 || bView.Summary.Objections[0].Mine || bView.Summary.Objections[0].ID != "" {
		t.Fatalf("other member objection leaked Mine or ID: %+v", bView.Summary.Objections[0])
	}
	if bEvs := tu.Must(w.Svc.ListAudit(w.Ctx, w.b, w.net.ID, service.AuditQuery{Limit: 100})); hasAuditAction(bEvs, domain.ActPolicyObjectionRecorded) {
		t.Fatalf("other member must not see policy.objection_recorded audit event: %+v", bEvs)
	}

	// Member A sees Mine: true and own ID.
	aView := tu.Must(w.Svc.ListPolicyObjections(w.Ctx, w.a, w.net.ID, pendingVer))
	if len(aView.Summary.Objections) != 1 || !aView.Summary.Objections[0].Mine || aView.Summary.Objections[0].ID != objA.ID {
		t.Fatalf("owner view incorrect: %+v", aView.Summary.Objections)
	}

	// Non-admin cannot respond; break-glass admin cannot respond.
	_, err = w.Svc.RespondPolicyObjection(w.Ctx, w.b, w.net.ID, objA.ID, "member reply")
	wantCode(t, err, domain.ErrForbidden)
	bg := w.openBG(time.Hour)
	tu.Must(w.Svc.GrantBreakGlassAdmin(w.Ctx, domain.SystemActor("bg-test"), service.GrantBreakGlassInput{
		Network: w.net.Slug, SessionID: bg.ID, Login: "carol@example.org", Reason: "break-glass policy test",
	}))
	_, err = w.Svc.RespondPolicyObjection(w.Ctx, c, w.net.ID, objA.ID, "bg admin reply")
	wantCode(t, err, domain.ErrForbidden)

	// Lasting admin responds; objector is notified and sees response.
	responded := tu.Must(w.Svc.RespondPolicyObjection(w.Ctx, w.admin, w.net.ID, objA.ID, "We will monitor impact closely."))
	if responded.AdminResponse != "We will monitor impact closely." || responded.RespondedAt == nil {
		t.Fatalf("unexpected responded objection: %+v", responded)
	}
	if !hasKind(w.inbox(w.a), service.NotifPolicyObjectionResponded) {
		t.Fatalf("objector missing %s notice", service.NotifPolicyObjectionResponded)
	}
	bView = tu.Must(w.Svc.ListPolicyObjections(w.Ctx, w.b, w.net.ID, pendingVer))
	if bView.Summary.Objections[0].AdminResponse != "We will monitor impact closely." {
		t.Fatalf("summary did not expose admin response: %+v", bView.Summary.Objections[0])
	}

	// Member B submits and withdraws own objection; non-owner withdrawal refused.
	objB := tu.Must(w.Svc.SubmitPolicyObjection(w.Ctx, w.b, w.net.ID, service.PolicyObjectionInput{
		PolicyVersion: pendingVer,
		Reason:        "temporary objection",
	}))
	_, err = w.Svc.WithdrawPolicyObjection(w.Ctx, w.a, w.net.ID, objB.ID)
	wantCode(t, err, domain.ErrForbidden)
	withdrawn := tu.Must(w.Svc.WithdrawPolicyObjection(w.Ctx, w.b, w.net.ID, objB.ID))
	if withdrawn.Status != domain.PolicyObjectionWithdrawn || withdrawn.WithdrawnAt == nil {
		t.Fatalf("unexpected withdrawn objection: %+v", withdrawn)
	}
	// Member A sees withdrawn count incremented without B's retracted text.
	aView = tu.Must(w.Svc.ListPolicyObjections(w.Ctx, w.a, w.net.ID, pendingVer))
	if aView.Summary.RecordedCount != 1 || aView.Summary.WithdrawnCount != 1 || len(aView.Summary.Objections) != 1 {
		t.Fatalf("summary after withdrawal unexpected: %+v", aView.Summary)
	}
	// Member B can submit a fresh active objection after withdrawing.
	objB2 := tu.Must(w.Svc.SubmitPolicyObjection(w.Ctx, w.b, w.net.ID, service.PolicyObjectionInput{
		PolicyVersion: pendingVer,
		Reason:        "revised concern",
	}))

	// Advance clock past effective_at (14 days): policy activates (never blocked by objections).
	w.Clock.Advance(14 * 24 * time.Hour)
	netNow := tu.Must(w.Svc.GetNetwork(w.Ctx, w.a, w.net.ID))
	if netNow.Policy.DefaultCreditLimit != 1000 {
		t.Fatalf("policy did not activate despite GOV-016 rule: got limit %d", netNow.Policy.DefaultCreditLimit)
	}
	// New objection and withdrawal are both refused once no longer pending.
	_, err = w.Svc.SubmitPolicyObjection(w.Ctx, c, w.net.ID, service.PolicyObjectionInput{
		PolicyVersion: pendingVer,
		Reason:        "too late",
	})
	wantCode(t, err, domain.ErrInvalidState)
	_, err = w.Svc.WithdrawPolicyObjection(w.Ctx, w.b, w.net.ID, objB2.ID)
	wantCode(t, err, domain.ErrInvalidState)
}

// TestGovernanceProposalLifecycle covers submission, independent review guards
// (author, unattested conflict, 72h credential cooldown, resetter independence,
// self-recusal), 48-hour objection period boundary (47h59m vs 48h00m),
// privacy-preserving objections, finalization, policy-version adoption link,
// withdrawal, and scheduled expiry.
func TestGovernanceProposalLifecycle(t *testing.T) {
	w := newWorld(t, nil)
	rev, revM := w.reviewerAs("rev@example.org")
	rev2, rev2M := w.reviewerAs("rev2@example.org")
	c, cM := w.Member2(w.admin, "carol@example.org")
	_ = cM

	// Validation bounds on submit.
	_, err := w.Svc.CreateGovernanceProposal(w.Ctx, w.a, w.net.ID, service.GovernanceProposalInput{
		Category:  "bad",
		Title:     "Valid",
		Body:      "Body",
		Rationale: "Why",
	})
	wantCode(t, err, domain.ErrValidation)
	_, err = w.Svc.CreateGovernanceProposal(w.Ctx, w.a, w.net.ID, service.GovernanceProposalInput{
		Category:  domain.ProposalPolicyChange,
		Title:     strings.Repeat("t", 121),
		Body:      "Body",
		Rationale: "Why",
	})
	wantCode(t, err, domain.ErrValidation)

	// Author A submits a proposal.
	prop := tu.Must(w.Svc.CreateGovernanceProposal(w.Ctx, w.a, w.net.ID, service.GovernanceProposalInput{
		Category:  domain.ProposalPolicyChange,
		Title:     "Raise default dispute window",
		Body:      "Consider extending the dispute window from 30 to 45 days.",
		Rationale: "Longer seasonal deliveries need extra time.",
	}))
	if prop.Status != domain.ProposalSubmitted || !prop.ExpiresAt.Equal(w.Clock.Now().Add(domain.GovernanceProposalTTL)) {
		t.Fatalf("unexpected new proposal: %+v", prop)
	}

	// Cannot open objection period before any independent review.
	_, err = w.Svc.OpenProposalObjectionPeriod(w.Ctx, rev, w.net.ID, prop.ID)
	wantCode(t, err, domain.ErrInvalidState)

	// Author who is also made reviewer cannot review own proposal.
	tu.Must(0, w.Svc.AssignRole(w.Ctx, w.admin, w.net.ID, w.aM.ID, domain.RoleReviewer))
	_, err = w.Svc.ReviewGovernanceProposal(w.Ctx, w.a, w.net.ID, prop.ID, service.GovernanceProposalReviewInput{
		Recommendation:   domain.RecommendSupport,
		Rationale:        "self review",
		ConflictAttested: true,
	})
	wantCode(t, err, domain.ErrForbidden)

	// Unattested conflict of interest refused.
	_, err = w.Svc.ReviewGovernanceProposal(w.Ctx, rev, w.net.ID, prop.ID, service.GovernanceProposalReviewInput{
		Recommendation:   domain.RecommendSupport,
		Rationale:        "looks good",
		ConflictAttested: false,
	})
	wantCode(t, err, domain.ErrValidation)

	// AUD4-F02: reviewer within 72h credential recovery cooldown refused.
	if _, err := w.Store.DB().Exec(`INSERT OR REPLACE INTO person_credential_recovery(person_id, recovered_at) VALUES (?, ?)`,
		revM.PersonID, w.Clock.Now().UnixMilli()); err != nil {
		t.Fatal(err)
	}
	_, err = w.Svc.ReviewGovernanceProposal(w.Ctx, rev, w.net.ID, prop.ID, service.GovernanceProposalReviewInput{
		Recommendation:   domain.RecommendSupport,
		Rationale:        "in cooldown",
		ConflictAttested: true,
	})
	wantCode(t, err, domain.ErrForbidden)
	// Advance past 72h cooldown.
	w.Clock.Advance(service.CredentialRecoveryCooldown)

	// AUD4-F02 second layer: reviewer whose credential was reset by author refused permanently.
	if _, err := w.Store.DB().Exec(`INSERT INTO credential_reset_log(person_id, performed_by, kind, reset_at) VALUES (?, ?, 'admin', ?)`,
		rev2M.PersonID, w.aM.PersonID, w.Clock.Now().UnixMilli()); err != nil {
		t.Fatal(err)
	}
	_, err = w.Svc.ReviewGovernanceProposal(w.Ctx, rev2, w.net.ID, prop.ID, service.GovernanceProposalReviewInput{
		Recommendation:   domain.RecommendSupport,
		Rationale:        "reset by author",
		ConflictAttested: true,
	})
	wantCode(t, err, domain.ErrForbidden)

	// Independent reviewer reviews with attestation -> under_review.
	review := tu.Must(w.Svc.ReviewGovernanceProposal(w.Ctx, rev, w.net.ID, prop.ID, service.GovernanceProposalReviewInput{
		Recommendation:   domain.RecommendSupport,
		Rationale:        "Reasonable operational trade-off.",
		ConflictAttested: true,
	}))
	if !review.ConflictAttested || review.Recommendation != domain.RecommendSupport {
		t.Fatalf("unexpected review: %+v", review)
	}

	// Open 48-hour objection period -> notifies active members.
	opened := tu.Must(w.Svc.OpenProposalObjectionPeriod(w.Ctx, rev, w.net.ID, prop.ID))
	if opened.Status != domain.ProposalObjectionPeriod || !opened.ObjectionEndsAt.Equal(w.Clock.Now().Add(48*time.Hour)) {
		t.Fatalf("unexpected opened proposal: %+v", opened)
	}
	if !hasKind(w.inbox(w.b), service.NotifProposalObjectionPeriod) || !hasKind(w.inbox(c), service.NotifProposalObjectionPeriod) {
		t.Fatal("active members were not notified of 48h objection period")
	}

	// Author cannot object to own proposal.
	_, err = w.Svc.ObjectGovernanceProposal(w.Ctx, w.a, w.net.ID, prop.ID, "self object")
	wantCode(t, err, domain.ErrForbidden)

	// Member B objects during 48h window.
	tu.Must(w.Svc.ObjectGovernanceProposal(w.Ctx, w.b, w.net.ID, prop.ID, "Wait until Q2 review."))
	_, err = w.Svc.ObjectGovernanceProposal(w.Ctx, w.b, w.net.ID, prop.ID, "duplicate objection")
	wantCode(t, err, domain.ErrConflict)

	// Privacy-preserving view for Member C hides B's member ID and A's author ID.
	cView := tu.Must(w.Svc.GetGovernanceProposal(w.Ctx, c, w.net.ID, prop.ID))
	if cView.Proposal.AuthorMemberID != "" {
		t.Fatalf("ordinary member saw AuthorMemberID: %q", cView.Proposal.AuthorMemberID)
	}
	if cView.ObjectionCount != 1 || cView.Objections[0].MemberID != "" || cView.Objections[0].Mine {
		t.Fatalf("proposal objection leaked identity to ordinary member: %+v", cView.Objections)
	}
	// Admin sees full attribution.
	admView := tu.Must(w.Svc.GetGovernanceProposal(w.Ctx, w.admin, w.net.ID, prop.ID))
	if admView.Proposal.AuthorMemberID != w.aM.ID || admView.Objections[0].MemberID != w.bM.ID {
		t.Fatalf("admin should see full attribution: %+v", admView)
	}

	// At 47h59m: finalizing is REFUSED.
	w.Clock.Advance(48*time.Hour - time.Minute)
	_, err = w.Svc.FinalizeGovernanceProposal(w.Ctx, w.admin, w.net.ID, prop.ID, domain.ProposalApprovedForAdoption, "early finalize")
	wantCode(t, err, domain.ErrInvalidState)

	// At 48h00m: new objection is REFUSED, finalizing is ALLOWED.
	w.Clock.Advance(time.Minute)
	_, err = w.Svc.ObjectGovernanceProposal(w.Ctx, c, w.net.ID, prop.ID, "late objection")
	wantCode(t, err, domain.ErrInvalidState)

	fin := tu.Must(w.Svc.FinalizeGovernanceProposal(w.Ctx, w.admin, w.net.ID, prop.ID, domain.ProposalApprovedForAdoption, "Noted 1 objection; proceeding to formal policy update."))
	if fin.Status != domain.ProposalApprovedForAdoption {
		t.Fatalf("unexpected finalized status: %s", fin.Status)
	}
	// Finalizing must NOT mutate the network policy directly.
	if netNow := tu.Must(w.Svc.GetNetwork(w.Ctx, w.admin, w.net.ID)); netNow.Policy.DisputeWindowDays != 30 {
		t.Fatalf("finalizing proposal mutated policy directly: dispute_window_days=%d", netNow.Policy.DisputeWindowDays)
	}

	// Linking adoption to non-existent policy version refused.
	missingVer := 999
	_, err = w.Svc.MarkProposalAdopted(w.Ctx, w.admin, w.net.ID, prop.ID, &missingVer, "bad link")
	wantCode(t, err, domain.ErrValidation)

	// Admin adopts an actual policy change, then links proposal to that version.
	tu.Must(w.setPolicy(func(p *domain.Policy) { p.DisputeWindowDays = 45 }, nil, ""))
	newVer := tu.Must(w.Svc.GetNetwork(w.Ctx, w.admin, w.net.ID)).PolicyVersion
	adopted := tu.Must(w.Svc.MarkProposalAdopted(w.Ctx, w.admin, w.net.ID, prop.ID, &newVer, "Adopted via audited policy update"))
	if adopted.Status != domain.ProposalAdopted || adopted.AdoptedPolicyVersion == nil || *adopted.AdoptedPolicyVersion != newVer {
		t.Fatalf("unexpected adopted proposal: %+v", adopted)
	}

	// Withdrawal flow (author only).
	propW := tu.Must(w.Svc.CreateGovernanceProposal(w.Ctx, w.a, w.net.ID, service.GovernanceProposalInput{
		Category:  domain.ProposalCommunityRule,
		Title:     "Withdrawable rule",
		Body:      "Draft rule body.",
		Rationale: "Testing withdrawal.",
	}))
	_, err = w.Svc.WithdrawGovernanceProposal(w.Ctx, w.b, w.net.ID, propW.ID)
	wantCode(t, err, domain.ErrForbidden)
	wProp := tu.Must(w.Svc.WithdrawGovernanceProposal(w.Ctx, w.a, w.net.ID, propW.ID))
	if wProp.Status != domain.ProposalWithdrawn || wProp.ClosedAt == nil {
		t.Fatalf("unexpected withdrawn proposal: %+v", wProp)
	}

	// Expiry job closes open proposals after 14 days (System actor only, idempotent).
	propExp := tu.Must(w.Svc.CreateGovernanceProposal(w.Ctx, w.a, w.net.ID, service.GovernanceProposalInput{
		Category:  domain.ProposalOperationalChange,
		Title:     "Stale operational proposal",
		Body:      "Left unreviewed past TTL.",
		Rationale: "Testing expiry.",
	}))
	_, err = w.Svc.ExpireGovernanceProposals(w.Ctx, w.admin)
	wantCode(t, err, domain.ErrForbidden)
	w.Clock.Advance(domain.GovernanceProposalTTL - time.Minute)
	if n := tu.Must(w.Svc.ExpireGovernanceProposals(w.Ctx, domain.SystemActor("job-gov"))); n != 0 {
		t.Fatalf("expired proposal before TTL: %d", n)
	}
	w.Clock.Advance(time.Minute)
	if n := tu.Must(w.Svc.ExpireGovernanceProposals(w.Ctx, domain.SystemActor("job-gov"))); n != 1 {
		t.Fatalf("expired %d proposals, want 1", n)
	}
	if n := tu.Must(w.Svc.ExpireGovernanceProposals(w.Ctx, domain.SystemActor("job-gov"))); n != 0 {
		t.Fatalf("second expiry run expired %d, want 0", n)
	}
	expView := tu.Must(w.Svc.GetGovernanceProposal(w.Ctx, w.admin, w.net.ID, propExp.ID))
	if expView.Proposal.Status != domain.ProposalExpired || expView.Proposal.ClosedAt == nil {
		t.Fatalf("expected expired status, got %+v", expView.Proposal)
	}
}

// TestReviewerNominationLifecycle covers voluntary decline, voluntary accept ->
// 48h objection window, objection blocking confirmation, privacy projection,
// AUD4-F02 nominee cooldown, bgAdmin/tempAdmin confirmation refusal, and
// successful RoleReviewer grant after 48h.
func TestReviewerNominationLifecycle(t *testing.T) {
	w := newWorld(t, nil)
	c, cM := w.Member2(w.admin, "carol@example.org")
	d, dM := w.Member2(w.admin, "dave@example.org")
	e, eM := w.Member2(w.admin, "eve@example.org")
	_ = eM

	// Self-nomination refused.
	_, err := w.Svc.NominateReviewer(w.Ctx, w.a, w.net.ID, w.aM.ID, "pick me")
	wantCode(t, err, domain.ErrForbidden)

	// Path 1: Nominee voluntarily declines -> stops nomination.
	nom1 := tu.Must(w.Svc.NominateReviewer(w.Ctx, w.a, w.net.ID, w.bM.ID, "fair and steady"))
	declined := tu.Must(w.Svc.RespondReviewerNomination(w.Ctx, w.b, w.net.ID, nom1.ID, false))
	if declined.Status != domain.NominationDeclined {
		t.Fatalf("expected declined, got %s", declined.Status)
	}
	_, err = w.Svc.ConfirmReviewerNomination(w.Ctx, w.admin, w.net.ID, nom1.ID)
	wantCode(t, err, domain.ErrInvalidState)

	// Path 2: Nominee accepts -> 48h objection period -> objection stops confirmation.
	nom2 := tu.Must(w.Svc.NominateReviewer(w.Ctx, w.a, w.net.ID, cM.ID, "knows our trade rules"))
	accepted2 := tu.Must(w.Svc.RespondReviewerNomination(w.Ctx, c, w.net.ID, nom2.ID, true))
	if accepted2.Status != domain.NominationObjectionPeriod || !accepted2.ObjectionEndsAt.Equal(w.Clock.Now().Add(48*time.Hour)) {
		t.Fatalf("unexpected accepted nomination: %+v", accepted2)
	}
	if !hasKind(w.inbox(d), service.NotifReviewerNominationOpen) {
		t.Fatal("active members not notified of reviewer nomination objection period")
	}
	// Nominee and nominator cannot object.
	_, err = w.Svc.ObjectReviewerNomination(w.Ctx, c, w.net.ID, nom2.ID, "self object")
	wantCode(t, err, domain.ErrForbidden)
	_, err = w.Svc.ObjectReviewerNomination(w.Ctx, w.a, w.net.ID, nom2.ID, "nominator object")
	wantCode(t, err, domain.ErrForbidden)

	// Member D objects at 47h59m.
	w.Clock.Advance(48*time.Hour - time.Minute)
	tu.Must(w.Svc.ObjectReviewerNomination(w.Ctx, d, w.net.ID, nom2.ID, "recent conflict"))
	// Privacy check: Member E sees count and reason, NOT D's MemberID.
	nomsE := tu.Must(w.Svc.ListReviewerNominations(w.Ctx, e, w.net.ID, service.Page{}))
	var view2 *service.ReviewerNominationView
	for _, n := range nomsE {
		if n.Nomination.ID == nom2.ID {
			view2 = n
		}
	}
	if view2 == nil || view2.Nomination.Status != domain.NominationObjected || view2.ObjectionCount != 1 {
		t.Fatalf("unexpected nomination view: %+v", view2)
	}
	if view2.Objections[0].MemberID != "" || view2.Nomination.NominatorMemberID != "" {
		t.Fatalf("member view leaked nominator or objector ID: %+v", view2)
	}
	// Even after 48h passes, objected nomination cannot be confirmed.
	w.Clock.Advance(time.Minute)
	_, err = w.Svc.ConfirmReviewerNomination(w.Ctx, w.admin, w.net.ID, nom2.ID)
	wantCode(t, err, domain.ErrInvalidState)

	// Path 3: Unobjected nomination -> 48h boundary, bgAdmin/tempAdmin/cooldown checks -> RoleReviewer granted.
	nom3 := tu.Must(w.Svc.NominateReviewer(w.Ctx, w.a, w.net.ID, dM.ID, "independent community member"))
	tu.Must(w.Svc.RespondReviewerNomination(w.Ctx, d, w.net.ID, nom3.ID, true))
	w.Clock.Advance(48*time.Hour - time.Minute)
	_, err = w.Svc.ConfirmReviewerNomination(w.Ctx, w.admin, w.net.ID, nom3.ID)
	wantCode(t, err, domain.ErrInvalidState)
	w.Clock.Advance(time.Minute)

	// bgAdmin cannot confirm.
	bg := w.openBG(time.Hour)
	tu.Must(w.Svc.GrantBreakGlassAdmin(w.Ctx, domain.SystemActor("bg-test"), service.GrantBreakGlassInput{
		Network: w.net.Slug, SessionID: bg.ID, Login: "eve@example.org", Reason: "break-glass nomination test",
	}))
	_, err = w.Svc.ConfirmReviewerNomination(w.Ctx, e, w.net.ID, nom3.ID)
	wantCode(t, err, domain.ErrForbidden)

	// Nominee in 72h credential cooldown cannot be confirmed.
	if _, err := w.Store.DB().Exec(`INSERT OR REPLACE INTO person_credential_recovery(person_id, recovered_at) VALUES (?, ?)`,
		dM.PersonID, w.Clock.Now().UnixMilli()); err != nil {
		t.Fatal(err)
	}
	_, err = w.Svc.ConfirmReviewerNomination(w.Ctx, w.admin, w.net.ID, nom3.ID)
	wantCode(t, err, domain.ErrForbidden)
	w.Clock.Advance(service.CredentialRecoveryCooldown)

	// Lasting admin confirms -> grants RoleReviewer atomically.
	confirmed := tu.Must(w.Svc.ConfirmReviewerNomination(w.Ctx, w.admin, w.net.ID, nom3.ID))
	if confirmed.Status != domain.NominationConfirmed || confirmed.RoleAssignmentID == "" || confirmed.ConfirmedBy != w.adminM.ID {
		t.Fatalf("unexpected confirmed nomination: %+v", confirmed)
	}
	dMember := tu.Must(w.Svc.AdminGetMember(w.Ctx, w.admin, w.net.ID, dM.ID))
	if !dMember.HasRole(domain.RoleReviewer) {
		t.Fatalf("confirmed nominee does not hold RoleReviewer: %+v", dMember.Roles)
	}
	if !hasKind(w.inbox(d), service.NotifReviewerNominationConfirm) {
		t.Fatal("confirmed nominee did not receive confirmation notice")
	}

	// Verify GOV-021 temporary 14-day recovery admin cannot confirm reviewer nominations.
	w2 := newWorld(t, nil)
	f, fM := w2.Member2(w2.admin, "frank@example.org")
	nomT := tu.Must(w2.Svc.NominateReviewer(w2.Ctx, w2.b, w2.net.ID, fM.ID, "temporary admin test"))
	tu.Must(w2.Svc.RespondReviewerNomination(w2.Ctx, f, w2.net.ID, nomT.ID, true))
	w2.appointed(t) // w2.a is now a 14-day temporary recovery admin (also advances 48h past objection window!)
	_, err = w2.Svc.ConfirmReviewerNomination(w2.Ctx, w2.a, w2.net.ID, nomT.ID)
	wantCode(t, err, domain.ErrForbidden)
}

// TestReviewerRecusalEnforcement verifies immutable conflict-of-interest
// self-recusal permanently blocks ResolveDispute, RetryDisputePosting,
// DecideReReview, DecideChallenge, and ReviewGovernanceProposal.
func TestReviewerRecusalEnforcement(t *testing.T) {
	w := newWorld(t, func(p *domain.Policy) {
		p.DefaultCreditLimit = 2500
		p.ResponsePeriodDays = 0
	})
	rev, revM := w.reviewerAs("rev@example.org")
	rev2, _ := w.reviewerAs("rev2@example.org")
	c, cM := w.Member2(w.admin, "carol@example.org")

	// Non-decider cannot recuse.
	tx := w.Trade(w.net.ID, w.a, w.b, w.aM, w.bM, 1000)
	d := tu.Must(w.open(w.a, tx.ID))
	_, err := w.Svc.RecordReviewerRecusal(w.Ctx, c, w.net.ID, domain.RecusalTargetDispute, d.ID, "member")
	wantCode(t, err, domain.ErrForbidden)

	// 1. Recusal blocks ResolveDispute.
	rec := tu.Must(w.Svc.RecordReviewerRecusal(w.Ctx, rev, w.net.ID, domain.RecusalTargetDispute, d.ID, "personal relationship"))
	_, err = w.Svc.RecordReviewerRecusal(w.Ctx, rev, w.net.ID, domain.RecusalTargetDispute, d.ID, "duplicate")
	wantCode(t, err, domain.ErrConflict)
	_, err = w.resolve(rev, d.ID, domain.OutcomeDismissed, 0, "trying anyway")
	wantCode(t, err, domain.ErrForbidden)

	// DB trigger blocks UPDATE and DELETE on reviewer_recusals.
	if _, err := w.Store.DB().Exec(`UPDATE reviewer_recusals SET reason = 'tampered' WHERE id = ?`, rec.ID); err == nil {
		t.Fatal("UPDATE on reviewer_recusals should be blocked by trigger")
	}
	if _, err := w.Store.DB().Exec(`DELETE FROM reviewer_recusals WHERE id = ?`, rec.ID); err == nil {
		t.Fatal("DELETE on reviewer_recusals should be blocked by trigger")
	}

	// 2. Non-recused reviewer resolves; recusal on same dispute still blocks DecideReReview.
	tu.Must(w.resolve(rev2, d.ID, domain.OutcomeDismissed, 0, "resolved by independent reviewer"))
	tu.Must(0, w.rereview(w.a, d.ID, "please re-review"))
	err = w.decideRR(rev, d.ID, service.ReReviewConfirmed, 0)
	wantCode(t, err, domain.ErrForbidden)

	// 3. Recusal blocks RetryDisputePosting on a posting_pending dispute.
	tx2 := w.Trade(w.net.ID, w.a, w.b, w.aM, w.bM, 1500) // A=-2500, B=+2500
	w.Trade(w.net.ID, w.b, c, w.bM, cM, 5000)            // B sits at -2500, so reversal is blocked by LED-5
	d2 := tu.Must(w.open(w.a, tx2.ID))
	blocked := tu.Must(w.resolve(rev2, d2.ID, domain.OutcomeUpheld, 0, "upheld pending limit"))
	if blocked.Status != domain.DisputePostingPending {
		t.Fatalf("expected posting_pending, got %s", blocked.Status)
	}
	tu.Must(w.Svc.RecordReviewerRecusal(w.Ctx, rev, w.net.ID, domain.RecusalTargetDispute, d2.ID, "conflict on retry"))
	_, err = w.Svc.RetryDisputePosting(w.Ctx, rev, w.net.ID, d2.ID)
	wantCode(t, err, domain.ErrForbidden)

	// 4. Recusal blocks DecideChallenge.
	newLim := int64(500)
	tu.Must(0, w.Svc.SetCreditLimit(w.Ctx, w.admin, w.net.ID, service.SetLimitInput{
		MemberID: w.aM.ID, Limit: &newLim, Reason: "risk reduction",
	}))
	ch := tu.Must(w.Svc.OpenChallenge(w.Ctx, w.a, w.net.ID, service.ChallengeInput{
		Kind: service.ChallengeCreditLimit, Reason: "unfair reduction",
	}))
	tu.Must(w.Svc.RecordReviewerRecusal(w.Ctx, rev, w.net.ID, domain.RecusalTargetChallenge, ch.ID, "conflict"))
	_, err = w.Svc.DecideChallenge(w.Ctx, rev, w.net.ID, service.ChallengeDecision{
		ID: ch.ID, Outcome: service.ChallengeRejected, Rationale: "trying after recusal",
	})
	wantCode(t, err, domain.ErrForbidden)

	// 5. Recusal blocks ReviewGovernanceProposal.
	prop := tu.Must(w.Svc.CreateGovernanceProposal(w.Ctx, w.a, w.net.ID, service.GovernanceProposalInput{
		Category: domain.ProposalCommunityRule, Title: "Rule X", Body: "Details.", Rationale: "Why.",
	}))
	tu.Must(w.Svc.RecordReviewerRecusal(w.Ctx, rev, w.net.ID, domain.RecusalTargetProposal, prop.ID, "conflict"))
	_, err = w.Svc.ReviewGovernanceProposal(w.Ctx, rev, w.net.ID, prop.ID, service.GovernanceProposalReviewInput{
		Recommendation: domain.RecommendSupport, Rationale: "trying after recusal", ConflictAttested: true,
	})
	wantCode(t, err, domain.ErrForbidden)

	// ListReviewerRecusals: admin sees all; reviewer sees only own.
	tu.Must(w.Svc.RecordReviewerRecusal(w.Ctx, rev2, w.net.ID, domain.RecusalTargetProposal, prop.ID, "rev2 conflict"))
	admRecs := tu.Must(w.Svc.ListReviewerRecusals(w.Ctx, w.admin, w.net.ID, "", ""))
	if len(admRecs) != 5 {
		t.Fatalf("admin saw %d recusals, want 5", len(admRecs))
	}
	revRecs := tu.Must(w.Svc.ListReviewerRecusals(w.Ctx, rev, w.net.ID, "", ""))
	if len(revRecs) != 4 {
		t.Fatalf("rev saw %d recusals, want 4", len(revRecs))
	}
	for _, r := range revRecs {
		if r.MemberID != revM.ID {
			t.Fatalf("reviewer saw another reviewer's recusal: %+v", r)
		}
	}
}

// TestGovernanceHistoryPrivacy verifies unified chronological history exposes
// decisions and aggregate counts to ordinary members without leaking other
// members' IDs or private reasons, while admins receive full attribution.
func TestGovernanceHistoryPrivacy(t *testing.T) {
	w := newWorld(t, func(p *domain.Policy) { p.DefaultCreditLimit = 5000 })
	c, cM := w.Member2(w.admin, "carol@example.org")
	d, dM := w.Member2(w.admin, "dave@example.org")

	tu.Must(w.setPolicy(func(p *domain.Policy) { p.DefaultCreditLimit = 1000 }, nil, ""))
	log := tu.Must(w.Svc.PolicyLog(w.Ctx, w.a, w.net.ID))
	var pendingVer int
	for _, e := range log {
		if e.Pending {
			pendingVer = e.Version
		}
	}
	tu.Must(w.Svc.SubmitPolicyObjection(w.Ctx, w.a, w.net.ID, service.PolicyObjectionInput{
		PolicyVersion: pendingVer, Reason: "private objection reason",
	}))
	tu.Must(w.Svc.CreateGovernanceProposal(w.Ctx, w.a, w.net.ID, service.GovernanceProposalInput{
		Category: domain.ProposalOperationalChange, Title: "Community meetup", Body: "Quarterly review.", Rationale: "Transparency.",
	}))
	tu.Must(w.Svc.NominateReviewer(w.Ctx, w.a, w.net.ID, dM.ID, "good mediator"))
	lim := int64(500)
	tu.Must(0, w.Svc.SetCreditLimit(w.Ctx, w.admin, w.net.ID, service.SetLimitInput{
		MemberID: w.bM.ID, Limit: &lim, Reason: "reduce b",
	}))
	tu.Must(w.Svc.OpenChallenge(w.Ctx, w.b, w.net.ID, service.ChallengeInput{
		Kind: service.ChallengeCreditLimit, Reason: "private challenge text",
	}))

	memberHist := tu.Must(w.Svc.ListGovernanceHistory(w.Ctx, c, w.net.ID, 50))
	if len(memberHist) < 5 {
		t.Fatalf("expected at least 5 history entries, got %d", len(memberHist))
	}
	kinds := map[string]bool{}
	for _, h := range memberHist {
		kinds[h.Kind] = true
		if h.ActorID != "" {
			t.Fatalf("ordinary member saw ActorID %q on %+v", h.ActorID, h)
		}
		for _, secret := range []string{w.aM.ID, w.bM.ID, w.adminM.ID, dM.ID, "private objection reason", "private challenge text"} {
			if strings.Contains(h.Summary, secret) || strings.Contains(h.RefID, secret) {
				t.Fatalf("ordinary member history leaked %q in %+v", secret, h)
			}
		}
	}
	for _, want := range []string{"policy_version", "policy_objection", "proposal", "reviewer_nomination", "challenge"} {
		if !kinds[want] {
			t.Fatalf("missing history kind %q in member view", want)
		}
	}

	adminHist := tu.Must(w.Svc.ListGovernanceHistory(w.Ctx, w.admin, w.net.ID, 50))
	sawAttr := false
	for _, h := range adminHist {
		if h.Kind == "policy_objection" && h.ActorID == w.aM.ID {
			sawAttr = true
		}
	}
	if !sawAttr {
		t.Fatal("admin governance history missing full ActorID attribution on policy_objection")
	}
	_ = cM
	_ = d
}

// TestGOV021ListActiveRecoveryTerms verifies the read-only listing of running
// 14-day temporary administrator terms and immediate removal at the exact 14d
// clock boundary even before the expiry job runs.
func TestGOV021ListActiveRecoveryTerms(t *testing.T) {
	w := newWorld(t, nil)
	w.appointed(t)

	terms := tu.Must(w.Svc.ListActiveRecoveryTerms(w.Ctx, w.b, w.net.ID))
	if len(terms) != 1 {
		t.Fatalf("active terms = %d, want 1", len(terms))
	}
	got := terms[0]
	if got.MemberID != w.aM.ID || got.RequestID == "" {
		t.Fatalf("unexpected term entry: %+v", got)
	}
	if !got.TermEndsAt.Equal(got.AppliedAt.Add(domain.AdminRecoveryTermLength)) {
		t.Fatalf("term length wrong: applied=%v ends=%v", got.AppliedAt, got.TermEndsAt)
	}
	if got.RemainingDuration != domain.AdminRecoveryTermLength {
		t.Fatalf("remaining duration = %v, want %v", got.RemainingDuration, domain.AdminRecoveryTermLength)
	}

	// Just before 14 days: still active with 1 minute remaining.
	w.Clock.Advance(domain.AdminRecoveryTermLength - time.Minute)
	terms = tu.Must(w.Svc.ListActiveRecoveryTerms(w.Ctx, w.b, w.net.ID))
	if len(terms) != 1 || terms[0].RemainingDuration != time.Minute {
		t.Fatalf("at 13d23h59m active terms = %+v", terms)
	}

	// Exact 14-day clock boundary: immediately dropped even before ExpireAdminRecoveryTerms.
	w.Clock.Advance(time.Minute)
	terms = tu.Must(w.Svc.ListActiveRecoveryTerms(w.Ctx, w.b, w.net.ID))
	if len(terms) != 0 {
		t.Fatalf("at exact 14d boundary expected 0 active terms, got %+v", terms)
	}
}
