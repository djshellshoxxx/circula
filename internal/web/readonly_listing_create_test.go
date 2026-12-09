package web

import (
	"database/sql"
	"io"
	"net/http"
	"net/url"
	"reflect"
	"strings"
	"testing"

	"github.com/djshellshoxxx/circula/internal/domain"
	"github.com/djshellshoxxx/circula/internal/service"
)

// PER-001 / FR-021: refreshed membership governs direct URLs and cached forms.
// Legitimate creates and membership commands are outside read/refusal snapshots.
func TestReadonlyMembershipListingCreateHTTP(t *testing.T) {
	w := newWorld(t)
	owned, err := w.env.Svc.CreateListing(w.env.Ctx, w.alice, w.net.ID, service.ListingInput{
		Type: domain.ListingOffer, Title: "Existing listing", IdempotencyKey: w.env.Key(),
	})
	if err != nil {
		t.Fatal("RL_FIXTURE_LISTING")
	}
	b := w.browser(t)
	readonlyListingLogin(t, b)
	createPath := w.base() + "/listings/new"
	editPath := w.base() + "/listings/" + owned.ID + "/edit"
	staleCreate := readonlyListingRequest(t, b, http.MethodGet, createPath, nil, nil)
	readonlyListingCheckForm(t, staleCreate, createPath)
	staleEdit := readonlyListingRequest(t, b, http.MethodGet, editPath, nil, nil)
	if staleEdit.Status != http.StatusOK || staleEdit.csrf() == "" {
		t.Fatal("RL_FIXTURE_EDIT_FORM")
	}
	values := func(kind, price string) url.Values {
		return url.Values{"type": {kind}, "title": {"Membership listing " + kind},
			"description": {"Membership boundary"}, "price": {price}, "status": {"active"}}
	}
	checkRefused := func(t *testing.T, p *pg, status int, marker string) {
		t.Helper()
		wantBody := "You do not have access to this page."
		if status == http.StatusNotFound {
			wantBody = "We could not find that page. It may not exist, or you may not have access to it."
		}
		if p.Status != status || !strings.Contains(p.Body, wantBody) || strings.Contains(p.Body, `action="`+createPath+`"`) ||
			strings.Contains(p.Body, `action="`+editPath+`"`) ||
			strings.Contains(p.Body, `name="title"`) || strings.Contains(p.Body, `name="price"`) ||
			strings.Contains(p.Body, `name="type"`) {
			t.Error(marker)
		}
	}
	for _, stage := range []struct {
		name, kind string
		active     bool
		prepare    func() error
	}{
		{name: "active", kind: "offer", active: true},
		{name: "suspended", prepare: func() error {
			return w.env.Svc.SuspendMember(w.env.Ctx, w.admin, w.net.ID, w.aliceM.ID, "review")
		}},
		{name: "restored", kind: "request", active: true, prepare: func() error {
			return w.env.Svc.RestoreMember(w.env.Ctx, w.admin, w.net.ID, w.aliceM.ID, "review complete")
		}},
		{name: "departed", prepare: func() error {
			_, err := w.env.Svc.DepartMember(w.env.Ctx, w.alice, w.net.ID,
				service.DepartInput{MemberID: w.aliceM.ID, Reason: "left"})
			return err
		}},
	} {
		t.Run(stage.name, func(t *testing.T) {
			if stage.prepare != nil {
				if err := stage.prepare(); err != nil {
					t.Fatal("RL_MEMBERSHIP_TRANSITION")
				}
			}
			// Capture after the legitimate transition, including its audit/notices.
			before := readonlyListingSnapshot(t, w)
			var form *pg
			t.Run("direct_get", func(t *testing.T) {
				form = readonlyListingRequest(t, b, http.MethodGet, createPath, nil, nil)
				if stage.active {
					readonlyListingCheckForm(t, form, createPath)
				} else {
					checkRefused(t, form, http.StatusForbidden, "RL_CREATE_GET_MEMBERSHIP")
				}
			})
			if !stage.active {
				for _, input := range []struct{ name, price, marker string }{
					{"stale_valid_price", "1.25", "RL_CREATE_POST_VALID_MEMBERSHIP"},
					{"stale_malformed_price", "not-a-price", "RL_CREATE_POST_PRICE_MEMBERSHIP"},
				} {
					t.Run(input.name, func(t *testing.T) {
						p := readonlyListingRequest(t, b, http.MethodPost, createPath, staleCreate, values("offer", input.price))
						checkRefused(t, p, http.StatusForbidden, input.marker)
					})
				}
				t.Run("edit_get_preserved", func(t *testing.T) {
					p := readonlyListingRequest(t, b, http.MethodGet, editPath, nil, nil)
					checkRefused(t, p, http.StatusNotFound, "RL_EDIT_GET_PRESERVED")
				})
				t.Run("stale_edit_preserved", func(t *testing.T) {
					p := readonlyListingRequest(t, b, http.MethodPost, editPath, staleEdit, values("offer", "not-a-price"))
					checkRefused(t, p, http.StatusForbidden, "RL_EDIT_POST_PRESERVED")
				})
			}
			if !reflect.DeepEqual(readonlyListingSnapshot(t, w), before) {
				t.Error("RL_READ_OR_REFUSAL_WROTE_STATE")
			}
			if stage.active {
				t.Run("successful_create", func(t *testing.T) {
					p := readonlyListingRequest(t, b, http.MethodPost, createPath, form, values(stage.kind, "1.25"))
					if p.Status != http.StatusOK || p.URL != w.base()+"/listings" {
						t.Fatal("RL_ACTIVE_CREATE_REDIRECT")
					}
					after := readonlyListingSnapshot(t, w)
					if len(after.Listings) != len(before.Listings)+1 {
						t.Fatal("RL_ACTIVE_CREATE_COUNT")
					}
					found := 0
					for _, listing := range after.Listings {
						if listing.Title == "Membership listing "+stage.kind && listing.MemberID == w.aliceM.ID &&
							listing.Type == stage.kind && listing.Description == "Membership boundary" &&
							listing.Price.Valid && listing.Price.Int64 == 125 && listing.Status == "active" {
							found++
						}
					}
					if found != 1 {
						t.Error("RL_ACTIVE_CREATE_STORED_VALUES")
					}
					if !reflect.DeepEqual(after.Accounts, before.Accounts) || after.LedgerSeq != before.LedgerSeq ||
						after.Transactions != before.Transactions || after.Entries != before.Entries || after.StatusEvents != before.StatusEvents {
						t.Error("RL_ACTIVE_CREATE_TOUCHED_LEDGER")
					}
				})
			}
		})
	}
}

// Membership eligibility must preserve the existing active frozen-network GET.
func TestReadonlyListingCreateActiveFrozenFormHTTP(t *testing.T) {
	w := newWorld(t)
	b := w.browser(t)
	readonlyListingLogin(t, b)
	w.env.Svc.FreezeNetwork(w.net.ID, "ledger check")
	before := readonlyListingSnapshot(t, w)
	path := w.base() + "/listings/new"
	p := readonlyListingRequest(t, b, http.MethodGet, path, nil, nil)
	readonlyListingCheckForm(t, p, path)
	if !strings.Contains(p.Body, "read-only while its ledger is being checked") {
		t.Error("RL_FROZEN_FORM_BANNER")
	}
	if !reflect.DeepEqual(readonlyListingSnapshot(t, w), before) {
		t.Error("RL_FROZEN_FORM_WROTE_STATE")
	}
}

func readonlyListingCheckForm(t *testing.T, p *pg, path string) {
	t.Helper()
	if p.Status != http.StatusOK || p.csrf() == "" || p.idem() == "" ||
		strings.Count(p.Body, `<form method="post" action="`+path+`" novalidate>`) != 1 ||
		!strings.Contains(p.Body, `type="radio" name="type" value="offer"`) ||
		!strings.Contains(p.Body, `type="radio" name="type" value="request"`) ||
		!strings.Contains(p.Body, `name="title"`) || !strings.Contains(p.Body, `name="description"`) ||
		!strings.Contains(p.Body, `name="price"`) || !strings.Contains(p.Body, `<button type="submit">Publish listing</button>`) {
		t.Error("RL_ACTIVE_CREATE_FORM")
	}
}

// Use the real cookie jar and middleware, with same-origin POSTs. Keep failures
// bodyless even during fixture login or transport errors (forms contain tokens).
func readonlyListingLogin(t *testing.T, b *browser) {
	t.Helper()
	form := readonlyListingRequest(t, b, http.MethodGet, "/login", nil, nil)
	p := readonlyListingRequest(t, b, http.MethodPost, "/login", form,
		url.Values{"login": {"alice@example.org"}, "password": {testPW}})
	if p.Status != http.StatusOK || strings.Contains(p.Body, `id="error-summary"`) || p.URL == "/login" {
		t.Fatal("RL_FIXTURE_LOGIN")
	}
}

func readonlyListingRequest(t *testing.T, b *browser, method, path string, from *pg, values url.Values) *pg {
	t.Helper()
	var body io.Reader
	if method == http.MethodPost {
		if from == nil || from.csrf() == "" {
			t.Fatal("RL_REQUEST_CSRF_FIXTURE")
		}
		values.Set("csrf", from.csrf())
		if from.idem() != "" {
			values.Set("idem", from.idem())
		}
		body = strings.NewReader(values.Encode())
	}
	req, err := http.NewRequest(method, b.url+path, body)
	if err != nil {
		t.Fatal("RL_REQUEST_BUILD")
	}
	if method == http.MethodPost {
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		req.Header.Set("Origin", b.url)
	}
	resp, err := b.c.Do(req)
	if err != nil {
		t.Fatal("RL_REQUEST_TRANSPORT")
	}
	data, readErr := io.ReadAll(resp.Body)
	closeErr := resp.Body.Close()
	if readErr != nil || closeErr != nil {
		t.Fatal("RL_RESPONSE_READ")
	}
	return &pg{Status: resp.StatusCode, Body: string(data), Header: resp.Header, URL: resp.Request.URL.Path}
}

type readonlyListingRow struct {
	ID, MemberID, Type, Title, Description, Status string
	Price                                          sql.NullInt64
	CreatedAt, UpdatedAt                           int64
}

type readonlyListingAccount struct {
	ID                string
	MemberID          sql.NullString
	Balance, Reserved int64
}

type readonlyListingState struct {
	Listings                                       []readonlyListingRow
	Accounts                                       []readonlyListingAccount
	LedgerSeq, Transactions, Entries, StatusEvents int64
	Audit, Notifications, Idempotency              int64
}

func readonlyListingSnapshot(t *testing.T, w *world) readonlyListingState {
	t.Helper()
	var state readonlyListingState
	err := w.env.Store.DB().QueryRow(`SELECT ledger_seq,
		(SELECT COUNT(*) FROM transactions WHERE network_id = networks.id),
		(SELECT COUNT(*) FROM entries WHERE network_id = networks.id),
		(SELECT COUNT(*) FROM transaction_status_events WHERE network_id = networks.id),
		(SELECT COUNT(*) FROM audit_events WHERE network_id = networks.id),
		(SELECT COUNT(*) FROM notifications WHERE network_id = networks.id),
		(SELECT COUNT(*) FROM idempotency_keys WHERE network_id = networks.id)
		FROM networks WHERE id = ?`, w.net.ID).Scan(&state.LedgerSeq, &state.Transactions, &state.Entries,
		&state.StatusEvents, &state.Audit, &state.Notifications, &state.Idempotency)
	if err != nil {
		t.Fatal("RL_SNAPSHOT_COUNTS")
	}
	rows, err := w.env.Store.DB().Query(`SELECT id, member_id, type, title, description, status, price, created_at, updated_at
		FROM listings WHERE network_id = ? ORDER BY id`, w.net.ID)
	if err != nil {
		t.Fatal("RL_SNAPSHOT_LISTINGS")
	}
	for rows.Next() {
		var listing readonlyListingRow
		if rows.Scan(&listing.ID, &listing.MemberID, &listing.Type, &listing.Title, &listing.Description,
			&listing.Status, &listing.Price, &listing.CreatedAt, &listing.UpdatedAt) != nil {
			_ = rows.Close()
			t.Fatal("RL_SNAPSHOT_LISTING_ROW")
		}
		state.Listings = append(state.Listings, listing)
	}
	rowErr, closeErr := rows.Err(), rows.Close()
	if rowErr != nil || closeErr != nil {
		t.Fatal("RL_SNAPSHOT_LISTING_READ")
	}
	rows, err = w.env.Store.DB().Query(`SELECT id, member_id, balance,
		(SELECT COALESCE(SUM(amount), 0) FROM transactions WHERE network_id = accounts.network_id
		 AND payer_account_id = accounts.id AND status = 'proposed' AND kind = 'trade'
		 AND expires_at > ? AND created_by = accounts.member_id)
		FROM accounts WHERE network_id = ? ORDER BY id`, w.env.Clock.Now().UnixMilli(), w.net.ID)
	if err != nil {
		t.Fatal("RL_SNAPSHOT_ACCOUNTS")
	}
	for rows.Next() {
		var account readonlyListingAccount
		if rows.Scan(&account.ID, &account.MemberID, &account.Balance, &account.Reserved) != nil {
			_ = rows.Close()
			t.Fatal("RL_SNAPSHOT_ACCOUNT_ROW")
		}
		state.Accounts = append(state.Accounts, account)
	}
	rowErr, closeErr = rows.Err(), rows.Close()
	if rowErr != nil || closeErr != nil {
		t.Fatal("RL_SNAPSHOT_ACCOUNT_READ")
	}
	return state
}
