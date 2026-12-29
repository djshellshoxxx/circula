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

var rawTokenRe = regexp.MustCompile(`<code>(cir_[A-Za-z0-9_-]{16,})</code>`)

// UX-002 / API-066: /account/tokens is reachable from Account Security, requires
// authentication, lists tokens without exposing secrets, creates a one-time
// token with Cache-Control: no-store, and revokes active tokens cleanly.
func TestWebAPITokensFlow(t *testing.T) {
	w := newWorld(t)

	// Unauthenticated requests are redirected to /login.
	anon := w.browser(t)
	if p := anon.get("/account/tokens"); p.URL != "/login" {
		t.Fatalf("anonymous GET /account/tokens -> %s, want /login", p.URL)
	}

	alice := w.browser(t)
	alice.login("alice@example.org")

	// UX-002: reachable from /account/security.
	sec := alice.get("/account/security")
	mustLinkTo(t, sec, "/account/tokens")
	checkPage(t, "security with api tokens link", sec)

	// Initial empty list page.
	list := alice.get("/account/tokens")
	if list.Status != http.StatusOK {
		t.Fatalf("GET /account/tokens status = %d", list.Status)
	}
	checkPage(t, "tokens empty", list)
	sec014VerifyOptionalPostFields(t, "GET /account/tokens", list.Body)
	if probs := ux027CheckDisabledControls(list.Body); len(probs) > 0 {
		t.Errorf("GET /account/tokens disabled controls: %v", probs)
	}
	alice.mustContain(list,
		"You have no API tokens yet.",
		`inputmode="numeric"`,
		`value="90"`,
		"All networks",
		w.net.Name,
	)

	// Happy path: create an all-networks read+write token.
	created := alice.post("/account/tokens", list, url.Values{
		"name":         {"CI deploy script"},
		"scopes":       {"read", "write"},
		"network_id":   {""},
		"expires_days": {"30"},
	})
	if created.Status != http.StatusOK {
		t.Fatalf("POST /account/tokens status = %d\n%s", created.Status, snippet(created.Body))
	}
	if cc := created.Header.Get("Cache-Control"); !strings.Contains(cc, "no-store") {
		t.Errorf("Cache-Control = %q, want no-store", cc)
	}
	checkPage(t, "token created", created)
	m := rawTokenRe.FindStringSubmatch(created.Body)
	if m == nil {
		t.Fatalf("raw cir_ token not shown once:\n%s", snippet(created.Body))
	}
	rawTok := m[1]
	alice.mustContain(created,
		"Copy this API token now.",
		"CI deploy script",
		"Read, Write",
		"All networks",
		`href="/account/tokens"`,
	)

	// Raw token works against the service.
	actor, err := w.env.Svc.AuthenticateToken(w.env.Ctx, rawTok)
	if err != nil {
		t.Fatalf("AuthenticateToken failed: %v", err)
	}
	if actor.PersonID != w.alice.PersonID || !actor.Can(domain.ScopeRead) || !actor.Can(domain.ScopeWrite) || actor.NetworkScope != "" {
		t.Fatalf("unexpected token actor: %+v", actor)
	}

	// Subsequent GET /account/tokens lists metadata but NEVER re-shows the raw token or hash.
	list2 := alice.get("/account/tokens")
	if list2.Status != http.StatusOK {
		t.Fatalf("GET /account/tokens after create status = %d", list2.Status)
	}
	checkPage(t, "tokens populated", list2)
	alice.mustContain(list2, "CI deploy script", "Active", "Read, Write", "All networks", "Revoke API token")
	if strings.Contains(list2.Body, rawTok) || strings.Contains(list2.Body, "cir_") {
		t.Fatal("raw API token leaked on GET /account/tokens")
	}

	// Token-created security notice was emitted (SEC-012).
	secAfterCreate := alice.get("/account/security")
	alice.mustContain(secAfterCreate, "An API token was created.", "CI deploy script")

	// Create a network-scoped read-only token.
	scoped := alice.post("/account/tokens", list2, url.Values{
		"name":         {"Town reader"},
		"scopes":       {"read"},
		"network_id":   {w.net.ID},
		"expires_days": {"1"},
	})
	if scoped.Status != http.StatusOK {
		t.Fatalf("scoped create status = %d\n%s", scoped.Status, snippet(scoped.Body))
	}
	sm := rawTokenRe.FindStringSubmatch(scoped.Body)
	if sm == nil {
		t.Fatalf("scoped raw token missing")
	}
	sActor, err := w.env.Svc.AuthenticateToken(w.env.Ctx, sm[1])
	if err != nil {
		t.Fatalf("scoped AuthenticateToken failed: %v", err)
	}
	if sActor.NetworkScope != w.net.ID || !sActor.Can(domain.ScopeRead) || sActor.Can(domain.ScopeWrite) {
		t.Fatalf("unexpected scoped actor: %+v", sActor)
	}
	alice.mustContain(scoped, "Town reader", w.net.Name, w.net.Slug)

	// Revoke the first token via POST /account/tokens/{id}/revoke.
	tokens := testutil.Must(w.env.Svc.ListAPITokens(w.env.Ctx, w.alice))
	if len(tokens) != 2 {
		t.Fatalf("expected 2 tokens, got %d", len(tokens))
	}
	var firstID string
	for _, tok := range tokens {
		if tok.Name == "CI deploy script" {
			firstID = tok.ID
		}
		if strings.Contains(list2.Body, tok.TokenHash) {
			t.Fatal("token hash leaked into HTML")
		}
	}
	if firstID == "" {
		t.Fatal("could not locate created token ID")
	}

	list3 := alice.get("/account/tokens")
	// Verify explicit 303 See Other redirect to /account/tokens on revoke.
	noRedir := &http.Client{Jar: alice.c.Jar, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	formVals := url.Values{"csrf": {list3.csrf()}}
	req, err := http.NewRequest(http.MethodPost, alice.url+"/account/tokens/"+firstID+"/revoke", strings.NewReader(formVals.Encode()))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	resp, err := noRedir.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusSeeOther || resp.Header.Get("Location") != "/account/tokens" {
		t.Fatalf("revoke response = %d Location=%q, want 303 /account/tokens", resp.StatusCode, resp.Header.Get("Location"))
	}

	revoked := alice.get("/account/tokens")
	if revoked.Status != http.StatusOK || revoked.URL != "/account/tokens" {
		t.Fatalf("revoke landed at %d %s", revoked.Status, revoked.URL)
	}
	checkPage(t, "tokens after revoke", revoked)
	alice.mustContain(revoked, "API token revoked.", "Revoked")
	if strings.Contains(revoked.Body, `/account/tokens/`+firstID+`/revoke`) {
		t.Error("revoked token still offers a revoke form")
	}
	if _, err := w.env.Svc.AuthenticateToken(w.env.Ctx, rawTok); err == nil {
		t.Fatal("revoked token still authenticates")
	}

	// Token-revoked security notice was emitted (SEC-012).
	secAfterRevoke := alice.get("/account/security")
	alice.mustContain(secAfterRevoke, "An API token was revoked.")

	// Advance clock past the 1-day expiry of "Town reader": status shows Expired.
	w.env.Clock.Advance(25 * time.Hour)
	alice2 := w.browser(t)
	alice2.login("alice@example.org")
	afterExp := alice2.get("/account/tokens")
	checkPage(t, "tokens with expired entry", afterExp)
	alice2.mustContain(afterExp, "Town reader", "Expired")
}

func TestWebAPITokensValidationErrors(t *testing.T) {
	w := newWorld(t)
	otherNet, _ := w.env.Network(w.admin, "other", nil) // valid UUID where Alice is not a member
	alice := w.browser(t)
	alice.login("alice@example.org")
	form := alice.get("/account/tokens")

	cases := []struct {
		name      string
		vals      url.Values
		wantField string
	}{
		{
			name:      "empty name",
			vals:      url.Values{"name": {"   "}, "scopes": {"read"}, "expires_days": {"30"}},
			wantField: `href="#f-name"`,
		},
		{
			name:      "name over 80 chars",
			vals:      url.Values{"name": {strings.Repeat("a", 81)}, "scopes": {"read"}, "expires_days": {"30"}},
			wantField: `href="#f-name"`,
		},
		{
			name:      "no scopes selected",
			vals:      url.Values{"name": {"No scope"}, "expires_days": {"30"}},
			wantField: `href="#f-scopes"`,
		},
		{
			name:      "invalid scope admin",
			vals:      url.Values{"name": {"Bad scope"}, "scopes": {"admin"}, "expires_days": {"30"}},
			wantField: `href="#f-scopes"`,
		},
		{
			name:      "expiry zero",
			vals:      url.Values{"name": {"Zero expiry"}, "scopes": {"read"}, "expires_days": {"0"}},
			wantField: `href="#f-expires_days"`,
		},
		{
			name:      "expiry negative",
			vals:      url.Values{"name": {"Negative expiry"}, "scopes": {"read"}, "expires_days": {"-1"}},
			wantField: `href="#f-expires_days"`,
		},
		{
			name:      "expiry overflow",
			vals:      url.Values{"name": {"Overflow expiry"}, "scopes": {"read"}, "expires_days": {"99999999999999999999"}},
			wantField: `href="#f-expires_days"`,
		},
		{
			name:      "expiry 366",
			vals:      url.Values{"name": {"Too long"}, "scopes": {"read"}, "expires_days": {"366"}},
			wantField: `href="#f-expires_days"`,
		},
		{
			name:      "expiry non-numeric",
			vals:      url.Values{"name": {"Bad number"}, "scopes": {"read"}, "expires_days": {"soon"}},
			wantField: `href="#f-expires_days"`,
		},
		{
			name:      "malformed network id",
			vals:      url.Values{"name": {"Wrong net"}, "scopes": {"read"}, "network_id": {"not-a-member-net"}, "expires_days": {"30"}},
			wantField: `href="#f-network_id"`,
		},
		{
			name:      "valid uuid non-member network",
			vals:      url.Values{"name": {"Foreign net"}, "scopes": {"read"}, "network_id": {otherNet.ID}, "expires_days": {"30"}},
			wantField: `href="#f-network_id"`,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			resp := alice.post("/account/tokens", form, tc.vals)
			if resp.Status != http.StatusUnprocessableEntity {
				t.Fatalf("status = %d, want 422\n%s", resp.Status, snippet(resp.Body))
			}
			checkPage(t, "tokens validation "+tc.name, resp)
			alice.mustContain(resp, `id="error-summary"`, tc.wantField)
			if tc.wantField == `href="#f-scopes"` {
				alice.mustContain(resp, `<input type="checkbox" id="f-scopes"`)
			}
			if strings.Contains(resp.Body, "cir_") {
				t.Error("validation error response must never contain a token secret")
			}
		})
	}

	if got := testutil.Must(w.env.Svc.ListAPITokens(w.env.Ctx, w.alice)); len(got) != 0 {
		t.Fatalf("validation failures created %d token(s)", len(got))
	}
}

func TestWebAPITokensCSRFAndIsolation(t *testing.T) {
	w := newWorld(t)
	alice := w.browser(t)
	alice.login("alice@example.org")
	bob := w.browser(t)
	bob.login("bob@example.org")

	// Missing CSRF on create is refused (403).
	if p := alice.post("/account/tokens", nil, url.Values{
		"name": {"No CSRF"}, "scopes": {"read"}, "expires_days": {"30"},
	}); p.Status != http.StatusForbidden {
		t.Fatalf("create without CSRF status = %d, want 403", p.Status)
	}

	// Create a real token for Alice via service.
	raw, tok := testutil.Must2(w.env.Svc.CreateAPIToken(w.env.Ctx, w.alice, service.TokenInput{
		Name:   "Alice key",
		Scopes: []domain.Scope{domain.ScopeRead},
	}))

	// Missing CSRF on revoke is refused (403) and leaves token active.
	if p := alice.post("/account/tokens/"+tok.ID+"/revoke", nil, nil); p.Status != http.StatusForbidden {
		t.Fatalf("revoke without CSRF status = %d, want 403", p.Status)
	}
	if _, err := w.env.Svc.AuthenticateToken(w.env.Ctx, raw); err != nil {
		t.Fatalf("token revoked despite CSRF failure: %v", err)
	}

	// Cross-person revoke isolation: Bob gets 404 and Alice's token stays valid.
	bobPage := bob.get("/account/tokens")
	if p := bob.post("/account/tokens/"+tok.ID+"/revoke", bobPage, nil); p.Status != http.StatusNotFound {
		t.Fatalf("cross-person revoke status = %d, want 404", p.Status)
	}
	if _, err := w.env.Svc.AuthenticateToken(w.env.Ctx, raw); err != nil {
		t.Fatalf("Alice's token revoked by Bob: %v", err)
	}

	// SEC-024: malformed token ID returns 404.
	alicePage := alice.get("/account/tokens")
	for _, badID := range []string{"bad!id", "has spaces", strings.Repeat("x", 100)} {
		if p := alice.post("/account/tokens/"+url.PathEscape(badID)+"/revoke", alicePage, nil); p.Status != http.StatusNotFound {
			t.Errorf("malformed ID %q status = %d, want 404", badID, p.Status)
		}
	}

	// Double-revoke of the same token: first succeeds, second returns 404.
	if p := alice.post("/account/tokens/"+tok.ID+"/revoke", alicePage, nil); p.Status != http.StatusOK || p.URL != "/account/tokens" {
		t.Fatalf("first revoke landed at %d %s", p.Status, p.URL)
	}
	if p := alice.post("/account/tokens/"+tok.ID+"/revoke", alicePage, nil); p.Status != http.StatusNotFound {
		t.Fatalf("double-revoke status = %d, want 404", p.Status)
	}

	// SEC-008: forced password change redirects GET and POST /account/tokens to /account/password.
	tempPW := testutil.Must(w.env.Svc.AdminResetPassword(w.env.Ctx, w.admin, w.net.ID, w.bobM.ID, "temporary reset"))
	bobReset := w.browser(t)
	lf := bobReset.get("/login")
	pwPage := bobReset.post("/login", lf, url.Values{"login": {"bob@example.org"}, "password": {tempPW}})
	if pwPage.URL != "/account/password" {
		t.Fatalf("temp password login landed at %s, want /account/password", pwPage.URL)
	}
	if p := bobReset.get("/account/tokens"); p.URL != "/account/password" {
		t.Fatalf("GET /account/tokens with forced password change -> %s, want /account/password", p.URL)
	}
	if p := bobReset.post("/account/tokens", pwPage, url.Values{
		"name": {"Blocked"}, "scopes": {"read"}, "expires_days": {"30"},
	}); p.URL != "/account/password" {
		t.Fatalf("POST /account/tokens with forced password change -> %s, want /account/password", p.URL)
	}
}
