package service

import (
	"context"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/djshellshoxxx/circula/internal/domain"
	store "github.com/djshellshoxxx/circula/internal/repository"
)

const (
	maxProposalTitleLen = 120
	maxProposalBodyLen  = 2000
)

// Notification kinds for community governance proposals.
const (
	NotifProposalObjectionPeriod   = "governance.proposal_objection_period"
	NotifProposalObjectionReceived = "governance.proposal_objection_received"
	NotifProposalFinalized         = "governance.proposal_finalized"
)

// GovernanceProposalInput creates a new voluntary, non-binding community
// governance proposal.
type GovernanceProposalInput struct {
	Category       domain.GovernanceProposalCategory
	Title          string
	Body           string
	Rationale      string
	IdempotencyKey string `json:"-"`
}

// GovernanceProposalReviewInput records an independent reviewer's written
// recommendation and mandatory conflict-of-interest attestation.
type GovernanceProposalReviewInput struct {
	Recommendation   domain.ProposalRecommendation
	Rationale        string
	ConflictAttested bool
	ReviewNotes      string
}

// ProposalReviewView omits ReviewerMemberID for ordinary members.
type ProposalReviewView struct {
	Recommendation   domain.ProposalRecommendation
	Rationale        string
	ConflictAttested bool
	CreatedAt        time.Time
	ReviewerMemberID string // populated for admins/system and caller's own review
	Mine             bool
}

// ProposalObjectionItem is the privacy-preserving member view of an objection
// recorded during a proposal's 48-hour objection period.
type ProposalObjectionItem struct {
	ID        string // populated only when Mine or admin
	MemberID  string // populated only for admins/system
	Reason    string
	CreatedAt time.Time
	Mine      bool
}

// GovernanceProposalView wraps a proposal with privacy-filtered reviews and
// objections.
type GovernanceProposalView struct {
	Proposal       domain.GovernanceProposal
	Mine           bool
	ReviewCount    int
	Reviews        []ProposalReviewView
	ObjectionCount int
	Objections     []ProposalObjectionItem
}

func requireBoundedField(field, val string, max int) (string, error) {
	v := strings.TrimSpace(val)
	if v == "" {
		return "", domain.Invalid(field, "required")
	}
	if utf8.RuneCountInString(v) > max {
		return "", domain.Invalid(field, "too long")
	}
	return v, nil
}

// CreateGovernanceProposal lets any active member submit a voluntary,
// non-binding governance proposal (expires after domain.GovernanceProposalTTL).
func (s *Service) CreateGovernanceProposal(ctx context.Context, actor domain.Actor, netID string, in GovernanceProposalInput) (*domain.GovernanceProposal, error) {
	var out *domain.GovernanceProposal
	err := s.update(ctx, func(tx store.Tx) error {
		p, err := s.open(tx, actor, netID, domain.ScopeWrite)
		if err != nil {
			return err
		}
		if err := p.requireActive(); err != nil {
			return err
		}
		create := func() (string, error) {
			if !in.Category.Valid() {
				return "", domain.Invalid("category", "must be policy_change, community_rule, reviewer_nomination or operational_change")
			}
			title, err := requireBoundedField("title", in.Title, maxProposalTitleLen)
			if err != nil {
				return "", err
			}
			body, err := requireBoundedField("body", in.Body, maxProposalBodyLen)
			if err != nil {
				return "", err
			}
			rationale, err := requireBoundedField("rationale", in.Rationale, maxReasonLen)
			if err != nil {
				return "", err
			}
			now := s.now()
			prop := &domain.GovernanceProposal{
				ID:             s.id(),
				NetworkID:      netID,
				AuthorMemberID: p.member.ID,
				Category:       in.Category,
				Title:          title,
				Body:           body,
				Rationale:      rationale,
				Status:         domain.ProposalSubmitted,
				ExpiresAt:      now.Add(domain.GovernanceProposalTTL),
				CreatedAt:      now,
				UpdatedAt:      now,
			}
			if err := tx.InsertGovernanceProposal(prop); err != nil {
				return "", err
			}
			if err := s.audit(tx, p, auditEntry{
				Type:       domain.ActorMember,
				Action:     domain.ActGovernanceProposalSubmitted,
				TargetType: "governance_proposal",
				TargetID:   prop.ID,
				IdemRef:    keyRefIfSet(in.IdempotencyKey),
				Subjects:   []string{p.member.ID},
				After:      map[string]any{"category": string(prop.Category), "status": string(prop.Status)},
			}); err != nil {
				return "", err
			}
			return prop.ID, nil
		}
		load := func(id string) (*domain.GovernanceProposal, error) {
			return tx.GetGovernanceProposal(netID, id)
		}
		if in.IdempotencyKey != "" {
			out, err = idempotent(s, tx, netID, actor, "governance.proposal.create", in.IdempotencyKey,
				map[string]any{"category": in.Category, "title": strings.TrimSpace(in.Title), "body": strings.TrimSpace(in.Body), "rationale": strings.TrimSpace(in.Rationale)},
				create, load)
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

func (s *Service) checkProposalIndependence(tx store.Tx, p *principal, prop *domain.GovernanceProposal) error {
	if p.member.ID == prop.AuthorMemberID {
		return domain.Forbidden("the proposal author cannot review or decide their own proposal")
	}
	if err := s.requireCredentialCooldown(tx, p.member.PersonID); err != nil { // AUD4-F02
		return err
	}
	if err := s.requireNotRecused(tx, p.net.ID, domain.RecusalTargetProposal, prop.ID, p.member.ID); err != nil {
		return err
	}
	return s.requireNoResetByParty(tx, p.net.ID, p.member.PersonID, func(memberID string) error {
		if memberID == prop.AuthorMemberID {
			return domain.Forbidden("conflict of interest: the proposal author reset your credential")
		}
		return nil
	})
}

// ReviewGovernanceProposal records an independent reviewer or lasting admin's
// written recommendation with mandatory conflict-of-interest attestation,
// moving submitted -> under_review (or keeping under_review for additional reviews).
func (s *Service) ReviewGovernanceProposal(ctx context.Context, actor domain.Actor, netID, proposalID string, in GovernanceProposalReviewInput) (*domain.GovernanceProposalReview, error) {
	var out *domain.GovernanceProposalReview
	err := s.update(ctx, func(tx store.Tx) error {
		p, err := s.open(tx, actor, netID, domain.ScopeWrite)
		if err != nil {
			return err
		}
		if err := p.requireDecider(); err != nil {
			return err
		}
		if err := p.requireLastingDecider(); err != nil {
			return err
		}
		if !domain.ValidRecordID(proposalID) {
			return domain.NotFound("governance proposal")
		}
		prop, err := tx.GetGovernanceProposal(netID, proposalID)
		if err != nil {
			return domain.NotFound("governance proposal")
		}
		if err := s.checkProposalIndependence(tx, p, prop); err != nil {
			return err
		}
		now := s.now()
		if prop.Status != domain.ProposalSubmitted && prop.Status != domain.ProposalUnderReview {
			return domain.InvalidState("proposal is %s; only submitted or under_review proposals can be reviewed", prop.Status)
		}
		if !now.Before(prop.DueAt()) {
			return domain.InvalidState("proposal has expired")
		}
		if !in.ConflictAttested {
			return domain.Invalid("conflict_attested", "must attest no conflict of interest")
		}
		if !in.Recommendation.Valid() {
			return domain.Invalid("recommendation", "must be support, concern or object")
		}
		rationale, err := requireBoundedField("rationale", in.Rationale, maxProposalBodyLen)
		if err != nil {
			return err
		}
		notes := strings.TrimSpace(in.ReviewNotes)
		if notes == "" {
			notes = rationale
		} else if err := boundedText("review_notes", notes, maxProposalBodyLen); err != nil {
			return err
		}
		rev := &domain.GovernanceProposalReview{
			ID:               s.id(),
			ProposalID:       prop.ID,
			NetworkID:        netID,
			ReviewerMemberID: p.member.ID,
			Recommendation:   in.Recommendation,
			Rationale:        rationale,
			ConflictAttested: true,
			CreatedAt:        now,
		}
		if err := tx.InsertProposalReview(rev); err != nil {
			return err
		}
		ok, err := tx.MarkProposalUnderReview(netID, prop.ID, notes, now)
		if err != nil {
			return err
		}
		if !ok {
			return domain.InvalidState("proposal is no longer open for review")
		}
		if err := s.audit(tx, p, auditEntry{
			Type:       p.deciderType(),
			Action:     domain.ActGovernanceProposalReviewed,
			TargetType: "governance_proposal",
			TargetID:   prop.ID,
			After:      map[string]any{"status": string(domain.ProposalUnderReview), "recommendation": string(rev.Recommendation)},
		}); err != nil {
			return err
		}
		out = rev
		return nil
	})
	return out, err
}

// OpenProposalObjectionPeriod opens the approved 48-hour community objection
// window on an under_review proposal only after at least one independent review
// exists, and notifies all active members.
func (s *Service) OpenProposalObjectionPeriod(ctx context.Context, actor domain.Actor, netID, proposalID string) (*domain.GovernanceProposal, error) {
	var out *domain.GovernanceProposal
	err := s.update(ctx, func(tx store.Tx) error {
		p, err := s.open(tx, actor, netID, domain.ScopeWrite)
		if err != nil {
			return err
		}
		if err := p.requireDecider(); err != nil {
			return err
		}
		if err := p.requireLastingDecider(); err != nil {
			return err
		}
		if !domain.ValidRecordID(proposalID) {
			return domain.NotFound("governance proposal")
		}
		prop, err := tx.GetGovernanceProposal(netID, proposalID)
		if err != nil {
			return domain.NotFound("governance proposal")
		}
		if err := s.checkProposalIndependence(tx, p, prop); err != nil {
			return err
		}
		now := s.now()
		if prop.Status != domain.ProposalUnderReview {
			return domain.InvalidState("proposal is %s; only under_review proposals can enter the objection period", prop.Status)
		}
		if !now.Before(prop.DueAt()) {
			return domain.InvalidState("proposal has expired")
		}
		revs, err := tx.ListProposalReviews(netID, prop.ID)
		if err != nil {
			return err
		}
		if len(revs) == 0 {
			return domain.InvalidState("at least one independent review is required before opening the objection period")
		}
		ends := now.Add(domain.GovernanceObjectionWindow)
		ok, err := tx.OpenProposalObjectionPeriod(netID, prop.ID, ends, now)
		if err != nil {
			return err
		}
		if !ok {
			return domain.InvalidState("proposal is no longer under review")
		}
		if err := s.audit(tx, p, auditEntry{
			Type:       p.deciderType(),
			Action:     domain.ActGovernanceProposalObjOpened,
			TargetType: "governance_proposal",
			TargetID:   prop.ID,
			Before:     map[string]any{"status": string(domain.ProposalUnderReview)},
			After:      map[string]any{"status": string(domain.ProposalObjectionPeriod), "objection_ends_at": ends.UnixMilli()},
		}); err != nil {
			return err
		}
		notice := inboxNotice(NotifProposalObjectionPeriod, "Governance proposal objection period open",
			"A governance proposal entered its 48-hour community objection period. Members may record objections before it closes.",
			"/governance/proposals/"+prop.ID)
		if err := s.notifyActive(tx, netID, "", notice); err != nil {
			return err
		}
		out, err = tx.GetGovernanceProposal(netID, prop.ID)
		return err
	})
	return out, err
}

// ObjectGovernanceProposal lets any active member other than the author record
// an objection during the proposal's 48-hour objection window.
func (s *Service) ObjectGovernanceProposal(ctx context.Context, actor domain.Actor, netID, proposalID, reason string) (*domain.GovernanceProposalObjection, error) {
	var out *domain.GovernanceProposalObjection
	err := s.update(ctx, func(tx store.Tx) error {
		p, err := s.open(tx, actor, netID, domain.ScopeWrite)
		if err != nil {
			return err
		}
		if err := p.requireActive(); err != nil {
			return err
		}
		if !domain.ValidRecordID(proposalID) {
			return domain.NotFound("governance proposal")
		}
		prop, err := tx.GetGovernanceProposal(netID, proposalID)
		if err != nil {
			return domain.NotFound("governance proposal")
		}
		if p.member.ID == prop.AuthorMemberID {
			return domain.Forbidden("the proposal author cannot object to their own proposal")
		}
		if prop.Status != domain.ProposalObjectionPeriod {
			return domain.InvalidState("proposal is %s; objections are only accepted during the objection period", prop.Status)
		}
		now := s.now()
		if prop.ObjectionEndsAt == nil || !now.Before(*prop.ObjectionEndsAt) {
			return domain.InvalidState("the 48-hour objection period has ended")
		}
		if err := requireReason(reason); err != nil {
			return err
		}
		obj := &domain.GovernanceProposalObjection{
			ID:         s.id(),
			ProposalID: prop.ID,
			NetworkID:  netID,
			MemberID:   p.member.ID,
			Reason:     strings.TrimSpace(reason),
			CreatedAt:  now,
		}
		if err := tx.InsertProposalObjection(obj); err != nil {
			return err
		}
		if err := s.audit(tx, p, auditEntry{
			Type:       domain.ActorMember,
			Action:     domain.ActGovernanceProposalObjected,
			TargetType: "governance_proposal",
			TargetID:   prop.ID,
			Subjects:   []string{p.member.ID},
			After:      map[string]any{"proposal_id": prop.ID, "status": string(prop.Status)},
		}); err != nil {
			return err
		}
		admins, err := adminMemberIDs(tx, netID)
		if err != nil {
			return err
		}
		notice := inboxNotice(NotifProposalObjectionReceived, "Governance proposal objection received",
			"A member recorded an objection during a proposal's 48-hour objection period.",
			"/governance/proposals/"+prop.ID)
		if err := s.notifyRecipients(tx, netID, admins, "", notice); err != nil {
			return err
		}
		out = obj
		return nil
	})
	return out, err
}

// FinalizeGovernanceProposal records the final non-binding governance
// disposition (approved_for_adoption or declined) after the 48-hour objection
// window ends. It never mutates policies, balances, or roles directly.
func (s *Service) FinalizeGovernanceProposal(ctx context.Context, actor domain.Actor, netID, proposalID string, decision domain.GovernanceProposalStatus, rationale string) (*domain.GovernanceProposal, error) {
	var out *domain.GovernanceProposal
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
		if decision != domain.ProposalApprovedForAdoption && decision != domain.ProposalDeclined {
			return domain.Invalid("decision", "must be approved_for_adoption or declined")
		}
		why, err := requireBoundedField("rationale", rationale, maxProposalBodyLen)
		if err != nil {
			return err
		}
		if !domain.ValidRecordID(proposalID) {
			return domain.NotFound("governance proposal")
		}
		prop, err := tx.GetGovernanceProposal(netID, proposalID)
		if err != nil {
			return domain.NotFound("governance proposal")
		}
		if err := s.checkProposalIndependence(tx, p, prop); err != nil {
			return err
		}
		if prop.Status != domain.ProposalObjectionPeriod {
			return domain.InvalidState("proposal is %s; only a proposal in its objection period can be finalized", prop.Status)
		}
		now := s.now()
		if prop.ObjectionEndsAt == nil || now.Before(*prop.ObjectionEndsAt) {
			return domain.InvalidState("the 48-hour objection period has not ended")
		}
		objs, err := tx.ListProposalObjections(netID, prop.ID)
		if err != nil {
			return err
		}
		var closedAt *time.Time
		if decision == domain.ProposalDeclined {
			closedAt = &now
		}
		ok, err := tx.FinalizeGovernanceProposal(netID, prop.ID, decision, why, closedAt, now)
		if err != nil {
			return err
		}
		if !ok {
			return domain.InvalidState("proposal could not be finalized")
		}
		if err := s.audit(tx, p, auditEntry{
			Type:       domain.ActorAdmin,
			Action:     domain.ActGovernanceProposalFinalized,
			TargetType: "governance_proposal",
			TargetID:   prop.ID,
			Before:     map[string]any{"status": string(domain.ProposalObjectionPeriod)},
			After:      map[string]any{"status": string(decision), "objection_count": len(objs)},
		}); err != nil {
			return err
		}
		notice := inboxNotice(NotifProposalFinalized, "Governance proposal decided",
			"A governance proposal completed its objection period and received a final disposition: "+strings.ReplaceAll(string(decision), "_", " ")+".",
			"/governance/proposals/"+prop.ID)
		if err := s.notifyActive(tx, netID, "", notice); err != nil {
			return err
		}
		out, err = tx.GetGovernanceProposal(netID, prop.ID)
		return err
	})
	return out, err
}

// MarkProposalAdopted links an approved_for_adoption proposal to an actual
// audited policy version (when policyVersion is non-nil) or governance record.
func (s *Service) MarkProposalAdopted(ctx context.Context, actor domain.Actor, netID, proposalID string, policyVersion *int, note string) (*domain.GovernanceProposal, error) {
	var out *domain.GovernanceProposal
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
		if err := boundedText("note", strings.TrimSpace(note), maxReasonLen); err != nil {
			return err
		}
		if !domain.ValidRecordID(proposalID) {
			return domain.NotFound("governance proposal")
		}
		prop, err := tx.GetGovernanceProposal(netID, proposalID)
		if err != nil {
			return domain.NotFound("governance proposal")
		}
		if prop.Status != domain.ProposalApprovedForAdoption {
			return domain.InvalidState("proposal is %s; only approved_for_adoption proposals can be marked adopted", prop.Status)
		}
		if policyVersion != nil {
			if *policyVersion <= 0 {
				return domain.Invalid("policy_version", "must be positive")
			}
			if _, err := tx.GetPolicyVersion(netID, *policyVersion); err != nil {
				return domain.Invalid("policy_version", "policy version not found in this network")
			}
		}
		now := s.now()
		ok, err := tx.AdoptGovernanceProposal(netID, prop.ID, policyVersion, now)
		if err != nil {
			return err
		}
		if !ok {
			return domain.InvalidState("proposal could not be marked adopted")
		}
		after := map[string]any{"status": string(domain.ProposalAdopted)}
		if policyVersion != nil {
			after["adopted_policy_version"] = *policyVersion
		}
		if err := s.audit(tx, p, auditEntry{
			Type:       domain.ActorAdmin,
			Action:     domain.ActGovernanceProposalAdopted,
			TargetType: "governance_proposal",
			TargetID:   prop.ID,
			Reason:     strings.TrimSpace(note),
			Before:     map[string]any{"status": string(domain.ProposalApprovedForAdoption)},
			After:      after,
		}); err != nil {
			return err
		}
		out, err = tx.GetGovernanceProposal(netID, prop.ID)
		return err
	})
	return out, err
}

// WithdrawGovernanceProposal lets the proposal author withdraw before closure
// or final disposition.
func (s *Service) WithdrawGovernanceProposal(ctx context.Context, actor domain.Actor, netID, proposalID string) (*domain.GovernanceProposal, error) {
	var out *domain.GovernanceProposal
	err := s.update(ctx, func(tx store.Tx) error {
		p, err := s.open(tx, actor, netID, domain.ScopeWrite)
		if err != nil {
			return err
		}
		if err := p.requireActive(); err != nil {
			return err
		}
		if !domain.ValidRecordID(proposalID) {
			return domain.NotFound("governance proposal")
		}
		prop, err := tx.GetGovernanceProposal(netID, proposalID)
		if err != nil {
			return domain.NotFound("governance proposal")
		}
		if prop.AuthorMemberID != p.member.ID {
			return domain.Forbidden("only the proposal author may withdraw this proposal")
		}
		if !prop.Open() {
			return domain.InvalidState("proposal is %s and cannot be withdrawn", prop.Status)
		}
		now := s.now()
		ok, err := tx.WithdrawGovernanceProposal(netID, prop.ID, now)
		if err != nil {
			return err
		}
		if !ok {
			return domain.InvalidState("proposal could not be withdrawn")
		}
		if err := s.audit(tx, p, auditEntry{
			Type:       domain.ActorMember,
			Action:     domain.ActGovernanceProposalWithdrawn,
			TargetType: "governance_proposal",
			TargetID:   prop.ID,
			Subjects:   []string{p.member.ID},
			Before:     map[string]any{"status": string(prop.Status)},
			After:      map[string]any{"status": string(domain.ProposalWithdrawn)},
		}); err != nil {
			return err
		}
		out, err = tx.GetGovernanceProposal(netID, prop.ID)
		return err
	})
	return out, err
}

// ExpireGovernanceProposals closes open proposals whose due time has passed.
// Wired into cmd/circula/serve.go jobRunner.expire. Idempotent; System only.
func (s *Service) ExpireGovernanceProposals(ctx context.Context, actor domain.Actor) (int, error) {
	if err := requireSystem(actor); err != nil {
		return 0, err
	}
	const batch = 100
	total, after := 0, ""
	for {
		n, last, full := 0, "", false
		err := s.update(ctx, func(tx store.Tx) error {
			n = 0
			now := s.now()
			props, err := tx.ExpiredOpenGovernanceProposals(now, after, batch)
			if err != nil {
				return err
			}
			full = len(props) == batch
			for _, prop := range props {
				last = prop.ID
				ok, err := tx.ExpireGovernanceProposal(prop.NetworkID, prop.ID, now)
				if err != nil {
					return err
				}
				if !ok {
					continue
				}
				if err := s.emit(tx, prop.NetworkID, "", actor.RequestID, auditEntry{
					Type:       domain.ActorSystem,
					Action:     domain.ActGovernanceProposalExpired,
					TargetType: "governance_proposal",
					TargetID:   prop.ID,
					Subjects:   []string{prop.AuthorMemberID},
					Before:     map[string]any{"status": string(prop.Status)},
					After:      map[string]any{"status": string(domain.ProposalExpired)},
				}); err != nil {
					return err
				}
				n++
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

func buildProposalView(tx store.Tx, p *principal, prop *domain.GovernanceProposal) (*GovernanceProposalView, error) {
	isAdmin := p.actor.System || p.requireAdmin() == nil
	mine := p.member != nil && prop.AuthorMemberID == p.member.ID
	copyProp := *prop
	if !isAdmin && !mine {
		copyProp.AuthorMemberID = ""
	}
	revs, err := tx.ListProposalReviews(prop.NetworkID, prop.ID)
	if err != nil {
		return nil, err
	}
	revViews := make([]ProposalReviewView, 0, len(revs))
	for _, r := range revs {
		rMine := p.member != nil && r.ReviewerMemberID == p.member.ID
		rv := ProposalReviewView{
			Recommendation:   r.Recommendation,
			Rationale:        r.Rationale,
			ConflictAttested: r.ConflictAttested,
			CreatedAt:        r.CreatedAt,
			Mine:             rMine,
		}
		if isAdmin || rMine {
			rv.ReviewerMemberID = r.ReviewerMemberID
		}
		revViews = append(revViews, rv)
	}
	objs, err := tx.ListProposalObjections(prop.NetworkID, prop.ID)
	if err != nil {
		return nil, err
	}
	objViews := make([]ProposalObjectionItem, 0, len(objs))
	for _, o := range objs {
		oMine := p.member != nil && o.MemberID == p.member.ID
		ov := ProposalObjectionItem{
			Reason:    o.Reason,
			CreatedAt: o.CreatedAt,
			Mine:      oMine,
		}
		if isAdmin || oMine {
			ov.ID = o.ID
		}
		if isAdmin {
			ov.MemberID = o.MemberID
		}
		objViews = append(objViews, ov)
	}
	return &GovernanceProposalView{
		Proposal:       copyProp,
		Mine:           mine,
		ReviewCount:    len(revs),
		Reviews:        revViews,
		ObjectionCount: len(objs),
		Objections:     objViews,
	}, nil
}

// GetGovernanceProposal returns a privacy-filtered view of one proposal.
func (s *Service) GetGovernanceProposal(ctx context.Context, actor domain.Actor, netID, proposalID string) (*GovernanceProposalView, error) {
	var out *GovernanceProposalView
	err := s.view(ctx, func(tx store.Tx) error {
		p, err := s.open(tx, actor, netID, domain.ScopeRead)
		if err != nil {
			return err
		}
		if !p.actor.System && (p.member == nil || p.member.Status == domain.MemberPending) {
			return domain.Forbidden("membership cannot view governance proposals")
		}
		if !domain.ValidRecordID(proposalID) {
			return domain.NotFound("governance proposal")
		}
		prop, err := tx.GetGovernanceProposal(netID, proposalID)
		if err != nil {
			return domain.NotFound("governance proposal")
		}
		out, err = buildProposalView(tx, p, prop)
		return err
	})
	return out, err
}

// ListGovernanceProposals returns privacy-filtered views of governance proposals.
func (s *Service) ListGovernanceProposals(ctx context.Context, actor domain.Actor, netID string, status domain.GovernanceProposalStatus, pg Page) ([]*GovernanceProposalView, error) {
	var out []*GovernanceProposalView
	err := s.view(ctx, func(tx store.Tx) error {
		p, err := s.open(tx, actor, netID, domain.ScopeRead)
		if err != nil {
			return err
		}
		if !p.actor.System && (p.member == nil || p.member.Status == domain.MemberPending) {
			return domain.Forbidden("membership cannot view governance proposals")
		}
		if err := validatePageIDs(pg.AfterID); err != nil {
			return err
		}
		props, err := tx.ListGovernanceProposals(netID, status, pg.AfterID, clampPage(pg))
		if err != nil {
			return err
		}
		out = make([]*GovernanceProposalView, 0, len(props))
		for _, prop := range props {
			v, err := buildProposalView(tx, p, prop)
			if err != nil {
				return err
			}
			out = append(out, v)
		}
		return nil
	})
	return out, err
}
