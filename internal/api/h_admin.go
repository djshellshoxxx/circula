package api

import (
	"errors"
	"strings"

	"github.com/djshellshoxxx/circula/internal/domain"
	"github.com/djshellshoxxx/circula/internal/service"
)

func (s *server) adminReverse(c *reqCtx) error { // API-056
	var in struct {
		Reason      string  `json:"reason"`
		AmountMinor *string `json:"amount_minor"`
	}
	if err := c.decode(&in); err != nil {
		return err
	}
	var amt int64
	if in.AmountMinor != nil {
		var err error
		if amt, err = parseMinor("amount_minor", *in.AmountMinor, false); err != nil {
			return err
		}
	}
	t, err := s.svc.ReverseTransaction(c.r.Context(), c.actor, c.netID, service.ReverseInput{TxID: c.r.PathValue("id"),
		Amount: amt, Reason: in.Reason, IdempotencyKey: c.idemKey})
	if err != nil {
		return s.txActionError(c, c.r.PathValue("id"), err)
	}
	c.w.Header().Set("Location", v1+"/transactions/"+t.ID)
	return ok(c, 201, toTx(t, c.member.ID))
}

func (s *server) adminAdjust(c *reqCtx) error { // API-057
	var in struct {
		MemberID    string `json:"member_id"`
		RelatedTxID string `json:"related_transaction_id"`
		Direction   string `json:"direction"`
		AmountMinor string `json:"amount_minor"`
		Reason      string `json:"reason"`
		WriteOff    bool   `json:"write_off"` // GOV-018
	}
	if err := c.decode(&in); err != nil {
		return err
	}
	amt, err := parseMinor("amount_minor", in.AmountMinor, false)
	if err != nil {
		return err
	}
	res, err := s.svc.CreateAdjustmentRequest(c.r.Context(), c.actor, c.netID, service.AdjustInput{MemberID: in.MemberID,
		Amount: amt, Direction: service.AdjustDirection(in.Direction), Reason: in.Reason, RelatedTxID: in.RelatedTxID,
		WriteOff: in.WriteOff, IdempotencyKey: c.idemKey})
	if err != nil {
		return err
	}
	if res.Pending != nil { // SEC-011: above the dual-control threshold; nothing posted yet
		c.w.Header().Set("Location", v1+"/admin/adjustments/"+res.Pending.ID)
		return ok(c, 202, toPending(res.Pending))
	}
	c.w.Header().Set("Location", v1+"/transactions/"+res.Tx.ID)
	return ok(c, 201, toTx(res.Tx, c.member.ID))
}

func (s *server) adminListMembers(c *reqCtx) error { // API-059
	if err := c.only("limit", "cursor", "status", "inactive"); err != nil {
		return err
	}
	var sts []domain.MemberStatus
	if v := c.query.Get("status"); v != "" {
		switch st := domain.MemberStatus(v); st {
		case domain.MemberPending, domain.MemberActive, domain.MemberSuspended, domain.MemberDeparted:
			sts = []domain.MemberStatus{st}
		default:
			return invalidQuery("unknown status")
		}
	}
	p, err := c.page(c.query.Get("status") + "|" + c.query.Get("inactive"))
	if err != nil {
		return err
	}
	inactive := c.query.Get("inactive") == "true" // GOV-012: members the inactivity rule flags
	if v := c.query.Get("inactive"); v != "" && v != "true" && v != "false" {
		return invalidQuery("inactive must be true or false")
	}
	if inactive && c.query.Get("status") != "" {
		return invalidQuery("inactive cannot be combined with status")
	}
	rows, next, err := collect(c, p, func(pg service.Page) ([]*domain.Member, error) {
		if inactive {
			return s.svc.ListInactiveMembers(c.r.Context(), c.actor, c.netID, pg)
		}
		return s.svc.AdminListMembers(c.r.Context(), c.actor, c.netID, sts, pg)
	}, func(m *domain.Member) string { return m.ID }, nil)
	if err != nil {
		return err
	}
	out := make([]adminMemberDTO, 0, len(rows))
	for _, m := range rows {
		out = append(out, toAdminMember(m))
	}
	return listOK(c, out, next)
}

// adminMember reads one member of any status (admin view).
func (s *server) adminMember(c *reqCtx, id string) (*domain.Member, error) {
	return s.svc.GetMember(c.r.Context(), c.actor, c.netID, id)
}

func (s *server) memberAction(action string) handlerFunc { // API-059
	return func(c *reqCtx) error {
		var in struct {
			Reason string `json:"reason"`
		}
		// remove takes a listed reason code and an optional matter (GOV-011);
		// the other actions keep refusing those fields as unknown.
		var rm struct {
			Reason        string `json:"reason"`
			ReasonCode    string `json:"reason_code"`
			TransactionID string `json:"transaction_id"`
		}
		dst := any(&in)
		if action == "remove" {
			dst = &rm
		}
		if err := c.decodeOptional(dst); err != nil {
			return err
		}
		id, ctx := c.r.PathValue("id"), c.r.Context()
		current, err := s.svc.AdminGetMember(ctx, c.actor, c.netID, id)
		// The existing removal command treats the caller's own membership
		// as voluntary departure, independently of administrator authority.
		if action == "remove" && c.member.ID == id {
			current, err = s.svc.GetMember(ctx, c.actor, c.netID, id)
		}
		if err != nil {
			return err
		}
		if err := c.requireIfMatch(memberETag(current)); err != nil {
			return err
		}
		expected := service.MemberRevision(current)
		for _, tag := range strings.Split(c.r.Header.Get("If-Match"), ",") {
			if strings.TrimSpace(tag) == "*" {
				expected = ""
				break
			}
		}
		update := service.MembershipUpdate{MemberID: id, Reason: in.Reason, ExpectedRevision: expected}
		var m *domain.Member
		switch action {
		case "approve":
			m, err = s.svc.DecideMembership(ctx, c.actor, c.netID, update, true)
		case "deny":
			m, err = s.svc.DecideMembership(ctx, c.actor, c.netID, update, false)
		case "suspend":
			m, err = s.svc.UpdateMemberStatus(ctx, c.actor, c.netID, update, domain.MemberSuspended)
		case "reinstate":
			m, err = s.svc.UpdateMemberStatus(ctx, c.actor, c.netID, update, domain.MemberActive)
		case "remove":
			m, err = s.svc.DepartMember(ctx, c.actor, c.netID, service.DepartInput{MemberID: id, ReasonCode: rm.ReasonCode,
				Reason: rm.Reason, MatterTxID: rm.TransactionID, ExpectedRevision: expected})
		}
		if errors.Is(err, service.ErrMemberChanged) {
			return &apiError{status: 412, code: "precondition-failed", detail: "If-Match does not match the current version"}
		}
		if err != nil {
			return err
		}
		if m == nil {
			if m, err = s.adminMember(c, id); err != nil {
				return err
			}
		}
		c.w.Header().Set("ETag", memberETag(m))
		return ok(c, 200, toAdminMember(m))
	}
}

func (s *server) roleAction(grant bool) handlerFunc { // extension: reviewer/admin roles
	return func(c *reqCtx) error {
		role := domain.Role(c.r.PathValue("role"))
		if role != domain.RoleAdmin && role != domain.RoleReviewer {
			return notFoundErr()
		}
		var err error
		if grant {
			err = s.svc.AssignRole(c.r.Context(), c.actor, c.netID, c.r.PathValue("id"), role)
		} else {
			err = s.svc.RevokeRole(c.r.Context(), c.actor, c.netID, c.r.PathValue("id"), role)
		}
		if err != nil {
			return err
		}
		m, err := s.adminMember(c, c.r.PathValue("id"))
		if err != nil {
			return err
		}
		c.w.Header().Set("ETag", memberETag(m))
		return ok(c, 200, toAdminMember(m))
	}
}
