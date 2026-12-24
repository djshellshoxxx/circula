package web

import (
	"html/template"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/djshellshoxxx/circula/internal/domain"
	"github.com/djshellshoxxx/circula/internal/service"
	"github.com/djshellshoxxx/circula/internal/web/messages"
)

func init() {
	extraRoutes = append(extraRoutes, func(s *server) {
		s.mux.HandleFunc("GET /n/{slug}/admin/delegations", s.adminH(s.adminDelegationsPage))
		s.mux.HandleFunc("POST /n/{slug}/admin/delegations", s.adminH(s.adminDelegationsPost))
		s.mux.HandleFunc("POST /n/{slug}/admin/delegations/{id}/revoke", s.adminH(s.adminDelegationRevokePost))
		s.mux.HandleFunc("POST /n/{slug}/delegations/{id}/renounce", s.netH(s.delegationRenouncePost))
	})
}

func delegatedScopeLabel(sc domain.DelegatedScope) string {
	switch sc {
	case domain.ScopeMembershipReview, domain.ScopeDisputeModeration, domain.ScopeAuditObserver,
		domain.ScopeAnnouncements, domain.ScopePolicyProposer:
		return messages.Text("admin.delegations.scope." + string(sc))
	default:
		return string(sc)
	}
}

func delegatedScopeOptions() []option {
	return []option{
		{"", messages.Text("admin.delegations.scope.choose")},
		{string(domain.ScopeMembershipReview), messages.Text("admin.delegations.scope.membership_review")},
		{string(domain.ScopeDisputeModeration), messages.Text("admin.delegations.scope.dispute_moderation")},
		{string(domain.ScopeAuditObserver), messages.Text("admin.delegations.scope.audit_observer")},
		{string(domain.ScopeAnnouncements), messages.Text("admin.delegations.scope.announcements")},
		{string(domain.ScopePolicyProposer), messages.Text("admin.delegations.scope.policy_proposer")},
	}
}

type scopeDesc struct {
	Label, Desc string
}

type delegationRow struct {
	ID           string
	MemberName   string
	ScopeLabel   string
	StatusLabel  string
	Reason       string
	Expires      template.HTML
	Active       bool
	CanRevoke    bool
	FailedRevoke bool
}

type adminDelegationsData struct {
	CanManage   bool
	IsBGAdmin   bool
	IsTempAdmin bool
	Members     []option
	Scopes      []option
	ScopeDescs  []scopeDesc
	Rows        []delegationRow
	Next        string
}

func (s *server) adminDelegationsPage(w http.ResponseWriter, r *http.Request, c *rc) {
	s.adminDelegationsRender(w, r, c, http.StatusOK, &page{V: map[string]string{"duration_days": "7"}}, "")
}

func (s *server) adminDelegationsRender(w http.ResponseWriter, r *http.Request, c *rc, status int, p *page, failedRevokeID string) {
	after := strings.TrimSpace(r.URL.Query().Get("after"))
	list, err := s.svc.ListDelegations(r.Context(), c.actor, c.netID(), false, service.Page{AfterID: after, Limit: 50})
	if err != nil {
		s.fail(w, r, err)
		return
	}
	names := c.memberNames()
	now := s.opts.Clock.Now()
	canManage := c.isLastingFullAdmin()
	rows := make([]delegationRow, 0, len(list))
	for _, d := range list {
		active := d.LiveAt(now)
		st := messages.Text("admin.delegations.status_active")
		if d.RevokedAt != nil {
			st = messages.Text("admin.delegations.status_revoked")
		} else if !now.Before(d.ExpiresAt) {
			st = messages.Text("admin.delegations.status_expired")
		}
		rows = append(rows, delegationRow{
			ID:           d.ID,
			MemberName:   names.of(d.GranteeMemberID),
			ScopeLabel:   delegatedScopeLabel(d.Scope),
			StatusLabel:  st,
			Reason:       d.Reason,
			Expires:      c.when(d.ExpiresAt),
			Active:       active,
			CanRevoke:    canManage && active,
			FailedRevoke: failedRevokeID != "" && d.ID == failedRevokeID,
		})
	}
	next := ""
	if len(list) == 50 {
		next = list[49].ID
	}
	descs := []scopeDesc{
		{messages.Text("admin.delegations.scope.membership_review"), messages.Text("admin.delegations.scope.membership_review_desc")},
		{messages.Text("admin.delegations.scope.dispute_moderation"), messages.Text("admin.delegations.scope.dispute_moderation_desc")},
		{messages.Text("admin.delegations.scope.audit_observer"), messages.Text("admin.delegations.scope.audit_observer_desc")},
		{messages.Text("admin.delegations.scope.announcements"), messages.Text("admin.delegations.scope.announcements_desc")},
		{messages.Text("admin.delegations.scope.policy_proposer"), messages.Text("admin.delegations.scope.policy_proposer_desc")},
	}
	p.Title = messages.Text("admin.delegations.title")
	p.D = &adminDelegationsData{
		CanManage:   canManage,
		IsBGAdmin:   c.isBGAdmin(),
		IsTempAdmin: c.isTempAdmin(),
		Members:     c.activeMemberOptions(),
		Scopes:      delegatedScopeOptions(),
		ScopeDescs:  descs,
		Rows:        rows,
		Next:        next,
	}
	s.render(w, r, c, "admin_delegations", status, p)
}

func (s *server) adminDelegationsPost(w http.ResponseWriter, r *http.Request, c *rc) {
	if !c.isLastingFullAdmin() {
		s.fail(w, r, domain.ErrForbidden)
		return
	}
	v := formValues(r)
	granteeID := strings.TrimSpace(v["grantee_member_id"])
	scope := domain.DelegatedScope(strings.TrimSpace(v["scope"]))
	daysStr := strings.TrimSpace(v["duration_days"])
	reason := strings.TrimSpace(v["reason"])

	var fe []fieldErr
	if granteeID == "" {
		fe = append(fe, fieldErr{"grantee_member_id", messages.Text("admin.delegations.member_required")})
	}
	if !scope.Valid() {
		fe = append(fe, fieldErr{"scope", messages.Text("admin.delegations.scope_required")})
	}
	days, err := strconv.Atoi(daysStr)
	if err != nil || days < 1 || days > 30 {
		fe = append(fe, fieldErr{"duration_days", messages.Text("admin.delegations.duration_invalid")})
	}
	if reason == "" {
		fe = append(fe, fieldErr{"reason", messages.Text("admin.delegations.reason_required")})
	}
	if len(fe) > 0 {
		s.adminDelegationsRender(w, r, c, http.StatusUnprocessableEntity, &page{
			V:       v,
			Summary: messages.Text("admin.delegations.grant_invalid"),
			Errors:  fe,
		}, "")
		return
	}
	_, err = s.svc.GrantDelegation(r.Context(), c.actor, c.netID(), service.GrantDelegationInput{
		GranteeMemberID: granteeID,
		Scope:           scope,
		Reason:          reason,
		TTL:             time.Duration(days) * 24 * time.Hour,
	})
	if err != nil {
		if domain.CodeOf(err) == domain.CodeForbidden {
			s.fail(w, r, err)
			return
		}
		if sum, fields, ok := c.refuse(err); ok {
			st := http.StatusUnprocessableEntity
			if domain.CodeOf(err) == domain.CodeConflict || domain.CodeOf(err) == domain.CodeInvalidState {
				st = http.StatusConflict
			}
			s.adminDelegationsRender(w, r, c, st, &page{V: v, Summary: sum, Errors: fields}, "")
			return
		}
		s.fail(w, r, err)
		return
	}
	s.setFlash(w, r, messages.Text("admin.delegations.granted_flash"))
	http.Redirect(w, r, c.base()+"/admin/delegations", http.StatusSeeOther)
}

func (s *server) adminDelegationRevokePost(w http.ResponseWriter, r *http.Request, c *rc) {
	if !c.isLastingFullAdmin() {
		s.fail(w, r, domain.ErrForbidden)
		return
	}
	id := r.PathValue("id")
	v := formValues(r)
	reason := strings.TrimSpace(v["reason"])
	if reason == "" {
		fieldKey := "revoke-reason-" + id
		s.adminDelegationsRender(w, r, c, http.StatusUnprocessableEntity, &page{
			V:       v,
			Summary: messages.Text("admin.delegations.revoke_invalid"),
			Errors:  []fieldErr{{fieldKey, messages.Text("admin.delegations.reason_required")}},
		}, id)
		return
	}
	if _, err := s.svc.RevokeDelegation(r.Context(), c.actor, c.netID(), id, reason); err != nil {
		if domain.CodeOf(err) == domain.CodeForbidden || domain.CodeOf(err) == domain.CodeNotFound {
			s.fail(w, r, err)
			return
		}
		if sum, fe, ok := c.refuse(err); ok {
			s.adminDelegationsRender(w, r, c, http.StatusConflict, &page{V: v, Summary: sum, Errors: fe}, id)
			return
		}
		s.fail(w, r, err)
		return
	}
	s.setFlash(w, r, messages.Text("admin.delegations.revoked_flash"))
	http.Redirect(w, r, c.base()+"/admin/delegations", http.StatusSeeOther)
}

func (s *server) delegationRenouncePost(w http.ResponseWriter, r *http.Request, c *rc) {
	id := r.PathValue("id")
	reason := strings.TrimSpace(r.PostFormValue("reason"))
	if _, err := s.svc.RevokeDelegation(r.Context(), c.actor, c.netID(), id, reason); err != nil {
		s.fail(w, r, err)
		return
	}
	s.setFlash(w, r, messages.Text("delegations.renounced_flash"))
	http.Redirect(w, r, c.base()+"/governance", http.StatusSeeOther)
}
