package verifyevidence

import (
	"testing"
)

func buildValidAdminEvidence() AdminTransitionEvidence {
	const hour int64 = 3600 * 1000
	const day int64 = 24 * hour
	t0 := int64(1765800000000)
	dec := 2

	return AdminTransitionEvidence{
		SchemaVersion:    EvidenceSchemaVersion,
		NetworkID:        "net-gov",
		ActiveAdminCount: 2,
		AdminGrants: []AdminRoleRecord{
			{MemberID: "admin-1", GrantedAtUnixMs: t0 - 10*day},
			{MemberID: "admin-2", GrantedAtUnixMs: t0 - 10*day},
		},
		Policies: []PolicyVersionRecord{
			{
				Version: 1, EffectiveAtUnixMs: t0, ChangedBy: "admin-1", Decimals: &dec,
				DefaultCreditLimit: 5000, MaxTxAmount: 100000, ProposalExpiryDays: 7, DisputeWindowDays: 30, DualControlThreshold: 1000,
			},
			{
				Version: 2, EffectiveAtUnixMs: t0 + day, ChangedBy: "admin-2", Decimals: &dec,
				DefaultCreditLimit: 6000, MaxTxAmount: 100000, ProposalExpiryDays: 7, DisputeWindowDays: 30, DualControlThreshold: 1000,
			},
		},
		PendingAdjustments: []PendingAdjustmentRecord{
			{
				ID: "pa-1", ProposerID: "admin-1", ApproverID: "admin-2", Amount: 2500,
				Status: "approved", ProposedAtUnixMs: t0 + 2*day, DecidedAtUnixMs: t0 + 2*day + hour,
			},
		},
		Adjustments: []AdjustmentRecord{
			// Direct adjustment within threshold (600 <= 1000)
			{TxID: "adj-1", Kind: "adjustment", ActorID: "admin-1", Amount: 600, PostedAtUnixMs: t0 + 2*day},
			// Direct adjustment at exact 24h boundary (age == 86,400,000ms -> prior is outside window!)
			{TxID: "adj-2", Kind: "adjustment", ActorID: "admin-1", Amount: 600, PostedAtUnixMs: t0 + 3*day},
			// Above-threshold adjustment backed by valid dual-control approval
			{TxID: "adj-3", Kind: "adjustment", ActorID: "admin-1", Amount: 2500, PostedAtUnixMs: t0 + 2*day + hour, PendingAdjustmentID: "pa-1"},
		},
		BreakGlassSessions: []BreakGlassRecord{
			{
				ID: "bg-1", NetworkID: "net-gov", OperatorLabel: "op-alice@example.test", SecondOperator: "op-bob@example.test",
				Reason: "emergency stabilization", OpenedAtUnixMs: t0 + 4*day, ExpiresAtUnixMs: t0 + 4*day + 2*hour,
				ActorIDs: []string{"bg-helper"},
			},
		},
		AuditEvents: []AuditEventSnapshot{
			// Stabilising action allowed under break-glass
			{
				ID: "au-bg-ok", NetworkID: "net-gov", Seq: 1, OccurredAtUnixMs: t0 + 4*day + hour,
				ActorType: "network_administrator", ActorID: "bg-helper", Action: "member.restored", TargetType: "member", TargetID: "mem-9",
			},
		},
		DisputeDecisions: []DisputeDecisionRecord{
			{
				DisputeID: "disp-1", TxID: "tx-9", ReviewerID: "rev-1", ReviewerPersonID: "pers-rev-1",
				DecidedAtUnixMs: t0 + 5*day, Outcome: "dismissed",
				PayerID: "mem-a", PayeeID: "mem-b", ProposerID: "mem-a", AcceptorID: "mem-b", OpenerID: "mem-a",
				// Recovery happened exactly 72h earlier -> cooldown ended!
				ReviewerLastRecoveredAtUnixMs: i64p(t0 + 5*day - 72*hour),
			},
		},
	}
}

func TestVerifyAdminTransitionsValid(t *testing.T) {
	ev := buildValidAdminEvidence()
	res := VerifyAdminTransitions(ev)
	if !res.OK {
		t.Fatalf("valid admin transitions failed: %+v", res.Failures)
	}
	if res.GuaranteeLevel != GuaranteeSelfConsistentOnly {
		t.Errorf("guarantee_level = %q, want %q", res.GuaranteeLevel, GuaranteeSelfConsistentOnly)
	}
}

func TestVerifyAdminTransitionsDualControlViolations(t *testing.T) {
	const hour int64 = 3600 * 1000

	cases := []struct {
		name   string
		mutate func(*AdminTransitionEvidence)
	}{
		{
			name: "direct_above_threshold_without_pending",
			mutate: func(e *AdminTransitionEvidence) {
				e.Adjustments[2].PendingAdjustmentID = ""
			},
		},
		{
			name: "rolling_24h_exceeds_1x_threshold",
			mutate: func(e *AdminTransitionEvidence) {
				// Move adj-2 inside 24h window (23h59m59s after adj-1): 600 + 600 = 1200 > 1000!
				e.Adjustments[1].PostedAtUnixMs = e.Adjustments[0].PostedAtUnixMs + 24*hour - 1
			},
		},
		{
			name: "adjustment_reversal_pushes_rolling_24h_over_threshold",
			mutate: func(e *AdminTransitionEvidence) {
				e.Adjustments = append(e.Adjustments, AdjustmentRecord{
					TxID: "rev-adj-1", Kind: "reversal", OriginalKind: "adjustment",
					ActorID: "admin-1", Amount: 500, PostedAtUnixMs: e.Adjustments[0].PostedAtUnixMs + hour,
				})
			},
		},
		{
			name: "self_approval_rejected",
			mutate: func(e *AdminTransitionEvidence) {
				e.PendingAdjustments[0].ApproverID = "admin-1"
			},
		},
		{
			name: "approver_lacks_24h_tenure",
			mutate: func(e *AdminTransitionEvidence) {
				e.AdminGrants[1].GrantedAtUnixMs = e.PendingAdjustments[0].DecidedAtUnixMs - 23*hour
			},
		},
		{
			name: "approver_acted_under_break_glass",
			mutate: func(e *AdminTransitionEvidence) {
				e.PendingAdjustments[0].ApproverBreakGlass = true
			},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			ev := buildValidAdminEvidence()
			tc.mutate(&ev)
			res := VerifyAdminTransitions(ev)
			if res.OK || res.FailureSummary[ErrAdminDualControlViolation] == 0 {
				t.Fatalf("expected E_ADMIN_DUAL_CONTROL_VIOLATION, got %+v", res)
			}
		})
	}
}

func TestVerifyAdminTransitionsBreakGlassViolations(t *testing.T) {
	const hour int64 = 3600 * 1000

	cases := []struct {
		name   string
		mutate func(*AdminTransitionEvidence)
	}{
		{
			name: "missing_second_operator",
			mutate: func(e *AdminTransitionEvidence) {
				e.BreakGlassSessions[0].SecondOperator = "   "
			},
		},
		{
			name: "second_operator_same_as_primary",
			mutate: func(e *AdminTransitionEvidence) {
				e.BreakGlassSessions[0].SecondOperator = e.BreakGlassSessions[0].OperatorLabel
			},
		},
		{
			name: "duration_exceeds_4h",
			mutate: func(e *AdminTransitionEvidence) {
				e.BreakGlassSessions[0].ExpiresAtUnixMs = e.BreakGlassSessions[0].OpenedAtUnixMs + 4*hour + 1
			},
		},
		{
			name: "forbidden_adjustment_action_under_break_glass",
			mutate: func(e *AdminTransitionEvidence) {
				e.AuditEvents[0].Action = "adjustment.posted"
			},
		},
		{
			name: "forbidden_policy_action_under_break_glass",
			mutate: func(e *AdminTransitionEvidence) {
				e.AuditEvents[0].Action = "policy.changed"
			},
		},
		{
			name: "forbidden_erasure_under_break_glass",
			mutate: func(e *AdminTransitionEvidence) {
				e.AuditEvents[0].Action = "member.erased"
			},
		},
		{
			name: "forbidden_credit_limit_under_break_glass",
			mutate: func(e *AdminTransitionEvidence) {
				e.AuditEvents[0].Action = "credit_limit.changed"
			},
		},
		{
			name: "forbidden_dual_control_under_break_glass",
			mutate: func(e *AdminTransitionEvidence) {
				e.AuditEvents[0].Action = "dual_control.approved"
			},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			ev := buildValidAdminEvidence()
			tc.mutate(&ev)
			res := VerifyAdminTransitions(ev)
			if res.OK || res.FailureSummary[ErrAdminBreakGlassViolation] == 0 {
				t.Fatalf("expected E_ADMIN_BREAK_GLASS_VIOLATION, got %+v", res)
			}
		})
	}
}

func TestVerifyAdminTransitionsDisputeIndependenceViolations(t *testing.T) {
	const hour int64 = 3600 * 1000

	cases := []struct {
		name   string
		mutate func(*AdminTransitionEvidence)
	}{
		{
			name:   "reviewer_is_payer",
			mutate: func(e *AdminTransitionEvidence) { e.DisputeDecisions[0].ReviewerID = "mem-a" },
		},
		{
			name:   "reviewer_is_prior_reverser",
			mutate: func(e *AdminTransitionEvidence) { e.DisputeDecisions[0].PriorReverserIDs = []string{"rev-1"} },
		},
		{
			name: "rereview_by_original_reviewer",
			mutate: func(e *AdminTransitionEvidence) {
				e.DisputeDecisions[0].IsReReview = true
				e.DisputeDecisions[0].OriginalReviewerID = "rev-1"
			},
		},
		{
			name: "within_72h_recovery_cooldown",
			mutate: func(e *AdminTransitionEvidence) {
				e.DisputeDecisions[0].ReviewerLastRecoveredAtUnixMs = i64p(e.DisputeDecisions[0].DecidedAtUnixMs - 72*hour + 1)
			},
		},
		{
			name: "resetter_conflict_reviewer_reset_party",
			mutate: func(e *AdminTransitionEvidence) {
				e.CredentialResets = []CredentialResetRecord{
					{TargetMemberID: "mem-b", PerformedByMemberID: "rev-1", OccurredAtUnixMs: e.DisputeDecisions[0].DecidedAtUnixMs - 100*hour},
				}
			},
		},
		{
			name: "resetter_conflict_party_reset_reviewer",
			mutate: func(e *AdminTransitionEvidence) {
				e.CredentialResets = []CredentialResetRecord{
					{TargetMemberID: "rev-1", PerformedByMemberID: "mem-a", OccurredAtUnixMs: e.DisputeDecisions[0].DecidedAtUnixMs - 100*hour},
				}
			},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			ev := buildValidAdminEvidence()
			tc.mutate(&ev)
			res := VerifyAdminTransitions(ev)
			if res.OK || res.FailureSummary[ErrAdminDisputeConflict] == 0 {
				t.Fatalf("expected E_ADMIN_DISPUTE_CONFLICT, got %+v", res)
			}
		})
	}
}

func TestVerifyAdminTransitionsPolicyViolations(t *testing.T) {
	cases := []struct {
		name   string
		mutate func(*AdminTransitionEvidence)
	}{
		{
			name:   "non_contiguous_version_gap",
			mutate: func(e *AdminTransitionEvidence) { e.Policies[1].Version = 3 },
		},
		{
			name: "non_monotonic_effective_at",
			mutate: func(e *AdminTransitionEvidence) {
				e.Policies[1].EffectiveAtUnixMs = e.Policies[0].EffectiveAtUnixMs - 1
			},
		},
		{
			name: "decimals_mutated",
			mutate: func(e *AdminTransitionEvidence) {
				d := 3
				e.Policies[1].Decimals = &d
			},
		},
		{
			name:   "max_tx_amount_zero",
			mutate: func(e *AdminTransitionEvidence) { e.Policies[1].MaxTxAmount = 0 },
		},
		{
			name:   "proposal_expiry_out_of_bounds",
			mutate: func(e *AdminTransitionEvidence) { e.Policies[1].ProposalExpiryDays = 366 },
		},
		{
			name:   "dispute_window_out_of_bounds",
			mutate: func(e *AdminTransitionEvidence) { e.Policies[1].DisputeWindowDays = 3651 },
		},
		{
			name:   "changed_by_break_glass",
			mutate: func(e *AdminTransitionEvidence) { e.Policies[1].ChangedByBreakGlass = true },
		},
		{
			name:   "changed_by_unauthorized_actor",
			mutate: func(e *AdminTransitionEvidence) { e.Policies[1].ChangedBy = "member-ordinary" },
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			ev := buildValidAdminEvidence()
			tc.mutate(&ev)
			res := VerifyAdminTransitions(ev)
			if res.OK || res.FailureSummary[ErrAdminPolicyViolation] == 0 {
				t.Fatalf("expected E_ADMIN_POLICY_VIOLATION, got %+v", res)
			}
		})
	}
}
