package web

import (
	"bytes"
	"encoding/json"
	"html/template"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/djshellshoxxx/circula/internal/domain"
	"github.com/djshellshoxxx/circula/internal/httpx"
	"github.com/djshellshoxxx/circula/internal/service"
	"github.com/djshellshoxxx/circula/internal/testutil"
)

// The real shared shell supplies catalogue-formatted expiry text in the
// member's selected zone while retaining its numeric epoch.
func TestSessionWarningTemplateUsesDisplayZone(t *testing.T) {
	for _, tc := range []struct {
		name, zone, want string
		at               time.Time
	}{
		{"default UTC", "", "28 Nov 2026, 00:00 UTC", time.Date(2026, time.November, 28, 0, 0, 0, 0, time.UTC)},
		{"explicit UTC", "UTC", "28 Nov 2026, 00:00 UTC", time.Date(2026, time.November, 28, 0, 0, 0, 0, time.UTC)},
		{"half-hour zone", "Asia/Kolkata", "28 Nov 2026, 05:30 IST", time.Date(2026, time.November, 28, 0, 0, 0, 0, time.UTC)},
		{"date rollover", "Asia/Kolkata", "29 Nov 2026, 02:30 IST", time.Date(2026, time.November, 28, 21, 0, 0, 0, time.UTC)},
		{"winter", "Europe/Berlin", "2 Jan 2026, 01:00 CET", time.Date(2026, time.January, 2, 0, 0, 0, 0, time.UTC)},
		{"summer", "Europe/Berlin", "2 Jul 2026, 02:00 CEST", time.Date(2026, time.July, 2, 0, 0, 0, 0, time.UTC)},
	} {
		t.Run(tc.name, func(t *testing.T) {
			p := &page{Title: "Session warning", Authed: true, ExpiresAt: tc.at.Unix(), Extendable: true}
			if tc.zone != "" {
				loc, err := time.LoadLocation(tc.zone)
				if err != nil {
					t.Fatal(err)
				}
				p.displayZone = loc
			}
			var body bytes.Buffer
			if err := mustLoadTemplates()["login"].ExecuteTemplate(&body, "base", p); err != nil {
				t.Fatal(err)
			}
			for _, want := range []string{
				`data-expires="` + strconv.FormatInt(tc.at.Unix(), 10) + `"`,
				`data-expires-text="` + template.HTMLEscapeString(tc.want) + `"`,
				`data-extendable="true"`,
			} {
				if !strings.Contains(body.String(), want) {
					t.Errorf("shared shell missing %q", want)
				}
			}
		})
	}
}

// Account-page rendering and the real authenticated, CSRF-protected extension
// route use the saved preference without changing the machine-readable expiry.
func TestSessionWarningHTTPUsesSavedDisplayZone(t *testing.T) {
	const idle = time.Hour
	for _, tc := range []struct {
		name, zone, want string
		at               time.Time
	}{
		{"default UTC", "", "28 Nov 2026, 00:00 UTC", time.Date(2026, time.November, 28, 0, 0, 0, 0, time.UTC)},
		{"half-hour zone", "Asia/Kolkata", "28 Nov 2026, 05:30 IST", time.Date(2026, time.November, 28, 0, 0, 0, 0, time.UTC)},
		{"winter", "Europe/Berlin", "2 Jan 2026, 01:00 CET", time.Date(2026, time.January, 2, 0, 0, 0, 0, time.UTC)},
		{"summer", "Europe/Berlin", "2 Jul 2026, 02:00 CEST", time.Date(2026, time.July, 2, 0, 0, 0, 0, time.UTC)},
	} {
		t.Run(tc.name, func(t *testing.T) {
			env := testutil.NewEnv(t)
			env.Clock.Advance(tc.at.Add(-idle).Sub(env.Clock.Now()))
			actor := env.Person("session-zone@example.org")
			if err := env.Svc.SetTimeZone(env.Ctx, actor, tc.zone); err != nil {
				t.Fatal(err)
			}
			session, _, err := env.Svc.Login(env.Ctx, "session-zone@example.org", "correct horse battery")
			if err != nil {
				t.Fatal(err)
			}
			s := newServer(env.Svc, Options{
				CSRFKey: []byte("0123456789abcdef0123456789abcdef"),
				Clock:   env.Clock, SessionIdle: idle, SessionMax: 24 * time.Hour,
			})
			h := s.wrap(s.mux)
			request := func(method, path string, csrf bool) *httptest.ResponseRecorder {
				t.Helper()
				r := httptest.NewRequest(method, path, nil)
				r.AddCookie(&http.Cookie{Name: httpx.SessionCookie, Value: session})
				if csrf {
					r.Header.Set("X-CSRF-Token", s.csrf.Token(session))
				}
				out := httptest.NewRecorder()
				h.ServeHTTP(out, r)
				return out
			}
			wantAttribute := `data-expires-text="` + template.HTMLEscapeString(tc.want) + `"`
			for _, path := range []string{"/account/sessions", "/account/time-zone", "/account/password"} {
				pageResponse := request(http.MethodGet, path, false)
				if pageResponse.Code != http.StatusOK {
					t.Fatalf("%s returned %d: %s", path, pageResponse.Code, pageResponse.Body.String())
				}
				for _, want := range []string{wantAttribute, `data-expires="` + strconv.FormatInt(tc.at.Unix(), 10) + `"`, `data-extendable="true"`} {
					if !strings.Contains(pageResponse.Body.String(), want) {
						t.Errorf("%s omitted saved-zone expiry attribute %q", path, want)
					}
				}
			}
			extension := request(http.MethodPost, "/session/extend", true)
			if extension.Code != http.StatusOK {
				t.Fatalf("extension returned %d: %s", extension.Code, extension.Body.String())
			}
			var response struct {
				Expires     int64  `json:"expires"`
				Extendable  bool   `json:"extendable"`
				ExpiresText string `json:"expires_text"`
			}
			if err := json.Unmarshal(extension.Body.Bytes(), &response); err != nil {
				t.Fatal(err)
			}
			if response.Expires != tc.at.Unix() || !response.Extendable {
				t.Fatalf("numeric session behavior changed: %#v", response)
			}
			if response.ExpiresText != tc.want {
				t.Errorf("extension expiry text %q, want saved-zone %q", response.ExpiresText, tc.want)
			}
			if denied := request(http.MethodPost, "/session/extend", false); denied.Code != http.StatusForbidden {
				t.Fatalf("extension without CSRF returned %d", denied.Code)
			}
		})
	}
}

// UX-030 / SEC-003: shorter administrator and reviewer lifetimes drive both
// the page warning attributes and /session/extend responses, while ordinary
// members keep the full member window; no response names the role that
// shortened the session.
func TestSessionWarningHTTPReflectsRoleSpecificLifetimes(t *testing.T) {
	const (
		memberIdle, memberMax     = 8 * time.Hour, 48 * time.Hour
		adminIdle, adminMax       = time.Hour, 3 * time.Hour
		reviewerIdle, reviewerMax = 2 * time.Hour, 6 * time.Hour
	)
	w := newWorldCfg(t, func(c *service.Config) {
		c.SessionIdle, c.SessionMax = memberIdle, memberMax
		c.AdminSessionIdle, c.AdminSessionMax = adminIdle, adminMax
		c.ReviewerSessionIdle, c.ReviewerSessionMax = reviewerIdle, reviewerMax
	}, func(o *Options) {
		o.SessionIdle, o.SessionMax = memberIdle, memberMax
	})
	testutil.Must(0, w.env.Svc.AssignRole(w.env.Ctx, w.admin, w.net.ID, w.bobM.ID, domain.RoleReviewer))

	t0 := w.env.Clock.Now()
	adm := w.browser(t)
	adm.login("admin@example.org")
	rev := w.browser(t)
	rev.login("bob@example.org")
	mem := w.browser(t)
	mem.login("alice@example.org")

	checkPageAndExtend := func(label string, b *browser, wantAt time.Time, wantExt bool) {
		t.Helper()
		wantUnix := strconv.FormatInt(wantAt.Unix(), 10)
		wantExtStr := strconv.FormatBool(wantExt)
		for _, path := range []string{w.base(), "/account/password"} {
			pg := b.get(path)
			if pg.Status != http.StatusOK {
				t.Fatalf("%s GET %s status=%d", label, path, pg.Status)
			}
			b.mustContain(pg, `data-expires="`+wantUnix+`"`, `data-extendable="`+wantExtStr+`"`)
			// Extract the #session-warning element and verify it never names the role.
			if idx := strings.Index(pg.Body, `id="session-warning"`); idx >= 0 {
				seg := pg.Body[idx:]
				if end := strings.Index(seg, "</div>"); end > 0 {
					seg = strings.ToLower(seg[:end])
					if strings.Contains(seg, "admin") || strings.Contains(seg, "reviewer") {
						t.Errorf("%s warning markup disclosed role: %s", label, seg)
					}
				}
			}
		}
		pg := b.get("/account/password")
		ext := b.post("/session/extend", pg, nil)
		if ext.Status != http.StatusOK {
			t.Fatalf("%s POST /session/extend status=%d body=%s", label, ext.Status, ext.Body)
		}
		lowBody := strings.ToLower(ext.Body)
		if strings.Contains(lowBody, "admin") || strings.Contains(lowBody, "reviewer") {
			t.Errorf("%s /session/extend disclosed role: %s", label, ext.Body)
		}
		var resp struct {
			Expires     int64  `json:"expires"`
			Extendable  bool   `json:"extendable"`
			ExpiresText string `json:"expires_text"`
		}
		if err := json.Unmarshal([]byte(ext.Body), &resp); err != nil {
			t.Fatalf("%s unmarshal extend: %v", label, err)
		}
		if resp.Expires != wantAt.Unix() || resp.Extendable != wantExt {
			t.Errorf("%s /session/extend = %+v, want expires=%d extendable=%v", label, resp, wantAt.Unix(), wantExt)
		}
	}

	// Initially all three are bounded by their respective idle lifetimes.
	checkPageAndExtend("admin@t0", adm, t0.Add(adminIdle), true)
	checkPageAndExtend("reviewer@t0", rev, t0.Add(reviewerIdle), true)
	checkPageAndExtend("member@t0", mem, t0.Add(memberIdle), true)

	// Advance in active 45-minute steps to t0 + 2h15m: admin stays alive across
	// each idle step, then reaches within 45m (< 1h idle) of the 3h absolute cap.
	for i := 0; i < 3; i++ {
		w.env.Clock.Advance(45 * time.Minute)
		for _, b := range []*browser{adm, rev, mem} {
			if pg := b.get("/account/password"); pg.Status != http.StatusOK {
				t.Fatalf("step %d keepalive failed: %d", i+1, pg.Status)
			}
		}
	}
	now := w.env.Clock.Now() // t0 + 2h15m
	checkPageAndExtend("admin@cap", adm, t0.Add(adminMax), false)
	checkPageAndExtend("reviewer@active", rev, now.Add(reviewerIdle), true)
	checkPageAndExtend("member@active", mem, now.Add(memberIdle), true)
}
