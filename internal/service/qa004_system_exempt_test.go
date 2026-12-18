package service_test

import (
	"testing"

	"github.com/djshellshoxxx/circula/internal/domain"
	"github.com/djshellshoxxx/circula/internal/service"
	tu "github.com/djshellshoxxx/circula/internal/testutil"
)

// QA-004 / LED-5 / DOM-026: the system account is exempt from the credit limit.
// With a member limit of 100, credit adjustments push the system account to five
// times that below zero, and a further outgoing posting from an account that is
// already beyond the limit is still accepted. The same ledger still refuses a
// member account one minor unit past its own limit, so the exemption is for the
// system account only, and the ledger sums to zero and verifies.
func TestQA004SystemAccountExemptFromLimit(t *testing.T) {
	const limit = 100
	w := newWorld(t, func(p *domain.Policy) { p.DefaultCreditLimit = limit })
	sysBalance := func() int64 {
		t.Helper()
		var bal int64
		if err := w.Store.DB().QueryRow(`SELECT balance FROM accounts WHERE network_id = ? AND is_system = 1`, w.net.ID).Scan(&bal); err != nil {
			t.Fatal(err)
		}
		return bal
	}
	if got := sysBalance(); got != 0 {
		t.Fatalf("system balance before = %d, want 0", got)
	}

	// The system account pays 5x the member limit: accepted although it ends far below -limit.
	tu.Must(w.adjust(w.admin, w.aM, 5*limit, service.AdjustCredit, "QA-004 exemption"))
	if got := sysBalance(); got != -5*limit {
		t.Fatalf("system balance = %d, want %d (exempt from the %d limit)", got, -5*limit, limit)
	}
	// Already beyond the limit, the system account still sends one more unit.
	tu.Must(w.adjust(w.admin, w.bM, 1, service.AdjustCredit, "QA-004 exemption again"))
	if got := sysBalance(); got != -5*limit-1 {
		t.Fatalf("system balance = %d, want %d", got, -5*limit-1)
	}

	// Control: a member account is still bounded by its own limit (LED-5).
	// ana holds +500, so she can pay 500+limit and land exactly on -limit; one more unit is refused.
	w.Trade(w.net.ID, w.a, w.b, w.aM, w.bM, 5*limit+limit)
	if got := w.balance(w.a).Balance; got != -limit {
		t.Fatalf("ana balance = %d, want %d", got, -limit)
	}
	_, err := w.propose(w.a, w.bM, service.ProposerPays, 1)
	wantCode(t, err, domain.ErrInsufficientCredit)

	sumInvariants(t, w, "qa004-system-exempt")
	if rep := tu.Must(w.Svc.VerifyLedger(w.Ctx, w.admin, w.net.ID)); !rep.OK {
		t.Fatalf("verify: %v", rep.Findings)
	}
}
