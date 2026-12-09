package main

import (
	"context"
	"io"
	"log/slog"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"net/netip"
	"net/url"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/djshellshoxxx/circula/internal/api"
	"github.com/djshellshoxxx/circula/internal/httpx"
	"github.com/djshellshoxxx/circula/internal/store"
)

func TestTorAndI2PCompatibilityAndHTTPSStrictness(t *testing.T) {
	// 1. Transport strictness: ordinary plain-http AND .onion/.i2p plain-http are
	// refused when allow-insecure-http is false (ordinary HTTPS security is NOT
	// weakened). Only explicit allow-insecure-http=true permits http:// .onion/.i2p
	// (or https:// public-base-url without allow-insecure-http).
	for _, tc := range []struct {
		name     string
		pubURL   string
		insecure string
		wantErr  bool
	}{
		{"ordinary http refused", "http://circula.example.org", "false", true},
		{"onion http refused without opt-in", "http://circulav3onionaddressxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxx.onion", "false", true},
		{"i2p http refused without opt-in", "http://circulaproxyexample.i2p", "false", true},
		{"onion http allowed with allow-insecure-http", "http://circulav3onionaddressxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxx.onion", "true", false},
		{"i2p http allowed with allow-insecure-http", "http://circulaproxyexample.i2p", "true", false},
		{"onion https allowed without allow-insecure-http", "https://circulav3onionaddressxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxx.onion", "false", false},
		{"i2p https allowed without allow-insecure-http", "https://circulaproxyexample.i2p", "false", false},
	} {
		t.Run("transport/"+tc.name, func(t *testing.T) {
			env := baseEnv(t, map[string]string{
				envName("public-base-url"):     tc.pubURL,
				envName("allow-insecure-http"): tc.insecure,
				envName("trusted-proxies"):     "127.0.0.1/32",
			})
			_, _, err := resolveWith(t, nil, env)
			if (err != nil) != tc.wantErr {
				t.Fatalf("resolve(%s, insecure=%s) err = %v, wantErr=%v", tc.pubURL, tc.insecure, err, tc.wantErr)
			}
		})
	}

	// 2. Full stack behind a trusted reverse proxy serving .onion and .i2p origins.
	origins := []struct {
		name        string
		publicURL   string
		cookieSec   bool
		fwdProto    string
		wantCookie  string
		wantHSTS    bool
		wantSecFlag bool
	}{
		{
			name:        "onion-http-proxy",
			publicURL:   "http://circulav3onionaddressxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxx.onion",
			cookieSec:   false,
			fwdProto:    "http",
			wantCookie:  httpx.SessionCookie,
			wantHSTS:    false,
			wantSecFlag: false,
		},
		{
			name:        "i2p-https-proxy",
			publicURL:   "https://circulaproxyexample.i2p",
			cookieSec:   true,
			fwdProto:    "https",
			wantCookie:  httpx.SessionCookieSecure,
			wantHSTS:    true,
			wantSecFlag: true,
		},
	}

	for _, tc := range origins {
		t.Run(tc.name, func(t *testing.T) {
			ctx := context.Background()
			dir := t.TempDir()
			db := filepath.Join(dir, "circula.db")
			st, err := store.Open(ctx, db)
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { _ = st.Close() })

			cfg := testConfigFor(db)
			cfg.MaxBodyBytes = 1 << 20
			cfg.RequestTimeout = 5 * time.Second
			cfg.PublicBaseURL = tc.publicURL
			cfg.CookieSecure = tc.cookieSec
			cfg.AllowInsecureHTTP = !tc.cookieSec
			cfg.TrustedProxies = []netip.Prefix{netip.MustParsePrefix("127.0.0.1/32")}
			cfg.SetupSecret = "setup-secret-for-tor-i2p-test"
			cfg.ExportSpoolDir = filepath.Join(dir, "spool")

			svc, cleanup, err := newServiceWithCleanup(st, cfg)
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(cleanup)

			logger := slog.New(slog.NewTextHandler(io.Discard, nil))
			apiH, webH, err := newHandlers(svc, cfg, logger)
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { api.CloseHandler(apiH) })

			ops := &opsServer{
				cfg:     cfg,
				db:      st.DB(),
				logger:  logger,
				metrics: newMetrics(time.Now()),
			}
			handler := ops.routes(apiH, webH)
			pubParsed, _ := url.Parse(tc.publicURL)

			// Helper simulating the Tor/I2P reverse proxy forwarding from 127.0.0.1.
			jar, _ := cookiejar.New(nil)
			doProxy := func(method, path string, form url.Values, headers map[string]string) *httptest.ResponseRecorder {
				t.Helper()
				var body io.Reader
				if form != nil {
					body = strings.NewReader(form.Encode())
				}
				req := httptest.NewRequest(method, path, body)
				req.RemoteAddr = "127.0.0.1:43210"
				req.Host = pubParsed.Host
				req.Header.Set("X-Forwarded-For", "198.51.100.77")
				req.Header.Set("X-Forwarded-Proto", tc.fwdProto)
				if form != nil {
					req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
				}
				reqURL, _ := url.Parse(tc.publicURL + path)
				for _, ck := range jar.Cookies(reqURL) {
					req.AddCookie(ck)
				}
				for k, v := range headers {
					req.Header.Set(k, v)
				}
				rec := httptest.NewRecorder()
				handler.ServeHTTP(rec, req)
				if cookies := rec.Result().Cookies(); len(cookies) > 0 {
					// Record cookies for our test client even over http:// when Secure isn't set,
					// or directly via Jar when matching scheme.
					jar.SetCookies(reqURL, cookies)
				}
				return rec
			}

			csrfRe := regexp.MustCompile(`name="csrf" value="([^"]+)"`)
			extractCSRF := func(body string) string {
				m := csrfRe.FindStringSubmatch(body)
				if m == nil {
					t.Fatalf("missing csrf token in page:\n%s", body)
				}
				return m[1]
			}

			// Register & login behind proxy, verifying cookies, Origin validation,
			// relative redirects, and zero external assets.
			regPage := doProxy(http.MethodGet, "/register", nil, nil)
			if regPage.Code != http.StatusOK {
				t.Fatalf("GET /register = %d", regPage.Code)
			}
			assertPrivacySafeHTML(t, "/register", regPage)
			regCSRF := extractCSRF(regPage.Body.String())

			// Cross-origin POST must be refused with 403.
			badOrigin := doProxy(http.MethodPost, "/register", url.Values{
				"csrf":      {regCSRF},
				"login":     {"toruser01"},
				"password":  {"correct horse battery"},
				"password2": {"correct horse battery"},
			}, map[string]string{"Origin": "http://evil.example"})
			if badOrigin.Code != http.StatusForbidden {
				t.Fatalf("cross-origin POST /register = %d, want 403", badOrigin.Code)
			}

			// Valid same-origin POST behind .onion/.i2p proxy succeeds with relative redirect.
			regPost := doProxy(http.MethodPost, "/register", url.Values{
				"csrf":      {regCSRF},
				"login":     {"toruser01"},
				"password":  {"correct horse battery"},
				"password2": {"correct horse battery"},
			}, map[string]string{"Origin": tc.publicURL})
			if regPost.Code != http.StatusSeeOther {
				t.Fatalf("POST /register = %d: %s", regPost.Code, regPost.Body.String())
			}
			if loc := regPost.Header().Get("Location"); !strings.HasPrefix(loc, "/") || strings.HasPrefix(loc, "//") {
				t.Fatalf("redirect Location = %q, want relative path", loc)
			}

			loginPage := doProxy(http.MethodGet, "/login", nil, nil)
			assertPrivacySafeHTML(t, "/login", loginPage)
			loginCSRF := extractCSRF(loginPage.Body.String())

			loginPost := doProxy(http.MethodPost, "/login", url.Values{
				"csrf":     {loginCSRF},
				"login":    {"toruser01"},
				"password": {"correct horse battery"},
			}, map[string]string{"Origin": tc.publicURL})
			if loginPost.Code != http.StatusSeeOther {
				t.Fatalf("POST /login = %d: %s", loginPost.Code, loginPost.Body.String())
			}
			if loc := loginPost.Header().Get("Location"); !strings.HasPrefix(loc, "/") || strings.HasPrefix(loc, "//") {
				t.Fatalf("login redirect Location = %q, want relative path", loc)
			}
			var sessionCookie *http.Cookie
			for _, ck := range loginPost.Result().Cookies() {
				if ck.Name == tc.wantCookie {
					sessionCookie = ck
				}
			}
			if sessionCookie == nil {
				t.Fatalf("missing expected session cookie %q in %v", tc.wantCookie, loginPost.Result().Cookies())
			}
			if sessionCookie.Secure != tc.wantSecFlag || !sessionCookie.HttpOnly {
				t.Fatalf("cookie flags Secure=%v HttpOnly=%v, want Secure=%v HttpOnly=true", sessionCookie.Secure, sessionCookie.HttpOnly, tc.wantSecFlag)
			}
			hasHSTS := loginPost.Header().Get("Strict-Transport-Security") != ""
			if hasHSTS != tc.wantHSTS {
				t.Fatalf("HSTS present=%v, want %v", hasHSTS, tc.wantHSTS)
			}

			// Setup network behind proxy.
			setupPage := doProxy(http.MethodGet, "/setup", nil, nil)
			assertPrivacySafeHTML(t, "/setup", setupPage)
			setupCSRF := extractCSRF(setupPage.Body.String())
			setupPost := doProxy(http.MethodPost, "/setup", url.Values{
				"csrf":                 {setupCSRF},
				"setup_secret":         {cfg.SetupSecret},
				"name":                 {"Privacy Net"},
				"slug":                 {"privnet"},
				"display_name":         {"Tor Founder"},
				"currency_name":        {"Credits"},
				"decimals":             {"2"},
				"default_credit_limit": {"100.00"},
				"signup_grant":         {"0.00"},
				"join_mode":            {"invite"},
			}, map[string]string{"Origin": tc.publicURL})
			if setupPost.Code != http.StatusSeeOther {
				t.Fatalf("POST /setup = %d: %s", setupPost.Code, setupPost.Body.String())
			}

			// Create invitation and verify invitation link uses PublicBaseURL (.onion/.i2p).
			invPage := doProxy(http.MethodGet, "/n/privnet/admin/invitations", nil, nil)
			if invPage.Code != http.StatusOK {
				t.Fatalf("GET invitations = %d", invPage.Code)
			}
			assertPrivacySafeHTML(t, "/n/privnet/admin/invitations", invPage)
			invCSRF := extractCSRF(invPage.Body.String())
			invPost := doProxy(http.MethodPost, "/n/privnet/admin/invitations", url.Values{
				"csrf": {invCSRF},
				"days": {"7"},
			}, map[string]string{"Origin": tc.publicURL})
			if invPost.Code != http.StatusOK {
				t.Fatalf("POST invitations = %d: %s", invPost.Code, invPost.Body.String())
			}
			if !strings.Contains(invPost.Body.String(), tc.publicURL+"/join/inv_") {
				t.Fatalf("invitation link did not use public-base-url %q:\n%s", tc.publicURL, invPost.Body.String())
			}

			// Check representative HTML pages render with zero external assets.
			for _, p := range []string{"/help", "/n/privnet/", "/n/privnet/listings"} {
				rec := doProxy(http.MethodGet, p, nil, nil)
				if rec.Code != http.StatusOK {
					t.Fatalf("GET %s = %d", p, rec.Code)
				}
				assertPrivacySafeHTML(t, p, rec)
			}
		})
	}
}

var externalAssetRe = regexp.MustCompile(`(?i)<(?:script|link|img|iframe|object|embed|source|video|audio|form)\b[^>]*\b(?:src|href|action)\s*=\s*["']\s*(?:https?:)?//`)

func assertPrivacySafeHTML(t *testing.T, path string, rec *httptest.ResponseRecorder) {
	t.Helper()
	csp := rec.Header().Get("Content-Security-Policy")
	for _, directive := range []string{"default-src 'none'", "style-src 'self'", "script-src 'self'", "img-src 'self'", "connect-src 'self'", "form-action 'self'"} {
		if !strings.Contains(csp, directive) {
			t.Errorf("%s: CSP %q missing %q", path, csp, directive)
		}
	}
	if m := externalAssetRe.FindString(rec.Body.String()); m != "" {
		t.Errorf("%s: rendered HTML references external URL/asset %q", path, m)
	}
}
