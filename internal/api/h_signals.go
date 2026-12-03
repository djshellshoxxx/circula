package api

import (
	"time"

	"github.com/djshellshoxxx/circula/internal/service"
)

// activitySignalDTO is one velocity or reciprocal-pattern signal (SEC-026).
// observed_count counts the events in the window_minutes before raised_at;
// period_start/period_end bound the fixed period in which at most one
// signal per member (or pair) and kind is raised. A resolved signal carries
// the outcome and reason of the reviewer who resolved it.
type activitySignalDTO struct {
	ID              string  `json:"id"`
	Kind            string  `json:"kind"`
	MemberID        string  `json:"member_id"`
	MemberName      string  `json:"member_display_name"`
	OtherMemberID   *string `json:"other_member_id"`
	OtherMemberName *string `json:"other_member_display_name"`
	ObservedCount   int     `json:"observed_count"`
	Threshold       int     `json:"threshold"`
	WindowMinutes   int     `json:"window_minutes"`
	PeriodStart     string  `json:"period_start"`
	PeriodEnd       string  `json:"period_end"`
	RaisedAt        string  `json:"raised_at"`
	Status          string  `json:"status"` // open or resolved
	ResolvedAt      *string `json:"resolved_at"`
	ResolvedBy      *string `json:"resolved_by"`
	ResolvedByName  *string `json:"resolved_by_display_name"`
	Outcome         *string `json:"outcome"` // no-action or action-taken
	ResolutionNote  *string `json:"resolution_reason"`
}

func toActivitySignal(v service.ActivitySignalView) activitySignalDTO {
	d := activitySignalDTO{ID: v.ID, Kind: v.Kind, MemberID: v.MemberID, MemberName: v.MemberName,
		ObservedCount: v.Observed, Threshold: v.Threshold, WindowMinutes: int(v.Window / time.Minute),
		PeriodStart: ts(v.PeriodStart), PeriodEnd: ts(v.PeriodStart.Add(v.Window)), RaisedAt: ts(v.RaisedAt), Status: "open"}
	if !v.Open() {
		d.Status = "resolved"
		d.ResolvedAt, d.ResolvedBy, d.ResolvedByName = strPtr(ts(v.ResolvedAt)), strPtr(v.ResolvedBy), strPtr(v.ResolvedByName)
		d.Outcome, d.ResolutionNote = strPtr(v.Outcome), strPtr(v.ResolutionReason)
	}
	if v.OtherMemberID != "" {
		d.OtherMemberID, d.OtherMemberName = strPtr(v.OtherMemberID), strPtr(v.OtherMemberName)
	}
	return d
}

// activitySignals lists the network's activity signals to its administrators
// and dispute reviewers (SEC-026); the service decides who may read them.
func (s *server) activitySignals(c *reqCtx) error {
	if err := c.only("limit", "cursor", "kind", "status"); err != nil {
		return err
	}
	kind := c.query.Get("kind")
	if kind != "" && kind != "velocity" && kind != "reciprocal" {
		return invalidQuery("kind must be velocity or reciprocal")
	}
	status := c.query.Get("status")
	if status != "" && status != "open" && status != "resolved" {
		return invalidQuery("status must be open or resolved")
	}
	p, err := c.page(kind + "|" + status)
	if err != nil {
		return err
	}
	rows, next, err := collect(c, p, func(pg service.Page) ([]service.ActivitySignalView, error) {
		return s.svc.ListActivitySignals(c.r.Context(), c.actor, c.netID, service.ActivitySignalQuery{Kind: kind, Status: status, Page: pg})
	}, func(v service.ActivitySignalView) string { return v.ID }, nil)
	if err != nil {
		return err
	}
	out := make([]activitySignalDTO, 0, len(rows))
	for _, v := range rows {
		out = append(out, toActivitySignal(v))
	}
	return listOK(c, out, next)
}

// resolveActivitySignal closes a signal with a required outcome and reason
// (SEC-026). Administrators and dispute reviewers the signal does not name may
// resolve it, once; a second resolution is 409.
func (s *server) resolveActivitySignal(c *reqCtx) error {
	var in struct {
		Outcome string `json:"outcome"`
		Reason  string `json:"reason"`
	}
	if err := c.decode(&in); err != nil {
		return err
	}
	v, err := s.svc.ResolveActivitySignal(c.r.Context(), c.actor, c.netID, service.ResolveSignalInput{SignalID: c.r.PathValue("id"),
		Outcome: in.Outcome, Reason: in.Reason, IdempotencyKey: c.idemKey})
	if err != nil {
		return err
	}
	return ok(c, 200, toActivitySignal(*v))
}
