package web

import (
	"html/template"
	"net/http"

	"github.com/djshellshoxxx/circula/internal/service"
	"github.com/djshellshoxxx/circula/internal/web/messages"
)

// SEC-026: the network's administrators and dispute reviewers see the activity
// signals the hourly job raised. The page only reads; the service decides who
// may (members of another network get not-found, plain members forbidden) and
// leaves out signals that name the reader.
func init() {
	extraRoutes = append(extraRoutes, func(s *server) {
		s.mux.HandleFunc("GET /n/{slug}/review/signals", s.netH(s.signalsPage))
	})
}

const signalsPerPage = 25

type signalRow struct {
	ID                    string
	Kind                  string // catalogue label
	Member, Other         string
	MemberHref, OtherHref string
	Count, Threshold      string
	Start, End, Raised    template.HTML
}

type signalsData struct {
	Rows     []signalRow
	Next     string
	CanAdmin bool
	Rules    []string
}

func (s *server) signalsPage(w http.ResponseWriter, r *http.Request, c *rc) {
	rs, err := s.svc.ListActivitySignals(r.Context(), c.actor, c.netID(), service.Page{AfterID: r.URL.Query().Get("after"), Limit: signalsPerPage})
	if err != nil {
		s.fail(w, r, err)
		return
	}
	pol := c.Net.Policy
	d := &signalsData{CanAdmin: c.isAdmin(), Rules: []string{
		messages.Text("signals.rule.velocity", pol.SignalVelocityThreshold, messages.Text("signals.minutes", pol.SignalVelocityWindowMinutes)),
		messages.Text("signals.rule.reciprocal", pol.SignalReciprocalThreshold, messages.Text("signals.days", pol.SignalReciprocalWindowDays)),
	}}
	for _, x := range rs {
		row := signalRow{ID: x.ID, Member: x.MemberName, MemberHref: c.base() + "/members/" + x.MemberID,
			Threshold: messages.Text("signals.more_than", x.Threshold),
			Start:     c.when(x.WindowStart), End: c.when(x.WindowEnd), Raised: c.when(x.CreatedAt)}
		switch x.Kind {
		case service.SignalReciprocal:
			row.Kind = messages.Text("signals.kind.reciprocal")
			row.Count = messages.Text("signals.count.reciprocal", x.Observed)
			row.Other, row.OtherHref = x.OtherName, c.base()+"/members/"+x.OtherMemberID
		default:
			row.Kind = messages.Text("signals.kind.velocity")
			row.Count = messages.Text("signals.count.velocity", x.Observed)
		}
		d.Rows = append(d.Rows, row)
	}
	if len(rs) == signalsPerPage {
		d.Next = rs[len(rs)-1].ID
	}
	s.render(w, r, c, "review_signals", 200, &page{Title: messages.Text("signals.title"), D: d})
}
