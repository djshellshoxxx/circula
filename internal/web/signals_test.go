package web

import (
	"html/template"
	"strings"
	"testing"
	"time"

	"github.com/djshellshoxxx/circula/internal/domain"
	"github.com/djshellshoxxx/circula/internal/service"
	"github.com/djshellshoxxx/circula/internal/testutil"
)

// SEC-026: the activity-signals page shows the network's signals to its
// administrators and dispute reviewers only, with the thresholds in force, and
// is linked from the administrator overview and the review queue.
func TestActivitySignalsPage(t *testing.T) {
	w := newWorld(t)
	e := w.env
	pol := w.net.Policy
	pol.SignalVelocityThreshold, pol.SignalVelocityWindowMinutes = 1, 60
	pol.SignalReciprocalThreshold, pol.SignalReciprocalWindowDays = 5, 7
	testutil.Must(e.Svc.UpdatePolicy(e.Ctx, w.admin, w.net.ID, service.PolicyChange{Policy: pol, Reason: "signals", IdempotencyKey: e.Key()}))
	testutil.Must(0, e.Svc.AssignRole(e.Ctx, w.admin, w.net.ID, w.bobM.ID, domain.RoleReviewer))
	farAdmin := e.Person("far@example.org")
	e.Network(farAdmin, "far", nil)

	adm := w.browser(t)
	adm.login("admin@example.org")
	page := "/n/town/review/signals"
	adm.mustContain(adm.get(page), "Activity signals", "Current thresholds",
		"Many proposals: one member proposes more than 1 trade within 60 minutes.",
		"Trading back and forth: two members complete more than 5 trades with each other, in both directions, within 7 days.",
		"They never block or change a trade", `href="/n/town/admin/policy"`,
		"There are no activity signals for you to review.", `href="/n/town/review"`)

	start := service.SignalWindowStart(e.Clock.Now(), time.Hour).Add(time.Hour)
	e.Clock.Advance(start.Sub(e.Clock.Now()) + time.Minute)
	for i := 0; i < 2; i++ {
		testutil.Must(e.Svc.ProposeTransaction(e.Ctx, w.alice, w.net.ID, service.ProposeInput{CounterpartyID: w.bobM.ID,
			Direction: service.ProposerPays, Amount: 100, IdempotencyKey: e.Key()}))
	}
	if n := testutil.Must(e.Svc.RunActivitySignals(e.Ctx)); n != 1 {
		t.Fatalf("raised %d", n)
	}
	sigs := testutil.Must(e.Svc.ListActivitySignals(e.Ctx, w.admin, w.net.ID, service.Page{}))
	if len(sigs) != 1 {
		t.Fatalf("signals = %+v", sigs)
	}
	name := template.HTMLEscapeString(w.aliceM.DisplayName)
	adm2 := w.browser(t) // the first session idled out while the clock moved
	adm2.login("admin@example.org")
	full := adm2.get(page)
	adm2.mustContain(full, "<caption>Activity signals in", `<th scope="row" data-label="Signal">Many proposals</th>`,
		`<a href="/n/town/members/`+w.aliceM.ID+`">`+name+`</a>`, "2 proposals", "More than 1")
	checkStructure(t, page+" (with a signal)", full)
	adm2.mustContain(adm2.get(page+"?after="+sigs[0].ID), "There are no activity signals for you to review.")

	// Links: administrator overview and review queue.
	adm2.mustContain(adm2.get("/n/town/admin"), `<a href="/n/town/review/signals">Activity signals</a>`, "they never block a trade")
	adm2.mustContain(adm2.get("/n/town/review"), `<a href="/n/town/review/signals">Activity signals</a>`)

	// A dispute reviewer reads it too, without the administrator's policy link.
	rev := w.browser(t)
	rev.login("bob@example.org")
	rp := rev.get(page)
	rev.mustContain(rp, `<a href="/n/town/members/`+w.aliceM.ID+`">`+name+`</a>`)
	if strings.Contains(rp.Body, "/admin/policy") {
		t.Error("reviewer offered the policy form")
	}

	// The member it names is a plain member: refused. An administrator of
	// another network: not found.
	al := w.browser(t)
	al.login("alice@example.org")
	if r := al.get(page); r.Status != 403 && r.Status != 404 || strings.Contains(r.Body, "Many proposals") {
		t.Errorf("plain member: status %d", r.Status)
	}
	far := w.browser(t)
	far.login("far@example.org")
	if r := far.get(page); r.Status != 404 || strings.Contains(r.Body, "Many proposals") {
		t.Errorf("other network's administrator: status %d", r.Status)
	}
}
