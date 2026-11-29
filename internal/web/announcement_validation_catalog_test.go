package web

import (
	"html"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/djshellshoxxx/circula/internal/domain"
	"github.com/djshellshoxxx/circula/internal/service"
	"github.com/djshellshoxxx/circula/internal/testutil"
	"github.com/djshellshoxxx/circula/internal/web/messages"
)

// UX-021, UX-022, UX-047: announcement refusals name the editor's Message
// field, retain escaped input, and publish neither a row nor an audit event.
func TestAnnouncementBodyValidationCatalogueHTTP(t *testing.T) {
	w := newWorld(t)
	b := w.browser(t)
	b.login("admin@example.org")
	path := w.base() + "/admin/announcements"
	const title = "Retain <em> & 100%"
	const unsafe = "界 </textarea><script>alert(1)</script> & 100% "
	publicationCount := func(t *testing.T, want int) {
		t.Helper()
		var announcements, events int
		err := w.env.Store.DB().QueryRow(`SELECT
			(SELECT COUNT(*) FROM announcements WHERE network_id = ?),
			(SELECT COUNT(*) FROM audit_events WHERE network_id = ? AND action = ?)`,
			w.net.ID, w.net.ID, domain.ActAnnouncementCreated).Scan(&announcements, &events)
		if err != nil || announcements != want || events != want {
			t.Fatalf("publication counts = %d announcements, %d events; want %d each; err %v", announcements, events, want, err)
		}
	}
	for _, tc := range []struct{ name, body string }{
		{"empty", ""},
		{"trimmed whitespace", " \t\n\u2003"},
		{"4001 Unicode characters", strings.Repeat("界", 4001)},
		{"4001 characters with markup", unsafe + strings.Repeat("界", 4001-utf8.RuneCountInString(unsafe))},
	} {
		t.Run(tc.name, func(t *testing.T) {
			form := b.get(path)
			if form.Status != http.StatusOK {
				t.Fatalf("form status %d", form.Status)
			}
			invalid := b.post(path, form, url.Values{"title": {title}, "body": {tc.body}})
			if invalid.Status != http.StatusUnprocessableEntity {
				t.Fatalf("invalid body status %d: %s", invalid.Status, snippet(invalid.Body))
			}
			const message = "Message: must be 1 to 4000 characters. Check the value and try again."
			wantAll(t, "announcement refusal", invalid.Body,
				"Not saved. Fix the problems below. Nothing changed.",
				`id="error-summary" class="errsum" role="alert" tabindex="-1"`,
				`<a href="#f-body">`+message+`</a>`, `id="e-body"`,
				`<label for="f-body">Message</label>`,
				`<textarea id="f-body" name="body" rows="4" maxlength="4000" aria-invalid="true" aria-describedby="h-body e-body" required>`+html.EscapeString(tc.body)+`</textarea>`,
				`name="title" type="text" value="`+html.EscapeString(title)+`"`)
			if strings.Count(invalid.Body, message) != 2 {
				t.Error("summary and inline error must both use the Message refusal")
			}
			if strings.Contains(invalid.Body, "Terms text:") || strings.Contains(invalid.Body, "<script>alert(1)") || strings.Contains(invalid.Body, "Retain <em>") {
				t.Error("announcement label or retained input escaped its presentation boundary")
			}
			publicationCount(t, 0)
		})
	}

	// The same service field belongs to a different editor here.
	t.Run("terms keeps its label", func(t *testing.T) {
		termsPath := w.base() + "/admin/terms"
		invalid := b.post(termsPath, b.get(termsPath), url.Values{"body": {" "}})
		if invalid.Status != http.StatusUnprocessableEntity {
			t.Fatalf("invalid terms status %d", invalid.Status)
		}
		wantAll(t, "terms refusal", invalid.Body,
			`<label for="f-body">Terms text</label>`,
			`<a href="#f-body">Terms text: must be 1 to 20000 characters. Check the value and try again.</a>`,
			`aria-describedby="h-body e-body"`)
		if strings.Contains(invalid.Body, "Message:") {
			t.Error("announcement label leaked into terms")
		}
		publicationCount(t, 0)
	})

	for i, body := range []string{"界", strings.Repeat("界", 4000)} {
		t.Run("valid "+strconv.Itoa(utf8.RuneCountInString(body))+" Unicode characters", func(t *testing.T) {
			done := b.post(path, b.get(path), url.Values{"title": {title}, "body": {" \n" + body + "\t\u2003"}})
			if done.Status != http.StatusOK || done.URL != path {
				t.Fatalf("valid body response %d %s: %s", done.Status, done.URL, snippet(done.Body))
			}
			wantAll(t, "published announcement", done.Body, "Announcement published.")
			stored := testutil.Must(w.env.Svc.AdminListAnnouncements(w.env.Ctx, w.admin, w.net.ID, service.Page{}))
			if len(stored) != i+1 || stored[0].Body != body || stored[0].Title != title {
				t.Fatalf("valid boundary was not stored with trimmed Unicode text: %#v", stored)
			}
			publicationCount(t, i+1)
		})
	}
}

// Only the exact application-authored field/detail pair can be catalogued.
// Similar constraints and user text remain literal, including printf markers.
func TestAnnouncementBodyValidationDetailFallbacks(t *testing.T) {
	for _, f := range []domain.FieldError{
		{Field: "body", Detail: "must be 1 to 4000 characters"},
		{Field: "description", Detail: "must be 1 to 4000 characters"},
		{Field: "body", Detail: "must be 1 to 4000 characters <em> & 100% %!s(MISSING)"},
		{Field: "body", Detail: "must be 1 to 4001 characters"},
		{Field: "body", Detail: "must be 1 to 4000 characters "},
		{Field: "body", Detail: "must be 1 to 20000 characters"},
	} {
		if got := fieldDetail(f); got != f.Detail {
			t.Errorf("%q/%q changed wording: %q", f.Field, f.Detail, got)
		}
	}
}

func TestAnnouncementBodyValidationLabelOverrideFallbacks(t *testing.T) {
	c := &rc{}
	labels := map[string]string{"body": messages.Text("admin.announcements.body_label")}
	for _, tc := range []struct{ field, detail, wantLabel string }{
		{"body", "must be 1 to 4000 characters", "Message"},
		{"body", "must be 1 to 4000 characters <em> & 100% %!s(MISSING)", "Message"},
		{"body", "must be 1 to 4001 characters", "Message"},
		{"title", "must be 1 to 120 characters", "Title"},
		{"future_field", "literal <em> & 100% %!s(MISSING)", "future field"},
	} {
		t.Run(tc.field+"/"+tc.detail, func(t *testing.T) {
			err := domain.Invalid(tc.field, tc.detail)
			summary, fields, ok := c.refuseWithLabels(err, labels)
			if !ok || summary != "Not saved. Fix the problems below. Nothing changed." || len(fields) != 1 || fields[0].Field != tc.field {
				t.Fatalf("refusal contract changed: %q, %#v, %v", summary, fields, ok)
			}
			if want := tc.wantLabel + ": " + tc.detail + ". Check the value and try again."; fields[0].Text != want {
				t.Fatalf("got %q, want %q", fields[0].Text, want)
			}
			if err.Code != domain.CodeValidation || err.Msg != tc.field+": "+tc.detail || len(err.Fields) != 1 || err.Fields[0] != (domain.FieldError{Field: tc.field, Detail: tc.detail}) {
				t.Fatalf("presentation mutated the domain error: %#v", err)
			}
			_, defaults, _ := c.refuse(err)
			if want := label(tc.field) + ": " + tc.detail + ". Check the value and try again."; len(defaults) != 1 || defaults[0].Text != want {
				t.Fatalf("form label override leaked into default refusal: %#v", defaults)
			}
		})
	}
}
