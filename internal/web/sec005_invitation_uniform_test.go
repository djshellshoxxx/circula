package web

import (
	"html"
	"net/url"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/djshellshoxxx/circula/internal/service"
	tu "github.com/djshellshoxxx/circula/internal/testutil"
	"github.com/djshellshoxxx/circula/internal/web/messages"
)

// sec005Token is one invitation state and the token that is in that state.
type sec005Token struct {
	state string
	token string
}

// sec005Tokens builds an unknown token, a malformed one and one token for each
// unusable state an invitation can be in. It advances the clock past the
// short-lived ones, so call it once per world and sign in afterwards.
func sec005Tokens(t *testing.T, w *world) []sec005Token {
	t.Helper()
	svc, ctx := w.env.Svc, w.env.Ctx
	short := service.InviteInput{TTL: time.Hour}

	used, _ := tu.Must2(svc.CreateInvitation(ctx, w.admin, w.net.ID, service.InviteInput{}))
	tu.Must(svc.RedeemInvitation(ctx, w.env.Person("redeemer-used@example.org"), used, "Redeemer"))

	revoked, revokedInv := tu.Must2(svc.CreateInvitation(ctx, w.admin, w.net.ID, service.InviteInput{}))
	if err := svc.RevokeInvitation(ctx, w.admin, w.net.ID, revokedInv.ID); err != nil {
		t.Fatal(err)
	}

	expired, _ := tu.Must2(svc.CreateInvitation(ctx, w.admin, w.net.ID, short))

	usedThenExpired, _ := tu.Must2(svc.CreateInvitation(ctx, w.admin, w.net.ID, short))
	tu.Must(svc.RedeemInvitation(ctx, w.env.Person("redeemer-late@example.org"), usedThenExpired, "Redeemer"))

	w.env.Clock.Advance(2 * time.Hour) // past the one-hour tokens, well inside the seven-day ones

	return []sec005Token{
		{"unknown", "inv_" + strings.Repeat("Zq3-", 10) + "Zq3"},
		{"malformed", "not-an-invitation"},
		{"used", used},
		{"revoked", revoked},
		{"expired", expired},
		{"used-then-expired", usedThenExpired},
	}
}

// sec005RefRe is the per-request reference printed in every page footer.
var sec005RefRe = regexp.MustCompile(`Reference <code>[0-9a-f]+</code>`)

// sec005Next is the token's place in a next= query, as the page writes it.
func sec005Next(tok string) []string {
	esc := url.QueryEscape("/join/" + tok)
	return []string{esc, strings.ReplaceAll(esc, "%2F", "%2f")}
}

// sec005Shape is what a person sees of a page once the token, and the
// per-render values that depend on the session or the request, are masked out.
func sec005Shape(p *pg, tok string) string {
	body := csrfRe.ReplaceAllString(p.Body, `name="csrf" value="{csrf}"`)
	body = idemRe.ReplaceAllString(body, `name="idem" value="{idem}"`)
	body = sec005RefRe.ReplaceAllString(body, "Reference <code>{ref}</code>")
	for _, n := range sec005Next(tok) {
		body = strings.ReplaceAll(body, n, "{next}")
	}
	return strings.ReplaceAll(body, tok, "{token}")
}

// sec005EchoesToken reports whether the page repeats the token anywhere other
// than in the join form's own action or next link, which are the caller's own
// URL.
func sec005EchoesToken(p *pg, tok string) bool {
	body := p.Body
	for _, n := range sec005Next(tok) {
		body = strings.ReplaceAll(body, n, "")
	}
	body = strings.ReplaceAll(body, "/join/"+tok, "")
	return strings.Contains(html.UnescapeString(body), tok)
}

// SEC-005: the public invitation link answers an unknown token and a used,
// revoked or expired one with the same status, the same message and the same
// page, so an outsider cannot tell which tokens exist. The page may repeat the
// caller's own token in the form action, and nowhere else.
func TestSEC005InvitationRefusalIsUniformInWeb(t *testing.T) {
	w := newWorld(t)
	tokens := sec005Tokens(t, w)
	outsider := w.env.Person("outsider@example.org")

	anon := w.browser(t)
	b := w.browser(t)
	b.login("outsider@example.org")

	compare := func(t *testing.T, name string, fetch func(tok string) *pg) {
		t.Helper()
		ref := tokens[0]
		want := fetch(ref.token)
		wantShape := sec005Shape(want, ref.token)
		for _, tc := range tokens[1:] {
			got := fetch(tc.token)
			if got.Status != want.Status {
				t.Errorf("%s: %s token status %d, unknown token status %d", name, tc.state, got.Status, want.Status)
			}
			for _, h := range []string{"Content-Type", "Cache-Control", "Location", "Retry-After", "Referrer-Policy", "X-Robots-Tag"} {
				if got.Header.Get(h) != want.Header.Get(h) {
					t.Errorf("%s: %s token header %s = %q, unknown token %q", name, tc.state, h, got.Header.Get(h), want.Header.Get(h))
				}
			}
			if shape := sec005Shape(got, tc.token); shape != wantShape {
				t.Errorf("%s: %s token page differs from the unknown token page\n got: %s\nwant: %s", name, tc.state, snippet(shape), snippet(wantShape))
			}
			if sec005EchoesToken(got, tc.token) {
				t.Errorf("%s: %s token page repeats the token outside the form action", name, tc.state)
			}
		}
		if sec005EchoesToken(want, ref.token) {
			t.Errorf("%s: unknown token page repeats the token outside the form action", name)
		}
	}

	t.Run("anonymous page", func(t *testing.T) {
		compare(t, "GET /join/{token} signed out", func(tok string) *pg { return anon.get("/join/" + tok) })
	})
	t.Run("signed-in page", func(t *testing.T) {
		compare(t, "GET /join/{token}", func(tok string) *pg { return b.get("/join/" + tok) })
	})
	t.Run("accepting", func(t *testing.T) {
		want := messages.Text("join.invitation.invalid")
		compare(t, "POST /join/{token}", func(tok string) *pg {
			form := b.get("/join/" + tok)
			p := b.post("/join/"+tok, form, url.Values{"display_name": {"Outsider"}})
			if p.Status != 422 {
				t.Errorf("POST /join/{token}: status %d, want 422", p.Status)
			}
			if !strings.Contains(html.UnescapeString(p.Body), want) {
				t.Errorf("POST /join/{token}: page lacks the generic refusal %q\n%s", want, snippet(p.Body))
			}
			return p
		})
	})

	// No refusal admitted the outsider.
	if ms := tu.Must(w.env.Svc.MyMemberships(w.env.Ctx, outsider)); len(ms) != 0 {
		t.Fatalf("refused invitation links created %d membership(s)", len(ms))
	}
}
