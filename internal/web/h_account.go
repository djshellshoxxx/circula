package web

import (
	"crypto/hmac"
	"encoding/json"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/djshellshoxxx/circula/internal/domain"
	"github.com/djshellshoxxx/circula/internal/service"
	"github.com/djshellshoxxx/circula/internal/web/messages"
)

func (s *server) accountRoutes() {
	s.mux.HandleFunc("GET /account/password", s.auth(s.passwordForm))
	s.mux.HandleFunc("POST /account/password", s.auth(s.passwordPost))
	s.mux.HandleFunc("POST /session/extend", s.auth(s.sessionExtend))
	s.timeZoneRoutes()
}

func (s *server) passwordForm(w http.ResponseWriter, r *http.Request, c *rc) {
	s.render(w, r, nil, "password", 200, &page{Title: messages.Text("auth.title.password")})
}

// passwordPost changes the password (AUTH-03, SEC-003). The service revokes
// every session of the person, including this one, so the person signs in again.
func (s *server) passwordPost(w http.ResponseWriter, r *http.Request, c *rc) {
	p := &page{Title: messages.Text("auth.title.password")}
	show := func(st int, sum string, fe []fieldErr) {
		p.Summary, p.Errors = sum, fe
		if r.PostFormValue("keep_tokens") == "1" { // keep the choice; never echo passwords
			p.V = map[string]string{"keep_tokens": "1"}
		}
		s.render(w, r, nil, "password", st, p)
	}
	key := "pw|" + c.actor.PersonID
	if s.pwFail.blocked(key) {
		show(429, messages.Text("auth.throttle.few_minutes"), nil)
		return
	}
	oldPW, newPW := r.PostFormValue("current_password"), r.PostFormValue("password")
	if newPW != r.PostFormValue("password2") {
		show(422, messages.Text("auth.not_saved"),
			[]fieldErr{{"password2", messages.Text("auth.mismatch.confirm_new")}})
		return
	}
	// API-067a: tokens are revoked unless the person ticks "Keep my API tokens".
	keep := r.PostFormValue("keep_tokens") == "1"
	res, err := s.svc.ChangePasswordWith(r.Context(), c.actor,
		service.PasswordChange{Current: oldPW, New: newPW, KeepTokens: keep})
	switch {
	case err == nil:
	case domain.CodeOf(err) == domain.CodeRateLimited:
		// The durable password-proof budget is shared with MFA/recovery and
		// survives a handler restart. It can run out before pwFail's local
		// allowance, so preserve its rate-limited status at this boundary.
		show(http.StatusTooManyRequests, messages.Text("auth.throttle.few_minutes"), nil)
		return
	case domain.CodeOf(err) == domain.CodeUnauthenticated:
		s.pwFail.fail(key)
		show(422, messages.Text("auth.not_saved"),
			[]fieldErr{{"current_password", messages.Text("auth.field.current_password_wrong")}})
		return
	default:
		cc := &rc{s: s, ctx: r.Context(), actor: c.actor, Net: &domain.Network{}}
		if sum, fe, ok := cc.refuse(err); ok {
			show(422, sum, fe)
			return
		}
		s.fail(w, r, err)
		return
	}
	s.pwFail.reset(key)
	s.clearSession(w, r)
	s.rotateCSRF(w, r)
	// The flash always states the outcome for API tokens, including zero.
	if keep {
		s.setFlash(w, r, messages.Text("auth.flash.password_changed_kept"))
	} else {
		s.setFlash(w, r, messages.Text("auth.flash.password_changed", res.TokensRevoked))
	}
	http.Redirect(w, r, "/login", http.StatusSeeOther)
}

// expiry returns the Unix time at which the current session is expected to
// end and whether staying active can extend it (UX-030). It is advisory: the
// service decides. When win is present it uses the session's effective idle
// and absolute lifetimes (including shorter administrator or reviewer limits,
// SEC-003 / DEC-005) without disclosing which role shortened them.
func (s *server) expiry(r *http.Request, win *service.SessionWindow) (at int64, extendable, ok bool) {
	if s.opts.SessionIdle <= 0 || s.opts.Edge.SessionToken(r) == "" {
		return 0, false, false
	}
	now := s.opts.Clock.Now()
	if win != nil {
		effIdle := s.opts.SessionIdle
		if win.Idle > 0 && win.Idle < effIdle {
			effIdle = win.Idle
		}
		effMax := win.MaxAge
		if s.opts.SessionMax > 0 && (effMax <= 0 || s.opts.SessionMax < effMax) {
			effMax = s.opts.SessionMax
		}
		base := win.LastSeenAt
		if base.IsZero() {
			base = now
		}
		idleEnd := base.Add(effIdle)
		absEnd := win.ExpiresAt
		if effMax > 0 {
			if capEnd := win.CreatedAt.Add(effMax); absEnd.IsZero() || capEnd.Before(absEnd) {
				absEnd = capEnd
			}
		}
		if !absEnd.IsZero() && !idleEnd.Before(absEnd) {
			return absEnd.Unix(), false, true
		}
		return idleEnd.Unix(), true, true
	}
	end, extendable := now.Add(s.opts.SessionIdle), true
	if c, err := r.Cookie(cookieStart); err == nil && s.opts.SessionMax > 0 {
		v, sig, found := strings.Cut(c.Value, ".")
		if n, perr := strconv.ParseInt(v, 10, 64); found && perr == nil && hmac.Equal([]byte(sig), []byte(s.mac("start"+v))) {
			if abs := time.Unix(n, 0).Add(s.opts.SessionMax); abs.Before(end) {
				end, extendable = abs, false
			}
		}
	}
	return end.Unix(), extendable, true
}

// sessionExtend is the target of the "Stay signed in" button. Reaching it
// already refreshed the session's idle timer (AuthenticateSession); it reports
// the new expected end.
func (s *server) sessionExtend(w http.ResponseWriter, r *http.Request, c *rc) {
	c.loadDisplayZone()
	at, ext, ok := s.expiry(r, c.session)
	w.Header().Set("Content-Type", "application/json")
	if !ok {
		http.Error(w, `{"error":"unavailable"}`, http.StatusNotFound)
		return
	}
	_ = json.NewEncoder(w).Encode(map[string]any{"expires": at, "extendable": ext,
		"expires_text": messages.DateTime(c.at(time.Unix(at, 0))),
	})
}
