package repository

import (
	"time"

	"github.com/djshellshoxxx/circula/internal/domain"
)

// GovernanceRepo covers GOV-006/GOV-016 policy objections, non-binding
// community governance proposals, conflict-of-interest self-recusals, and
// optional community-nominated reviewers.
type GovernanceRepo interface {
	// Policy objections (GOV-006, GOV-016).
	InsertPolicyObjection(o *domain.PolicyObjection) error
	GetPolicyObjection(netID, id string) (*domain.PolicyObjection, error)
	GetActivePolicyObjection(netID string, policyVersion int, memberID string) (*domain.PolicyObjection, error)
	ListPolicyObjections(netID string, policyVersion int) ([]*domain.PolicyObjection, error)
	ListAllPolicyObjections(netID string, limit int) ([]*domain.PolicyObjection, error)
	WithdrawPolicyObjection(netID, id string, at time.Time) (bool, error)
	RespondPolicyObjection(netID, id, respondedBy, response string, at time.Time) (bool, error)

	// Community governance proposals.
	InsertGovernanceProposal(p *domain.GovernanceProposal) error
	GetGovernanceProposal(netID, id string) (*domain.GovernanceProposal, error)
	ListGovernanceProposals(netID string, status domain.GovernanceProposalStatus, afterID string, limit int) ([]*domain.GovernanceProposal, error)
	MarkProposalUnderReview(netID, id, reviewNotes string, at time.Time) (bool, error)
	OpenProposalObjectionPeriod(netID, id string, endsAt, at time.Time) (bool, error)
	FinalizeGovernanceProposal(netID, id string, status domain.GovernanceProposalStatus, rationale string, closedAt *time.Time, at time.Time) (bool, error)
	AdoptGovernanceProposal(netID, id string, policyVersion *int, at time.Time) (bool, error)
	WithdrawGovernanceProposal(netID, id string, at time.Time) (bool, error)
	ExpireGovernanceProposal(netID, id string, at time.Time) (bool, error)
	ExpiredOpenGovernanceProposals(now time.Time, afterID string, limit int) ([]*domain.GovernanceProposal, error)

	InsertProposalReview(r *domain.GovernanceProposalReview) error
	ListProposalReviews(netID, proposalID string) ([]*domain.GovernanceProposalReview, error)
	InsertProposalObjection(o *domain.GovernanceProposalObjection) error
	ListProposalObjections(netID, proposalID string) ([]*domain.GovernanceProposalObjection, error)

	// Reviewer conflict-of-interest self-recusal.
	InsertReviewerRecusal(r *domain.ReviewerRecusal) error
	IsReviewerRecused(netID, memberID string, targetType domain.RecusalTargetType, targetID string) (bool, error)
	ListReviewerRecusals(netID string, targetType domain.RecusalTargetType, targetID string) ([]*domain.ReviewerRecusal, error)

	// Community-nominated reviewers.
	InsertReviewerNomination(n *domain.ReviewerNomination) error
	GetReviewerNomination(netID, id string) (*domain.ReviewerNomination, error)
	ListReviewerNominations(netID, afterID string, limit int) ([]*domain.ReviewerNomination, error)
	AcceptReviewerNomination(netID, id string, respondedAt, objectionEndsAt time.Time) (bool, error)
	DeclineReviewerNomination(netID, id string, respondedAt time.Time) (bool, error)
	MarkReviewerNominationObjected(netID, id string) (bool, error)
	ConfirmReviewerNomination(netID, id, confirmedBy, roleAssignmentID string, confirmedAt time.Time) (bool, error)
	InsertReviewerNominationObjection(o *domain.ReviewerNominationObjection) error
	ListReviewerNominationObjections(netID, nominationID string) ([]*domain.ReviewerNominationObjection, error)
}
