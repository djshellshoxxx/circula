package service

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/djshellshoxxx/circula/internal/domain"
	store "github.com/djshellshoxxx/circula/internal/repository"
)

// Notification kinds for delegated authority lifecycle (SEC-012).
const (
	NotifDelegationGranted = "delegation.granted"
	NotifDelegationRevoked = "delegation.revoked"
	NotifDelegationExpired = "delegation.expired"
)

// GrantDelegationInput grants one narrow, time-limited, revocable scope to
// an active member. Delegations never grant RoleAdmin or lasting admin powers.
type GrantDelegationInput struct {
	GranteeMemberID string
	Scope           domain.DelegatedScope
	Reason          string
	TTL             time.Duration // zero selects 7d; bounded 1h..30d
}

// GrantDelegation creates a narrowly scoped, time-limited delegation. Only a
// lasting active network administrator (never a break-glass admin, GOV-021
// temporary admin, System actor, or delegate) may grant a delegation.
func (s *Service) GrantDelegation(ctx context.Context, actor domain.Actor, netID string, in GrantDelegationInput) (*domain.AuthorityDelegation, error) {
	if !in.Scope.Valid() {
		return nil, domain.Invalid("scope", "must be one of membership_review, dispute_moderation, audit_observer, announcements, policy_proposer")
	}
	if err := requireReason(in.Reason); err != nil {
		return nil, err
	}
	reason := strings.TrimSpace(in.Reason)
	ttl := in.TTL
	if ttl == 0 {
		ttl = domain.DefaultDelegationTTL
	}
	if ttl < domain.MinDelegationTTL || ttl > domain.MaxDelegationTTL {
		return nil, domain.Invalid("ttl", "must be between 1h and 720h (30 days)")
	}
	var out *domain.AuthorityDelegation
	err := s.update(ctx, func(tx store.Tx) error {
		p, err := s.open(tx, actor, netID, domain.ScopeWrite)
		if err != nil {
			return err
		}
		if err := p.requireAdmin(); err != nil {
			return err
		}
		if p.actor.System || p.member == nil {
			return domain.Forbidden("a lasting network administrator member is required to delegate authority")
		}
		if err := p.requireLasting(); err != nil {
			return err
		}
		if p.tempAdmin {
			return domain.Forbidden("temporary administrators cannot delegate authority")
		}
		if err := p.requireNetworkActive(); err != nil {
			return err
		}
		if !domain.ValidRecordID(in.GranteeMemberID) {
			return domain.NotFound("member")
		}
		if err := p.notSelf(in.GranteeMemberID); err != nil {
			return err
		}
		grantee, err := tx.GetMember(netID, in.GranteeMemberID)
		if err != nil {
			return domain.NotFound("member")
		}
		if grantee.Status != domain.MemberActive {
			return domain.InvalidState("only active members can hold delegated authority")
		}
		now := s.now()
		live, err := tx.LiveDelegationScopes(netID, grantee.ID, now)
		if err != nil {
			return err
		}
		for _, sc := range live {
			if sc == in.Scope {
				return domain.Errf(domain.CodeConflict, "member already holds an active %s delegation", in.Scope)
			}
		}
		d := &domain.AuthorityDelegation{
			ID:                s.id(),
			NetworkID:         netID,
			GranteeMemberID:   grantee.ID,
			GrantedByMemberID: p.member.ID,
			Scope:             in.Scope,
			Reason:            reason,
			GrantedAt:         now,
			ExpiresAt:         now.Add(ttl),
		}
		if err := tx.InsertDelegation(d); err != nil {
			return err
		}
		if err := s.audit(tx, p, auditEntry{
			Type:       domain.ActorAdmin,
			Action:     domain.ActDelegationGranted,
			TargetType: "delegation",
			TargetID:   d.ID,
			Reason:     reason,
			Subjects:   []string{grantee.ID, p.member.ID},
			After: map[string]any{
				"scope":      string(d.Scope),
				"grantee":    grantee.ID,
				"expires_at": d.ExpiresAt.UnixMilli(),
			},
		}); err != nil {
			return err
		}
		body := fmt.Sprintf("You have been granted the narrow, temporary scope %q until %s UTC. This does not make you a network administrator and grants no balance, policy, or role powers. You may renounce and revoke it at any time.",
			d.Scope, d.ExpiresAt.UTC().Format(time.RFC3339))
		if err := s.adminNotice(tx, netID, grantee.ID, NotifDelegationGranted, "Delegated responsibility granted", body, "/"); err != nil {
			return err
		}
		out = d
		return nil
	})
	return out, err
}

// RevokeDelegation immediately ends an active delegation. Callable by any
// lasting active network administrator (not break-glass or GOV-021 temporary
// admin) or by the delegatee themselves (self-renunciation).
func (s *Service) RevokeDelegation(ctx context.Context, actor domain.Actor, netID, id, reason string) (*domain.AuthorityDelegation, error) {
	var out *domain.AuthorityDelegation
	err := s.update(ctx, func(tx store.Tx) error {
		p, err := s.open(tx, actor, netID, domain.ScopeWrite)
		if err != nil {
			return err
		}
		if p.actor.System || p.member == nil {
			return domain.Forbidden("a network member is required to revoke or renounce a delegation")
		}
		if !domain.ValidRecordID(id) {
			return domain.NotFound("delegation")
		}
		d, err := tx.GetDelegation(netID, id)
		if err != nil {
			return err
		}
		isSelf := p.member.ID == d.GranteeMemberID
		actorType := domain.ActorMember
		if !isSelf {
			if err := p.requireAdmin(); err != nil {
				return err
			}
			if err := p.requireLasting(); err != nil {
				return err
			}
			if p.tempAdmin {
				return domain.Forbidden("temporary administrators cannot revoke delegations")
			}
			actorType = domain.ActorAdmin
		}
		cleanReason := strings.TrimSpace(reason)
		if cleanReason == "" {
			if !isSelf {
				return domain.Invalid("reason", "required")
			}
			cleanReason = "renounced by delegatee"
		}
		if err := boundedText("reason", cleanReason, maxReasonLen); err != nil {
			return err
		}
		if d.RevokedAt != nil {
			return domain.InvalidState("delegation is already revoked")
		}
		now := s.now()
		if !now.Before(d.ExpiresAt) {
			return domain.InvalidState("delegation has already expired")
		}
		ok, err := tx.RevokeDelegation(netID, d.ID, p.member.ID, cleanReason, now)
		if err != nil {
			return err
		}
		if !ok {
			return domain.InvalidState("delegation is already revoked")
		}
		d.RevokedAt = &now
		d.RevokedBy = p.member.ID
		d.RevokeReason = cleanReason
		if err := s.audit(tx, p, auditEntry{
			Type:       actorType,
			Action:     domain.ActDelegationRevoked,
			TargetType: "delegation",
			TargetID:   d.ID,
			Reason:     cleanReason,
			Subjects:   []string{d.GranteeMemberID, p.member.ID},
			Before:     map[string]any{"scope": string(d.Scope), "active": true},
			After:      map[string]any{"scope": string(d.Scope), "revoked": true, "self_renounced": isSelf},
		}); err != nil {
			return err
		}
		title := "Delegated responsibility revoked"
		body := fmt.Sprintf("Your delegated scope %q has been revoked and is no longer active.", d.Scope)
		if isSelf {
			title = "Delegated responsibility renounced"
			body = fmt.Sprintf("You renounced your delegated scope %q. It is no longer active.", d.Scope)
		}
		if err := s.adminNotice(tx, netID, d.GranteeMemberID, NotifDelegationRevoked, title, body, "/"); err != nil {
			return err
		}
		out = d
		return nil
	})
	return out, err
}

// ListDelegations returns all network delegations to administrators (or System)
// and only the caller's own delegations to non-admin members.
func (s *Service) ListDelegations(ctx context.Context, actor domain.Actor, netID string, activeOnly bool, pg Page) ([]*domain.AuthorityDelegation, error) {
	if err := validatePageIDs(pg.AfterID); err != nil {
		return nil, err
	}
	var out []*domain.AuthorityDelegation
	err := s.view(ctx, func(tx store.Tx) error {
		p, err := s.open(tx, actor, netID, domain.ScopeRead)
		if err != nil {
			return err
		}
		granteeFilter := ""
		if p.actor.System || (p.member != nil && p.member.Status == domain.MemberActive && p.member.HasRole(domain.RoleAdmin) && !p.mfaMissing) {
			granteeFilter = ""
		} else if p.member != nil && p.member.Status != domain.MemberPending {
			granteeFilter = p.member.ID
		} else {
			return domain.Forbidden("cannot list delegations")
		}
		out, err = tx.ListDelegations(netID, granteeFilter, activeOnly, s.now(), pg.AfterID, clampPage(pg))
		return err
	})
	return out, err
}

// ExpireDelegations closes expired unrevoked delegations, writes audit events,
// and notifies affected members. System actor only; called by jobRunner.expire.
func (s *Service) ExpireDelegations(ctx context.Context, actor domain.Actor) (int, error) {
	if err := requireSystem(actor); err != nil {
		return 0, err
	}
	total := 0
	for {
		var n int
		err := s.update(ctx, func(tx store.Tx) error {
			exp, err := tx.ExpiredOpenDelegations(s.now(), 100)
			if err != nil {
				return err
			}
			for _, d := range exp {
				ok, err := tx.RevokeDelegation(d.NetworkID, d.ID, "system", domain.DelegationClosedExpired, d.ExpiresAt)
				if err != nil {
					return err
				}
				if !ok {
					continue
				}
				n++
				if err := s.emit(tx, d.NetworkID, "", actor.RequestID, auditEntry{
					Type:       domain.ActorSystem,
					Action:     domain.ActDelegationExpired,
					TargetType: "delegation",
					TargetID:   d.ID,
					Reason:     domain.DelegationClosedExpired,
					Subjects:   []string{d.GranteeMemberID},
					Before:     map[string]any{"scope": string(d.Scope), "active": true},
					After:      map[string]any{"scope": string(d.Scope), "expired": true, "expires_at": d.ExpiresAt.UnixMilli()},
				}); err != nil {
					return err
				}
				body := fmt.Sprintf("Your delegated scope %q expired on %s UTC and is no longer active.",
					d.Scope, d.ExpiresAt.UTC().Format(time.RFC3339))
				if err := s.adminNotice(tx, d.NetworkID, d.GranteeMemberID, NotifDelegationExpired, "Delegated responsibility expired", body, "/"); err != nil {
					return err
				}
			}
			return nil
		})
		if err != nil {
			return total, err
		}
		total += n
		if n < 100 {
			return total, nil
		}
	}
}
