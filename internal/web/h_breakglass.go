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
		s.mux.HandleFunc("GET /n/{slug}/admin/break-glass", s.adminH(s.breakGlassPage))
		s.mux.HandleFunc("POST /n/{slug}/admin/break-glass/{id}/review", s.adminH(s.breakGlassReviewPost))
	})
}

type bgReviewVM struct {
	ReviewerLabel string
	OutcomeLabel  string
	Findings      string
	ReviewedAt    template.HTML
}

type bgReportVM struct {
	Author            string
	ActionsSummary    string
	DataAccessed      string
	RemediationStatus string
	FollowUpNotes     string
	SubmittedAt       template.HTML
}

type breakGlassRow struct {
	ID, Operator, SecondOperator, Reason, Status string
	Opened, Expires, Closed                      template.HTML
	ClosedReason                                 string
	IsOpen                                       bool
	Overdue                                      bool
	ReportDue                                    template.HTML
	PendingNotices                               int
	Report                                       *bgReportVM
	OperatorReviews                              []bgReviewVM
	AdminReviews                                 []bgReviewVM
	CanReview                                    bool
	ShowBGNote                                   bool
	Failed                                       bool
}

type breakGlassPageData struct {
	Rows            []breakGlassRow
	Next            string
	Outcomes        []option
	SingleOpMode    bool
	Required        int
	Total           int
	TrustSummary    string
	RosterEnforced  bool
	ActiveOperators int
}

func breakGlassStatusText(status string) string {
	switch status {
	case "open":
		return messages.Text("admin.break_glass.status_open")
	case "closed":
		return messages.Text("admin.break_glass.status_closed")
	case "expired":
		return messages.Text("admin.break_glass.status_expired")
	default:
		return status
	}
}

func reviewOutcomeLabel(outcome string) string {
	switch outcome {
	case domain.ReviewOutcomeCompliant:
		return messages.Text("admin.break_glass.outcome.compliant")
	case domain.ReviewOutcomeConcernsNoted:
		return messages.Text("admin.break_glass.outcome.concerns_noted")
	case domain.ReviewOutcomeEscalationRequired:
		return messages.Text("admin.break_glass.outcome.escalation_required")
	default:
		return outcome
	}
}

func reviewOutcomeOptions() []option {
	return []option{
		{"", messages.Text("admin.break_glass.outcome.choose")},
		{domain.ReviewOutcomeCompliant, messages.Text("admin.break_glass.outcome.compliant")},
		{domain.ReviewOutcomeConcernsNoted, messages.Text("admin.break_glass.outcome.concerns_noted")},
		{domain.ReviewOutcomeEscalationRequired, messages.Text("admin.break_glass.outcome.escalation_required")},
	}
}

// breakGlassPage shows the network's operator break-glass history, post-emergency
// accountability reports, independent operator reviews, and network admin reviews
// (SEC-013). Administrators cannot open, extend or close sessions; only lasting
// administrators may record an independent review of a completed session.
func (s *server) breakGlassPage(w http.ResponseWriter, r *http.Request, c *rc) {
	s.breakGlassRender(w, r, c, http.StatusOK, &page{}, "")
}

func (s *server) breakGlassRender(w http.ResponseWriter, r *http.Request, c *rc, status int, p *page, failedSessionID string) {
	after := r.URL.Query().Get("after")
	accs, err := s.svc.ListBreakGlassAccountability(r.Context(), c.actor, c.netID(), service.Page{AfterID: after, Limit: 50})
	if err != nil {
		s.fail(w, r, err)
		return
	}
	authInfo, err := s.svc.GetOperatorAuthDisclosure(r.Context(), c.actor, c.netID())
	if err != nil {
		s.fail(w, r, err)
		return
	}
	names := c.memberNames()
	now := s.opts.Clock.Now()
	rows := make([]breakGlassRow, 0, len(accs))
	for _, a := range accs {
		b := a.Session
		st := b.Status(now)
		isOpen := st == "open"
		row := breakGlassRow{
			ID:             b.ID,
			Operator:       b.OperatorLabel,
			SecondOperator: b.SecondOperator,
			Reason:         b.Reason,
			Status:         breakGlassStatusText(st),
			Opened:         c.when(b.OpenedAt),
			Expires:        c.when(b.ExpiresAt),
			ClosedReason:   b.ClosedReason,
			IsOpen:         isOpen,
			Overdue:        a.Overdue,
			PendingNotices: a.PendingNotices,
			CanReview:      !isOpen && !c.isBGAdmin(),
			ShowBGNote:     !isOpen && c.isBGAdmin(),
			Failed:         failedSessionID != "" && b.ID == failedSessionID,
		}
		if b.ClosedAt != nil {
			row.Closed = c.when(*b.ClosedAt)
		}
		if a.ReportDueAt != nil {
			row.ReportDue = c.when(*a.ReportDueAt)
		}
		if a.Report != nil {
			row.Report = &bgReportVM{
				Author:            a.Report.AuthorOperator,
				ActionsSummary:    a.Report.ActionsSummary,
				DataAccessed:      a.Report.DataAccessedSummary,
				RemediationStatus: a.Report.RemediationStatus,
				FollowUpNotes:     a.Report.FollowUpNotes,
				SubmittedAt:       c.when(a.Report.SubmittedAt),
			}
		}
		for _, rev := range a.OperatorReviews {
			row.OperatorReviews = append(row.OperatorReviews, bgReviewVM{
				ReviewerLabel: messages.Text("admin.break_glass.review_by_operator", rev.ReviewerLabel),
				OutcomeLabel:  reviewOutcomeLabel(rev.Outcome),
				Findings:      rev.Findings,
				ReviewedAt:    c.when(rev.ReviewedAt),
			})
		}
		for _, rev := range a.AdminReviews {
			row.AdminReviews = append(row.AdminReviews, bgReviewVM{
				ReviewerLabel: messages.Text("admin.break_glass.review_by_admin", names.of(rev.ReviewerMemberID)),
				OutcomeLabel:  reviewOutcomeLabel(rev.Outcome),
				Findings:      rev.Findings,
				ReviewedAt:    c.when(rev.ReviewedAt),
			})
		}
		rows = append(rows, row)
	}
	next := ""
	if len(accs) == 50 {
		next = accs[49].Session.ID
	}
	p.Title = messages.Text("admin.break_glass.title")
	p.D = &breakGlassPageData{
		Rows:            rows,
		Next:            next,
		Outcomes:        reviewOutcomeOptions(),
		SingleOpMode:    authInfo.Policy.SingleOperatorMode,
		Required:        authInfo.Policy.RequiredApprovals,
		Total:           authInfo.Policy.TotalOperators,
		TrustSummary:    authInfo.TrustSummary,
		RosterEnforced:  authInfo.RosterEnforced,
		ActiveOperators: authInfo.ActiveOperators,
	}
	s.render(w, r, c, "admin_break_glass", status, p)
}

func (s *server) breakGlassReviewPost(w http.ResponseWriter, r *http.Request, c *rc) {
	sid := r.PathValue("id")
	v := formValues(r)
	outcome := strings.TrimSpace(v["outcome"])
	findings := strings.TrimSpace(v["findings"])
	var fe []fieldErr
	switch outcome {
	case domain.ReviewOutcomeCompliant, domain.ReviewOutcomeConcernsNoted, domain.ReviewOutcomeEscalationRequired:
	default:
		fe = append(fe, fieldErr{"outcome-" + sid, messages.Text("admin.break_glass.review_outcome_required")})
	}
	if findings == "" {
		fe = append(fe, fieldErr{"findings-" + sid, messages.Text("admin.break_glass.review_findings_required")})
	}
	if len(fe) > 0 {
		s.breakGlassRender(w, r, c, http.StatusUnprocessableEntity, &page{
			V:       v,
			Summary: messages.Text("admin.break_glass.review_invalid"),
			Errors:  fe,
		}, sid)
		return
	}
	if _, err := s.svc.RecordAdminBreakGlassReview(r.Context(), c.actor, c.netID(), service.AdminBreakGlassReviewInput{
		SessionID: sid,
		Outcome:   outcome,
		Findings:  findings,
	}); err != nil {
		if domain.CodeOf(err) == domain.CodeForbidden || domain.CodeOf(err) == domain.CodeNotFound {
			s.fail(w, r, err)
			return
		}
		if sum, fields, ok := c.refuse(err); ok {
			for i := range fields {
				if fields[i].Field == "outcome" || fields[i].Field == "findings" {
					fields[i].Field = fields[i].Field + "-" + sid
				}
			}
			st := http.StatusUnprocessableEntity
			if domain.CodeOf(err) == domain.CodeConflict || domain.CodeOf(err) == domain.CodeInvalidState {
				st = http.StatusConflict
			}
			s.breakGlassRender(w, r, c, st, &page{V: v, Summary: sum, Errors: fields}, sid)
			return
		}
		s.fail(w, r, err)
		return
	}
	s.setFlash(w, r, messages.Text("admin.break_glass.reviewed_flash"))
	http.Redirect(w, r, c.base()+"/admin/break-glass", http.StatusSeeOther)
}
