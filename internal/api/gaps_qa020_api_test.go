package api_test

import "testing"

// QA-020 (API run): a member trades exactly up to the credit limit (accepted),
// then one unit further is refused with a clear problem and the balance, the
// reservation and the transaction list are unchanged (LED-5).
func TestCreditLimitBoundaryOverAPI(t *testing.T) {
	w := newWorld(t)
	start := w.acct(w.aliceT)
	if start.CreditLimitMinor != "10000" || start.AvailableMinor != "10000" {
		t.Fatalf("initial account = %+v", start)
	}
	// Exactly the limit: proposal accepted, then completed on acceptance.
	exact := m{"counterparty_member_id": w.bobM.ID, "direction": "pay", "amount_minor": "10000"}
	rec := w.post(w.aliceT, "/transactions", exact, w.key())
	wantStatus(t, rec, 201)
	tx := decode[txResp](t, rec)
	wantStatus(t, w.post(w.bobT, "/transactions/"+tx.ID+"/accept", nil, w.key()), 200)
	at := w.acct(w.aliceT)
	if at.BalanceMinor != "-10000" || at.AvailableMinor != "0" || at.ReservedMinor != "0" || at.Direction != "in_debt" {
		t.Fatalf("alice at the limit = %+v", at)
	}

	before := len(decode[struct{ Data []txResp }](t, w.get(w.aliceT, "/transactions")).Data)
	// One unit (the smallest amount) further is refused; nothing is created.
	over := m{"counterparty_member_id": w.bobM.ID, "direction": "pay", "amount_minor": "1"}
	p := wantProblem(t, w.post(w.aliceT, "/transactions", over, w.key()), 422, "insufficient-available-credit")
	if p.Detail == "" || p.Title == "" {
		t.Errorf("refusal lacks a clear message: %+v", p)
	}
	// The same unit requested from the payer is refused too, at proposal.
	ask := m{"counterparty_member_id": w.aliceM.ID, "direction": "receive", "amount_minor": "1"}
	wantProblem(t, w.post(w.bobT, "/transactions", ask, w.key()), 422, "insufficient-available-credit")

	after := w.acct(w.aliceT)
	if after != at {
		t.Errorf("alice changed after refusals: %+v -> %+v", at, after)
	}
	if b := w.acct(w.bobT); b.BalanceMinor != "10000" {
		t.Errorf("bob balance = %s, want 10000", b.BalanceMinor)
	}
	if n := len(decode[struct{ Data []txResp }](t, w.get(w.aliceT, "/transactions")).Data); n != before {
		t.Errorf("transactions = %d, want %d (a refused proposal must not exist)", n, before)
	}
}
