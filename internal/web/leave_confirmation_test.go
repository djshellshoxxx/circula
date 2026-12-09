package web

import (
	"html"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"testing"

	"github.com/djshellshoxxx/circula/internal/domain"
	"github.com/djshellshoxxx/circula/internal/service"
	"github.com/djshellshoxxx/circula/internal/testutil"
)

func checkLeaveConfirmation(t *testing.T, body string, invalid bool) {
	t.Helper()
	controls := regexp.MustCompile(`<input\b[^>]*name="confirm"[^>]*>`).FindAllString(body, -1)
	if len(controls) != 1 {
		t.Fatalf("want one departure confirmation checkbox, got %d", len(controls))
	}
	control := controls[0]
	if !strings.Contains(control, `type="checkbox"`) || !strings.Contains(control, `id="f-confirm"`) ||
		strings.Count(body, `id="f-confirm"`) != 1 {
		t.Fatalf("departure summary must target the unique checkbox: %s", control)
	}
	if !strings.Contains(body, `<label for="f-confirm">`) {
		t.Fatal("departure confirmation lost its associated label")
	}
	if strings.Contains(control, " checked") {
		t.Fatal("departure confirmation must still require an explicit check")
	}
	if invalid {
		wantAll(t, "departure confirmation error", body, `href="#f-confirm"`, `id="e-confirm"`)
		wantAll(t, "checkbox error association", control, `aria-invalid="true"`, `aria-describedby="e-confirm"`)
	} else if strings.Contains(control, "aria-invalid") || strings.Contains(control, "aria-describedby") || strings.Contains(body, `id="e-confirm"`) {
		t.Fatal("departure confirmation gained an unrelated error association")
	}
}

// UX-021/022, FR-014 and GOV-010: a refused departure targets the actual
// confirmation control and leaves every nonvolatile table unchanged.
func TestLeaveConfirmationCorrectionHTTP(t *testing.T) {
	w := newWorld(t)
	w.env.Trade(w.net.ID, w.alice, w.bob, w.aliceM, w.bobM, 500)
	pending := testutil.Must(w.env.Svc.ProposeTransaction(w.env.Ctx, w.bob, w.net.ID, service.ProposeInput{
		CounterpartyID: w.aliceM.ID, Direction: service.ProposerPays, Amount: 100, IdempotencyKey: w.env.Key()}))
	b := w.browser(t)
	b.login("alice@example.org")
	path := w.base() + "/leave"
	form := b.get(path)
	if form.Status != http.StatusOK {
		t.Fatalf("leave form status %d: %s", form.Status, snippet(form.Body))
	}
	checkLeaveConfirmation(t, form.Body, false)
	checkForms(t, path, form)
	before := testutil.Snapshot(t, w.env.Store.DB())
	aliceBefore := testutil.Must(w.env.Svc.GetBalance(w.env.Ctx, w.alice, w.net.ID))
	bobBefore := testutil.Must(w.env.Svc.GetBalance(w.env.Ctx, w.bob, w.net.ID))
	const reason = "Moving <em> & 100%"
	refused := b.post(path, form, url.Values{"reason": {reason}})
	if refused.Status != http.StatusUnprocessableEntity {
		t.Fatalf("unchecked departure status %d: %s", refused.Status, snippet(refused.Body))
	}
	checkLeaveConfirmation(t, refused.Body, true)
	checkForms(t, path, refused)
	wantAll(t, "retained departure reason", refused.Body, `name="reason" type="text" value="`+html.EscapeString(reason)+`"`)
	export := networkActionForm(t, refused.Body, w.base()+"/export")
	wantAll(t, "unchanged export form", export, `name="csrf" value="`+refused.csrf()+`"`, `id="f-format"`, `name="format"`)
	if strings.Contains(export, `aria-invalid`) || strings.Contains(export, `e-confirm`) ||
		strings.Index(refused.Body, `action="`+w.base()+`/export"`) > strings.Index(refused.Body, `action="`+path+`"`) {
		t.Fatal("departure error affected the preceding export form")
	}
	if changed := before.Changed(testutil.Snapshot(t, w.env.Store.DB())); len(changed) != 0 {
		t.Fatalf("unchecked departure changed persistent state: %v", changed)
	}
	badCSRF := b.post(path, refused, url.Values{"reason": {reason}, "confirm": {"1"}, "csrf": {"invalid"}})
	if badCSRF.Status != http.StatusForbidden {
		t.Fatalf("departure accepted invalid CSRF: %d", badCSRF.Status)
	}
	if changed := before.Changed(testutil.Snapshot(t, w.env.Store.DB())); len(changed) != 0 {
		t.Fatalf("invalid-CSRF departure changed persistent state: %v", changed)
	}
	done := b.post(path, refused, url.Values{"reason": {reason}, "confirm": {"1"}})
	if done.Status != http.StatusOK || done.URL != w.base()+"/history" {
		t.Fatalf("corrected departure status %d %s: %s", done.Status, done.URL, snippet(done.Body))
	}
	memberships := testutil.Must(w.env.Svc.MyMemberships(w.env.Ctx, w.alice))
	if len(memberships) != 1 || memberships[0].Status != domain.MemberDeparted {
		t.Fatalf("corrected departure did not end membership: %#v", memberships)
	}
	if tx := testutil.Must(w.env.Svc.GetTransaction(w.env.Ctx, w.bob, w.net.ID, pending.ID)); tx.Tx.Status != domain.TxCancelled {
		t.Fatalf("departure did not cancel the pending proposal: %s", tx.Tx.Status)
	}
	aliceAfter := testutil.Must(w.env.Svc.GetBalance(w.env.Ctx, w.alice, w.net.ID))
	bobAfter := testutil.Must(w.env.Svc.GetBalance(w.env.Ctx, w.bob, w.net.ID))
	if aliceAfter.Balance != aliceBefore.Balance || bobAfter.Balance != bobBefore.Balance || aliceAfter.LedgerSeq != aliceBefore.LedgerSeq {
		t.Fatal("retain-rule departure changed posted balances or ledger")
	}

	// The remaining administrator is still blocked, with self-export offered.
	admin := w.browser(t)
	admin.login("admin@example.org")
	blocked := admin.get(path)
	if blocked.Status != http.StatusOK {
		t.Fatalf("blocked departure form status %d", blocked.Status)
	}
	wantAll(t, "blocked departure export", blocked.Body, "last active administrator", `action="`+w.base()+`/export"`)
	if strings.Contains(blocked.Body, `action="`+path+`"`) || strings.Contains(blocked.Body, `name="confirm"`) {
		t.Fatal("blocked member received a departure form")
	}
	checkForms(t, path, blocked)
}
