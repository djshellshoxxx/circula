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
	WriteOff       bool   `json:",omitempty"` // GOV-018: write off (part of) a negative balance; see WriteOff
	IdempotencyKey string `json:"-"`
}

// AdjustResult is the outcome of CreateAdjustmentRequest: exactly one field is
// set. Tx when the adjustment was posted at once, Pending when it is waiting
// for a second administrator (SEC-011).
type AdjustResult struct {
	Tx      *domain.Transaction
	Pending *domain.PendingAdjustment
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

// WriteOff writes off all or part of a member's negative balance (GOV-018,
// SEC-011 D14): a credit adjustment of at most the debt, with a mandatory
// reason (Amount 0 means the whole debt; Direction may be left empty). With
// two or more active administrators it is always a request that a second one
// approves, whatever the dual-control threshold; with one it posts at once and
// the audit event says so (DEC-013). It never moves the balance above zero.
func (s *Service) WriteOff(ctx context.Context, actor domain.Actor, netID string, in AdjustInput) (*AdjustResult, error) {
	in.WriteOff = true
	return s.createAdjustment(ctx, actor, netID, in, true)
}

// writeOffReasonPrefix marks the posted transaction so the member's history
// names the write-off.
const writeOffReasonPrefix = "Write-off: "

// looksLikeWriteOff reports a plain adjustment reason that imitates the
// write-off marker, which would make it look like an approved write-off in the
// member's history (trimmed, case-insensitive).
func looksLikeWriteOff(reason string) bool {
	return strings.HasPrefix(strings.ToLower(strings.TrimSpace(reason)), strings.ToLower(strings.TrimSpace(writeOffReasonPrefix)))
}

// prepareWriteOff resolves and checks a write-off against the member's current
// balance: credit only, member in debt, amount within the debt. Amount 0 is
// the whole debt. It runs at proposal and again at approval (SEC-011 D4).
func prepareWriteOff(tx store.Tx, netID string, in AdjustInput) (AdjustInput, error) {
	if in.Direction == "" {
		in.Direction = AdjustCredit
	}
	if in.Direction != AdjustCredit {
		return in, domain.Invalid("direction", "a write-off is a credit")
	}
	if in.Amount < 0 {
		return in, domain.Invalid("amount", "must be a positive amount within the platform maximum")
	}
	if !domain.ValidRecordID(in.MemberID) {
		return in, domain.NotFound("member")
	}
	acc, err := tx.GetAccountByMember(netID, in.MemberID)
	if err != nil {
		return in, domain.NotFound("member")
	}
	debt := -acc.Balance
	if debt <= 0 {
		return in, domain.InvalidState("the member's balance is not negative; there is nothing to write off")
	}
	if in.Amount == 0 {
		in.Amount = debt
	}
	if in.Amount > debt {
		return in, domain.InvalidState("a write-off cannot exceed the member's negative balance")
	}
	return in, nil
}

// auditWriteOff records the dedicated write-off event, which the member sees
// in their own change log. extra says who approved it, or that nobody did.
func (s *Service) auditWriteOff(tx store.Tx, p *principal, t *domain.Transaction, target string, reason string, extra map[string]any) error {
	after := map[string]any{"member": target, "amount": t.Amount, "status": "completed", "write_off": true, "transaction": t.ID}
	for k, v := range extra {
		after[k] = v
	}
	return s.audit(tx, p, auditEntry{Type: domain.ActorAdmin, Action: domain.ActWriteOff, TargetType: "transaction",
		TargetID: t.ID, Reason: reason, Subjects: []string{target}, After: after})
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
			if in.WriteOff {
				if in.RelatedTxID != "" {
					return "", domain.Invalid("related_transaction_id", "a write-off cannot name a related transaction")
				}
				if in, err = prepareWriteOff(tx, netID, in); err != nil {
					return "", err
				}
			} else if looksLikeWriteOff(in.Reason) {
				return "", domain.Invalid("reason", "a reason cannot start with \"Write-off:\"; use the write-off option to write off a negative balance")
			}
			target, err := s.validateAdjustTarget(tx, netID, in.MemberID, in.Amount, in.Direction)
			if err != nil {
				return "", err
			}
			if err := validateAdjustmentRelation(tx, netID, target.ID, in.RelatedTxID); err != nil {
				return "", err
			}
			var needs bool
			var why string
			if in.WriteOff {
				needs, why, err = writeOffNeedsApproval(tx, p.net.ID) // GOV-018, SEC-011 D14
			} else {
				needs, why, err = s.adjustmentNeedsApproval(tx, p, in.Amount) // SEC-011 D1 and option C
			}
			if err != nil {
				return "", err
			}
			if needs {
				if !allowPending {
					return "", errApprovalRequired(why)
				}
				return s.proposeAdjustment(tx, p, target, in)
			}
			if in.WriteOff { // one administrator: DEC-013 single-administrator rule
				t, err := s.postWriteOff(tx, p.net, target, in.Amount, in.Reason, p.memberID(), p.actor.RequestID)
				if err != nil {
					return "", err
				}
				if err := s.audit(tx, p, auditEntry{Type: domain.ActorAdmin, Action: domain.ActAdjustment, TargetType: "transaction",
					TargetID: t.ID, Reason: in.Reason, IdemRef: keyRef(in.IdempotencyKey), Subjects: []string{target.ID},
					After: map[string]any{"member": target.ID, "direction": string(in.Direction), "amount": in.Amount, "status": "completed", "write_off": true}}); err != nil {
					return "", err
				}
				return "t:" + t.ID, s.auditWriteOff(tx, p, t, target.ID, in.Reason, map[string]any{"single_administrator": true})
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
			return &AdjustResult{Tx: t}, err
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
	n, err := tx.CountActiveAdmins(p.net.ID)
	if err != nil {
		return "", err
	}
	if n < 2 {
		return "", domain.InvalidState("dual control is on but the network has no second administrator to approve")
	}
	now := s.now()
	pa := &domain.PendingAdjustment{ID: s.id(), NetworkID: p.net.ID, Proposer: p.memberID(), Target: target.ID,
		Amount: in.Amount, Direction: string(in.Direction), Reason: in.Reason, RelatedTxID: in.RelatedTxID, WriteOff: in.WriteOff, Status: domain.PendingOpen,
		CreatedAt: now, ExpiresAt: now.Add(s.cfg.PendingAdjustmentTTL)}
	if err := tx.InsertPendingAdjustment(pa); err != nil {
		return "", err
	}
	return "p:" + pa.ID, s.audit(tx, p, auditEntry{Type: domain.ActorAdmin, Action: domain.ActAdjustmentPending,
		TargetType: "pending_adjustment", TargetID: pa.ID, Reason: in.Reason, IdemRef: keyRef(in.IdempotencyKey),
		Subjects: []string{target.ID},
		After: map[string]any{"member": target.ID, "direction": in.Direction, "amount": in.Amount, "status": "pending",
			"proposer": pa.Proposer, "expires_at": pa.ExpiresAt.UnixMilli(), "related_transaction_id": pa.RelatedTxID, "write_off": pa.WriteOff}})
}

// writeOffNeedsApproval is the GOV-018 rule: a second administrator is always
// needed when one exists, with or without a dual-control threshold.
func writeOffNeedsApproval(tx store.Tx, netID string) (bool, string, error) {
	n, err := tx.CountActiveAdmins(netID)
	return n >= 2, "a write-off needs a second administrator", err
}

// postWriteOff posts the credit of a write-off and tells the member.
func (s *Service) postWriteOff(tx store.Tx, net *domain.Network, target *domain.Member, amount int64, reason, createdBy, requestID string) (*domain.Transaction, error) {
	return s.postAdjustmentKind(tx, net, target, amount, AdjustCredit, writeOffReasonPrefix+reason, createdBy, requestID, "", true)
}

// postAdjustment is shared by CreateAdjustment and departure settlement.
func (s *Service) postAdjustment(tx store.Tx, net *domain.Network, target *domain.Member, amount int64,
	dir AdjustDirection, reason, createdBy, requestID, relatedID string) (*domain.Transaction, error) {
	return s.postAdjustmentKind(tx, net, target, amount, dir, reason, createdBy, requestID, relatedID, false)
}

func (s *Service) postAdjustmentKind(tx store.Tx, net *domain.Network, target *domain.Member, amount int64,
	dir AdjustDirection, reason, createdBy, requestID, relatedID string, writeOff bool) (*domain.Transaction, error) {
	title, body := "An administrator adjusted your balance", "An administrator posted an adjustment to your account. See your history for the amount."
	kind := NotifAdminAdjust
	if writeOff {
		kind, title, body = NotifAdminWriteOff, "An administrator wrote off part of your negative balance",
			"Your network wrote off all or part of your negative balance. See your history for the amount."
	}
	if err := s.adminNotice(tx, net.ID, target.ID, kind, title, body, "/history"); err != nil {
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
