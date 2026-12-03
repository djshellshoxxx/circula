package web

import (
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/djshellshoxxx/circula/internal/domain"
	"github.com/djshellshoxxx/circula/internal/service"
	"github.com/djshellshoxxx/circula/internal/testutil"
)

// SEC-013: the history page is read only, admin only, and per network.
func TestBreakGlassPage(t *testing.T) {
	w := newWorld(t)
	b := w.base()
	sys := domain.SystemActor("t")
	pending, code := testutil.OpenPendingBreakGlass(t, w.env.Ctx, w.env.Svc, "town", "restore after disk fault", time.Hour)

	adm := w.browser(t)
	adm.login("admin@example.org")
	// DEC-014 two-person rule: a pending session says it waits for the second operator.
	p := adm.get(b + "/admin/break-glass")
	adm.mustContain(p, "Operator access", "Olga", "Second operator", "Sam Second", "restore after disk fault",
		"gives no access until the second staff member confirms", ">waiting for the second operator<", ">Not confirmed<")
	testutil.Must(w.env.Svc.ConfirmBreakGlass(w.env.Ctx, sys, service.ConfirmBreakGlassInput{SessionID: pending.ID,
		Operator: testutil.BreakGlassSecondOperator, Password: testutil.BreakGlassSecondOperatorPassword, Code: code}))
	p = adm.get(b + "/admin/break-glass")
	adm.mustContain(p, `<td data-label="Status">open</td>`, `<th scope="col">Confirmed</th>`)
	if strings.Contains(p.Body, ">Not confirmed<") {
		t.Error("a confirmed session is shown as not confirmed")
	}
	adm.mustContain(adm.get(b+"/admin"), "Operator access")
	// No way to change anything from the page.
	if strings.Contains(p.Body, "<form") && strings.Contains(p.Body, `action="/n/town/admin/break-glass`) {
		t.Error("the page offers a form")
	}
	if r := adm.post(b+"/admin/break-glass", p, nil); r.Status == 200 {
		t.Errorf("POST accepted: %d", r.Status)
	}
	// After expiry the page says so, without any job having run.
	w.env.Clock.Advance(2 * time.Hour)
	adm.mustContain(adm.get(b+"/admin/break-glass"), "expired")

	al := w.browser(t)
	al.login("alice@example.org")
	if r := al.get(b + "/admin/break-glass"); r.Status != 403 {
		t.Errorf("member got %d", r.Status)
	}
	anon := w.browser(t)
	if r := anon.get(b + "/admin/break-glass"); strings.Contains(r.Body, "Olga") {
		t.Errorf("anonymous saw the history (%d %s)", r.Status, r.URL)
	}
}

// SEC-018 through the pages: admin erase of a departed member, and self erase.
func TestErasurePages(t *testing.T) {
	w := newWorld(t)
	b := w.base()
	ctx := w.env.Ctx
	testutil.Must(w.env.Svc.DepartMember(ctx, w.admin, w.net.ID, service.DepartInput{MemberID: w.aliceM.ID, ReasonCode: domain.RemovalRuleBreach, Reason: "left"}))
	testutil.Must(w.env.Svc.DepartMember(ctx, w.admin, w.net.ID, service.DepartInput{MemberID: w.bobM.ID, ReasonCode: domain.RemovalRuleBreach, Reason: "left"}))

	adm := w.browser(t)
	adm.login("admin@example.org")
	adm.mustContain(adm.get(b+"/admin/members?status=departed"), "Erase personal data")
	// Active members cannot be erased from here.
	if r := adm.get(b + "/admin/members/" + w.adminM.ID + "/erase"); r.Status != 404 {
		t.Errorf("erase form for an active member: %d", r.Status)
	}
	f := adm.get(b + "/admin/members/" + w.aliceM.ID + "/erase")
	adm.mustContain(f, "This cannot be undone", "Reason")
	noConfirm := adm.post(b+"/admin/members/"+w.aliceM.ID+"/erase", f, url.Values{"reason": {"request"}})
	adm.mustContain(noConfirm, `id="error-summary"`, "tick the box")
	noReason := adm.post(b+"/admin/members/"+w.aliceM.ID+"/erase", f, url.Values{"confirm": {"yes"}, "password": {testPW}})
	adm.mustContain(noReason, `id="error-summary"`, "Reason")
	done := adm.post(b+"/admin/members/"+w.aliceM.ID+"/erase", f, url.Values{"confirm": {"yes"}, "reason": {"request 12"}})
	adm.mustContain(done, "Personal data erased", "Former member")
	if strings.Contains(done.Body, "alice@example.org") {
		t.Error("the erased name is still shown")
	}
	// Not twice.
	again := adm.post(b+"/admin/members/"+w.aliceM.ID+"/erase", f, url.Values{"confirm": {"yes"}, "reason": {"request 12"}})
	if again.Status != 409 {
		t.Errorf("second erase: %d", again.Status)
	}
	// Plain members have no such page.
	al := w.browser(t)
	al.login("bob@example.org")
	if r := al.get(b + "/admin/members/" + w.aliceM.ID + "/erase"); r.Status != 403 {
		t.Errorf("non-admin got %d", r.Status)
	}

	// Self erase by a departed member; the form is not for active members.
	sf := al.get(b + "/erase-my-data")
	al.mustContain(sf, "Erase my personal data", "Optional")
	bad := al.post(b+"/erase-my-data", sf, url.Values{})
	al.mustContain(bad, "tick the box")
	al.mustContain(sf, `autocomplete="current-password"`)
	// SEC-018 step-up: a missing or wrong password erases nothing.
	for name, form := range map[string]url.Values{
		"missing": {"confirm": {"yes"}},
		"wrong":   {"confirm": {"yes"}, "password": {"not the password"}},
	} {
		r := al.post(b+"/erase-my-data", sf, form)
		if r.Status != 422 {
			t.Errorf("%s password: status %d", name, r.Status)
		}
		al.mustContain(r, `id="error-summary"`, `id="e-password"`)
		if strings.Contains(r.Body, "not the password") {
			t.Error("the typed password was rendered back")
		}
		if m := testutil.Must(w.env.Svc.GetMember(ctx, w.admin, w.net.ID, w.bobM.ID)); strings.HasPrefix(m.DisplayName, "Former member") {
			t.Fatalf("%s password erased the member", name)
		}
	}
	ok := al.post(b+"/erase-my-data", sf, url.Values{"confirm": {"yes"}, "password": {testPW}})
	al.mustContain(ok, "erased")
	m := testutil.Must(w.env.Svc.GetMember(ctx, w.admin, w.net.ID, w.bobM.ID))
	if !strings.HasPrefix(m.DisplayName, "Former member ") {
		t.Errorf("name after self erase: %q", m.DisplayName)
	}
	act := w.browser(t)
	act.login("admin@example.org")
	if r := act.get(b + "/erase-my-data"); r.Status != 403 {
		t.Errorf("active member got %d", r.Status)
	}
}
