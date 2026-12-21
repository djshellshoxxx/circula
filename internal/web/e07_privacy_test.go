package web

import (
	"strings"
	"testing"
)

// E07: the privacy summary shows the viewing member's own terms acceptance and
// links to the existing export and erasure entry points, and writes nothing.
func TestE07PrivacyDashboard(t *testing.T) {
	w := newWorld(t)
	b := w.browser(t)
	b.login("alice@example.org")

	pg := b.get(w.base() + "/privacy")
	if pg.Status != 200 {
		t.Fatalf("GET privacy status %d", pg.Status)
	}
	b.mustContain(pg,
		"This network has not published any terms.",
		`href="`+w.base()+`/history"`,
		"Go to my history to download",
	)
	if strings.Contains(pg.Body, "/erase-my-data") {
		t.Error("active member sees the erasure link")
	}

	if _, err := w.env.Svc.PublishTerms(w.env.Ctx, w.admin, w.net.ID, "Terms for privacy page"); err != nil {
		t.Fatal(err)
	}
	if pg := b.get(w.base() + "/privacy"); !strings.Contains(pg.Body, "You have not accepted the current version yet.") {
		t.Error("unaccepted terms not reported")
	}
	if err := w.env.Svc.AcceptTerms(w.env.Ctx, w.alice, w.net.ID, 1); err != nil {
		t.Fatal(err)
	}
	if pg := b.get(w.base() + "/privacy"); !strings.Contains(pg.Body, "Accepted version: 1") || strings.Contains(pg.Body, "not accepted the current version") {
		t.Error("accepted terms version not shown")
	}

	// A member who is not in the network cannot read its privacy summary.
	anon := w.browser(t)
	if pg := anon.get(w.base() + "/privacy"); strings.Contains(pg.Body, "Export my data") {
		t.Error("anonymous visitor reads the privacy summary")
	}
}

// E12: the security centre opens with a compact summary linking to the existing
// account routes and the remaining recovery-code count.
func TestE12SecurityCentreSummary(t *testing.T) {
	w := newWorld(t)
	b := w.browser(t)
	b.login("alice@example.org")

	pg := b.get("/account/security")
	if pg.Status != 200 {
		t.Fatalf("GET /account/security status %d", pg.Status)
	}
	b.mustContain(pg,
		"Account security summary",
		`href="/account/sessions"`,
		`href="/account/recovery-codes"`,
		`href="#security-mfa"`,
		`href="/account/password"`,
		"Recovery codes left: 0",
	)
}
