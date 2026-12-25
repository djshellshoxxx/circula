package service

import (
	"context"
	"time"

	"github.com/djshellshoxxx/circula/internal/domain"
	store "github.com/djshellshoxxx/circula/internal/repository"
)

// GOV-021 temporary appointment (owner direction 2026-12-16).
//
// A finalised recovery appoints its requester for domain.AdminRecoveryTermLength.
// Enforcement is lazy and reads only the injected clock: applyAdminTerms, run
// when a principal is opened, takes the administrator role away from a member
// whose only admin grants are recovery terms that have ended, and marks a member
// whose administrator authority is only a running term as a temporary
// administrator. The expiry command (ExpireAdminRecoveryTerms) then revokes the
// ended role assignments, audits each one and tells the members, so the stored
// state matches. A lasting grant, from AssignRole or an earlier path, is never
// affected by a term.

// applyAdminTerms enforces recovery terms on m, a member loaded for this unit of
// work. A recovery-granted admin role whose term has ended stops counting: it is
// removed from m.Roles, so no permission check sees it. It reports whether the
// member is a temporary administrator, that is administrator only through a
// running term (no lasting grant). The stored rows are not changed here.
func (s *Service) applyAdminTerms(tx store.Tx, m *domain.Member) (bool, error) {
	if !m.HasRole(domain.RoleAdmin) {
		return false, nil
	}
	grants, err := tx.AdminGrants(m.NetworkID, m.ID)
	if err != nil {
		return false, err
	}
	now := s.now()
	lasting, running := false, false
	for _, g := range grants {
		switch {
		case g.TermEndsAt == nil:
			lasting = true
		case now.Before(*g.TermEndsAt):
			running = true
		}
	}
	if !lasting && !running {
		roles := m.Roles[:0]
		for _, r := range m.Roles {
			if r != domain.RoleAdmin {
				roles = append(roles, r)
			}
		}
		m.Roles = roles
	}
	return running && !lasting, nil
}

// ExpireAdminRecoveryTerms revokes the recovery-granted administrator roles whose
// term has ended, auditing each and telling the members (operator CLI, System
// actor only). Idempotent: a revoked role is not listed again, so a second run
// changes nothing. Lasting administrator roles are never touched.
func (s *Service) ExpireAdminRecoveryTerms(ctx context.Context, actor domain.Actor) (int, error) {
	if err := requireSystem(actor); err != nil {
		return 0, err
	}
	const batch = 100
	total, after := 0, ""
	for {
		n, last, full := 0, "", false
		err := s.update(ctx, func(tx store.Tx) error {
			n = 0
			ts, err := tx.EndedAdminRecoveryTerms(s.now(), after, batch)
			if err != nil {
				return err
			}
			full = len(ts) == batch
			for _, term := range ts {
				done, err := s.endTerm(tx, actor, term)
				if err != nil {
					return err
				}
				if done {
					n++
				}
				last = term.ID
			}
			return nil
		})
		if err != nil {
			return total, err
		}
		total += n
		if !full {
			return total, nil
		}
		after = last
	}
}

// endTerm revokes one ended term's role assignment and records it. It reports
// false when the assignment was already revoked, so nothing is audited twice.
func (s *Service) endTerm(tx store.Tx, actor domain.Actor, term *domain.AdminRecoveryTerm) (bool, error) {
	now := s.now()
	ok, err := tx.RevokeRoleByID(term.NetworkID, term.RoleAssignmentID, now)
	if err != nil || !ok {
		return false, err
	}
	if err := s.auditRecovery(tx, actor, term.NetworkID, domain.ActorSystem, auditEntry{Action: domain.ActAdminRecoveryTermEnded,
		TargetType: "admin_recovery", TargetID: term.RequestID, Reason: "administrator recovery term ended; role revoked",
		Subjects: []string{term.MemberID},
		Before:   map[string]any{"role_assignment": term.RoleAssignmentID, "term_ends_at": term.TermEndsAt.UTC().Format(time.RFC3339)},
		After:    map[string]any{"role": string(domain.RoleAdmin), "member": term.MemberID, "role_assignment": nil}}); err != nil {
		return false, err
	}
	if err := s.emit(tx, term.NetworkID, "", actor.RequestID, auditEntry{Type: domain.ActorSystem, Action: domain.ActRoleRevoked,
		TargetType: "member", TargetID: term.MemberID, Reason: "administrator recovery term ended", Subjects: []string{term.MemberID},
		Before: map[string]any{"role": string(domain.RoleAdmin), "admin_recovery": term.RequestID}}); err != nil {
		return false, err
	}
	if err := s.notifyCurrentMembers(tx, term.NetworkID, NotifAdminRecoveryTermEnded); err != nil {
		return false, err
	}
	return true, nil
}

// ActiveRecoveryTermView describes a running (unexpired, unrevoked) 14-day
// temporary administrator appointment (GOV-021) so administrators, members and
// UI can always distinguish temporary authority from permanent authority.
type ActiveRecoveryTermView struct {
	MemberID          string
	RequestID         string
	AppliedAt         time.Time
	TermEndsAt        time.Time
	RemainingDuration time.Duration
}

// ListActiveRecoveryTerms returns all active (unexpired, unrevoked) 14-day
// temporary administrator terms for netID at the service clock.
func (s *Service) ListActiveRecoveryTerms(ctx context.Context, actor domain.Actor, netID string) ([]ActiveRecoveryTermView, error) {
	var out []ActiveRecoveryTermView
	err := s.view(ctx, func(tx store.Tx) error {
		p, err := s.open(tx, actor, netID, domain.ScopeRead)
		if err != nil {
			return err
		}
		if !p.actor.System && (p.member == nil || p.member.Status == domain.MemberPending) {
			return domain.Forbidden("no access to administrator recovery terms")
		}
		now := s.now()
		ts, err := tx.ListActiveAdminRecoveryTerms(netID, now)
		if err != nil {
			return err
		}
		out = make([]ActiveRecoveryTermView, 0, len(ts))
		for _, t := range ts {
			out = append(out, ActiveRecoveryTermView{
				MemberID:          t.MemberID,
				RequestID:         t.RequestID,
				AppliedAt:         t.AppliedAt,
				TermEndsAt:        t.TermEndsAt,
				RemainingDuration: t.TermEndsAt.Sub(now),
			})
		}
		return nil
	})
	return out, err
}
