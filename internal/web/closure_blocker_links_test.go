package web

import (
	"encoding/xml"
	"html/template"
	"net/http"
	"net/http/httptest"
	"net/url"
	"reflect"
	"strings"
	"testing"

	"github.com/djshellshoxxx/circula/internal/domain"
	"github.com/djshellshoxxx/circula/internal/service"
	"github.com/djshellshoxxx/circula/internal/testutil"
)

// PER-017 imports J7's item links. Use real unresolved disputes, an independent
// administrator, and the actual anchors in the closure list on GET and refusal.
func TestClosureBlockerLinksHTTP(t *testing.T) {
	for _, stale := range []bool{false, true} {
		name := "blocked_preview"
		if stale {
			name = "stale_preview"
		}
		t.Run(name, func(t *testing.T) {
			w := newWorld(t)
			br := w.browser(t)
			br.login("admin@example.org")
			base := w.base() + "/admin/network"
			txs := []*domain.Transaction{
				w.env.Trade(w.net.ID, w.alice, w.bob, w.aliceM, w.bobM, 1000),
				w.env.Trade(w.net.ID, w.bob, w.alice, w.bobM, w.aliceM, 500),
			}
			clean := br.get(base)
			if clean.Status != http.StatusOK || !strings.Contains(clean.Body, `action="`+base+`/close"`) {
				t.Fatal("clean closure preview lost its form")
			}
			disputes := make([]*domain.Dispute, 0, len(txs))
			for _, tx := range txs {
				if tx.IsParty(w.adminM.ID) {
					t.Fatal("closure fixture administrator is a transaction party")
				}
				disputes = append(disputes, testutil.Must(w.env.Svc.OpenDispute(w.env.Ctx, w.alice, w.net.ID, service.OpenDisputeInput{
					TxID: tx.ID, Category: "quality", Statement: "closure link fixture", IdempotencyKey: w.env.Key(),
				})))
			}
			reviewed := testutil.Must(w.env.Svc.StartDisputeReview(w.env.Ctx, w.admin, w.net.ID, disputes[1].ID))
			if reviewed.Status != domain.DisputeUnderReview {
				t.Fatal("closure fixture is not under review")
			}
			before := closureLinkSnapshot(t, w, txs, disputes)
			form := clean
			if !stale {
				form = br.get(base)
				closureLinkedItems(t, w, br, form, txs, disputes)
			}
			// Even a formerly clean form must be checked against current blockers.
			refused := br.post(base+"/close", form, url.Values{"reason": {"Planned closure"}, "confirm": {w.net.Slug}, "notice_days": {"45"}})
			if refused.Status != http.StatusUnprocessableEntity {
				t.Fatal("blocked closure scheduling was not refused")
			}
			closureLinkedItems(t, w, br, refused, txs, disputes)
			after := closureLinkSnapshot(t, w, txs, disputes)
			if !reflect.DeepEqual(before, after) {
				t.Fatal("closure reads or refusal changed sampled state")
			}
			closureLinkExports(t, w, br, refused)
		})
	}
}

// DOM-021's existing insufficient-credit reversal fixture leaves the original
// transaction disputed while the independent decision awaits posting.
func TestClosurePostingPendingBlockerLinkHTTP(t *testing.T) {
	w := newWorld(t)
	carol, carolM := w.env.Member(w.admin, w.net, "carol@example.org")
	tx := w.env.Trade(w.net.ID, w.alice, w.bob, w.aliceM, w.bobM, 5000)
	w.env.Trade(w.net.ID, w.bob, carol, w.bobM, carolM, 15000)
	d := testutil.Must(w.env.Svc.OpenDispute(w.env.Ctx, w.alice, w.net.ID, service.OpenDisputeInput{
		TxID: tx.ID, Category: "quality", Statement: "closure posting pending fixture", IdempotencyKey: w.env.Key(),
	}))
	d = testutil.Must(w.env.Svc.ResolveDispute(w.env.Ctx, w.admin, w.net.ID, service.ResolveInput{
		DisputeID: d.ID, Outcome: domain.OutcomeUpheld, Rationale: "not delivered", IdempotencyKey: w.env.Key(),
	}))
	if d.Status != domain.DisputePostingPending {
		t.Fatal("closure fixture did not reach posting pending")
	}
	txs, disputes := []*domain.Transaction{tx}, []*domain.Dispute{d}
	br := w.browser(t)
	br.login("admin@example.org")
	before := closureLinkSnapshot(t, w, txs, disputes)
	p := br.get(w.base() + "/admin/network")
	closureLinkedItems(t, w, br, p, txs, disputes)
	refused := br.post(w.base()+"/admin/network/close", p, url.Values{"reason": {"Planned closure"}, "confirm": {w.net.Slug}})
	if refused.Status != http.StatusUnprocessableEntity {
		t.Fatal("posting pending closure scheduling was not refused")
	}
	closureLinkedItems(t, w, br, refused, txs, disputes)
	if !reflect.DeepEqual(before, closureLinkSnapshot(t, w, txs, disputes)) {
		t.Fatal("posting pending closure refusal changed sampled state")
	}
}

func closureLinkSnapshot(t *testing.T, w *world, txs []*domain.Transaction, disputes []*domain.Dispute) []any {
	t.Helper()
	snapshot := []any{
		testutil.Must(w.env.Svc.GetNetwork(w.env.Ctx, w.admin, w.net.ID)),
		networkSideEffectCounts(t, w),
		testutil.Must(w.env.Svc.GetBalance(w.env.Ctx, w.alice, w.net.ID)),
		testutil.Must(w.env.Svc.GetBalance(w.env.Ctx, w.bob, w.net.ID)),
	}
	for _, tx := range txs {
		snapshot = append(snapshot, testutil.Must(w.env.Svc.GetTransaction(w.env.Ctx, w.admin, w.net.ID, tx.ID)))
	}
	for _, d := range disputes {
		snapshot = append(snapshot, testutil.Must(w.env.Svc.GetDispute(w.env.Ctx, w.admin, w.net.ID, d.ID)))
	}
	return snapshot
}

func closureLinkedItems(t *testing.T, w *world, br *browser, p *pg, txs []*domain.Transaction, disputes []*domain.Dispute) {
	t.Helper()
	if p.Status >= http.StatusInternalServerError || !strings.Contains(p.Body, "Closing cannot be announced until these are resolved:") ||
		strings.Contains(p.Body, `action="`+w.base()+`/admin/network/close"`) {
		t.Fatal("blocked closure page lost its refusal or exposed a close form")
	}
	rows := closureBlockerList(t, p.Body)
	if len(rows) != len(txs) {
		t.Fatal("closure blocker count is incorrect")
	}
	for i, tx := range txs {
		href := ""
		for _, row := range rows {
			if row.Text == "disputed transaction "+tx.ID {
				href = row.Href
			}
		}
		if href == "" {
			t.Fatal("closure blocker link is missing")
		}
		if href != w.base()+"/trades/"+tx.ID {
			t.Fatal("closure blocker link has the wrong destination")
		}
		item := br.get(href)
		disputeHref := w.base() + "/disputes/" + disputes[i].ID
		// An independent administrator's trade view need not print the raw
		// transaction ID. Verify identity through the actual case relationship.
		if item.Status != http.StatusOK || item.URL != href ||
			!strings.Contains(item.Body, `href="`+disputeHref+`"`) {
			t.Fatal("closure blocker does not reach the matching trade and dispute")
		}
		detail := br.get(disputeHref)
		if detail.Status != http.StatusOK || detail.URL != disputeHref ||
			!strings.Contains(detail.Body, `href="`+href+`"`) ||
			!strings.Contains(detail.Body, `<dd>`+template.HTMLEscapeString(disputes[i].Statement)+`</dd>`) {
			t.Fatal("closure administrator cannot follow the matching dispute")
		}
	}
}

// Parse only the closure section's actual blocker list, not a matching link
// elsewhere in the document. The fragment is ordinary XML-compatible markup.
func closureBlockerList(t *testing.T, body string) []struct{ Text, Href string } {
	t.Helper()
	start := strings.Index(body, `<section aria-labelledby="close-h">`)
	if start < 0 {
		t.Fatal("closure section is missing")
	}
	section := body[start:]
	end := strings.Index(section, "</section>")
	if end < 0 {
		t.Fatal("closure section is incomplete")
	}
	section = section[:end]
	start = strings.Index(section, `<ul class="rows">`)
	if start < 0 {
		t.Fatal("closure blocker list is missing")
	}
	list := section[start:]
	end = strings.Index(list, "</ul>")
	if end < 0 {
		t.Fatal("closure blocker list is incomplete")
	}
	var parsed struct {
		Items []struct {
			Text   string `xml:",chardata"`
			Anchor []struct {
				Href string `xml:"href,attr"`
				Text string `xml:",chardata"`
			} `xml:"a"`
		} `xml:"li"`
	}
	if xml.Unmarshal([]byte(list[:end+len("</ul>")]), &parsed) != nil {
		t.Fatal("closure blocker list is not parseable")
	}
	var rows []struct{ Text, Href string }
	for _, item := range parsed.Items {
		row := struct{ Text, Href string }{Text: item.Text}
		if len(item.Anchor) > 1 {
			t.Fatal("closure blocker has ambiguous links")
		}
		for _, anchor := range item.Anchor {
			row.Text += anchor.Text
			row.Href = anchor.Href
		}
		rows = append(rows, row)
	}
	return rows
}

func closureLinkExports(t *testing.T, w *world, br *browser, p *pg) {
	t.Helper()
	path := w.base() + "/admin/exports"
	if !strings.Contains(p.Body, `href="`+path+`"`) {
		t.Fatal("blocked closure page lost export navigation")
	}
	export := br.get(path)
	if export.Status != http.StatusOK {
		t.Fatal("blocked closure export page is unavailable")
	}
	for _, format := range []string{"csv", "json"} {
		download := br.post(path, export, url.Values{"scope": {"ledger"}, "format": {format}})
		if download.Status != http.StatusOK || download.Header.Get("Content-Type") != "application/zip" || !strings.HasPrefix(download.Body, "PK") {
			t.Fatal("blocked closure export did not download")
		}
	}
}

func TestClosureBlockerDestinationAuthorizationHTTP(t *testing.T) {
	w := newWorld(t)
	tx := w.env.Trade(w.net.ID, w.alice, w.bob, w.aliceM, w.bobM, 1000)
	dispute := testutil.Must(w.env.Svc.OpenDispute(w.env.Ctx, w.alice, w.net.ID, service.OpenDisputeInput{
		TxID: tx.ID, Category: "quality", Statement: "closure authorization fixture", IdempotencyKey: w.env.Key(),
	}))
	admin := w.browser(t)
	admin.login("admin@example.org")
	p := admin.get(w.base() + "/admin/network")
	rows := closureBlockerList(t, p.Body)
	if len(rows) != 1 || rows[0].Href == "" {
		t.Fatal("closure blocker link is missing")
	}
	href := rows[0].Href
	w.env.Member(w.admin, w.net, "outside@example.org")
	outside := w.browser(t)
	outside.login("outside@example.org")
	if outside.get(href).Status != http.StatusNotFound || outside.get(w.base()+"/admin/network").Status != http.StatusForbidden {
		t.Fatal("closure link broadened ordinary member authority")
	}
	w.env.Person("nonmember@example.org")
	nonmember := w.browser(t)
	nonmember.login("nonmember@example.org")
	if nonmember.get(href).Status != http.StatusNotFound || nonmember.get(w.base()+"/admin/network").Status != http.StatusNotFound {
		t.Fatal("closure link exposed a network to a nonmember")
	}
	other, _ := w.env.Network(w.admin, "elsewhere", nil)
	if admin.get("/n/"+other.Slug+"/trades/"+tx.ID).Status != http.StatusNotFound {
		t.Fatal("closure target crossed the network boundary")
	}
	if admin.get(w.base()+"/trades/018f0000-0000-7000-8000-ffffffffffff").Status != http.StatusNotFound {
		t.Fatal("missing closure target did not return not found")
	}
	anonymous := w.browser(t)
	redirectURL := ""
	anonymous.c.CheckRedirect = func(req *http.Request, via []*http.Request) error {
		redirectURL = req.URL.RequestURI()
		return nil
	}
	got := anonymous.get(href)
	// Authentication retains the requested local path in next. That path can
	// legitimately contain the caller-supplied UUID without exposing a record.
	if got.Status != http.StatusOK || got.URL != "/login" || redirectURL != "/login?next="+url.QueryEscape(href) ||
		!strings.Contains(got.Body, `<form method="post" action="/login" novalidate>`) ||
		!strings.Contains(got.Body, `name="password" type="password"`) ||
		!strings.Contains(got.Body, `<input type="hidden" name="next" value="`+template.HTMLEscapeString(href)+`">`) {
		t.Fatal("closure target lost authentication or its requested return path")
	}
	if strings.Contains(got.Body, `<dl class="kv">`) || strings.Contains(got.Body, `href="`+href+`"`) ||
		strings.Contains(got.Body, `href="`+w.base()+`/disputes/`+dispute.ID+`"`) ||
		strings.Contains(got.Body, "closure authorization fixture") {
		t.Fatal("anonymous closure target exposed trade or dispute content")
	}
	// Same saved administrator role; apply the existing MFA setting after setup.
	svc, err := service.New(w.env.Store, service.Config{Clock: w.env.Clock, RequireMFAForAdmins: true,
		Argon: service.Argon2Params{MemoryKiB: 64, Time: 1, Threads: 1, KeyLen: 16, SaltLen: 8}})
	if err != nil {
		t.Fatal("could not prepare MFA-required closure fixture")
	}
	w.env.Svc = svc
	w.srv.Close()
	w.srv = httptest.NewServer(NewHandlerWith(svc, Options{CSRFKey: []byte("0123456789abcdef0123456789abcdef"), Clock: w.env.Clock}))
	t.Cleanup(w.srv.Close)
	gated := w.browser(t)
	gated.login("admin@example.org")
	if gated.get(w.base()+"/admin/network").Status != http.StatusForbidden || gated.get(href).Status != http.StatusNotFound {
		t.Fatal("closure link bypassed the administrator MFA gate")
	}
}

func TestClosureLinkFormGuardsHTTP(t *testing.T) {
	for _, kind := range []string{"typed_slug", "reason", "notice", "malformed_notice", "csrf"} {
		t.Run(kind, func(t *testing.T) {
			w := newWorld(t)
			br := w.browser(t)
			br.login("admin@example.org")
			path := w.base() + "/admin/network"
			form := br.get(path)
			values := url.Values{"confirm": {w.net.Slug}, "reason": {"Planned <closure & reason>"}, "notice_days": {"45"}}
			status := http.StatusUnprocessableEntity
			field := ""
			switch kind {
			case "typed_slug":
				values.Set("confirm", "wrong")
				field = "confirm"
			case "reason":
				values.Set("reason", "")
				field = "close_reason"
			case "notice":
				values.Set("notice_days", "5")
				field = "notice_days"
			case "malformed_notice":
				values.Set("notice_days", "45days")
				field = "notice_days"
			case "csrf":
				form = nil
				status = http.StatusForbidden
			}
			before := closureLinkSnapshot(t, w, nil, nil)
			refused := br.post(path+"/close", form, values)
			if refused.Status != status {
				t.Fatal("closure form guard returned the wrong status")
			}
			if field != "" {
				operation := networkActionForm(t, refused.Body, path+"/close")
				if !strings.Contains(refused.Body, `href="#f-`+field+`"`) || !strings.Contains(operation, `id="e-`+field+`"`) || !strings.Contains(operation, `aria-invalid="true"`) {
					t.Fatal("closure form guard lost its accessible correction")
				}
				if kind != "reason" && !strings.Contains(operation, `value="Planned &lt;closure &amp; reason&gt;"`) {
					t.Fatal("closure form lost escaped submitted reason")
				}
				other := networkActionForm(t, refused.Body, path+"/suspend")
				if strings.Contains(other, `aria-invalid="true"`) || strings.Contains(other, "Planned &lt;closure") {
					t.Fatal("closure errors leaked into another form")
				}
			}
			if !reflect.DeepEqual(before, closureLinkSnapshot(t, w, nil, nil)) {
				t.Fatal("closure form refusal changed sampled state")
			}
		})
	}
}

func TestClosureBlockerFallbackEscaping(t *testing.T) {
	for _, text := range []string{
		`unknown <img src=x onerror=alert(1)> & Zoë`,
		`disputed transaction javascript:alert(1)`,
		`disputed transaction 018f0000-0000-7000-8000-000000000001/../../admin`,
		`disputed transaction 018f0000-0000-7000-8000-000000000001 `,
	} {
		// The test-owned structural wrapper compiles on the baseline handler too.
		data := struct {
			*networkData
			BlockerRows []struct{ Text, Href string }
		}{&networkData{Blockers: []string{text}}, []struct{ Text, Href string }{{Text: text}}}
		body := renderPolicyNetworkCatalogue(t, "admin_network", &page{Slug: "town", D: &data})
		rows := closureBlockerList(t, body)
		if len(rows) != 1 || rows[0].Text != text || rows[0].Href != "" || !strings.Contains(body, template.HTMLEscapeString(text)) {
			t.Fatal("unknown closure blocker was hidden, linked or lost escaping")
		}
		if strings.Contains(body, `action="/n/town/admin/network/close"`) {
			t.Fatal("unknown closure blocker exposed a close form")
		}
	}
}
