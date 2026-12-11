package service

import (
	"context"
	"strings"
	"time"

	"github.com/djshellshoxxx/circula/internal/domain"
	store "github.com/djshellshoxxx/circula/internal/repository"
)

// Operator limit raises (SEC-011 option B.1, accepted 2026-12-03). Raising a
// member's credit limit, the network default limit or the sign-up grant by
// more than the dual-control threshold in one step is refused for
// administrators (checkLimitRaise); these are the operator paths that do it.
// They follow OperatorSetDualControl: System actor, mandatory reason, a live
// break-glass session of the network (A3-04), audit at platform and network
// scope as the platform operator.

// OperatorCreditLimitInput sets one member's credit-limit override.
type OperatorCreditLimitInput struct {
	Network   string // slug or id
	SessionID string // optional explicit live break-glass session id
	Login     string // login of the member
	Limit     int64  // minor units, the new override
	ExpiresAt *time.Time
	Reason    string
}

// OperatorNetworkLimitsInput raises the network default credit limit, the
// sign-up grant, or both. Nil leaves a value unchanged.
type OperatorNetworkLimitsInput struct {
	Network              string // slug or id
	SessionID            string // optional explicit live break-glass session id
	DefaultCreditLimit   *int64
	SignupGrant          *int64
	ConfirmOpenGrantRisk bool // SEC-032, as PolicyChange.ConfirmOpenGrantRisk
	Reason               string
}

// OperatorSetCreditLimit sets a member's credit-limit override for the operator
// CLI (`circula credit-limit`). The member is told (SEC-012).
func (s *Service) OperatorSetCreditLimit(ctx context.Context, actor domain.Actor, in OperatorCreditLimitInput) error {
	if err := requireSystem(actor); err != nil {
		return err
	}
	opLabel, err := optionalOperatorLabel(actor)
	if err != nil {
		return err
	}
	if err := requireReason(in.Reason); err != nil {
		return err
	}
	reason := strings.TrimSpace(in.Reason)
	return s.update(ctx, func(tx store.Tx) error {
		net, bg, err := s.operatorNetwork(tx, actor, in.Network, in.SessionID)
		if err != nil {
			return err
		}
		p, err := s.open(tx, actor, net.ID, domain.ScopeWrite) // lifecycle and freeze, as for administrators
		if err != nil {
			return err
		}
		m, err := memberByLogin(tx, net.ID, in.Login)
		if err != nil {
			return err
		}
		lim := in.Limit
		set := SetLimitInput{MemberID: m.ID, Limit: &lim, ExpiresAt: in.ExpiresAt, Reason: reason}
		ch, err := s.planCreditLimit(tx, p.net, m, set)
		if err != nil {
			return err
		}
		if err := s.applyCreditLimit(tx, p.net, m, ch, set, "The platform operator"); err != nil {
			return err
		}
		entry := ch.audit(domain.ActorOperator, m, set)
		entry.After, err = attachBreakGlassAttribution(tx, bg, opLabel, true, entry.After)
		if err != nil {
			return err
		}
		return s.auditBreakGlass(tx, actor, net.ID, entry)
	})
}

// OperatorSetNetworkLimits changes the default credit limit and/or the sign-up
// grant for the operator CLI (`circula network-limits`). It is a raise command:
// lowering the default limit is adverse (GOV-003) and goes through the
// administrators' policy change with its notice period. The change applies at
// once as a new policy version; while a policy change is scheduled it is
// refused, as for administrators.
func (s *Service) OperatorSetNetworkLimits(ctx context.Context, actor domain.Actor, in OperatorNetworkLimitsInput) error {
	if err := requireSystem(actor); err != nil {
		return err
	}
	opLabel, err := optionalOperatorLabel(actor)
	if err != nil {
		return err
	}
	if err := requireReason(in.Reason); err != nil {
		return err
	}
	if in.DefaultCreditLimit == nil && in.SignupGrant == nil {
		return domain.Invalid("limits", "give a default credit limit, a sign-up grant or both")
	}
	reason := strings.TrimSpace(in.Reason)
	return s.update(ctx, func(tx store.Tx) error {
		net, bg, err := s.operatorNetwork(tx, actor, in.Network, in.SessionID)
		if err != nil {
			return err
		}
		p, err := s.open(tx, actor, net.ID, domain.ScopeWrite)
		if err != nil {
			return err
		}
		if p.net.Status == domain.NetworkClosed {
			return domain.InvalidState("network is closed")
		}
		old, pol := p.net.Policy, p.net.Policy
		if in.DefaultCreditLimit != nil {
			pol.DefaultCreditLimit = *in.DefaultCreditLimit
		}
		if in.SignupGrant != nil {
			pol.SignupGrant = *in.SignupGrant
		}
		if err := pol.Validate(); err != nil {
			return err
		}
		if domain.Adverse(old, pol) {
			return domain.Invalid("default_credit_limit", "this command only raises; lower the default limit through the network policy (GOV-003 notice)")
		}
		riskConfirmed, err := s.checkGrantPolicy(&old, pol, in.ConfirmOpenGrantRisk)
		if err != nil {
			return err
		}
		v, err := nextImmediatePolicyVersion(tx, p.net)
		if err != nil {
			return err
		}
		if err := tx.AppendPolicy(net.ID, v, pol, "", "operator: "+reason, s.now()); err != nil {
			return err
		}
		after, err := attachBreakGlassAttribution(tx, bg, opLabel, true, policyDiff(old, pol, false))
		if err != nil {
			return err
		}
		if err := s.auditBreakGlass(tx, actor, net.ID, auditEntry{Action: domain.ActPolicyChanged, TargetType: "policy",
			TargetID: net.ID, Reason: reason, Before: policyDiff(old, pol, true), After: after}); err != nil {
			return err
		}
		if riskConfirmed {
			riskEntry := grantRiskAudit(net.ID, pol, reason)
			riskEntry.After, err = attachBreakGlassAttribution(tx, bg, opLabel, true, riskEntry.After)
			if err != nil {
				return err
			}
			return s.auditBreakGlass(tx, actor, net.ID, riskEntry)
		}
		return nil
	})
}

// nextImmediatePolicyVersion is the version of a change that applies at once.
// A stored version above the one in force is a scheduled change: refuse, as
// UpdatePolicy does, rather than silently supersede it.
func nextImmediatePolicyVersion(tx store.Tx, net *domain.Network) (int, error) {
	g, ok := tx.(store.GovRepo)
	if !ok {
		return net.PolicyVersion + 1, nil
	}
	latest, err := g.LatestPolicyVersion(net.ID)
	if err != nil {
		return 0, err
	}
	if latest > net.PolicyVersion {
		return 0, domain.InvalidState("a policy change is already scheduled; cancel it before making another")
	}
	return latest + 1, nil
}

// memberByLogin resolves an operator-named member of the network.
func memberByLogin(tx store.Tx, netID, login string) (*domain.Member, error) {
	person, _, err := tx.GetPersonByLogin(normalizeLogin(login))
	if err != nil {
		return nil, domain.NotFound("member")
	}
	m, err := tx.GetMemberByPerson(netID, person.ID)
	if err != nil {
		return nil, domain.NotFound("member")
	}
	return m, nil
}
