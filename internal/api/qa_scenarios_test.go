package api_test

import (
	"archive/zip"
	"bytes"
	"context"
	"strings"
	"testing"
	"time"

	"github.com/djshellshoxxx/circula/internal/api"
	"github.com/djshellshoxxx/circula/internal/domain"
	"github.com/djshellshoxxx/circula/internal/testutil"
)

func newQAWorld(t *testing.T) *world {
	t.Helper()
	env := testutil.NewEnv(t)
	h := api.NewHandlerWithOptions(env.Svc, api.Options{
		CSRFKey:        testCSRFKey,
		Now:            env.Clock.Now,
		ExportSpoolDir: t.TempDir(),
	})
	t.Cleanup(func() { api.CloseHandler(h) })
	w := &world{t: t, env: env, h: h}
	w.admin = env.Person("admin@example.org")
	w.net, w.adminM = env.Network(w.admin, "acme", nil)
	w.alice, w.aliceM = env.Member(w.admin, w.net, "alice@example.org")
	w.bob, w.bobM = env.Member(w.admin, w.net, "bob@example.org")
	w.adminT = w.token(w.admin, domain.ScopeRead, domain.ScopeWrite)
	w.aliceT = w.token(w.alice, domain.ScopeRead, domain.ScopeWrite)
	w.bobT = w.token(w.bob, domain.ScopeRead, domain.ScopeWrite)
	return w
}

func assertConsistencyOK(t *testing.T, w *world) {
	t.Helper()
	rec := w.post(w.adminT, "/admin/consistency-checks", nil, w.key())
	wantStatus(t, rec, 201)
	chk := decode[struct {
		Status   string   `json:"status"`
		OK       bool     `json:"ok"`
		Findings []string `json:"findings"`
	}](t, rec)
	if !chk.OK || len(chk.Findings) != 0 {
		t.Fatalf("consistency check failed: %+v", chk)
	}
}

// QA-017: admin creates invitation -> invitee joins -> attempts write before
// terms acceptance -> refused with 409 terms-acceptance-required -> accepts
// terms -> write succeeds -> member directory isolation & ledger/audit clean.
func TestQA017APIInviteJoinAndTerms(t *testing.T) {
	w := newQAWorld(t)

	// Admin creates an invitation via API.
	invRec := w.post(w.adminT, "/admin/invitations", m{"ttl_seconds": 3600}, w.key())
	wantStatus(t, invRec, 201)
	inv := decode[struct {
		ID    string `json:"id"`
		Token string `json:"token"`
	}](t, invRec)
	if inv.ID == "" || inv.Token == "" {
		t.Fatalf("expected invitation id and token: %+v", inv)
	}

	// Invitee registers a person and redeems the invitation through the API.
	cara := w.env.Person("cara@example.org")
	caraT := w.token(cara, domain.ScopeRead, domain.ScopeWrite)
	joinRec := w.post(caraT, "/invitations/"+inv.Token+"/accept", m{"display_name": "Cara Member"}, w.key())
	wantStatus(t, joinRec, 201)
	joined := decode[struct {
		NetworkID   string `json:"network_id"`
		MemberID    string `json:"member_id"`
		DisplayName string `json:"display_name"`
		Status      string `json:"status"`
	}](t, joinRec)
	if joined.NetworkID != w.net.ID || joined.Status != "active" || joined.DisplayName != "Cara Member" {
		t.Fatalf("unexpected membership: %+v", joined)
	}

	// Admin publishes network terms v1.
	pubRec := w.post(w.adminT, "/admin/terms", m{"body": "Community mutual-credit terms version 1."}, w.key())
	wantStatus(t, pubRec, 201)

	// Invitee sees terms require acceptance.
	termsRec := w.get(caraT, "/network/terms")
	wantStatus(t, termsRec, 200)
	ts := decode[struct {
		Current *struct {
			Version int `json:"version"`
		} `json:"current"`
		AcceptedVersion int  `json:"accepted_version"`
		NeedsAcceptance bool `json:"needs_acceptance"`
	}](t, termsRec)
	if ts.Current == nil || ts.Current.Version != 1 || ts.AcceptedVersion != 0 || !ts.NeedsAcceptance {
		t.Fatalf("unexpected terms state before acceptance: %+v", ts)
	}

	// Attempt write (propose trade) before accepting terms -> 409 terms-acceptance-required.
	blockedRec := w.post(caraT, "/transactions", m{
		"counterparty_member_id": w.aliceM.ID,
		"direction":              "pay",
		"amount_minor":           "100",
		"description":            "before terms",
	}, w.key())
	wantProblem(t, blockedRec, 409, "terms-acceptance-required")

	// Also verify a new invitation issued after terms exist refuses joining without terms_version.
	inv2Rec := w.post(w.adminT, "/admin/invitations", m{"ttl_seconds": 3600}, w.key())
	wantStatus(t, inv2Rec, 201)
	inv2 := decode[struct {
		Token string `json:"token"`
	}](t, inv2Rec)
	dan := w.env.Person("dan@example.org")
	danT := w.token(dan, domain.ScopeRead, domain.ScopeWrite)
	noTermsJoin := w.post(danT, "/invitations/"+inv2.Token+"/accept", m{"display_name": "Dan"}, w.key())
	p := wantProblem(t, noTermsJoin, 422, "validation-failed")
	if len(p.Errors) == 0 || p.Errors[0].Pointer != "/terms_version" {
		t.Fatalf("expected /terms_version validation error, got %+v", p)
	}

	// Cara accepts terms v1 via API.
	accTermsRec := w.post(caraT, "/me/terms/accept", m{"version": 1}, w.key())
	wantStatus(t, accTermsRec, 200)
	afterTerms := decode[struct {
		AcceptedVersion int  `json:"accepted_version"`
		NeedsAcceptance bool `json:"needs_acceptance"`
	}](t, accTermsRec)
	if afterTerms.AcceptedVersion != 1 || afterTerms.NeedsAcceptance {
		t.Fatalf("terms not accepted: %+v", afterTerms)
	}

	// Write now succeeds.
	okTxRec := w.post(caraT, "/transactions", m{
		"counterparty_member_id": w.aliceM.ID,
		"direction":              "pay",
		"amount_minor":           "100",
		"description":            "after terms",
	}, w.key())
	wantStatus(t, okTxRec, 201)

	// Member appears in directory for same-network members, not for another network.
	dirRec := w.get(w.aliceT, "/members")
	wantStatus(t, dirRec, 200)
	if !strings.Contains(dirRec.Body.String(), joined.MemberID) {
		t.Fatalf("new member %s missing from network directory", joined.MemberID)
	}
	otherAdmin := w.env.Person("otheradmin@example.org")
	otherNet, _ := w.env.Network(otherAdmin, "other-net", nil)
	otherT := w.token(otherAdmin, domain.ScopeRead, domain.ScopeWrite)
	otherDirRec := w.do(req{
		method: "GET",
		path:   "/api/v1/members",
		token:  otherT,
		hdr:    map[string]string{"X-Network-Id": otherNet.ID},
	})
	wantStatus(t, otherDirRec, 200)
	if strings.Contains(otherDirRec.Body.String(), joined.MemberID) {
		t.Fatalf("member %s leaked into other network directory", joined.MemberID)
	}

	assertConsistencyOK(t, w)
}

// QA-018: member creates listing -> counterparty proposes trade referencing
// listing -> offerer accepts -> verify balanced ledger entries, equal and
// opposite balances, history for both parties, zero-sum network, and audit events.
func TestQA018APIListingToTradeComplete(t *testing.T) {
	w := newQAWorld(t)

	// Alice creates an offer listing.
	lstRec := w.post(w.aliceT, "/listings", m{
		"kind":        "offer",
		"title":       "Garden pruning",
		"description": "Two hours of fruit-tree pruning",
		"price_minor": "2500",
	}, w.key())
	wantStatus(t, lstRec, 201)
	lst := decode[struct {
		ID         string `json:"id"`
		MemberID   string `json:"member_id"`
		PriceMinor string `json:"price_minor"`
	}](t, lstRec)
	if lst.ID == "" || lst.MemberID != w.aliceM.ID || lst.PriceMinor != "2500" {
		t.Fatalf("unexpected listing: %+v", lst)
	}

	// Bob proposes a trade referencing Alice's listing (Bob pays Alice 2500).
	propRec := w.post(w.bobT, "/transactions", m{
		"counterparty_member_id": w.aliceM.ID,
		"direction":              "pay",
		"amount_minor":           "2500",
		"listing_id":             lst.ID,
		"description":            "Pruning booking",
	}, w.key())
	wantStatus(t, propRec, 201)
	prop := decode[struct {
		ID        string  `json:"id"`
		Status    string  `json:"status"`
		ListingID *string `json:"listing_id"`
	}](t, propRec)
	if prop.Status != "proposed" || prop.ListingID == nil || *prop.ListingID != lst.ID {
		t.Fatalf("unexpected proposed trade: %+v", prop)
	}

	// Alice accepts the trade.
	accRec := w.post(w.aliceT, "/transactions/"+prop.ID+"/accept", nil, w.key())
	wantStatus(t, accRec, 200)
	acc := decode[struct {
		ID              string `json:"id"`
		Status          string `json:"status"`
		PostedLedgerSeq *int64 `json:"posted_ledger_seq"`
		Account         *struct {
			BalanceMinor string `json:"balance_minor"`
			Direction    string `json:"direction"`
		} `json:"account"`
	}](t, accRec)
	if acc.Status != "completed" || acc.PostedLedgerSeq == nil || *acc.PostedLedgerSeq <= 0 {
		t.Fatalf("unexpected accepted trade: %+v", acc)
	}
	if acc.Account == nil || acc.Account.BalanceMinor != "2500" || acc.Account.Direction != "in_credit" {
		t.Fatalf("unexpected Alice account after accept: %+v", acc.Account)
	}

	// Check equal-and-opposite balances for Bob and Alice.
	bobAcct := decode[struct {
		BalanceMinor  string `json:"balance_minor"`
		Direction     string `json:"direction"`
		ReservedMinor string `json:"reserved_minor"`
	}](t, w.get(w.bobT, "/accounts/me"))
	if bobAcct.BalanceMinor != "-2500" || bobAcct.Direction != "in_debt" || bobAcct.ReservedMinor != "0" {
		t.Fatalf("unexpected Bob account: %+v", bobAcct)
	}

	// Verify balanced ledger entries in history for both parties.
	type entryList struct {
		Data []struct {
			TransactionID string `json:"transaction_id"`
			AmountMinor   string `json:"amount_minor"`
		} `json:"data"`
	}
	aliceEntries := decode[entryList](t, w.get(w.aliceT, "/accounts/me/entries"))
	bobEntries := decode[entryList](t, w.get(w.bobT, "/accounts/me/entries"))
	if len(aliceEntries.Data) != 1 || aliceEntries.Data[0].TransactionID != prop.ID || aliceEntries.Data[0].AmountMinor != "2500" {
		t.Fatalf("unexpected Alice entries: %+v", aliceEntries)
	}
	if len(bobEntries.Data) != 1 || bobEntries.Data[0].TransactionID != prop.ID || bobEntries.Data[0].AmountMinor != "-2500" {
		t.Fatalf("unexpected Bob entries: %+v", bobEntries)
	}

	// Verify transaction status events and audit events exist for the trade.
	evRec := w.get(w.aliceT, "/transactions/"+prop.ID+"/events")
	wantStatus(t, evRec, 200)
	if !strings.Contains(evRec.Body.String(), `"to":"completed"`) {
		t.Fatalf("missing completed status event: %s", evRec.Body.String())
	}
	auditRec := w.get(w.adminT, "/admin/audit-events?action=transaction.completed")
	wantStatus(t, auditRec, 200)
	if !strings.Contains(auditRec.Body.String(), prop.ID) {
		t.Fatalf("missing transaction.completed audit event for %s: %s", prop.ID, auditRec.Body.String())
	}

	// Verify zero-sum network & audit chain integrity.
	assertConsistencyOK(t, w)
}

// QA-019: propose two trades -> counterparty declines one (declined,
// reservation released, credit restored) -> clock advances past proposal expiry
// -> expiry runs -> second transitions to expired, reservation released, accept
// refused with 409 invalid-transaction-state.
func TestQA019APIDeclineAndExpiry(t *testing.T) {
	w := newQAWorld(t)

	// Bob proposes two outgoing payments of 3000 each (total reserved = 6000).
	p1 := decode[struct {
		ID string `json:"id"`
	}](t, w.post(w.bobT, "/transactions", m{
		"counterparty_member_id": w.aliceM.ID,
		"direction":              "pay",
		"amount_minor":           "3000",
		"description":            "will decline",
	}, w.key()))
	p2 := decode[struct {
		ID string `json:"id"`
	}](t, w.post(w.bobT, "/transactions", m{
		"counterparty_member_id": w.aliceM.ID,
		"direction":              "pay",
		"amount_minor":           "3000",
		"description":            "will expire",
	}, w.key()))

	type acctView struct {
		BalanceMinor   string `json:"balance_minor"`
		ReservedMinor  string `json:"reserved_minor"`
		AvailableMinor string `json:"available_minor"`
	}
	mid := decode[acctView](t, w.get(w.bobT, "/accounts/me"))
	if mid.ReservedMinor != "6000" || mid.AvailableMinor != "4000" {
		t.Fatalf("expected 6000 reserved / 4000 available, got %+v", mid)
	}

	// Alice declines p1 -> status declined, reservation drops to 3000, available restores to 7000.
	decRec := w.post(w.aliceT, "/transactions/"+p1.ID+"/decline", nil, w.key())
	wantStatus(t, decRec, 200)
	decTx := decode[struct {
		Status string `json:"status"`
	}](t, decRec)
	if decTx.Status != "declined" {
		t.Fatalf("p1 status = %q, want declined", decTx.Status)
	}
	afterDecline := decode[acctView](t, w.get(w.bobT, "/accounts/me"))
	if afterDecline.ReservedMinor != "3000" || afterDecline.AvailableMinor != "7000" || afterDecline.BalanceMinor != "0" {
		t.Fatalf("after decline account = %+v", afterDecline)
	}

	// Advance clock past proposal expiry (default 7 days + 1 hour) and run expiry job.
	w.env.Clock.Advance(8 * 24 * time.Hour)
	expiredCount, err := w.env.Svc.ExpireProposals(context.Background(), domain.SystemActor("qa019-expire"), 100)
	if err != nil || expiredCount != 1 {
		t.Fatalf("ExpireProposals = %d, %v; want 1", expiredCount, err)
	}

	// Verify p2 is expired, reservation released, credit fully restored.
	p2Rec := w.get(w.bobT, "/transactions/"+p2.ID)
	wantStatus(t, p2Rec, 200)
	p2View := decode[struct {
		Status string `json:"status"`
	}](t, p2Rec)
	if p2View.Status != "expired" {
		t.Fatalf("p2 status = %q, want expired", p2View.Status)
	}
	afterExpire := decode[acctView](t, w.get(w.bobT, "/accounts/me"))
	if afterExpire.ReservedMinor != "0" || afterExpire.AvailableMinor != "10000" || afterExpire.BalanceMinor != "0" {
		t.Fatalf("after expire account = %+v", afterExpire)
	}

	// Accepting expired proposal must fail with 409 invalid-transaction-state.
	lateAccept := w.post(w.aliceT, "/transactions/"+p2.ID+"/accept", nil, w.key())
	prob := wantProblem(t, lateAccept, 409, "invalid-transaction-state")
	if prob.CurrentStatus != "expired" {
		t.Fatalf("problem current_status = %q, want expired", prob.CurrentStatus)
	}

	// Zero ledger entries posted for either declined or expired proposals.
	bobEntries := decode[struct {
		Data []any `json:"data"`
	}](t, w.get(w.bobT, "/accounts/me/entries"))
	if len(bobEntries.Data) != 0 {
		t.Fatalf("expected 0 ledger entries, got %d", len(bobEntries.Data))
	}
	assertConsistencyOK(t, w)
}

// QA-021: complete trade -> party opens dispute via API -> counterparty
// responds -> independent reviewer upholds with reversal -> compensating
// reversal entries posted, original kept immutable, balances restored,
// notifications sent, audit chain valid.
func TestQA021APIDisputeAndReversal(t *testing.T) {
	w := newQAWorld(t)

	// Create an independent dispute reviewer who is not a party to the trade.
	rev, revM := w.env.Member(w.admin, w.net, "reviewer@example.org")
	revT := w.token(rev, domain.ScopeRead, domain.ScopeWrite)
	grantRec := w.do(req{method: "PUT", path: "/api/v1/admin/members/" + revM.ID + "/roles/reviewer", token: w.adminT})
	wantStatus(t, grantRec, 200)

	// Complete a trade (Bob pays Alice 1500).
	propRec := w.post(w.bobT, "/transactions", m{
		"counterparty_member_id": w.aliceM.ID,
		"direction":              "pay",
		"amount_minor":           "1500",
		"description":            "Tool loan deposit",
	}, w.key())
	wantStatus(t, propRec, 201)
	tx := decode[struct {
		ID string `json:"id"`
	}](t, propRec)
	wantStatus(t, w.post(w.aliceT, "/transactions/"+tx.ID+"/accept", nil, w.key()), 200)

	// Snapshot original transaction fields before dispute.
	origBefore := decode[struct {
		AmountMinor     string `json:"amount_minor"`
		PostedLedgerSeq *int64 `json:"posted_ledger_seq"`
	}](t, w.get(w.bobT, "/transactions/"+tx.ID))

	// GOV-017: dispute evidence is text-only; multipart file uploads are refused with 415.
	mpRec := w.do(req{
		method: "POST",
		path:   "/api/v1/disputes",
		token:  w.bobT,
		raw:    "--b\r\nContent-Disposition: form-data; name=\"file\"; filename=\"a.txt\"\r\n\r\nhi\r\n--b--\r\n",
		ctype:  "multipart/form-data; boundary=b",
		hdr:    map[string]string{"Idempotency-Key": w.key()},
	})
	if mpRec.Code != 415 {
		t.Fatalf("multipart upload to /disputes status = %d, want 415 (GOV-017); body=%s", mpRec.Code, mpRec.Body.String())
	}

	// Bob opens a dispute via API.
	openRec := w.post(w.bobT, "/disputes", m{
		"transaction_id": tx.ID,
		"category":       "not_delivered",
		"statement":      "Item was never delivered as agreed",
	}, w.key())
	wantStatus(t, openRec, 201)
	disp := decode[struct {
		ID     string `json:"id"`
		Status string `json:"status"`
	}](t, openRec)
	if disp.ID == "" || disp.Status != "open" {
		t.Fatalf("unexpected dispute: %+v", disp)
	}

	// Counterparty Alice responds via API.
	respRec := w.post(w.aliceT, "/disputes/"+disp.ID+"/response", m{
		"response": "Confirmed I could not complete delivery",
	}, w.key())
	wantStatus(t, respRec, 201)

	// Independent reviewer starts review and upholds with reversal.
	wantStatus(t, w.post(revT, "/disputes/"+disp.ID+"/review", nil, ""), 200)
	resRec := w.post(revT, "/disputes/"+disp.ID+"/resolve", m{
		"outcome": "reversal",
		"reason":  "Both parties confirm non-delivery; full reversal ordered",
	}, w.key())
	wantStatus(t, resRec, 200)
	resolved := decode[struct {
		Status   string `json:"status"`
		Outcome  string `json:"outcome"`
		Decision string `json:"decision_reason"`
	}](t, resRec)
	if resolved.Status != "resolved" || resolved.Outcome != "upheld" {
		t.Fatalf("unexpected resolved dispute: %+v", resolved)
	}

	// Balances restored to 0 for both Alice and Bob.
	for name, tok := range map[string]string{"alice": w.aliceT, "bob": w.bobT} {
		acct := decode[struct {
			BalanceMinor string `json:"balance_minor"`
			Direction    string `json:"direction"`
		}](t, w.get(tok, "/accounts/me"))
		if acct.BalanceMinor != "0" || acct.Direction != "zero" {
			t.Fatalf("%s balance not restored after reversal: %+v", name, acct)
		}
		// Both parties have 2 entries (original + compensating reversal).
		entries := decode[struct {
			Data []struct {
				Kind        string `json:"kind"`
				AmountMinor string `json:"amount_minor"`
			} `json:"data"`
		}](t, w.get(tok, "/accounts/me/entries"))
		if len(entries.Data) != 2 {
			t.Fatalf("%s entries count = %d, want 2: %+v", name, len(entries.Data), entries.Data)
		}
		// Both parties received a dispute decision notification.
		notifs := w.get(tok, "/notifications")
		wantStatus(t, notifs, 200)
		if !strings.Contains(notifs.Body.String(), disp.ID) {
			t.Fatalf("%s missing notification referencing dispute %s", name, disp.ID)
		}
	}

	// Original transaction remained immutable (same amount, same ledger seq, reversed_total_minor == 1500).
	origAfter := decode[struct {
		AmountMinor        string `json:"amount_minor"`
		PostedLedgerSeq    *int64 `json:"posted_ledger_seq"`
		ReversedTotalMinor string `json:"reversed_total_minor"`
	}](t, w.get(w.bobT, "/transactions/"+tx.ID))
	if origAfter.AmountMinor != origBefore.AmountMinor ||
		*origAfter.PostedLedgerSeq != *origBefore.PostedLedgerSeq ||
		origAfter.ReversedTotalMinor != "1500" {
		t.Fatalf("original transaction mutated or missing reversed total: before=%+v after=%+v", origBefore, origAfter)
	}

	assertConsistencyOK(t, w)
}

// QA-022: admin schedules policy default credit limit reduction -> member
// notification arrives BEFORE effective date while old limit still governs
// trades -> advance clock past effective date -> new limit takes effect for
// new proposals while existing posted trades remain untouched.
func TestQA022APIPolicyAndLimitReductionNotice(t *testing.T) {
	w := newQAWorld(t)

	// Bob completes a trade of 6000 (balance = -6000; old limit = 10000).
	t1 := decode[struct {
		ID string `json:"id"`
	}](t, w.post(w.bobT, "/transactions", m{
		"counterparty_member_id": w.aliceM.ID,
		"direction":              "pay",
		"amount_minor":           "6000",
		"description":            "pre-reduction trade",
	}, w.key()))
	wantStatus(t, w.post(w.aliceT, "/transactions/"+t1.ID+"/accept", nil, w.key()), 200)

	// Fetch current policy ETag and schedule a default credit limit reduction from 10000 to 4000.
	polGet := w.get(w.adminT, "/admin/policy")
	wantStatus(t, polGet, 200)
	etag := polGet.Header().Get("ETag")
	patchRec := w.do(req{
		method: "PATCH",
		path:   "/api/v1/admin/policy",
		token:  w.adminT,
		body: m{
			"default_credit_limit_minor": "4000",
			"reason":                     "Seasonal limit tightening",
		},
		hdr: map[string]string{"If-Match": etag},
	})
	wantStatus(t, patchRec, 200)
	patched := decode[struct {
		Policy struct {
			DefaultCreditLimitMinor string `json:"default_credit_limit_minor"`
		} `json:"policy"`
		Pending *struct {
			Pending    bool   `json:"pending"`
			NoticeDays int    `json:"notice_days"`
			Reason     string `json:"reason"`
		} `json:"pending"`
	}](t, patchRec)
	if patched.Policy.DefaultCreditLimitMinor != "10000" {
		t.Fatalf("adverse limit reduction took effect immediately: %+v", patched)
	}
	if patched.Pending == nil || !patched.Pending.Pending || patched.Pending.NoticeDays < 14 {
		t.Fatalf("expected pending scheduled change with >=14d notice, got %+v", patched.Pending)
	}

	// Verify member notification arrives BEFORE effective date and change log lists the pending change.
	notifs := w.get(w.bobT, "/notifications")
	wantStatus(t, notifs, 200)
	if !strings.Contains(strings.ToLower(notifs.Body.String()), "limit") &&
		!strings.Contains(strings.ToLower(notifs.Body.String()), "policy") {
		t.Fatalf("expected policy/limit reduction notice for Bob before effective date: %s", notifs.Body.String())
	}
	logRec := w.get(w.bobT, "/network/policy-log")
	wantStatus(t, logRec, 200)
	if !strings.Contains(logRec.Body.String(), "Seasonal limit tightening") {
		t.Fatalf("policy change log missing scheduled reduction: %s", logRec.Body.String())
	}

	// During notice period (day 5), old limit (10000) still governs: Bob (at -6000) can propose & complete 2000 -> -8000.
	w.env.Clock.Advance(5 * 24 * time.Hour)
	t2Rec := w.post(w.bobT, "/transactions", m{
		"counterparty_member_id": w.aliceM.ID,
		"direction":              "pay",
		"amount_minor":           "2000",
		"description":            "during notice period",
	}, w.key())
	wantStatus(t, t2Rec, 201)
	t2 := decode[struct {
		ID string `json:"id"`
	}](t, t2Rec)
	wantStatus(t, w.post(w.aliceT, "/transactions/"+t2.ID+"/accept", nil, w.key()), 200)

	// Advance clock past the 14-day notice period -> new 4000 limit takes effect.
	w.env.Clock.Advance(10 * 24 * time.Hour)

	// Existing negative balance (-8000) remains untouched, while effective limit is now 4000.
	bobAfter := decode[struct {
		BalanceMinor     string `json:"balance_minor"`
		CreditLimitMinor string `json:"credit_limit_minor"`
		AvailableMinor   string `json:"available_minor"`
	}](t, w.get(w.bobT, "/accounts/me"))
	if bobAfter.BalanceMinor != "-8000" || bobAfter.CreditLimitMinor != "4000" || bobAfter.AvailableMinor != "-4000" {
		t.Fatalf("unexpected Bob account after effective date: %+v", bobAfter)
	}

	// New outgoing proposal that would worsen debt is refused under the new limit.
	refused := w.post(w.bobT, "/transactions", m{
		"counterparty_member_id": w.aliceM.ID,
		"direction":              "pay",
		"amount_minor":           "100",
		"description":            "over tightened limit",
	}, w.key())
	wantProblem(t, refused, 422, "insufficient-available-credit")

	// Existing posted trades remain untouched and consistency check passes.
	for _, id := range []string{t1.ID, t2.ID} {
		txView := decode[struct {
			Status string `json:"status"`
		}](t, w.get(w.bobT, "/transactions/"+id))
		if txView.Status != "completed" {
			t.Fatalf("existing trade %s status changed to %q", id, txView.Status)
		}
	}
	assertConsistencyOK(t, w)
}

// QA-023: member with open dispute blocked (409 blocked with blockers) ->
// resolve blocker -> member with open proposal departs -> open proposal
// cancelled with counterparty notice, account closed/frozen, departed member
// can still read own history & export, cannot trade or view directory, ledger
// zero-sum preserved.
func TestQA023APIMemberDeparture(t *testing.T) {
	w := newQAWorld(t)

	// Complete a trade so Alice has real ledger history to read and export after departure.
	t1 := decode[struct {
		ID string `json:"id"`
	}](t, w.post(w.bobT, "/transactions", m{
		"counterparty_member_id": w.aliceM.ID,
		"direction":              "pay",
		"amount_minor":           "1200",
		"description":            "pre-departure trade",
	}, w.key()))
	wantStatus(t, w.post(w.aliceT, "/transactions/"+t1.ID+"/accept", nil, w.key()), 200)

	// Open a dispute on t1 -> departure must be blocked with 409 blocked listing the dispute.
	dispRec := w.post(w.aliceT, "/disputes", m{
		"transaction_id": t1.ID,
		"category":       "other",
		"statement":      "Checking dispute blocker before departure",
	}, w.key())
	wantStatus(t, dispRec, 201)
	disp := decode[struct {
		ID string `json:"id"`
	}](t, dispRec)

	blockedDep := w.post(w.aliceT, "/me/membership/departure", m{"reason": "leaving"}, w.key())
	wantProblem(t, blockedDep, 409, "blocked")
	if !strings.Contains(blockedDep.Body.String(), t1.ID) {
		t.Fatalf("blocked departure response missing disputed transaction blocker %s: %s", t1.ID, blockedDep.Body.String())
	}

	// Withdraw the dispute to clear the blocker.
	wantStatus(t, w.post(w.aliceT, "/disputes/"+disp.ID+"/withdraw", nil, ""), 200)

	// Create an open proposal involving Alice before she departs (QA-023).
	openProp := decode[struct {
		ID string `json:"id"`
	}](t, w.post(w.aliceT, "/transactions", m{
		"counterparty_member_id": w.bobM.ID,
		"direction":              "pay",
		"amount_minor":           "300",
		"description":            "open at departure",
	}, w.key()))

	// Alice departs via API -> 200, status departed, open proposal auto-cancelled with notice to Bob.
	depRec := w.post(w.aliceT, "/me/membership/departure", m{"reason": "moving away"}, w.key())
	wantStatus(t, depRec, 200)
	dep := decode[struct {
		Status  string `json:"status"`
		Account struct {
			AccountState string `json:"account_state"`
			BalanceMinor string `json:"balance_minor"`
		} `json:"account"`
	}](t, depRec)
	if dep.Status != "departed" || dep.Account.AccountState != "closed" || dep.Account.BalanceMinor != "1200" {
		t.Fatalf("unexpected departure result: %+v", dep)
	}

	// Open proposal was cancelled and counterparty Bob was notified.
	propAfter := decode[struct {
		Status string `json:"status"`
	}](t, w.get(w.bobT, "/transactions/"+openProp.ID))
	if propAfter.Status != "cancelled" {
		t.Fatalf("open proposal status after departure = %q, want cancelled", propAfter.Status)
	}
	bobNotifs := w.get(w.bobT, "/notifications")
	wantStatus(t, bobNotifs, 200)
	if !strings.Contains(strings.ToLower(bobNotifs.Body.String()), "cancel") &&
		!strings.Contains(strings.ToLower(bobNotifs.Body.String()), "left") {
		t.Fatalf("counterparty Bob not notified of cancelled proposal on departure: %s", bobNotifs.Body.String())
	}

	// Departed member can still read own account, entries, and download own export.
	acctRec := w.get(w.aliceT, "/accounts/me")
	wantStatus(t, acctRec, 200)
	entRec := w.get(w.aliceT, "/accounts/me/entries")
	wantStatus(t, entRec, 200)
	if !strings.Contains(entRec.Body.String(), t1.ID) {
		t.Fatalf("departed member lost own ledger history: %s", entRec.Body.String())
	}
	expRec := w.post(w.aliceT, "/exports", m{"scope": "mine", "format": "json"}, w.key())
	wantStatus(t, expRec, 201)
	exp := decode[struct {
		ID          string  `json:"id"`
		Status      string  `json:"status"`
		ArtefactURL *string `json:"artefact_url"`
	}](t, expRec)
	if exp.Status != "complete" || exp.ArtefactURL == nil {
		t.Fatalf("departed member export failed: %+v", exp)
	}
	artRec := w.do(req{method: "GET", path: *exp.ArtefactURL, token: w.aliceT})
	wantStatus(t, artRec, 200)
	zr, err := zip.NewReader(bytes.NewReader(artRec.Body.Bytes()), int64(artRec.Body.Len()))
	if err != nil || len(zr.File) == 0 {
		t.Fatalf("departed member export archive invalid: %v", err)
	}

	// Departed member CANNOT propose trades or view the member directory.
	tradeRefused := w.post(w.aliceT, "/transactions", m{
		"counterparty_member_id": w.bobM.ID,
		"direction":              "pay",
		"amount_minor":           "100",
		"description":            "after departure",
	}, w.key())
	if tradeRefused.Code != 403 {
		t.Fatalf("departed member trade status = %d, want 403; body=%s", tradeRefused.Code, tradeRefused.Body.String())
	}
	dirRefused := w.get(w.aliceT, "/members")
	if dirRefused.Code != 403 {
		t.Fatalf("departed member directory status = %d, want 403; body=%s", dirRefused.Code, dirRefused.Body.String())
	}

	// Network ledger zero-sum and audit chain remain clean.
	assertConsistencyOK(t, w)
}
