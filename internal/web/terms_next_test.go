package web

import (
	"html"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"testing"

	"github.com/djshellshoxxx/circula/internal/testutil"
)

func checkTermsAcceptance(t *testing.T, body string, invalid bool) {
	t.Helper()
	controls := regexp.MustCompile(`<input\b[^>]*name="accept"[^>]*>`).FindAllString(body, -1)
	if len(controls) != 1 {
		t.Fatalf("want one current-terms checkbox, got %d", len(controls))
	}
	control := controls[0]
	if !strings.Contains(control, `type="checkbox"`) || !strings.Contains(control, `id="f-accept"`) ||
		strings.Count(body, `id="f-accept"`) != 1 {
		t.Fatalf("terms summary must target the unique checkbox: %s", control)
	}
	if !strings.Contains(body, `<label for="f-accept">`) {
		t.Fatal("terms checkbox lost its associated label")
	}
	if strings.Contains(control, " checked") {
		t.Fatal("current terms must still require an explicit check")
	}
	if invalid {
		wantAll(t, "terms acceptance error", body, `href="#f-accept"`, `id="e-accept"`)
		wantAll(t, "terms checkbox error association", control, `aria-invalid="true"`, `aria-describedby="e-accept"`)
	} else if strings.Contains(control, "aria-invalid") || strings.Contains(control, "aria-describedby") || strings.Contains(body, `id="e-accept"`) {
		t.Fatal("current-terms checkbox gained an unrelated error association")
	}
}

// A validation error must keep the local return destination through the
// rendered retry form, rather than sending the member to the trades index.
func TestTermsAcceptanceRetryPreservesSafeNext(t *testing.T) {
	w := newWorld(t)
	base := w.base()
	admin := w.browser(t)
	admin.login("admin@example.org")
	publish := admin.get(base + "/admin/terms")
	saved := admin.post(base+"/admin/terms", publish, url.Values{
		"body": {"Terms for the retry test."},
	})
	admin.mustContain(saved, "Published version 1")

	member := w.browser(t)
	member.login("alice@example.org")
	want := base + "/trades/new"
	form := member.get(base + "/terms?next=" + url.QueryEscape(want))
	if form.Status != 200 {
		t.Fatalf("GET terms: status %d", form.Status)
	}
	checkTermsAcceptance(t, form.Body, false)
	checkForms(t, base+"/terms", form)
	before := testutil.Snapshot(t, w.env.Store.DB())

	invalid := member.post(base+"/terms", form, url.Values{
		"version": {"1"},
		"next":    {want},
		// Deliberately omit the required acceptance checkbox.
	})
	if invalid.Status != 422 {
		t.Fatalf("POST terms without acceptance: status %d, want 422", invalid.Status)
	}
	checkTermsAcceptance(t, invalid.Body, true)
	checkForms(t, base+"/terms", invalid)
	wantAll(t, "retained current terms", invalid.Body, `name="version" value="1"`,
		"Terms for the retry test.", `name="csrf" value="`+invalid.csrf()+`"`)
	if changed := before.Changed(testutil.Snapshot(t, w.env.Store.DB())); len(changed) != 0 {
		t.Fatalf("unchecked terms acceptance changed persistent state: %v", changed)
	}

	nextField := regexp.MustCompile(`name="next" value="([^"]*)"`)
	m := nextField.FindStringSubmatch(invalid.Body)
	if m == nil {
		t.Fatalf("422 terms form has no hidden next input")
	}
	retryNext := html.UnescapeString(m[1])
	if retryNext != want {
		t.Fatalf("422 terms form next=%q, want %q", retryNext, want)
	}

	accepted := member.post(base+"/terms", invalid, url.Values{
		"version": {"1"},
		"accept":  {"1"},
		"next":    {retryNext},
	})
	if accepted.URL != want {
		t.Fatalf("accepted retry redirected to %q, want %q", accepted.URL, want)
	}
	if accepted.Status != 200 {
		t.Fatalf("accepted retry: status %d, want 200", accepted.Status)
	}
	if v := testutil.Must(w.env.Svc.CurrentTerms(w.env.Ctx, w.alice, w.net.ID)); v.NeedsAcceptance() || v.Accepted != 1 {
		t.Errorf("current terms acceptance was not recorded: %#v", v)
	}
}

// Correcting the checkbox cannot accept an old version after an administrator
// publishes new terms. The current redirect and fresh-consent behavior remain.
func TestTermsAcceptanceStaleVersionPreservesState(t *testing.T) {
	w := newWorld(t)
	base := w.base()
	testutil.Must(w.env.Svc.PublishTerms(w.env.Ctx, w.admin, w.net.ID, "First terms."))
	member := w.browser(t)
	member.login("alice@example.org")
	old := member.get(base + "/terms?next=" + url.QueryEscape(base+"/directory"))
	checkTermsAcceptance(t, old.Body, false)
	testutil.Must(w.env.Svc.PublishTerms(w.env.Ctx, w.admin, w.net.ID, "Revised terms <em> & 100%."))
	before := testutil.Snapshot(t, w.env.Store.DB())
	stale := member.post(base+"/terms", old, url.Values{"version": {"1"}, "accept": {"1"}, "next": {base + "/directory"}})
	if stale.Status != http.StatusOK || stale.URL != base+"/terms" {
		t.Fatalf("stale terms response %d %s: %s", stale.Status, stale.URL, snippet(stale.Body))
	}
	checkTermsAcceptance(t, stale.Body, false)
	wantAll(t, "current version after stale acceptance", stale.Body, `name="version" value="2"`,
		html.EscapeString("Revised terms <em> & 100%."), "These terms changed while you were reading.")
	if changed := before.Changed(testutil.Snapshot(t, w.env.Store.DB())); len(changed) != 0 {
		t.Fatalf("stale terms acceptance changed persistent state: %v", changed)
	}
	if v := testutil.Must(w.env.Svc.CurrentTerms(w.env.Ctx, w.alice, w.net.ID)); v.Accepted != 0 || !v.NeedsAcceptance() {
		t.Fatalf("stale submission accepted terms: %#v", v)
	}
	done := member.post(base+"/terms", stale, url.Values{"version": {"2"}, "accept": {"1"}})
	if done.Status != http.StatusOK || done.URL != base+"/trades" {
		t.Fatalf("current terms acceptance response %d %s", done.Status, done.URL)
	}
	if v := testutil.Must(w.env.Svc.CurrentTerms(w.env.Ctx, w.alice, w.net.ID)); v.Accepted != 2 || v.NeedsAcceptance() {
		t.Fatalf("explicit acceptance of current terms was not recorded: %#v", v)
	}
}

// Re-rendering a rejected form must not make an external destination usable.
func TestTermsAcceptanceRetryRejectsExternalNext(t *testing.T) {
	w := newWorld(t)
	base := w.base()
	admin := w.browser(t)
	admin.login("admin@example.org")
	form := admin.get(base + "/admin/terms")
	admin.post(base+"/admin/terms", form, url.Values{"body": {"Terms."}})

	member := w.browser(t)
	member.login("alice@example.org")
	terms := member.get(base + "/terms")
	rejected := member.post(base+"/terms", terms, url.Values{
		"version": {"1"},
		"next":    {"https://example.invalid/redirect"},
	})
	if rejected.Status != 422 {
		t.Fatalf("POST with missing acceptance: status %d, want 422", rejected.Status)
	}
	if m := regexp.MustCompile(`name="next" value="([^"]*)"`).FindStringSubmatch(rejected.Body); m == nil || m[1] != "" {
		t.Fatalf("unsafe next was not cleared from retry form")
	}
}
