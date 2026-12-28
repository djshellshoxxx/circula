package web

import (
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/djshellshoxxx/circula/internal/domain"
	"github.com/djshellshoxxx/circula/internal/service"
	"github.com/djshellshoxxx/circula/internal/testutil"
)

// Web credit-limit form supports optional expiry interpreted in the viewer's
// display time zone (with RFC 3339 fallback), rejects malformed/past/limit-less
// expiries with field errors preserving values, and is accessible for suspended
// members so an administrator can unblock a posting_pending dispute reversal
// (DOM-021 / FR-074).
func TestAdminLimitExpiryAndSuspendedMember(t *testing.T) {
	t.Run("time-limited override in viewer display zone and RFC3339 fallback", func(t *testing.T) {
		w := newWorld(t)
		b := w.base()
		testutil.Must(0, w.env.Svc.SetTimeZone(w.env.Ctx, w.admin, "Asia/Kolkata"))
		ist := service.Location("Asia/Kolkata")

		adm := w.browser(t)
		adm.login("admin@example.org")
		form := adm.get(b + "/admin/members/" + w.aliceM.ID + "/limit")
		sec014VerifyOptionalPostFields(t, "GET limit form", form.Body)
		adm.mustContain(form,
			`for="f-expires_at">Expiry (optional)</label>`,
			`id="f-expires_at" name="expires_at" type="datetime-local"`,
			"Optional. Uses your display time zone (Asia/Kolkata). Leave empty for no expiry.",
		)

		exp := w.env.Clock.Now().Add(2 * time.Hour).Truncate(time.Minute)
		localVal := exp.In(ist).Format("2006-01-02T15:04")
		done := adm.post(b+"/admin/members/"+w.aliceM.ID+"/limit", form, url.Values{
			"amount":     {"250.00"},
			"expires_at": {localVal},
			"reason":     {"temporary seasonal limit"},
		})
		if done.Status != 200 || done.URL != b+"/admin/members" {
			t.Fatalf("limit submit: status=%d url=%s %s", done.Status, done.URL, snippet(done.Body))
		}
		adm.mustContain(done, "Set credit limit: done for alice@example.org.")

		bal := testutil.Must(w.env.Svc.GetBalance(w.env.Ctx, w.alice, w.net.ID))
		if bal.CreditLimit != 25000 {
			t.Fatalf("effective limit before expiry = %d, want 25000", bal.CreditLimit)
		}
		// One minute before the IST-converted UTC expiry, override still holds.
		w.env.Clock.Advance(exp.Sub(w.env.Clock.Now()) - time.Minute)
		if bal := testutil.Must(w.env.Svc.GetBalance(w.env.Ctx, w.alice, w.net.ID)); bal.CreditLimit != 25000 {
			t.Fatalf("effective limit 1m before expiry = %d, want 25000", bal.CreditLimit)
		}
		// Once past the UTC instant corresponding to localVal in IST, default resumes.
		w.env.Clock.Advance(2 * time.Minute)
		if bal := testutil.Must(w.env.Svc.GetBalance(w.env.Ctx, w.alice, w.net.ID)); bal.CreditLimit != w.net.Policy.DefaultCreditLimit {
			t.Fatalf("effective limit after expiry = %d, want default %d", bal.CreditLimit, w.net.Policy.DefaultCreditLimit)
		}

		// RFC 3339 fallback is accepted as well.
		form2 := adm.get(b + "/admin/members/" + w.aliceM.ID + "/limit")
		rfcExp := w.env.Clock.Now().Add(90 * time.Minute).UTC().Format(time.RFC3339)
		done2 := adm.post(b+"/admin/members/"+w.aliceM.ID+"/limit", form2, url.Values{
			"amount":     {"180.00"},
			"expires_at": {rfcExp},
			"reason":     {"rfc3339 fallback"},
		})
		if done2.Status != 200 || done2.URL != b+"/admin/members" {
			t.Fatalf("RFC3339 limit submit: status=%d url=%s %s", done2.Status, done2.URL, snippet(done2.Body))
		}
		if bal := testutil.Must(w.env.Svc.GetBalance(w.env.Ctx, w.alice, w.net.ID)); bal.CreditLimit != 18000 {
			t.Fatalf("effective limit after RFC3339 override = %d, want 18000", bal.CreditLimit)
		}
		w.env.Clock.Advance(91 * time.Minute)
		if bal := testutil.Must(w.env.Svc.GetBalance(w.env.Ctx, w.alice, w.net.ID)); bal.CreditLimit != w.net.Policy.DefaultCreditLimit {
			t.Fatalf("effective limit after RFC3339 expiry = %d, want default %d", bal.CreditLimit, w.net.Policy.DefaultCreditLimit)
		}
	})

	t.Run("rejects malformed past and empty-limit expiry preserving form values", func(t *testing.T) {
		w := newWorld(t)
		b := w.base()
		adm := w.browser(t)
		adm.login("admin@example.org")
		form := adm.get(b + "/admin/members/" + w.aliceM.ID + "/limit")

		// Malformed date/time.
		badFmt := adm.post(b+"/admin/members/"+w.aliceM.ID+"/limit", form, url.Values{
			"amount":     {"200.00"},
			"expires_at": {"not-a-timestamp"},
			"reason":     {"keep this reason"},
		})
		if badFmt.Status != 422 {
			t.Fatalf("malformed expiry status = %d, want 422", badFmt.Status)
		}
		adm.mustContain(badFmt, `href="#f-expires_at"`, `id="e-expires_at"`, `value="200.00"`, `value="not-a-timestamp"`, `value="keep this reason"`)

		// Past timestamp (rejected by SetCreditLimit).
		pastVal := w.env.Clock.Now().Add(-time.Hour).UTC().Format("2006-01-02T15:04")
		badPast := adm.post(b+"/admin/members/"+w.aliceM.ID+"/limit", badFmt, url.Values{
			"amount":     {"200.00"},
			"expires_at": {pastVal},
			"reason":     {"past expiry"},
		})
		if badPast.Status != 422 {
			t.Fatalf("past expiry status = %d, want 422", badPast.Status)
		}
		adm.mustContain(badPast, `href="#f-expires_at"`, "must be in the future", `value="`+pastVal+`"`, `value="200.00"`)

		// Expiry without a limit amount (rejected by SetCreditLimit).
		futureVal := w.env.Clock.Now().Add(2 * time.Hour).UTC().Format("2006-01-02T15:04")
		noLim := adm.post(b+"/admin/members/"+w.aliceM.ID+"/limit", badPast, url.Values{
			"amount":     {""},
			"expires_at": {futureVal},
			"reason":     {"missing limit"},
		})
		if noLim.Status != 422 {
			t.Fatalf("empty-limit expiry status = %d, want 422", noLim.Status)
		}
		adm.mustContain(noLim, `href="#f-expires_at"`, "only valid together with a limit", `value="`+futureVal+`"`, `value="missing limit"`)

		// Limit was never changed.
		if bal := testutil.Must(w.env.Svc.GetBalance(w.env.Ctx, w.alice, w.net.ID)); bal.CreditLimit != w.net.Policy.DefaultCreditLimit {
			t.Fatalf("rejected submits changed limit to %d", bal.CreditLimit)
		}
	})

	t.Run("suspended member limit override unblocks posting_pending dispute", func(t *testing.T) {
		w := newWorld(t)
		b := w.base()
		carol, carolM := w.env.Member(w.admin, w.net, "carol@example.org")

		// Alice pays Bob 80.00; Bob pays Carol 150.00 -> Bob is at -70.00 (default limit 100.00).
		tx := w.env.Trade(w.net.ID, w.alice, w.bob, w.aliceM, w.bobM, 8000)
		w.env.Trade(w.net.ID, w.bob, carol, w.bobM, carolM, 15000)

		// Suspend Bob, then Alice disputes the 80.00 trade and admin upholds it.
		testutil.Must(0, w.env.Svc.SuspendMember(w.env.Ctx, w.admin, w.net.ID, w.bobM.ID, "dispute investigation"))
		d := testutil.Must(w.env.Svc.OpenDispute(w.env.Ctx, w.alice, w.net.ID, service.OpenDisputeInput{
			TxID: tx.ID, Category: "not_delivered", Statement: "not delivered", IdempotencyKey: w.env.Key(),
		}))
		decided := testutil.Must(w.env.Svc.ResolveDispute(w.env.Ctx, w.admin, w.net.ID, service.ResolveInput{
			DisputeID: d.ID, Outcome: domain.OutcomeUpheld, Rationale: "confirmed not delivered", IdempotencyKey: w.env.Key(),
		}))
		if decided.Status != domain.DisputePostingPending {
			t.Fatalf("dispute status = %s, want posting_pending", decided.Status)
		}

		// Admin sees "Set credit limit" for suspended Bob on /admin/members.
		adm := w.browser(t)
		adm.login("admin@example.org")
		list := adm.get(b + "/admin/members?status=suspended")
		limitPath := b + "/admin/members/" + w.bobM.ID + "/limit"
		adm.mustContain(list, "bob@example.org", `href="`+limitPath+`"`, "Set credit limit")

		// Admin sets a temporary 200.00 limit on suspended Bob via the web form.
		form := adm.get(limitPath)
		exp := w.env.Clock.Now().Add(24 * time.Hour).UTC().Format("2006-01-02T15:04")
		done := adm.post(limitPath, form, url.Values{
			"amount":     {"200.00"},
			"expires_at": {exp},
			"reason":     {"DOM-021 allow reversal posting"},
		})
		if done.Status != 200 || done.URL != b+"/admin/members" || strings.Contains(done.Body, `id="error-summary"`) {
			t.Fatalf("suspended member limit submit failed: %d %s %s", done.Status, done.URL, snippet(done.Body))
		}

		// Retrying the posting_pending dispute now posts the reversal and resolves it.
		resolved := testutil.Must(w.env.Svc.RetryDisputePosting(w.env.Ctx, w.admin, w.net.ID, d.ID))
		if resolved.Status != domain.DisputeResolved {
			t.Fatalf("retried dispute status = %s, want resolved", resolved.Status)
		}
		if bal := testutil.Must(w.env.Svc.GetBalance(w.env.Ctx, w.bob, w.net.ID)); bal.Balance != -15000 {
			t.Fatalf("bob balance after reversal = %d, want -15000", bal.Balance)
		}

		// Once the temporary override expires, Bob's effective limit returns to default.
		w.env.Clock.Advance(25 * time.Hour)
		if bal := testutil.Must(w.env.Svc.GetBalance(w.env.Ctx, w.bob, w.net.ID)); bal.CreditLimit != w.net.Policy.DefaultCreditLimit {
			t.Fatalf("bob limit after expiry = %d, want default %d", bal.CreditLimit, w.net.Policy.DefaultCreditLimit)
		}
	})
}
