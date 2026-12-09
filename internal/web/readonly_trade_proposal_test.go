package web

import (
	"archive/zip"
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"net/url"
	"strings"
	"testing"

	"github.com/djshellshoxxx/circula/internal/service"
)

// PER-001 / PER-021: own records stay readable after a membership change,
// but an ineligible member is never offered a proposal or a usable stale form.
func TestReadonlyMembershipTradeProposalHTTP(t *testing.T) {
	w := newWorld(t)
	b := w.browser(t)
	b.login("alice@example.org")
	base := w.base()
	proposal := base + "/trades/new"
	proposalHref := `href="` + proposal + `"`

	post := func(t *testing.T, path string, from *pg, values url.Values) *pg {
		t.Helper()
		if from.csrf() == "" {
			t.Fatal("readonly proposal fixture lacks CSRF token")
		}
		values.Set("csrf", from.csrf())
		if from.idem() != "" {
			values.Set("idem", from.idem())
		}
		req, err := http.NewRequest(http.MethodPost, b.url+path, strings.NewReader(values.Encode()))
		if err != nil {
			t.Fatal("readonly proposal request could not be built")
		}
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		req.Header.Set("Origin", b.url)
		return b.do(req)
	}
	values := func(step string) url.Values {
		return url.Values{"step": {step}, "counterparty_id": {w.bobM.ID}, "direction": {"pay"}, "amount": {"1.00"}, "note": {"membership boundary"}}
	}
	checkForm := func(t *testing.T, form *pg) {
		t.Helper()
		if form.Status != http.StatusOK {
			t.Error("active proposal form was not readable")
		}
		if strings.Count(form.Body, `<form method="post" action="`+proposal+`" novalidate>`) != 1 ||
			!strings.Contains(form.Body, `name="step" value="review"`) || form.csrf() == "" || form.idem() == "" {
			t.Error("active proposal form lost its valid review action")
		}
		if strings.Count(form.Body, `<option value="`) != 3 ||
			strings.Count(form.Body, `value="`+w.bobM.ID+`">bob@example.org</option>`) != 1 ||
			strings.Count(form.Body, `value="`+w.adminM.ID+`">Founder</option>`) != 1 {
			t.Error("active proposal form lost its two real counterparties")
		}
		if strings.Contains(form.Body, "There is no other active member to trade with yet.") {
			t.Error("active proposal form falsely reported no counterparty")
		}
	}
	checkRefused := func(t *testing.T, p *pg) {
		t.Helper()
		if p.Status != http.StatusForbidden {
			t.Error("inactive proposal request did not preserve the membership refusal boundary")
		}
		if strings.Contains(p.Body, `<form method="post" action="`+proposal+`"`) ||
			strings.Contains(p.Body, `name="step" value="confirm"`) || strings.Contains(p.Body, `name="step" value="review"`) {
			t.Error("inactive proposal request did not preserve the membership refusal boundary")
		}
		if strings.Contains(p.Body, "There is no other active member to trade with yet.") {
			t.Error("inactive proposal request did not preserve the membership refusal boundary")
		}
		if strings.Contains(p.Body, "See the member directory") {
			t.Error("inactive proposal request did not preserve the membership refusal boundary")
		}
	}

	// Preserve a real form and a valid review before changing membership.
	// The same authenticated browser and tokens are used after each transition.
	staleForm := b.get(proposal)
	checkForm(t, staleForm)
	staleReview := post(t, proposal, staleForm, values("review"))
	if staleReview.Status != http.StatusOK || staleReview.csrf() == "" || staleReview.idem() == "" ||
		!strings.Contains(staleReview.Body, `name="step" value="confirm"`) ||
		!strings.Contains(staleReview.Body, `name="step" value="back"`) ||
		!strings.Contains(staleReview.Body, "You pay bob@example.org 1.00 credit") {
		t.Fatal("active proposal fixture did not produce a valid review")
	}

	for _, stage := range []struct {
		name    string
		active  bool
		prepare func() error
	}{
		{name: "active", active: true},
		{name: "suspended", prepare: func() error {
			return w.env.Svc.SuspendMember(w.env.Ctx, w.admin, w.net.ID, w.aliceM.ID, "review")
		}},
		{name: "restored", active: true, prepare: func() error {
			return w.env.Svc.RestoreMember(w.env.Ctx, w.admin, w.net.ID, w.aliceM.ID, "review complete")
		}},
		{name: "departed", prepare: func() error {
			_, err := w.env.Svc.DepartMember(w.env.Ctx, w.alice, w.net.ID, service.DepartInput{MemberID: w.aliceM.ID, Reason: "left"})
			return err
		}},
	} {
		t.Run(stage.name, func(t *testing.T) {
			if stage.prepare != nil {
				if err := stage.prepare(); err != nil {
					t.Fatal("readonly proposal membership transition failed")
				}
			}
			// Transition audit/notifications belong to the legitimate command.
			before := readonlyProposalSnapshot(t, w)
			var history *pg
			for _, list := range []struct {
				name  string
				links int
			}{{"trades", 1}, {"history", 2}} {
				t.Run(list.name, func(t *testing.T) {
					p := b.get(base + "/" + list.name)
					if p.Status != http.StatusOK {
						t.Error("own trade records were not readable")
					}
					wantLinks := 0
					if stage.active {
						wantLinks = list.links
					}
					if strings.Count(p.Body, proposalHref) != wantLinks {
						t.Error("proposal links did not match current membership")
					}
					if list.name == "history" {
						history = p
						if !strings.Contains(p.Body, "No pending trades.") ||
							!strings.Contains(p.Body, "Nothing here yet. Once you trade, each entry shows who paid whom, the signed amount, its status and ledger reference.") ||
							!strings.Contains(p.Body, `href="`+base+`/audit"`) ||
							!strings.Contains(p.Body, `<form method="post" action="`+base+`/export" data-loading-ignore>`) {
							t.Error("own empty history lost its explanation or readable actions")
						}
					}
				})
			}
			t.Run("proposal_get", func(t *testing.T) {
				p := b.get(proposal)
				if stage.active {
					checkForm(t, p)
				} else {
					checkRefused(t, p)
				}
			})
			if !stage.active {
				for _, step := range []string{"review", "back", "confirm"} {
					t.Run("stale_"+step, func(t *testing.T) {
						from := staleReview
						if step == "review" {
							from = staleForm
						}
						checkRefused(t, post(t, proposal, from, values(step)))
					})
				}
			}
			if readonlyProposalSnapshot(t, w) != before {
				t.Error("read or refused proposal request changed trade state")
			}

			t.Run("own_export", func(t *testing.T) {
				beforeExport := readonlyProposalSnapshot(t, w)
				download := post(t, base+"/export", history, url.Values{"format": {"json"}})
				if download.Status != http.StatusOK || download.Header.Get("Content-Type") != "application/zip" ||
					!strings.Contains(download.Header.Get("Content-Disposition"), "-mine-json.zip") {
					t.Fatal("own transaction export was not downloadable")
				}
				archive, err := zip.NewReader(bytes.NewReader([]byte(download.Body)), int64(len(download.Body)))
				if err != nil {
					t.Fatal("own transaction export was not a valid archive")
				}
				files := map[string]int{}
				for _, file := range archive.File {
					files[file.Name]++
					r, err := file.Open()
					if err != nil {
						t.Fatal("own transaction export file could not be opened")
					}
					data, readErr := io.ReadAll(r)
					closeErr := r.Close()
					if readErr != nil || closeErr != nil || !json.Valid(data) {
						t.Fatal("own transaction export file was incomplete")
					}
					if file.Name == "mine.json" {
						var document struct {
							Scope  service.ExportScope          `json:"scope"`
							Tables map[string][]json.RawMessage `json:"tables"`
						}
						if json.Unmarshal(data, &document) != nil || document.Scope != service.ExportMine ||
							len(document.Tables) != 2 || document.Tables["transactions"] == nil || document.Tables["entries"] == nil ||
							len(document.Tables["transactions"]) != 0 || len(document.Tables["entries"]) != 0 {
							t.Error("own transaction export did not preserve empty own records")
						}
					}
					if file.Name == "manifest.json" {
						var manifest service.Manifest
						if json.Unmarshal(data, &manifest) != nil || manifest.Scope != service.ExportMine ||
							manifest.Format != service.FormatJSON || manifest.NetworkID != w.net.ID {
							t.Error("own transaction export manifest had the wrong scope")
						}
					}
				}
				if len(archive.File) != 2 || files["manifest.json"] != 1 || files["mine.json"] != 1 {
					t.Error("own transaction export had the wrong file set")
				}
				// Export is a real audited command, unlike the reads/refusals above.
				beforeExport.Audit++
				if readonlyProposalSnapshot(t, w) != beforeExport {
					t.Error("own export changed trade state beyond its audit event")
				}
			})
		})
	}
}

type readonlyProposalState struct {
	Balances, Reserved, PartyTransactions [2]int64
	LedgerSeq, Transactions, Entries      int64
	StatusEvents, Audit, Notifications    int64
}

func readonlyProposalSnapshot(t *testing.T, w *world) readonlyProposalState {
	t.Helper()
	var state readonlyProposalState
	err := w.env.Store.DB().QueryRow(`SELECT ledger_seq,
		(SELECT COUNT(*) FROM transactions WHERE network_id = networks.id),
		(SELECT COUNT(*) FROM entries WHERE network_id = networks.id),
		(SELECT COUNT(*) FROM transaction_status_events WHERE network_id = networks.id),
		(SELECT COUNT(*) FROM audit_events WHERE network_id = networks.id),
		(SELECT COUNT(*) FROM notifications WHERE network_id = networks.id)
		FROM networks WHERE id = ?`, w.net.ID).Scan(&state.LedgerSeq, &state.Transactions, &state.Entries, &state.StatusEvents, &state.Audit, &state.Notifications)
	if err != nil {
		t.Fatal("readonly proposal state counts could not be read")
	}
	for i, member := range []string{w.aliceM.ID, w.bobM.ID} {
		err := w.env.Store.DB().QueryRow(`SELECT balance,
			(SELECT COALESCE(SUM(amount), 0) FROM transactions WHERE network_id = accounts.network_id
			 AND payer_account_id = accounts.id AND status = 'proposed' AND kind = 'trade'
			 AND expires_at > ? AND created_by = accounts.member_id),
			(SELECT COUNT(*) FROM transactions WHERE network_id = accounts.network_id
			 AND (payer_account_id = accounts.id OR payee_account_id = accounts.id))
			FROM accounts WHERE network_id = ? AND member_id = ?`,
			w.env.Clock.Now().UnixMilli(), w.net.ID, member).Scan(&state.Balances[i], &state.Reserved[i], &state.PartyTransactions[i])
		if err != nil {
			t.Fatal("readonly proposal account state could not be read")
		}
	}
	return state
}
