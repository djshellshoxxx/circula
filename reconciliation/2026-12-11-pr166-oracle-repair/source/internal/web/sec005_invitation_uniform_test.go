package web

import (
	"encoding/xml"
	"html"
	"io"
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

// sec005EchoesToken exempts only the join form action and local authentication
// links emitted by join.html and join_anon.html. Count occurrences in the raw
// source of each lexical HTML token, so text, comments, attribute names and
// other attributes remain checked even when an allowed URL is on the same tag.
// The decoder is only a locator: no HTML is rewritten or normalized here.
func sec005EchoesToken(p *pg, tok string) bool {
	dec := xml.NewDecoder(strings.NewReader(p.Body))
	dec.Strict = false
	dec.Entity = xml.HTMLEntity
	rawText := ""
	for {
		start := dec.InputOffset()
		token, err := dec.RawToken()
		end := dec.InputOffset()
		source := p.Body[start:end]
		raw := html.UnescapeString(source)
		exempt := 0
		switch element := token.(type) {
		case xml.StartElement:
			name := strings.ToLower(element.Name.Local)
			if rawText == "" && element.Name.Space == "" {
				for _, attr := range element.Attr {
					if sec005AllowedTokenURL(name, attr, tok) {
						// Duplicate attributes are ambiguous in HTML; exempt none.
						count := 0
						for _, other := range element.Attr {
							if strings.EqualFold(other.Name.Local, attr.Name.Local) {
								count++
							}
						}
						if count == 1 {
							exempt++
						}
					}
				}
			}
			if rawText == "" {
				switch name {
				case "script", "style", "textarea", "title", "xmp", "iframe", "noembed", "noframes", "noscript", "plaintext":
					rawText = name
				}
			}
		case xml.EndElement:
			// XML synthesizes an empty-span end token for <script/>, whereas
			// HTML keeps that raw-text element open. Prefixed names such as
			// </x:script> also do not close an HTML script element.
			if rawText != "plaintext" && end > start && strings.HasPrefix(source, "</") &&
				element.Name.Space == "" && strings.EqualFold(element.Name.Local, rawText) {
				rawText = ""
			}
		}
		if strings.Count(raw, tok) > exempt {
			return true
		}
		if err == io.EOF {
			return false
		}
		if err != nil {
			// An unparsed suffix must never make an echo disappear.
			return true
		}
	}
}

func sec005AllowedTokenURL(tag string, attr xml.Attr, tok string) bool {
	if attr.Name.Space != "" {
		return false
	}
	name := strings.ToLower(attr.Name.Local)
	if tag == "form" && name == "action" {
		return attr.Value == "/join/"+tok
	}
	if tag == "a" && name == "href" {
		for _, next := range sec005Next(tok) {
			if attr.Value == "/login?next="+next || attr.Value == "/register?next="+next {
				return true
			}
		}
	}
	return false
}

func TestSEC005EchoesTokenContexts(t *testing.T) {
	const tok = "inv_test-token"
	join := "/join/" + tok
	next := sec005Next(tok)[0]
	for _, tc := range []struct {
		name string
		body string
		want bool
	}{
		{"no token", `<p>Invitation unavailable</p>`, false},
		{"form action", `<form method="post" action="` + join + `" novalidate><input required></form>`, false},
		{"login next", `<a class="btn" href="/login?next=` + next + `">Sign in</a>`, false},
		{"register next lowercase escapes", `<a href="/register?next=` + sec005Next(tok)[1] + `">Register</a>`, false},
		{"visible join URL", `<p>` + join + `</p>`, true},
		{"visible encoded next", `<p>` + next + `</p>`, true},
		{"visible link label", `<a href="/login?next=` + next + `">` + join + `</a>`, true},
		{"comment", `<!-- <form action="` + join + `"> -->`, true},
		{"other attribute", `<form action="` + join + `" title="` + join + `"></form>`, true},
		{"attribute contains fake form", `<div title='form action="` + join + `"'></div>`, true},
		{"wrong tag", `<div action="` + join + `"></div>`, true},
		{"join href", `<a href="` + join + `">Join</a>`, true},
		{"offsite next", `<a href="https://example.org/login?next=` + next + `">Sign in</a>`, true},
		{"network-path next", `<a href="//example.org/login?next=` + next + `">Sign in</a>`, true},
		{"offsite action", `<form action="https://example.org` + join + `"></form>`, true},
		{"extra query", `<a href="/login?next=` + next + `&amp;debug=` + tok + `">Sign in</a>`, true},
		{"duplicate action", `<form action="` + join + `" action="` + join + `"></form>`, true},
		{"script fake form", `<script><form action="` + join + `"></form></script>`, true},
		{"script prefixed close", `<script></x:script><form action="` + join + `"></form></script>`, true},
		{"script self-closing flag", `<script/><form action="` + join + `"></form></script>`, true},
		{"script actual close", `<script></script><form action="` + join + `"></form>`, false},
		{"style prefixed close", `<style></x:style><a href="/login?next=` + next + `">Sign in</a></style>`, true},
		{"style self-closing flag", `<style/><a href="/login?next=` + next + `">Sign in</a></style>`, true},
		{"textarea fake link", `<textarea><a href="/login?next=` + next + `">Sign in</a></textarea>`, true},
		{"textarea prefixed close", `<textarea></x:textarea><a href="/login?next=` + next + `">Sign in</a></textarea>`, true},
		{"textarea self-closing flag", `<textarea/><a href="/login?next=` + next + `">Sign in</a></textarea>`, true},
		{"noscript fake link", `<noscript><a href="/login?next=` + next + `">Sign in</a></noscript>`, true},
		{"escaped text", `&lt;form action=&quot;` + join + `&quot;&gt;`, true},
		{"numeric entity in text", `<p>inv_&#116;est-token</p>`, true},
		{"malformed suffix", `<form action="` + join + `"></form><`, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := sec005EchoesToken(&pg{Body: tc.body}, tok); got != tc.want {
				t.Errorf("sec005EchoesToken() = %v, want %v; body %s", got, tc.want, tc.body)
			}
		})
	}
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
