package web

import (
	"net/url"
	"testing"
)

// A memberActions entry that memberActionPost has no case for must answer
// not-found, never a "done" flash for an action that did nothing. This
// test must not call t.Parallel: it adds a temporary global entry.
func TestMemberActionWithoutHandlerIsNotFound(t *testing.T) {
	const key = "zz-unhandled-action"
	memberActions[key] = memberActions["suspend"]
	defer delete(memberActions, key)

	w := newWorld(t)
	b := w.base()
	adm := w.browser(t)
	adm.login("admin@example.org")
	conf := adm.get(b + "/admin/members/" + w.aliceM.ID + "/" + key)
	resp := adm.post(b+"/admin/members/"+w.aliceM.ID+"/"+key, conf, url.Values{"reason": {"rules"}})
	if resp.Status != 404 {
		t.Fatalf("unhandled member action: status %d, want 404", resp.Status)
	}
	adm.mustNotContain(resp, "done for")
}
