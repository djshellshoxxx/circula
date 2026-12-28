package web

import (
	"net/url"
	"strings"
	"testing"

	"github.com/djshellshoxxx/circula/internal/domain"
	"github.com/djshellshoxxx/circula/internal/service"
	"github.com/djshellshoxxx/circula/internal/testutil"
)

// Web adjustments must list and accept suspended members (matching the service's
// validateAdjustTarget) while continuing to refuse departed, pending and self,
// and without relaxing activeOther for trades or member profiles.
func TestAdminAdjustSuspendedMemberAndRejectsIneligible(t *testing.T) {
	w := newWorld(t)
	b := w.base()

	// Suspend Bob.
	testutil.Must(0, w.env.Svc.SuspendMember(w.env.Ctx, w.admin, w.net.ID, w.bobM.ID, "under review"))

	// Add and depart Carol.
	_, carolM := w.env.Member(w.admin, w.net, "carol@example.org")
	testutil.Must(w.env.Svc.DepartMember(w.env.Ctx, w.admin, w.net.ID, service.DepartInput{
		MemberID: carolM.ID, ReasonCode: domain.RemovalRuleBreach, Reason: "departed fixture",
	}))

	// Switch to approval mode so Dave joins as a pending member.
	pol := w.net.Policy
	pol.JoinMode = domain.JoinApproval
	zero := 0
	testutil.Must(w.env.Svc.UpdatePolicy(w.env.Ctx, w.admin, w.net.ID, service.PolicyChange{
		Policy: pol, Reason: "approval mode for pending fixture", NoticeDays: &zero, NoticeReason: "immediate fixture", IdempotencyKey: w.env.Key(),
	}))
	dave := w.env.Person("dave@example.org")
	daveM := testutil.Must(w.env.Svc.JoinNetwork(w.env.Ctx, dave, w.net.ID, "Dave"))
	if daveM.Status != domain.MemberPending {
		t.Fatalf("dave status = %s, want pending", daveM.Status)
	}

	adm := w.browser(t)
	adm.login("admin@example.org")
	form := adm.get(b + "/admin/adjust")
	adm.mustContain(form,
		`<option value="`+w.aliceM.ID+`">alice@example.org</option>`,
		`<option value="`+w.bobM.ID+`">bob@example.org (suspended)</option>`,
	)
	for _, excluded := range []string{w.adminM.ID, carolM.ID, daveM.ID} {
		if strings.Contains(form.Body, `value="`+excluded+`"`) {
			t.Errorf("/admin/adjust unexpectedly listed ineligible member %s", excluded)
		}
	}

	// Adjusting suspended Bob succeeds through review and confirm.
	rev := adm.post(b+"/admin/adjust", form, url.Values{
		"member_id": {w.bobM.ID},
		"direction": {"credit"},
		"amount":    {"12.50"},
		"reason":    {"suspended settlement"},
		"step":      {"review"},
	})
	if rev.Status != 200 || strings.Contains(rev.Body, `id="error-summary"`) {
		t.Fatalf("suspended adjust review failed: %d %s", rev.Status, snippet(rev.Body))
	}
	adm.mustContain(rev, "bob@example.org", "+12.50")

	done := adm.post(b+"/admin/adjust", rev, url.Values{
		"member_id": {w.bobM.ID},
		"direction": {"credit"},
		"amount":    {"12.50"},
		"reason":    {"suspended settlement"},
		"step":      {"confirm"},
	})
	if done.Status != 200 || done.URL != b+"/admin/adjust" {
		t.Fatalf("suspended adjust confirm failed: %d %s %s", done.Status, done.URL, snippet(done.Body))
	}
	adm.mustContain(done, "Adjustment posted for bob@example.org", "+12.50")
	if bal := testutil.Must(w.env.Svc.GetBalance(w.env.Ctx, w.bob, w.net.ID)); bal.Balance != 1250 {
		t.Fatalf("suspended bob balance = %d, want 1250", bal.Balance)
	}

	// Departed, pending, and self remain refused on POST.
	for _, tc := range []struct {
		label, id string
	}{
		{"departed", carolM.ID},
		{"pending", daveM.ID},
		{"self", w.adminM.ID},
	} {
		f := adm.get(b + "/admin/adjust")
		resp := adm.post(b+"/admin/adjust", f, url.Values{
			"member_id": {tc.id},
			"direction": {"credit"},
			"amount":    {"5.00"},
			"reason":    {"must refuse"},
			"step":      {"review"},
		})
		if resp.Status != 422 {
			t.Errorf("%s member adjust status = %d, want 422", tc.label, resp.Status)
		}
		adm.mustContain(resp, `href="#f-member_id"`)
	}

	// activeOther remains active-only: trades and profile links still refuse suspended Bob.
	alice := w.browser(t)
	alice.login("alice@example.org")
	tf := alice.get(b + "/trades/new")
	tradeResp := alice.post(b+"/trades/new", tf, url.Values{
		"counterparty_id": {w.bobM.ID},
		"direction":       {"pay"},
		"amount":          {"5.00"},
		"step":            {"review"},
	})
	if tradeResp.Status != 422 {
		t.Fatalf("trade with suspended member status = %d, want 422", tradeResp.Status)
	}
	alice.mustContain(tradeResp, `href="#f-counterparty_id"`)
	if prof := alice.get(b + "/members/" + w.bobM.ID); prof.Status != 404 {
		t.Fatalf("profile of suspended member status = %d, want 404", prof.Status)
	}
}

// Re-submitting step=confirm with the same idempotency key must flash the true
// single-applied balance returned by the service, never adding the adjustment
// amount a second time on top of the post-adjustment balance.
func TestAdminAdjustConfirmReplayFlashesSingleAppliedBalance(t *testing.T) {
	w := newWorld(t)
	b := w.base()
	adm := w.browser(t)
	adm.login("admin@example.org")

	// Credit 10.00 to Bob (0.00 -> +10.00).
	form := adm.get(b + "/admin/adjust")
	rev := adm.post(b+"/admin/adjust", form, url.Values{
		"member_id": {w.bobM.ID},
		"direction": {"credit"},
		"amount":    {"10.00"},
		"reason":    {"double click test"},
		"step":      {"review"},
	})
	idem := rev.idem()
	if idem == "" {
		t.Fatal("review page missing idempotency token")
	}
	confirmVals := func() url.Values {
		return url.Values{
			"csrf":      {rev.csrf()},
			"idem":      {idem},
			"member_id": {w.bobM.ID},
			"direction": {"credit"},
			"amount":    {"10.00"},
			"reason":    {"double click test"},
			"step":      {"confirm"},
		}
	}

	first := adm.post(b+"/admin/adjust", nil, confirmVals())
	adm.mustContain(first, "Adjustment posted for bob@example.org. Their balance is now +10.00 · In credit.")
	if strings.Contains(first.Body, "+20.00") {
		t.Fatalf("first flash showed double-applied balance: %s", snippet(first.Body))
	}

	// Second submit with the exact same idempotency key (simulated double-click/retry).
	replay := adm.post(b+"/admin/adjust", nil, confirmVals())
	adm.mustContain(replay, "Adjustment posted for bob@example.org. Their balance is now +10.00 · In credit.")
	if strings.Contains(replay.Body, "+20.00") {
		t.Fatalf("replay flash showed double-applied balance (+20.00): %s", snippet(replay.Body))
	}
	if bal := testutil.Must(w.env.Svc.GetBalance(w.env.Ctx, w.bob, w.net.ID)); bal.Balance != 1000 {
		t.Fatalf("bob balance = %d, want 1000", bal.Balance)
	}

	// Debit 4.00 from Bob (+10.00 -> +6.00) and replay.
	form2 := adm.get(b + "/admin/adjust")
	rev2 := adm.post(b+"/admin/adjust", form2, url.Values{
		"member_id": {w.bobM.ID},
		"direction": {"debit"},
		"amount":    {"4.00"},
		"reason":    {"debit replay test"},
		"step":      {"review"},
	})
	idem2 := rev2.idem()
	debitVals := func() url.Values {
		return url.Values{
			"csrf":      {rev2.csrf()},
			"idem":      {idem2},
			"member_id": {w.bobM.ID},
			"direction": {"debit"},
			"amount":    {"4.00"},
			"reason":    {"debit replay test"},
			"step":      {"confirm"},
		}
	}
	d1 := adm.post(b+"/admin/adjust", nil, debitVals())
	adm.mustContain(d1, "Adjustment posted for bob@example.org. Their balance is now +6.00 · In credit.")
	d2 := adm.post(b+"/admin/adjust", nil, debitVals())
	adm.mustContain(d2, "Adjustment posted for bob@example.org. Their balance is now +6.00 · In credit.")
	if strings.Contains(d2.Body, "+2.00") {
		t.Fatalf("debit replay flash showed double-applied balance (+2.00): %s", snippet(d2.Body))
	}
	if bal := testutil.Must(w.env.Svc.GetBalance(w.env.Ctx, w.bob, w.net.ID)); bal.Balance != 600 {
		t.Fatalf("bob balance after debit replay = %d, want 600", bal.Balance)
	}
}
