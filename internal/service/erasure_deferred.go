package service

import (
	"context"
	"errors"

	"github.com/djshellshoxxx/circula/internal/domain"
	store "github.com/djshellshoxxx/circula/internal/repository"
)

// Deferred erasure (SEC-018, addendum decision 11). A member's erasure refused
// only because a live dispute involves them is not dropped: it is recorded in
// erasure_deferrals, with an audit event and a notice to the requester, and
// runs later through ProcessDeferredErasures (the operator CLI). Dispute
// resolution does not run erasure itself.

// NotifErasureDeferred is the inbox kind of the notice sent when a request is deferred.
const NotifErasureDeferred = "erasure.deferred"

// The notice is fixed text: no name, reason or statement is in it.
const (
	erasureDeferredTitle = "Erasure will run when the dispute is closed"
	erasureDeferredBody  = "An erasure request for a member of this network is recorded. An open dispute blocks it, " +
		"so the erasure runs when the dispute is closed. Nothing has been erased yet; balances and the ledger are not affected."
)

// deferredProcessReason is the reason written to member.anonymised when a deferral runs.
const deferredProcessReason = "deferred erasure: the open dispute is closed"

// erasureDeferralRequest is a refused erasure whose blocker includes a live dispute.
type erasureDeferralRequest struct {
	memberID, personID string
	self               bool
	blockers           []string
}

// DeferredErasureReport counts what ProcessDeferredErasures did. It holds no personal data.
type DeferredErasureReport struct {
	Processed int // erased, and the deferral marked done
	Blocked   int // still blocked: left deferred
}

// recordErasureDeferral writes the deferral, its audit event and the notice in
// one unit. A member who already has a pending deferral gets nothing new.
func (s *Service) recordErasureDeferral(ctx context.Context, actor domain.Actor, netID string, req *erasureDeferralRequest) error {
	return s.update(ctx, func(tx store.Tx) error {
		p, err := s.open(tx, actor, netID, domain.ScopeWrite)
		if err != nil {
			return err
		}
		// Re-check live state inside the write transaction so a concurrent
		// erasure, status change, or dispute resolution between anonymise's
		// rollback and this transaction cannot leave a stranded deferral.
		if done, err := tx.GetErasure(netID, req.memberID); err != nil {
			return err
		} else if done != nil {
			return nil
		}
		target, err := tx.GetMember(netID, req.memberID)
		if err != nil {
			return domain.NotFound("member")
		}
		if target.Status != domain.MemberDeparted {
			return nil
		}
		txBlockers, disputeBlockers, err := erasureBlockers(tx, netID, req.memberID)
		if err != nil {
			return err
		}
		if len(disputeBlockers) == 0 {
			return nil
		}
		liveBlockers := append(txBlockers, disputeBlockers...)
		pending, err := tx.GetPendingErasureDeferral(netID, req.memberID)
		if err != nil {
			return err
		}
		if pending != nil {
			// A member's own request upgrades an administrator's or operator's
			// pending deferral to self semantics; nothing else changes it.
			if !req.self || pending.RequestedBy == domain.DeferralRequestedBySelf {
				return nil
			}
			if err := tx.SupersedeErasureDeferral(pending.ID, s.now()); err != nil {
				return err
			}
			if err := s.audit(tx, p, auditEntry{Type: p.actorType(domain.ActorMember), Action: domain.ActErasureDeferralSuperseded,
				TargetType: "member", TargetID: req.memberID, Subjects: []string{req.memberID},
				After: map[string]any{"requested_by": domain.DeferralRequestedBySelf, "superseded": pending.RequestedBy}}); err != nil {
				return err
			}
			return s.notify(tx, netID, req.memberID, NotifErasureDeferred, erasureDeferredTitle, erasureDeferredBody, "", "")
		}
		kind := domain.DeferralRequestedByAdmin
		at := domain.ActorAdmin
		switch {
		case req.self:
			kind, at = domain.DeferralRequestedBySelf, domain.ActorMember
		case p.actor.System:
			// The operator CLI keeps its own kind: its deferral erases the login
			// when processed, as a direct operator erasure does.
			kind, at = domain.DeferralRequestedBySystem, domain.ActorSystem
		}
		now := s.now()
		if err := tx.InsertErasureDeferral(&domain.ErasureDeferral{ID: s.id(), NetworkID: netID, MemberID: req.memberID,
			PersonID: req.personID, RequestedAt: now, ReasonCode: domain.DeferralOpenDispute, RequestedBy: kind}); err != nil {
			return err
		}
		if err := s.audit(tx, p, auditEntry{Type: p.actorType(at), Action: domain.ActErasureDeferred, TargetType: "member",
			TargetID: req.memberID, Subjects: []string{req.memberID},
			After: map[string]any{"reason_code": domain.DeferralOpenDispute, "requested_by": kind, "blockers": len(liveBlockers)}}); err != nil {
			return err
		}
		// The requester is told. A System requester (operator CLI) has no member,
		// so the data subject is told instead.
		recipient := req.memberID
		if p.member != nil {
			recipient = p.member.ID
		}
		return s.notify(tx, netID, recipient, NotifErasureDeferred, erasureDeferredTitle, erasureDeferredBody, "", "")
	})
}

// ProcessDeferredErasures runs every pending deferred erasure again, through
// the same checks as a direct erasure. Those still blocked stay deferred; the
// others are erased and their deferral marked done. Idempotent: a re-run with
// nothing pending changes nothing. A failure on one network does not stop the
// others; the errors are joined and the call can be repeated.
func (s *Service) ProcessDeferredErasures(ctx context.Context) (*DeferredErasureReport, error) {
	var pending []domain.ErasureDeferral
	if err := s.view(ctx, func(tx store.Tx) error {
		var err error
		pending, err = tx.ListPendingErasureDeferrals()
		return err
	}); err != nil {
		return nil, err
	}
	rep := &DeferredErasureReport{}
	var errs []error
	actor := domain.SystemActor("deferred-erasure")
	for _, d := range pending {
		_, err := s.anonymise(ctx, actor, d.NetworkID, d.MemberID, deferredProcessReason, erasureMode{processing: true})
		var de *domain.Error
		switch {
		case err == nil:
			rep.Processed++
		case errors.As(err, &de) && de.Code == domain.CodeBlocked:
			rep.Blocked++
		default:
			errs = append(errs, err)
		}
	}
	return rep, errors.Join(errs...)
}
