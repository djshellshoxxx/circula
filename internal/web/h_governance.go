package web

import (
	"context"
	"net/http"
	"strconv"
	"strings"

	"github.com/djshellshoxxx/circula/internal/domain"
	"github.com/djshellshoxxx/circula/internal/service"
	"github.com/djshellshoxxx/circula/internal/web/messages"
)

// Governance hub: decision methods, trust disclosure, role authority
// explanations, governance navigation links, and privacy-safe recent history.
func init() {
	extraRoutes = append(extraRoutes, func(s *server) {
		s.mux.HandleFunc("GET /n/{slug}/governance", s.netH(s.governancePage))
	})
}

const governanceHistoryLimit = 10

type governanceData struct {
	NetworkStatus     string
	DualControlStatus string
	YourRole          string
	PolicyVersion     string
	IsReviewer        bool
	IsAdmin           bool
	AdminRequired     bool
	RecentPolicy      []ruleRow
	RecentRecovery    []adminRecoveryEventRow
}

func (s *server) countActiveAdmins(ctx context.Context, c *rc) (int, bool) {
	if !c.isAdmin() {
		return 0, false
	}
	count := 0
	after := ""
	for {
		pg, err := s.svc.AdminMemberPage(ctx, c.actor, c.netID(), []domain.MemberStatus{domain.MemberActive},
			service.MemberPageQuery{AfterID: after, Limit: 500})
		if err != nil {
			return 0, false
		}
		for _, m := range pg.Members {
			if m.HasRole(domain.RoleAdmin) {
				count++
			}
		}
		if !pg.HasNext || len(pg.Members) == 0 {
			return count, true
		}
		after = pg.Members[len(pg.Members)-1].ID
	}
}

func recoveryEventStep(action string) string {
	switch action {
	case "admin_recovery.requested", "admin_recovery.approved", "admin_recovery.applied",
		"admin_recovery.refused", "admin_recovery.expired", "admin_recovery.superseded",
		"admin_recovery.objection_period", "admin_recovery.objected", "admin_recovery.listed",
		"admin_recovery.term_ended":
		return messages.Text("admin_recovery.event." + action)
	default:
		return action
	}
}

func (s *server) governancePage(w http.ResponseWriter, r *http.Request, c *rc) {
	ctx := r.Context()
	polLog, err := s.svc.PolicyLog(ctx, c.actor, c.netID())
	if err != nil {
		s.fail(w, r, err)
		return
	}
	recEvs, err := s.svc.ListAdminRecoveryEvents(ctx, c.actor, c.netID(), service.AuditQuery{Limit: 50})
	if err != nil {
		s.fail(w, r, err)
		return
	}

	netStatus := messages.Text("governance.network_status.active")
	switch {
	case s.svc.IsFrozen(c.netID()):
		netStatus = messages.Text("governance.network_status.frozen")
	case c.Net.Status == domain.NetworkClosed:
		netStatus = messages.Text("governance.network_status.closed")
	case c.Net.Status == domain.NetworkSetup:
		netStatus = messages.Text("governance.network_status.setup")
	case c.Net.AdminRequired:
		netStatus = messages.Text("governance.network_status.admin_required")
	case c.Net.Closure != nil && !c.Net.Closure.Done():
		netStatus = messages.Text("governance.network_status.closing", messages.Date(c.at(c.Net.Closure.ClosingAt)))
	case c.Net.Suspended():
		netStatus = messages.Text("governance.network_status.suspended")
	}

	activeAdmins, knowAdmins := s.countActiveAdmins(ctx, c)
	th := c.Net.Policy.DualControlThreshold
	dec := c.Net.Policy.Decimals
	var dualStatus string
	if th <= 0 {
		switch {
		case knowAdmins && activeAdmins == 1:
			dualStatus = messages.Text("governance.dual_control.disabled_single_admin")
		case knowAdmins && activeAdmins >= 2:
			dualStatus = messages.Text("governance.dual_control.disabled_multi_admin", activeAdmins)
		default:
			dualStatus = messages.Text("governance.dual_control.disabled")
		}
	} else {
		amt := domain.FormatAmount(th, dec)
		unit := unitFor(c.Net.Policy.CurrencyName, th, dec)
		switch {
		case knowAdmins && activeAdmins >= 2:
			dualStatus = messages.Text("governance.dual_control.active_admin_count", activeAdmins, amt, unit)
		case knowAdmins && activeAdmins == 1:
			dualStatus = messages.Text("governance.dual_control.configured_single_admin", amt, unit)
		default:
			dualStatus = messages.Text("governance.dual_control.configured_member", amt, unit)
		}
	}

	var roleNames []string
	for _, role := range c.Me.Roles {
		roleNames = append(roleNames, memberRoleLabel(role))
	}
	if len(roleNames) == 0 {
		roleNames = append(roleNames, messages.Text("admin.members.member_role"))
	}
	yourRole := messages.Text("governance.your_role_value", strings.Join(roleNames, ", "), memberStatusLabel(c.Me.Status))

	if len(polLog) > governanceHistoryLimit {
		polLog = polLog[:governanceHistoryLimit]
	}
	recentPolicy := c.ruleRows(polLog, dec)

	var recentRec []adminRecoveryEventRow
	start := 0
	if len(recEvs) > governanceHistoryLimit {
		start = len(recEvs) - governanceHistoryLimit
	}
	for i := len(recEvs) - 1; i >= start; i-- {
		e := recEvs[i]
		by := messages.Text("admin_recovery.by_member")
		switch e.ActorType {
		case domain.ActorOperator:
			by = messages.Text("admin_recovery.by_operator")
		case domain.ActorSystem:
			by = messages.Text("admin_recovery.by_system")
		}
		recentRec = append(recentRec, adminRecoveryEventRow{
			When: c.when(e.OccurredAt),
			Step: recoveryEventStep(e.Action),
			By:   by,
		})
	}

	d := &governanceData{
		NetworkStatus:     netStatus,
		DualControlStatus: dualStatus,
		YourRole:          yourRole,
		PolicyVersion:     strconv.Itoa(c.Net.PolicyVersion),
		IsReviewer:        c.isReviewer() || c.isAdmin(),
		IsAdmin:           c.isAdmin(),
		AdminRequired:     c.Net.AdminRequired,
		RecentPolicy:      recentPolicy,
		RecentRecovery:    recentRec,
	}
	s.render(w, r, c, "governance", http.StatusOK, &page{
		Title: messages.Text("governance.title"),
		D:     d,
	})
}
