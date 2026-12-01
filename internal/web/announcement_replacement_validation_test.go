package web

import (
	"html"
	"net/http"
	"net/url"
	"strings"
	"testing"

	"github.com/djshellshoxxx/circula/internal/domain"
	"github.com/djshellshoxxx/circula/internal/service"
	"github.com/djshellshoxxx/circula/internal/testutil"
)

func replacementPublicationCount(t *testing.T, w *world, want int) {
	t.Helper()
	var rows, events int
	err := w.env.Store.DB().QueryRow(`SELECT
		(SELECT COUNT(*) FROM announcements WHERE network_id = ?),
		(SELECT COUNT(*) FROM audit_events WHERE network_id = ? AND action = ?)`,
		w.net.ID, w.net.ID, domain.ActAnnouncementCreated).Scan(&rows, &events)
	if err != nil || rows != want || events != want {
		t.Fatalf("publication counts = %d rows, %d events; want %d each; err %v", rows, events, want, err)
	}
}

// UX-021, UX-022, API-064: a replacement removed after the form was loaded
// must leave a reachable correction control, even when no live choices remain.
func TestAnnouncementReplacementRemovedBeforeSubmit(t *testing.T) {
	for _, remaining := range []bool{false, true} {
		name := "no live options"
		if remaining {
			name = "another live option"
		}
		t.Run(name, func(t *testing.T) {
			w := newWorld(t)
			b := w.browser(t)
			b.login("admin@example.org")
			path := w.base() + "/admin/announcements"
			makeAnnouncement := func(title string) *domain.Announcement {
				return testutil.Must(w.env.Svc.CreateAnnouncement(w.env.Ctx, w.admin, w.net.ID,
					service.AnnouncementInput{Title: title, Body: "Existing message", IdempotencyKey: w.env.Key()}))
			}
			old := makeAnnouncement("Removed before submission")
			created := 1
			var other *domain.Announcement
			if remaining {
				other = makeAnnouncement("Other <em> & 100%")
				created++
			}
			form := b.get(path)
			wantAll(t, "original replacement choice", form.Body, `<option value="`+old.ID+`">`)
			testutil.Must(0, w.env.Svc.DeleteAnnouncement(w.env.Ctx, w.admin, w.net.ID, old.ID))
			const title = `Retain "title" <em> & 100%`
			const body = `Retain </textarea><script>alert(1)</script> & 100%`
			invalid := b.post(path, form, url.Values{
				"title": {title}, "body": {body}, "days": {"7"}, "supersedes_id": {old.ID},
			})
			if invalid.Status != http.StatusUnprocessableEntity {
				t.Fatalf("stale replacement response %d: %s", invalid.Status, snippet(invalid.Body))
			}
			const message = "Replaces an earlier announcement: must name a live announcement of this network. Check the value and try again."
			wantAll(t, "stale replacement correction", invalid.Body,
				`<a href="#f-supersedes_id">`+message+`</a>`,
				`<label for="f-supersedes_id">Replaces an earlier announcement</label>`,
				`<p class="error" id="e-supersedes_id"><span class="sr">Error: </span>`+message+`</p>`,
				`<select id="f-supersedes_id" name="supersedes_id" aria-invalid="true" aria-describedby="e-supersedes_id">`,
				`<option value="">None</option>`,
				`name="title" type="text" value="`+html.EscapeString(title)+`"`,
				html.EscapeString(body)+`</textarea>`, `name="days" type="text" value="7"`)
			if strings.Count(invalid.Body, message) != 2 || strings.Contains(invalid.Body, "<script>alert(1)") ||
				strings.Contains(invalid.Body, `<option value="`+old.ID+`"`) {
				t.Error("refusal lost its two error associations or exposed unsafe/stale options")
			}
			if other != nil {
				wantAll(t, "remaining replacement choice", invalid.Body,
					`<option value="`+other.ID+`">`+html.EscapeString(other.Title)+`</option>`)
			}
			replacementPublicationCount(t, w, created)
			done := b.post(path, invalid, url.Values{"title": {title}, "body": {body}, "days": {"7"}, "supersedes_id": {""}})
			if done.Status != http.StatusOK || done.URL != path {
				t.Fatalf("cleared replacement response %d %s: %s", done.Status, done.URL, snippet(done.Body))
			}
			wantAll(t, "cleared replacement published", done.Body, "Announcement published.")
			stored := testutil.Must(w.env.Svc.AdminListAnnouncements(w.env.Ctx, w.admin, w.net.ID, service.Page{}))
			if len(stored) != created || stored[0].SupersedesID != "" || stored[0].Title != title || stored[0].Body != body {
				t.Fatalf("corrected publication changed retained data or replacement: %#v", stored)
			}
			replacementPublicationCount(t, w, created+1)
		})
	}
}

// API-064, SEC-004, UX-022: correction rendering preserves a valid selection,
// request protections, idempotent publication, and the already-superseded refusal.
func TestAnnouncementReplacementValidationPreservesContracts(t *testing.T) {
	w := newWorld(t)
	b := w.browser(t)
	b.login("admin@example.org")
	path := w.base() + "/admin/announcements"
	old := testutil.Must(w.env.Svc.CreateAnnouncement(w.env.Ctx, w.admin, w.net.ID,
		service.AnnouncementInput{Title: "Existing <em> & 100%", Body: "Existing message", IdempotencyKey: w.env.Key()}))
	invalid := b.post(path, b.get(path), url.Values{"title": {""}, "body": {"Replacement message"}, "supersedes_id": {old.ID}})
	if invalid.Status != http.StatusUnprocessableEntity {
		t.Fatalf("invalid title response %d: %s", invalid.Status, snippet(invalid.Body))
	}
	wantAll(t, "valid replacement retained after another field fails", invalid.Body,
		`href="#f-title"`, `<select id="f-supersedes_id" name="supersedes_id">`,
		`<option value="`+old.ID+`" selected>`+html.EscapeString(old.Title)+`</option>`)
	if strings.Contains(invalid.Body, `id="e-supersedes_id"`) || strings.Contains(invalid.Body, `Existing <em>`) {
		t.Error("valid replacement gained an error or trusted stored title markup")
	}
	replacementPublicationCount(t, w, 1)

	for _, tc := range []struct {
		name string
		who  *browser
		form *pg
		csrf string
	}{
		{name: "invalid CSRF", who: b, form: invalid, csrf: "invalid-token"},
		{name: "non-administrator", who: w.browser(t)},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if tc.form == nil {
				tc.form = tc.who.login("alice@example.org")
			}
			refused := tc.who.post(path, tc.form, url.Values{
				"title": {"Unauthorized replacement"}, "body": {"message"}, "supersedes_id": {old.ID}, "csrf": {tc.csrf},
			})
			if refused.Status != http.StatusForbidden {
				t.Fatalf("refused response %d", refused.Status)
			}
			replacementPublicationCount(t, w, 1)
		})
	}

	values := url.Values{"title": {"Replacement"}, "body": {"Replacement message"}, "supersedes_id": {old.ID}}
	for _, attempt := range []string{"publish", "replay"} {
		done := b.post(path, invalid, values)
		if done.Status != http.StatusOK || done.URL != path {
			t.Fatalf("%s response %d %s: %s", attempt, done.Status, done.URL, snippet(done.Body))
		}
		wantAll(t, attempt, done.Body, "Announcement published.")
		replacementPublicationCount(t, w, 2)
	}
	stored := testutil.Must(w.env.Svc.AdminListAnnouncements(w.env.Ctx, w.admin, w.net.ID, service.Page{}))
	if len(stored) != 1 || stored[0].SupersedesID != old.ID || stored[0].Title != "Replacement" {
		t.Fatalf("valid replacement was not published exactly once: %#v", stored)
	}

	// A separately submitted replacement of an already superseded record stays
	// a generic state conflict; this presentation change does not redefine it.
	conflict := b.post(path, b.get(path), url.Values{"title": {"Another replacement"}, "body": {"message"}, "supersedes_id": {old.ID}})
	if conflict.Status != http.StatusUnprocessableEntity || !strings.Contains(conflict.Body, `id="error-summary"`) ||
		strings.Contains(conflict.Body, `href="#f-supersedes_id"`) || strings.Contains(conflict.Body, `id="e-supersedes_id"`) {
		t.Fatalf("already-superseded refusal changed: %d %s", conflict.Status, snippet(conflict.Body))
	}
	replacementPublicationCount(t, w, 2)
}
