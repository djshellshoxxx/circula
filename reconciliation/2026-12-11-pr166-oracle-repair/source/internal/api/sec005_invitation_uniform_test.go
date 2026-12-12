package api_test

import (
	"net/http"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/djshellshoxxx/circula/internal/api"
	"github.com/djshellshoxxx/circula/internal/domain"
	"github.com/djshellshoxxx/circula/internal/service"
	tu "github.com/djshellshoxxx/circula/internal/testutil"
)

// sec005Token is one invitation state and the token that is in that state.
type sec005Token struct {
	state string
	token string
}

// sec005Tokens builds an unknown token, a malformed one and one token for each
// unusable state an invitation can be in. It advances the clock past the
// short-lived ones, so call it once per world and issue API tokens afterwards.
func sec005Tokens(t *testing.T, w *world) []sec005Token {
	t.Helper()
	svc, ctx := w.env.Svc, w.env.Ctx
	short := service.InviteInput{TTL: time.Hour}

	used, _ := tu.Must2(svc.CreateInvitation(ctx, w.admin, w.net.ID, service.InviteInput{}))
	tu.Must(svc.RedeemInvitation(ctx, w.env.Person("redeemer-used"), used, "Redeemer"))

	revoked, revokedInv := tu.Must2(svc.CreateInvitation(ctx, w.admin, w.net.ID, service.InviteInput{}))
	if err := svc.RevokeInvitation(ctx, w.admin, w.net.ID, revokedInv.ID); err != nil {
		t.Fatal(err)
	}

	expired, _ := tu.Must2(svc.CreateInvitation(ctx, w.admin, w.net.ID, short))

	usedThenExpired, _ := tu.Must2(svc.CreateInvitation(ctx, w.admin, w.net.ID, short))
	tu.Must(svc.RedeemInvitation(ctx, w.env.Person("redeemer-late"), usedThenExpired, "Redeemer"))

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

var sec005RequestID = regexp.MustCompile(`"request_id":"[^"]*"`)

// sec005EchoesToken checks the raw problem document before masking can erase
// an echo. A malformed token is the caller's own text and remains exempt.
func sec005EchoesToken(body, tok string) bool {
	return strings.HasPrefix(tok, "inv_") && strings.Contains(body, tok)
}

func TestSEC005EchoesTokenRawProblem(t *testing.T) {
	const unknown = "inv_unknown-test"
	const used = "inv_used-test"
	for _, tc := range []struct {
		name  string
		token string
		body  string
		want  bool
	}{
		{"unknown baseline echo", unknown, `{"instance":"/invitations/` + unknown + `/accept"}`, true},
		{"used echo", used, `{"detail":"` + used + `"}`, true},
		{"redacted", unknown, `{"instance":"/invitations/inv_REDACTED/accept"}`, false},
		{"no echo", used, `{"title":"Not found"}`, false},
		{"malformed caller text", "not-an-invitation", `{"instance":"/invitations/not-an-invitation/accept"}`, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := sec005EchoesToken(tc.body, tc.token); got != tc.want {
				t.Errorf("sec005EchoesToken() = %v, want %v", got, tc.want)
			}
		})
	}

	// An echo confined to the unknown baseline is still a failure, even though
	// every non-baseline response is already redacted.
	if !sec005EchoesToken(`{"instance":"/invitations/`+unknown+`/accept"}`, unknown) ||
		sec005EchoesToken(`{"instance":"/invitations/inv_REDACTED/accept"}`, used) {
		t.Error("baseline-only token echo was not distinguished from a redacted refusal")
	}
}

// SEC-005: the accept endpoint answers an unknown invitation token and a used,
// revoked or expired one with the same status, problem code, title, detail and
// body, so a caller with a valid API token cannot tell which tokens exist, and
// the problem document never carries the token.
func TestSEC005InvitationRefusalIsUniformInAPI(t *testing.T) {
	w := newWorld(t)
	t.Cleanup(func() { api.CloseHandler(w.h) })
	tokens := sec005Tokens(t, w)
	outsider := w.env.Person("outsider")
	outsiderT := w.token(outsider, domain.ScopeRead, domain.ScopeWrite)

	accept := func(tok string) statusBody {
		t.Helper()
		r := w.post(outsiderT, "/invitations/"+tok+"/accept", m{"display_name": "Outsider"}, w.key())
		body := r.Body.String()
		// Every response, including the unknown baseline, is checked here before
		// any normalization used for the uniformity comparison.
		if sec005EchoesToken(body, tok) {
			t.Errorf("invitation refusal echoes the token: %s", body)
		}
		return statusBody{status: r.Code, header: r.Header(), body: body, p: decode[problem](t, r)}
	}
	// mask removes what may differ between two refusals of the same kind: the
	// request id, and the caller's own token in the instance path.
	mask := func(body, tok string) string {
		body = sec005RequestID.ReplaceAllString(body, `"request_id":"{id}"`)
		body = strings.ReplaceAll(body, "inv_REDACTED", "{token}")
		return strings.ReplaceAll(body, tok, "{token}")
	}

	want := accept(tokens[0].token)
	if want.status != 404 || want.p.Code != "not-found" {
		t.Fatalf("unknown token: status %d code %q, want 404 not-found; body %s", want.status, want.p.Code, want.body)
	}
	for _, word := range []string{"used", "expired", "revoked", "redeemed", "consumed"} {
		if strings.Contains(strings.ToLower(want.p.Title+" "+want.p.Detail), word) {
			t.Errorf("refusal %q / %q names a token state (%q)", want.p.Title, want.p.Detail, word)
		}
	}

	for _, tc := range tokens[1:] {
		t.Run(tc.state, func(t *testing.T) {
			got := accept(tc.token)
			if got.status != want.status || got.p.Code != want.p.Code || got.p.Type != want.p.Type {
				t.Errorf("%s token: status %d code %q, unknown token: status %d code %q", tc.state, got.status, got.p.Code, want.status, want.p.Code)
			}
			if got.p.Title != want.p.Title || got.p.Detail != want.p.Detail {
				t.Errorf("%s token: title %q detail %q, unknown token: title %q detail %q", tc.state, got.p.Title, got.p.Detail, want.p.Title, want.p.Detail)
			}
			if mask(got.body, tc.token) != mask(want.body, tokens[0].token) {
				t.Errorf("%s token body differs from the unknown token body\n got: %s\nwant: %s", tc.state, got.body, want.body)
			}
			for _, h := range []string{"Content-Type", "Cache-Control", "Retry-After", "Location", "WWW-Authenticate"} {
				if got.header.Get(h) != want.header.Get(h) {
					t.Errorf("%s token header %s = %q, unknown token %q", tc.state, h, got.header.Get(h), want.header.Get(h))
				}
			}
		})
	}

	// No refusal admitted the outsider.
	if ms := tu.Must(w.env.Svc.MyMemberships(w.env.Ctx, outsider)); len(ms) != 0 {
		t.Fatalf("refused invitation accepts created %d membership(s)", len(ms))
	}
}

// statusBody is one refusal as the caller sees it.
type statusBody struct {
	status int
	header http.Header
	body   string
	p      problem
}
