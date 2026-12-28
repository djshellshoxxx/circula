package service

import (
	"context"
	"strings"

	"github.com/djshellshoxxx/circula/internal/domain"
	store "github.com/djshellshoxxx/circula/internal/repository"
)

// AdjustDirection says which way an adjustment moves the member's balance.
type AdjustDirection string

// Adjustment directions.
const (
	AdjustCredit AdjustDirection = "credit" // member balance goes up; system account down
	AdjustDebit  AdjustDirection = "debit"  // member balance goes down; system account up
)

// AdjustInput is an administrator correction against the system account.
type AdjustInput struct {
	MemberID       string
	Amount         int64 // minor units, > 0
	Direction      AdjustDirection
	Reason         string
	RelatedTxID    string `json:",omitempty"` // omitted preserves existing idempotency fingerprints
	IdempotencyKey string `json:"-"`
}

// AdjustResult is the outcome of CreateAdjustmentRequest: either Tx (when the
// adjustment was posted at once) or Pending (when it is waiting for a second
// administrator, SEC-011) is set. When Tx is set, Balance carries the adjusted
// member's current position read inside the same unit of work (SVC-05).
type AdjustResult struct {
	Tx      *domain.Transaction
	Pending *domain.PendingAdjustment
	Balance *BalanceView `json:"-"`
}

// CreateAdjustment posts one entry on the member and the equal opposite entry
// on the system account, completed on creation (DOM-022, FR-062). Reason is
// mandatory; an administrator cannot adjust their own account (DOM-037); a
// debit that would breach the member's effective limit is refused (LED-5).
//
// When the amount is above the network's dual-control threshold (SEC-011), or
// within it but over the administrator's 24 h rolling cap (SEC-011 option C,
// see dualcontrol_totals.go), this call fails safe with
// domain.CodeApprovalRequired and changes nothing; use
// CreateAdjustmentRequest, which records a pending request instead. An
// administrator only through break-glass is refused (A3-F02, DEC-014).
func (s *Service) CreateAdjustment(ctx context.Context, actor domain.Actor, netID string, in AdjustInput) (*domain.Transaction, error) {
	r, err := s.createAdjustment(ctx, actor, netID, in, false)
	if err != nil {
		return nil, err
	}
	if r.Tx == nil {
		// Idempotent replay of a key first used by CreateAdjustmentRequest above
		// the threshold resolves to the pending request. Fail safe as the first
		// call does instead of returning (nil, nil) as if something had posted.
		return nil, domain.Errf(domain.CodeApprovalRequired, "amounts above the dual-control threshold need a second administrator")
	}
	return r.Tx, nil
}

// CreateAdjustmentRequest is CreateAdjustment with dual control (SEC-011): at or
// below the threshold (or when it is disabled) the adjustment posts at once,
// unless it would take the administrator over the rolling cap (option C);
// otherwise a pending request and an adjustment.pending audit event are
// recorded and nothing is posted until another administrator approves it.
func (s *Service) CreateAdjustmentRequest(ctx context.Context, actor domain.Actor, netID string, in AdjustInput) (*AdjustResult, error) {
	return s.createAdjustment(ctx, actor, netID, in, true)
}

// validateAdjustTarget checks the rules shared by proposal and approval.
func (s *Service) validateAdjustTarget(tx store.Tx, netID, memberID string, amount int64, dir AdjustDirection) (*domain.Member, error) {
	if amount <= 0 || amount > domain.MaxPolicyAmount {
		return nil, domain.Invalid("amount", "must be a positive amount within the platform maximum")
	}
	if dir != AdjustCredit && dir != AdjustDebit {
		return nil, domain.Invalid("direction", "must be credit or debit")
	}
	if !domain.ValidRecordID(memberID) {
		return nil, domain.NotFound("member")
	}
	target, err := tx.GetMember(netID, memberID)
	if err != nil {
		return nil, domain.NotFound("member")
	}
	if target.Status != domain.MemberActive && target.Status != domain.MemberSuspended {
		return nil, domain.InvalidState("member is %s", target.Status)
	}
	return target, nil
}

// validateAdjustmentRelation keeps optional context within the adjusted member's
// own posted history. A relation never authorizes access to another member's trade.
func validateAdjustmentRelation(tx store.Tx, netID, memberID, relatedID string) error {
	if relatedID == "" {
		return nil
	}
	if !domain.ValidRecordID(relatedID) {
		return domain.Invalid("related_transaction_id", "choose a posted transaction involving the adjusted member")
	}
	related, err := tx.GetTransaction(netID, relatedID)
	if err != nil || !related.IsPosted() || !related.IsParty(memberID) {
		return domain.Invalid("related_transaction_id", "choose a posted transaction involving the adjusted member")
	}
	return nil
}

func (s *Service) createAdjustment(ctx context.Context, actor domain.Actor, netID string, in AdjustInput, allowPending bool) (*AdjustResult, error) {
	var out *AdjustResult
	err := s.update(ctx, func(tx store.Tx) error {
		p, err := s.open(tx, actor, netID, domain.ScopeWrite)
		if err != nil {
			return err
		}
		if err := p.requireAdmin(); err != nil {
			return err
		}
		if err := p.requireLasting(); err != nil { // A3-F02, DEC-014: break-glass moves no value
			return err
		}
		var target *domain.Member
		out, err = idempotent(s, tx, netID, actor, "adjustment.create", in.IdempotencyKey, in, func() (string, error) {
			if err := p.requireNetworkActive(); err != nil {
				return "", err
			}
			if err := p.notSelf(in.MemberID); err != nil {
				return "", err
			}
			if err := requireReason(in.Reason); err != nil {
				return "", err
			}
			var err error
			target, err = s.validateAdjustTarget(tx, netID, in.MemberID, in.Amount, in.Direction)
			if err != nil {
				return "", err
			}
			if err := validateAdjustmentRelation(tx, netID, target.ID, in.RelatedTxID); err != nil {
				return "", err
			}
			needs, why, err := s.adjustmentNeedsApproval(tx, p, in.Amount) // SEC-011 D1 and option C
			if err != nil {
				return "", err
			}
			if needs {
				if !allowPending {
					return "", errApprovalRequired(why)
				}
				return s.proposeAdjustment(tx, p, target, in)
			}
			t, err := s.postAdjustment(tx, p.net, target, in.Amount, in.Direction, in.Reason, p.memberID(), p.actor.RequestID, in.RelatedTxID)
			if err != nil {
				return "", err
			}
			return "t:" + t.ID, s.audit(tx, p, auditEntry{Type: domain.ActorAdmin, Action: domain.ActAdjustment, TargetType: "transaction",
				TargetID: t.ID, Reason: in.Reason, IdemRef: keyRef(in.IdempotencyKey), Subjects: []string{target.ID},
				After: map[string]any{"member": target.ID, "direction": string(in.Direction), "amount": in.Amount, "status": "completed", "related_transaction_id": in.RelatedTxID}})
		}, func(ref string) (*AdjustResult, error) {
			if id, ok := strings.CutPrefix(ref, "p:"); ok {
				pa, err := tx.GetPendingAdjustment(netID, id)
				return &AdjustResult{Pending: pa}, err
			}
			t, err := tx.GetTransaction(netID, strings.TrimPrefix(ref, "t:"))
			if err != nil {
				return nil, err
			}
			var bal *BalanceView
			if t != nil {
				if target == nil {
					if target, err = tx.GetMember(netID, in.MemberID); err != nil {
						return nil, err
					}
				}
				if bal, err = s.balanceView(tx, p.net, target); err != nil {
					return nil, err
				}
			}
			return &AdjustResult{Tx: t, Balance: bal}, nil
		})
		return err
	})
	return out, err
}

// proposeAdjustment records the pending request (SEC-011). With fewer than two
// active administrators no approver can exist, so it refuses rather than park
// a request nobody can decide.
func (s *Service) proposeAdjustment(tx store.Tx, p *principal, target *domain.Member, in AdjustInput) (string, error) {
	if p.member == nil {
		return "", domain.Forbidden("a member administrator is required to propose an adjustment")
	}
	n, err := tx.CountActiveAdmins(p.net.ID, s.now())
	if err != nil {
		return "", err
	}
	if n < 2 {
		return "", domain.InvalidState("dual control is on but the network has no second administrator to approve")
	}
	now := s.now()
	pa := &domain.PendingAdjustment{ID: s.id(), NetworkID: p.net.ID, Proposer: p.memberID(), Target: target.ID,
		Amount: in.Amount, Direction: string(in.Direction), Reason: in.Reason, RelatedTxID: in.RelatedTxID, Status: domain.PendingOpen,
		CreatedAt: now, ExpiresAt: now.Add(s.cfg.PendingAdjustmentTTL)}
	if err := tx.InsertPendingAdjustment(pa); err != nil {
		return "", err
	}
	return "p:" + pa.ID, s.audit(tx, p, auditEntry{Type: domain.ActorAdmin, Action: domain.ActAdjustmentPending,
		TargetType: "pending_adjustment", TargetID: pa.ID, Reason: in.Reason, IdemRef: keyRef(in.IdempotencyKey),
		Subjects: []string{target.ID},
		After: map[string]any{"member": target.ID, "direction": in.Direction, "amount": in.Amount, "status": "pending",
			"proposer": pa.Proposer, "expires_at": pa.ExpiresAt.UnixMilli(), "related_transaction_id": pa.RelatedTxID}})
}

// postAdjustment is shared by CreateAdjustment and departure settlement.
func (s *Service) postAdjustment(tx store.Tx, net *domain.Network, target *domain.Member, amount int64,
	dir AdjustDirection, reason, createdBy, requestID, relatedID string) (*domain.Transaction, error) {

	if err := s.adminNotice(tx, net.ID, target.ID, NotifAdminAdjust, "An administrator adjusted your balance",
		"An administrator posted an adjustment to your account. See your history for the amount.", "/history"); err != nil {
		return nil, err
	}
	sys, err := tx.GetSystemAccount(net.ID)
	if err != nil {
		return nil, err
	}
	acc, err := tx.GetAccountByMember(net.ID, target.ID)
	if err != nil {
		return nil, err
	}
	payer, payee := sys.ID, acc.ID
	if dir == AdjustDebit {
		payer, payee = acc.ID, sys.ID
	}
	t, err := s.newInternalTx(tx, net, domain.KindAdjustment, payer, payee, amount, reason, createdBy, "", relatedID)
	if err != nil {
		return nil, err
	}
	if err := s.postTx(tx, net, t, createdBy, requestID); err != nil {
		return nil, err
	}
	return t, nil
}

// postSignupGrant posts the network's sign-up grant to a newly active member
// (DOM-027). It is a no-op when the grant is disabled. The amount is at most
// the platform cap (SEC-032, Config.MaxSignupGrant), also for a grant stored
// before the operator lowered the cap; with a cap of zero nothing is posted.
// Grants are system actions; the audit event names the system as actor.
func (s *Service) postSignupGrant(tx store.Tx, net *domain.Network, m *domain.Member, requestID string) error {
	amt := min(net.Policy.SignupGrant, s.cfg.MaxSignupGrant)
	if amt <= 0 {
		return nil
	}
	sys, err := tx.GetSystemAccount(net.ID)
	if err != nil {
		return err
	}
	acc, err := tx.GetAccountByMember(net.ID, m.ID)
	if err != nil {
		return err
	}
	t, err := s.newInternalTx(tx, net, domain.KindGrant, sys.ID, acc.ID, amt, "sign-up grant", "", "", "")
	if err != nil {
		return err
	}
	if err := s.postTx(tx, net, t, "", requestID); err != nil {
		return err
	}
	return s.emit(tx, net.ID, "", requestID, auditEntry{Type: domain.ActorSystem, Action: domain.ActGrant,
		TargetType: "transaction", TargetID: t.ID, Reason: "sign-up grant", Subjects: []string{m.ID},
		After: map[string]any{"member": m.ID, "amount": amt, "status": "completed"}})
}
