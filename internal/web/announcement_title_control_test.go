package web

import (
	"html"
	"net/http"
	"net/url"
	"strings"
	"testing"

	"github.com/djshellshoxxx/circula/internal/domain"
	"github.com/djshellshoxxx/circula/internal/web/messages"
)

// UX-021, UX-022, UX-047: a refused announcement title stays correctable and
// uses the catalogue detail without publishing the invalid announcement.
func TestAnnouncementTitleControlsCatalogueHTTP(t *testing.T) {
	w := newWorld(t)
	b := w.browser(t)
	b.login("admin@example.org")
	path := w.base() + "/admin/announcements"
	const body = "Retain </textarea><script>alert(1)</script> & 100%"
	detail := messages.Text("validation.detail.announcement_title_control")
	message := "Title: " + detail + ". Remove hidden or special characters and try again."
	for _, tc := range []struct{ name, control string }{
		{"newline", "\n"}, {"null", "\x00"}, {"delete", "\x7f"}, {"unicode control", "\u0085"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			title := "Retain" + tc.control + "<em> & 100%"
			invalid := b.post(path, b.get(path), url.Values{"title": {title}, "body": {body}})
			if invalid.Status != http.StatusUnprocessableEntity {
				t.Fatalf("invalid title returned %d: %s", invalid.Status, snippet(invalid.Body))
			}
			wantAll(t, "title refusal", invalid.Body,
				`id="error-summary" class="errsum" role="alert" tabindex="-1"`,
				`<a href="#f-title">`+message+`</a>`, `<label for="f-title">Title</label>`,
				`id="e-title"`, `aria-invalid="true" aria-describedby="h-title e-title"`,
				`&lt;em&gt; &amp; 100%`, html.EscapeString(body))
			if strings.Count(invalid.Body, message) != 2 || strings.Contains(invalid.Body, "<script>alert(1)") || strings.Contains(invalid.Body, "<em>") {
				t.Fatal("refusal must preserve escaped input and use the same summary and inline message")
			}
			var announcements, events int
			err := w.env.Store.DB().QueryRow(`SELECT
				(SELECT COUNT(*) FROM announcements WHERE network_id = ?),
				(SELECT COUNT(*) FROM audit_events WHERE network_id = ? AND action = ?)`,
				w.net.ID, w.net.ID, domain.ActAnnouncementCreated).Scan(&announcements, &events)
			if err != nil || announcements != 0 || events != 0 {
				t.Fatalf("refused title wrote announcements=%d events=%d: %v", announcements, events, err)
			}
		})
	}
	// Ordinary Unicode and escaped markup remain valid; no title rule changes.
	done := b.post(path, b.get(path), url.Values{"title": {"A valid 界 <em> & 100%"}, "body": {body}})
	if done.Status != http.StatusOK || done.URL != path {
		t.Fatalf("valid title returned %d %s", done.Status, done.URL)
	}
	wantAll(t, "valid announcement", done.Body, "Announcement published.", html.EscapeString(body))
}

func TestAnnouncementTitleControlDetailFallbacks(t *testing.T) {
	for _, f := range []domain.FieldError{
		{Field: "display_name", Detail: "must not contain control characters"},
		{Field: "body", Detail: "must not contain control characters"},
		{Field: "future_field", Detail: "must not contain control characters"},
		{Field: "title", Detail: "must not contain control or invisible formatting characters"},
		{Field: "title", Detail: "must not contain control characters "},
		{Field: "title", Detail: "must not contain control characters <em> & 100% %!s(MISSING)"},
	} {
		if got := fieldDetail(f); got != f.Detail {
			t.Errorf("%q/%q lost its literal fallback: %q", f.Field, f.Detail, got)
		}
	}
}
