package api_test

import (
	"context"
	"net/http"
	"testing"

	"github.com/djshellshoxxx/circula/internal/httpx"
)

const zqNewPassword = "Zq81canary new passphrase"

// API-067a: POST /api/v1/me/password revokes the caller's API tokens by
// default, keeps them for revoke_tokens=false, validates the field strictly,
// and always revokes the session. The response stays 204.
func TestAPIChangePasswordRevokeTokens(t *testing.T) {
	for _, tc := range []struct {
		name      string
		body      m
		tokenLive bool
	}{
		{"default revokes", m{}, false},
		{"explicit true revokes", m{"revoke_tokens": true}, false},
		{"false keeps", m{"revoke_tokens": false}, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			w := newWorld(t)
			sess, _, err := w.env.Svc.Login(context.Background(), "alice", "correct horse battery")
			if err != nil {
				t.Fatal(err)
			}
			hdr := map[string]string{"Cookie": (&http.Cookie{Name: httpx.SessionCookie, Value: sess}).String(), "X-CSRF-Token": csrfFor(sess)}
			wantStatus(t, w.do(req{method: "GET", path: "/api/v1/me", token: w.aliceT}), 200)
			body := m{"current_password": "correct horse battery", "new_password": zqNewPassword}
			for k, v := range tc.body {
				body[k] = v
			}
			rec := w.do(req{method: "POST", path: "/api/v1/me/password", hdr: hdr, body: body})
			wantStatus(t, rec, 204)
			if rec.Body.Len() != 0 {
				t.Errorf("204 carried a body: %q", rec.Body.String())
			}
			wantProblem(t, w.do(req{method: "GET", path: "/api/v1/me", hdr: hdr}), 401, "unauthenticated")
			got := w.do(req{method: "GET", path: "/api/v1/me", token: w.aliceT})
			if tc.tokenLive {
				wantStatus(t, got, 200)
			} else {
				wantProblem(t, got, 401, "unauthenticated")
			}
		})
	}
}

// A non-boolean revoke_tokens is a 422 at /revoke_tokens and changes nothing.
func TestAPIChangePasswordRevokeTokensWrongType(t *testing.T) {
	w := newWorld(t)
	sess, _, err := w.env.Svc.Login(context.Background(), "alice", "correct horse battery")
	if err != nil {
		t.Fatal(err)
	}
	hdr := map[string]string{"Cookie": (&http.Cookie{Name: httpx.SessionCookie, Value: sess}).String(), "X-CSRF-Token": csrfFor(sess)}
	for _, v := range []any{"false", "true", 0, 1, nil, []any{}, m{}} {
		p := wantProblem(t, w.do(req{method: "POST", path: "/api/v1/me/password", hdr: hdr, body: m{
			"current_password": "correct horse battery", "new_password": zqNewPassword, "revoke_tokens": v}}),
			422, "validation-failed")
		if len(p.Errors) != 1 || p.Errors[0].Pointer != "/revoke_tokens" {
			t.Errorf("value %#v: errors %+v", v, p.Errors)
		}
	}
	// Nothing changed: the session, the token and the password are intact.
	wantStatus(t, w.do(req{method: "GET", path: "/api/v1/me", hdr: hdr}), 200)
	wantStatus(t, w.do(req{method: "GET", path: "/api/v1/me", token: w.aliceT}), 200)
	if _, _, err := w.env.Svc.Login(context.Background(), "alice", "correct horse battery"); err != nil {
		t.Errorf("old password no longer works: %v", err)
	}
}

// A wrong current password revokes nothing, whatever revoke_tokens says.
func TestAPIChangePasswordWrongCurrentRevokesNothing(t *testing.T) {
	w := newWorld(t)
	sess, _, err := w.env.Svc.Login(context.Background(), "alice", "correct horse battery")
	if err != nil {
		t.Fatal(err)
	}
	hdr := map[string]string{"Cookie": (&http.Cookie{Name: httpx.SessionCookie, Value: sess}).String(), "X-CSRF-Token": csrfFor(sess)}
	wantProblem(t, w.do(req{method: "POST", path: "/api/v1/me/password", hdr: hdr, body: m{
		"current_password": "Zq81canary wrong", "new_password": zqNewPassword}}), 422, "validation-failed")
	wantStatus(t, w.do(req{method: "GET", path: "/api/v1/me", hdr: hdr}), 200)
	wantStatus(t, w.do(req{method: "GET", path: "/api/v1/me", token: w.aliceT}), 200)
}
