package service

import (
	"context"
	"time"

	"github.com/djshellshoxxx/circula/internal/domain"
	store "github.com/djshellshoxxx/circula/internal/repository"
)

// DirectoryEntry is what ordinary members may see of one another (FR-020,
// SEC-016): an id and a display name, nothing else.
type DirectoryEntry struct {
	MemberID    string
	DisplayName string
}

// ListDirectory lists active members to active members and administrators.
// Suspended, pending and departed members cannot browse the directory.
func (s *Service) ListDirectory(ctx context.Context, actor domain.Actor, netID string, pg Page) ([]DirectoryEntry, error) {
	var out []DirectoryEntry
	err := s.view(ctx, func(tx store.Tx) error {
		p, err := s.open(tx, actor, netID, domain.ScopeRead)
		if err != nil {
			return err
		}
		if err := p.requireActive(); err != nil {
			return err
		}
		if err := validatePageIDs(pg.AfterID); err != nil {
			return err
		}
		ms, err := tx.ListMembers(netID, store.MemberFilter{Statuses: []domain.MemberStatus{domain.MemberActive}, AfterID: pg.AfterID, Limit: clampPage(pg)})
		for _, m := range ms {
			out = append(out, DirectoryEntry{MemberID: m.ID, DisplayName: m.DisplayName})
		}
		return err
	})
	return out, err
}

// AdminListMembers lists members of any status with roles and flags (admin).
func (s *Service) AdminListMembers(ctx context.Context, actor domain.Actor, netID string, statuses []domain.MemberStatus, pg Page) ([]*domain.Member, error) {
	var out []*domain.Member
	err := s.view(ctx, func(tx store.Tx) error {
		p, err := s.open(tx, actor, netID, domain.ScopeRead)
		if err != nil {
			return err
		}
		if err := p.requireAdmin(); err != nil {
			return err
		}
		if err := validatePageIDs(pg.AfterID); err != nil {
			return err
		}
		out, err = tx.ListMembers(netID, store.MemberFilter{Statuses: statuses, AfterID: pg.AfterID, Limit: clampPage(pg)})
		return err
	})
	return out, err
}

// adminOnMember loads the target and applies the shared guards: admin caller,
// target exists in this network, administrators never act on themselves (DOM-037).
func (s *Service) adminOnMember(tx store.Tx, actor domain.Actor, netID, memberID string, selfOK bool) (*principal, *domain.Member, error) {
	p, err := s.open(tx, actor, netID, domain.ScopeWrite)
	if err != nil {
		return nil, nil, err
	}
	if err := p.requireAdmin(); err != nil {
		return nil, nil, err
	}
	if !selfOK {
		if err := p.notSelf(memberID); err != nil {
			return nil, nil, err
		}
	}
	if !domain.ValidRecordID(memberID) {
		return nil, nil, domain.NotFound("member")
	}
	m, err := tx.GetMember(netID, memberID)
	if err != nil {
		return nil, nil, domain.NotFound("member")
	}
	return p, m, nil
}

// lastAdminGuard refuses removal of the only active administrator (FR-069, SEC-010).
func lastAdminGuard(tx store.Tx, netID string, target *domain.Member, now time.Time) error {
	if !target.HasRole(domain.RoleAdmin) || target.Status != domain.MemberActive {
		return nil
	}
	n, err := tx.CountActiveAdmins(netID, now)
	if err != nil {
		return err
	}
	if n <= 1 {
		return &domain.Error{Code: domain.CodeBlocked, Msg: "the network must keep at least one active administrator",
			Blockers: []string{"last active administrator"}}
	}
	return nil
}

// SuspendMember freezes a member (-> suspended) with a mandatory reason.
// Balances and history are untouched (FR-061, DOM-004, DOM-039).
func (s *Service) SuspendMember(ctx context.Context, actor domain.Actor, netID, memberID, reason string) error {
	_, err := s.UpdateMemberStatus(ctx, actor, netID, MembershipUpdate{MemberID: memberID, Reason: reason}, domain.MemberSuspended)
	return err
}

// RestoreMember returns a suspended member to active.
func (s *Service) RestoreMember(ctx context.Context, actor domain.Actor, netID, memberID, reason string) error {
	_, err := s.UpdateMemberStatus(ctx, actor, netID, MembershipUpdate{MemberID: memberID, Reason: reason}, domain.MemberActive)
	return err
}

// UpdateMemberStatus suspends or reinstates a member with an optional revision.
// The returned membership is read inside the same write transaction.
func (s *Service) UpdateMemberStatus(ctx context.Context, actor domain.Actor, netID string, in MembershipUpdate, to domain.MemberStatus) (*domain.Member, error) {
	if to != domain.MemberActive && to != domain.MemberSuspended {
		return nil, domain.Invalid("status", "must be active or suspended")
	}
	memberID, reason := in.MemberID, in.Reason
	var out *domain.Member
	err := s.update(ctx, func(tx store.Tx) error {
		p, m, err := s.adminOnMember(tx, actor, netID, memberID, false)
		if err != nil {
			return err
		}
		// GOV-021: a temporary administrator cannot suspend or reinstate an administrator.
		if p.tempAdmin && m.HasRole(domain.RoleAdmin) {
			return domain.Forbidden("a temporary administrator cannot suspend or reinstate an administrator")
		}
		if to == domain.MemberSuspended {
			if err := p.requireLasting(); err != nil { // A3-02
				return err
			}
		}
		// A3-F02, DEC-014: reinstating a suspended administrator or dispute
		// reviewer restores lasting privileged authority, so break-glass-only
		// access cannot perform it. Ordinary member reinstatement stays open.
		// The target is judged with its live break-glass grants applied, on a
		// copy so temporary roles never reach the stored member.
		if to == domain.MemberActive {
			judged := *m
			judged.Roles = append([]domain.Role(nil), m.Roles...)
			if err := s.applyBreakGlassRoles(tx, &judged); err != nil {
				return err
			}
			if judged.HasRole(domain.RoleAdmin) || judged.HasRole(domain.RoleReviewer) {
				if err := p.requireLasting(); err != nil {
					return err
				}
			}
		}
		if err := checkMemberRevision(m, in.ExpectedRevision); err != nil {
			return err
		}
		if err := requireReason(reason); err != nil {
			return err
		}
		if err := domain.CheckMemberTransition(m.Status, to); err != nil {
			return err
		}
		action := domain.ActMemberRestored
		if to == domain.MemberSuspended {
			action = domain.ActMemberSuspended
			if err := lastAdminGuard(tx, netID, m, s.now()); err != nil {
				return err
			}
		}
		if err := tx.SetMemberStatus(netID, m.ID, to, nil); err != nil {
			return err
		}
		kind, title, body := NotifAdminReinstate, "Your membership was reinstated", "An administrator reinstated your membership. You can trade again."
		if to == domain.MemberSuspended {
			kind, title, body = NotifAdminSuspended, "Your membership was suspended", "An administrator suspended your membership. Your balance and history are unchanged and you can still respond to disputes."
		}
		if err := s.adminNotice(tx, netID, m.ID, kind, title, body, "/"); err != nil {
			return err
		}
		if err := s.audit(tx, p, auditEntry{Type: domain.ActorAdmin, Action: action, TargetType: "member", TargetID: m.ID,
			Reason: reason, Subjects: []string{m.ID}, Before: map[string]any{"status": m.Status}, After: map[string]any{"status": to}}); err != nil {
			return err
		}
		out, err = tx.GetMember(netID, m.ID)
		return err
	})
	return out, err
}

// AdminGetMember reads a membership of any status after current admin checks.
func (s *Service) AdminGetMember(ctx context.Context, actor domain.Actor, netID, memberID string) (*domain.Member, error) {
	var out *domain.Member
	err := s.view(ctx, func(tx store.Tx) error {
		p, err := s.open(tx, actor, netID, domain.ScopeRead)
		if err != nil {
			return err
		}
		if err := p.requireAdmin(); err != nil {
			return err
		}
		if !domain.ValidRecordID(memberID) {
			return domain.NotFound("member")
		}
		out, err = tx.GetMember(netID, memberID)
		if err != nil {
			return domain.NotFound("member")
		}
		return nil
	})
	return out, err
}

// AssignRole grants admin or reviewer to an active member (FR-065, FR-069).
// Administrators cannot grant roles to themselves (SEC-010).
func (s *Service) AssignRole(ctx context.Context, actor domain.Actor, netID, memberID string, role domain.Role) error {
	return s.changeRole(ctx, actor, netID, memberID, role, true)
}

// RevokeRole removes a role. Removing the last active administrator is refused.
func (s *Service) RevokeRole(ctx context.Context, actor domain.Actor, netID, memberID string, role domain.Role) error {
	return s.changeRole(ctx, actor, netID, memberID, role, false)
}

func (s *Service) changeRole(ctx context.Context, actor domain.Actor, netID, memberID string, role domain.Role, grant bool) error {
	return s.update(ctx, func(tx store.Tx) error {
		p, m, err := s.adminOnMember(tx, actor, netID, memberID, !grant)
		if err != nil {
			return err
		}
		if err := p.requireLasting(); err != nil {
			return err
		}
		if role == domain.RoleAdmin && p.tempAdmin { // GOV-021: a term cannot make permanent authority
			return domain.Forbidden("a temporary administrator cannot grant or revoke the administrator role")
		}
		if role != domain.RoleAdmin && role != domain.RoleReviewer {
			return domain.Invalid("role", "must be admin or reviewer")
		}
		now, action := s.now(), domain.ActRoleRevoked
		if grant {
			action = domain.ActRoleGranted
			if m.Status != domain.MemberActive {
				return domain.InvalidState("only active members can receive roles")
			}
			if m.HasRole(role) {
				return domain.InvalidState("member already holds %s", role)
			}
			if _, err := s.grantRoleTx(tx, p, m, role, p.memberID(), now); err != nil {
				return err
			}
		} else {
			if !m.HasRole(role) {
				return domain.InvalidState("member does not hold %s", role)
			}
			if role == domain.RoleAdmin {
				if err := lastAdminGuard(tx, netID, m, s.now()); err != nil {
					return err
				}
			}
			if _, err := tx.RevokeRole(netID, m.ID, role, now); err != nil {
				return err
			}
		}
		verb := "revoked"
		if grant {
			verb = "granted"
		}
		if err := s.adminNotice(tx, netID, m.ID, NotifAdminRole, "Your role changed",
			"An administrator "+verb+" the "+string(role)+" role.", "/"); err != nil {
			return err
		}
		return s.audit(tx, p, auditEntry{Type: domain.ActorAdmin, Action: action, TargetType: "member", TargetID: m.ID,
			Subjects: []string{m.ID}, After: map[string]any{"role": string(role)}})
	})
}

// SetDefaultFlag sets or clears the governance "default" marker (DOM-025,
// FR-064). It never posts entries or changes balances.
func (s *Service) SetDefaultFlag(ctx context.Context, actor domain.Actor, netID, memberID string, flag bool, reason string) error {
	return s.update(ctx, func(tx store.Tx) error {
		p, m, err := s.adminOnMember(tx, actor, netID, memberID, false)
		if err != nil {
			return err
		}
		if err := p.requireLasting(); err != nil { // A3-02
			return err
		}
		if err := requireReason(reason); err != nil {
			return err
		}
		if m.DefaultFlag == flag {
			return domain.InvalidState("default flag already %v", flag)
		}
		if err := tx.SetDefaultFlag(netID, m.ID, flag); err != nil {
			return err
		}
		action := domain.ActDefaultFlagCleared
		if flag {
			action = domain.ActDefaultFlagSet
		}
		return s.audit(tx, p, auditEntry{Type: domain.ActorAdmin, Action: action, TargetType: "member", TargetID: m.ID,
			Reason: reason, Subjects: []string{m.ID}, Before: map[string]any{"default_flag": m.DefaultFlag}, After: map[string]any{"default_flag": flag}})
	})
}

// SetLimitInput sets or removes a per-member credit-limit override.
type SetLimitInput struct {
	// ExpectedRevision, when supplied, must match the limit configuration
	// inside the same write transaction. Empty means an unconditional edit.
	ExpectedRevision string `json:"-"`
	MemberID         string
	Limit            *int64     // nil removes the override (default applies again)
	ExpiresAt        *time.Time // optional: time-limited override (DOM-021, OQ-DOM-2)
	Reason           string
}

// SetCreditLimit changes a member's override. It posts nothing: lowering a
// limit below the current negative balance leaves the balance as is and later
// debits are refused (DOM-032). Administrators cannot change their own limit.
func (s *Service) SetCreditLimit(ctx context.Context, actor domain.Actor, netID string, in SetLimitInput) error {
	return s.update(ctx, func(tx store.Tx) error {
		_, _, err := s.setCreditLimit(tx, actor, netID, in)
		return err
	})
}

// SetCreditLimitView is SetCreditLimit that also returns the member's position
// after the change, read in the same unit. Adapters use it to answer a limit
// PUT (and compute the new ETag) with ONE write and ONE audit event
// (limit.changed), instead of reading the balance through the audited admin
// read before and after (SVC-05).
func (s *Service) SetCreditLimitView(ctx context.Context, actor domain.Actor, netID string, in SetLimitInput) (*BalanceView, error) {
	var out *BalanceView
	err := s.update(ctx, func(tx store.Tx) error {
		p, m, err := s.setCreditLimit(tx, actor, netID, in)
		if err != nil {
			return err
		}
		out, err = s.balanceView(tx, p.net, m)
		return err
	})
	return out, err
}

func (s *Service) setCreditLimit(tx store.Tx, actor domain.Actor, netID string, in SetLimitInput) (*principal, *domain.Member, error) {
	p, m, err := s.adminOnMember(tx, actor, netID, in.MemberID, false)
	if err != nil {
		return nil, nil, err
	}
	if err := p.requireLasting(); err != nil { // A3-F02, DEC-014: break-glass changes no credit position
		return nil, nil, err
	}
	ch, err := s.planCreditLimit(tx, p.net, m, in)
	if err != nil {
		return nil, nil, err
	}
	// SEC-011 option B.1: a raise above the threshold needs the operator.
	if err := checkLimitRaise(tx, p, s.now(), "a member's credit limit", "circula credit-limit", ch.before, ch.after); err != nil {
		return nil, nil, err
	}
	if err := s.applyCreditLimit(tx, p.net, m, ch, in, "An administrator"); err != nil {
		return nil, nil, err
	}
	return p, m, s.audit(tx, p, ch.audit(domain.ActorAdmin, m, in))
}

// limitChange is a validated credit-limit change not yet written.
type limitChange struct {
	acc           *domain.Account
	before, after int64 // effective limits
}

// planCreditLimit validates in for m and computes the effective limit before
// and after the change. It writes nothing.
func (s *Service) planCreditLimit(tx store.Tx, net *domain.Network, m *domain.Member, in SetLimitInput) (*limitChange, error) {
	if err := requireReason(in.Reason); err != nil {
		return nil, err
	}
	if in.Limit != nil && (*in.Limit < 0 || *in.Limit > domain.MaxPolicyAmount) {
		return nil, domain.Invalid("limit", "must be >= 0 and within the platform maximum")
	}
	if in.Limit == nil && in.ExpiresAt != nil {
		return nil, domain.Invalid("expires_at", "only valid together with a limit")
	}
	if in.ExpiresAt != nil && !in.ExpiresAt.After(s.now()) {
		return nil, domain.Invalid("expires_at", "must be in the future")
	}
	if m.Status != domain.MemberActive && m.Status != domain.MemberSuspended {
		return nil, domain.InvalidState("member is %s", m.Status)
	}
	acc, err := tx.GetAccountByMember(net.ID, m.ID)
	if err != nil {
		return nil, err
	}
	now := s.now()
	if in.ExpectedRevision != "" && in.ExpectedRevision != creditLimitRevision(net.ID, acc, net.Policy.DefaultCreditLimit, now) {
		return nil, ErrCreditLimitChanged
	}
	ch := &limitChange{acc: acc, before: acc.EffectiveLimit(net.Policy.DefaultCreditLimit, now), after: net.Policy.DefaultCreditLimit}
	if in.Limit != nil {
		ch.after = *in.Limit
	}
	return ch, nil
}

// applyCreditLimit writes a planned change and tells the member (SEC-012); who
// names the actor in the fixed notice text ("An administrator").
func (s *Service) applyCreditLimit(tx store.Tx, net *domain.Network, m *domain.Member, ch *limitChange, in SetLimitInput, who string) error {
	if err := tx.SetLimitOverride(net.ID, ch.acc.ID, in.Limit, in.ExpiresAt); err != nil {
		return err
	}
	return s.adminNotice(tx, net.ID, m.ID, NotifAdminLimit, "Your credit limit changed",
		who+" changed your credit limit. Your balance is unchanged.", "/")
}

func (ch *limitChange) audit(typ domain.ActorType, m *domain.Member, in SetLimitInput) auditEntry {
	return auditEntry{Type: typ, Action: domain.ActLimitChanged, TargetType: "account", TargetID: ch.acc.ID,
		Reason: in.Reason, Subjects: []string{m.ID}, Before: map[string]any{"effective_limit": ch.before},
		After: map[string]any{"effective_limit": ch.after, "override": in.Limit != nil, "expires": in.ExpiresAt != nil}}
}

// grantRoleTx records a permanent role assignment in the caller's unit of work
// and, for the admin role, tells the network's other active administrators
// (A3-01). It is the single role-assignment path: AssignRole and the GOV-021
// recovery appointment both use it. It returns the role_assignments id.
func (s *Service) grantRoleTx(tx store.Tx, p *principal, m *domain.Member, role domain.Role, grantedBy string, now time.Time) (string, error) {
	id := s.id()
	if err := tx.GrantRole(id, p.net.ID, m.ID, role, grantedBy, now); err != nil {
		return "", err
	}
	if role == domain.RoleAdmin {
		if err := s.noticeAdminGranted(tx, p.net.ID, m, p); err != nil { // A3-01
			return "", err
		}
	}
	return id, nil
}

// noticeAdminGranted tells every other active administrator of the network
// that a new one was appointed, so a rogue appointment is visible (A3-01).
func (s *Service) noticeAdminGranted(tx store.Tx, netID string, grantee *domain.Member, p *principal) error {
	return s.eachActiveMember(tx, netID, func(o *domain.Member) error {
		if o.ID == grantee.ID || !o.HasRole(domain.RoleAdmin) {
			return nil
		}
		return s.secNotice(tx, o.PersonID, domain.NoticeAdminGranted, p.net.Name+": a new administrator was appointed")
	})
}

// eachActiveMember calls fn for every active member of the network, paging
// the member list by id inside the caller's unit of work, so notices to
// administrators beyond the first page commit with the change they announce
// (A3-01, SEC-026). It stops at the first error.
func (s *Service) eachActiveMember(tx store.Tx, netID string, fn func(*domain.Member) error) error {
	const pageSize = 500
	cursor := ""
	for {
		ms, err := tx.ListMembers(netID, store.MemberFilter{
			Statuses: []domain.MemberStatus{domain.MemberActive}, AfterID: cursor, Limit: pageSize,
		})
		if err != nil {
			return err
		}
		for _, m := range ms {
			if err := fn(m); err != nil {
				return err
			}
		}
		if len(ms) < pageSize {
			return nil
		}
		// ListMembers orders IDs ascending. Continue inside the same write
		// transaction so the change and every notice commit together.
		cursor = ms[len(ms)-1].ID
	}
}
