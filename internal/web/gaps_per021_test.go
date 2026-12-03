package web

import (
	"strings"
	"testing"

	"github.com/djshellshoxxx/circula/internal/web/messages"
)

// PER-021: each named empty state (directory, history, pending proposals,
// disputes) shows a sentence explaining what will appear and a next action.
func TestNamedEmptyStatesExplainAndOfferNextAction(t *testing.T) {
	w := newWorld(t)
	b := w.browser(t)
	b.login("alice@example.org")
	base := w.base()
	main := func(p *pg) string {
		t.Helper()
		if p.Status != 200 {
			t.Fatalf("status %d for %s", p.Status, p.URL)
		}
		i, j := strings.Index(p.Body, "<main"), strings.Index(p.Body, "</main>")
		if i < 0 || j < i {
			t.Fatal("no main content")
		}
		return p.Body[i:j]
	}
	// An empty state is a sentence in the catalogue followed, in the same
	// section of the page, by a link or button to the next action.
	check := func(name, body, explanation, actionHref, actionLabel string) {
		t.Helper()
		at := strings.Index(body, explanation)
		if at < 0 {
			t.Errorf("%s: explanation %q missing", name, explanation)
			return
		}
		rest := body[at+len(explanation):]
		if end := strings.Index(rest, "</section>"); end >= 0 {
			rest = rest[:end]
		}
		link := `href="` + actionHref + `"`
		i := strings.Index(rest, link)
		if i < 0 {
			t.Errorf("%s: no next-action link %s after the explanation", name, actionHref)
			return
		}
		if !strings.Contains(rest[i:], ">"+actionLabel+"</a>") {
			t.Errorf("%s: action link lacks label %q", name, actionLabel)
		}
	}

	dir := main(b.get(base + "/directory?q=zzz-nobody"))
	check("directory", dir, messages.Text("directory.empty"), base+"/directory", messages.Text("directory.show_all"))

	hist := main(b.get(base + "/history"))
	check("history", hist, messages.Text("trade.history.empty"), base+"/trades/new", messages.Text("trade.propose.title"))
	check("history pending", hist, messages.Text("trade.history.pending_empty"), base+"/trades/new", messages.Text("trade.propose.title"))

	trades := main(b.get(base + "/trades"))
	for _, key := range []string{"trade.list.waiting_empty", "trade.list.pending_empty", "trade.list.past_empty"} {
		if !strings.Contains(trades, messages.Text(key)) {
			t.Errorf("trades: explanation %s missing", key)
		}
	}
	// The trades page offers its next action once, above the lists.
	if !strings.Contains(trades, `href="`+base+`/trades/new">`+messages.Text("trade.propose.title")+"</a>") {
		t.Error("trades: no propose action on an empty list")
	}

	disp := main(b.get(base + "/disputes"))
	if !strings.Contains(disp, `<a href="`+base+`/trades">`+messages.Text("dispute.trades")+"</a>") ||
		!strings.Contains(disp, "You have no disputes.") {
		t.Errorf("disputes: explanation or next action missing\n%s", snippet(disp))
	}
}
