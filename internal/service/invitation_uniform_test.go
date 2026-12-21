package service_test

import (
	"testing"
	"time"

	"github.com/djshellshoxxx/circula/internal/domain"
	"github.com/djshellshoxxx/circula/internal/service"
	tu "github.com/djshellshoxxx/circula/internal/testutil"
)

// SEC-005: a stranger holding a token cannot tell why it fails. Unknown, used,
// expired and revoked tokens give the same code and the same message, so the
// answer does not reveal which invitations exist or what became of them.
func TestInvitationRefusalsAreIndistinguishable(t *testing.T) {
	w := newWorld(t, nil)
	stranger := w.Person("stranger@example.org")

	used, _ := tu.Must2(w.Svc.CreateInvitation(w.Ctx, w.admin, w.net.ID, service.InviteInput{}))
	tu.Must(w.Svc.RedeemInvitation(w.Ctx, w.Person("first@example.org"), used, "First"))
	revoked, revokedInv := tu.Must2(w.Svc.CreateInvitation(w.Ctx, w.admin, w.net.ID, service.InviteInput{}))
	tu.Must(0, w.Svc.RevokeInvitation(w.Ctx, w.admin, w.net.ID, revokedInv.ID))
	expired, _ := tu.Must2(w.Svc.CreateInvitation(w.Ctx, w.admin, w.net.ID, service.InviteInput{TTL: time.Hour}))
	w.Clock.Advance(2 * time.Hour)

	var want string
	for name, token := range map[string]string{"unknown": "inv_nope", "used": used, "revoked": revoked, "expired": expired} {
		_, err := w.Svc.RedeemInvitation(w.Ctx, stranger, token, "Stranger")
		wantCode(t, err, domain.ErrNotFound)
		if want == "" {
			want = err.Error()
		}
		if err.Error() != want {
			t.Errorf("%s token answers %q, others answer %q", name, err.Error(), want)
		}
	}
}
