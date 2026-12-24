package web

import (
	"strings"
	"testing"
)

// GOV-006: the administrator interface states the current decision method.
// The member objection right is not built, so the page must not offer one.
func TestAdminPolicyStatesDecisionMethod(t *testing.T) {
	w := newWorld(t)
	adm := w.browser(t)
	adm.login("admin@example.org")
	page := adm.get("/n/town/admin/policy")
	adm.mustContain(page, "Who decides: any one network administrator can change these rules. Members do not vote.",
		"a large raise of the default credit limit or sign-up grant, or loosening dual control, needs the platform operator.")
	if strings.Contains(page.Body, "may object") || strings.Contains(page.Body, "can object") {
		t.Fatal("the page offers an objection right that is not built")
	}
}
