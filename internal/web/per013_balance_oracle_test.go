package web

import (
	"database/sql"
	"strings"
	"testing"

	"github.com/djshellshoxxx/circula/internal/domain"
	"github.com/djshellshoxxx/circula/internal/service"
)

// per013Oracle recomputes a member's dashboard balance figures directly from
// raw ledger entries, transactions, and account/network limit rows without
// calling GetBalance or makeCard.
func per013Oracle(t *testing.T, db *sql.DB, netID, memberID string) (balance, limit, reserved, awaiting, available int64) {
	t.Helper()
	var accID string
	var override sql.NullInt64
	if err := db.QueryRow(`SELECT id, limit_override FROM accounts WHERE network_id = ? AND member_id = ?`, netID, memberID).Scan(&accID, &override); err != nil {
		t.Fatalf("oracle account lookup: %v", err)
	}
	if err := db.QueryRow(`SELECT COALESCE(SUM(amount), 0) FROM entries WHERE network_id = ? AND account_id = ?`, netID, accID).Scan(&balance); err != nil {
		t.Fatalf("oracle entry sum: %v", err)
	}
	if override.Valid {
		limit = override.Int64
	} else if err := db.QueryRow(`SELECT json_extract(policy_json, '$.default_credit_limit') FROM network_policies WHERE network_id = ? ORDER BY version DESC LIMIT 1`, netID).Scan(&limit); err != nil {
		t.Fatalf("oracle default limit: %v", err)
	}
	if err := db.QueryRow(`SELECT COALESCE(SUM(amount), 0) FROM transactions WHERE network_id = ? AND status = 'proposed' AND payer_account_id = ?`, netID, accID).Scan(&reserved); err != nil {
		t.Fatalf("oracle reserved sum: %v", err)
	}
	if err := db.QueryRow(`SELECT COALESCE(SUM(amount), 0) FROM transactions WHERE network_id = ? AND status = 'proposed' AND payee_account_id = ?`, netID, accID).Scan(&awaiting); err != nil {
		t.Fatalf("oracle awaiting sum: %v", err)
	}
	available = balance + limit - reserved
	return balance, limit, reserved, awaiting, available
}

func formatOracleSigned(v int64, dec int) string {
	n := domain.FormatAmount(abs64(v), dec)
	switch {
	case v > 0:
		return "+" + n
	case v < 0:
		return "−" + n
	default:
		return n
	}
}

func formatOracleAmount(v int64, dec int, unit string) string {
	return minus(domain.FormatAmount(v, dec)) + " " + unitFor(unit, v, dec)
}

// PER-013: rendered dashboard balance, reserved, available, awaiting, and limit
// match an independent direct sum of ledger entries and open proposals.
func TestPER013DashboardBalanceOracle(t *testing.T) {
	w := newWorld(t)
	unit := w.net.Policy.CurrencyName
	dec := w.net.Policy.Decimals

	// Alice pays Bob 40.00 (completed), partially reversed by 10.00.
	tx1, err := w.env.Svc.ProposeTransaction(w.env.Ctx, w.alice, w.net.ID, service.ProposeInput{
		CounterpartyID: w.bobM.ID,
		Direction:      service.ProposerPays,
		Amount:         4000,
		IdempotencyKey: w.env.Key(),
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := w.env.Svc.AcceptTransaction(w.env.Ctx, w.bob, w.net.ID, service.TxRef{TxID: tx1.ID, IdempotencyKey: w.env.Key()}); err != nil {
		t.Fatal(err)
	}
	if _, err := w.env.Svc.ReverseTransaction(w.env.Ctx, w.admin, w.net.ID, service.ReverseInput{
		TxID:           tx1.ID,
		Amount:         1000,
		Reason:         "partial correction",
		IdempotencyKey: w.env.Key(),
	}); err != nil {
		t.Fatal(err)
	}

	// Admin credits Alice 12.50.
	if _, err := w.env.Svc.CreateAdjustment(w.env.Ctx, w.admin, w.net.ID, service.AdjustInput{
		MemberID:       w.aliceM.ID,
		Amount:         1250,
		Direction:      service.AdjustCredit,
		Reason:         "fixture credit",
		IdempotencyKey: w.env.Key(),
	}); err != nil {
		t.Fatal(err)
	}

	// Raise Alice's credit limit to 150.00.
	newLimit := int64(15000)
	if err := w.env.Svc.SetCreditLimit(w.env.Ctx, w.admin, w.net.ID, service.SetLimitInput{
		MemberID: w.aliceM.ID,
		Limit:    &newLimit,
		Reason:   "oracle fixture",
	}); err != nil {
		t.Fatal(err)
	}

	// Alice proposes outgoing 22.50 (reserved) and Bob proposes paying Alice 7.50 (awaiting).
	if _, err := w.env.Svc.ProposeTransaction(w.env.Ctx, w.alice, w.net.ID, service.ProposeInput{
		CounterpartyID: w.bobM.ID,
		Direction:      service.ProposerPays,
		Amount:         2250,
		IdempotencyKey: w.env.Key(),
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := w.env.Svc.ProposeTransaction(w.env.Ctx, w.bob, w.net.ID, service.ProposeInput{
		CounterpartyID: w.aliceM.ID,
		Direction:      service.ProposerPays,
		Amount:         750,
		IdempotencyKey: w.env.Key(),
	}); err != nil {
		t.Fatal(err)
	}

	cases := []struct {
		name   string
		login  string
		actor  domain.Actor
		member *domain.Member
	}{
		{"alice debt with reserved and awaiting", "alice@example.org", w.alice, w.aliceM},
		{"bob credit with incoming and outgoing proposals", "bob@example.org", w.bob, w.bobM},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			bal, lim, res, await, avail := per013Oracle(t, w.env.Store.DB(), w.net.ID, tc.member.ID)

			// Verify makeCard directly matches oracle values.
			view, err := w.env.Svc.GetBalance(w.env.Ctx, tc.actor, w.net.ID)
			if err != nil {
				t.Fatal(err)
			}
			card := makeCard(view, unit)
			wantBal := formatOracleSigned(bal, dec)
			wantLim := formatOracleAmount(lim, dec, unit)
			wantRes := formatOracleAmount(res, dec, unit)
			wantAvail := formatOracleAmount(avail, dec, unit)
			wantAwait := formatOracleAmount(await, dec, unit)

			if card.Balance.Signed != wantBal || card.Limit != wantLim || card.Reserved != wantRes ||
				card.Available != wantAvail || card.Awaiting != wantAwait || card.ZeroAvailable != (avail <= 0) {
				t.Fatalf("makeCard mismatch:\n got  bal=%q lim=%q res=%q avail=%q await=%q zero=%v\n want bal=%q lim=%q res=%q avail=%q await=%q zero=%v",
					card.Balance.Signed, card.Limit, card.Reserved, card.Available, card.Awaiting, card.ZeroAvailable,
					wantBal, wantLim, wantRes, wantAvail, wantAwait, avail <= 0)
			}

			// Verify rendered HTML dashboard matches oracle values.
			b := w.browser(t)
			b.login(tc.login)
			home := b.get(w.base())
			if home.Status != 200 {
				t.Fatalf("home status = %d", home.Status)
			}
			b.mustContain(home, wantBal, wantLim, wantRes, wantAvail, wantAwait)
			if (avail <= 0) != strings.Contains(home.Body, "No credit available right now") {
				t.Fatalf("zero-available wording mismatch for avail=%d", avail)
			}
		})
	}
}
