package service_test

import (
	"testing"
	"time"

	"github.com/djshellshoxxx/circula/internal/domain"
	"github.com/djshellshoxxx/circula/internal/service"
	tu "github.com/djshellshoxxx/circula/internal/testutil"
)

// SEC-005: an unknown invitation token and an unusable one (already used,
// expired, revoked) are refused with the same error code, message and detail,
// from both the redeem path and the pre-join terms lookup, so a caller cannot
// learn whether a token ever existed.
func TestSEC005UnknownAndUsedInvitationAnswerIdentically(t *testing.T) {
	w := newWorld(t, nil)
	issue := func(ttl time.Duration) (string, *domain.Invitation) {
		tok, inv := tu.Must2(w.Svc.CreateInvitation(w.Ctx, w.admin, w.net.ID, service.InviteInput{TTL: ttl}))
		return tok, inv
	}
	used, _ := issue(0)
	first := w.Person("first-Zq81canary@example.org")
	tu.Must(w.Svc.RedeemInvitation(w.Ctx, first, used, "First"))
	expired, _ := issue(time.Minute)
	revoked, revInv := issue(0)
	tu.Must(0, w.Svc.RevokeInvitation(w.Ctx, w.admin, w.net.ID, revInv.ID))
	w.Clock.Advance(2 * time.Minute)

	tokens := []struct{ name, token string }{
		{"unknown", "inv_Zq81canary-never-issued"},
		{"already used", used},
		{"expired", expired},
		{"revoked", revoked},
	}
	stranger := w.Person("stranger@example.org")
	var wantMsg string
	for _, c := range tokens {
		t.Run(c.name, func(t *testing.T) {
			_, err := w.Svc.RedeemInvitation(w.Ctx, stranger, c.token, "Stranger")
			wantCode(t, err, domain.ErrNotFound)
			_, terr := w.Svc.InvitationTerms(w.Ctx, c.token)
			wantCode(t, terr, domain.ErrNotFound)
			if terr.Error() != err.Error() {
				t.Errorf("terms lookup says %q, redeem says %q", terr, err)
			}
			if wantMsg == "" {
				wantMsg = err.Error()
			}
			if err.Error() != wantMsg {
				t.Errorf("%s token: %q, unknown token: %q", c.name, err.Error(), wantMsg)
			}
		})
	}
	if ms := tu.Must(w.Svc.MyMemberships(w.Ctx, stranger)); len(ms) != 0 {
		t.Errorf("a refused invitation created %d memberships", len(ms))
	}
}
