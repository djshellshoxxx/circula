package service_test

import (
	"errors"
	"strings"
	"testing"
	"time"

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
// unusable state an invitation can be in: used, revoked, expired, and used
// before it expired. It advances the clock past the short-lived ones, so call
// it once per world.
func sec005Tokens(t *testing.T, w *world) []sec005Token {
	t.Helper()
	short := service.InviteInput{TTL: time.Hour}

	used, _ := tu.Must2(w.Svc.CreateInvitation(w.Ctx, w.admin, w.net.ID, service.InviteInput{}))
	tu.Must(w.Svc.RedeemInvitation(w.Ctx, w.Person("redeemer-used@example.org"), used, "Redeemer"))

	revoked, revokedInv := tu.Must2(w.Svc.CreateInvitation(w.Ctx, w.admin, w.net.ID, service.InviteInput{}))
	if err := w.Svc.RevokeInvitation(w.Ctx, w.admin, w.net.ID, revokedInv.ID); err != nil {
		t.Fatal(err)
	}

	expired, _ := tu.Must2(w.Svc.CreateInvitation(w.Ctx, w.admin, w.net.ID, short))

	usedThenExpired, _ := tu.Must2(w.Svc.CreateInvitation(w.Ctx, w.admin, w.net.ID, short))
	tu.Must(w.Svc.RedeemInvitation(w.Ctx, w.Person("redeemer-late@example.org"), usedThenExpired, "Redeemer"))

	w.Clock.Advance(2 * time.Hour) // past the one-hour tokens, well inside the seven-day ones

	return []sec005Token{
		{"unknown", "inv_" + strings.Repeat("Zq3-", 10) + "Zq3"},
		{"malformed", "not-an-invitation"},
		{"used", used},
		{"revoked", revoked},
		{"expired", expired},
		{"used-then-expired", usedThenExpired},
	}
}

// SEC-005: an unknown invitation token and a used (or expired or revoked) one
// are refused with the same error, so an outsider cannot tell which tokens
// exist. The service is the source of the refusal for the web page and the API,
// which map it without looking at the invitation state.
func TestSEC005InvitationRefusalIsUniformInService(t *testing.T) {
	w := newWorld(t, nil)
	tokens := sec005Tokens(t, w)
	outsider := w.Person("outsider@example.org")

	refusal := func(t *testing.T, tok string) *domain.Error {
		t.Helper()
		_, err := w.Svc.RedeemInvitationTerms(w.Ctx, outsider, tok, "Outsider", 0)
		var de *domain.Error
		if !errors.As(err, &de) {
			t.Fatalf("redeeming %q: err = %v, want a *domain.Error refusal", tok, err)
		}
		return de
	}
	want := refusal(t, tokens[0].token)
	if want.Code != domain.CodeNotFound {
		t.Fatalf("unknown token code = %q, want %q", want.Code, domain.CodeNotFound)
	}
	// The wording must not say which state the token is in.
	for _, word := range []string{"used", "expired", "revoked", "redeemed", "consumed"} {
		if strings.Contains(strings.ToLower(want.Error()), word) {
			t.Errorf("refusal %q names a token state (%q)", want.Error(), word)
		}
	}

	for _, tc := range tokens {
		t.Run(tc.state, func(t *testing.T) {
			got := refusal(t, tc.token)
			if got.Code != want.Code || got.Msg != want.Msg || got.Error() != want.Error() {
				t.Errorf("%s token refused as %q (code %q), unknown token as %q (code %q)", tc.state, got.Error(), got.Code, want.Error(), want.Code)
			}
			if len(got.Fields) != len(want.Fields) || len(got.Blockers) != len(want.Blockers) {
				t.Errorf("%s token refusal carries different details: fields %v blockers %v", tc.state, got.Fields, got.Blockers)
			}
			if strings.Contains(got.Error(), tc.token) {
				t.Errorf("refusal echoes the token: %q", got.Error())
			}

			// The terms lookup behind the join page refuses the same way.
			terms, err := w.Svc.InvitationTerms(w.Ctx, tc.token)
			if terms != nil {
				t.Errorf("%s token showed terms %+v", tc.state, terms)
			}
			var de *domain.Error
			if !errors.As(err, &de) || de.Code != want.Code || de.Error() != want.Error() {
				t.Errorf("%s token terms lookup err = %v, want %q", tc.state, err, want.Error())
			}
		})
	}

	// No refusal admitted the outsider.
	if ms := tu.Must(w.Svc.MyMemberships(w.Ctx, outsider)); len(ms) != 0 {
		t.Fatalf("refused redemptions created %d membership(s)", len(ms))
	}
}
