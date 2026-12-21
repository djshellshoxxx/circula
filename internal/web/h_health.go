package web

import (
	"html/template"
	"net/http"

	"github.com/djshellshoxxx/circula/internal/domain"
	"github.com/djshellshoxxx/circula/internal/service"
	"github.com/djshellshoxxx/circula/internal/web/messages"
)

// E11, E16, E19: one read-only page of network totals for administrators. It
// shows counts and sums of data administrators can already see, and no member.
func init() {
	extraRoutes = append(extraRoutes, func(s *server) {
		s.mux.HandleFunc("GET /n/{slug}/admin/health", s.adminH(s.adminHealth))
	})
}

type healthData struct {
	AsOf                                   template.HTML
	Positive, Negative, Net                string
	Balanced                               bool
	NearLimit, AtLimit                     int
	Bands                                  service.CapacityBands
	MidPercent, HighPercent, WithinPercent int
	Week, Month                            healthWindow
	HasMembers, HasCirculation             bool
	ShortDays, LongDays                    int
}

type healthWindow struct {
	Trades   int
	Amount   string
	Reversed string
	Members  int
}

func (s *server) adminHealth(w http.ResponseWriter, r *http.Request, c *rc) {
	h, err := s.svc.AdminNetworkHealth(r.Context(), c.actor, c.netID())
	if err != nil {
		s.fail(w, r, err)
		return
	}
	dec, cur := c.Net.Policy.Decimals, c.Net.Policy.CurrencyName
	money := func(v int64) string {
		return minus(domain.FormatAmount(v, dec)) + " " + unitFor(cur, v, dec)
	}
	win := func(cw service.CirculationWindow) healthWindow {
		return healthWindow{Trades: cw.Trades, Amount: money(cw.Amount), Reversed: money(cw.Reversed), Members: cw.Members}
	}
	d := &healthData{AsOf: c.when(h.AsOf), Positive: money(h.PositiveTotal), Negative: money(h.NegativeTotal),
		Net: money(h.PositiveTotal + h.NegativeTotal), Balanced: h.Balanced, NearLimit: h.NearLimit, AtLimit: h.AtLimit,
		Bands: h.Bands, MidPercent: service.HealthMidPercent, HighPercent: service.HealthHighPercent, WithinPercent: 100 - service.HealthHighPercent,
		Week: win(h.Week), Month: win(h.Month), HasMembers: h.Bands.Total() > 0, HasCirculation: h.Month.Trades > 0,
		ShortDays: int(service.HealthShortWindow.Hours() / 24), LongDays: int(service.HealthLongWindow.Hours() / 24)}
	s.render(w, r, c, "admin_health", 200, &page{Title: messages.Text("health.title"), D: d})
}
