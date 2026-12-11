package web

import (
	"fmt"
	"html/template"
	"strings"
	"testing"

	"github.com/djshellshoxxx/circula/internal/service"
)

// PER-016 and PER-017: departure and closure blockers render as accessible links
// to the underlying disputed transaction or admin member screen without changing
// service semantics or HTML escaping of unknown strings.
func TestDepartureAndClosureBlockersRenderAsLinks(t *testing.T) {
	w := newWorld(t)
	b := w.base()

	// Create a completed trade and open a dispute involving alice so both
	// departure (alice) and network closure (admin) see the disputed-transaction blocker.
	tx, err := w.env.Svc.ProposeTransaction(w.env.Ctx, w.alice, w.net.ID, service.ProposeInput{
		CounterpartyID: w.bobM.ID,
		Direction:      service.ProposerPays,
		Amount:         500,
		IdempotencyKey: w.env.Key(),
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := w.env.Svc.AcceptTransaction(w.env.Ctx, w.bob, w.net.ID, service.TxRef{TxID: tx.ID, IdempotencyKey: w.env.Key()}); err != nil {
		t.Fatal(err)
	}
	if _, err := w.env.Svc.OpenDispute(w.env.Ctx, w.alice, w.net.ID, service.OpenDisputeInput{
		TxID:           tx.ID,
		Category:       "not_delivered",
		Statement:      "item not delivered",
		IdempotencyKey: w.env.Key(),
	}); err != nil {
		t.Fatal(err)
	}

	txHref := fmt.Sprintf("%s/trades/%s", b, tx.ID)
	txLink := fmt.Sprintf(`<a href="%s">disputed transaction %s</a>`, txHref, tx.ID)

	t.Run("departure disputed transaction blocker links to trade", func(t *testing.T) {
		al := w.browser(t)
		al.login("alice@example.org")
		leave := al.get(b + "/leave")
		if leave.Status != 200 {
			t.Fatalf("leave status = %d", leave.Status)
		}
		al.mustContain(leave, "You cannot leave yet", txLink)
		if dest := al.get(txHref); dest.Status != 200 {
			t.Fatalf("following departure blocker link %s gave status %d", txHref, dest.Status)
		}
	})

	t.Run("departure last administrator blocker links to admin members", func(t *testing.T) {
		adm := w.browser(t)
		adm.login("admin@example.org")
		leave := adm.get(b + "/leave")
		if leave.Status != 200 {
			t.Fatalf("admin leave status = %d", leave.Status)
		}
		membersHref := b + "/admin/members"
		adm.mustContain(leave, "You cannot leave yet", fmt.Sprintf(`<a href="%s">last active administrator</a>`, membersHref))
		if dest := adm.get(membersHref); dest.Status != 200 {
			t.Fatalf("following last-admin blocker link %s gave status %d", membersHref, dest.Status)
		}
	})

	t.Run("closure disputed transaction blocker links to trade", func(t *testing.T) {
		adm := w.browser(t)
		adm.login("admin@example.org")
		netPage := adm.get(b + "/admin/network")
		if netPage.Status != 200 {
			t.Fatalf("admin network status = %d", netPage.Status)
		}
		adm.mustContain(netPage, "Closing cannot be announced until these are resolved:", txLink)
		if dest := adm.get(txHref); dest.Status != 200 {
			t.Fatalf("following closure blocker link %s gave status %d", txHref, dest.Status)
		}
	})

	t.Run("unknown blocker text stays escaped plain text", func(t *testing.T) {
		const unsafe = `<img src=x onerror=alert(1)> disputed transaction not-a-uuid`
		body := renderGovCatalogue(t, "leave", &page{Slug: "town", D: &service.DepartPreview{Blockers: []string{unsafe}}})
		if strings.Contains(body, "<img src=x") || !strings.Contains(body, template.HTMLEscapeString(unsafe)) {
			t.Fatal("unsafe unknown blocker was not escaped")
		}
		if strings.Contains(body, "not-a-uuid</a>") {
			t.Fatal("invalid blocker unexpectedly became a link")
		}
		netBody := renderPolicyNetworkCatalogue(t, "admin_network", &page{Slug: "town", D: &networkData{Blockers: []string{"disputed transaction invalid-id"}}})
		if strings.Contains(netBody, "invalid-id</a>") {
			t.Fatal("invalid network blocker unexpectedly became a link")
		}
	})

	t.Run("suspended member leave blocker links work", func(t *testing.T) {
		if err := w.env.Svc.SuspendMember(w.env.Ctx, w.admin, w.net.ID, w.aliceM.ID, "paused for review"); err != nil {
			t.Fatal(err)
		}
		al := w.browser(t)
		al.login("alice@example.org")
		leave := al.get(b + "/leave")
		if leave.Status != 200 {
			t.Fatalf("suspended leave status = %d", leave.Status)
		}
		al.mustContain(leave, "You cannot leave yet", txLink, `<ul class="rows">`)
		if dest := al.get(txHref); dest.Status != 200 {
			t.Fatalf("suspended member following blocker link %s gave status %d", txHref, dest.Status)
		}
	})
}
