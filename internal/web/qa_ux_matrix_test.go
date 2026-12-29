package web

import (
	"html"
	"io/fs"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/djshellshoxxx/circula/internal/domain"
	"github.com/djshellshoxxx/circula/internal/service"
)

// UX-036: neither the stylesheet nor any template (or rendered page) locks
// viewport orientation or disables pinch-zoom scaling.
func TestUX036NoOrientationOrZoomLock(t *testing.T) {
	cssBytes, err := os.ReadFile(filepath.Join("static", "style.css"))
	if err != nil {
		t.Fatal(err)
	}
	css := string(cssBytes)
	orientRe := regexp.MustCompile(`(?i)@media[^{]*orientation\s*:\s*(portrait|landscape)`)
	if m := orientRe.FindString(css); m != "" {
		t.Fatalf("style.css locks or gates orientation: %q (UX-036)", m)
	}

	zoomLockRe := regexp.MustCompile(`(?i)(user-scalable\s*=\s*(no|0)|maximum-scale\s*=\s*1(\.0+)?\b|orientation\s*=\s*(portrait|landscape))`)
	err = filepath.WalkDir("templates", func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || !strings.HasSuffix(p, ".html") {
			return err
		}
		b, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		if m := zoomLockRe.FindString(string(b)); m != "" {
			t.Errorf("%s locks zoom or orientation: %q (UX-036)", p, m)
		}
		if m := orientRe.FindString(string(b)); m != "" {
			t.Errorf("%s contains CSS orientation lock: %q (UX-036)", p, m)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}

	// Verify rendered HTML carries a permissive viewport meta tag.
	w := newWorld(t)
	anon := w.browser(t)
	login := anon.get("/login")
	if !strings.Contains(login.Body, `<meta name="viewport" content="width=device-width, initial-scale=1">`) {
		t.Fatalf("rendered /login missing permissive viewport meta tag (UX-036)")
	}
}

// UX-052: account recovery error wording and HTTP responses are identical for
// recognised and unrecognised logins, known logins without recovery codes,
// wrong recovery codes, and already-used recovery codes across web and service.
func TestUX052RecoveryErrorWordingNonEnumerating(t *testing.T) {
	w := newWorld(t)

	// Generate recovery codes for Alice, leave Bob without any codes.
	aliceCodes, err := w.env.Svc.GenerateRecoveryCodes(w.env.Ctx, w.alice, testPW)
	if err != nil || len(aliceCodes) < 2 {
		t.Fatalf("GenerateRecoveryCodes: %v", err)
	}

	// Service-layer error equality across all non-enumerating failure paths.
	errUnknown := w.env.Svc.RecoverPassword(w.env.Ctx, "no-such-person@example.org", "AAAA-AAAA-AAAA-AAAA", "a fresh long passphrase")
	errWrongCode := w.env.Svc.RecoverPassword(w.env.Ctx, "alice@example.org", "AAAA-AAAA-AAAA-AAAA", "a fresh long passphrase")
	errNoCodes := w.env.Svc.RecoverPassword(w.env.Ctx, "bob@example.org", "AAAA-AAAA-AAAA-AAAA", "a fresh long passphrase")
	if errUnknown == nil || errWrongCode == nil || errNoCodes == nil {
		t.Fatalf("expected recovery errors, got: unknown=%v wrong=%v nocodes=%v", errUnknown, errWrongCode, errNoCodes)
	}
	if errUnknown.Error() != errWrongCode.Error() || errUnknown.Error() != errNoCodes.Error() {
		t.Fatalf("service recovery errors differ (UX-052): unknown=%q wrong=%q nocodes=%q",
			errUnknown.Error(), errWrongCode.Error(), errNoCodes.Error())
	}
	if domain.CodeOf(errUnknown) != domain.CodeOf(errWrongCode) || domain.CodeOf(errUnknown) != domain.CodeOf(errNoCodes) {
		t.Fatalf("service recovery error codes differ: %s / %s / %s",
			domain.CodeOf(errUnknown), domain.CodeOf(errWrongCode), domain.CodeOf(errNoCodes))
	}

	// Web /recover POST produces identical 401 status and error copy for all cases.
	anon := w.browser(t)
	formPage := anon.get("/recover")
	submit := func(login, code string) *pg {
		return anon.post("/recover", formPage, url.Values{
			"login":         {login},
			"recovery_code": {code},
			"password":      {"a brand new valid passphrase"},
			"password2":     {"a brand new valid passphrase"},
		})
	}
	pUnknown := submit("no-such-person@example.org", "AAAA-AAAA-AAAA-AAAA")
	pWrong := submit("alice@example.org", "AAAA-AAAA-AAAA-AAAA")
	pNoCodes := submit("bob@example.org", "AAAA-AAAA-AAAA-AAAA")

	for name, p := range map[string]*pg{"unknown": pUnknown, "wrong": pWrong, "no_codes": pNoCodes} {
		if p.Status != http.StatusUnauthorized {
			t.Fatalf("%s recovery status = %d, want 401", name, p.Status)
		}
	}
	baseBody := strip(pUnknown.Body)
	if strip(pWrong.Body) != baseBody {
		t.Fatalf("web /recover body differs between unknown login and wrong code (UX-052)")
	}
	if strip(pNoCodes.Body) != baseBody {
		t.Fatalf("web /recover body differs between unknown login and user with no recovery codes (UX-052)")
	}

	// Redeem one code once, then replay it: replay error must match the same uniform wording.
	okPage := submit("alice@example.org", aliceCodes[0])
	if okPage.URL != "/login" {
		t.Fatalf("valid recovery did not redirect to /login: %s", okPage.URL)
	}
	pReplay := submit("alice@example.org", aliceCodes[0])
	if pReplay.Status != http.StatusUnauthorized || strip(pReplay.Body) != baseBody {
		t.Fatalf("reused recovery code status=%d or body differed from unknown login (UX-052)", pReplay.Status)
	}
}

// UX-060: verifies scripts/release-gate.sh enforces the A-block accessibility
// defect gate against docs/qa/DEFECTS.md, and proves the gate regex flags a
// planted open A-block defect while passing closed/non-blocking rows.
func TestUX060ReleaseGateABlockDefectLogic(t *testing.T) {
	repoRoot := filepath.Clean(filepath.Join("..", ".."))
	gateBytes, err := os.ReadFile(filepath.Join(repoRoot, "scripts", "release-gate.sh"))
	if err != nil {
		t.Fatal(err)
	}
	gate := string(gateBytes)
	const wantPattern = `^\| DEF-[0-9]+ .*\| A-block \| open `
	if !strings.Contains(gate, wantPattern) {
		t.Fatalf("scripts/release-gate.sh missing expected A-block defect pattern %q (UX-060)", wantPattern)
	}
	if !strings.Contains(gate, `record defects FAIL`) {
		t.Fatal("scripts/release-gate.sh does not record FAIL when open A-block defects exist (UX-060)")
	}

	defectsBytes, err := os.ReadFile(filepath.Join(repoRoot, "docs", "qa", "DEFECTS.md"))
	if err != nil {
		t.Fatal(err)
	}
	defects := string(defectsBytes)
	if !strings.Contains(defects, "A-block") || !strings.Contains(defects, "release-blocking") {
		t.Fatal("docs/qa/DEFECTS.md missing A-block release-blocking classification (UX-060)")
	}

	re := regexp.MustCompile(`(?m)` + wantPattern)
	if n := len(re.FindAllString(defects, -1)); n != 0 {
		t.Fatalf("docs/qa/DEFECTS.md has %d open A-block defect(s)", n)
	}

	// Self-test: prove the exact gate pattern catches a planted open A-block
	// defect and ignores fixed A-block and open A-minor rows.
	sample := strings.Join([]string{
		"| DEF-101 | 2026-12-01 | axe | /login | 1.4.3 | A-block | fixed | fixed in abc |",
		"| DEF-102 | 2026-12-01 | axe | /help | 2.4.6 | A-minor | open | non-blocking |",
		"| DEF-103 | 2026-12-01 | sr  | /trades/new | 2.1.1 | A-block | open | blocks release |",
	}, "\n")
	matches := re.FindAllString(sample, -1)
	if len(matches) != 1 || !strings.Contains(matches[0], "DEF-103") {
		t.Fatalf("A-block gate regex matches = %v, want single match for DEF-103", matches)
	}
}

// QA-036: single balance-state display matrix enumerating all six member and
// balance states (in credit, zero/level, in debt, at limit, suspended,
// departed) on the rendered dashboard, verifying clear wording, sign,
// direction, accessible spoken text, available credit wording, and zero
// misleading cash or redemption copy.
func TestQA036BalanceStateDisplayMatrix(t *testing.T) {
	forbiddenCashCopy := []string{"redeem", "cash out", "guaranteed value", "legal tender", "bank balance", "$", "€", "£"}
	assertNoMisleadingCopy := func(t *testing.T, state, body string) {
		t.Helper()
		lower := strings.ToLower(body)
		for _, bad := range forbiddenCashCopy {
			if strings.Contains(lower, bad) {
				t.Errorf("state %s rendered misleading cash/currency copy %q (QA-036)", state, bad)
			}
		}
	}

	cases := []struct {
		name      string
		setup     func(t *testing.T, w *world) (login string)
		mustHave  []string
		mustAvoid []string
	}{
		{
			name: "zero_level",
			setup: func(t *testing.T, w *world) string {
				return "alice@example.org"
			},
			mustHave: []string{
				"0.00", "Level", "Level, zero credits",
				"Available to spend", "100.00 credits",
			},
		},
		{
			name: "in_credit",
			setup: func(t *testing.T, w *world) string {
				w.env.Trade(w.net.ID, w.bob, w.alice, w.bobM, w.aliceM, 2500)
				return "alice@example.org"
			},
			mustHave: []string{
				"+25.00", "In credit", "In credit by 25.00 credits",
				"Available to spend", "125.00 credits",
			},
		},
		{
			name: "in_debt",
			setup: func(t *testing.T, w *world) string {
				w.env.Trade(w.net.ID, w.alice, w.bob, w.aliceM, w.bobM, 4000)
				return "alice@example.org"
			},
			mustHave: []string{
				"−40.00", "In debt", "In debt by 40.00 credits",
				"You are using 40.00 of your 100.00 credit limit.",
				"Available to spend", "60.00 credits",
			},
		},
		{
			name: "at_limit",
			setup: func(t *testing.T, w *world) string {
				w.env.Trade(w.net.ID, w.alice, w.bob, w.aliceM, w.bobM, 10000)
				return "alice@example.org"
			},
			mustHave: []string{
				"−100.00", "In debt", "In debt by 100.00 credits",
				"You are using 100.00 of your 100.00 credit limit.",
				"No credit available right now",
			},
			mustAvoid: []string{`id="error-summary"`},
		},
		{
			name: "suspended",
			setup: func(t *testing.T, w *world) string {
				w.env.Trade(w.net.ID, w.alice, w.bob, w.aliceM, w.bobM, 1500)
				if _, err := w.env.Svc.UpdateMemberStatus(w.env.Ctx, w.admin, w.net.ID, service.MembershipUpdate{
					MemberID: w.aliceM.ID, Reason: "review hold",
				}, domain.MemberSuspended); err != nil {
					t.Fatal(err)
				}
				return "alice@example.org"
			},
			mustHave: []string{
				"−15.00", "In debt", "In debt by 15.00 credits",
				"suspended",
			},
		},
		{
			name: "departed",
			setup: func(t *testing.T, w *world) string {
				w.env.Trade(w.net.ID, w.bob, w.alice, w.bobM, w.aliceM, 1200)
				if _, err := w.env.Svc.DepartMember(w.env.Ctx, w.alice, w.net.ID, service.DepartInput{
					Reason: "leaving network",
				}); err != nil {
					t.Fatal(err)
				}
				return "alice@example.org"
			},
			mustHave: []string{
				"+12.00", "In credit", "In credit by 12.00 credits",
				"left this network",
			},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			w := newWorld(t)
			login := tc.setup(t, w)
			b := w.browser(t)
			b.login(login)
			p := b.get(w.base())
			if p.Status != http.StatusOK {
				t.Fatalf("dashboard status = %d, want 200", p.Status)
			}
			decoded := html.UnescapeString(p.Body)
			for _, want := range tc.mustHave {
				if !strings.Contains(decoded, want) {
					t.Errorf("state %s dashboard missing %q\n%s", tc.name, want, snippet(p.Body))
				}
			}
			for _, avoid := range tc.mustAvoid {
				if strings.Contains(p.Body, avoid) {
					t.Errorf("state %s dashboard unexpectedly contained %q", tc.name, avoid)
				}
			}
			assertNoMisleadingCopy(t, tc.name, decoded)
		})
	}
}

// VIS-011: no monetization, billing, subscription, or payment-provider code
// paths exist anywhere in the MVP build (with a self-test proving the scanner
// detects planted payment-provider identifiers).
func TestVIS011NoMonetizationInMVP(t *testing.T) {
	monetizationRe := regexp.MustCompile(`(?i)\b(stripe|braintree|paypal|paddle|adyen|square_pay|billing_plan|subscription_tier|checkout_session|credit_card_number)\b`)

	// Self-test: scanner must catch a planted payment-provider identifier.
	if !monetizationRe.MatchString("import stripe // checkout_session") {
		t.Fatal("VIS-011 monetization scanner failed self-test")
	}

	repoRoot := filepath.Clean(filepath.Join("..", ".."))
	scanRoots := []string{
		filepath.Join(repoRoot, "go.mod"),
		filepath.Join(repoRoot, "cmd", "circula"),
		filepath.Join(repoRoot, "internal", "api"),
		filepath.Join(repoRoot, "internal", "web"),
		filepath.Join(repoRoot, "internal", "service"),
		filepath.Join(repoRoot, "internal", "domain"),
	}
	for _, root := range scanRoots {
		info, err := os.Stat(root)
		if err != nil {
			t.Fatal(err)
		}
		if !info.IsDir() {
			b, err := os.ReadFile(root)
			if err != nil {
				t.Fatal(err)
			}
			if m := monetizationRe.FindString(string(b)); m != "" {
				t.Errorf("%s contains monetization identifier %q (VIS-011)", root, m)
			}
			continue
		}
		err = filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
			if err != nil || d.IsDir() {
				return err
			}
			if strings.HasSuffix(p, "_test.go") {
				return nil
			}
			if !strings.HasSuffix(p, ".go") && !strings.HasSuffix(p, ".html") && !strings.HasSuffix(p, ".js") {
				return nil
			}
			b, err := os.ReadFile(p)
			if err != nil {
				return err
			}
			if m := monetizationRe.FindString(string(b)); m != "" {
				t.Errorf("%s contains monetization identifier %q (VIS-011)", p, m)
			}
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
	}
}

// VIS-012: capabilities deferred out of the MVP (federation, fiat conversion,
// billing, webhooks, OAuth/SSO, ratings, chat, file attachments) have no
// registered routes in web or API and return 404.
func TestVIS012DeferredCapabilitiesStayInactive(t *testing.T) {
	repoRoot := filepath.Clean(filepath.Join("..", ".."))
	deferredTokens := []string{
		"/federation", "/billing", "/subscriptions", "/webhooks",
		"/oauth", "/sso", "/ratings", "/reputation", "/chat", "/attachments", "/fiat",
	}

	// Inspect API and Web route registrations.
	for _, rel := range []string{"internal/api/routes.go", "internal/web/web.go"} {
		b, err := os.ReadFile(filepath.Join(repoRoot, rel))
		if err != nil {
			t.Fatal(err)
		}
		lower := strings.ToLower(string(b))
		for _, tok := range deferredTokens {
			if strings.Contains(lower, tok) {
				t.Errorf("%s registers deferred route %q (VIS-012)", rel, tok)
			}
		}
	}

	// Verify live HTTP requests to deferred paths return 404 on the web handler.
	w := newWorld(t)
	b := w.browser(t)
	b.login("alice@example.org")
	for _, tok := range deferredTokens {
		for _, path := range []string{tok, w.base() + tok} {
			p := b.get(path)
			if p.Status != http.StatusNotFound {
				t.Errorf("GET %s returned status %d, want 404 (VIS-012)", path, p.Status)
			}
		}
	}
}

// UX-007: help page explains "In credit" and "In debt" sign convention in plain
// language without describing credits as money owed by or to the network.
func TestUX007HelpTextExplainsSignConvention(t *testing.T) {
	w := newWorld(t)
	anon := w.browser(t)
	help := anon.get("/help")
	if help.Status != http.StatusOK {
		t.Fatalf("GET /help status = %d, want 200", help.Status)
	}
	for _, want := range []string{
		"In credit",
		"In debt",
		"Level",
		"Available to spend",
		"It is not your balance",
	} {
		if !strings.Contains(help.Body, want) {
			t.Errorf("/help missing sign-convention explanation %q (UX-007)", want)
		}
	}
	lower := strings.ToLower(help.Body)
	for _, banned := range []string{"money owed to the network", "money owed by the network", "cash out", "redeem"} {
		if strings.Contains(lower, banned) {
			t.Errorf("/help contains prohibited wording %q (UX-007)", banned)
		}
	}
}

// UX-042, UX-043: templates and app.js contain zero drag-based interactions
// (WCAG 2.5.7) and zero multi-point/path or pointer-down action triggers
// (WCAG 2.5.1, 2.5.2).
func TestUX042UX043NoDragOrPointerDownGestureInteractions(t *testing.T) {
	dragRe := regexp.MustCompile(`(?i)\b(draggable\s*=\s*["']?true|ondrag\w*|ondrop|dragstart|dragover|dragleave)\b|addEventListener\s*\([^)]*['"]drop['"]`)
	gestureRe := regexp.MustCompile(`(?i)\b(touchstart|touchmove|touchend|gesturestart|gesturechange|pointerdown|mousedown|onmousedown|ontouchstart)\b`)

	// Self-test both regexes so they cannot pass tautologically or false-positive on prose.
	for _, sample := range []string{
		`<div draggable="true" ondragstart="x()">`,
		`<div ondrop="handleDrop(event)">`,
		`el.addEventListener('drop', handleDrop)`,
	} {
		if !dragRe.MatchString(sample) {
			t.Fatalf("UX-042 drag regex failed positive self-test on %q", sample)
		}
	}
	if dragRe.MatchString(`<p>Your balance will not drop below your credit limit.</p>`) {
		t.Fatal("UX-042 drag regex false-positived on prose containing 'drop'")
	}
	if !gestureRe.MatchString(`el.addEventListener('pointerdown', fn)`) {
		t.Fatal("UX-043 gesture regex failed self-test")
	}

	files := []string{filepath.Join("static", "app.js")}
	err := filepath.WalkDir("templates", func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || !strings.HasSuffix(p, ".html") {
			return err
		}
		files = append(files, p)
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	for _, f := range files {
		b, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		if m := dragRe.FindString(string(b)); m != "" {
			t.Errorf("%s contains drag interaction %q (UX-042)", f, m)
		}
		if m := gestureRe.FindString(string(b)); m != "" {
			t.Errorf("%s contains pointer-down/touch gesture handler %q (UX-043)", f, m)
		}
	}
}

// UX-058: stylesheet respects prefers-reduced-motion and defines no flashing or
// rapid animation keyframes (WCAG 2.3.1).
func TestUX058ReducedMotionAndNoFlashing(t *testing.T) {
	cssBytes, err := os.ReadFile(filepath.Join("static", "style.css"))
	if err != nil {
		t.Fatal(err)
	}
	css := string(cssBytes)
	reducedRe := regexp.MustCompile(`(?i)@media\s*\(\s*prefers-reduced-motion\s*:\s*reduce\s*\)\s*\{[^}]*animation\s*:\s*none[^}]*transition\s*:\s*none`)
	if !reducedRe.MatchString(css) {
		t.Fatalf("style.css missing prefers-reduced-motion:reduce rule disabling animation and transition (UX-058)")
	}
	flashRe := regexp.MustCompile(`(?i)(@keyframes|text-decoration\s*:\s*blink|\bblink\b)`)
	if m := flashRe.FindString(css); m != "" {
		t.Fatalf("style.css defines animation/blink rule %q (UX-058)", m)
	}
}

// GOV-017: dispute evidence is text and transaction/audit references only; no
// dispute template, rendered dispute form, or route accepts file uploads.
func TestGOV017DisputeEvidenceTextOnlyNoFileUpload(t *testing.T) {
	// Static check over all dispute templates.
	matches, err := filepath.Glob(filepath.Join("templates", "*dispute*.html"))
	if err != nil || len(matches) == 0 {
		t.Fatalf("expected dispute templates, got %v %v", matches, err)
	}
	fileInputRe := regexp.MustCompile(`(?i)(type\s*=\s*["']?file\b|multipart/form-data)`)
	for _, tmpl := range matches {
		b, err := os.ReadFile(tmpl)
		if err != nil {
			t.Fatal(err)
		}
		if m := fileInputRe.FindString(string(b)); m != "" {
			t.Errorf("%s permits file upload %q (GOV-017)", tmpl, m)
		}
	}

	// Render real open-dispute and dispute-response HTML pages and verify
	// text-only forms with zero file inputs or multipart encoding.
	w := newWorld(t)
	tx := w.env.Trade(w.net.ID, w.alice, w.bob, w.aliceM, w.bobM, 500)

	aliceB := w.browser(t)
	aliceB.login("alice@example.org")
	openForm := aliceB.get(w.base() + "/trades/" + tx.ID + "/dispute")
	if openForm.Status != http.StatusOK {
		t.Fatalf("open dispute form status = %d", openForm.Status)
	}
	if m := fileInputRe.FindString(openForm.Body); m != "" {
		t.Fatalf("rendered open-dispute form contains file upload %q (GOV-017)", m)
	}

	disp, err := w.env.Svc.OpenDispute(w.env.Ctx, w.alice, w.net.ID, service.OpenDisputeInput{
		TxID: tx.ID, Category: "not_delivered", Statement: "Not received", IdempotencyKey: w.env.Key(),
	})
	if err != nil {
		t.Fatal(err)
	}
	bobB := w.browser(t)
	bobB.login("bob@example.org")
	respPage := bobB.get(w.base() + "/disputes/" + disp.ID)
	if respPage.Status != http.StatusOK {
		t.Fatalf("dispute response page status = %d", respPage.Status)
	}
	if m := fileInputRe.FindString(respPage.Body); m != "" {
		t.Fatalf("rendered dispute response page contains file upload %q (GOV-017)", m)
	}
}
