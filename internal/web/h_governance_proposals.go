package web

import (
	"html/template"
	"net/http"
	"net/url"
	"strings"

	"github.com/djshellshoxxx/circula/internal/domain"
	"github.com/djshellshoxxx/circula/internal/service"
	"github.com/djshellshoxxx/circula/internal/web/messages"
)

func init() {
	extraRoutes = append(extraRoutes, func(s *server) {
		s.mux.HandleFunc("GET /n/{slug}/governance/proposals", s.netH(s.govProposalsPage))
		s.mux.HandleFunc("POST /n/{slug}/governance/proposals", s.netH(s.govProposalsPost))
		s.mux.HandleFunc("GET /n/{slug}/governance/proposals/{id}", s.netH(s.govProposalDetailPage))
		s.mux.HandleFunc("POST /n/{slug}/governance/proposals/{id}/review", s.netH(s.govProposalReviewPost))
		s.mux.HandleFunc("POST /n/{slug}/governance/proposals/{id}/open-objection", s.netH(s.govProposalOpenObjectionPost))
		s.mux.HandleFunc("POST /n/{slug}/governance/proposals/{id}/object", s.netH(s.govProposalObjectPost))
		s.mux.HandleFunc("POST /n/{slug}/governance/proposals/{id}/finalize", s.adminH(s.govProposalFinalizePost))
		s.mux.HandleFunc("POST /n/{slug}/governance/proposals/{id}/withdraw", s.netH(s.govProposalWithdrawPost))
	})
}

func proposalStatusLabel(st domain.GovernanceProposalStatus) string {
	switch st {
	case domain.ProposalSubmitted, domain.ProposalUnderReview, domain.ProposalObjectionPeriod,
		domain.ProposalApprovedForAdoption, domain.ProposalAdopted, domain.ProposalDeclined,
		domain.ProposalWithdrawn, domain.ProposalExpired:
		return messages.Text("gov_proposals.status." + string(st))
	default:
		return string(st)
	}
}

func proposalCategoryLabel(cat domain.GovernanceProposalCategory) string {
	switch cat {
	case domain.ProposalPolicyChange, domain.ProposalCommunityRule,
		domain.ProposalReviewerNomination, domain.ProposalOperationalChange:
		return messages.Text("gov_proposals.category." + string(cat))
	default:
		return string(cat)
	}
}

func proposalRecLabel(rec domain.ProposalRecommendation) string {
	switch rec {
	case domain.RecommendSupport, domain.RecommendConcern, domain.RecommendObject:
		return messages.Text("gov_proposals.rec." + string(rec))
	default:
		return string(rec)
	}
}

func proposalCategoryOptions() []option {
	return []option{
		{"", messages.Text("gov_proposals.category.choose")},
		{string(domain.ProposalPolicyChange), messages.Text("gov_proposals.category.policy_change")},
		{string(domain.ProposalCommunityRule), messages.Text("gov_proposals.category.community_rule")},
		{string(domain.ProposalReviewerNomination), messages.Text("gov_proposals.category.reviewer_nomination")},
		{string(domain.ProposalOperationalChange), messages.Text("gov_proposals.category.operational_change")},
	}
}

func proposalRecOptions() []option {
	return []option{
		{"", messages.Text("gov_proposals.rec.choose")},
		{string(domain.RecommendSupport), messages.Text("gov_proposals.rec.support")},
		{string(domain.RecommendConcern), messages.Text("gov_proposals.rec.concern")},
		{string(domain.RecommendObject), messages.Text("gov_proposals.rec.object")},
	}
}

func proposalDecisionOptions() []option {
	return []option{
		{"", messages.Text("gov_proposals.finalize_choose")},
		{string(domain.ProposalApprovedForAdoption), messages.Text("gov_proposals.finalize_approve")},
		{string(domain.ProposalDeclined), messages.Text("gov_proposals.finalize_decline")},
	}
}

func proposalStatusFilters() []option {
	return []option{
		{"", messages.Text("gov_proposals.filter_all")},
		{string(domain.ProposalSubmitted), proposalStatusLabel(domain.ProposalSubmitted)},
		{string(domain.ProposalUnderReview), proposalStatusLabel(domain.ProposalUnderReview)},
		{string(domain.ProposalObjectionPeriod), proposalStatusLabel(domain.ProposalObjectionPeriod)},
		{string(domain.ProposalApprovedForAdoption), proposalStatusLabel(domain.ProposalApprovedForAdoption)},
		{string(domain.ProposalAdopted), proposalStatusLabel(domain.ProposalAdopted)},
		{string(domain.ProposalDeclined), proposalStatusLabel(domain.ProposalDeclined)},
		{string(domain.ProposalWithdrawn), proposalStatusLabel(domain.ProposalWithdrawn)},
		{string(domain.ProposalExpired), proposalStatusLabel(domain.ProposalExpired)},
	}
}

type govProposalListRow struct {
	ID             string
	Title          string
	CategoryLabel  string
	StatusLabel    string
	AuthorLabel    string
	Counts         string
	Created        template.HTML
	ObjectionEnds  template.HTML
	AdoptedVersion int
}

type govProposalsPageData struct {
	StatusFilter string
	Filters      []option
	Categories   []option
	CanSubmit    bool
	Rows         []govProposalListRow
	Next         string
}

type govProposalReviewVM struct {
	Recommendation   string
	Rationale        string
	ConflictAttested bool
	AuthorLabel      string
	Created          template.HTML
}

type govProposalObjectionVM struct {
	AuthorLabel string
	Reason      string
	Created     template.HTML
}

type govProposalDetailData struct {
	ID                  string
	Title               string
	CategoryLabel       string
	StatusLabel         string
	AuthorLabel         string
	Body                string
	Rationale           string
	DecisionRationale   string
	AdoptedVersion      int
	Created             template.HTML
	Expires             template.HTML
	ObjectionEnds       template.HTML
	Reviews             []govProposalReviewVM
	Objections          []govProposalObjectionVM
	RecOpts             []option
	DecisionOpts        []option
	IsAuthor            bool
	CanReview           bool
	ShowReviewBGNote    bool
	ShowReviewSelfNote  bool
	CanOpenObjection    bool
	CanObject           bool
	ShowObjSelfNote     bool
	CanFinalize         bool
	ShowFinalizeWaiting bool
	ShowFinalizeBGNote  bool
	CanWithdraw         bool
}

func (s *server) govProposalsPage(w http.ResponseWriter, r *http.Request, c *rc) {
	s.govProposalsRender(w, r, c, http.StatusOK, &page{})
}

func (s *server) govProposalsRender(w http.ResponseWriter, r *http.Request, c *rc, status int, p *page) {
	rawStatus := strings.TrimSpace(r.URL.Query().Get("status"))
	var filter domain.GovernanceProposalStatus
	switch domain.GovernanceProposalStatus(rawStatus) {
	case domain.ProposalSubmitted, domain.ProposalUnderReview, domain.ProposalObjectionPeriod,
		domain.ProposalApprovedForAdoption, domain.ProposalAdopted, domain.ProposalDeclined,
		domain.ProposalWithdrawn, domain.ProposalExpired:
		filter = domain.GovernanceProposalStatus(rawStatus)
	default:
		rawStatus = ""
	}
	after := strings.TrimSpace(r.URL.Query().Get("after"))
	views, err := s.svc.ListGovernanceProposals(r.Context(), c.actor, c.netID(), filter, service.Page{AfterID: after, Limit: 50})
	if err != nil {
		s.fail(w, r, err)
		return
	}
	names := c.memberNames()
	rows := make([]govProposalListRow, 0, len(views))
	for _, v := range views {
		author := messages.Text("gov_proposals.author_hidden")
		if v.Mine {
			author = messages.Text("gov_proposals.author_you")
		} else if c.isAdmin() && v.Proposal.AuthorMemberID != "" {
			author = messages.Text("gov_proposals.author_member", names.of(v.Proposal.AuthorMemberID))
		}
		row := govProposalListRow{
			ID:            v.Proposal.ID,
			Title:         v.Proposal.Title,
			CategoryLabel: proposalCategoryLabel(v.Proposal.Category),
			StatusLabel:   proposalStatusLabel(v.Proposal.Status),
			AuthorLabel:   author,
			Counts:        messages.Text("gov_proposals.counts_plain", v.ReviewCount, v.ObjectionCount),
			Created:       c.when(v.Proposal.CreatedAt),
		}
		if v.Proposal.ObjectionEndsAt != nil {
			row.ObjectionEnds = c.when(*v.Proposal.ObjectionEndsAt)
		}
		if v.Proposal.AdoptedPolicyVersion != nil {
			row.AdoptedVersion = *v.Proposal.AdoptedPolicyVersion
		}
		rows = append(rows, row)
	}
	next := ""
	if len(views) == 50 {
		next = views[49].Proposal.ID
	}
	p.Title = messages.Text("gov_proposals.title")
	p.D = &govProposalsPageData{
		StatusFilter: rawStatus,
		Filters:      proposalStatusFilters(),
		Categories:   proposalCategoryOptions(),
		CanSubmit:    c.isActive(),
		Rows:         rows,
		Next:         next,
	}
	s.render(w, r, c, "governance_proposals", status, p)
}

func (s *server) govProposalsPost(w http.ResponseWriter, r *http.Request, c *rc) {
	v := formValues(r)
	cat := domain.GovernanceProposalCategory(strings.TrimSpace(v["category"]))
	title := strings.TrimSpace(v["title"])
	body := strings.TrimSpace(v["body"])
	rationale := strings.TrimSpace(v["rationale"])

	var fe []fieldErr
	if !cat.Valid() {
		fe = append(fe, fieldErr{"category", messages.Text("gov_proposals.category_required")})
	}
	if title == "" {
		fe = append(fe, fieldErr{"title", messages.Text("gov_proposals.title_required")})
	}
	if body == "" {
		fe = append(fe, fieldErr{"body", messages.Text("gov_proposals.body_required")})
	}
	if rationale == "" {
		fe = append(fe, fieldErr{"rationale", messages.Text("gov_proposals.rationale_required")})
	}
	if len(fe) > 0 {
		s.govProposalsRender(w, r, c, http.StatusUnprocessableEntity, &page{
			V:       v,
			Summary: messages.Text("gov_proposals.invalid"),
			Errors:  fe,
		})
		return
	}
	prop, err := s.svc.CreateGovernanceProposal(r.Context(), c.actor, c.netID(), service.GovernanceProposalInput{
		Category:       cat,
		Title:          title,
		Body:           body,
		Rationale:      rationale,
		IdempotencyKey: idemKey(r),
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
			s.govProposalsRender(w, r, c, st, &page{V: v, Summary: sum, Errors: fields})
			return
		}
		s.fail(w, r, err)
		return
	}
	s.setFlash(w, r, messages.Text("gov_proposals.submitted_flash"))
	http.Redirect(w, r, c.base()+"/governance/proposals/"+prop.ID, http.StatusSeeOther)
}

func (s *server) govProposalDetailPage(w http.ResponseWriter, r *http.Request, c *rc) {
	s.govProposalDetailRender(w, r, c, r.PathValue("id"), http.StatusOK, &page{})
}

func (s *server) govProposalDetailRender(w http.ResponseWriter, r *http.Request, c *rc, id string, status int, p *page) {
	view, err := s.svc.GetGovernanceProposal(r.Context(), c.actor, c.netID(), id)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	names := c.memberNames()
	now := s.opts.Clock.Now()
	prop := view.Proposal

	author := messages.Text("gov_proposals.author_hidden")
	if view.Mine {
		author = messages.Text("gov_proposals.author_you")
	} else if c.isAdmin() && prop.AuthorMemberID != "" {
		author = messages.Text("gov_proposals.author_member", names.of(prop.AuthorMemberID))
	}

	revs := make([]govProposalReviewVM, 0, len(view.Reviews))
	for _, rv := range view.Reviews {
		by := messages.Text("gov_proposals.review_by_hidden")
		if rv.Mine {
			by = messages.Text("gov_proposals.review_by_you")
		} else if c.isAdmin() && rv.ReviewerMemberID != "" {
			by = messages.Text("gov_proposals.review_by_name", names.of(rv.ReviewerMemberID))
		}
		revs = append(revs, govProposalReviewVM{
			Recommendation:   proposalRecLabel(rv.Recommendation),
			Rationale:        rv.Rationale,
			ConflictAttested: rv.ConflictAttested,
			AuthorLabel:      by,
			Created:          c.when(rv.CreatedAt),
		})
	}

	objs := make([]govProposalObjectionVM, 0, len(view.Objections))
	for _, ov := range view.Objections {
		by := messages.Text("gov_proposals.obj_by_hidden")
		if ov.Mine {
			by = messages.Text("gov_proposals.obj_by_you")
		} else if c.isAdmin() && ov.MemberID != "" {
			by = messages.Text("gov_proposals.obj_by_name", names.of(ov.MemberID))
		}
		objs = append(objs, govProposalObjectionVM{
			AuthorLabel: by,
			Reason:      ov.Reason,
			Created:     c.when(ov.CreatedAt),
		})
	}

	isDecider := c.isReviewer() || c.isAdmin()
	lastingDecider := isDecider && (!c.isBGAdmin() || c.Me.HasRole(domain.RoleReviewer))
	openForReview := (prop.Status == domain.ProposalSubmitted || prop.Status == domain.ProposalUnderReview) && now.Before(prop.DueAt())
	objOpen := prop.Status == domain.ProposalObjectionPeriod && prop.ObjectionEndsAt != nil && now.Before(*prop.ObjectionEndsAt)
	objEnded := prop.Status == domain.ProposalObjectionPeriod && prop.ObjectionEndsAt != nil && !now.Before(*prop.ObjectionEndsAt)

	d := &govProposalDetailData{
		ID:                  prop.ID,
		Title:               prop.Title,
		CategoryLabel:       proposalCategoryLabel(prop.Category),
		StatusLabel:         proposalStatusLabel(prop.Status),
		AuthorLabel:         author,
		Body:                prop.Body,
		Rationale:           prop.Rationale,
		DecisionRationale:   prop.DecisionRationale,
		Created:             c.when(prop.CreatedAt),
		Expires:             c.when(prop.DueAt()),
		Reviews:             revs,
		Objections:          objs,
		RecOpts:             proposalRecOptions(),
		DecisionOpts:        proposalDecisionOptions(),
		IsAuthor:            view.Mine,
		CanReview:           lastingDecider && !view.Mine && openForReview,
		ShowReviewBGNote:    isDecider && !lastingDecider && !view.Mine && openForReview,
		ShowReviewSelfNote:  isDecider && view.Mine && openForReview,
		CanOpenObjection:    lastingDecider && !view.Mine && prop.Status == domain.ProposalUnderReview && view.ReviewCount > 0 && now.Before(prop.DueAt()),
		CanObject:           c.isActive() && !view.Mine && objOpen,
		ShowObjSelfNote:     c.isActive() && view.Mine && objOpen,
		CanFinalize:         c.isLastingAdmin() && !view.Mine && objEnded,
		ShowFinalizeWaiting: c.isAdmin() && !view.Mine && objOpen,
		ShowFinalizeBGNote:  c.isAdmin() && c.isBGAdmin() && !view.Mine && objEnded,
		CanWithdraw:         c.isActive() && view.Mine && prop.Open(),
	}
	if prop.ObjectionEndsAt != nil {
		d.ObjectionEnds = c.when(*prop.ObjectionEndsAt)
	}
	if prop.AdoptedPolicyVersion != nil {
		d.AdoptedVersion = *prop.AdoptedPolicyVersion
	}

	p.Title = messages.Text("gov_proposals.detail_title")
	p.D = d
	s.render(w, r, c, "governance_proposal_detail", status, p)
}

func (s *server) govProposalReviewPost(w http.ResponseWriter, r *http.Request, c *rc) {
	if !c.isReviewer() && !c.isAdmin() {
		s.fail(w, r, domain.ErrForbidden)
		return
	}
	id := r.PathValue("id")
	v := formValues(r)
	rec := domain.ProposalRecommendation(strings.TrimSpace(v["recommendation"]))
	rationale := strings.TrimSpace(v["rationale"])
	attested := v["conflict_attested"] == "1"

	var fe []fieldErr
	if !rec.Valid() {
		fe = append(fe, fieldErr{"recommendation", messages.Text("gov_proposals.review_rec_required")})
	}
	if rationale == "" {
		fe = append(fe, fieldErr{"rationale", messages.Text("gov_proposals.rationale_required")})
	}
	if !attested {
		fe = append(fe, fieldErr{"conflict_attested", messages.Text("gov_proposals.review_conflict_required")})
	}
	if len(fe) > 0 {
		s.govProposalDetailRender(w, r, c, id, http.StatusUnprocessableEntity, &page{
			V:       v,
			Summary: messages.Text("gov_proposals.review_invalid"),
			Errors:  fe,
		})
		return
	}
	rev, err := s.svc.ReviewGovernanceProposal(r.Context(), c.actor, c.netID(), id, service.GovernanceProposalReviewInput{
		Recommendation:   rec,
		Rationale:        rationale,
		ConflictAttested: attested,
	})
	if err != nil {
		if domain.CodeOf(err) == domain.CodeNotFound {
			s.fail(w, r, err)
			return
		}
		if domain.CodeOf(err) == domain.CodeForbidden {
			s.govProposalDetailRender(w, r, c, id, http.StatusForbidden, &page{
				V:       v,
				Summary: messages.Text("gov_proposals.action_refused"),
			})
			return
		}
		if sum, fields, ok := c.refuse(err); ok {
			st := http.StatusUnprocessableEntity
			if domain.CodeOf(err) == domain.CodeConflict || domain.CodeOf(err) == domain.CodeInvalidState {
				st = http.StatusConflict
			}
			s.govProposalDetailRender(w, r, c, id, st, &page{V: v, Summary: sum, Errors: fields})
			return
		}
		s.fail(w, r, err)
		return
	}
	s.setFlash(w, r, messages.Text("gov_proposals.reviewed_flash"))
	http.Redirect(w, r, c.base()+"/governance/proposals/"+url.PathEscape(rev.ProposalID), http.StatusSeeOther)
}

func (s *server) govProposalOpenObjectionPost(w http.ResponseWriter, r *http.Request, c *rc) {
	if !c.isReviewer() && !c.isAdmin() {
		s.fail(w, r, domain.ErrForbidden)
		return
	}
	id := r.PathValue("id")
	prop, err := s.svc.OpenProposalObjectionPeriod(r.Context(), c.actor, c.netID(), id)
	if err != nil {
		if domain.CodeOf(err) == domain.CodeNotFound {
			s.fail(w, r, err)
			return
		}
		if domain.CodeOf(err) == domain.CodeForbidden {
			s.govProposalDetailRender(w, r, c, id, http.StatusForbidden, &page{Summary: messages.Text("gov_proposals.action_refused")})
			return
		}
		if sum, fe, ok := c.refuse(err); ok {
			s.govProposalDetailRender(w, r, c, id, http.StatusConflict, &page{Summary: sum, Errors: fe})
			return
		}
		s.fail(w, r, err)
		return
	}
	s.setFlash(w, r, messages.Text("gov_proposals.open_obj_flash"))
	http.Redirect(w, r, c.base()+"/governance/proposals/"+url.PathEscape(prop.ID), http.StatusSeeOther)
}

func (s *server) govProposalObjectPost(w http.ResponseWriter, r *http.Request, c *rc) {
	id := r.PathValue("id")
	v := formValues(r)
	reason := strings.TrimSpace(v["reason"])
	if reason == "" {
		s.govProposalDetailRender(w, r, c, id, http.StatusUnprocessableEntity, &page{
			V:       v,
			Summary: messages.Text("gov_proposals.obj_invalid"),
			Errors:  []fieldErr{{"reason", messages.Text("gov_proposals.obj_reason_required")}},
		})
		return
	}
	obj, err := s.svc.ObjectGovernanceProposal(r.Context(), c.actor, c.netID(), id, reason)
	if err != nil {
		if domain.CodeOf(err) == domain.CodeNotFound || domain.CodeOf(err) == domain.CodeForbidden {
			s.fail(w, r, err)
			return
		}
		if sum, fe, ok := c.refuse(err); ok {
			st := http.StatusUnprocessableEntity
			if domain.CodeOf(err) == domain.CodeConflict || domain.CodeOf(err) == domain.CodeInvalidState {
				st = http.StatusConflict
			}
			s.govProposalDetailRender(w, r, c, id, st, &page{V: v, Summary: sum, Errors: fe})
			return
		}
		s.fail(w, r, err)
		return
	}
	s.setFlash(w, r, messages.Text("gov_proposals.obj_flash"))
	http.Redirect(w, r, c.base()+"/governance/proposals/"+url.PathEscape(obj.ProposalID), http.StatusSeeOther)
}

func (s *server) govProposalFinalizePost(w http.ResponseWriter, r *http.Request, c *rc) {
	id := r.PathValue("id")
	v := formValues(r)
	decision := domain.GovernanceProposalStatus(strings.TrimSpace(v["decision"]))
	rationale := strings.TrimSpace(v["rationale"])

	var fe []fieldErr
	if decision != domain.ProposalApprovedForAdoption && decision != domain.ProposalDeclined {
		fe = append(fe, fieldErr{"decision", messages.Text("gov_proposals.finalize_decision_required")})
	}
	if rationale == "" {
		fe = append(fe, fieldErr{"rationale", messages.Text("gov_proposals.finalize_rationale_required")})
	}
	if len(fe) > 0 {
		s.govProposalDetailRender(w, r, c, id, http.StatusUnprocessableEntity, &page{
			V:       v,
			Summary: messages.Text("gov_proposals.finalize_invalid"),
			Errors:  fe,
		})
		return
	}
	prop, err := s.svc.FinalizeGovernanceProposal(r.Context(), c.actor, c.netID(), id, decision, rationale)
	if err != nil {
		if domain.CodeOf(err) == domain.CodeNotFound {
			s.fail(w, r, err)
			return
		}
		if domain.CodeOf(err) == domain.CodeForbidden {
			s.govProposalDetailRender(w, r, c, id, http.StatusForbidden, &page{V: v, Summary: messages.Text("gov_proposals.action_refused")})
			return
		}
		if sum, fields, ok := c.refuse(err); ok {
			st := http.StatusUnprocessableEntity
			if domain.CodeOf(err) == domain.CodeConflict || domain.CodeOf(err) == domain.CodeInvalidState {
				st = http.StatusConflict
			}
			s.govProposalDetailRender(w, r, c, id, st, &page{V: v, Summary: sum, Errors: fields})
			return
		}
		s.fail(w, r, err)
		return
	}
	s.setFlash(w, r, messages.Text("gov_proposals.finalized_flash"))
	http.Redirect(w, r, c.base()+"/governance/proposals/"+url.PathEscape(prop.ID), http.StatusSeeOther)
}

func (s *server) govProposalWithdrawPost(w http.ResponseWriter, r *http.Request, c *rc) {
	id := r.PathValue("id")
	prop, err := s.svc.WithdrawGovernanceProposal(r.Context(), c.actor, c.netID(), id)
	if err != nil {
		if domain.CodeOf(err) == domain.CodeNotFound || domain.CodeOf(err) == domain.CodeForbidden {
			s.fail(w, r, err)
			return
		}
		if sum, fe, ok := c.refuse(err); ok {
			s.govProposalDetailRender(w, r, c, id, http.StatusConflict, &page{Summary: sum, Errors: fe})
			return
		}
		s.fail(w, r, err)
		return
	}
	s.setFlash(w, r, messages.Text("gov_proposals.withdrawn_flash"))
	http.Redirect(w, r, c.base()+"/governance/proposals/"+url.PathEscape(prop.ID), http.StatusSeeOther)
}
