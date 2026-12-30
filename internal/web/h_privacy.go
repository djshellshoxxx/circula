package web

import (
	"net/http"

	"github.com/djshellshoxxx/circula/internal/domain"
	"github.com/djshellshoxxx/circula/internal/web/messages"
)

// E07: personal privacy summary. The page only links to and summarises
// existing reads (terms acceptance, own export, erasure entry point). It
// writes nothing and adds no data.

func init() {
	extraRoutes = append(extraRoutes, func(s *server) {
		s.mux.HandleFunc("GET /n/{slug}/privacy", s.netH(s.privacyPage))
	})
}

type privacyData struct {
	HasTerms    bool
	Version     int
	Accepted    int
	Departed    bool
	Pending     bool
	Status      domain.MemberStatus
	DisplayName string
	MemberRef   string
	CanLeave    bool
}

func (s *server) privacyPage(w http.ResponseWriter, r *http.Request, c *rc) {
	v, err := s.svc.CurrentTerms(r.Context(), c.actor, c.netID())
	if err != nil {
		s.fail(w, r, err)
		return
	}
	d := &privacyData{
		Accepted:    v.Accepted,
		Departed:    c.Me.Status == domain.MemberDeparted,
		Status:      c.Me.Status,
		DisplayName: c.Me.DisplayName,
		MemberRef:   memberRef(c.Me.ID),
		CanLeave:    c.Me.Status == domain.MemberActive || c.Me.Status == domain.MemberSuspended,
	}
	if v.Current != nil {
		d.HasTerms, d.Version, d.Pending = true, v.Current.Version, v.NeedsAcceptance()
	}
	s.render(w, r, c, "privacy", http.StatusOK, &page{Title: messages.Text("privacy.title"), D: d})
}
