package domain

import "time"

// Community governance constants aligned with approved owner parameters
// (GOV-006, GOV-016, GOV-021, docs/DECISIONS.md DEC-021 & Open Semantics).
// No unapproved voting formulas, quorum thresholds, or automatic
// policy-mutation ballots are defined here.
const (
	// GovernanceObjectionWindow is the approved 48-hour community objection
	// period for governance proposals and reviewer nominations.
	GovernanceObjectionWindow = 48 * time.Hour
	// GovernanceProposalTTL is the default open lifetime of a governance proposal.
	GovernanceProposalTTL = 14 * 24 * time.Hour
	// GovernanceFinalizeWindow bounds how long a proposal in its objection
	// period waits for final disposition after the 48-hour window closes.
	GovernanceFinalizeWindow = 7 * 24 * time.Hour
)

// PolicyObjectionStatus is the lifecycle state of a member's objection to a
// scheduled policy change (GOV-006, GOV-016).
type PolicyObjectionStatus string

const (
	PolicyObjectionRecorded  PolicyObjectionStatus = "recorded"
	PolicyObjectionWithdrawn PolicyObjectionStatus = "withdrawn"
)

// PolicyObjection records one active member's objection to a pending scheduled
// policy version during its notice period (GOV-006, GOV-016). An objection is
// recorded and shown to network administrators and never by itself stops the
// scheduled change.
type PolicyObjection struct {
	ID            string
	NetworkID     string
	PolicyVersion int
	MemberID      string
	Reason        string
	Status        PolicyObjectionStatus
	AdminResponse string
	RespondedBy   string
	RespondedAt   *time.Time
	CreatedAt     time.Time
	WithdrawnAt   *time.Time
}

// PolicyObjectionItem is the privacy-preserving member projection of a single
// policy objection. It never exposes another member's identity; ID is set only
// when Mine is true so the objecting member can manage their own record without
// enabling cross-endpoint correlation of other members' objections.
type PolicyObjectionItem struct {
	ID            string
	Status        PolicyObjectionStatus
	Reason        string
	AdminResponse string
	RespondedAt   *time.Time
	CreatedAt     time.Time
	WithdrawnAt   *time.Time
	Mine          bool
}

// PolicyObjectionSummary is the privacy-preserving aggregate view returned to
// ordinary members for a policy version (GOV-006, GOV-016).
type PolicyObjectionSummary struct {
	PolicyVersion  int
	TotalCount     int
	RecordedCount  int
	WithdrawnCount int
	Objections     []PolicyObjectionItem
}

// GovernanceProposalCategory classifies a community governance proposal.
type GovernanceProposalCategory string

const (
	ProposalPolicyChange       GovernanceProposalCategory = "policy_change"
	ProposalCommunityRule      GovernanceProposalCategory = "community_rule"
	ProposalReviewerNomination GovernanceProposalCategory = "reviewer_nomination"
	ProposalOperationalChange  GovernanceProposalCategory = "operational_change"
)

// Valid reports whether c is a documented governance proposal category.
func (c GovernanceProposalCategory) Valid() bool {
	switch c {
	case ProposalPolicyChange, ProposalCommunityRule, ProposalReviewerNomination, ProposalOperationalChange:
		return true
	default:
		return false
	}
}

// GovernanceProposalStatus is the lifecycle state of a governance proposal.
type GovernanceProposalStatus string

const (
	ProposalSubmitted           GovernanceProposalStatus = "submitted"
	ProposalUnderReview         GovernanceProposalStatus = "under_review"
	ProposalObjectionPeriod     GovernanceProposalStatus = "objection_period"
	ProposalApprovedForAdoption GovernanceProposalStatus = "approved_for_adoption"
	ProposalAdopted             GovernanceProposalStatus = "adopted"
	ProposalDeclined            GovernanceProposalStatus = "declined"
	ProposalWithdrawn           GovernanceProposalStatus = "withdrawn"
	ProposalExpired             GovernanceProposalStatus = "expired"
)

// GovernanceProposal is a non-binding community governance proposal. Finalizing
// a proposal never mutates policies, balances, or roles directly; adoption links
// to an audited policy version or governance record.
type GovernanceProposal struct {
	ID                   string
	NetworkID            string
	AuthorMemberID       string
	Category             GovernanceProposalCategory
	Title                string
	Body                 string
	Rationale            string
	Status               GovernanceProposalStatus
	ReviewNotes          string
	DecisionRationale    string
	AdoptedPolicyVersion *int
	ObjectionEndsAt      *time.Time
	ExpiresAt            time.Time
	CreatedAt            time.Time
	UpdatedAt            time.Time
	ClosedAt             *time.Time
}

// Open reports whether the proposal is still open for review, objection,
// withdrawal, or expiry.
func (p *GovernanceProposal) Open() bool {
	return p.Status == ProposalSubmitted || p.Status == ProposalUnderReview || p.Status == ProposalObjectionPeriod
}

// DueAt returns when an open proposal expires. An active 48-hour objection
// period is never truncated by the initial 14-day ExpiresAt.
func (p *GovernanceProposal) DueAt() time.Time {
	if p.Status == ProposalObjectionPeriod && p.ObjectionEndsAt != nil {
		ext := p.ObjectionEndsAt.Add(GovernanceFinalizeWindow)
		if ext.After(p.ExpiresAt) {
			return ext
		}
	}
	return p.ExpiresAt
}

// ProposalRecommendation is an independent reviewer's written recommendation.
type ProposalRecommendation string

const (
	RecommendSupport ProposalRecommendation = "support"
	RecommendConcern ProposalRecommendation = "concern"
	RecommendObject  ProposalRecommendation = "object"
)

// Valid reports whether r is a documented recommendation value.
func (r ProposalRecommendation) Valid() bool {
	switch r {
	case RecommendSupport, RecommendConcern, RecommendObject:
		return true
	default:
		return false
	}
}

// GovernanceProposalReview records an independent reviewer's non-binding
// assessment with mandatory conflict-of-interest attestation.
type GovernanceProposalReview struct {
	ID               string
	ProposalID       string
	NetworkID        string
	ReviewerMemberID string
	Recommendation   ProposalRecommendation
	Rationale        string
	ConflictAttested bool
	CreatedAt        time.Time
}

// GovernanceProposalObjection records one active member's objection during a
// proposal's 48-hour objection period.
type GovernanceProposalObjection struct {
	ID         string
	ProposalID string
	NetworkID  string
	MemberID   string
	Reason     string
	CreatedAt  time.Time
}

// RecusalTargetType identifies the governance case from which a reviewer or
// administrator self-recuses.
type RecusalTargetType string

const (
	RecusalTargetDispute   RecusalTargetType = "dispute"
	RecusalTargetChallenge RecusalTargetType = "challenge"
	RecusalTargetProposal  RecusalTargetType = "governance_proposal"
)

// Valid reports whether t is a supported recusal target type.
func (t RecusalTargetType) Valid() bool {
	switch t {
	case RecusalTargetDispute, RecusalTargetChallenge, RecusalTargetProposal:
		return true
	default:
		return false
	}
}

// ReviewerRecusal is an immutable append-only conflict-of-interest self-recusal.
// Once recused, the member is permanently barred from deciding that case.
type ReviewerRecusal struct {
	ID         string
	NetworkID  string
	MemberID   string
	TargetType RecusalTargetType
	TargetID   string
	Reason     string
	CreatedAt  time.Time
}

// ReviewerNominationStatus is the lifecycle state of a community reviewer nomination.
type ReviewerNominationStatus string

const (
	NominationPending         ReviewerNominationStatus = "pending"
	NominationObjectionPeriod ReviewerNominationStatus = "objection_period"
	NominationObjected        ReviewerNominationStatus = "objected"
	NominationConfirmed       ReviewerNominationStatus = "confirmed"
	NominationDeclined        ReviewerNominationStatus = "declined"
)

// ReviewerNomination records an optional community-nominated reviewer workflow
// without voting formulas: voluntary nominee consent opens a 48-hour community
// objection period, any objection stops confirmation, and only a lasting
// administrator (never temporary or break-glass) confirms and grants RoleReviewer.
type ReviewerNomination struct {
	ID                string
	NetworkID         string
	NomineeMemberID   string
	NominatorMemberID string
	Rationale         string
	Status            ReviewerNominationStatus
	ObjectionEndsAt   *time.Time
	RespondedAt       *time.Time
	ConfirmedBy       string
	ConfirmedAt       *time.Time
	RoleAssignmentID  string
	CreatedAt         time.Time
}

// ReviewerNominationObjection records one active member's objection to a
// reviewer nomination during its 48-hour objection period.
type ReviewerNominationObjection struct {
	ID           string
	NominationID string
	NetworkID    string
	MemberID     string
	Reason       string
	CreatedAt    time.Time
}
