package service

import (
	"context"
	"strings"
	"time"

	"github.com/djshellshoxxx/circula/internal/domain"
	store "github.com/djshellshoxxx/circula/internal/repository"
)

// Notification kinds for optional community-nominated reviewers.
const (
	NotifReviewerNominated          = "governance.reviewer_nominated"
	NotifReviewerNominationOpen     = "governance.reviewer_nomination_open"
	NotifReviewerNominationDeclined = "governance.reviewer_nomination_declined"
	NotifReviewerNominationObjected = "governance.reviewer_nomination_objected"
	NotifReviewerNominationConfirm  = "governance.reviewer_nomination_confirmed"
)

// NominationObjectionItem is the privacy-preserving member view of an objection
// recorded during a reviewer nomination's 48-hour objection period.
type NominationObjectionItem struct {
	ID        string // populated only when Mine or admin
	MemberID  string // populated only for admins/system
	Reason    string
	CreatedAt time.Time
	Mine      bool
}

// ReviewerNominationView wraps a nomination with privacy-filtered provenance
// and objections. NomineeMemberID remains visible to active members during
// review/objection so the community knows who is proposed as a reviewer.
type ReviewerNominationView struct {
	Nomination     domain.ReviewerNomination
	ObjectionCount int
	Objections     []NominationObjectionItem
}

// requireNotRecused permanently bars a reviewer or administrator who recorded
// a conflict-of-interest self-recusal on the specified target.
func (s *Service) requireNotRecused(tx store.Tx, netID string, targetType domain.RecusalTargetType, targetID, memberID string) error {
	recused, err := tx.IsReviewerRecused(netID, memberID, targetType, targetID)
	if err != nil {
		return err
	}
	if recused {
		return domain.Forbidden("you have recused yourself from this %s due to a declared conflict of interest", targetType)
	}
	return nil
}

// RecordReviewerRecusal lets any active reviewer or administrator declare a
// permanent, immutable conflict-of-interest self-recusal on a dispute,
// challenge, or governance proposal.
func (s *Service) RecordReviewerRecusal(ctx context.Context, actor domain.Actor, netID string, targetType domain.RecusalTargetType, targetID, reason string) (*domain.ReviewerRecusal, error) {
	var out *domain.ReviewerRecusal
	err := s.update(ctx, func(tx store.Tx) error {
		p, err := s.open(tx, actor, netID, domain.ScopeWrite)
		if err != nil {
			return err
		}
		if err := p.requireDecider(); err != nil {
			return err
		}
		if !targetType.Valid() {
			return domain.Invalid("target_type", "must be dispute, challenge or governance_proposal")
		}
		if !domain.ValidRecordID(targetID) {
			return domain.NotFound(string(targetType))
		}
		why := strings.TrimSpace(reason)
		if err := boundedText("reason", why, maxReasonLen); err != nil {
			return err
		}
		switch targetType {
		case domain.RecusalTargetDispute:
			if _, err := tx.GetDispute(netID, targetID); err != nil {
				return domain.NotFound("dispute")
			}
		case domain.RecusalTargetChallenge:
			if _, err := tx.GetChallenge(netID, targetID); err != nil {
				return domain.NotFound("challenge")
			}
		case domain.RecusalTargetProposal:
			if _, err := tx.GetGovernanceProposal(netID, targetID); err != nil {
				return domain.NotFound("governance proposal")
			}
		}
		if already, err := tx.IsReviewerRecused(netID, p.member.ID, targetType, targetID); err != nil {
			return err
		} else if already {
			return domain.Errf(domain.CodeConflict, "you have already recused yourself from this %s", targetType)
		}
		rec := &domain.ReviewerRecusal{
			ID:         s.id(),
			NetworkID:  netID,
			MemberID:   p.member.ID,
			TargetType: targetType,
			TargetID:   targetID,
			Reason:     why,
			CreatedAt:  s.now(),
		}
		if err := tx.InsertReviewerRecusal(rec); err != nil {
			return err
		}
		if err := s.audit(tx, p, auditEntry{
			Type:       p.deciderType(),
			Action:     domain.ActGovernanceConflictRecusal,
			TargetType: string(targetType),
			TargetID:   targetID,
			Reason:     why,
			Subjects:   []string{p.member.ID},
			After:      map[string]any{"target_type": string(targetType), "recused": true},
		}); err != nil {
			return err
		}
		out = rec
		return nil
	})
	return out, err
}

// ListReviewerRecusals returns all recusals for administrators/system actors,
// or only the caller's own recusals for reviewers.
func (s *Service) ListReviewerRecusals(ctx context.Context, actor domain.Actor, netID string, targetType domain.RecusalTargetType, targetID string) ([]*domain.ReviewerRecusal, error) {
	if targetType != "" && !targetType.Valid() {
		return nil, domain.Invalid("target_type", "must be dispute, challenge or governance_proposal")
	}
	if targetID != "" && !domain.ValidRecordID(targetID) {
		return nil, domain.Invalid("target_id", "invalid record id")
	}
	var out []*domain.ReviewerRecusal
	err := s.view(ctx, func(tx store.Tx) error {
		p, err := s.open(tx, actor, netID, domain.ScopeRead)
		if err != nil {
			return err
		}
		if !p.actor.System && p.requireDecider() != nil {
			return domain.Forbidden("reviewer or administrator role required")
		}
		rows, err := tx.ListReviewerRecusals(netID, targetType, targetID)
		if err != nil {
			return err
		}
		if p.actor.System || p.requireAdmin() == nil {
			out = rows
			return nil
		}
		for _, r := range rows {
			if p.member != nil && r.MemberID == p.member.ID {
				out = append(out, r)
			}
		}
		return nil
	})
	return out, err
}

// NominateReviewer lets any active member nominate another active member (who
// does not already hold RoleReviewer) as a candidate reviewer. Voluntary
// acceptance is required before the 48-hour objection period opens.
func (s *Service) NominateReviewer(ctx context.Context, actor domain.Actor, netID, nomineeMemberID, rationale string) (*domain.ReviewerNomination, error) {
	var out *domain.ReviewerNomination
	err := s.update(ctx, func(tx store.Tx) error {
		p, err := s.open(tx, actor, netID, domain.ScopeWrite)
		if err != nil {
			return err
		}
		if err := p.requireActive(); err != nil {
			return err
		}
		if !domain.ValidRecordID(nomineeMemberID) {
			return domain.NotFound("member")
		}
		if nomineeMemberID == p.member.ID {
			return domain.Forbidden("members cannot nominate themselves as a reviewer")
		}
		if err := requireReason(rationale); err != nil {
			return err
		}
		nominee, err := tx.GetMember(netID, nomineeMemberID)
		if err != nil {
			return domain.NotFound("member")
		}
		if nominee.Status != domain.MemberActive {
			return domain.InvalidState("only an active member can be nominated as a reviewer")
		}
		if nominee.HasRole(domain.RoleReviewer) {
			return domain.InvalidState("member already holds the reviewer role")
		}
		nom := &domain.ReviewerNomination{
			ID:                s.id(),
			NetworkID:         netID,
			NomineeMemberID:   nominee.ID,
			NominatorMemberID: p.member.ID,
			Rationale:         strings.TrimSpace(rationale),
			Status:            domain.NominationPending,
			CreatedAt:         s.now(),
		}
		if err := tx.InsertReviewerNomination(nom); err != nil {
			return err
		}
		if err := s.audit(tx, p, auditEntry{
			Type:       domain.ActorMember,
			Action:     domain.ActReviewerNominated,
			TargetType: "reviewer_nomination",
			TargetID:   nom.ID,
			Subjects:   []string{nominee.ID},
			After:      map[string]any{"status": string(nom.Status), "nominee_member_id": nominee.ID},
		}); err != nil {
			return err
		}
		if err := s.notify(tx, netID, nominee.ID, NotifReviewerNominated,
			"You were nominated as a reviewer",
			"A member nominated you to serve as a dispute reviewer. You may accept or decline voluntarily.",
			"/governance/nominations/"+nom.ID, ""); err != nil {
			return err
		}
		out = nom
		return nil
	})
	return out, err
}

// RespondReviewerNomination records the nominee's voluntary consent. Accepting
// opens the approved 48-hour community objection period and notifies all active
// members; declining ends the nomination immediately.
func (s *Service) RespondReviewerNomination(ctx context.Context, actor domain.Actor, netID, nominationID string, accept bool) (*domain.ReviewerNomination, error) {
	var out *domain.ReviewerNomination
	err := s.update(ctx, func(tx store.Tx) error {
		p, err := s.open(tx, actor, netID, domain.ScopeWrite)
		if err != nil {
			return err
		}
		if err := p.requireActive(); err != nil {
			return err
		}
		if !domain.ValidRecordID(nominationID) {
			return domain.NotFound("reviewer nomination")
		}
		nom, err := tx.GetReviewerNomination(netID, nominationID)
		if err != nil {
			return domain.NotFound("reviewer nomination")
		}
		if p.member.ID != nom.NomineeMemberID {
			return domain.Forbidden("only the nominee may accept or decline this nomination")
		}
		if nom.Status != domain.NominationPending {
			return domain.InvalidState("nomination is %s and already responded to", nom.Status)
		}
		now := s.now()
		if !accept {
			ok, err := tx.DeclineReviewerNomination(netID, nom.ID, now)
			if err != nil {
				return err
			}
			if !ok {
				return domain.InvalidState("nomination is no longer pending")
			}
			if err := s.audit(tx, p, auditEntry{
				Type:       domain.ActorMember,
				Action:     domain.ActReviewerNominationDeclined,
				TargetType: "reviewer_nomination",
				TargetID:   nom.ID,
				Subjects:   []string{nom.NomineeMemberID},
				Before:     map[string]any{"status": string(domain.NominationPending)},
				After:      map[string]any{"status": string(domain.NominationDeclined)},
			}); err != nil {
				return err
			}
			if err := s.notify(tx, netID, nom.NominatorMemberID, NotifReviewerNominationDeclined,
				"Reviewer nomination declined",
				"The nominated member declined the reviewer nomination.",
				"/governance/nominations/"+nom.ID, ""); err != nil {
				return err
			}
		} else {
			ends := now.Add(domain.GovernanceObjectionWindow)
			ok, err := tx.AcceptReviewerNomination(netID, nom.ID, now, ends)
			if err != nil {
				return err
			}
			if !ok {
				return domain.InvalidState("nomination is no longer pending")
			}
			if err := s.audit(tx, p, auditEntry{
				Type:       domain.ActorMember,
				Action:     domain.ActReviewerNominationAccepted,
				TargetType: "reviewer_nomination",
				TargetID:   nom.ID,
				Subjects:   []string{nom.NomineeMemberID},
				Before:     map[string]any{"status": string(domain.NominationPending)},
				After:      map[string]any{"status": string(domain.NominationObjectionPeriod), "objection_ends_at": ends.UnixMilli()},
			}); err != nil {
				return err
			}
			notice := inboxNotice(NotifReviewerNominationOpen, "Reviewer nomination objection period open",
				"A nominated reviewer accepted. Active members other than the nominee and nominator may object within 48 hours.",
				"/governance/nominations/"+nom.ID)
			if err := s.notifyActive(tx, netID, "", notice); err != nil {
				return err
			}
		}
		out, err = tx.GetReviewerNomination(netID, nom.ID)
		return err
	})
	return out, err
}

// ObjectReviewerNomination lets any active member other than the nominee or
// nominator record an objection during the 48-hour window. Any objection stops
// confirmation so the community retains veto power over unwanted appointments.
func (s *Service) ObjectReviewerNomination(ctx context.Context, actor domain.Actor, netID, nominationID, reason string) (*domain.ReviewerNominationObjection, error) {
	var out *domain.ReviewerNominationObjection
	err := s.update(ctx, func(tx store.Tx) error {
		p, err := s.open(tx, actor, netID, domain.ScopeWrite)
		if err != nil {
			return err
		}
		if err := p.requireActive(); err != nil {
			return err
		}
		if !domain.ValidRecordID(nominationID) {
			return domain.NotFound("reviewer nomination")
		}
		nom, err := tx.GetReviewerNomination(netID, nominationID)
		if err != nil {
			return domain.NotFound("reviewer nomination")
		}
		if p.member.ID == nom.NomineeMemberID || p.member.ID == nom.NominatorMemberID {
			return domain.Forbidden("the nominee and nominator cannot object to this nomination")
		}
		if nom.Status != domain.NominationObjectionPeriod && nom.Status != domain.NominationObjected {
			return domain.InvalidState("nomination is %s; objections are only accepted during the objection period", nom.Status)
		}
		now := s.now()
		if nom.ObjectionEndsAt == nil || !now.Before(*nom.ObjectionEndsAt) {
			return domain.InvalidState("the 48-hour objection period has ended")
		}
		if err := requireReason(reason); err != nil {
			return err
		}
		obj := &domain.ReviewerNominationObjection{
			ID:           s.id(),
			NominationID: nom.ID,
			NetworkID:    netID,
			MemberID:     p.member.ID,
			Reason:       strings.TrimSpace(reason),
			CreatedAt:    now,
		}
		if err := tx.InsertReviewerNominationObjection(obj); err != nil {
			return err
		}
		if nom.Status == domain.NominationObjectionPeriod {
			ok, err := tx.MarkReviewerNominationObjected(netID, nom.ID)
			if err != nil {
				return err
			}
			if !ok {
				return domain.InvalidState("nomination state changed while recording objection")
			}
		}
		if err := s.audit(tx, p, auditEntry{
			Type:       domain.ActorMember,
			Action:     domain.ActReviewerNominationObjected,
			TargetType: "reviewer_nomination",
			TargetID:   nom.ID,
			Subjects:   []string{p.member.ID},
			After:      map[string]any{"nomination_id": nom.ID, "status": string(domain.NominationObjected)},
		}); err != nil {
			return err
		}
		admins, err := adminMemberIDs(tx, netID)
		if err != nil {
			return err
		}
		notice := inboxNotice(NotifReviewerNominationObjected, "Reviewer nomination stopped by objection",
			"A member objected during the 48-hour objection period. The reviewer nomination will not be confirmed.",
			"/governance/nominations/"+nom.ID)
		if err := s.notifyRecipients(tx, netID, append(admins, nom.NomineeMemberID), "", notice); err != nil {
			return err
		}
		out = obj
		return nil
	})
	return out, err
}

// ConfirmReviewerNomination confirms an unobjected nomination after its 48-hour
// objection window has passed and atomically grants RoleReviewer. Only a
// lasting administrator (never break-glass, never a 14-day temporary recovery
// administrator, and never the nominee) may confirm, and the nominee must not
// be within the AUD4-F02 72-hour credential recovery cooldown.
func (s *Service) ConfirmReviewerNomination(ctx context.Context, actor domain.Actor, netID, nominationID string) (*domain.ReviewerNomination, error) {
	var out *domain.ReviewerNomination
	err := s.update(ctx, func(tx store.Tx) error {
		p, err := s.open(tx, actor, netID, domain.ScopeWrite)
		if err != nil {
			return err
		}
		if err := p.requireAdmin(); err != nil {
			return err
		}
		if err := p.requireLasting(); err != nil { // refuses bgAdmin
			return err
		}
		if p.tempAdmin { // refuses GOV-021 14-day temporary recovery admin
			return domain.Forbidden("a temporary administrator cannot confirm a reviewer nomination")
		}
		if !domain.ValidRecordID(nominationID) {
			return domain.NotFound("reviewer nomination")
		}
		nom, err := tx.GetReviewerNomination(netID, nominationID)
		if err != nil {
			return domain.NotFound("reviewer nomination")
		}
		if p.member != nil && p.member.ID == nom.NomineeMemberID {
			return domain.Forbidden("the nominee cannot confirm their own reviewer nomination")
		}
		objs, err := tx.ListReviewerNominationObjections(netID, nom.ID)
		if err != nil {
			return err
		}
		if nom.Status == domain.NominationObjected || len(objs) > 0 {
			return domain.InvalidState("nomination was stopped by a community objection")
		}
		if nom.Status != domain.NominationObjectionPeriod {
			return domain.InvalidState("nomination is %s; only an accepted nomination past its objection period can be confirmed", nom.Status)
		}
		now := s.now()
		if nom.ObjectionEndsAt == nil || now.Before(*nom.ObjectionEndsAt) {
			return domain.InvalidState("the 48-hour objection period has not ended")
		}
		nominee, err := tx.GetMember(netID, nom.NomineeMemberID)
		if err != nil {
			return domain.NotFound("member")
		}
		if nominee.Status != domain.MemberActive {
			return domain.InvalidState("the nominee is no longer an active member")
		}
		if nominee.HasRole(domain.RoleReviewer) {
			return domain.InvalidState("the nominee already holds the reviewer role")
		}
		if err := s.requireCredentialCooldown(tx, nominee.PersonID); err != nil { // AUD4-F02
			return err
		}
		roleID, err := s.grantRoleTx(tx, p, nominee, domain.RoleReviewer, p.memberID(), now)
		if err != nil {
			return err
		}
		ok, err := tx.ConfirmReviewerNomination(netID, nom.ID, p.memberID(), roleID, now)
		if err != nil {
			return err
		}
		if !ok {
			return domain.InvalidState("nomination could not be confirmed")
		}
		if err := s.audit(tx, p, auditEntry{
			Type:       domain.ActorAdmin,
			Action:     domain.ActRoleGranted,
			TargetType: "member",
			TargetID:   nominee.ID,
			Subjects:   []string{nominee.ID},
			After:      map[string]any{"role": string(domain.RoleReviewer), "reviewer_nomination": nom.ID},
		}); err != nil {
			return err
		}
		if err := s.audit(tx, p, auditEntry{
			Type:       domain.ActorAdmin,
			Action:     domain.ActReviewerNominationConfirm,
			TargetType: "reviewer_nomination",
			TargetID:   nom.ID,
			Subjects:   []string{nominee.ID},
			Before:     map[string]any{"status": string(domain.NominationObjectionPeriod)},
			After:      map[string]any{"status": string(domain.NominationConfirmed), "role_assignment_id": roleID},
		}); err != nil {
			return err
		}
		if err := s.notify(tx, netID, nominee.ID, NotifReviewerNominationConfirm,
			"Reviewer nomination confirmed",
			"Your reviewer nomination completed the 48-hour objection period and you now hold the reviewer role.",
			"/governance/nominations/"+nom.ID, ""); err != nil {
			return err
		}
		out, err = tx.GetReviewerNomination(netID, nom.ID)
		return err
	})
	return out, err
}

// ListReviewerNominations returns privacy-filtered views of reviewer nominations.
func (s *Service) ListReviewerNominations(ctx context.Context, actor domain.Actor, netID string, pg Page) ([]*ReviewerNominationView, error) {
	var out []*ReviewerNominationView
	err := s.view(ctx, func(tx store.Tx) error {
		p, err := s.open(tx, actor, netID, domain.ScopeRead)
		if err != nil {
			return err
		}
		if !p.actor.System && (p.member == nil || p.member.Status == domain.MemberPending) {
			return domain.Forbidden("membership cannot view reviewer nominations")
		}
		if err := validatePageIDs(pg.AfterID); err != nil {
			return err
		}
		noms, err := tx.ListReviewerNominations(netID, pg.AfterID, clampPage(pg))
		if err != nil {
			return err
		}
		isAdmin := p.actor.System || p.requireAdmin() == nil
		out = make([]*ReviewerNominationView, 0, len(noms))
		for _, nom := range noms {
			copyNom := *nom
			if !isAdmin && (p.member == nil || copyNom.NominatorMemberID != p.member.ID) {
				copyNom.NominatorMemberID = ""
			}
			if !isAdmin {
				copyNom.ConfirmedBy = ""
			}
			objs, err := tx.ListReviewerNominationObjections(netID, nom.ID)
			if err != nil {
				return err
			}
			items := make([]NominationObjectionItem, 0, len(objs))
			for _, o := range objs {
				mine := p.member != nil && o.MemberID == p.member.ID
				item := NominationObjectionItem{
					Reason:    o.Reason,
					CreatedAt: o.CreatedAt,
					Mine:      mine,
				}
				if isAdmin || mine {
					item.ID = o.ID
				}
				if isAdmin {
					item.MemberID = o.MemberID
				}
				items = append(items, item)
			}
			out = append(out, &ReviewerNominationView{
				Nomination:     copyNom,
				ObjectionCount: len(objs),
				Objections:     items,
			})
		}
		return nil
	})
	return out, err
}
