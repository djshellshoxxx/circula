package domain

// Audit actions for community governance (GOV-006, GOV-016, proposals,
// reviewer recusals, and optional community-nominated reviewers).
const (
	ActPolicyObjectionRecorded  = "policy.objection_recorded"
	ActPolicyObjectionWithdrawn = "policy.objection_withdrawn"
	ActPolicyObjectionResponded = "policy.objection_responded"

	ActGovernanceProposalSubmitted = "governance.proposal_submitted"
	ActGovernanceProposalReviewed  = "governance.proposal_reviewed"
	ActGovernanceProposalObjOpened = "governance.proposal_objection_opened"
	ActGovernanceProposalObjected  = "governance.proposal_objected"
	ActGovernanceProposalFinalized = "governance.proposal_finalized"
	ActGovernanceProposalAdopted   = "governance.proposal_adopted"
	ActGovernanceProposalWithdrawn = "governance.proposal_withdrawn"
	ActGovernanceProposalExpired   = "governance.proposal_expired"

	ActGovernanceConflictRecusal = "governance.conflict_recusal"

	ActReviewerNominated          = "governance.reviewer_nominated"
	ActReviewerNominationAccepted = "governance.reviewer_nomination_accepted"
	ActReviewerNominationDeclined = "governance.reviewer_nomination_declined"
	ActReviewerNominationObjected = "governance.reviewer_nomination_objected"
	ActReviewerNominationConfirm  = "governance.reviewer_nomination_confirmed"
)
