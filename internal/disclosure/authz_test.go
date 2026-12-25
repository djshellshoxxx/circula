package disclosure

import (
	"strings"
	"testing"
)

func baseSelfDisclosureReq() DisclosureAuthzRequest {
	return DisclosureAuthzRequest{
		Purpose:         PurposeBalanceAttestation,
		NetworkID:       "01950000-0000-7000-8000-000000000010",
		Audience:        "auditor-alpha.example.test",
		IssuedAtMs:      1765886400000,
		ExpiresAtMs:     1765890000000,
		NowMs:           1765886500000,
		Nonce:           "nonce-0123456789abcdef",
		RequestedFields: []string{"balance", "pseudonym", "ledger_seq"},

		Authenticated:  true,
		ActorRole:      RoleMember,
		ActorStatus:    StatusActive,
		ActorMemberID:  "01950000-0000-7000-8000-000000000101",
		ActorNetworkID: "01950000-0000-7000-8000-000000000010",

		SubjectMemberID: "01950000-0000-7000-8000-000000000101",
		SubjectConsent:  true,
	}
}

func baseComplianceReq() DisclosureAuthzRequest {
	return DisclosureAuthzRequest{
		Purpose:         PurposeAuthorizedComplianceMinimal,
		NetworkID:       "01950000-0000-7000-8000-000000000010",
		Audience:        "compliance-review.example.test",
		IssuedAtMs:      1765886400000,
		ExpiresAtMs:     1765890000000,
		NowMs:           1765886500000,
		Nonce:           "nonce-compliance-abcdef012345",
		RequestedFields: []string{"pseudonym", "amount", "status", "audit_seq"},

		Authenticated:            true,
		ActorRole:                RoleNetworkAdministrator,
		ActorStatus:              StatusActive,
		ActorMemberID:            "01950000-0000-7000-8000-000000000190",
		ActorNetworkID:           "01950000-0000-7000-8000-000000000010",
		MFACompliant:             true,
		SubjectMemberID:          "01950000-0000-7000-8000-000000000101",
		ConflictWithSubject:      false,
		Reason:                   "Authorized cooperative audit verification #2026-01",
		MultiAdminNetwork:        true,
		SecondaryApproverID:      "01950000-0000-7000-8000-000000000191",
		SecondaryApproverTenured: true,
	}
}

func TestAuthorizeDisclosureAllowCases(t *testing.T) {
	// 1. Active member self-disclosure (balance_attestation, deduplicated & sorted).
	req := baseSelfDisclosureReq()
	req.RequestedFields = []string{"ledger_seq", "balance", "balance", "pseudonym"}
	dec := AuthorizeDisclosure(req)
	if !dec.Allowed || dec.DenialCode != DenialNone {
		t.Fatalf("expected allowed, got %+v", dec)
	}
	if strings.Join(dec.AllowedFields, ",") != "balance,ledger_seq,pseudonym" {
		t.Fatalf("unexpected sorted deduplicated fields: %v", dec.AllowedFields)
	}

	// 2. Departed (non-erased) member self-disclosure for single_trade_proof.
	departedReq := baseSelfDisclosureReq()
	departedReq.Purpose = PurposeSingleTradeProof
	departedReq.ActorStatus = StatusDeparted
	departedReq.RequestedFields = []string{"amount", "status"}
	if dec := AuthorizeDisclosure(departedReq); !dec.Allowed {
		t.Fatalf("departed member self-disclosure should succeed, got %+v", dec)
	}

	// 3. Active member audit_inclusion_proof.
	auditReq := baseSelfDisclosureReq()
	auditReq.Purpose = PurposeAuditInclusionProof
	auditReq.RequestedFields = []string{"audit_seq", "audit_hash", "action"}
	if dec := AuthorizeDisclosure(auditReq); !dec.Allowed {
		t.Fatalf("audit_inclusion_proof should succeed, got %+v", dec)
	}

	// 4. Active member conservation_proof (aggregate only).
	consReq := baseSelfDisclosureReq()
	consReq.Purpose = PurposeConservationProof
	consReq.SubjectMemberID = ""
	consReq.SubjectConsent = false
	consReq.RequestedFields = []string{"net_sum_zero", "limits_verified", "account_count"}
	if dec := AuthorizeDisclosure(consReq); !dec.Allowed {
		t.Fatalf("conservation_proof should succeed for active member, got %+v", dec)
	}

	// 5. Multi-admin authorized_compliance_minimal with dual control.
	compDec := AuthorizeDisclosure(baseComplianceReq())
	if !compDec.Allowed || !compDec.DualControlMet {
		t.Fatalf("expected multi-admin compliance allowed with DualControlMet=true, got %+v", compDec)
	}

	// 6. Single-admin authorized_compliance_minimal without secondary approver.
	singleAdmin := baseComplianceReq()
	singleAdmin.MultiAdminNetwork = false
	singleAdmin.SecondaryApproverID = ""
	singleAdmin.SecondaryApproverTenured = false
	singleDec := AuthorizeDisclosure(singleAdmin)
	if !singleDec.Allowed || singleDec.DualControlMet {
		t.Fatalf("expected single-admin compliance allowed with DualControlMet=false, got %+v", singleDec)
	}
}

func TestAuthorizeDisclosureFailClosedDenials(t *testing.T) {
	cases := []struct {
		name     string
		build    func() DisclosureAuthzRequest
		wantCode DenialCode
	}{
		{
			name: "unauthenticated",
			build: func() DisclosureAuthzRequest {
				r := baseSelfDisclosureReq()
				r.Authenticated = false
				return r
			},
			wantCode: DeniedUnauthenticated,
		},
		{
			name: "anonymous role",
			build: func() DisclosureAuthzRequest {
				r := baseSelfDisclosureReq()
				r.ActorRole = RoleAnonymous
				return r
			},
			wantCode: DeniedUnauthenticated,
		},
		{
			name: "break-glass actor unconditionally denied on self disclosure",
			build: func() DisclosureAuthzRequest {
				r := baseSelfDisclosureReq()
				r.ActorIsBreakGlass = true
				return r
			},
			wantCode: DeniedBreakGlass,
		},
		{
			name: "break-glass actor unconditionally denied on compliance even with MFA and dual control",
			build: func() DisclosureAuthzRequest {
				r := baseComplianceReq()
				r.ActorIsBreakGlass = true
				return r
			},
			wantCode: DeniedBreakGlass,
		},
		{
			name: "unknown purpose",
			build: func() DisclosureAuthzRequest {
				r := baseSelfDisclosureReq()
				r.Purpose = "bulk_export"
				return r
			},
			wantCode: DeniedPurposeMismatch,
		},
		{
			name: "empty purpose",
			build: func() DisclosureAuthzRequest {
				r := baseSelfDisclosureReq()
				r.Purpose = ""
				return r
			},
			wantCode: DeniedPurposeMismatch,
		},
		{
			name: "empty network id",
			build: func() DisclosureAuthzRequest {
				r := baseSelfDisclosureReq()
				r.NetworkID = ""
				return r
			},
			wantCode: DeniedUnauthorizedScope,
		},
		{
			name: "empty audience",
			build: func() DisclosureAuthzRequest {
				r := baseSelfDisclosureReq()
				r.Audience = ""
				return r
			},
			wantCode: DeniedUnauthorizedScope,
		},
		{
			name: "cross-network tenant isolation",
			build: func() DisclosureAuthzRequest {
				r := baseSelfDisclosureReq()
				r.ActorNetworkID = "01950000-0000-7000-8000-000000000099"
				return r
			},
			wantCode: DeniedUnauthorizedScope,
		},
		{
			name: "must change password blocks issuance",
			build: func() DisclosureAuthzRequest {
				r := baseSelfDisclosureReq()
				r.ActorMustChangePassword = true
				return r
			},
			wantCode: DeniedUnauthorizedScope,
		},
		{
			name: "expired window",
			build: func() DisclosureAuthzRequest {
				r := baseSelfDisclosureReq()
				r.NowMs = r.ExpiresAtMs + 1
				return r
			},
			wantCode: DeniedInvalidWindow,
		},
		{
			name: "not yet valid window",
			build: func() DisclosureAuthzRequest {
				r := baseSelfDisclosureReq()
				r.NowMs = r.IssuedAtMs - 1
				return r
			},
			wantCode: DeniedInvalidWindow,
		},
		{
			name: "inverted window expires <= issued",
			build: func() DisclosureAuthzRequest {
				r := baseSelfDisclosureReq()
				r.ExpiresAtMs = r.IssuedAtMs
				return r
			},
			wantCode: DeniedInvalidWindow,
		},
		{
			name: "short nonce (< 16 chars)",
			build: func() DisclosureAuthzRequest {
				r := baseSelfDisclosureReq()
				r.Nonce = "short-nonce-123"
				return r
			},
			wantCode: DeniedInvalidWindow,
		},
		{
			name: "nonce with whitespace rejected",
			build: func() DisclosureAuthzRequest {
				r := baseSelfDisclosureReq()
				r.Nonce = "nonce with spaces 012345"
				return r
			},
			wantCode: DeniedInvalidWindow,
		},
		{
			name: "suspended member rejected",
			build: func() DisclosureAuthzRequest {
				r := baseSelfDisclosureReq()
				r.ActorStatus = StatusSuspended
				return r
			},
			wantCode: DeniedUnauthorizedScope,
		},
		{
			name: "pending member rejected",
			build: func() DisclosureAuthzRequest {
				r := baseSelfDisclosureReq()
				r.ActorStatus = StatusPending
				return r
			},
			wantCode: DeniedUnauthorizedScope,
		},
		{
			name: "erased member rejected",
			build: func() DisclosureAuthzRequest {
				r := baseSelfDisclosureReq()
				r.ActorStatus = StatusErased
				return r
			},
			wantCode: DeniedUnauthorizedScope,
		},
		{
			name: "platform operator rejected without break glass",
			build: func() DisclosureAuthzRequest {
				r := baseComplianceReq()
				r.ActorRole = RolePlatformOperator
				return r
			},
			wantCode: DeniedUnauthorizedScope,
		},
		{
			name: "unilateral third-party member disclosure denied",
			build: func() DisclosureAuthzRequest {
				r := baseSelfDisclosureReq()
				r.SubjectMemberID = "01950000-0000-7000-8000-000000000102"
				return r
			},
			wantCode: DeniedUnauthorizedScope,
		},
		{
			name: "self-disclosure without subject consent denied",
			build: func() DisclosureAuthzRequest {
				r := baseSelfDisclosureReq()
				r.SubjectConsent = false
				return r
			},
			wantCode: DeniedConsentRequired,
		},
		{
			name: "departed member denied conservation_proof",
			build: func() DisclosureAuthzRequest {
				r := baseSelfDisclosureReq()
				r.Purpose = PurposeConservationProof
				r.ActorStatus = StatusDeparted
				r.RequestedFields = []string{"net_sum_zero"}
				return r
			},
			wantCode: DeniedUnauthorizedScope,
		},
		{
			name: "non-admin denied authorized_compliance_minimal",
			build: func() DisclosureAuthzRequest {
				r := baseComplianceReq()
				r.ActorRole = RoleMember
				return r
			},
			wantCode: DeniedUnauthorizedScope,
		},
		{
			name: "compliance without MFA denied",
			build: func() DisclosureAuthzRequest {
				r := baseComplianceReq()
				r.MFACompliant = false
				return r
			},
			wantCode: DeniedMFARequired,
		},
		{
			name: "compliance with conflict of interest denied",
			build: func() DisclosureAuthzRequest {
				r := baseComplianceReq()
				r.ConflictWithSubject = true
				return r
			},
			wantCode: DeniedConflictOfInterest,
		},
		{
			name: "compliance admin self-dealing denied",
			build: func() DisclosureAuthzRequest {
				r := baseComplianceReq()
				r.SubjectMemberID = r.ActorMemberID
				return r
			},
			wantCode: DeniedConflictOfInterest,
		},
		{
			name: "compliance empty reason denied",
			build: func() DisclosureAuthzRequest {
				r := baseComplianceReq()
				r.Reason = "   "
				return r
			},
			wantCode: DeniedUnauthorizedScope,
		},
		{
			name: "compliance reason > 500 runes denied",
			build: func() DisclosureAuthzRequest {
				r := baseComplianceReq()
				r.Reason = strings.Repeat("a", MaxComplianceReasonRunes+1)
				return r
			},
			wantCode: DeniedUnauthorizedScope,
		},
		{
			name: "compliance multi-admin missing secondary approver denied",
			build: func() DisclosureAuthzRequest {
				r := baseComplianceReq()
				r.SecondaryApproverID = ""
				return r
			},
			wantCode: DeniedDualApprovalRequired,
		},
		{
			name: "compliance multi-admin self-approval denied",
			build: func() DisclosureAuthzRequest {
				r := baseComplianceReq()
				r.SecondaryApproverID = r.ActorMemberID
				return r
			},
			wantCode: DeniedDualApprovalRequired,
		},
		{
			name: "compliance multi-admin subject as approver denied",
			build: func() DisclosureAuthzRequest {
				r := baseComplianceReq()
				r.SecondaryApproverID = r.SubjectMemberID
				return r
			},
			wantCode: DeniedDualApprovalRequired,
		},
		{
			name: "compliance multi-admin untenured secondary approver denied",
			build: func() DisclosureAuthzRequest {
				r := baseComplianceReq()
				r.SecondaryApproverTenured = false
				return r
			},
			wantCode: DeniedDualApprovalRequired,
		},
		{
			name: "conservation_proof requesting private balance denied as purpose mismatch",
			build: func() DisclosureAuthzRequest {
				r := baseSelfDisclosureReq()
				r.Purpose = PurposeConservationProof
				r.RequestedFields = []string{"net_sum_zero", "balance"}
				return r
			},
			wantCode: DeniedPurposeMismatch,
		},
		{
			name: "empty requested fields denied",
			build: func() DisclosureAuthzRequest {
				r := baseSelfDisclosureReq()
				r.RequestedFields = nil
				return r
			},
			wantCode: DeniedPurposeMismatch,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			dec := AuthorizeDisclosure(tc.build())
			if dec.Allowed {
				t.Fatalf("expected denial %s, got allowed: %+v", tc.wantCode, dec)
			}
			if dec.DenialCode != tc.wantCode {
				t.Fatalf("got denial %q, want %q", dec.DenialCode, tc.wantCode)
			}
			if len(dec.AllowedFields) != 0 {
				t.Fatalf("denied decision must not return allowed fields: %v", dec.AllowedFields)
			}
		})
	}

	// Every global forbidden field returns DeniedForbiddenField.
	for _, forbidden := range ForbiddenFields() {
		t.Run("forbidden_"+forbidden, func(t *testing.T) {
			r := baseSelfDisclosureReq()
			r.RequestedFields = []string{"balance", forbidden}
			dec := AuthorizeDisclosure(r)
			if dec.Allowed || dec.DenialCode != DeniedForbiddenField {
				t.Fatalf("forbidden field %q: got %+v, want %s", forbidden, dec, DeniedForbiddenField)
			}
		})
	}
}
