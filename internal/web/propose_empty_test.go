package web

import (
	"strings"
	"testing"
)

// UX-028: the propose form explains an empty counterparty choice. A member
// alone in a network sees why there is nobody to choose and where to look;
// with another active member the notice is absent.
func TestProposeFormExplainsNoCounterparty(t *testing.T) {
	w := newWorld(t)
	solo, _ := w.env.Network(w.alice, "solo", nil)
	alice := w.browser(t)
	alice.login("alice@example.org")

	const notice = "There is no other active member to trade with yet."
	alone := alice.get("/n/" + solo.Slug + "/trades/new")
	alice.mustContain(alone, notice, `href="/n/`+solo.Slug+`/directory"`, "See the member directory")

	shared := alice.get(w.base() + "/trades/new")
	if strings.Contains(shared.Body, notice) {
		t.Error("notice shown although bob and the administrator can be chosen")
	}
	alice.mustContain(shared, "bob@example.org")
}
