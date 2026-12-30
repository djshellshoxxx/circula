package web

import (
	"html/template"
	"net/http"
	"time"

	"github.com/djshellshoxxx/circula/internal/domain"
	"github.com/djshellshoxxx/circula/internal/service"
	"github.com/djshellshoxxx/circula/internal/web/messages"
)

// SEC-026: administrators and dispute reviewers read the network's activity
// signals. The service decides who may read them and which signals a reader
// sees; this page only formats them. Nothing here changes a trade or a member.
func init() {
	extraRoutes = append(extraRoutes, func(s *server) {
		s.mux.HandleFunc("GET /n/{slug}/review/activity-signals", s.netH(s.activitySignals))
		s.mux.HandleFunc("POST /n/{slug}/review/activity-signals/{id}/resolve", s.netH(s.activitySignalResolve))
	})
}

type signalRow struct {
	ID, Kind, Text string
	Raised         template.HTML
	Open           bool
	Failed         bool
	Resolution     string // resolved: who, when, outcome and reason
}

type signalsData struct {
	Rows      []signalRow
	Filter    string
	Status    string
	Next      string
	Settings  string
	Retention string
}

func (s *server) activitySignals(w http.ResponseWriter, r *http.Request, c *rc) {
	s.renderActivitySignals(w, r, c, http.StatusOK, &page{}, "")
}

func (s *server) renderActivitySignals(w http.ResponseWriter, r *http.Request, c *rc, httpStatus int, p *page, failedID string) {
	kind := r.URL.Query().Get("kind")
	if kind != domain.SignalVelocity && kind != domain.SignalReciprocal {
		kind = ""
	}
	const per = 25
	status := r.URL.Query().Get("status")
	if status != "open" && status != "resolved" && status != "all" {
		status = "open"
	}
	vs, err := s.svc.ListActivitySignals(r.Context(), c.actor, c.netID(), service.ActivitySignalQuery{Kind: kind, Status: apiStatus(status),
		Page: service.Page{AfterID: r.URL.Query().Get("after"), Limit: per + 1}})
	if err != nil {
		s.fail(w, r, err)
		return
	}
	d := &signalsData{Filter: kind, Status: status, Retention: messages.Text("signals.retention", domain.SignalRetentionDays)}
	if len(vs) > per {
		vs = vs[:per]
		d.Next = vs[per-1].ID
	}
	openRendered := map[string]bool{}
	for _, v := range vs {
		row := signalRow{ID: v.ID, Raised: c.when(v.RaisedAt), Open: v.Open(), Failed: failedID != "" && v.ID == failedID}
		if v.Open() {
			openRendered[v.ID] = true
		}
		switch v.Kind {
		case domain.SignalReciprocal:
			row.Kind = messages.Text("signals.kind_reciprocal")
			row.Text = messages.Text("signals.reciprocal", v.Observed, v.MemberName, v.OtherMemberName, int(v.Window/(24*time.Hour)), v.Threshold)
		default:
			row.Kind = messages.Text("signals.kind_velocity")
			row.Text = messages.Text("signals.velocity", v.Observed, v.MemberName, int(v.Window/time.Minute), v.Threshold)
		}
		if !v.Open() {
			outcome := messages.Text("signals.outcome_no_action")
			if v.Outcome == domain.SignalActionTaken {
				outcome = messages.Text("signals.outcome_action_taken")
			}
			row.Resolution = messages.Text("signals.resolution", v.ResolvedByName, outcome, v.ResolutionReason)
		}
		d.Rows = append(d.Rows, row)
	}
	if pol := c.Net.Policy; pol.ActivitySignalsEnabled {
		d.Settings = messages.Text("signals.settings", pol.VelocitySignalProposals, pol.VelocitySignalWindowMinutes,
			pol.ReciprocalSignalTrades, pol.ReciprocalSignalWindowDays)
	} else {
		d.Settings = messages.Text("signals.settings_off")
	}
	if len(p.Errors) > 0 && (failedID == "" || !openRendered[failedID]) {
		p.Errors = nil
	}
	p.Title = messages.Text("signals.title")
	p.D = d
	s.render(w, r, c, "review_signals", httpStatus, p)
}

// apiStatus maps the page's "all" filter to the service's empty status.
func apiStatus(s string) string {
	if s == "all" {
		return ""
	}
	return s
}

// activitySignalResolve closes one signal with the outcome and reason the
// reviewer entered (SEC-026). Like every POST it passes the CSRF check; the
// service refuses a signal that names the reader or is already resolved.
func (s *server) activitySignalResolve(w http.ResponseWriter, r *http.Request, c *rc) {
	id := r.PathValue("id")
	v := formValues(r)
	_, err := s.svc.ResolveActivitySignal(r.Context(), c.actor, c.netID(), service.ResolveSignalInput{SignalID: id,
		Outcome: v["outcome"], Reason: v["reason"], IdempotencyKey: idemKey(r)})
	if err != nil {
		if sum, fe, ok := c.refuse(err); ok {
			st := http.StatusUnprocessableEntity
			switch domain.CodeOf(err) {
			case domain.CodeValidation:
				sum = messages.Text("signals.invalid")
				for i := range fe {
					if fe[i].Field == "outcome" || fe[i].Field == "reason" {
						fe[i].Field = fe[i].Field + "-" + id
					}
				}
			case domain.CodeInvalidState, domain.CodeConflict:
				st = http.StatusConflict
				sum = messages.Text("signals.conflict")
				fe = nil
			}
			s.renderActivitySignals(w, r, c, st, &page{V: v, Summary: sum, Errors: fe}, id)
			return
		}
		s.fail(w, r, err)
		return
	}
	s.setFlash(w, r, messages.Text("signals.resolved"))
	http.Redirect(w, r, c.base()+"/review/activity-signals", http.StatusSeeOther)
}
