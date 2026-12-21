package web

import (
	"html"
	"strings"
	"testing"
	"time"
)

// E04: the dashboard summarises only the viewing member's completed trades of
// the last 30 days, in exact minor units, and says so plainly when there are none.
func TestDashboardActivitySummary(t *testing.T) {
	w := newWorld(t)
	const empty = "No completed trades in the last 30 days."
	body := func(login string) string {
		t.Helper()
		b := w.browser(t)
		b.login(login)
		pg := b.get(w.base())
		if pg.Status != 200 {
			t.Fatalf("%s dashboard status %d", login, pg.Status)
		}
		return html.UnescapeString(pg.Body)
	}

	if got := body("alice@example.org"); !strings.Contains(got, empty) || !strings.Contains(got, "Browse listings") {
		t.Fatal("fresh member lacks the empty state with a next action")
	}

	w.env.Trade(w.net.ID, w.alice, w.bob, w.aliceM, w.bobM, 500)
	w.env.Trade(w.net.ID, w.bob, w.alice, w.bobM, w.aliceM, 205)
	w.env.Trade(w.net.ID, w.alice, w.bob, w.aliceM, w.bobM, 1)

	alice := body("alice@example.org")
	for _, want := range []string{"Your trades, last 30 days", "1 trade, 2.05", "2 trades, 5.01"} {
		if !strings.Contains(alice, want) {
			t.Errorf("alice summary lacks %q", want)
		}
	}
	if strings.Contains(alice, empty) {
		t.Error("alice sees the empty state with trades present")
	}
	bob := body("bob@example.org")
	if !strings.Contains(bob, "2 trades, 5.01") || !strings.Contains(bob, "1 trade, 2.05") {
		t.Error("bob summary does not mirror alice")
	}
	// A member with no trades sees nothing of the others' totals.
	if admin := body("admin@example.org"); !strings.Contains(admin, empty) || strings.Contains(admin, "5.01") || strings.Contains(admin, "2.05") {
		t.Error("uninvolved member sees another member's totals")
	}

	// Trades older than the window drop out; newer ones remain.
	w.env.Clock.Advance(31 * 24 * time.Hour)
	if got := body("alice@example.org"); !strings.Contains(got, empty) {
		t.Error("31-day-old trades still counted")
	}
	w.env.Trade(w.net.ID, w.bob, w.alice, w.bobM, w.aliceM, 300)
	if got := body("alice@example.org"); !strings.Contains(got, "1 trade, 3.00") || strings.Contains(got, "5.01") {
		t.Error("window summary wrong after new trade")
	}
}
