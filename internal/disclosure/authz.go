package disclosure

import (
	"crypto/subtle"
	"sort"
	"strings"
	"unicode/utf8"
)

// MaxComplianceReasonRunes caps the free-text governance reason on
// authorized_compliance_minimal disclosure authorizations.
const MaxComplianceReasonRunes = 500

// ActorRole classifies the authenticated caller requesting a disclosure.
type ActorRole string

const (
	RoleAnonymous            ActorRole = "anonymous"
	RoleMember               ActorRole = "member"
	RoleNetworkAdministrator ActorRole = "network_administrator"
	RoleDisputeReviewer      ActorRole = "dispute_reviewer"
	RolePlatformOperator     ActorRole = "platform_operator"
	RoleSystem               ActorRole = "system"
)

// MembershipStatus classifies the actor's live membership state in the target network.
type MembershipStatus string

const (
	StatusNone      MembershipStatus = ""
	StatusNonMember MembershipStatus = "nonmember"
	StatusActive    MembershipStatus = "active"
	StatusPending   MembershipStatus = "pending"
	StatusSuspended MembershipStatus = "suspended"
	StatusDeparted  MembershipStatus = "departed"
	StatusErased    MembershipStatus = "erased"
)

// DenialCode is a minimal-disclosure machine-readable reason code returned
// whenever AuthorizeDisclosure fails closed.
type DenialCode string

const (
	DenialNone                 DenialCode = ""
	DeniedUnauthenticated      DenialCode = "denied_unauthenticated"
	DeniedBreakGlass           DenialCode = "denied_break_glass"
	DeniedUnauthorizedScope    DenialCode = "denied_unauthorized_scope"
	DeniedConsentRequired      DenialCode = "denied_consent_required"
	DeniedMFARequired          DenialCode = "denied_mfa_required"
	DeniedConflictOfInterest   DenialCode = "denied_conflict_of_interest"
	DeniedDualApprovalRequired DenialCode = "denied_dual_approval_required"
	DeniedInvalidWindow        DenialCode = "denied_invalid_window"
	DeniedForbiddenField       DenialCode = "denied_forbidden_field"
	DeniedPurposeMismatch      DenialCode = "denied_purpose_mismatch"
)

// DisclosureAuthzRequest carries server-resolved live facts for a disclosure
// authorization check. Callers must resolve actor role, status, tenant scope,
// MFA state, conflict state, and dual-approval tenure server-side (TA-2).
type DisclosureAuthzRequest struct {
	Purpose         DisclosurePurpose `json:"purpose"`
	NetworkID       string            `json:"network_id"`
	Audience        string            `json:"audience"`
	IssuedAtMs      int64             `json:"issued_at_ms"`
	ExpiresAtMs     int64             `json:"expires_at_ms"`
	NowMs           int64             `json:"now_ms"`
	Nonce           string            `json:"nonce"`
	RequestedFields []string          `json:"requested_fields"`

	Authenticated           bool             `json:"authenticated"`
	ActorRole               ActorRole        `json:"actor_role"`
	ActorStatus             MembershipStatus `json:"actor_status"`
	ActorMemberID           string           `json:"actor_member_id"`
	ActorNetworkID          string           `json:"actor_network_id"`
	ActorIsBreakGlass       bool             `json:"actor_is_break_glass"`
	ActorMustChangePassword bool             `json:"actor_must_change_password"`
	MFACompliant            bool             `json:"mfa_compliant"`

	SubjectMemberID     string `json:"subject_member_id"`
	SubjectConsent      bool   `json:"subject_consent"`
	ConflictWithSubject bool   `json:"conflict_with_subject"`

	Reason                   string `json:"reason"`
	MultiAdminNetwork        bool   `json:"multi_admin_network"`
	SecondaryApproverID      string `json:"secondary_approver_id"`
	SecondaryApproverTenured bool   `json:"secondary_approver_tenured"`
}

// AuthorizationDecision is the deterministic, minimal-disclosure result of
// AuthorizeDisclosure.
type AuthorizationDecision struct {
	Allowed        bool              `json:"allowed"`
	DenialCode     DenialCode        `json:"denial_code,omitempty"`
	Purpose        DisclosurePurpose `json:"purpose"`
	AllowedFields  []string          `json:"allowed_fields,omitempty"`
	DualControlMet bool              `json:"dual_control_met"`
}

// AuthorizeDisclosure evaluates req fail-closed and returns a deterministic
// AuthorizationDecision. It enforces:
//   - authentication and unconditional break-glass refusal (A3-F02),
//   - valid purpose, non-empty target network and audience, tenant isolation (CPS-015),
//   - valid non-expired timestamp window and high-entropy nonce (>= 16 chars),
//   - membership status gates rejecting pending, suspended, erased, and non-member actors (CPS-014/CPS-015),
//   - explicit subject self-identity and SubjectConsent for self-disclosure purposes,
//   - active membership and zero private fields for conservation_proof,
//   - active network_administrator + MFA + conflict-of-interest exclusion (CPS-014) +
//     bounded reason + tenured second approver on multi-admin networks for
//     authorized_compliance_minimal, and
//   - unconditional global forbidden-field denylist + purpose allowlist checks.
func AuthorizeDisclosure(req DisclosureAuthzRequest) AuthorizationDecision {
	deny := func(code DenialCode) AuthorizationDecision {
		return AuthorizationDecision{
			Allowed:    false,
			DenialCode: code,
			Purpose:    req.Purpose,
		}
	}

	// 1. Authentication check.
	if !req.Authenticated || req.ActorRole == "" || req.ActorRole == RoleAnonymous {
		return deny(DeniedUnauthenticated)
	}

	// 2. Break-glass actors are unconditionally prohibited from issuing disclosures (A3-F02).
	if req.ActorIsBreakGlass {
		return deny(DeniedBreakGlass)
	}

	// 3. Purpose validation.
	if !req.Purpose.Valid() {
		return deny(DeniedPurposeMismatch)
	}

	// 4. Network, audience, tenant isolation, and forced password change (CPS-015).
	if req.NetworkID == "" || hasControlChars(req.NetworkID) {
		return deny(DeniedUnauthorizedScope)
	}
	if req.Audience == "" || len(req.Audience) > 256 || hasControlChars(req.Audience) {
		return deny(DeniedUnauthorizedScope)
	}
	if req.ActorNetworkID == "" || subtle.ConstantTimeCompare([]byte(req.ActorNetworkID), []byte(req.NetworkID)) != 1 {
		return deny(DeniedUnauthorizedScope)
	}
	if req.ActorMustChangePassword {
		return deny(DeniedUnauthorizedScope)
	}

	// 5. Validity window and replay-prevention nonce.
	if !isValidWindowAndNonce(req.IssuedAtMs, req.ExpiresAtMs, req.NowMs, req.Nonce) {
		return deny(DeniedInvalidWindow)
	}

	// 6. Reject suspended, pending, erased, non-member, or unknown statuses fail-closed.
	if !isKnownRetainedStatus(req.ActorStatus) {
		return deny(DeniedUnauthorizedScope)
	}

	// 7. Purpose-specific authorization checks.
	dualControlMet := false
	switch req.Purpose {
	case PurposeBalanceAttestation, PurposeSingleTradeProof, PurposeAuditInclusionProof:
		if !isNetworkMemberRole(req.ActorRole) {
			return deny(DeniedUnauthorizedScope)
		}
		if req.ActorMemberID == "" || req.SubjectMemberID == "" {
			return deny(DeniedUnauthorizedScope)
		}
		if subtle.ConstantTimeCompare([]byte(req.ActorMemberID), []byte(req.SubjectMemberID)) != 1 {
			return deny(DeniedUnauthorizedScope)
		}
		if !req.SubjectConsent {
			return deny(DeniedConsentRequired)
		}

	case PurposeConservationProof:
		if !isNetworkMemberRole(req.ActorRole) || req.ActorStatus != StatusActive || req.ActorMemberID == "" {
			return deny(DeniedUnauthorizedScope)
		}

	case PurposeAuthorizedComplianceMinimal:
		if req.ActorRole != RoleNetworkAdministrator || req.ActorStatus != StatusActive || req.ActorMemberID == "" {
			return deny(DeniedUnauthorizedScope)
		}
		if !req.MFACompliant {
			return deny(DeniedMFARequired)
		}
		if req.ConflictWithSubject {
			return deny(DeniedConflictOfInterest)
		}
		// Prevent administrative self-dealing disclosure under compliance scope.
		if req.SubjectMemberID != "" && subtle.ConstantTimeCompare([]byte(req.ActorMemberID), []byte(req.SubjectMemberID)) == 1 {
			return deny(DeniedConflictOfInterest)
		}
		reason := strings.TrimSpace(req.Reason)
		if reason == "" || utf8.RuneCountInString(reason) > MaxComplianceReasonRunes || hasControlChars(req.Reason) {
			return deny(DeniedUnauthorizedScope)
		}
		if req.MultiAdminNetwork {
			if req.SecondaryApproverID == "" ||
				hasControlChars(req.SecondaryApproverID) ||
				subtle.ConstantTimeCompare([]byte(req.SecondaryApproverID), []byte(req.ActorMemberID)) == 1 ||
				(req.SubjectMemberID != "" && subtle.ConstantTimeCompare([]byte(req.SecondaryApproverID), []byte(req.SubjectMemberID)) == 1) ||
				!req.SecondaryApproverTenured {
				return deny(DeniedDualApprovalRequired)
			}
			dualControlMet = true
		}

	default:
		return deny(DeniedPurposeMismatch)
	}

	// 8. Strict field minimization (global forbidden denylist first, then purpose allowlist).
	if len(req.RequestedFields) == 0 || len(req.RequestedFields) > MaxCommittedFields {
		return deny(DeniedPurposeMismatch)
	}
	seen := make(map[string]struct{}, len(req.RequestedFields))
	allowed := make([]string, 0, len(req.RequestedFields))
	for _, field := range req.RequestedFields {
		if IsForbiddenField(field) {
			return deny(DeniedForbiddenField)
		}
		if err := ValidateDisclosedField(req.Purpose, field); err != nil {
			return deny(DeniedPurposeMismatch)
		}
		if _, dup := seen[field]; !dup {
			seen[field] = struct{}{}
			allowed = append(allowed, field)
		}
	}
	sort.Strings(allowed)

	return AuthorizationDecision{
		Allowed:        true,
		DenialCode:     DenialNone,
		Purpose:        req.Purpose,
		AllowedFields:  allowed,
		DualControlMet: dualControlMet,
	}
}

func isNetworkMemberRole(role ActorRole) bool {
	switch role {
	case RoleMember, RoleNetworkAdministrator, RoleDisputeReviewer:
		return true
	default:
		return false
	}
}

// isKnownRetainedStatus accepts active and departed members (departed members
// without completed erasure retain access to their own history per CPS-014).
// Pending, suspended, erased, nonmember, and unknown states fail closed.
func isKnownRetainedStatus(status MembershipStatus) bool {
	return status == StatusActive || status == StatusDeparted
}

func isValidWindowAndNonce(issuedAtMs, expiresAtMs, nowMs int64, nonce string) bool {
	if issuedAtMs <= 0 || expiresAtMs <= 0 || nowMs <= 0 {
		return false
	}
	if expiresAtMs <= issuedAtMs {
		return false
	}
	if nowMs < issuedAtMs || nowMs > expiresAtMs {
		return false
	}
	return isValidNonce(nonce)
}

// isValidNonce enforces minimum entropy length (>= 16) and RFC 3986 unreserved +
// base64 alphabet characters (^[A-Za-z0-9._~+/-]{16,128}$).
func isValidNonce(nonce string) bool {
	if len(nonce) < MinNonceSize || len(nonce) > MaxNonceSize {
		return false
	}
	for i := 0; i < len(nonce); i++ {
		c := nonce[i]
		ok := (c >= 'A' && c <= 'Z') ||
			(c >= 'a' && c <= 'z') ||
			(c >= '0' && c <= '9') ||
			c == '.' || c == '_' || c == '~' || c == '+' || c == '/' || c == '-'
		if !ok {
			return false
		}
	}
	return true
}
