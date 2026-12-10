package web

import (
	"strings"
	"testing"

	"github.com/djshellshoxxx/circula/internal/service"
)

// PER-013: available credit of zero renders the numeric amount alongside
// ordinary-state wording ("No credit available right now"), never as an error.
func TestDashboardZeroAvailableWording(t *testing.T) {
	t.Run("positive available omits zero wording", func(t *testing.T) {
		w := newWorld(t)
		b := w.browser(t)
		b.login("alice@example.org")
		home := b.get(w.base())
		if home.Status != 200 {
			t.Fatalf("home status = %d", home.Status)
		}
		b.mustContain(home, "100.00 credits")
		if strings.Contains(home.Body, "No credit available right now") {
			t.Fatal("positive available credit showed zero-available message")
		}
	})

	t.Run("zero credit limit shows zero available wording", func(t *testing.T) {
		w := newWorld(t)
		zero := int64(0)
		if err := w.env.Svc.SetCreditLimit(w.env.Ctx, w.admin, w.net.ID, service.SetLimitInput{
			MemberID: w.aliceM.ID,
			Limit:    &zero,
			Reason:   "initial limit",
		}); err != nil {
			t.Fatal(err)
		}
		b := w.browser(t)
		b.login("alice@example.org")
		home := b.get(w.base())
		if home.Status != 200 {
			t.Fatalf("home status = %d", home.Status)
		}
		b.mustContain(home, "0.00 credits", "No credit available right now")
		if strings.Contains(home.Body, `id="error-summary"`) {
			t.Fatal("zero available credit rendered an error summary")
		}
	})

	t.Run("fully reserved credit shows zero available wording", func(t *testing.T) {
		w := newWorld(t)
		if _, err := w.env.Svc.ProposeTransaction(w.env.Ctx, w.alice, w.net.ID, service.ProposeInput{
			CounterpartyID: w.bobM.ID,
			Direction:      service.ProposerPays,
			Amount:         w.net.Policy.DefaultCreditLimit,
			IdempotencyKey: w.env.Key(),
		}); err != nil {
			t.Fatal(err)
		}
		b := w.browser(t)
		b.login("alice@example.org")
		home := b.get(w.base())
		if home.Status != 200 {
			t.Fatalf("home status = %d", home.Status)
		}
		b.mustContain(home, "0.00 credits", "No credit available right now")
		if strings.Contains(home.Body, `class="error"`) {
			t.Fatal("reserved zero available credit rendered error styling")
		}
	})

	t.Run("debt at exact limit shows zero available wording", func(t *testing.T) {
		w := newWorld(t)
		tx, err := w.env.Svc.ProposeTransaction(w.env.Ctx, w.alice, w.net.ID, service.ProposeInput{
			CounterpartyID: w.bobM.ID,
			Direction:      service.ProposerPays,
			Amount:         w.net.Policy.DefaultCreditLimit,
			IdempotencyKey: w.env.Key(),
		})
		if err != nil {
			t.Fatal(err)
		}
		if _, err := w.env.Svc.AcceptTransaction(w.env.Ctx, w.bob, w.net.ID, service.TxRef{TxID: tx.ID, IdempotencyKey: w.env.Key()}); err != nil {
			t.Fatal(err)
		}
		b := w.browser(t)
		b.login("alice@example.org")
		home := b.get(w.base())
		if home.Status != 200 {
			t.Fatalf("home status = %d", home.Status)
		}
		b.mustContain(home, "0.00 credits", "No credit available right now")
	})

	t.Run("negative available credit shows zero available wording", func(t *testing.T) {
		w := newWorld(t)
		tx, err := w.env.Svc.ProposeTransaction(w.env.Ctx, w.alice, w.net.ID, service.ProposeInput{
			CounterpartyID: w.bobM.ID,
			Direction:      service.ProposerPays,
			Amount:         500,
			IdempotencyKey: w.env.Key(),
		})
		if err != nil {
			t.Fatal(err)
		}
		if _, err := w.env.Svc.AcceptTransaction(w.env.Ctx, w.bob, w.net.ID, service.TxRef{TxID: tx.ID, IdempotencyKey: w.env.Key()}); err != nil {
			t.Fatal(err)
		}
		lower := int64(200)
		if err := w.env.Svc.SetCreditLimit(w.env.Ctx, w.admin, w.net.ID, service.SetLimitInput{
			MemberID: w.aliceM.ID,
			Limit:    &lower,
			Reason:   "lower limit below debt",
		}); err != nil {
			t.Fatal(err)
		}
		b := w.browser(t)
		b.login("alice@example.org")
		home := b.get(w.base())
		if home.Status != 200 {
			t.Fatalf("home status = %d", home.Status)
		}
		b.mustContain(home, "−3.00 credits", "No credit available right now")
		if strings.Contains(home.Body, `id="error-summary"`) || strings.Contains(home.Body, `class="error"`) {
			t.Fatal("negative available credit rendered error styling")
		}
	})
}
