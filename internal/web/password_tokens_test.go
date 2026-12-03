package web

import (
	"net/url"
	"strings"
	"testing"

	"github.com/djshellshoxxx/circula/internal/domain"
	"github.com/djshellshoxxx/circula/internal/service"
	"github.com/djshellshoxxx/circula/internal/testutil"
)

const zqWebPW = "Zq81canary web passphrase"

func (w *world) aliceTokens(t *testing.T, n int) []string {
	t.Helper()
	var out []string
	for i := 0; i < n; i++ {
		raw, _ := testutil.Must2(w.env.Svc.CreateAPIToken(w.env.Ctx, w.alice, service.TokenInput{
			Name: "t" + string(rune('a'+i)), Scopes: []domain.Scope{domain.ScopeRead}}))
		out = append(out, raw)
	}
	return out
}

// API-067a: the form offers "Keep my API tokens", unticked by default, with the
// label tied to the checkbox.
func TestPasswordFormOffersKeepTokensUnticked(t *testing.T) {
	w := newWorld(t)
	b := w.browser(t)
	b.login("alice@example.org")
	p := b.get("/account/password")
	b.mustContain(p, `<label for="f-keep_tokens"><input type="checkbox" id="f-keep_tokens" name="keep_tokens" value="1"`, "Keep my API tokens")
	if strings.Contains(p.Body, `name="keep_tokens" value="1" checked`) {
		t.Error("keep_tokens is ticked by default")
	}
}

// API-067a: unticked revokes every token and the landing page states the count
// (zero included); sessions are revoked as before.
func TestPasswordChangeRevokesTokensAndShowsCount(t *testing.T) {
	for _, tc := range []struct {
		tokens int
		want   string
	}{
		{0, "0 API tokens were revoked."},
		{1, "1 API token was revoked."},
		{3, "3 API tokens were revoked."},
	} {
		w := newWorld(t)
		toks := w.aliceTokens(t, tc.tokens)
		a, other := w.browser(t), w.browser(t)
		a.login("alice@example.org")
		other.login("alice@example.org")
		p := a.post("/account/password", a.get("/account/password"), url.Values{
			"current_password": {testPW}, "password": {zqWebPW}, "password2": {zqWebPW}})
		if p.URL != "/login" {
			t.Fatalf("landed on %s (%d)", p.URL, p.Status)
		}
		a.mustContain(p, "Password changed", tc.want)
		for _, tok := range toks {
			if _, err := w.env.Svc.AuthenticateToken(w.env.Ctx, tok); err == nil {
				t.Error("token survived an unticked password change")
			}
		}
		if o := other.get(w.base()); o.URL != "/login" {
			t.Error("another session survived")
		}
	}
}

// API-067a: ticking the box keeps the tokens, says so, and still revokes sessions.
func TestPasswordChangeKeepTokens(t *testing.T) {
	w := newWorld(t)
	toks := w.aliceTokens(t, 2)
	a, other := w.browser(t), w.browser(t)
	a.login("alice@example.org")
	other.login("alice@example.org")
	p := a.post("/account/password", a.get("/account/password"), url.Values{
		"current_password": {testPW}, "password": {zqWebPW}, "password2": {zqWebPW}, "keep_tokens": {"1"}})
	if p.URL != "/login" {
		t.Fatalf("landed on %s (%d)", p.URL, p.Status)
	}
	a.mustContain(p, "Password changed", "Your API tokens were kept.")
	if strings.Contains(p.Body, "revoked") {
		t.Error("kept-tokens page claims a revocation")
	}
	for _, tok := range toks {
		testutil.Must(w.env.Svc.AuthenticateToken(w.env.Ctx, tok))
	}
	if o := other.get(w.base()); o.URL != "/login" {
		t.Error("another session survived")
	}
}

// A refused change (wrong current password) revokes nothing and keeps the
// person's choice in the re-rendered form.
func TestPasswordChangeRefusedRevokesNothing(t *testing.T) {
	w := newWorld(t)
	toks := w.aliceTokens(t, 1)
	a := w.browser(t)
	a.login("alice@example.org")
	p := a.post("/account/password", a.get("/account/password"), url.Values{
		"current_password": {"Zq81canary wrong"}, "password": {zqWebPW}, "password2": {zqWebPW}, "keep_tokens": {"1"}})
	a.mustContain(p, "Current password: not correct")
	if !strings.Contains(p.Body, `value="1" checked`) {
		t.Error("the keep_tokens choice was lost on re-render")
	}
	testutil.Must(w.env.Svc.AuthenticateToken(w.env.Ctx, toks[0]))
	if q := a.get(w.base()); q.URL == "/login" {
		t.Error("a refused change ended the session")
	}
}
