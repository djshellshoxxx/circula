package web

import (
	"encoding/xml"
	"html/template"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/djshellshoxxx/circula/internal/domain"
	"github.com/djshellshoxxx/circula/internal/service"
	"github.com/djshellshoxxx/circula/internal/testutil"
)

// PER-016/FR-014: blocker links lead to the existing authorized item/action;
// rendering and navigation cannot bypass a fresh departure decision.
func TestDepartureBlockerLinksHTTP(t *testing.T) {
	t.Run("disputed_trade", func(t *testing.T) {
		w := newWorld(t)
		tx := w.env.Trade(w.net.ID, w.alice, w.bob, w.aliceM, w.bobM, 1000)
		dispute := testutil.Must(w.env.Svc.OpenDispute(w.env.Ctx, w.alice, w.net.ID, service.OpenDisputeInput{
			TxID: tx.ID, Category: "quality", Statement: "departure link fixture", IdempotencyKey: w.env.Key(),
		}))
		br := w.browser(t)
		br.login("alice@example.org")
		p := br.get(w.base() + "/leave")
		departureBlockedExport(t, br, p)
		href := departureLink(t, p, "disputed transaction "+tx.ID)
		if href != w.base()+"/trades/"+tx.ID {
			t.Fatal("disputed transaction link has the wrong destination")
		}
		item := br.get(href)
		if item.Status != http.StatusOK || item.URL != href || !strings.Contains(item.Body, tx.ID) ||
			!strings.Contains(item.Body, `href="`+w.base()+`/disputes/`+dispute.ID+`"`) {
			t.Fatal("disputed transaction link does not reach the matching trade and dispute")
		}
		// Ordinary non-parties cannot use the visible transaction URL to read it.
		w.env.Member(w.admin, w.net, "outside@example.org")
		other := w.browser(t)
		other.login("outside@example.org")
		if other.get(href).Status != http.StatusNotFound {
			t.Fatal("blocker target broadened trade authorization")
		}
		departureStillActive(t, w, w.alice, w.aliceM.ID)
	})

	t.Run("last_administrator", func(t *testing.T) {
		w := newWorld(t)
		br := w.browser(t)
		br.login("admin@example.org")
		p := br.get(w.base() + "/leave")
		departureBlockedExport(t, br, p)
		href := departureLink(t, p, "last active administrator")
		if href != w.base()+"/admin/members?status=active" {
			t.Fatal("last administrator link has the wrong destination")
		}
		members := br.get(href)
		if members.Status != http.StatusOK || members.URL != w.base()+"/admin/members" {
			t.Fatal("last administrator link is not reachable")
		}
		// Follow the existing, read-only grant page for an actual other member.
		grant := w.base() + "/admin/members/" + w.aliceM.ID + "/grant-admin"
		if !strings.Contains(members.Body, `href="`+grant+`"`) {
			t.Fatal("active members page has no administrator handoff action")
		}
		if action := br.get(grant); action.Status != http.StatusOK || !strings.Contains(action.Body, `method="post"`) {
			t.Fatal("administrator handoff action is not reachable")
		}
		if refused := br.post(w.base()+"/leave", p, url.Values{"confirm": {"1"}}); refused.Status != http.StatusConflict {
			t.Fatal("last administrator departure was not refused")
		}
		departureStillActive(t, w, w.admin, w.adminM.ID)
	})

	t.Run("mfa_required_administrator", func(t *testing.T) {
		w := newWorld(t)
		// Apply the existing server setting after building the ordinary fixture.
		// The saved role is still administrator; privileged pages now require MFA.
		svc, err := service.New(w.env.Store, service.Config{Clock: w.env.Clock, RequireMFAForAdmins: true,
			Argon: service.Argon2Params{MemoryKiB: 64, Time: 1, Threads: 1, KeyLen: 16, SaltLen: 8}})
		if err != nil {
			t.Fatal("could not prepare MFA-required departure fixture")
		}
		w.env.Svc = svc
		w.srv.Close()
		w.srv = httptest.NewServer(NewHandlerWith(svc, Options{CSRFKey: []byte("0123456789abcdef0123456789abcdef"), Clock: w.env.Clock}))
		t.Cleanup(w.srv.Close)
		br := w.browser(t)
		br.login("admin@example.org")
		if br.get(w.base()+"/admin/members?status=active").Status != http.StatusForbidden {
			t.Fatal("MFA administrator gate was not enforced")
		}
		p := br.get(w.base() + "/leave")
		departureBlockedExport(t, br, p)
		href := departureLink(t, p, "last active administrator")
		if href != "/account/security/mfa/enrol" {
			t.Fatal("MFA-gated administrator link does not lead to enrollment")
		}
		enrol := br.get(href)
		if enrol.Status != http.StatusOK || enrol.URL != href || !strings.Contains(enrol.Body, `autocomplete="current-password"`) {
			t.Fatal("MFA enrollment destination is not reachable")
		}
		if br.get(w.base()+"/admin/members?status=active").Status != http.StatusForbidden {
			t.Fatal("following the blocker link changed the MFA gate")
		}
		departureStillActive(t, w, w.admin, w.adminM.ID)
	})

	t.Run("stale_preview", func(t *testing.T) {
		w := newWorld(t)
		tx := w.env.Trade(w.net.ID, w.alice, w.bob, w.aliceM, w.bobM, 1000)
		pending := testutil.Must(w.env.Svc.ProposeTransaction(w.env.Ctx, w.bob, w.net.ID, service.ProposeInput{
			CounterpartyID: w.aliceM.ID, Direction: service.ProposerPays, Amount: 100, IdempotencyKey: w.env.Key(),
		}))
		br := w.browser(t)
		br.login("alice@example.org")
		form := br.get(w.base() + "/leave")
		if form.Status != http.StatusOK || !strings.Contains(form.Body, `action="`+w.base()+`/leave"`) {
			t.Fatal("unblocked preview has no departure form")
		}
		testutil.Must(w.env.Svc.OpenDispute(w.env.Ctx, w.alice, w.net.ID, service.OpenDisputeInput{
			TxID: tx.ID, Category: "quality", Statement: "stale departure fixture", IdempotencyKey: w.env.Key(),
		}))
		before := testutil.Must(w.env.Svc.GetBalance(w.env.Ctx, w.alice, w.net.ID))
		refused := br.post(w.base()+"/leave", form, url.Values{"confirm": {"1"}, "reason": {"moving"}})
		if refused.Status != http.StatusConflict {
			t.Fatal("stale preview did not recheck departure blockers")
		}
		departureBlockedExport(t, br, refused)
		href := departureLink(t, refused, "disputed transaction "+tx.ID)
		if href != w.base()+"/trades/"+tx.ID || br.get(href).Status != http.StatusOK {
			t.Fatal("conflict blocker link is not the reachable transaction")
		}
		departureStillActive(t, w, w.alice, w.aliceM.ID)
		if got := testutil.Must(w.env.Svc.GetTransaction(w.env.Ctx, w.bob, w.net.ID, pending.ID)); got.Tx.Status != domain.TxProposed {
			t.Fatal("refused departure cancelled an open proposal")
		}
		after := testutil.Must(w.env.Svc.GetBalance(w.env.Ctx, w.alice, w.net.ID))
		if after.Balance != before.Balance || after.Available != before.Available || after.ReservedOutgoing != before.ReservedOutgoing {
			t.Fatal("refused departure changed sampled account values")
		}
	})

	t.Run("missing_confirmation_and_csrf", func(t *testing.T) {
		w := newWorld(t)
		br := w.browser(t)
		br.login("alice@example.org")
		form := br.get(w.base() + "/leave")
		refused := br.post(w.base()+"/leave", form, url.Values{"reason": {`<departure & reason>`}})
		if refused.Status != http.StatusUnprocessableEntity || !strings.Contains(refused.Body, `href="#f-confirm"`) ||
			!strings.Contains(refused.Body, `id="f-confirm"`) || !strings.Contains(refused.Body, `value="&lt;departure &amp; reason&gt;"`) {
			t.Fatal("missing confirmation did not retain the correctable departure form")
		}
		if br.post(w.base()+"/leave", nil, url.Values{"confirm": {"1"}}).Status != http.StatusForbidden {
			t.Fatal("departure without CSRF was not refused")
		}
		departureStillActive(t, w, w.alice, w.aliceM.ID)
	})
}

func departureStillActive(t *testing.T, w *world, actor domain.Actor, id string) {
	t.Helper()
	for _, m := range testutil.Must(w.env.Svc.MyMemberships(w.env.Ctx, actor)) {
		if m.ID == id && m.Status == domain.MemberActive {
			return
		}
	}
	t.Fatal("departure navigation or refusal changed membership")
}

func departureBlockedExport(t *testing.T, br *browser, p *pg) {
	t.Helper()
	base := br.w.base()
	if p.Status >= http.StatusInternalServerError || !strings.Contains(p.Body, "You cannot leave yet") ||
		strings.Contains(p.Body, `action="`+base+`/leave"`) {
		t.Fatal("blocked departure page lost its refusal or exposed a leave form")
	}
	if !strings.Contains(p.Body, `action="`+base+`/export"`) || !strings.Contains(p.Body, `<option value="csv">`) ||
		!strings.Contains(p.Body, `<option value="json">`) {
		t.Fatal("blocked departure page lost the export choices")
	}
	for _, format := range []string{"csv", "json"} {
		download := br.post(base+"/export", p, url.Values{"format": {format}})
		if download.Status != http.StatusOK || download.Header.Get("Content-Type") != "application/zip" || !strings.HasPrefix(download.Body, "PK") {
			t.Fatal("blocked departure page export did not download")
		}
	}
}

// Parse the actual notice list rather than accepting a matching href elsewhere
// in the navigation. This fragment contains ordinary XML-compatible list markup.
func departureBlockerList(t *testing.T, body string) []struct{ Text, Href string } {
	t.Helper()
	const notice = `<div class="notice" role="note">`
	start := strings.Index(body, notice)
	if start < 0 {
		t.Fatal("departure blocker notice is missing")
	}
	body = body[start+len(notice):]
	start, end := strings.Index(body, "<ul>"), strings.Index(body, "</ul>")
	if start < 0 || end < start {
		t.Fatal("departure blocker list is missing")
	}
	decoder := xml.NewDecoder(strings.NewReader(body[start : end+len("</ul>")]))
	decoder.Entity = xml.HTMLEntity
	var out []struct{ Text, Href string }
	inItem := false
	for {
		token, err := decoder.Token()
		if err == io.EOF {
			break
		}
		if err != nil {
			t.Fatal("departure blocker list is not parseable")
		}
		switch node := token.(type) {
		case xml.StartElement:
			if node.Name.Local == "li" {
				out = append(out, struct{ Text, Href string }{})
				inItem = true
			} else if node.Name.Local == "a" && inItem {
				for _, attr := range node.Attr {
					if attr.Name.Local == "href" {
						out[len(out)-1].Href = attr.Value
					}
				}
			} else if node.Name.Local != "ul" {
				t.Fatal("departure blocker text became unexpected markup")
			}
		case xml.EndElement:
			if node.Name.Local == "li" {
				inItem = false
			}
		case xml.CharData:
			if inItem {
				out[len(out)-1].Text += string(node)
			}
		}
	}
	return out
}

func departureLink(t *testing.T, p *pg, text string) string {
	t.Helper()
	for _, row := range departureBlockerList(t, p.Body) {
		if row.Text == text && row.Href != "" {
			return row.Href
		}
	}
	t.Fatal("departure blocker link is missing")
	return ""
}

// The service fallback remains escaped visible text. Do not turn an unknown or
// malformed blocker into a guessed URL or trust blocker-supplied HTML.
func TestDepartureBlockerFallbackEscaping(t *testing.T) {
	for _, text := range []string{
		`unknown <img src=x onerror=alert(1)> & Zoë`,
		`disputed transaction javascript:alert(1)`,
		`disputed transaction 018f0000-0000-7000-8000-000000000001/../../admin`,
		`last active administrator<script>alert(1)</script>`,
	} {
		pv := &service.DepartPreview{Blockers: []string{text}, Decimals: 2}
		// A test-owned structural view keeps this regression compilable on the
		// original template too, without referring to the new adapter type.
		data := struct {
			*service.DepartPreview
			BlockerRows []struct{ Text, Href string }
		}{pv, []struct{ Text, Href string }{{Text: text}}}
		body := renderGovCatalogue(t, "leave", &page{Slug: "town", NetName: "Town", D: data})
		rows := departureBlockerList(t, body)
		if len(rows) != 1 || rows[0].Text != text || rows[0].Href != "" || !strings.Contains(body, template.HTMLEscapeString(text)) {
			t.Fatal("unknown blocker was hidden, linked or lost escaping")
		}
		if strings.Contains(body, `action="/n/town/leave"`) {
			t.Fatal("unknown blocker exposed a departure form")
		}
	}
}
