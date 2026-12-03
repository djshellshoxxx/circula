package web

import (
	"strings"
	"testing"

	"github.com/djshellshoxxx/circula/internal/domain"
	"github.com/djshellshoxxx/circula/internal/web/messages"
)

// PER-021: the listings, inbox and administration empty states each explain
// what will appear and give a next action: a link, or the form on the same page.
func TestListingsInboxAndAdminEmptyStatesOfferNextAction(t *testing.T) {
	w := newWorld(t)
	other, _ := w.env.Network(w.env.Person("admin2@example.org"), "quiet", func(p *domain.Policy) { p.InactivityDays = 60 })
	_ = other
	adm := w.browser(t)
	adm.login("admin@example.org")
	mem := w.browser(t)
	mem.login("alice@example.org")
	base := w.base()

	main := func(p *pg) string {
		t.Helper()
		if p.Status != 200 {
			t.Fatalf("status %d for %s: %s", p.Status, p.URL, snippet(p.Body))
		}
		i, j := strings.Index(p.Body, "<main"), strings.Index(p.Body, "</main>")
		if i < 0 || j < i {
			t.Fatal("no main content")
		}
		return p.Body[i:j]
	}
	explains := func(name, body, text string) {
		t.Helper()
		if !strings.Contains(body, text) {
			t.Errorf("%s: explanation %q missing", name, text)
		}
	}
	link := func(name, body, href, label string) {
		t.Helper()
		if !strings.Contains(body, `href="`+href+`">`+label+"</a>") {
			t.Errorf("%s: next-action link %s %q missing", name, href, label)
		}
	}
	form := func(name, body, action, button string) {
		t.Helper()
		if !strings.Contains(body, `action="`+action+`"`) || !strings.Contains(body, ">"+button+"</button>") {
			t.Errorf("%s: next-action form %s %q missing", name, action, button)
		}
	}

	list := main(mem.get(base + "/listings?q=zzz-nothing"))
	explains("listings", list, messages.Text("listing.empty"))
	link("listings", list, base+"/listings/new", messages.Text("listing.publish_first"))

	inbox := main(mem.get(base + "/inbox?show=unread"))
	explains("inbox", inbox, messages.Text("inbox.empty"))
	link("inbox", inbox, base+"/", messages.Text("inbox.to_overview"))

	members := main(adm.get(base + "/admin/members?status=suspended"))
	explains("admin members", members, messages.Text("admin.members.empty"))
	link("admin members", members, base+"/admin/members", messages.Text("admin.members.show_all"))

	audit := main(adm.get(base + "/admin/audit?action=zzz.nothing"))
	explains("admin audit", audit, messages.Text("admin.audit.empty"))
	link("admin audit", audit, base+"/admin/audit", messages.Text("admin.audit.show_all"))

	adjust := main(adm.get(base + "/admin/adjustments/pending"))
	explains("admin adjustments", adjust, messages.Text("admin.adjust.empty"))
	link("admin adjustments", adjust, base+"/admin/adjust", messages.Text("admin.adjust.make"))

	// The invitation and announcement lists are created by the form on the same page.
	q := w.browser(t)
	q.login("admin2@example.org") // the quiet network has issued no invitation
	invites := main(q.get("/n/quiet/admin/invitations"))
	explains("admin invitations", invites, messages.Text("admin.invitations.empty"))
	form("admin invitations", invites, "/n/quiet/admin/invitations", messages.Text("admin.invitations.create"))
	news := main(adm.get(base + "/admin/announcements"))
	explains("admin announcements", news, messages.Text("admin.announcements.empty"))
	form("admin announcements", news, base+"/admin/announcements", messages.Text("admin.announcements.publish"))

	// A network with an inactivity rule and no inactive member: the page links back to the member list.
	inactive := main(q.get("/n/quiet/admin/inactive"))
	explains("admin inactive", inactive, messages.Text("admin.inactive.empty"))
	link("admin inactive", inactive, "/n/quiet/admin/members", messages.Text("admin.inactive.back"))
}
