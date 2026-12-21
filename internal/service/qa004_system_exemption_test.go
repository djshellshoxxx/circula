package service_test

import (
	"testing"

	"github.com/djshellshoxxx/circula/internal/domain"
	"github.com/djshellshoxxx/circula/internal/service"
	tu "github.com/djshellshoxxx/circula/internal/testutil"
)

// QA-004: the system account is exempt from the network credit limit (DOM-026),
// yet remains strictly bounded by +-domain.MaxBalance (+-2^62, A3-03), and
// network account balances always sum to zero (LED-1).
func TestQA004SystemAccountExemption(t *testing.T) {
	t.Run("exempt from credit limit while balances sum to zero", func(t *testing.T) {
		const smallLimit = int64(500)
		w := newWorld(t, func(p *domain.Policy) {
			p.DefaultCreditLimit = smallLimit
			p.MaxTxAmount = 10_000
		})
		// Non-system member is blocked beyond -smallLimit.
		_, err := w.propose(w.a, w.bM, service.ProposerPays, smallLimit+1)
		wantCode(t, err, domain.ErrInsufficientCredit)

		// System account pays 3x the default credit limit via credit adjustments.
		for i := 0; i < 3; i++ {
			tu.Must(w.adjust(w.admin, w.aM, smallLimit, service.AdjustCredit, "system exemption"))
		}
		var sysBal int64
		if err := w.Store.DB().QueryRow(`SELECT balance FROM accounts WHERE network_id = ? AND is_system = 1`, w.net.ID).Scan(&sysBal); err != nil {
			t.Fatal(err)
		}
		if sysBal != -3*smallLimit {
			t.Fatalf("system balance = %d, want %d", sysBal, -3*smallLimit)
		}
		var sum int64
		if err := w.Store.DB().QueryRow(`SELECT COALESCE(SUM(balance), 0) FROM accounts WHERE network_id = ?`, w.net.ID).Scan(&sum); err != nil || sum != 0 {
			t.Fatalf("network balance sum = %d (err=%v), want 0", sum, err)
		}
		if rep := tu.Must(w.Svc.VerifyLedger(w.Ctx, w.admin, w.net.ID)); !rep.OK {
			t.Fatalf("VerifyLedger failed: %v", rep.Findings)
		}
	})

	t.Run("bounded by negative and positive 2^62", func(t *testing.T) {
		const maxBal = int64(1) << 62
		if domain.MaxBalance != maxBal {
			t.Fatalf("domain.MaxBalance = %d, want %d", domain.MaxBalance, maxBal)
		}
		w := newWorld(t, nil)
		var sysID string
		if err := w.Store.DB().QueryRow(`SELECT id FROM accounts WHERE network_id = ? AND is_system = 1`, w.net.ID).Scan(&sysID); err != nil {
			t.Fatal(err)
		}

		// Negative bound (system as payer via AdjustCredit):
		if _, err := w.Store.DB().Exec(`UPDATE accounts SET balance = ? WHERE id = ?`, -(maxBal - 10), sysID); err != nil {
			t.Fatal(err)
		}
		_, err := w.adjust(w.admin, w.aM, 11, service.AdjustCredit, "exceed negative bound")
		wantCode(t, err, domain.ErrValidation)
		var got int64
		if err := w.Store.DB().QueryRow(`SELECT balance FROM accounts WHERE id = ?`, sysID).Scan(&got); err != nil || got != -(maxBal-10) {
			t.Fatalf("system balance moved after refused negative overflow: %d (%v)", got, err)
		}
		// Landing exactly on -2^62 is allowed.
		tu.Must(w.adjust(w.admin, w.aM, 10, service.AdjustCredit, "hit negative bound"))
		if err := w.Store.DB().QueryRow(`SELECT balance FROM accounts WHERE id = ?`, sysID).Scan(&got); err != nil || got != -maxBal {
			t.Fatalf("system balance = %d, want %d", got, -maxBal)
		}
		// One more unit past -2^62 is refused.
		_, err = w.adjust(w.admin, w.aM, 1, service.AdjustCredit, "past negative bound")
		wantCode(t, err, domain.ErrValidation)

		// Positive bound (system as payee via AdjustDebit):
		if _, err := w.Store.DB().Exec(`UPDATE accounts SET balance = ? WHERE id = ?`, maxBal-10, sysID); err != nil {
			t.Fatal(err)
		}
		_, err = w.adjust(w.admin, w.aM, 11, service.AdjustDebit, "exceed positive bound")
		wantCode(t, err, domain.ErrValidation)
		if err := w.Store.DB().QueryRow(`SELECT balance FROM accounts WHERE id = ?`, sysID).Scan(&got); err != nil || got != maxBal-10 {
			t.Fatalf("system balance moved after refused positive overflow: %d (%v)", got, err)
		}
		// Landing exactly on +2^62 is allowed (give member headroom first).
		big := int64(100)
		tu.Must(0, w.Svc.SetCreditLimit(w.Ctx, w.admin, w.net.ID, service.SetLimitInput{MemberID: w.aM.ID, Limit: &big, Reason: "headroom"}))
		tu.Must(w.adjust(w.admin, w.aM, 10, service.AdjustDebit, "hit positive bound"))
		if err := w.Store.DB().QueryRow(`SELECT balance FROM accounts WHERE id = ?`, sysID).Scan(&got); err != nil || got != maxBal {
			t.Fatalf("system balance = %d, want %d", got, maxBal)
		}
		// One more unit past +2^62 is refused.
		_, err = w.adjust(w.admin, w.aM, 1, service.AdjustDebit, "past positive bound")
		wantCode(t, err, domain.ErrValidation)
	})
}
