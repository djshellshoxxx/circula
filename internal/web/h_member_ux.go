package web

import (
	"net/http"

	"github.com/djshellshoxxx/circula/internal/domain"
	"github.com/djshellshoxxx/circula/internal/service"
	"github.com/djshellshoxxx/circula/internal/web/messages"
)

// policySummary holds a network's current economic and membership rules in
// plain language for display on /about and /policy. It is pure read-only view
// data derived solely from c.Net.Policy.
type policySummary struct {
	Currency         string
	Precision        string
	DefaultLimit     string
	DefaultLimitZero bool
	MaxTx            string
	ProposalExpiry   string
	DisputeWindow    string
	ResponsePeriod   string
	JoinMode         string
	DepartureRule    string
	SignupGrant      string
}

type aboutData struct {
	Rules *policySummary
}

func formatPolicyAmount(v int64, dec int, unit string) string {
	return messages.Text("balance.amount", minus(plainAmt(v, dec)), unitFor(unit, v, dec))
}

// buildPolicySummary converts the network policy already loaded on c into
// non-technical member-facing summaries without issuing extra reads or writes.
func buildPolicySummary(c *rc) *policySummary {
	if c == nil || c.Net == nil {
		return nil
	}
	p := c.Net.Policy
	precision := messages.Text("about.rules.decimals_zero")
	if p.Decimals > 0 {
		precision = messages.Text("about.rules.decimals_count", p.Decimals)
	}
	response := messages.Text("about.rules.response_none")
	if p.ResponsePeriodDays > 0 {
		response = messages.Text("about.rules.days", p.ResponsePeriodDays)
	}
	var joinMode string
	switch p.JoinMode {
	case domain.JoinInvite:
		joinMode = messages.Text("about.rules.join_invite")
	case domain.JoinApproval:
		joinMode = messages.Text("about.rules.join_approval")
	case domain.JoinOpen:
		joinMode = messages.Text("about.rules.join_open")
	default:
		joinMode = string(p.JoinMode)
	}
	var departure string
	switch p.DepartureRule {
	case domain.DepartSettleToZero:
		departure = messages.Text("about.rules.depart_settle")
	case domain.DepartRetain:
		departure = messages.Text("about.rules.depart_retain")
	default:
		departure = string(p.DepartureRule)
	}
	grant := messages.Text("about.rules.grant_disabled")
	if p.SignupGrant > 0 {
		grant = formatPolicyAmount(p.SignupGrant, p.Decimals, p.CurrencyName)
	}
	return &policySummary{
		Currency:         p.CurrencyName,
		Precision:        precision,
		DefaultLimit:     formatPolicyAmount(p.DefaultCreditLimit, p.Decimals, p.CurrencyName),
		DefaultLimitZero: p.DefaultCreditLimit == 0,
		MaxTx:            formatPolicyAmount(p.MaxTxAmount, p.Decimals, p.CurrencyName),
		ProposalExpiry:   messages.Text("about.rules.days", p.ProposalExpiryDays),
		DisputeWindow:    messages.Text("about.rules.days", p.DisputeWindowDays),
		ResponsePeriod:   response,
		JoinMode:         joinMode,
		DepartureRule:    departure,
		SignupGrant:      grant,
	}
}

// balanceContext holds optional plain-language notes shown on the dashboard
// balance card when the viewer's personal credit limit differs from the
// network default or when their membership carries a restriction.
type balanceContext struct {
	HasLimitOverride       bool
	DefaultLimit           string
	DefaultFlag            bool
	DefaultFlagBlocksPayer bool
	Suspended              bool
	Departed               bool
}

// buildBalanceContext derives read-only balance-card explanations from data
// already fetched for the dashboard (c.Net.Policy, c.Me and b).
func buildBalanceContext(c *rc, b *service.BalanceView) *balanceContext {
	if c == nil || c.Net == nil || c.Me == nil || b == nil {
		return nil
	}
	bc := &balanceContext{
		DefaultFlag:            c.Me.DefaultFlag,
		DefaultFlagBlocksPayer: c.Net.Policy.DefaultFlagBlocksPayer,
		Suspended:              c.Me.Status == domain.MemberSuspended,
		Departed:               c.Me.Status == domain.MemberDeparted,
	}
	if b.CreditLimit != c.Net.Policy.DefaultCreditLimit {
		bc.HasLimitOverride = true
		bc.DefaultLimit = formatPolicyAmount(c.Net.Policy.DefaultCreditLimit, c.Net.Policy.Decimals, c.Net.Policy.CurrencyName)
	}
	if !bc.HasLimitOverride && !bc.DefaultFlag && !bc.Suspended && !bc.Departed {
		return nil
	}
	return bc
}

// dashboardMemberUX serves GET /n/{slug}/{$} with the same read-only service
// calls as dashboard plus CardContext for personal limit and restriction clarity.
func (s *server) dashboardMemberUX(w http.ResponseWriter, r *http.Request, c *rc) {
	d := &dash{}
	b, err := s.svc.GetBalance(r.Context(), c.actor, c.netID())
	if err != nil {
		s.fail(w, r, err)
		return
	}
	d.Card = makeCard(b, c.Net.Policy.CurrencyName)
	d.CardContext = buildBalanceContext(c, b)
	pending, perr := c.allPending()
	d.Notices = c.announcementRows()
	recent, rerr := s.svc.ListTransactions(r.Context(), c.actor, c.netID(), nil, service.Page{Limit: 30})
	if perr != nil || rerr != nil {
		d.Err = messages.Text("home.activity_unavailable")
	}
	if act, aerr := s.memberActivity(r.Context(), c, s.opts.Clock.Now()); aerr != nil {
		d.Err = messages.Text("home.activity_unavailable")
	} else {
		d.Activity = act
	}
	d.Onboard = c.onboarding(d.Activity)
	n := c.memberNames()
	for _, t := range pending {
		row := c.row(t, n)
		if row.Needs {
			d.Needs = append(d.Needs, row)
		} else {
			d.Outgoing = append(d.Outgoing, row)
		}
	}
	for _, t := range recent {
		row := c.row(t, n)
		if !row.Needs && !row.Pending && len(d.Recent) < 5 {
			d.Recent = append(d.Recent, row)
		}
	}
	s.render(w, r, c, "dashboard", 200, &page{Title: messages.Text("navigation.home"), D: d, Warn: c.limitNotice()})
}
