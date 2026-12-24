package web

import (
	"context"
	"html/template"
	"net/http"
	"strings"

	"github.com/djshellshoxxx/circula/internal/domain"
	store "github.com/djshellshoxxx/circula/internal/repository"
	"github.com/djshellshoxxx/circula/internal/service"
	"github.com/djshellshoxxx/circula/internal/web/messages"
)

// GOV-016: member challenges to administrator decisions and the independent
// reviewer / administrator queue.
func init() {
	extraRoutes = append(extraRoutes, func(s *server) {
		s.mux.HandleFunc("GET /n/{slug}/challenges", s.netH(s.challengesPage))
		s.mux.HandleFunc("POST /n/{slug}/challenges", s.netH(s.challengesPost))
		s.mux.HandleFunc("GET /n/{slug}/challenges/{id}", s.netH(s.challengeDetail))
		s.mux.HandleFunc("GET /n/{slug}/admin/challenges", s.netH(s.adminChallengesPage))
		s.mux.HandleFunc("POST /n/{slug}/admin/challenges/{id}/decide", s.netH(s.adminChallengeDecide))
	})
}

const challengeQueuePageSize = 50

func challengeKindLabel(kind string) string {
	switch kind {
	case service.ChallengeRemoval, service.ChallengeCreditLimit, service.ChallengeListingRemoval:
		return messages.Text("challenges.kind." + kind)
	default:
		return kind
	}
}

func challengeStatusLabel(status string) string {
	switch status {
	case "requested", "decided":
		return messages.Text("challenges.status." + status)
	default:
		return status
	}
}

func challengeOutcomeLabel(outcome string) string {
	switch outcome {
	case service.ChallengeUpheld, service.ChallengeRejected:
		return messages.Text("challenges.outcome." + outcome)
	default:
		return outcome
	}
}

func challengeKindOptions() []option {
	return []option{
		{"", messages.Text("challenges.kind_choose")},
		{service.ChallengeRemoval, messages.Text("challenges.kind.removal")},
		{service.ChallengeCreditLimit, messages.Text("challenges.kind.credit_limit")},
		{service.ChallengeListingRemoval, messages.Text("challenges.kind.listing_removal")},
	}
}

type challengeRow struct {
	ID               string
	MemberName       string
	Kind             string
	SubjectID        string
	Status           string
	Decided          bool
	Outcome          string
	OutcomeCode      string
	Reason           string
	Rationale        string
	DeciderName      string
	Submitted        template.HTML
	DecidedAt        template.HTML
	Eligible         bool
	IneligibleReason string
	Failed           bool
}

type challengesPageData struct {
	Rows      []challengeRow
	Kinds     []option
	IsDecider bool
}

type challengeDetailData struct {
	ID          string
	Kind        string
	SubjectID   string
	Status      string
	Decided     bool
	Outcome     string
	OutcomeCode string
	MemberName  string
	Reason      string
	Rationale   string
	DeciderName string
	Submitted   template.HTML
	DecidedAt   template.HTML
	IsDecider   bool
}

type adminChallengesData struct {
	Open        []challengeRow
	Decided     []challengeRow
	OpenNext    string
	DecidedNext string
}

func (s *server) listOwnChallenges(ctx context.Context, c *rc) ([]store.Challenge, error) {
	var mine []store.Challenge
	after := ""
	for {
		batch, err := s.svc.ListChallengesPage(ctx, c.actor, c.netID(), "", service.Page{AfterID: after, Limit: 200})
		if err != nil {
			return nil, err
		}
		for _, ch := range batch {
			if ch.MemberID == c.Me.ID {
				mine = append(mine, ch)
			}
		}
		if len(batch) < 200 {
			return mine, nil
		}
		after = batch[len(batch)-1].ID
	}
}

func (s *server) findChallenge(ctx context.Context, c *rc, id string) (*store.Challenge, error) {
	if !domain.ValidRecordID(id) {
		return nil, domain.NotFound("challenge")
	}
	after := ""
	for {
		batch, err := s.svc.ListChallengesPage(ctx, c.actor, c.netID(), "", service.Page{AfterID: after, Limit: 200})
		if err != nil {
			return nil, err
		}
		for i := range batch {
			if batch[i].ID == id {
				found := batch[i]
				return &found, nil
			}
		}
		if len(batch) < 200 {
			return nil, domain.NotFound("challenge")
		}
		after = batch[len(batch)-1].ID
	}
}

func (s *server) challengesPage(w http.ResponseWriter, r *http.Request, c *rc) {
	s.challengesRender(w, r, c, http.StatusOK, &page{})
}

func (s *server) challengesRender(w http.ResponseWriter, r *http.Request, c *rc, status int, p *page) {
	mine, err := s.listOwnChallenges(r.Context(), c)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	rows := make([]challengeRow, 0, len(mine))
	for _, ch := range mine {
		row := challengeRow{
			ID:          ch.ID,
			Kind:        challengeKindLabel(ch.Kind),
			SubjectID:   ch.SubjectID,
			Status:      challengeStatusLabel(ch.Status),
			Decided:     ch.Status == "decided",
			Outcome:     challengeOutcomeLabel(ch.Outcome),
			OutcomeCode: ch.Outcome,
			Reason:      ch.Reason,
			Rationale:   ch.Rationale,
			Submitted:   c.when(ch.CreatedAt),
		}
		if row.Decided && !ch.DecidedAt.IsZero() {
			row.DecidedAt = c.when(ch.DecidedAt)
		}
		rows = append(rows, row)
	}
	p.Title = messages.Text("challenges.title")
	p.D = &challengesPageData{
		Rows:      rows,
		Kinds:     challengeKindOptions(),
		IsDecider: c.isReviewer() || c.isAdmin(),
	}
	s.render(w, r, c, "challenges", status, p)
}

func (s *server) challengesPost(w http.ResponseWriter, r *http.Request, c *rc) {
	v := formValues(r)
	kind := v["kind"]
	reason := strings.TrimSpace(v["reason"])
	subjectID := strings.TrimSpace(v["subject_id"])

	var fe []fieldErr
	switch kind {
	case service.ChallengeRemoval, service.ChallengeCreditLimit, service.ChallengeListingRemoval:
	default:
		fe = append(fe, fieldErr{"kind", messages.Text("challenges.kind_required")})
	}
	if reason == "" {
		fe = append(fe, fieldErr{"reason", messages.Text("challenges.reason_required")})
	}
	if len(fe) > 0 {
		s.challengesRender(w, r, c, http.StatusUnprocessableEntity, &page{
			V:       v,
			Summary: messages.Text("challenges.invalid"),
			Errors:  fe,
		})
		return
	}

	_, err := s.svc.OpenChallenge(r.Context(), c.actor, c.netID(), service.ChallengeInput{
		Kind:      kind,
		SubjectID: subjectID,
		Reason:    reason,
	})
	if err != nil {
		if domain.CodeOf(err) == domain.CodeNotFound && kind == service.ChallengeListingRemoval {
			s.challengesRender(w, r, c, http.StatusUnprocessableEntity, &page{
				V:       v,
				Summary: messages.Text("challenges.invalid"),
				Errors:  []fieldErr{{"subject_id", messages.Text("challenges.subject_not_found")}},
			})
			return
		}
		if domain.CodeOf(err) == domain.CodeInvalidState {
			sum := messages.Text("validation.refusal.invalid_state")
			switch {
			case strings.Contains(err.Error(), "removed or suspended"):
				sum = messages.Text("challenges.not_removed_or_suspended")
			case strings.Contains(err.Error(), "no administrator decision"):
				sum = messages.Text("challenges.no_decision_found")
			}
			s.challengesRender(w, r, c, http.StatusConflict, &page{V: v, Summary: sum})
			return
		}
		if sum, fields, ok := c.refuse(err); ok {
			st := http.StatusUnprocessableEntity
			if domain.CodeOf(err) == domain.CodeConflict || domain.CodeOf(err) == domain.CodeBlocked {
				st = http.StatusConflict
			}
			s.challengesRender(w, r, c, st, &page{V: v, Summary: sum, Errors: fields})
			return
		}
		s.fail(w, r, err)
		return
	}

	s.setFlash(w, r, messages.Text("challenges.submitted_flash"))
	http.Redirect(w, r, c.base()+"/challenges", http.StatusSeeOther)
}

func (s *server) challengeDetail(w http.ResponseWriter, r *http.Request, c *rc) {
	ch, err := s.findChallenge(r.Context(), c, r.PathValue("id"))
	if err != nil {
		s.fail(w, r, err)
		return
	}
	isDecider := c.isReviewer() || c.isAdmin()
	nm := c.memberNames()
	memberName := messages.Text("challenges.detail.you")
	if ch.MemberID != c.Me.ID {
		memberName = nm.of(ch.MemberID)
	}
	deciderName := ""
	if ch.Status == "decided" {
		if isDecider && ch.DecidedBy != "" {
			deciderName = nm.of(ch.DecidedBy)
		} else {
			deciderName = messages.Text("challenges.detail.decided_by_independent")
		}
	}
	d := &challengeDetailData{
		ID:          ch.ID,
		Kind:        challengeKindLabel(ch.Kind),
		SubjectID:   ch.SubjectID,
		Status:      challengeStatusLabel(ch.Status),
		Decided:     ch.Status == "decided",
		Outcome:     challengeOutcomeLabel(ch.Outcome),
		OutcomeCode: ch.Outcome,
		MemberName:  memberName,
		Reason:      ch.Reason,
		Rationale:   ch.Rationale,
		DeciderName: deciderName,
		Submitted:   c.when(ch.CreatedAt),
		IsDecider:   isDecider,
	}
	if d.Decided && !ch.DecidedAt.IsZero() {
		d.DecidedAt = c.when(ch.DecidedAt)
	}
	s.render(w, r, c, "challenge_detail", http.StatusOK, &page{
		Title: messages.Text("challenges.detail.title"),
		D:     d,
	})
}

func (s *server) adminChallengesPage(w http.ResponseWriter, r *http.Request, c *rc) {
	if !c.isReviewer() && !c.isAdmin() {
		s.fail(w, r, domain.ErrForbidden)
		return
	}
	s.adminChallengesRender(w, r, c, http.StatusOK, &page{}, "")
}

func (s *server) adminChallengesRender(w http.ResponseWriter, r *http.Request, c *rc, status int, p *page, failedID string) {
	q := r.URL.Query()
	openChs, err := s.svc.ListChallengesPage(r.Context(), c.actor, c.netID(), "requested",
		service.Page{AfterID: q.Get("open_after"), Limit: challengeQueuePageSize + 1})
	if err != nil {
		s.fail(w, r, err)
		return
	}
	decidedChs, err := s.svc.ListChallengesPage(r.Context(), c.actor, c.netID(), "decided",
		service.Page{AfterID: q.Get("decided_after"), Limit: challengeQueuePageSize + 1})
	if err != nil {
		s.fail(w, r, err)
		return
	}
	d := &adminChallengesData{}
	if len(openChs) > challengeQueuePageSize {
		openChs = openChs[:challengeQueuePageSize]
		d.OpenNext = openChs[challengeQueuePageSize-1].ID
	}
	if len(decidedChs) > challengeQueuePageSize {
		decidedChs = decidedChs[:challengeQueuePageSize]
		d.DecidedNext = decidedChs[challengeQueuePageSize-1].ID
	}
	nm := c.memberNames()
	eligibleRendered := map[string]bool{}
	for _, ch := range openChs {
		row := challengeRow{
			ID:         ch.ID,
			MemberName: nm.of(ch.MemberID),
			Kind:       challengeKindLabel(ch.Kind),
			SubjectID:  ch.SubjectID,
			Status:     challengeStatusLabel(ch.Status),
			Reason:     ch.Reason,
			Submitted:  c.when(ch.CreatedAt),
			Failed:     failedID != "" && ch.ID == failedID,
		}
		switch {
		case ch.MemberID == c.Me.ID:
			row.IneligibleReason = messages.Text("admin.challenges.ineligible_self")
		case ch.InvolvedID == c.Me.ID:
			row.IneligibleReason = messages.Text("admin.challenges.ineligible_involved")
		default:
			row.Eligible = true
			eligibleRendered[ch.ID] = true
		}
		d.Open = append(d.Open, row)
	}
	for _, ch := range decidedChs {
		row := challengeRow{
			ID:          ch.ID,
			MemberName:  nm.of(ch.MemberID),
			Kind:        challengeKindLabel(ch.Kind),
			SubjectID:   ch.SubjectID,
			Status:      challengeStatusLabel(ch.Status),
			Decided:     true,
			Outcome:     challengeOutcomeLabel(ch.Outcome),
			OutcomeCode: ch.Outcome,
			Reason:      ch.Reason,
			Rationale:   ch.Rationale,
			DeciderName: nm.of(ch.DecidedBy),
			Submitted:   c.when(ch.CreatedAt),
		}
		if !ch.DecidedAt.IsZero() {
			row.DecidedAt = c.when(ch.DecidedAt)
		}
		d.Decided = append(d.Decided, row)
	}
	// Ensure error-summary anchors only target controls actually rendered on this page.
	if len(p.Errors) > 0 && (failedID == "" || !eligibleRendered[failedID]) {
		p.Errors = nil
	}
	p.Title = messages.Text("admin.challenges.title")
	p.D = d
	s.render(w, r, c, "admin_challenges", status, p)
}

func (s *server) adminChallengeDecide(w http.ResponseWriter, r *http.Request, c *rc) {
	if !c.isReviewer() && !c.isAdmin() {
		s.fail(w, r, domain.ErrForbidden)
		return
	}
	id := r.PathValue("id")
	v := formValues(r)
	ch, err := s.svc.DecideChallenge(r.Context(), c.actor, c.netID(), service.ChallengeDecision{
		ID:        id,
		Outcome:   v["outcome"],
		Rationale: v["rationale"],
	})
	if err != nil {
		switch domain.CodeOf(err) {
		case domain.CodeNotFound:
			s.fail(w, r, err)
			return
		case domain.CodeForbidden:
			sum := messages.Text("admin.challenges.refused_forbidden")
			switch {
			case strings.Contains(err.Error(), "72 hours"):
				sum = messages.Text("admin.challenges.refused_cooldown")
			case strings.Contains(err.Error(), "conflict of interest"), strings.Contains(err.Error(), "not involved"):
				sum = messages.Text("admin.challenges.refused_conflict")
			}
			s.adminChallengesRender(w, r, c, http.StatusForbidden, &page{V: v, Summary: sum}, id)
			return
		case domain.CodeInvalidState:
			s.adminChallengesRender(w, r, c, http.StatusConflict, &page{
				V:       v,
				Summary: messages.Text("admin.challenges.refused_already_decided"),
			}, id)
			return
		}
		if sum, fields, ok := c.refuse(err); ok {
			for i := range fields {
				if fields[i].Field == "outcome" || fields[i].Field == "rationale" {
					fields[i].Field = fields[i].Field + "-" + id
				}
			}
			st := http.StatusUnprocessableEntity
			if domain.CodeOf(err) == domain.CodeConflict || domain.CodeOf(err) == domain.CodeBlocked {
				st = http.StatusConflict
			}
			s.adminChallengesRender(w, r, c, st, &page{V: v, Summary: sum, Errors: fields}, id)
			return
		}
		s.fail(w, r, err)
		return
	}
	if ch.Outcome == service.ChallengeUpheld {
		s.setFlash(w, r, messages.Text("admin.challenges.upheld_flash"))
	} else {
		s.setFlash(w, r, messages.Text("admin.challenges.rejected_flash"))
	}
	http.Redirect(w, r, c.base()+"/admin/challenges", http.StatusSeeOther)
}
