package web

import (
	"html/template"
	"net/http"
	"strings"

	"github.com/djshellshoxxx/circula/internal/domain"
	"github.com/djshellshoxxx/circula/internal/service"
	"github.com/djshellshoxxx/circula/internal/web/messages"
)

func init() {
	extraRoutes = append(extraRoutes, func(s *server) {
		s.mux.HandleFunc("GET /n/{slug}/governance/reviewers", s.netH(s.govReviewersPage))
		s.mux.HandleFunc("POST /n/{slug}/governance/reviewers/nominate", s.netH(s.govReviewerNominatePost))
		s.mux.HandleFunc("POST /n/{slug}/governance/reviewers/nominations/{id}/respond", s.netH(s.govReviewerRespondPost))
		s.mux.HandleFunc("POST /n/{slug}/governance/reviewers/nominations/{id}/object", s.netH(s.govReviewerObjectPost))
		s.mux.HandleFunc("POST /n/{slug}/governance/reviewers/nominations/{id}/confirm", s.adminH(s.govReviewerConfirmPost))
		s.mux.HandleFunc("POST /n/{slug}/governance/reviewers/recuse", s.netH(s.govReviewerRecusePost))
	})
}

func nominationStatusLabel(st domain.ReviewerNominationStatus) string {
	switch st {
	case domain.NominationPending, domain.NominationObjectionPeriod, domain.NominationObjected,
		domain.NominationConfirmed, domain.NominationDeclined:
		return messages.Text("gov_reviewers.status." + string(st))
	default:
		return string(st)
	}
}

func recusalTargetTypeLabel(t domain.RecusalTargetType) string {
	switch t {
	case domain.RecusalTargetDispute:
		return messages.Text("gov_reviewers.recusal_type_dispute")
	case domain.RecusalTargetChallenge:
		return messages.Text("gov_reviewers.recusal_type_challenge")
	case domain.RecusalTargetProposal:
		return messages.Text("gov_reviewers.recusal_type_proposal")
	default:
		return string(t)
	}
}

func recusalTargetTypeOptions() []option {
	return []option{
		{"", messages.Text("gov_reviewers.recusal_type_choose")},
		{string(domain.RecusalTargetDispute), messages.Text("gov_reviewers.recusal_type_dispute")},
		{string(domain.RecusalTargetChallenge), messages.Text("gov_reviewers.recusal_type_challenge")},
		{string(domain.RecusalTargetProposal), messages.Text("gov_reviewers.recusal_type_proposal")},
	}
}

type nominationObjectionVM struct {
	AuthorLabel string
	Reason      string
	Created     template.HTML
}

type nominationRow struct {
	ID                  string
	NomineeName         string
	NominatorLabel      string
	Rationale           string
	StatusLabel         string
	Created             template.HTML
	ObjectionEnds       template.HTML
	ObjectionCountText  string
	Objections          []nominationObjectionVM
	CanRespond          bool
	CanObject           bool
	ShowObjIneligible   bool
	CanConfirm          bool
	ShowConfirmWaiting  bool
	ShowConfirmBGNote   bool
	ShowConfirmTempNote bool
	ShowConfirmSelfNote bool
	FailedObj           bool
}

type recusalRow struct {
	WhoLabel   string
	TargetType string
	TargetID   string
	Reason     string
	Created    template.HTML
}

type govReviewersPageData struct {
	CanNominate    bool
	NomineeOptions []option
	Nominations    []nominationRow
	Next           string
	IsDecider      bool
	RecusalTypes   []option
	Recusals       []recusalRow
}

func (c *rc) nomineeMemberOptions() []option {
	opts := []option{{"", messages.Text("gov_reviewers.nominee_choose")}}
	if !c.isActive() {
		return opts
	}
	if c.isAdmin() {
		after := ""
		for {
			pg, err := c.s.svc.AdminMemberPage(c.ctx, c.actor, c.netID(), []domain.MemberStatus{domain.MemberActive},
				service.MemberPageQuery{AfterID: after, Limit: 500})
			if err != nil {
				return opts
			}
			for _, m := range pg.Members {
				if m.ID != c.Me.ID && !m.HasRole(domain.RoleReviewer) {
					opts = append(opts, option{m.ID, m.DisplayName})
				}
			}
			if !pg.HasNext || len(pg.Members) == 0 {
				return opts
			}
			after = pg.Members[len(pg.Members)-1].ID
		}
	}
	after := ""
	for {
		pg, err := c.s.svc.ListDirectoryPage(c.ctx, c.actor, c.netID(), service.MemberPageQuery{AfterID: after, Limit: 500})
		if err != nil {
			return opts
		}
		for _, e := range pg.Entries {
			if e.MemberID != c.Me.ID {
				opts = append(opts, option{e.MemberID, e.DisplayName})
			}
		}
		if !pg.HasNext || len(pg.Entries) == 0 {
			return opts
		}
		after = pg.Entries[len(pg.Entries)-1].MemberID
	}
}

func (s *server) govReviewersPage(w http.ResponseWriter, r *http.Request, c *rc) {
	s.govReviewersRender(w, r, c, http.StatusOK, &page{}, "")
}

func (s *server) govReviewersRender(w http.ResponseWriter, r *http.Request, c *rc, status int, p *page, failedObjNomID string) {
	after := strings.TrimSpace(r.URL.Query().Get("after"))
	views, err := s.svc.ListReviewerNominations(r.Context(), c.actor, c.netID(), service.Page{AfterID: after, Limit: 50})
	if err != nil {
		s.fail(w, r, err)
		return
	}
	names := c.memberNames()
	now := s.opts.Clock.Now()
	rows := make([]nominationRow, 0, len(views))
	for _, v := range views {
		nom := v.Nomination
		isNominee := nom.NomineeMemberID == c.Me.ID
		isNominator := nom.NominatorMemberID != "" && nom.NominatorMemberID == c.Me.ID
		nominatorLbl := messages.Text("gov_reviewers.nominator_hidden")
		if isNominator {
			nominatorLbl = messages.Text("gov_reviewers.nominator_you")
		} else if c.isAdmin() && nom.NominatorMemberID != "" {
			nominatorLbl = messages.Text("gov_reviewers.nominator_name", names.of(nom.NominatorMemberID))
		}
		objs := make([]nominationObjectionVM, 0, len(v.Objections))
		for _, o := range v.Objections {
			by := messages.Text("gov_proposals.obj_by_hidden")
			if o.Mine {
				by = messages.Text("gov_proposals.obj_by_you")
			} else if c.isAdmin() && o.MemberID != "" {
				by = messages.Text("gov_proposals.obj_by_name", names.of(o.MemberID))
			}
			objs = append(objs, nominationObjectionVM{
				AuthorLabel: by,
				Reason:      o.Reason,
				Created:     c.when(o.CreatedAt),
			})
		}
		objOpen := (nom.Status == domain.NominationObjectionPeriod || nom.Status == domain.NominationObjected) &&
			nom.ObjectionEndsAt != nil && now.Before(*nom.ObjectionEndsAt)
		objEndedUnobjected := nom.Status == domain.NominationObjectionPeriod && v.ObjectionCount == 0 &&
			nom.ObjectionEndsAt != nil && !now.Before(*nom.ObjectionEndsAt)

		row := nominationRow{
			ID:                  nom.ID,
			NomineeName:         names.of(nom.NomineeMemberID),
			NominatorLabel:      nominatorLbl,
			Rationale:           nom.Rationale,
			StatusLabel:         nominationStatusLabel(nom.Status),
			Created:             c.when(nom.CreatedAt),
			ObjectionCountText:  messages.Text("gov_reviewers.objection_count_plain", v.ObjectionCount),
			Objections:          objs,
			CanRespond:          c.isActive() && isNominee && nom.Status == domain.NominationPending,
			CanObject:           c.isActive() && !isNominee && !isNominator && objOpen,
			ShowObjIneligible:   c.isActive() && (isNominee || isNominator) && objOpen,
			CanConfirm:          c.isLastingFullAdmin() && !isNominee && objEndedUnobjected,
			ShowConfirmWaiting:  c.isAdmin() && !isNominee && nom.Status == domain.NominationObjectionPeriod && v.ObjectionCount == 0 && objOpen,
			ShowConfirmBGNote:   c.isAdmin() && c.isBGAdmin() && !isNominee && objEndedUnobjected,
			ShowConfirmTempNote: c.isAdmin() && !c.isBGAdmin() && c.isTempAdmin() && !isNominee && objEndedUnobjected,
			ShowConfirmSelfNote: c.isAdmin() && isNominee && objEndedUnobjected,
			FailedObj:           failedObjNomID != "" && nom.ID == failedObjNomID,
		}
		if nom.ObjectionEndsAt != nil {
			row.ObjectionEnds = c.when(*nom.ObjectionEndsAt)
		}
		rows = append(rows, row)
	}
	next := ""
	if len(views) == 50 {
		next = views[49].Nomination.ID
	}

	isDecider := c.isReviewer() || c.isAdmin()
	var recRows []recusalRow
	if isDecider {
		recs, err := s.svc.ListReviewerRecusals(r.Context(), c.actor, c.netID(), "", "")
		if err != nil {
			s.fail(w, r, err)
			return
		}
		for _, rec := range recs {
			who := messages.Text("gov_proposals.review_by_you")
			if rec.MemberID != c.Me.ID {
				who = names.of(rec.MemberID)
			}
			why := rec.Reason
			if why == "" {
				why = messages.Text("gov_reviewers.recusal_no_reason")
			}
			recRows = append(recRows, recusalRow{
				WhoLabel:   who,
				TargetType: recusalTargetTypeLabel(rec.TargetType),
				TargetID:   rec.TargetID,
				Reason:     why,
				Created:    c.when(rec.CreatedAt),
			})
		}
	}

	p.Title = messages.Text("gov_reviewers.title")
	p.D = &govReviewersPageData{
		CanNominate:    c.isActive(),
		NomineeOptions: c.nomineeMemberOptions(),
		Nominations:    rows,
		Next:           next,
		IsDecider:      isDecider,
		RecusalTypes:   recusalTargetTypeOptions(),
		Recusals:       recRows,
	}
	s.render(w, r, c, "governance_reviewers", status, p)
}

func (s *server) govReviewerNominatePost(w http.ResponseWriter, r *http.Request, c *rc) {
	v := formValues(r)
	nomineeID := strings.TrimSpace(v["nominee_id"])
	rationale := strings.TrimSpace(v["rationale"])
	var fe []fieldErr
	if nomineeID == "" {
		fe = append(fe, fieldErr{"nominee_id", messages.Text("gov_reviewers.nominee_required")})
	}
	if rationale == "" {
		fe = append(fe, fieldErr{"rationale", messages.Text("gov_reviewers.rationale_required")})
	}
	if len(fe) > 0 {
		s.govReviewersRender(w, r, c, http.StatusUnprocessableEntity, &page{
			V:       v,
			Summary: messages.Text("gov_reviewers.nominate_invalid"),
			Errors:  fe,
		}, "")
		return
	}
	if _, err := s.svc.NominateReviewer(r.Context(), c.actor, c.netID(), nomineeID, rationale); err != nil {
		if domain.CodeOf(err) == domain.CodeForbidden {
			s.fail(w, r, err)
			return
		}
		if sum, fields, ok := c.refuse(err); ok {
			st := http.StatusUnprocessableEntity
			if domain.CodeOf(err) == domain.CodeConflict || domain.CodeOf(err) == domain.CodeInvalidState {
				st = http.StatusConflict
			}
			s.govReviewersRender(w, r, c, st, &page{V: v, Summary: sum, Errors: fields}, "")
			return
		}
		s.fail(w, r, err)
		return
	}
	s.setFlash(w, r, messages.Text("gov_reviewers.nominated_flash"))
	http.Redirect(w, r, c.base()+"/governance/reviewers", http.StatusSeeOther)
}

func (s *server) govReviewerRespondPost(w http.ResponseWriter, r *http.Request, c *rc) {
	id := r.PathValue("id")
	accept := strings.TrimSpace(r.PostFormValue("decision")) == "accept"
	if strings.TrimSpace(r.PostFormValue("decision")) != "accept" && strings.TrimSpace(r.PostFormValue("decision")) != "decline" {
		s.fail(w, r, domain.Invalid("decision", "must be accept or decline"))
		return
	}
	if _, err := s.svc.RespondReviewerNomination(r.Context(), c.actor, c.netID(), id, accept); err != nil {
		if domain.CodeOf(err) == domain.CodeNotFound || domain.CodeOf(err) == domain.CodeForbidden {
			s.fail(w, r, err)
			return
		}
		if sum, fe, ok := c.refuse(err); ok {
			s.govReviewersRender(w, r, c, http.StatusConflict, &page{Summary: sum, Errors: fe}, "")
			return
		}
		s.fail(w, r, err)
		return
	}
	if accept {
		s.setFlash(w, r, messages.Text("gov_reviewers.accepted_flash"))
	} else {
		s.setFlash(w, r, messages.Text("gov_reviewers.declined_flash"))
	}
	http.Redirect(w, r, c.base()+"/governance/reviewers", http.StatusSeeOther)
}

func (s *server) govReviewerObjectPost(w http.ResponseWriter, r *http.Request, c *rc) {
	id := r.PathValue("id")
	v := formValues(r)
	reason := strings.TrimSpace(v["reason"])
	if reason == "" {
		fieldKey := "nom-reason-" + id
		s.govReviewersRender(w, r, c, http.StatusUnprocessableEntity, &page{
			V:       v,
			Summary: messages.Text("gov_proposals.obj_invalid"),
			Errors:  []fieldErr{{fieldKey, messages.Text("gov_proposals.obj_reason_required")}},
		}, id)
		return
	}
	if _, err := s.svc.ObjectReviewerNomination(r.Context(), c.actor, c.netID(), id, reason); err != nil {
		if domain.CodeOf(err) == domain.CodeNotFound || domain.CodeOf(err) == domain.CodeForbidden {
			s.fail(w, r, err)
			return
		}
		if sum, fe, ok := c.refuse(err); ok {
			for i := range fe {
				if fe[i].Field == "reason" {
					fe[i].Field = "nom-reason-" + id
				}
			}
			st := http.StatusUnprocessableEntity
			if domain.CodeOf(err) == domain.CodeConflict || domain.CodeOf(err) == domain.CodeInvalidState {
				st = http.StatusConflict
			}
			s.govReviewersRender(w, r, c, st, &page{V: v, Summary: sum, Errors: fe}, id)
			return
		}
		s.fail(w, r, err)
		return
	}
	s.setFlash(w, r, messages.Text("gov_reviewers.obj_flash"))
	http.Redirect(w, r, c.base()+"/governance/reviewers", http.StatusSeeOther)
}

func (s *server) govReviewerConfirmPost(w http.ResponseWriter, r *http.Request, c *rc) {
	id := r.PathValue("id")
	if _, err := s.svc.ConfirmReviewerNomination(r.Context(), c.actor, c.netID(), id); err != nil {
		if domain.CodeOf(err) == domain.CodeNotFound || domain.CodeOf(err) == domain.CodeForbidden {
			s.fail(w, r, err)
			return
		}
		if sum, fe, ok := c.refuse(err); ok {
			s.govReviewersRender(w, r, c, http.StatusConflict, &page{Summary: sum, Errors: fe}, "")
			return
		}
		s.fail(w, r, err)
		return
	}
	s.setFlash(w, r, messages.Text("gov_reviewers.confirmed_flash"))
	http.Redirect(w, r, c.base()+"/governance/reviewers", http.StatusSeeOther)
}

func (s *server) govReviewerRecusePost(w http.ResponseWriter, r *http.Request, c *rc) {
	if !c.isReviewer() && !c.isAdmin() {
		s.fail(w, r, domain.ErrForbidden)
		return
	}
	v := formValues(r)
	tType := domain.RecusalTargetType(strings.TrimSpace(v["target_type"]))
	tID := strings.TrimSpace(v["target_id"])
	reason := strings.TrimSpace(v["reason"])
	var fe []fieldErr
	if !tType.Valid() {
		fe = append(fe, fieldErr{"target_type", messages.Text("gov_reviewers.recusal_type_required")})
	}
	if tID == "" {
		fe = append(fe, fieldErr{"target_id", messages.Text("gov_reviewers.recusal_target_id_required")})
	}
	if len(fe) > 0 {
		s.govReviewersRender(w, r, c, http.StatusUnprocessableEntity, &page{
			V:       v,
			Summary: messages.Text("gov_reviewers.recusal_invalid"),
			Errors:  fe,
		}, "")
		return
	}
	if _, err := s.svc.RecordReviewerRecusal(r.Context(), c.actor, c.netID(), tType, tID, reason); err != nil {
		if domain.CodeOf(err) == domain.CodeForbidden {
			s.fail(w, r, err)
			return
		}
		if domain.CodeOf(err) == domain.CodeNotFound {
			s.govReviewersRender(w, r, c, http.StatusUnprocessableEntity, &page{
				V:       v,
				Summary: messages.Text("gov_reviewers.recusal_invalid"),
				Errors:  []fieldErr{{"target_id", messages.Text("gov_reviewers.recusal_target_id_required")}},
			}, "")
			return
		}
		if sum, fields, ok := c.refuse(err); ok {
			st := http.StatusUnprocessableEntity
			if domain.CodeOf(err) == domain.CodeConflict || domain.CodeOf(err) == domain.CodeInvalidState {
				st = http.StatusConflict
			}
			s.govReviewersRender(w, r, c, st, &page{V: v, Summary: sum, Errors: fields}, "")
			return
		}
		s.fail(w, r, err)
		return
	}
	s.setFlash(w, r, messages.Text("gov_reviewers.recused_flash"))
	http.Redirect(w, r, c.base()+"/governance/reviewers", http.StatusSeeOther)
}
