package api_test

import (
	"testing"
	"time"

	"github.com/djshellshoxxx/circula/internal/domain"
	"github.com/djshellshoxxx/circula/internal/testutil"
)

// GOV-018: POST /admin/adjustments with write_off. With two administrators the
// answer is 202 whatever the threshold (off here); the proposer cannot approve;
// a second administrator's approval credits the debt. Refusals use the
// documented statuses.
func TestWriteOffAPI(t *testing.T) {
	w := newWorld(t)
	adm2, adm2M := w.env.Member(w.admin, w.net, "admin2")
	testutil.Must(0, w.env.Svc.AssignRole(w.env.Ctx, domain.SystemActor("fixture"), w.net.ID, adm2M.ID, domain.RoleAdmin))
	w.env.Clock.Advance(25 * time.Hour)
	t2 := w.token(adm2, domain.ScopeRead, domain.ScopeWrite)
	w.env.Trade(w.net.ID, w.bob, w.alice, w.bobM, w.aliceM, 700) // bob owes 700

	body := m{"member_id": w.bobM.ID, "direction": "credit", "amount_minor": "700", "reason": "unrecoverable", "write_off": true}
	rec := w.post(w.adminT, "/admin/adjustments", body, w.key())
	wantStatus(t, rec, 202)
	pa := decode[struct {
		ID       string `json:"id"`
		WriteOff bool   `json:"write_off"`
	}](t, rec)
	if !pa.WriteOff || rec.Header().Get("Location") == "" {
		t.Fatalf("pending = %+v", pa)
	}
	wantProblem(t, w.post(w.adminT, "/admin/adjustments/"+pa.ID+"/approve", nil, ""), 403, "forbidden")
	wantProblem(t, w.post(w.adminT, "/admin/adjustments", m{"member_id": w.bobM.ID, "direction": "debit", "amount_minor": "10", "reason": "x", "write_off": true}, w.key()), 422, "validation-failed")
	wantProblem(t, w.post(w.adminT, "/admin/adjustments", m{"member_id": w.bobM.ID, "direction": "credit", "amount_minor": "701", "reason": "x", "write_off": true}, w.key()), 409, "invalid-transaction-state")
	wantStatus(t, w.post(t2, "/admin/adjustments/"+pa.ID+"/approve", nil, ""), 200)
	if a := w.acct(w.bobT); a.BalanceMinor != "0" {
		t.Fatalf("after approve: %+v", a)
	}
}
