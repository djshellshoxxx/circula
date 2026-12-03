package service

import (
	"context"
	"fmt"
	"strings"
	"unicode/utf8"

	"github.com/djshellshoxxx/circula/internal/domain"
	store "github.com/djshellshoxxx/circula/internal/repository"
)

// Policy objections (GOV-006, GOV-016). While an announced policy change waits
// out its notice period, a member can object to it once. The objection is
// recorded, administrators are told and can read it, and it is audited. It
// never stops or delays the change: the written rules cannot make it blocking
// in the MVP (member voting is deferred).

// Objection notification kind and audit action.
const (
	NotifPolicyObjection  = "policy.objection"
	ActPolicyObjectionRec = "policy.objection_recorded"
)

// PolicyObjection is a member's objection to an announced policy change.
type PolicyObjection = store.PolicyObjection

// PolicyObjectionRow adds the member's display name for the administrators.
type PolicyObjectionRow struct {
	PolicyObjection
	MemberName string
}

// ObjectionInput is the objection to one announced policy version.
type ObjectionInput struct {
	Version int
	Reason  string
}

func objectionRepo(tx store.Tx) (store.ObjectionRepo, error) {
	r, ok := tx.(store.ObjectionRepo)
	if !ok {
		return nil, domain.Errf(domain.CodeInternal, "store does not support policy objections")
	}
	return r, nil
}

// cleanObjectionReason trims the reason and checks it is 1 to maxTextLen
// characters of valid text without control characters other than line breaks.
func cleanObjectionReason(v string) (string, error) {
	v = strings.TrimSpace(v)
	if v == "" {
		return "", domain.Invalid("reason", "required")
	}
	if !utf8.ValidString(v) {
		return "", domain.Invalid("reason", "must be valid text")
	}
	// Same rule as listings: no control, bidi, zero-width or line-separator characters.
	if err := cleanListingText("reason", v, true); err != nil {
		return "", err
	}
	if err := boundedText("reason", v, maxTextLen); err != nil {
		return "", err
	}
	return v, nil
}

// pendingPolicyVersion finds a version that is announced, not withdrawn and not
// yet in force at s.now(). The effective instant itself is in force.
func (s *Service) pendingPolicyVersion(tx store.Tx, netID string, version int) (*store.PolicyVersionRow, error) {
	g, err := govRepo(tx)
	if err != nil {
		return nil, err
	}
	rows, err := g.ListPolicyVersions(netID)
	if err != nil {
		return nil, err
	}
	withdrawn := withdrawnVersions(rows)
	for i := range rows {
		if rows[i].Version != version {
			continue
		}
		if withdrawn[i] {
			return nil, domain.InvalidState("this policy change was cancelled")
		}
		if !rows[i].EffectiveAt.After(s.now()) {
			return nil, domain.InvalidState("this policy change is already in force; the notice period is over")
		}
		return &rows[i], nil
	}
	return nil, domain.NotFound("policy version")
}

// ObjectToPolicyChange records the caller's objection to an announced policy
// version during its notice period.
func (s *Service) ObjectToPolicyChange(ctx context.Context, actor domain.Actor, netID string, in ObjectionInput) (*PolicyObjection, error) {
	var out *PolicyObjection
	err := s.update(ctx, func(tx store.Tx) error {
		p, err := s.open(tx, actor, netID, domain.ScopeWrite)
		if err != nil {
			return err
		}
		if p.member == nil || (p.member.Status != domain.MemberActive && p.member.Status != domain.MemberSuspended) {
			return domain.Forbidden("only a member can object to a policy change")
		}
		reason, err := cleanObjectionReason(in.Reason)
		if err != nil {
			return err
		}
		if in.Version <= 0 {
			return domain.Invalid("version", "must be a policy version")
		}
		if _, err := s.pendingPolicyVersion(tx, netID, in.Version); err != nil {
			return err
		}
		repo, err := objectionRepo(tx)
		if err != nil {
			return err
		}
		me := p.member.ID
		if prior, err := repo.GetPolicyObjectionOf(netID, me, in.Version); err != nil {
			return err
		} else if prior != nil {
			return domain.InvalidState("you have already objected to this policy change")
		}
		o := store.PolicyObjection{ID: s.id(), NetworkID: netID, MemberID: me, PolicyVersion: in.Version, Reason: reason, CreatedAt: s.now()}
		if err := repo.InsertPolicyObjection(o); err != nil {
			return err
		}
		n, err := repo.CountPolicyObjections(netID, in.Version)
		if err != nil {
			return err
		}
		// The notice and the audit event carry no objection text: it is the
		// member's free text and is shown only on the administrator page.
		notice := inboxNotice(NotifPolicyObjection, "A member objected to a rule change",
			fmt.Sprintf("Rule change version %d now has %d objection(s). The change still takes effect as announced.", in.Version, n), "/admin/policy")
		if err := s.notifyAdminsExcept(tx, netID, me, notice); err != nil {
			return err
		}
		out = &o
		return s.audit(tx, p, auditEntry{Type: domain.ActorMember, Action: ActPolicyObjectionRec, TargetType: "policy_objection", TargetID: o.ID,
			Subjects: []string{me}, After: map[string]any{"policy_version": in.Version, "objections": n}})
	})
	return out, err
}

// notifyAdminsExcept sends one inbox entry to every active administrator but skip.
func (s *Service) notifyAdminsExcept(tx store.Tx, netID, skip string, notice store.Notification) error {
	after := ""
	for {
		ms, err := tx.ListMembers(netID, store.MemberFilter{Statuses: []domain.MemberStatus{domain.MemberActive}, AfterID: after, Limit: 500})
		if err != nil {
			return err
		}
		for _, m := range ms {
			after = m.ID
			if m.ID == skip || !m.HasRole(domain.RoleAdmin) {
				continue
			}
			if err := s.deliverNotice(tx, netID, m.ID, notice); err != nil {
				return err
			}
		}
		if len(ms) < 500 {
			return nil
		}
	}
}

// PolicyObjectionCount is the true number of objections to a version, for administrators.
func (s *Service) PolicyObjectionCount(ctx context.Context, actor domain.Actor, netID string, version int) (int, error) {
	var n int
	err := s.view(ctx, func(tx store.Tx) error {
		p, err := s.open(tx, actor, netID, domain.ScopeRead)
		if err != nil {
			return err
		}
		if err := p.requireAdmin(); err != nil {
			return err
		}
		repo, err := objectionRepo(tx)
		if err != nil {
			return err
		}
		n, err = repo.CountPolicyObjections(netID, version)
		return err
	})
	return n, err
}

// PolicyObjections lists objections, oldest first, after pg.AfterID. An
// administrator sees every member's objections; any other member sees only
// their own. version 0 lists every version.
func (s *Service) PolicyObjections(ctx context.Context, actor domain.Actor, netID string, version int, pg Page) ([]PolicyObjectionRow, error) {
	var out []PolicyObjectionRow
	err := s.view(ctx, func(tx store.Tx) error {
		p, err := s.open(tx, actor, netID, domain.ScopeRead)
		if err != nil {
			return err
		}
		if version < 0 {
			return domain.Invalid("version", "must be a policy version")
		}
		who := ""
		if err := p.requireAdmin(); err != nil {
			if p.member == nil || p.member.Status == domain.MemberPending {
				return domain.Forbidden("membership required")
			}
			who = p.member.ID
		}
		if err := validatePageIDs(pg.AfterID); err != nil {
			return err
		}
		repo, err := objectionRepo(tx)
		if err != nil {
			return err
		}
		rows, err := repo.ListPolicyObjections(netID, version, who, pg.AfterID, clampPage(pg))
		if err != nil {
			return err
		}
		names := map[string]string{}
		for _, o := range rows {
			name, ok := names[o.MemberID]
			if !ok {
				if m, err := tx.GetMember(netID, o.MemberID); err == nil {
					name = m.DisplayName
				}
				names[o.MemberID] = name
			}
			out = append(out, PolicyObjectionRow{PolicyObjection: o, MemberName: name})
		}
		return nil
	})
	return out, err
}
