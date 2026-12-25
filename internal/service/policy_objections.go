package service

import (
	"context"
	"strconv"
	"strings"
	"time"

	"github.com/djshellshoxxx/circula/internal/domain"
	store "github.com/djshellshoxxx/circula/internal/repository"
)

// Notification kinds for policy objections (GOV-006, GOV-016).
const (
	NotifPolicyObjectionReceived  = "policy.objection_received"
	NotifPolicyObjectionResponded = "policy.objection_responded"
)

// PolicyObjectionInput submits a member objection to a pending scheduled
// policy version during its notice period (GOV-006, GOV-016).
type PolicyObjectionInput struct {
	PolicyVersion  int
	Reason         string
	IdempotencyKey string `json:"-"`
}

// PolicyObjectionsView carries the privacy-preserving member summary for all
// callers and populates full Objections exclusively for network administrators
// (and System actors).
type PolicyObjectionsView struct {
	PolicyVersion int
	Summary       domain.PolicyObjectionSummary
	Objections    []domain.PolicyObjection
}

// adminMemberIDs lists active members holding the administrator role (not
// reviewers-only). Used when notifying administrators of member objections.
func adminMemberIDs(tx store.Tx, netID string) ([]string, error) {
	var out []string
	after := ""
	for {
		ms, err := tx.ListMembers(netID, store.MemberFilter{
			Statuses: []domain.MemberStatus{domain.MemberActive}, AfterID: after, Limit: 500,
		})
		if err != nil {
			return nil, err
		}
		for _, m := range ms {
			if m.HasRole(domain.RoleAdmin) {
				out = append(out, m.ID)
			}
		}
		if len(ms) < 500 {
			return out, nil
		}
		after = ms[len(ms)-1].ID
	}
}

// pendingPolicyVersion returns the active pending (unwithdrawn, effective in
// the future at now) policy version, or nil when none is scheduled.
func pendingPolicyVersion(tx store.Tx, netID string, now time.Time) (*store.PolicyVersionRow, error) {
	g, err := govRepo(tx)
	if err != nil {
		return nil, err
	}
	rows, err := g.ListPolicyVersions(netID)
	if err != nil {
		return nil, err
	}
	withdrawn := withdrawnVersions(rows)
	for i := len(rows) - 1; i >= 0; i-- {
		if !withdrawn[i] && rows[i].EffectiveAt.After(now) {
			r := rows[i]
			return &r, nil
		}
	}
	return nil, nil
}

// SubmitPolicyObjection records an active member's objection to the currently
// scheduled future policy change (GOV-006, GOV-016). It never blocks or alters
// the scheduled policy version.
func (s *Service) SubmitPolicyObjection(ctx context.Context, actor domain.Actor, netID string, in PolicyObjectionInput) (*domain.PolicyObjection, error) {
	var out *domain.PolicyObjection
	err := s.update(ctx, func(tx store.Tx) error {
		p, err := s.open(tx, actor, netID, domain.ScopeWrite)
		if err != nil {
			return err
		}
		if err := p.requireActive(); err != nil {
			return err
		}
		create := func() (string, error) {
			if err := requireReason(in.Reason); err != nil {
				return "", err
			}
			now := s.now()
			pending, err := pendingPolicyVersion(tx, netID, now)
			if err != nil {
				return "", err
			}
			if pending == nil {
				return "", domain.InvalidState("there is no pending scheduled policy change to object to")
			}
			if in.PolicyVersion != pending.Version {
				return "", domain.Invalid("policy_version", "must match pending scheduled policy version "+strconv.Itoa(pending.Version))
			}
			if existing, err := tx.GetActivePolicyObjection(netID, pending.Version, p.member.ID); err != nil {
				return "", err
			} else if existing != nil {
				return "", domain.Errf(domain.CodeConflict, "you already have an active objection for policy version %d", pending.Version)
			}
			obj := &domain.PolicyObjection{
				ID:            s.id(),
				NetworkID:     netID,
				PolicyVersion: pending.Version,
				MemberID:      p.member.ID,
				Reason:        strings.TrimSpace(in.Reason),
				Status:        domain.PolicyObjectionRecorded,
				CreatedAt:     now,
			}
			if err := tx.InsertPolicyObjection(obj); err != nil {
				return "", err
			}
			if err := s.audit(tx, p, auditEntry{
				Type:       domain.ActorMember,
				Action:     domain.ActPolicyObjectionRecorded,
				TargetType: "policy_objection",
				TargetID:   obj.ID,
				IdemRef:    keyRefIfSet(in.IdempotencyKey),
				Subjects:   []string{p.member.ID},
				After:      map[string]any{"policy_version": obj.PolicyVersion, "status": string(obj.Status)},
			}); err != nil {
				return "", err
			}
			admins, err := adminMemberIDs(tx, netID)
			if err != nil {
				return "", err
			}
			notice := inboxNotice(NotifPolicyObjectionReceived, "Policy objection received",
				"A member recorded an objection to scheduled policy version "+strconv.Itoa(obj.PolicyVersion)+". Review objections on the policy page.",
				"/admin/policy")
			if err := s.notifyRecipients(tx, netID, admins, "", notice); err != nil {
				return "", err
			}
			return obj.ID, nil
		}
		load := func(id string) (*domain.PolicyObjection, error) {
			return tx.GetPolicyObjection(netID, id)
		}
		if in.IdempotencyKey != "" {
			out, err = idempotent(s, tx, netID, actor, "policy.objection", in.IdempotencyKey,
				map[string]any{"policy_version": in.PolicyVersion, "reason": strings.TrimSpace(in.Reason)}, create, load)
			return err
		}
		id, err := create()
		if err != nil {
			return err
		}
		out, err = load(id)
		return err
	})
	return out, err
}

func keyRefIfSet(key string) string {
	if key == "" {
		return ""
	}
	return keyRef(key)
}

// WithdrawPolicyObjection lets the objecting member withdraw their objection
// while the scheduled policy change is still pending (now < effective_at).
func (s *Service) WithdrawPolicyObjection(ctx context.Context, actor domain.Actor, netID, objectionID string) (*domain.PolicyObjection, error) {
	var out *domain.PolicyObjection
	err := s.update(ctx, func(tx store.Tx) error {
		p, err := s.open(tx, actor, netID, domain.ScopeWrite)
		if err != nil {
			return err
		}
		if err := p.requireActive(); err != nil {
			return err
		}
		if !domain.ValidRecordID(objectionID) {
			return domain.NotFound("policy objection")
		}
		obj, err := tx.GetPolicyObjection(netID, objectionID)
		if err != nil {
			return domain.NotFound("policy objection")
		}
		if obj.MemberID != p.member.ID {
			return domain.Forbidden("only the objecting member may withdraw this objection")
		}
		if obj.Status != domain.PolicyObjectionRecorded {
			return domain.InvalidState("policy objection is already %s", obj.Status)
		}
		now := s.now()
		pending, err := pendingPolicyVersion(tx, netID, now)
		if err != nil {
			return err
		}
		if pending == nil || pending.Version != obj.PolicyVersion {
			return domain.InvalidState("policy version %d is no longer pending; objection cannot be withdrawn", obj.PolicyVersion)
		}
		ok, err := tx.WithdrawPolicyObjection(netID, obj.ID, now)
		if err != nil {
			return err
		}
		if !ok {
			return domain.InvalidState("policy objection could not be withdrawn")
		}
		if err := s.audit(tx, p, auditEntry{
			Type:       domain.ActorMember,
			Action:     domain.ActPolicyObjectionWithdrawn,
			TargetType: "policy_objection",
			TargetID:   obj.ID,
			Subjects:   []string{p.member.ID},
			Before:     map[string]any{"policy_version": obj.PolicyVersion, "status": string(domain.PolicyObjectionRecorded)},
			After:      map[string]any{"policy_version": obj.PolicyVersion, "status": string(domain.PolicyObjectionWithdrawn)},
		}); err != nil {
			return err
		}
		out, err = tx.GetPolicyObjection(netID, obj.ID)
		return err
	})
	return out, err
}

// RespondPolicyObjection records a lasting network administrator's written
// governance response to a recorded policy objection and notifies the objector.
func (s *Service) RespondPolicyObjection(ctx context.Context, actor domain.Actor, netID, objectionID, response string) (*domain.PolicyObjection, error) {
	var out *domain.PolicyObjection
	err := s.update(ctx, func(tx store.Tx) error {
		p, err := s.open(tx, actor, netID, domain.ScopeWrite)
		if err != nil {
			return err
		}
		if err := p.requireAdmin(); err != nil {
			return err
		}
		if err := p.requireLasting(); err != nil {
			return err
		}
		if !domain.ValidRecordID(objectionID) {
			return domain.NotFound("policy objection")
		}
		resp := strings.TrimSpace(response)
		if resp == "" {
			return domain.Invalid("response", "required")
		}
		if err := boundedText("response", resp, maxReasonLen); err != nil {
			return err
		}
		obj, err := tx.GetPolicyObjection(netID, objectionID)
		if err != nil {
			return domain.NotFound("policy objection")
		}
		if obj.Status != domain.PolicyObjectionRecorded {
			return domain.InvalidState("cannot respond to a %s policy objection", obj.Status)
		}
		if obj.RespondedAt != nil {
			return domain.InvalidState("this policy objection already has a response")
		}
		now := s.now()
		ok, err := tx.RespondPolicyObjection(netID, obj.ID, p.memberID(), resp, now)
		if err != nil {
			return err
		}
		if !ok {
			return domain.InvalidState("policy objection could not be updated")
		}
		if err := s.audit(tx, p, auditEntry{
			Type:       domain.ActorAdmin,
			Action:     domain.ActPolicyObjectionResponded,
			TargetType: "policy_objection",
			TargetID:   obj.ID,
			Subjects:   []string{obj.MemberID},
			After:      map[string]any{"policy_version": obj.PolicyVersion, "status": string(obj.Status)},
		}); err != nil {
			return err
		}
		if err := s.notify(tx, netID, obj.MemberID, NotifPolicyObjectionResponded,
			"Response to your policy objection",
			"An administrator recorded a response to your objection on policy version "+strconv.Itoa(obj.PolicyVersion)+".",
			"/policy", ""); err != nil {
			return err
		}
		out, err = tx.GetPolicyObjection(netID, obj.ID)
		return err
	})
	return out, err
}

// ListPolicyObjections returns objections for policyVersion. Network
// administrators (and System actors) see full records; ordinary members receive
// only the privacy-preserving PolicyObjectionSummary (aggregate counts,
// anonymized reasons/responses, and Mine: true for their own objection).
func (s *Service) ListPolicyObjections(ctx context.Context, actor domain.Actor, netID string, policyVersion int) (*PolicyObjectionsView, error) {
	if policyVersion <= 0 {
		return nil, domain.Invalid("policy_version", "must be positive")
	}
	var out *PolicyObjectionsView
	err := s.view(ctx, func(tx store.Tx) error {
		p, err := s.open(tx, actor, netID, domain.ScopeRead)
		if err != nil {
			return err
		}
		if !p.actor.System && (p.member == nil || p.member.Status == domain.MemberPending) {
			return domain.Forbidden("membership cannot view policy objections")
		}
		rows, err := tx.ListPolicyObjections(netID, policyVersion)
		if err != nil {
			return err
		}
		isAdmin := p.actor.System || p.requireAdmin() == nil
		summary := domain.PolicyObjectionSummary{
			PolicyVersion: policyVersion,
			TotalCount:    len(rows),
			Objections:    make([]domain.PolicyObjectionItem, 0, len(rows)),
		}
		var full []domain.PolicyObjection
		if isAdmin {
			full = make([]domain.PolicyObjection, 0, len(rows))
		}
		for _, r := range rows {
			if r.Status == domain.PolicyObjectionRecorded {
				summary.RecordedCount++
			} else {
				summary.WithdrawnCount++
			}
			mine := p.member != nil && r.MemberID == p.member.ID
			if r.Status == domain.PolicyObjectionRecorded || mine {
				item := domain.PolicyObjectionItem{
					Status:        r.Status,
					Reason:        r.Reason,
					AdminResponse: r.AdminResponse,
					RespondedAt:   r.RespondedAt,
					CreatedAt:     r.CreatedAt,
					WithdrawnAt:   r.WithdrawnAt,
					Mine:          mine,
				}
				if mine {
					item.ID = r.ID
				}
				summary.Objections = append(summary.Objections, item)
			}
			if isAdmin {
				full = append(full, *r)
			}
		}
		out = &PolicyObjectionsView{
			PolicyVersion: policyVersion,
			Summary:       summary,
			Objections:    full,
		}
		return nil
	})
	return out, err
}
