package web

import (
	"net/http"
	"sort"
	"strconv"
	"strings"

	"github.com/djshellshoxxx/circula/internal/domain"
	"github.com/djshellshoxxx/circula/internal/service"
	"github.com/djshellshoxxx/circula/internal/web/messages"
)

func init() {
	extraRoutes = append(extraRoutes, func(s *server) {
		s.mux.HandleFunc("GET /n/{slug}/terms", s.netH(s.termsPage))
		s.mux.HandleFunc("POST /n/{slug}/terms", s.netH(s.termsAccept))
		s.mux.HandleFunc("GET /n/{slug}/policy", s.netH(s.rulesPage))
		s.mux.HandleFunc("GET /n/{slug}/leave", s.netH(s.leaveForm))
		s.mux.HandleFunc("POST /n/{slug}/leave", s.netH(s.leavePost))
		s.mux.HandleFunc("GET /n/{slug}/admin/terms", s.adminH(s.adminTermsForm))
		s.mux.HandleFunc("POST /n/{slug}/admin/terms", s.adminH(s.adminTermsPost))
		s.mux.HandleFunc("POST /n/{slug}/admin/policy/cancel", s.adminH(s.policyCancel))
	})
}

// paragraphs splits free text into paragraphs on blank lines, for display.
func paragraphs(s string) []string {
	var out []string
	for _, p := range strings.Split(strings.ReplaceAll(s, "\r\n", "\n"), "\n\n") {
		if p = strings.TrimSpace(p); p != "" {
			out = append(out, p)
		}
	}
	return out
}

type termsData struct {
	Terms           *domain.Terms
	Paras           []string
	Accepted        int
	NeedsAcceptance bool
	Next            string
}

func (s *server) termsPage(w http.ResponseWriter, r *http.Request, c *rc) {
	v, err := s.svc.CurrentTerms(r.Context(), c.actor, c.netID())
	if err != nil {
		s.fail(w, r, err)
		return
	}
	d := &termsData{Terms: v.Current, Accepted: v.Accepted, NeedsAcceptance: v.NeedsAcceptance() && c.Me.Status == domain.MemberActive,
		Next: safeNext(r.URL.Query().Get("next"))}
	if v.Current != nil {
		d.Paras = paragraphs(v.Current.Body)
	}
	s.render(w, r, c, "terms", 200, &page{Title: messages.Text("terms.title"), D: d})
}

func (s *server) termsAccept(w http.ResponseWriter, r *http.Request, c *rc) {
	ver, _ := strconv.Atoi(r.PostFormValue("version"))
	if r.PostFormValue("accept") != "1" {
		v, err := s.svc.CurrentTerms(r.Context(), c.actor, c.netID())
		if err != nil {
			s.fail(w, r, err)
			return
		}
		d := &termsData{Terms: v.Current, Accepted: v.Accepted, NeedsAcceptance: true,
			Next: safeNext(r.PostFormValue("next"))}
		if v.Current != nil {
			d.Paras = paragraphs(v.Current.Body)
		}
		s.render(w, r, c, "terms", 422, &page{Title: messages.Text("terms.title"), D: d,
			Summary: messages.Text("terms.accept_required"),
			Errors:  []fieldErr{{"accept", messages.Text("terms.accept_field")}}})
		return
	}
	if err := s.svc.AcceptTerms(r.Context(), c.actor, c.netID(), ver); err != nil {
		if domain.CodeOf(err) == domain.CodeValidation || domain.CodeOf(err) == domain.CodeInvalidState {
			s.setFlash(w, r, messages.Text("terms.changed"))
			http.Redirect(w, r, c.base()+"/terms", http.StatusSeeOther)
			return
		}
		s.fail(w, r, err)
		return
	}
	s.setFlash(w, r, messages.Text("terms.accepted_flash", strconv.Itoa(ver)))
	dest := c.base() + "/trades"
	if n := safeNext(r.PostFormValue("next")); n != "" {
		dest = n
	}
	http.Redirect(w, r, dest, http.StatusSeeOther) //nolint:gosec // G710: dest is a fixed local path or one that safeNext checked
}

// ---- change log (GOV-002, GOV-003) ----

type ruleRow struct {
	Version                  int
	Lines                    []string
	Reason, NoticeReason     string
	Announced, Effective     any
	NoticeDays               int
	Pending, Withdrawn, Init bool
	// GOV-006: objections to a pending change. Administrators get the count
	// and every objection; a member gets their own and whether they can object.
	ObjectionCount  string
	ObjectionsShown int
	ObjectionsMore  bool
	Objections      []objectionView
	Mine            *objectionView
	CanObject       bool
}

func fmtChangeValue(key string, v any, dec int) string {
	switch key {
	case "default_credit_limit", "max_tx_amount", "signup_grant":
		if n, ok := v.(int64); ok {
			return domain.FormatAmount(n, dec)
		}
	}
	return fmtAny(v)
}

func fmtAny(v any) string {
	switch x := v.(type) {
	case string:
		return x
	case int:
		return messages.Text("rules.quantity", x)
	case int64:
		return messages.Text("rules.quantity", x)
	case bool:
		if x {
			return messages.Text("rules.yes")
		}
		return messages.Text("rules.no")
	}
	return ""
}

func (c *rc) ruleRows(log []service.PolicyLogEntry, dec int) []ruleRow {
	out := make([]ruleRow, 0, len(log))
	for _, e := range log {
		row := ruleRow{Version: e.Version, Reason: e.Reason, NoticeReason: e.NoticeReason, NoticeDays: e.NoticeDays,
			Announced: c.when(e.AnnouncedAt), Effective: c.when(e.EffectiveAt), Pending: e.Pending, Withdrawn: e.Withdrawn,
			Init: e.Previous == nil && e.Version == 1}
		keys := make([]string, 0, len(e.Changes))
		for k := range e.Changes {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		for _, k := range keys {
			if prev, ok := e.Previous[k]; ok {
				row.Lines = append(row.Lines, messages.Text("rules.change", label(k), fmtChangeValue(k, prev, dec), fmtChangeValue(k, e.Changes[k], dec)))
			} else {
				row.Lines = append(row.Lines, messages.Text("rules.initial_value", label(k), fmtChangeValue(k, e.Changes[k], dec)))
			}
		}
		out = append(out, row)
	}
	return out
}

type rulesData struct {
	Rows     []ruleRow
	Terms    *domain.Terms
	CanLeave bool
}

func (s *server) rulesPage(w http.ResponseWriter, r *http.Request, c *rc) {
	s.rulesRender(w, r, c, 200, &page{})
}

func (s *server) rulesRender(w http.ResponseWriter, r *http.Request, c *rc, status int, p *page) {
	log, err := s.svc.PolicyLog(r.Context(), c.actor, c.netID())
	if err != nil {
		s.fail(w, r, err)
		return
	}
	tv, err := s.svc.CurrentTerms(r.Context(), c.actor, c.netID())
	if err != nil {
		s.fail(w, r, err)
		return
	}
	rows := c.ruleRows(log, c.Net.Policy.Decimals)
	for i := range rows {
		if err := s.fillObjections(r, c, &rows[i], false); err != nil {
			s.fail(w, r, err)
			return
		}
	}
	p.Title = messages.Text("rules.title")
	p.D = &rulesData{Rows: rows, Terms: tv.Current, CanLeave: c.Me.Status == domain.MemberActive || c.Me.Status == domain.MemberSuspended}
	s.render(w, r, c, "rules", status, p)
}

// ---- administrator: terms and scheduled policy changes ----

func (s *server) adminTermsForm(w http.ResponseWriter, r *http.Request, c *rc) {
	s.adminTermsRender(w, r, c, 200, &page{})
}

func (s *server) adminTermsRender(w http.ResponseWriter, r *http.Request, c *rc, status int, p *page) {
	v, err := s.svc.CurrentTerms(r.Context(), c.actor, c.netID())
	if err != nil {
		s.fail(w, r, err)
		return
	}
	p.Title = messages.Text("terms.admin.title")
	d := &termsData{Terms: v.Current}
	if v.Current != nil {
		d.Paras = paragraphs(v.Current.Body)
		if p.V == nil {
			p.V = map[string]string{"body": v.Current.Body}
		}
	}
	p.D = d
	s.render(w, r, c, "admin_terms", status, p)
}

func (s *server) adminTermsPost(w http.ResponseWriter, r *http.Request, c *rc) {
	v := formValues(r)
	t, err := s.svc.PublishTerms(r.Context(), c.actor, c.netID(), v["body"])
	if err != nil {
		sum, fe, ok := c.refuse(err)
		if !ok {
			s.fail(w, r, err)
			return
		}
		s.adminTermsRender(w, r, c, 422, &page{V: v, Summary: sum, Errors: fe})
		return
	}
	s.setFlash(w, r, messages.Text("terms.admin.published_flash", strconv.Itoa(t.Version)))
	http.Redirect(w, r, c.base()+"/admin/terms", http.StatusSeeOther)
}

func (s *server) policyCancel(w http.ResponseWriter, r *http.Request, c *rc) {
	reason := strings.TrimSpace(r.PostFormValue("reason"))
	if reason == "" {
		reason = "Scheduled change cancelled"
	}
	_, err := s.svc.UpdatePolicy(r.Context(), c.actor, c.netID(), service.PolicyChange{Policy: c.Net.Policy, Reason: reason, IdempotencyKey: idemKey(r)})
	if err != nil {
		s.fail(w, r, err)
		return
	}
	s.setFlash(w, r, messages.Text("rules.cancelled_flash"))
	http.Redirect(w, r, c.base()+"/admin/policy", http.StatusSeeOther)
}

// ---- leaving the network (FR-014, GOV-010) ----

type leaveBlocker struct {
	Text string
	Href string
}

type leaveData struct {
	*service.DepartPreview
	BlockerRows []leaveBlocker
}

// departureRows decorates only the current service-authored blocker formats.
// Unknown text stays visible and escaped, without inventing a navigation target.
func (c *rc) departureRows(pv *service.DepartPreview) []leaveBlocker {
	rows := make([]leaveBlocker, 0, len(pv.Blockers))
	for _, text := range pv.Blockers {
		row := leaveBlocker{Text: text}
		switch {
		case strings.HasPrefix(text, "disputed transaction "):
			id := strings.TrimPrefix(text, "disputed transaction ")
			if domain.ValidRecordID(id) {
				row.Href = c.base() + "/trades/" + id
			}
		case text == "last active administrator":
			row.Href = c.base() + "/admin/members?status=active"
			// An administrator whose network requires MFA must first enrol.
			// Keep the existing administrator gate; do not link to a forbidden page.
			if c.isActive() && c.Me.HasRole(domain.RoleAdmin) && !c.isAdmin() {
				row.Href = "/account/security/mfa/enrol"
			}
		}
		rows = append(rows, row)
	}
	return rows
}

func (s *server) leaveForm(w http.ResponseWriter, r *http.Request, c *rc) {
	s.leaveRender(w, r, c, 200, &page{})
}

func (s *server) leaveRender(w http.ResponseWriter, r *http.Request, c *rc, status int, p *page) {
	pv, err := s.svc.PreviewDeparture(r.Context(), c.actor, c.netID())
	if err != nil {
		s.fail(w, r, err)
		return
	}
	p.Title = messages.Text("leave.title")
	p.D = &leaveData{DepartPreview: pv, BlockerRows: c.departureRows(pv)}
	s.render(w, r, c, "leave", status, p)
}

func (s *server) leavePost(w http.ResponseWriter, r *http.Request, c *rc) {
	v := formValues(r)
	if v["confirm"] != "1" {
		s.leaveRender(w, r, c, 422, &page{V: v, Summary: messages.Text("leave.confirm_required"),
			Errors: []fieldErr{{"confirm", messages.Text("leave.confirm_error")}}})
		return
	}
	_, err := s.svc.DepartMember(r.Context(), c.actor, c.netID(), service.DepartInput{Reason: strings.TrimSpace(v["reason"])})
	if err != nil {
		sum, fe, ok := c.refuse(err)
		if !ok {
			s.fail(w, r, err)
			return
		}
		s.leaveRender(w, r, c, http.StatusConflict, &page{V: v, Summary: sum, Errors: fe})
		return
	}
	s.setFlash(w, r, messages.Text("leave.left", c.Net.Name))
	http.Redirect(w, r, c.base()+"/history", http.StatusSeeOther)
}
