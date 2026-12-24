package domain

// Audit action identifiers for operator authorization and delegated authority.
const (
	ActOperatorAuthProposed      = "operator_auth.proposed"
	ActOperatorAuthApproved      = "operator_auth.approved"
	ActOperatorAuthRejected      = "operator_auth.rejected"
	ActOperatorAuthCancelled     = "operator_auth.cancelled"
	ActOperatorAuthConsumed      = "operator_auth.consumed"
	ActOperatorAuthExpired       = "operator_auth.expired"
	ActOperatorAuthPolicyChecked = "operator_auth.policy_checked"

	ActDelegationGranted = "delegation.granted"
	ActDelegationRevoked = "delegation.revoked"
	ActDelegationExpired = "delegation.expired"
)
