package web

import (
	"net/url"
	"testing"
	"time"

	"github.com/djshellshoxxx/circula/internal/domain"
	"github.com/djshellshoxxx/circula/internal/testutil"
)

// GOV-018 web: the adjustment form offers the write-off option; submitting it
// reviews and queues a write-off for a second administrator (threshold off),
// labelled as a write-off in the pending list.
func TestWriteOffWebForm(t *testing.T) {
	w := newWorld(t)
	b := w.base()
	_, adm2M := w.env.Member(w.admin, w.net, "admin2@example.org")
	testutil.Must(0, w.env.Svc.AssignRole(w.env.Ctx, domain.SystemActor("fixture"), w.net.ID, adm2M.ID, domain.RoleAdmin))
	w.env.Clock.Advance(25 * time.Hour)
	w.env.Trade(w.net.ID, w.bob, w.alice, w.bobM, w.aliceM, 700)

	adm := w.browser(t)
	adm.login("admin@example.org")
	f := adm.get(b + "/admin/adjust")
	adm.mustContain(f, "Write off a negative balance")
	vals := url.Values{"member_id": {w.bobM.ID}, "direction": {"credit"}, "amount": {"7.00"}, "reason": {"unrecoverable debt"}, "write_off": {"1"}, "step": {"review"}}
	rev := adm.post(b+"/admin/adjust", f, vals)
	adm.mustContain(rev, "Write-off of a negative balance", "unrecoverable debt")
	vals.Set("step", "confirm")
	done := adm.post(b+"/admin/adjust", rev, vals)
	adm.mustContain(done, "Adjustments awaiting approval", "Write-off of a negative balance")
	if bal, _ := w.env.Svc.GetBalance(w.env.Ctx, w.bob, w.net.ID); bal.Balance != -700 {
		t.Fatalf("posted before approval: %d", bal.Balance)
	}
}
