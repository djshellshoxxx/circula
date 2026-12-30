package web

import (
	"testing"

	"github.com/djshellshoxxx/circula/internal/service"
	"github.com/djshellshoxxx/circula/internal/testutil"
)

// UX-031: a suspended member sees the persistent notice, with what they can
// no longer do and whom to contact, on every network page open to them.
func TestSuspendedNoticeOnEveryMemberPage(t *testing.T) {
	w := newWorld(t)
	env := w.env
	b := w.base()
	done := env.Trade(w.net.ID, w.alice, w.bob, w.aliceM, w.bobM, 250)
	disputed := env.Trade(w.net.ID, w.alice, w.bob, w.aliceM, w.bobM, 100)
	d := testutil.Must(env.Svc.OpenDispute(env.Ctx, w.alice, w.net.ID, service.OpenDisputeInput{TxID: disputed.ID, Category: "quality",
		Statement: "broken", IdempotencyKey: env.Key()}))
	incoming := w.propose(w.bob, w.aliceM, 100)
	outgoing := w.propose(w.alice, w.bobM, 100)
	testutil.Must(0, env.Svc.SuspendMember(env.Ctx, w.admin, w.net.ID, w.aliceM.ID, "paused for review"))

	al := w.browser(t)
	al.login("alice@example.org")
	check := func(path string) {
		t.Helper()
		p := al.get(path)
		if p.Status != 200 {
			t.Errorf("GET %s: status %d, want 200", path, p.Status)
			return
		}
		al.mustContain(p, `<div class="notice" role="note">`, "Your membership is suspended", "cannot propose, accept or post",
			"Contact the network administrator")
	}
	for _, path := range []string{
		b, b + "/about", b + "/trades", b + "/trades/" + done.ID, b + "/trades/" + incoming.ID,
		b + "/trades/" + incoming.ID + "/decline", b + "/trades/" + outgoing.ID + "/cancel",
		b + "/history", b + "/audit", b + "/disputes", b + "/disputes/" + d.ID, b + "/inbox",
		b + "/policy", b + "/terms", b + "/leave", b + "/privacy",
	} {
		check(path)
	}

	// A frozen network adds its own banner; it must not replace this notice.
	env.Svc.FreezeNetwork(w.net.ID, "ledger hash mismatch at seq 12")
	for _, path := range []string{b, b + "/history"} {
		check(path)
		al.mustContain(al.get(path), "read-only while its ledger is being checked")
	}
}
