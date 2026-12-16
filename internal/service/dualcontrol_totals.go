package service

import (
	"time"

	"github.com/djshellshoxxx/circula/internal/domain"
	store "github.com/djshellshoxxx/circula/internal/repository"
)

// Dual control on running totals (SEC-011 owner decision, accepted
// 2026-12-03: options C, A.1 and B.1). Every rule here inherits the SEC-011
// activation rule D6 through dualControlActive: with no threshold, or with
// fewer than two active administrators, nothing changes.
// See docs/specs/addenda/SEC-011-owner-decision.md.

// rollingCapWindow is the period of option C. An adjustment posted at T counts
// while now is before T + 24h.
const rollingCapWindow = 24 * time.Hour

// dualControlActive is the D6 activation rule: a threshold is set and a second
// active administrator exists who could approve.
func dualControlActive(tx store.Tx, net *domain.Network, now time.Time) (bool, error) {
	if net.Policy.DualControlThreshold <= 0 {
		return false, nil
	}
	n, err := tx.CountActiveAdmins(net.ID, now)
	return n >= 2, err
}

func errApprovalRequired(msg string) error {
	return domain.Errf(domain.CodeApprovalRequired, "%s", msg)
}

// overRollingCap reports whether amount plus what the calling administrator
// moved alone in the last 24 h (direct adjustments and reversals of
// adjustments, absolute amounts) exceeds 1 x threshold (option C). It applies
// to member administrators only; postings approved by a second administrator
// do not count.
func (s *Service) overRollingCap(tx store.Tx, p *principal, amount int64) (bool, error) {
	if p.member == nil {
		return false, nil
	}
	active, err := dualControlActive(tx, p.net, s.now())
	if err != nil || !active {
		return false, err
	}
	th := p.net.Policy.DualControlThreshold
	if amount > th {
		return true, nil
	}
	sum, err := tx.SumDirectAdjustments(p.net.ID, p.member.ID, s.now().Add(-rollingCapWindow))
	if err != nil {
		return false, err
	}
	return sum > th-amount, nil // amount <= th here, so th-amount cannot overflow
}

// adjustmentNeedsApproval decides whether a new adjustment goes through the
// pending flow: above the threshold (D1, regardless of D6 as before), or
// within it but over the administrator's rolling cap (option C).
func (s *Service) adjustmentNeedsApproval(tx store.Tx, p *principal, amount int64) (bool, string, error) {
	if th := p.net.Policy.DualControlThreshold; th > 0 && amount > th {
		return true, "amounts above the dual-control threshold need a second administrator", nil
	}
	over, err := s.overRollingCap(tx, p, amount)
	if err != nil || !over {
		return false, "", err
	}
	return true, "amounts above the dual-control threshold need a second administrator: with this adjustment your adjustments of the last 24 hours exceed it", nil
}

// checkAdjustmentReversal applies options A.1 and C to an administrative
// reversal of an adjustment. A reversal larger than the threshold is refused
// with approval-required: post the opposite adjustment as a request instead
// (the audit reason carries the link). A smaller one counts toward, and is
// checked against, the administrator's rolling cap. Only an amount that
// reverse would accept is checked, so invalid amounts keep their own error.
func (s *Service) checkAdjustmentReversal(tx store.Tx, p *principal, orig *domain.Transaction, amount int64) error {
	if orig.Kind != domain.KindAdjustment || amount <= 0 || amount > orig.Amount-orig.ReversedTotal {
		return nil
	}
	active, err := dualControlActive(tx, p.net, s.now())
	if err != nil || !active {
		return err
	}
	if amount > p.net.Policy.DualControlThreshold {
		return errApprovalRequired("reversing more than the dual-control threshold of an adjustment needs a second administrator: post the opposite adjustment as a request instead")
	}
	over, err := s.overRollingCap(tx, p, amount)
	if err != nil {
		return err
	}
	if over {
		return errApprovalRequired("with this reversal your adjustments and adjustment reversals of the last 24 hours exceed the dual-control threshold: post the opposite adjustment as a request instead")
	}
	return nil
}

// checkLimitRaise applies option B.1: an administrator may not raise a member's
// credit limit, the network default limit or the sign-up grant by more than
// the threshold in one step. The operator command named in the error can.
// Lowering is never capped. System actors (the operator commands) pass.
func checkLimitRaise(tx store.Tx, p *principal, now time.Time, what, command string, before, after int64) error {
	if p.actor.System || after <= before {
		return nil
	}
	active, err := dualControlActive(tx, p.net, now)
	if err != nil || !active {
		return err
	}
	if after-before > p.net.Policy.DualControlThreshold {
		return errApprovalRequired("raising " + what + " by more than the dual-control threshold in one step needs the platform operator (" + command + ")")
	}
	return nil
}

// checkPolicyRaise applies option B.1 to a policy change: the default credit
// limit and the sign-up grant, against the policy in force.
func checkPolicyRaise(tx store.Tx, p *principal, now time.Time, nw domain.Policy) error {
	old := p.net.Policy
	if err := checkLimitRaise(tx, p, now, "the default credit limit", "circula network-limits", old.DefaultCreditLimit, nw.DefaultCreditLimit); err != nil {
		return err
	}
	return checkLimitRaise(tx, p, now, "the sign-up grant", "circula network-limits", old.SignupGrant, nw.SignupGrant)
}
