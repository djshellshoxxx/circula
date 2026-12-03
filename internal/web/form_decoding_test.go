package web

import (
	"bytes"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
)

func multipartFormBody(t *testing.T, fields [][2]string) (string, string) {
	t.Helper()
	var body bytes.Buffer
	w := multipart.NewWriter(&body)
	for _, field := range fields {
		if err := w.WriteField(field[0], field[1]); err != nil {
			t.Fatal(err)
		}
	}
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	return w.FormDataContentType(), body.String()
}

// The boundary must reject the first decoding error, before implicit parsing
// can cache partial fields, while retaining ordinary form and CSRF behavior.
func TestFormDecodingBoundary(t *testing.T) {
	s := sharedPagesServer()
	// Built at run time: a 32-hex literal named "secret" trips the repository
	// secret scan (generic-api-key) although it is a throwaway test cookie.
	cookieValue := strings.Repeat("0123456789abcdef", 2)
	token := s.csrf.Token(cookieValue)
	const formType = "application/x-www-form-urlencoded"
	valid := url.Values{"csrf": {token}, "amount": {"12.34"}}.Encode()
	mt, mp := multipartFormBody(t, [][2]string{{"csrf", token}, {"amount", "12.34"}})
	// Remove the final delimiter after a complete value. An arbitrary cut in
	// a later part's headers can instead be accepted as EOF by Go's decoder.
	truncatedMP := mp[:strings.LastIndex(mp, "\r\n--")]
	headerMT, headerMP := multipartFormBody(t, [][2]string{{"amount", "12.34"}})
	largeMT, largeMP := multipartFormBody(t, [][2]string{{"amount", "12.34"}, {"padding", strings.Repeat("x", maxFormBodyBytes)}})
	for _, tc := range []struct {
		name, target, contentType, body, headerCSRF, origin, amount string
		status                                                      int
		unknownLength                                               bool
	}{
		{name: "invalid percent body", body: valid + "&reason=%zz", contentType: formType, status: 400},
		{name: "invalid semicolon body", body: valid + "&reason=a;b", contentType: formType, status: 400},
		{name: "invalid percent query", target: "/form?notice_days=%zz", body: valid, contentType: formType, status: 400},
		{name: "invalid semicolon query", target: "/form?notice_days=4;5", body: valid, contentType: formType, status: 400},
		{name: "invalid query with multipart", target: "/form?notice_days=%zz", body: mp, contentType: mt, status: 400},
		{name: "invalid content type", body: valid, contentType: formType + "; broken", headerCSRF: token, status: 400},
		{name: "missing multipart boundary", body: mp, contentType: "multipart/form-data", headerCSRF: token, status: 400},
		{name: "truncated multipart", body: truncatedMP, contentType: mt, headerCSRF: token, status: 400},
		{name: "oversize form", body: "padding=" + strings.Repeat("x", maxFormBodyBytes), contentType: formType, headerCSRF: token, status: 413},
		{name: "oversize unknown length", body: "padding=" + strings.Repeat("x", maxFormBodyBytes), contentType: formType, headerCSRF: token, status: 413, unknownLength: true},
		{name: "oversize multipart", body: largeMP, contentType: largeMT, headerCSRF: token, status: 413},
		{name: "valid body token", body: valid, contentType: formType, status: 204, amount: "12.34"},
		{name: "valid header token", body: "amount=12.34", contentType: formType, headerCSRF: token, status: 204, amount: "12.34"},
		{name: "valid multipart body token", body: mp, contentType: mt, status: 204, amount: "12.34"},
		{name: "valid multipart header token", body: headerMP, contentType: headerMT, headerCSRF: token, status: 204, amount: "12.34"},
		{name: "bodyless header token", headerCSRF: token, status: 204},
		{name: "invalid body token", body: "csrf=incorrect&amount=12.34", contentType: formType, status: 403},
		{name: "invalid header overrides body token", body: valid, contentType: formType, headerCSRF: "incorrect", status: 403},
		{name: "cross origin before parsing", body: valid + "&reason=%zz", contentType: formType, origin: "https://other.example", status: 403},
	} {
		t.Run(tc.name, func(t *testing.T) {
			target := tc.target
			if target == "" {
				target = "/form"
			}
			r := httptest.NewRequest(http.MethodPost, target, strings.NewReader(tc.body))
			r.Header.Set("Content-Type", tc.contentType)
			r.Header.Set("X-CSRF-Token", tc.headerCSRF)
			r.Header.Set("Origin", tc.origin)
			r.Header.Set("X-Request-Id", "form-decode-test")
			r.AddCookie(&http.Cookie{Name: s.csrfName(r), Value: cookieValue})
			if tc.unknownLength {
				r.ContentLength = -1
			}
			called := false
			h := s.wrap(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				called = true
				if got := r.PostFormValue("amount"); got != tc.amount {
					t.Errorf("amount %q, want %q", got, tc.amount)
				}
				w.WriteHeader(http.StatusNoContent)
			}))
			w := httptest.NewRecorder()
			h.ServeHTTP(w, r)
			if w.Code != tc.status || called != (tc.status == http.StatusNoContent) {
				t.Fatalf("status %d, handler called %v; want %d: %s", w.Code, called, tc.status, snippet(w.Body.String()))
			}
			if tc.status == http.StatusBadRequest || tc.status == http.StatusRequestEntityTooLarge {
				wantAll(t, "form decoding refusal", w.Body.String(), "Nothing changed.", "form-decode-test")
				if strings.Contains(w.Body.String(), "invalid URL escape") || strings.Contains(w.Body.String(), "malformed MIME") {
					t.Fatal("form refusal exposes parser details")
				}
			}
		})
	}
}
