package web

import (
	"io/fs"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"testing"

	"github.com/djshellshoxxx/circula/internal/domain"
	"github.com/djshellshoxxx/circula/internal/service"
	"github.com/djshellshoxxx/circula/internal/web/messages"
)

func TestUX023InputModeAttributes(t *testing.T) {
	w := newWorld(t)
	ab := w.browser(t)
	ab.login("admin@example.org")

	// Rendered HTML checks for listing price, setup amounts, and other monetary/numeric inputs.
	setupPg := ab.get("/setup")
	if setupPg.Status != http.StatusOK {
		t.Fatalf("GET /setup = %d", setupPg.Status)
	}
	assertInputMode := func(pageName, body, fieldName, wantMode string) {
		t.Helper()
		re := regexp.MustCompile(`<input\b[^>]*name="` + regexp.QuoteMeta(fieldName) + `"[^>]*>`)
		tag := re.FindString(body)
		if tag == "" {
			t.Fatalf("%s: input name=%q not found", pageName, fieldName)
		}
		if !strings.Contains(tag, `inputmode="`+wantMode+`"`) {
			t.Errorf("%s: input %q lacks inputmode=%q: %s", pageName, fieldName, wantMode, tag)
		}
	}

	assertInputMode("/setup", setupPg.Body, "default_credit_limit", "decimal")
	assertInputMode("/setup", setupPg.Body, "signup_grant", "decimal")

	newListing := ab.get("/n/town/listings/new")
	assertInputMode("/n/town/listings/new", newListing.Body, "price", "decimal")

	price := int64(250)
	l := w.env.Svc
	listing, err := l.CreateListing(w.env.Ctx, w.admin, w.net.ID, service.ListingInput{
		Type: domain.ListingOffer, Title: "Bike tuneup", Price: &price, IdempotencyKey: w.env.Key(),
	})
	if err != nil {
		t.Fatal(err)
	}
	editListing := ab.get("/n/town/listings/" + listing.ID + "/edit")
	assertInputMode("/n/town/listings/{id}/edit", editListing.Body, "price", "decimal")

	proposePg := ab.get("/n/town/trades/new")
	assertInputMode("/n/town/trades/new", proposePg.Body, "amount", "decimal")

	adjustPg := ab.get("/n/town/admin/adjust")
	assertInputMode("/n/town/admin/adjust", adjustPg.Body, "amount", "decimal")

	reversePg := ab.get("/n/town/admin/reverse")
	assertInputMode("/n/town/admin/reverse", reversePg.Body, "amount", "decimal")

	policyPg := ab.get("/n/town/admin/policy")
	for _, f := range []string{"default_credit_limit", "max_tx_amount", "signup_grant"} {
		assertInputMode("/n/town/admin/policy", policyPg.Body, f, "decimal")
	}
	for _, f := range []string{"proposal_expiry_days", "dispute_window_days", "limit_warning_days", "response_period_days", "re_review_window_days", "limit_warning_percent", "inactivity_days", "notice_days"} {
		assertInputMode("/n/town/admin/policy", policyPg.Body, f, "numeric")
	}

	networkPg := ab.get("/n/town/admin/network")
	assertInputMode("/n/town/admin/network", networkPg.Body, "notice_days", "numeric")
}

func TestUX027NoSilentlyDisabledControls(t *testing.T) {
	// 1. Static check across all embedded templates and static/app.js.
	entries, err := fs.ReadDir(assets, "templates")
	if err != nil {
		t.Fatal(err)
	}
	disabledAttrRe := regexp.MustCompile(`(?i)\b(?:aria-)?disabled(?:\s*=|[\s>])`)
	for _, e := range entries {
		b, err := fs.ReadFile(assets, "templates/"+e.Name())
		if err != nil {
			t.Fatal(err)
		}
		if m := disabledAttrRe.FindString(string(b)); m != "" {
			t.Errorf("template %s contains disabled control attribute %q; UX-027 forbids silently disabled controls", e.Name(), m)
		}
	}
	appJS, err := fs.ReadFile(assets, "static/app.js")
	if err != nil {
		t.Fatal(err)
	}
	jsDisabledRe := regexp.MustCompile(`(?i)\.disabled\s*=|setAttribute\(\s*['"](?:aria-)?disabled['"]`)
	if m := jsDisabledRe.FindString(string(appJS)); m != "" {
		t.Errorf("static/app.js disables a control (%q); UX-027 forbids silently disabled controls", m)
	}

	// 2. Rendered check across key interactive pages.
	w := newWorld(t)
	b := w.browser(t)
	b.login("alice@example.org")
	for _, p := range []string{"/n/town/", "/n/town/listings/new", "/n/town/trades/new", "/account/security", "/n/town/leave"} {
		pg := b.get(p)
		if pg.Status != http.StatusOK {
			t.Fatalf("GET %s = %d", p, pg.Status)
		}
		if m := disabledAttrRe.FindString(pg.Body); m != "" {
			t.Errorf("rendered %s contains disabled attribute %q", p, m)
		}
	}
}

func TestSEC014OptionalFieldsMarkedOptional(t *testing.T) {
	// Static template guard: every {{template "field" ...}} call without "Req"
	// must name optionality in its Label or Hint message key (or conditional Req).
	entries, err := fs.ReadDir(assets, "templates")
	if err != nil {
		t.Fatal(err)
	}
	fieldCallRe := regexp.MustCompile(`\{\{template "field"([^}]+)\}\}`)
	msgKeyRe := regexp.MustCompile(`"(?:Label|Hint)"\s+\(msg "([^"]+)"`)
	optionalMarkers := []string{"optional", "leave empty", "leave blank", "needed only if", "required only if", "0 for no rule", "partly upheld only"}
	hasOptionalWording := func(s string) bool {
		low := strings.ToLower(s)
		for _, m := range optionalMarkers {
			if strings.Contains(low, m) {
				return true
			}
		}
		return false
	}

	seenOptional := 0
	for _, e := range entries {
		b, err := fs.ReadFile(assets, "templates/"+e.Name())
		if err != nil {
			t.Fatal(err)
		}
		for _, match := range fieldCallRe.FindAllStringSubmatch(string(b), -1) {
			args := match[1]
			if strings.Contains(args, `"Req"`) {
				continue
			}
			var combined strings.Builder
			for _, km := range msgKeyRe.FindAllStringSubmatch(args, -1) {
				combined.WriteString(messages.Text(km[1]))
				combined.WriteByte(' ')
			}
			seenOptional++
			if !hasOptionalWording(combined.String()) {
				t.Errorf("template %s optional field (%s) does not mark optionality in Label/Hint (%q)", e.Name(), strings.TrimSpace(args), combined.String())
			}
		}
	}
	if seenOptional < 15 {
		t.Fatalf("expected >= 15 optional fields scanned, got %d", seenOptional)
	}

	// Verify rendered HTML on representative forms explicitly marks optional fields.
	w := newWorld(t)
	b := w.browser(t)
	b.login("admin@example.org")
	for path, wantTexts := range map[string][]string{
		"/n/town/listings/new": {"Description (optional)", "Price (optional)"},
		"/n/town/trades/new":   {"What is it for? (optional)"},
		"/n/town/admin/adjust": {"Related transaction (optional)"},
		"/account/time-zone":   {"Leave empty for UTC"},
	} {
		pg := b.get(path)
		if pg.Status != http.StatusOK {
			t.Fatalf("GET %s = %d", path, pg.Status)
		}
		for _, want := range wantTexts {
			if !strings.Contains(pg.Body, want) {
				t.Errorf("%s: rendered HTML missing optionality marker %q", path, want)
			}
		}
	}
	bob := w.browser(t)
	bob.login("bob@example.org")
	leavePg := bob.get("/n/town/leave")
	if leavePg.Status != http.StatusOK {
		t.Fatalf("GET /n/town/leave = %d", leavePg.Status)
	}
	if !strings.Contains(leavePg.Body, "Reason (optional)") {
		t.Errorf("/n/town/leave: rendered HTML missing optionality marker %q", "Reason (optional)")
	}
}

func TestSEC004CrossOriginPostRefused(t *testing.T) {
	w := newWorldWith(t, func(o *Options) {
		o.PublicBaseURL = "https://circula.example.test"
	})
	b := w.browser(t)
	b.login("alice@example.org")

	formPage := b.get("/n/town/listings/new")
	if formPage.Status != http.StatusOK {
		t.Fatalf("GET /n/town/listings/new = %d", formPage.Status)
	}
	csrf := formPage.csrf()
	if csrf == "" {
		t.Fatal("missing CSRF token")
	}

	for _, tc := range []struct {
		name string
		hdr  map[string]string
	}{
		{"mismatched origin", map[string]string{"Origin": "https://attacker.example.test"}},
		{"scheme mismatch", map[string]string{"Origin": "http://circula.example.test"}},
		{"null origin", map[string]string{"Origin": "null"}},
		{"cross-site sec-fetch-site", map[string]string{"Sec-Fetch-Site": "cross-site"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			vals := url.Values{
				"csrf":  {csrf},
				"idem":  {formPage.idem()},
				"type":  {"offer"},
				"title": {"Should never be created"},
			}
			req, _ := http.NewRequest(http.MethodPost, b.url+"/n/town/listings/new", strings.NewReader(vals.Encode()))
			req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
			for k, v := range tc.hdr {
				req.Header.Set(k, v)
			}
			pg := b.do(req)
			if pg.Status != http.StatusForbidden {
				t.Fatalf("%s: status = %d, want 403", tc.name, pg.Status)
			}
		})
	}

	// Verify no listing was created by any of the refused cross-origin POSTs.
	ls, err := w.env.Svc.ListListings(w.env.Ctx, w.alice, w.net.ID, service.ListingQuery{})
	if err != nil {
		t.Fatal(err)
	}
	if len(ls) != 0 {
		t.Fatalf("expected 0 listings after refused cross-origin POSTs, got %d", len(ls))
	}
}
