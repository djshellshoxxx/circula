package web

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/djshellshoxxx/circula/internal/domain"
	"github.com/djshellshoxxx/circula/internal/httpx"
	"github.com/djshellshoxxx/circula/internal/testutil"
)

// Saving a preference, correcting either account form, and extending the
// session must keep the initial warning and the refreshed warning in one zone.
func TestSharedShellWarningRetainsSavedZoneOnValidation(t *testing.T) {
	w := newWorldWith(t, func(o *Options) { o.SessionIdle, o.SessionMax = time.Hour, 24*time.Hour })
	b := w.browser(t)
	b.login("alice@example.org")
	const want = "1 Mar 2026, 18:30 IST"
	expires := w.env.Clock.Now().Add(time.Hour).Unix()
	form := b.get("/account/time-zone")
	saved := b.post("/account/time-zone", form, url.Values{"time_zone": {"Asia/Kolkata"}})
	password := b.get("/account/password")
	badPassword := b.post("/account/password", password, url.Values{
		"password": {"a replacement passphrase"}, "password2": {"does not match"}})
	badZone := b.post("/account/time-zone", saved, url.Values{"time_zone": {"Mars/Base"}})
	denied := b.post("/account/time-zone", nil, url.Values{"time_zone": {"Europe/Berlin"}})
	for _, tc := range []struct {
		page   *pg
		status int
	}{
		{saved, http.StatusOK},
		{password, http.StatusOK},
		{badPassword, http.StatusUnprocessableEntity},
		{badZone, http.StatusUnprocessableEntity},
		{denied, http.StatusForbidden},
	} {
		if tc.page.Status != tc.status {
			t.Fatalf("%s returned %d, want %d", tc.page.URL, tc.page.Status, tc.status)
		}
		b.mustContain(tc.page, `data-expires="`+strconv.FormatInt(expires, 10)+`"`, `data-expires-text="`+want+`"`)
		extended := b.post("/session/extend", tc.page, nil)
		if extended.Status != http.StatusOK {
			t.Fatalf("session extension returned %d: %s", extended.Status, extended.Body)
		}
		var response struct {
			Expires     int64  `json:"expires"`
			Extendable  bool   `json:"extendable"`
			ExpiresText string `json:"expires_text"`
		}
		if err := json.Unmarshal([]byte(extended.Body), &response); err != nil {
			t.Fatal(err)
		}
		if response.Expires != expires || !response.Extendable || response.ExpiresText != want {
			t.Fatalf("extension disagrees with the saved-zone page: %#v", response)
		}
	}
	b.mustContain(badZone, `value="Mars/Base"`, `id="error-summary"`)
	if zone := testutil.Must(w.env.Svc.GetTimeZone(w.env.Ctx, w.alice)); zone != "Asia/Kolkata" {
		t.Fatalf("rejected submissions changed the saved zone to %q", zone)
	}
	other := w.browser(t)
	other.login("bob@example.org")
	other.mustContain(other.get("/account/password"), `data-expires-text="1 Mar 2026, 13:00 UTC"`)
	cleared := b.post("/account/time-zone", saved, url.Values{"time_zone": {""}})
	b.mustContain(cleared, `data-expires-text="1 Mar 2026, 13:00 UTC"`)
}

// A cookie only contributes a saved preference after it authenticates. Public
// recovery and forced password change remain reachable; failed preference
// reads keep their existing UTC fallback instead of breaking either page.
func TestSharedShellWarningAuthenticationAndFallbacks(t *testing.T) {
	env := testutil.NewEnv(t)
	const login = "shared-shell-zone@example.org"
	actor := env.Person(login)
	if err := env.Svc.SetTimeZone(env.Ctx, actor, "Asia/Kolkata"); err != nil {
		t.Fatal(err)
	}
	token, _, err := env.Svc.Login(env.Ctx, login, testPW)
	if err != nil {
		t.Fatal(err)
	}
	s := newServer(env.Svc, Options{
		CSRFKey: []byte("0123456789abcdef0123456789abcdef"),
		Clock:   env.Clock, SessionIdle: time.Hour, SessionMax: 24 * time.Hour,
	})
	h := s.wrap(s.mux)
	get := func(path, session string) *httptest.ResponseRecorder {
		t.Helper()
		r := httptest.NewRequest(http.MethodGet, path, nil)
		if session != "" {
			r.AddCookie(&http.Cookie{Name: httpx.SessionCookie, Value: session})
		}
		out := httptest.NewRecorder()
		h.ServeHTTP(out, r)
		return out
	}
	checkWarning := func(out *httptest.ResponseRecorder, want string) {
		t.Helper()
		if out.Code != http.StatusOK || !strings.Contains(out.Body.String(), `data-expires-text="`+want+`"`) {
			t.Fatalf("shared page returned %d without expected warning %q", out.Code, want)
		}
	}
	for _, path := range []string{"/login", "/recover", "/help"} {
		anonymous := get(path, "")
		if anonymous.Code != http.StatusOK || strings.Contains(anonymous.Body.String(), `id="session-warning"`) {
			t.Fatalf("anonymous %s changed: status %d", path, anonymous.Code)
		}
		checkWarning(get(path, "invalid-session"), "1 Mar 2026, 13:00 UTC")
		checkWarning(get(path, token), "1 Mar 2026, 18:30 IST")
	}
	for _, session := range []string{"", "invalid-session"} {
		for _, path := range []string{"/account/password", "/account/time-zone"} {
			out := get(path, session)
			if out.Code != http.StatusSeeOther || !strings.HasPrefix(out.Header().Get("Location"), "/login?") {
				t.Fatalf("unauthenticated %s was not sent to sign in: %d", path, out.Code)
			}
		}
	}
	temporary := testutil.Must(env.Svc.OperatorResetPassword(env.Ctx, domain.SystemActor("fixture"), login, "lost password"))
	forcedToken, _, err := env.Svc.Login(env.Ctx, login, temporary)
	if err != nil {
		t.Fatal(err)
	}
	forcedActor := testutil.Must(env.Svc.Authenticate(env.Ctx, forcedToken))
	if !forcedActor.MustChangePassword {
		t.Fatal("fixture did not require a password change")
	}
	checkWarning(get("/account/password", forcedToken), "1 Mar 2026, 18:30 IST")
	checkWarning(get("/recover", forcedToken), "1 Mar 2026, 18:30 IST")
	guarded := get("/account/time-zone", forcedToken)
	if guarded.Code != http.StatusSeeOther || guarded.Header().Get("Location") != "/account/password" {
		t.Fatalf("forced password gate changed: %d %q", guarded.Code, guarded.Header().Get("Location"))
	}
	// The earlier session was revoked by the reset; it cannot retain its zone.
	checkWarning(get("/recover", token), "1 Mar 2026, 13:00 UTC")
	if _, err := env.Store.DB().Exec("DROP TABLE person_prefs"); err != nil {
		t.Fatal(err)
	}
	checkWarning(get("/account/password", forcedToken), "1 Mar 2026, 13:00 UTC")
	checkWarning(get("/recover", forcedToken), "1 Mar 2026, 13:00 UTC")
}
