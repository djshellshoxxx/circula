package domain

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"strings"
	"time"
)

// Default and bounding constants for operator authorization (DEC-014, SEC-013, ARC-008,
// docs/DECISIONS.md section 6) and delegated authority.
const (
	DefaultOperatorAuthRequired = 2
	DefaultOperatorAuthTotal    = 3
	MaxOperatorAuthTotal        = 15
	MinOperatorAuthTTL          = time.Hour
	DefaultOperatorAuthTTL      = 24 * time.Hour
	MaxOperatorAuthTTL          = 168 * time.Hour // 7 days

	MinDelegationTTL     = time.Hour
	DefaultDelegationTTL = 7 * 24 * time.Hour
	MaxDelegationTTL     = 30 * 24 * time.Hour // 2,592,000,000 ms (DB CHECK cap)

	DelegationClosedExpired = "expired"
)

// OperatorAuthPolicy configures multi-party operator authorization thresholds.
// The default is 2-of-3 collective operator approval. Reducing
// RequiredApprovals to 1 requires explicitly enabling SingleOperatorMode so
// self-hosted single-operator deployments never silently masquerade as
// multi-party deployments.
type OperatorAuthPolicy struct {
	RequiredApprovals  int           `json:"required_approvals"`
	TotalOperators     int           `json:"total_operators"`
	SingleOperatorMode bool          `json:"single_operator_mode"`
	RequestTTL         time.Duration `json:"request_ttl"`
}

// DefaultOperatorAuthPolicy returns the default 2-of-3 policy with a 24h TTL.
func DefaultOperatorAuthPolicy() OperatorAuthPolicy {
	return OperatorAuthPolicy{
		RequiredApprovals:  DefaultOperatorAuthRequired,
		TotalOperators:     DefaultOperatorAuthTotal,
		SingleOperatorMode: false,
		RequestTTL:         DefaultOperatorAuthTTL,
	}
}

// Validate enforces threshold, mode-disclosure and TTL invariants.
func (p OperatorAuthPolicy) Validate() error {
	if p.TotalOperators < 1 || p.TotalOperators > MaxOperatorAuthTotal {
		return Invalid("total_operators", fmt.Sprintf("must be between 1 and %d", MaxOperatorAuthTotal))
	}
	if p.RequiredApprovals < 1 || p.RequiredApprovals > p.TotalOperators {
		return Invalid("required_approvals", fmt.Sprintf("must be between 1 and %d", p.TotalOperators))
	}
	if p.RequiredApprovals == 1 && !p.SingleOperatorMode {
		return Invalid("required_approvals", "1-of-N authorization requires single_operator_mode=true to prevent silent downgrade to unilateral control")
	}
	if p.SingleOperatorMode && p.RequiredApprovals > 1 {
		return Invalid("single_operator_mode", "single_operator_mode=true cannot be combined with required_approvals > 1")
	}
	if p.RequestTTL < MinOperatorAuthTTL || p.RequestTTL > MaxOperatorAuthTTL {
		return Invalid("request_ttl", fmt.Sprintf("must be between %s and %s", MinOperatorAuthTTL, MaxOperatorAuthTTL))
	}
	return nil
}

// TrustSummary returns an explicit human-readable trust disclosure describing
// whether operator actions rely on collective M-of-N approval or unilateral
// single-operator control.
func (p OperatorAuthPolicy) TrustSummary() string {
	if p.SingleOperatorMode && p.RequiredApprovals == 1 {
		return fmt.Sprintf("Single-operator self-hosted mode (1-of-%d): unilateral operator authorization is enabled with no independent multi-party operator check; suitable only for self-hosted deployments accepting single-operator trust (request TTL %s).",
			p.TotalOperators, p.RequestTTL)
	}
	if err := p.Validate(); err != nil {
		return fmt.Sprintf("Invalid operator authorization policy (%d-of-%d, single_operator_mode=%t): %v",
			p.RequiredApprovals, p.TotalOperators, p.SingleOperatorMode, err)
	}
	return fmt.Sprintf("Collective operator authorization (%d-of-%d): sensitive operator operations require %d distinct operator approvals out of %d before proceeding (request TTL %s).",
		p.RequiredApprovals, p.TotalOperators, p.RequiredApprovals, p.TotalOperators, p.RequestTTL)
}

// OperatorAuthOperation names a sensitive operator operation gated by an
// authorization request.
type OperatorAuthOperation string

// Supported operator authorization operations.
const (
	OpBreakGlassOpen       OperatorAuthOperation = "break_glass_open"
	OpDualControlLoosen    OperatorAuthOperation = "dual_control_loosen"
	OpCreditLimitRaise     OperatorAuthOperation = "credit_limit_raise"
	OpNetworkLimitsRaise   OperatorAuthOperation = "network_limits_raise"
	OpPlatformSuspend      OperatorAuthOperation = "platform_suspend"
	OpPlatformResume       OperatorAuthOperation = "platform_resume"
	OpAdminCredentialReset OperatorAuthOperation = "admin_credential_reset" //nolint:gosec // G101: operation enum identifier, not a credential
	OpDelegationOverride   OperatorAuthOperation = "delegation_override"
)

// Valid reports whether op is a recognized operator authorization operation.
func (op OperatorAuthOperation) Valid() bool {
	switch op {
	case OpBreakGlassOpen, OpDualControlLoosen, OpCreditLimitRaise, OpNetworkLimitsRaise,
		OpPlatformSuspend, OpPlatformResume, OpAdminCredentialReset, OpDelegationOverride:
		return true
	default:
		return false
	}
}

// OperatorAuthStatus is the lifecycle state of an authorization request.
type OperatorAuthStatus string

// Authorization request statuses.
const (
	OpAuthPending   OperatorAuthStatus = "pending"
	OpAuthApproved  OperatorAuthStatus = "approved"
	OpAuthConsumed  OperatorAuthStatus = "consumed"
	OpAuthRejected  OperatorAuthStatus = "rejected"
	OpAuthExpired   OperatorAuthStatus = "expired"
	OpAuthCancelled OperatorAuthStatus = "cancelled"
)

// Valid reports whether s is a recognized request status.
func (s OperatorAuthStatus) Valid() bool {
	switch s {
	case OpAuthPending, OpAuthApproved, OpAuthConsumed, OpAuthRejected, OpAuthExpired, OpAuthCancelled:
		return true
	default:
		return false
	}
}

// Approval decision values.
const (
	OpAuthDecisionApprove = "approve"
	OpAuthDecisionReject  = "reject"
)

// OperatorIdentityStatus is the status of a registered operator identity.
type OperatorIdentityStatus string

// Operator identity statuses.
const (
	OperatorActive  OperatorIdentityStatus = "active"
	OperatorRevoked OperatorIdentityStatus = "revoked"
)

// OperatorIdentity is an optional registered operator roster entry.
type OperatorIdentity struct {
	ID            string
	Label         string
	Status        OperatorIdentityStatus
	RegisteredAt  time.Time
	RevokedAt     *time.Time
	RevokedReason string
}

// OperatorAuthRequest binds a multi-party operator authorization decision to
// one exact operation, network, target and canonical parameter hash.
type OperatorAuthRequest struct {
	ID                 string
	NetworkID          string
	Operation          OperatorAuthOperation
	TargetRef          string
	ParamsHash         string
	Reason             string
	ProposedBy         string
	RequiredApprovals  int
	TotalOperators     int
	SingleOperatorMode bool
	Status             OperatorAuthStatus
	CreatedAt          time.Time
	ExpiresAt          time.Time
	DecidedAt          *time.Time
	ConsumedAt         *time.Time
	ConsumedBy         string
}

// IsExpired reports whether the request has reached or passed its expiry.
func (r *OperatorAuthRequest) IsExpired(now time.Time) bool {
	return !now.Before(r.ExpiresAt)
}

// EffectiveStatus returns expired when a pending or approved request is at or
// past ExpiresAt, even before a sweep closes it.
func (r *OperatorAuthRequest) EffectiveStatus(now time.Time) OperatorAuthStatus {
	if (r.Status == OpAuthPending || r.Status == OpAuthApproved) && r.IsExpired(now) {
		return OpAuthExpired
	}
	return r.Status
}

// OperatorAuthApproval is an immutable vote recorded against a request.
type OperatorAuthApproval struct {
	ID            string
	RequestID     string
	OperatorLabel string
	Decision      string
	Reason        string
	DecidedAt     time.Time
}

// DelegatedScope names a narrow, non-escalating responsibility an active
// lasting administrator may temporarily delegate to another active member.
type DelegatedScope string

// Supported delegated scopes. None of these ever grants RoleAdmin, lasting
// admin authority, role changes, credit limit changes, adjustments, reversals,
// policy changes, member removal/suspension, or sub-delegation.
const (
	ScopeMembershipReview  DelegatedScope = "membership_review"
	ScopeDisputeModeration DelegatedScope = "dispute_moderation"
	ScopeAuditObserver     DelegatedScope = "audit_observer"
	ScopeAnnouncements     DelegatedScope = "announcements"
	ScopePolicyProposer    DelegatedScope = "policy_proposer"
)

// Valid reports whether s is a recognized delegated scope.
func (s DelegatedScope) Valid() bool {
	switch s {
	case ScopeMembershipReview, ScopeDisputeModeration, ScopeAuditObserver, ScopeAnnouncements, ScopePolicyProposer:
		return true
	default:
		return false
	}
}

// AuthorityDelegation is a time-limited, revocable grant of one narrow scope.
type AuthorityDelegation struct {
	ID                string
	NetworkID         string
	GranteeMemberID   string
	GrantedByMemberID string
	Scope             DelegatedScope
	Reason            string
	GrantedAt         time.Time
	ExpiresAt         time.Time
	RevokedAt         *time.Time
	RevokedBy         string
	RevokeReason      string
}

// LiveAt reports whether the delegation is unrevoked and unexpired at now.
func (d *AuthorityDelegation) LiveAt(now time.Time) bool {
	return d.RevokedAt == nil && now.Before(d.ExpiresAt)
}

// NormalizeOperatorLabel canonicalizes an operator label for case- and
// whitespace-insensitive uniqueness and distinct-approver checks.
func NormalizeOperatorLabel(label string) string {
	return strings.ToLower(strings.Join(strings.Fields(label), " "))
}

// HashOperatorAuthParams computes a deterministic SHA-256 hex digest over a
// canonical JSON encoding of params (encoding/json sorts map keys).
func HashOperatorAuthParams(params map[string]any) (string, error) {
	if params == nil {
		params = map[string]any{}
	}
	b, err := json.Marshal(params)
	if err != nil {
		return "", fmt.Errorf("hash operator auth params: %w", err)
	}
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:]), nil
}
