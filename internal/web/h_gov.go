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
		s.mux.HandleFunc("POST /n/{slug}/policy/object", s.netH(s.policyObjectPost))
		s.mux.HandleFunc("POST /n/{slug}/policy/objections/{id}/withdraw", s.netH(s.policyObjectionWithdrawPost))
		s.mux.HandleFunc("GET /n/{slug}/leave", s.netH(s.leaveForm))
		s.mux.HandleFunc("POST /n/{slug}/leave", s.netH(s.leavePost))
		s.mux.HandleFunc("GET /n/{slug}/admin/terms", s.adminH(s.adminTermsForm))
		s.mux.HandleFunc("POST /n/{slug}/admin/terms", s.adminH(s.adminTermsPost))
		s.mux.HandleFunc("POST /n/{slug}/admin/policy/cancel", s.adminH(s.policyCancel))
		s.mux.HandleFunc("POST /n/{slug}/admin/policy/objections/{id}/respond", s.adminH(s.adminPolicyObjectionRespondPost))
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
}

func fmtChangeValue(key string, v any, dec int) string {
	switch key {
	case "default_credit_limit", "max_tx_amount", "signup_grant", "dual_control_threshold":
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

type policyObjectionRow struct {
	ID            string // populated ONLY when Mine is true
	StatusLabel   string
	Reason        string
	Created       any
	Withdrawn     any
	AdminResponse string
	RespondedAt   any
	Mine          bool
	CanWithdraw   bool
}

type policyObjectionSummaryVM struct {
	Total     int
	Recorded  int
	Withdrawn int
	Items     []policyObjectionRow
}

type rulesData struct {
	Summary            *policySummary
	Rows               []ruleRow
	Terms              *domain.Terms
	CanLeave           bool
	HasPending         bool
	PendingVersion     int
	Objections         *policyObjectionSummaryVM
	CanObject          bool
	HasActiveObjection bool
	IsActiveMember     bool
}

func (s *server) rulesPage(w http.ResponseWriter, r *http.Request, c *rc) {
	s.rulesRender(w, r, c, http.StatusOK, &page{})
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
	d := &rulesData{
		Summary:        buildPolicySummary(c),
		Rows:           c.ruleRows(log, c.Net.Policy.Decimals),
		Terms:          tv.Current,
		CanLeave:       c.Me.Status == domain.MemberActive || c.Me.Status == domain.MemberSuspended,
		IsActiveMember: c.isActive(),
	}
	for _, e := range log {
		if e.Pending && !e.Withdrawn {
			d.HasPending = true
			d.PendingVersion = e.Version
			break
		}
	}
	if d.HasPending {
		view, err := s.svc.ListPolicyObjections(r.Context(), c.actor, c.netID(), d.PendingVersion)
		if err != nil {
			s.fail(w, r, err)
			return
		}
		vm := &policyObjectionSummaryVM{
			Total:     view.Summary.TotalCount,
			Recorded:  view.Summary.RecordedCount,
			Withdrawn: view.Summary.WithdrawnCount,
			Items:     make([]policyObjectionRow, 0, len(view.Summary.Objections)),
		}
		for _, item := range view.Summary.Objections {
			lbl := messages.Text("rules.objections.status_recorded")
			if item.Status == domain.PolicyObjectionWithdrawn {
				lbl = messages.Text("rules.objections.status_withdrawn")
			}
			row := policyObjectionRow{
				StatusLabel:   lbl,
				Reason:        item.Reason,
				Created:       c.when(item.CreatedAt),
				AdminResponse: item.AdminResponse,
				Mine:          item.Mine,
				CanWithdraw:   item.Mine && item.Status == domain.PolicyObjectionRecorded && c.isActive(),
			}
			if item.Mine {
				row.ID = item.ID
				if item.Status == domain.PolicyObjectionRecorded {
					d.HasActiveObjection = true
				}
			}
			if item.WithdrawnAt != nil {
				row.Withdrawn = c.when(*item.WithdrawnAt)
			}
			if item.RespondedAt != nil {
				row.RespondedAt = c.when(*item.RespondedAt)
			}
			vm.Items = append(vm.Items, row)
		}
		d.Objections = vm
		d.CanObject = c.isActive() && !d.HasActiveObjection
	}
	if len(p.Errors) > 0 && !d.CanObject {
		p.Errors = nil
	}
	p.Title = messages.Text("rules.title")
	p.D = d
	s.render(w, r, c, "rules", status, p)
}

func (s *server) policyObjectPost(w http.ResponseWriter, r *http.Request, c *rc) {
	v := formValues(r)
	ver, _ := strconv.Atoi(strings.TrimSpace(v["policy_version"]))
	reason := strings.TrimSpace(v["reason"])
	if reason == "" {
		s.rulesRender(w, r, c, http.StatusUnprocessableEntity, &page{
			V:       v,
			Summary: messages.Text("rules.objections.invalid"),
			Errors:  []fieldErr{{"reason", messages.Text("rules.objections.reason_required")}},
		})
		return
	}
	obj, err := s.svc.SubmitPolicyObjection(r.Context(), c.actor, c.netID(), service.PolicyObjectionInput{
		PolicyVersion:  ver,
		Reason:         reason,
		IdempotencyKey: idemKey(r),
	})
	if err != nil {
		if domain.CodeOf(err) == domain.CodeForbidden {
			s.fail(w, r, err)
			return
		}
		if sum, fe, ok := c.refuse(err); ok {
			st := http.StatusUnprocessableEntity
			if domain.CodeOf(err) == domain.CodeConflict || domain.CodeOf(err) == domain.CodeInvalidState {
				st = http.StatusConflict
			}
			s.rulesRender(w, r, c, st, &page{V: v, Summary: sum, Errors: fe})
			return
		}
		s.fail(w, r, err)
		return
	}
	s.setFlash(w, r, messages.Text("rules.objections.submitted_flash", strconv.Itoa(obj.PolicyVersion)))
	http.Redirect(w, r, c.base()+"/policy", http.StatusSeeOther)
}

func (s *server) policyObjectionWithdrawPost(w http.ResponseWriter, r *http.Request, c *rc) {
	if _, err := s.svc.WithdrawPolicyObjection(r.Context(), c.actor, c.netID(), r.PathValue("id")); err != nil {
		if domain.CodeOf(err) == domain.CodeForbidden || domain.CodeOf(err) == domain.CodeNotFound {
			s.fail(w, r, err)
			return
		}
		if sum, fe, ok := c.refuse(err); ok {
			st := http.StatusConflict
			s.rulesRender(w, r, c, st, &page{Summary: sum, Errors: fe})
			return
		}
		s.fail(w, r, err)
		return
	}
	s.setFlash(w, r, messages.Text("rules.objections.withdrawn_flash"))
	http.Redirect(w, r, c.base()+"/policy", http.StatusSeeOther)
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
	p.D = pv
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
