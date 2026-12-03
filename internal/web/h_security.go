package web

import (
	"errors"
	"html/template"
	"net/http"
	"time"

	"github.com/djshellshoxxx/circula/internal/domain"
	"github.com/djshellshoxxx/circula/internal/service"
	"github.com/djshellshoxxx/circula/internal/web/messages"
)

// Account security pages: second factor (SEC-007) and security notices
// (SEC-012). Pages hold no rules; they call the service.

func init() {
	extraRoutes = append(extraRoutes, func(s *server) {
		s.mux.HandleFunc("GET /account/security", s.auth(s.securityPage))
		s.mux.HandleFunc("POST /account/security/ack", s.auth(s.securityAck))
		s.mux.HandleFunc("GET /account/security/mfa/enrol", s.auth(s.mfaEnrolPage))
		s.mux.HandleFunc("POST /account/security/mfa/enrol", s.auth(s.mfaEnrolBegin))
		s.mux.HandleFunc("POST /account/security/mfa/enrol/confirm", s.auth(s.mfaEnrolConfirm))
		s.mux.HandleFunc("POST /account/security/mfa/disable", s.auth(s.mfaDisable))
		s.mux.HandleFunc("POST /account/security/mfa/recovery", s.auth(s.mfaRecovery))
		s.mux.HandleFunc("GET /login/mfa", func(w http.ResponseWriter, r *http.Request) {
			http.Redirect(w, r, "/login", http.StatusSeeOther) // the challenge only travels in the POST
		})
		s.mux.HandleFunc("POST /login/mfa", s.loginMFAPost)
	})
}

var noticeText = map[string]string{
	domain.NoticePasswordChanged:  messages.Text("security.notice.password_changed"),
	domain.NoticeMFAEnabled:       messages.Text("security.notice.mfa_enabled"),
	domain.NoticeMFADisabled:      messages.Text("security.notice.mfa_disabled"),
	domain.NoticeRecoveryRegen:    messages.Text("security.notice.recovery_regen"),
	domain.NoticeRecoveryCodeUsed: messages.Text("security.notice.recovery_used"),
	domain.NoticeTokenCreated:     messages.Text("security.notice.token_created"),
	domain.NoticeTokenRevoked:     messages.Text("security.notice.token_revoked"),
	domain.NoticeAdminGranted:     messages.Text("security.notice.admin_granted"),
}

type noticeView struct {
	Text   string
	Detail string
	When   time.Time
	New    bool
}

type securityData struct {
	MFA     *service.MFAStatus
	Notices []noticeView
	Unseen  int
}

// secBanner fills the "new security notices" count shown in the page header.
func (s *server) secBanner(r *http.Request, a domain.Actor, p *page) {
	if n, err := s.svc.CountUnseenSecurityNotices(r.Context(), a); err == nil {
		p.SecUnseen = n
	}
}

func (s *server) renderSecurity(w http.ResponseWriter, r *http.Request, c *rc, status int, p *page) {
	st, err := s.svc.MFAStatus(r.Context(), c.actor)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	ns, err := s.svc.ListSecurityNotices(r.Context(), c.actor, false)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	d := &securityData{MFA: st}
	for _, n := range ns {
		t := noticeText[n.Kind]
		if t == "" {
			t = messages.Text("security.notice.other")
		}
		d.Notices = append(d.Notices, noticeView{Text: t, Detail: n.Detail, When: n.CreatedAt, New: n.SeenAt == nil})
		if n.SeenAt == nil {
			d.Unseen++
		}
	}
	p.Title, p.D = messages.Text("auth.title.security"), d
	s.render(w, r, c, "security", status, p)
}

func (s *server) securityPage(w http.ResponseWriter, r *http.Request, c *rc) {
	s.renderSecurity(w, r, c, 200, &page{})
}

func (s *server) securityAck(w http.ResponseWriter, r *http.Request, c *rc) {
	if _, err := s.svc.AckSecurityNotices(r.Context(), c.actor); err != nil {
		s.fail(w, r, err)
		return
	}
	s.setFlash(w, r, messages.Text("auth.flash.notices_read"))
	http.Redirect(w, r, "/account/security", http.StatusSeeOther)
}

// mfaRefusal maps second-factor service errors to page text. ok=false: use fail.
func mfaRefusal(err error, codeField string) (status int, summary string, fe []fieldErr, ok bool) {
	var de *domain.Error
	if !errors.As(err, &de) {
		return 0, "", nil, false
	}
	switch de.Code {
	case domain.CodeValidation:
		for _, f := range de.Fields {
			switch f.Field {
			case "password":
				fe = append(fe, fieldErr{"password", messages.Text("auth.field.password_wrong")})
			default:
				fe = append(fe, fieldErr{codeField, messages.Text("auth.field.code_wrong")})
			}
		}
		return 422, messages.Text("auth.not_saved"), fe, true
	case domain.CodeRateLimited:
		return 429, messages.Text("auth.throttle.few_minutes"), nil, true
	case domain.CodeInvalidState:
		return 409, messages.Text("auth.mfa.invalid_state"), nil, true
	case domain.CodeConflict:
		return 409, messages.Text("auth.mfa.already_on"), nil, true
	}
	return 0, "", nil, false
}

func (s *server) mfaEnrolPage(w http.ResponseWriter, r *http.Request, c *rc) {
	st, err := s.svc.MFAStatus(r.Context(), c.actor)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	s.render(w, r, nil, "mfa_enrol", 200, &page{Title: messages.Text("auth.title.mfa_enrol"), D: &enrolData{Status: st}})
}

type enrolData struct {
	Status *service.MFAStatus
	Enrol  *service.MFAEnrolment // set only on the response that shows the secret
	QR     template.HTML         // inline SVG of Enrol.URI; empty when it cannot be drawn (UX-053)
}

// showEnrol renders the setup key. Enrolment needs the current password (A3-03),
// so it is asked for again here; when it is wrong the start page comes back
// with that error instead.
func (s *server) showEnrol(w http.ResponseWriter, r *http.Request, c *rc, status int, p *page, password string) {
	en, err := s.svc.BeginMFAEnrolment(r.Context(), c.actor, password) // resumes the pending secret
	d := &enrolData{Enrol: en}
	if err == nil && en != nil {
		// A drawing failure leaves the typed key; the error carries no secret.
		if q, qerr := qrSVG(en.URI, messages.Text("auth.enrol.qr_label")); qerr != nil {
			s.log.Error("enrolment QR not drawn", "request_id", reqID(r))
		} else {
			d.QR = q
		}
	}
	if err != nil {
		st, sum, fe, ok := mfaRefusal(err, "code")
		if !ok {
			s.fail(w, r, err)
			return
		}
		p.Summary, p.Errors, status = sum, fe, st
		if d.Status, err = s.svc.MFAStatus(r.Context(), c.actor); err != nil {
			s.fail(w, r, err)
			return
		}
	}
	p.Title, p.D = messages.Text("auth.title.mfa_enrol"), d
	s.render(w, r, nil, "mfa_enrol", status, p)
}

func (s *server) enrolBlocked(w http.ResponseWriter, r *http.Request, c *rc) {
	st, err := s.svc.MFAStatus(r.Context(), c.actor)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	s.render(w, r, nil, "mfa_enrol", 429, &page{Title: messages.Text("auth.title.mfa_enrol"), D: &enrolData{Status: st},
		Summary: messages.Text("auth.throttle.few_minutes")})
}

func (s *server) mfaEnrolBegin(w http.ResponseWriter, r *http.Request, c *rc) {
	key := "mfa|" + c.actor.PersonID
	if s.pwFail.blocked(key) {
		s.enrolBlocked(w, r, c)
		return
	}
	s.showEnrol(w, r, c, 200, &page{}, r.PostFormValue("password"))
}

func (s *server) mfaEnrolConfirm(w http.ResponseWriter, r *http.Request, c *rc) {
	key := "mfa|" + c.actor.PersonID
	if s.pwFail.blocked(key) {
		s.enrolBlocked(w, r, c)
		return
	}
	pw := r.PostFormValue("password")
	codes, err := s.svc.ConfirmMFAEnrolment(r.Context(), c.actor, pw, r.PostFormValue("code"))
	if err != nil {
		if st, sum, fe, ok := mfaRefusal(err, "code"); ok {
			if domain.CodeOf(err) == domain.CodeValidation {
				s.pwFail.fail(key)
			}
			p := &page{Summary: sum, Errors: fe}
			s.showEnrol(w, r, c, st, p, pw)
			return
		}
		s.fail(w, r, err)
		return
	}
	s.pwFail.reset(key)
	s.render(w, r, nil, "mfa_recovery", 200, &page{Title: messages.Text("auth.title.mfa_save"), D: codes})
}

func (s *server) mfaDisable(w http.ResponseWriter, r *http.Request, c *rc) {
	key := "mfa|" + c.actor.PersonID
	if s.pwFail.blocked(key) {
		s.renderSecurity(w, r, c, 429, &page{Summary: messages.Text("auth.throttle.few_minutes")})
		return
	}
	err := s.svc.DisableMFA(r.Context(), c.actor, r.PostFormValue("password"), r.PostFormValue("code"))
	if err != nil {
		if st, sum, fe, ok := mfaRefusal(err, "disable_code"); ok {
			if domain.CodeOf(err) == domain.CodeValidation {
				s.pwFail.fail(key)
			}
			s.renderSecurity(w, r, c, st, &page{Summary: sum, Errors: fe})
			return
		}
		s.fail(w, r, err)
		return
	}
	s.pwFail.reset(key)
	s.setFlash(w, r, messages.Text("auth.flash.mfa_off"))
	http.Redirect(w, r, "/account/security", http.StatusSeeOther)
}

func (s *server) mfaRecovery(w http.ResponseWriter, r *http.Request, c *rc) {
	key := "mfa|" + c.actor.PersonID
	if s.pwFail.blocked(key) {
		s.renderSecurity(w, r, c, 429, &page{Summary: messages.Text("auth.throttle.few_minutes")})
		return
	}
	codes, err := s.svc.RegenerateRecoveryCodes(r.Context(), c.actor, r.PostFormValue("code"))
	if err != nil {
		if st, sum, fe, ok := mfaRefusal(err, "regen_code"); ok {
			if domain.CodeOf(err) == domain.CodeValidation {
				s.pwFail.fail(key)
			}
			s.renderSecurity(w, r, c, st, &page{Summary: sum, Errors: fe})
			return
		}
		s.fail(w, r, err)
		return
	}
	s.pwFail.reset(key)
	s.render(w, r, nil, "mfa_recovery", 200, &page{Title: messages.Text("auth.title.mfa_save_new"), D: codes})
}

// renderMFAStep shows the second step of sign-in. The challenge is a
// single-use, five-minute value that only exists in this form.
func (s *server) renderMFAStep(w http.ResponseWriter, r *http.Request, status int, challenge, next, summary string) {
	p := &page{Title: messages.Text("auth.title.mfa_challenge"), D: challenge, Next: next, Summary: summary}
	if status == 401 {
		p.Errors = []fieldErr{{"code", messages.Text("auth.mfa.step_failed_field")}}
	}
	s.render(w, r, nil, "login_mfa", status, p)
}

func (s *server) loginMFAPost(w http.ResponseWriter, r *http.Request) {
	challenge, next := r.PostFormValue("challenge"), safeNext(r.PostFormValue("next"))
	ip := s.clientIP(r)
	if s.ipFail.blocked(ip) {
		s.renderMFAStep(w, r, 429, challenge, next, messages.Text("auth.throttle.minute"))
		return
	}
	tok, _, err := s.svc.CompleteMFA(r.Context(), challenge, r.PostFormValue("code"))
	switch domain.CodeOf(err) {
	case "":
		s.startSession(w, r, tok)
		dest := next
		if dest == "" {
			dest = "/"
		}
		http.Redirect(w, r, dest, http.StatusSeeOther) //nolint:gosec // G710: dest comes from safeNext (local paths only)
	case domain.CodeUnauthenticated, domain.CodeValidation:
		s.ipFail.fail(ip)
		s.renderMFAStep(w, r, 401, challenge, next, messages.Text("auth.mfa.step_failed"))
	case domain.CodeRateLimited:
		s.renderMFAStep(w, r, 429, challenge, next, messages.Text("auth.throttle.account"))
	default:
		s.fail(w, r, err)
	}
}
