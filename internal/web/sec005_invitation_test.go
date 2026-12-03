package web

import (
	"net/url"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/djshellshoxxx/circula/internal/service"
	tu "github.com/djshellshoxxx/circula/internal/testutil"
	"github.com/djshellshoxxx/circula/internal/web/messages"
)

var hiddenValue = regexp.MustCompile(`name="(csrf|idem)" value="[^"]*"`)

// SEC-005: the page answering a join attempt with an unknown invitation token
// is identical (status, headings, message and form), apart from the token in
// the URL, to the one for a used, expired or revoked token.
func TestSEC005InvitationRefusalPagesIdentical(t *testing.T) {
	w := newWorld(t)
	e := w.env
	issue := func(ttl time.Duration) (string, string) {
		tok, inv := tu.Must2(e.Svc.CreateInvitation(e.Ctx, w.admin, w.net.ID, service.InviteInput{TTL: ttl}))
		return tok, inv.ID
	}
	used, _ := issue(0)
	e.Person("first@example.org")
	first := w.browser(t)
	home := first.login("first@example.org")
	if r := first.post("/join/"+used, home, url.Values{"display_name": {"First"}}); r.Status != 200 {
		t.Fatalf("first redemption: %d", r.Status)
	}
	expired, _ := issue(time.Minute)
	revoked, revID := issue(0)
	tu.Must(0, e.Svc.RevokeInvitation(e.Ctx, w.admin, w.net.ID, revID))
	e.Clock.Advance(2 * time.Minute)

	stranger := e.Person("stranger-Zq81canary@example.org")
	main := func(p *pg, token string) string {
		t.Helper()
		start, end := strings.Index(p.Body, "<main"), strings.Index(p.Body, "</main>")
		if start < 0 || end <= start {
			t.Fatal("response has no main content")
		}
		m := p.Body[start:end]
		// Forms carry their own csrf and idempotency tokens, and the path carries the token.
		m = hiddenValue.ReplaceAllString(m, `name="$1" value=""`)
		return strings.ReplaceAll(m, token, "TOKEN")
	}
	attempt := func(token string) (*pg, string) {
		b := w.browser(t)
		home := b.login("stranger-Zq81canary@example.org")
		p := b.post("/join/"+token, home, url.Values{"display_name": {"Stranger"}})
		return p, main(p, token)
	}
	unknown := "inv_Zq81canary-never-issued"
	ref, refMain := attempt(unknown)
	if ref.Status != 422 || !strings.Contains(ref.Body, messages.Text("join.invitation.invalid")) {
		t.Fatalf("unknown token: status %d, want 422 with the invitation message", ref.Status)
	}
	for name, tok := range map[string]string{"used": used, "expired": expired, "revoked": revoked} {
		p, m := attempt(tok)
		if p.Status != ref.Status {
			t.Errorf("%s token: status %d, unknown token: %d", name, p.Status, ref.Status)
		}
		if m != refMain {
			t.Errorf("%s token page differs from the unknown-token page", name)
		}
	}
	if ms := tu.Must(e.Svc.MyMemberships(e.Ctx, stranger)); len(ms) != 0 {
		t.Errorf("refused invitations created %d memberships", len(ms))
	}
}
