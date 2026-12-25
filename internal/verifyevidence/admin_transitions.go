package verifyevidence

import (
	"fmt"
	"math/big"
	"sort"
	"strings"
	"time"

	"github.com/djshellshoxxx/circula/internal/domain"
)

const (
	// rollingCapWindowMs is the 24-hour rolling dual-control window (CPS-011 / SEC-011).
	rollingCapWindowMs int64 = 24 * 60 * 60 * 1000
	// newAdminApprovalDelayMs is the 24-hour tenure delay before a newly granted
	// administrator may approve a dual-control adjustment request (SEC-011).
	newAdminApprovalDelayMs int64 = 24 * 60 * 60 * 1000
	// breakGlassMaxDurationMs is the hard 4-hour maximum TTL for break-glass sessions (DEC-014 / SEC-013).
	breakGlassMaxDurationMs int64 = int64(domain.BreakGlassMaxTTL / time.Millisecond)
	// credentialRecoveryCooldownMs is the 72-hour post-recovery dispute reviewer cooldown (AUD4-F02 / CPS-012).
	credentialRecoveryCooldownMs int64 = 72 * 60 * 60 * 1000
)

// AdminTransitionEvidence captures historical governance, adjustment,
// break-glass, dispute, credential-reset, and policy records for offline
// compliance verification.
type AdminTransitionEvidence struct {
	SchemaVersion      string                    `json:"schema_version,omitempty"`
	NetworkID          string                    `json:"network_id"`
	ActiveAdminCount   int                       `json:"active_admin_count,omitempty"`
	AdminGrants        []AdminRoleRecord         `json:"admin_grants,omitempty"`
	Policies           []PolicyVersionRecord     `json:"policies,omitempty"`
	Adjustments        []AdjustmentRecord        `json:"adjustments,omitempty"`
	PendingAdjustments []PendingAdjustmentRecord `json:"pending_adjustments,omitempty"`
	BreakGlassSessions []BreakGlassRecord        `json:"break_glass_sessions,omitempty"`
	BreakGlassGrants   []BreakGlassGrantRecord   `json:"break_glass_grants,omitempty"`
	AuditEvents        []AuditEventSnapshot      `json:"audit_events,omitempty"`
	DisputeDecisions   []DisputeDecisionRecord   `json:"dispute_decisions,omitempty"`
	CredentialResets   []CredentialResetRecord   `json:"credential_resets,omitempty"`
}

// AdminRoleRecord describes one administrator role assignment lifecycle.
type AdminRoleRecord struct {
	MemberID            string `json:"member_id"`
	GrantedAtUnixMs     int64  `json:"granted_at_unix_ms"`
	RevokedAtUnixMs     *int64 `json:"revoked_at_unix_ms,omitempty"`
	IsBreakGlass        bool   `json:"is_break_glass,omitempty"`
	IsTemporaryRecovery bool   `json:"is_temporary_recovery,omitempty"`
	MemberActive        *bool  `json:"member_active,omitempty"`
}

func (g AdminRoleRecord) isActiveLastingAt(atMs int64) bool {
	if g.IsBreakGlass || g.IsTemporaryRecovery {
		return false
	}
	if g.MemberActive != nil && !*g.MemberActive {
		return false
	}
	if atMs < g.GrantedAtUnixMs {
		return false
	}
	if g.RevokedAtUnixMs != nil && atMs >= *g.RevokedAtUnixMs {
		return false
	}
	return true
}

// PolicyVersionRecord represents one append-only network policy version.
type PolicyVersionRecord struct {
	Version              int    `json:"version"`
	EffectiveAtUnixMs    int64  `json:"effective_at_unix_ms"`
	ChangedBy            string `json:"changed_by"`
	ChangedByBreakGlass  bool   `json:"changed_by_break_glass,omitempty"`
	Decimals             *int   `json:"decimals,omitempty"`
	DefaultCreditLimit   int64  `json:"default_credit_limit"`
	MaxTxAmount          int64  `json:"max_tx_amount"`
	ProposalExpiryDays   int    `json:"proposal_expiry_days"`
	DisputeWindowDays    int    `json:"dispute_window_days"`
	SignupGrant          int64  `json:"signup_grant,omitempty"`
	DualControlThreshold int64  `json:"dual_control_threshold,omitempty"`
}

// AdjustmentRecord represents a posted administrative adjustment or reversal of an adjustment.
type AdjustmentRecord struct {
	TxID                 string `json:"tx_id"`
	Kind                 string `json:"kind"`                    // "adjustment" or "reversal"
	OriginalKind         string `json:"original_kind,omitempty"` // "adjustment" when Kind == "reversal"
	ActorID              string `json:"actor_id"`
	Amount               int64  `json:"amount"`
	PostedAtUnixMs       int64  `json:"posted_at_unix_ms"`
	PendingAdjustmentID  string `json:"pending_adjustment_id,omitempty"`
	DualControlThreshold int64  `json:"dual_control_threshold,omitempty"`
	ActiveAdminCount     int    `json:"active_admin_count,omitempty"`
	ViaBreakGlass        bool   `json:"via_break_glass,omitempty"`
}

// PendingAdjustmentRecord represents a dual-control adjustment approval record.
type PendingAdjustmentRecord struct {
	ID                 string `json:"id"`
	ProposerID         string `json:"proposer_id"`
	ApproverID         string `json:"approver_id"`
	Amount             int64  `json:"amount"`
	Status             string `json:"status"` // "approved", "pending", "rejected", "cancelled", "expired"
	ProposedAtUnixMs   int64  `json:"proposed_at_unix_ms"`
	DecidedAtUnixMs    int64  `json:"decided_at_unix_ms"`
	ProposerBreakGlass bool   `json:"proposer_break_glass,omitempty"`
	ApproverBreakGlass bool   `json:"approver_break_glass,omitempty"`
}

// BreakGlassRecord describes one time-boxed operator break-glass session (SEC-013).
type BreakGlassRecord struct {
	ID              string   `json:"id"`
	NetworkID       string   `json:"network_id"`
	OperatorLabel   string   `json:"operator_label"`
	SecondOperator  string   `json:"second_operator"`
	Reason          string   `json:"reason"`
	OpenedAtUnixMs  int64    `json:"opened_at_unix_ms"`
	ExpiresAtUnixMs int64    `json:"expires_at_unix_ms"`
	ClosedAtUnixMs  *int64   `json:"closed_at_unix_ms,omitempty"`
	ActorIDs        []string `json:"actor_ids,omitempty"`
}

// BreakGlassGrantRecord describes a temporary admin role granted under a break-glass session.
type BreakGlassGrantRecord struct {
	SessionID       string `json:"session_id"`
	MemberID        string `json:"member_id"`
	Role            string `json:"role"`
	GrantedAtUnixMs int64  `json:"granted_at_unix_ms"`
}

// DisputeDecisionRecord describes one historical dispute resolution or re-review decision.
type DisputeDecisionRecord struct {
	DisputeID                     string   `json:"dispute_id"`
	TxID                          string   `json:"tx_id"`
	ReviewerID                    string   `json:"reviewer_id"`
	ReviewerPersonID              string   `json:"reviewer_person_id,omitempty"`
	DecidedAtUnixMs               int64    `json:"decided_at_unix_ms"`
	Outcome                       string   `json:"outcome,omitempty"`
	PayerID                       string   `json:"payer_id"`
	PayeeID                       string   `json:"payee_id"`
	ProposerID                    string   `json:"proposer_id,omitempty"`
	AcceptorID                    string   `json:"acceptor_id,omitempty"`
	OpenerID                      string   `json:"opener_id,omitempty"`
	PriorReverserIDs              []string `json:"prior_reverser_ids,omitempty"`
	OriginalReviewerID            string   `json:"original_reviewer_id,omitempty"`
	IsReReview                    bool     `json:"is_re_review,omitempty"`
	ReviewerBreakGlass            bool     `json:"reviewer_break_glass,omitempty"`
	ReviewerLastRecoveredAtUnixMs *int64   `json:"reviewer_last_recovered_at_unix_ms,omitempty"`
	ResetterMemberIDs             []string `json:"resetter_member_ids,omitempty"`
}

// CredentialResetRecord represents one append-only credential recovery or reset row (AUD4-F02).
type CredentialResetRecord struct {
	TargetPersonID      string `json:"target_person_id,omitempty"`
	TargetMemberID      string `json:"target_member_id,omitempty"`
	PerformedByMemberID string `json:"performed_by_member_id,omitempty"`
	PerformedByPersonID string `json:"performed_by_person_id,omitempty"`
	Kind                string `json:"kind,omitempty"`
	OccurredAtUnixMs    int64  `json:"occurred_at_unix_ms"`
}

// VerifyAdminTransitions independently checks historical administrative state
// transitions against Circula's approved governance rules:
//  1. Dual Control (CPS-011 / SEC-011)
//  2. Break-Glass Scope (SEC-013 / A3-F02 / DEC-014)
//  3. Dispute Decision Independence & AUD4-F02 Cooldown / Resetter Conflicts (CPS-012)
//  4. Policy Version Continuity & Bounds (DOM-030 / DEC-050)
func VerifyAdminTransitions(ev AdminTransitionEvidence) *VerificationResult {
	res := newResult()
	scope := scopeLabel(ev.NetworkID)

	res.addTrustAssumption("administrative transition verification assumes the supplied governance records reflect complete historical state; bind records to an externally checkpointed audit log to prevent omission by a malicious operator")
	res.addResidualRisk("without an externally signed checkpoint over the underlying audit trail, an operator could omit unauthorized administrative events from offline transition exports")

	if ev.SchemaVersion != "" && ev.SchemaVersion != EvidenceSchemaVersion {
		res.addFailure(ErrSchemaUnsupported, "input", "critical", scope, "admin_evidence", ev.NetworkID, "CPS-017",
			fmt.Sprintf("unsupported admin transition evidence schema_version %q", ev.SchemaVersion))
	}

	verifyPolicyContinuity(ev, scope, res)
	verifyBreakGlassScope(ev, scope, res)
	verifyDualControlAdjustments(ev, scope, res)
	verifyDisputeIndependence(ev, scope, res)

	res.Stats["policies"] = int64(len(ev.Policies))
	res.Stats["adjustments"] = int64(len(ev.Adjustments))
	res.Stats["break_glass_sessions"] = int64(len(ev.BreakGlassSessions))
	res.Stats["dispute_decisions"] = int64(len(ev.DisputeDecisions))

	return res.finalize(GuaranteeSelfConsistentOnly)
}

func verifyPolicyContinuity(ev AdminTransitionEvidence, scope string, res *VerificationResult) {
	res.addCheck("admin.policy_version_continuity")
	if len(ev.Policies) == 0 {
		return
	}

	var firstDecimals *int
	for i, p := range ev.Policies {
		wantVersion := i + 1
		id := fmt.Sprintf("v%d", p.Version)
		if p.Version != wantVersion {
			res.addFailure(ErrAdminPolicyViolation, "admin", "critical", scope, "policy", id, "DOM-030",
				fmt.Sprintf("policy versions must be contiguous 1..N: entry %d has version %d, expected %d", i, p.Version, wantVersion))
		}
		if i > 0 && p.EffectiveAtUnixMs < ev.Policies[i-1].EffectiveAtUnixMs {
			res.addFailure(ErrAdminPolicyViolation, "admin", "critical", scope, "policy", id, "DOM-030",
				fmt.Sprintf("policy v%d effective_at %d precedes v%d effective_at %d",
					p.Version, p.EffectiveAtUnixMs, ev.Policies[i-1].Version, ev.Policies[i-1].EffectiveAtUnixMs))
		}
		if p.Decimals != nil {
			if *p.Decimals < 0 || *p.Decimals > domain.MaxDecimals {
				res.addFailure(ErrAdminPolicyViolation, "admin", "critical", scope, "policy", id, "DEC-050",
					fmt.Sprintf("policy v%d decimals %d outside 0..%d", p.Version, *p.Decimals, domain.MaxDecimals))
			}
			if firstDecimals == nil {
				d := *p.Decimals
				firstDecimals = &d
			} else if *p.Decimals != *firstDecimals {
				res.addFailure(ErrAdminPolicyViolation, "admin", "critical", scope, "policy", id, "DOM-031",
					fmt.Sprintf("policy v%d changed immutable decimals from %d to %d", p.Version, *firstDecimals, *p.Decimals))
			}
		}
		if p.DefaultCreditLimit < 0 || p.DefaultCreditLimit > domain.MaxPolicyAmount {
			res.addFailure(ErrAdminPolicyViolation, "admin", "critical", scope, "policy", id, "DEC-050",
				fmt.Sprintf("policy v%d default_credit_limit %d outside 0..%d", p.Version, p.DefaultCreditLimit, domain.MaxPolicyAmount))
		}
		if p.MaxTxAmount < 1 || p.MaxTxAmount > domain.MaxPolicyAmount {
			res.addFailure(ErrAdminPolicyViolation, "admin", "critical", scope, "policy", id, "DEC-050",
				fmt.Sprintf("policy v%d max_tx_amount %d outside 1..%d", p.Version, p.MaxTxAmount, domain.MaxPolicyAmount))
		}
		if p.ProposalExpiryDays < 1 || p.ProposalExpiryDays > domain.MaxProposalExpiryDays {
			res.addFailure(ErrAdminPolicyViolation, "admin", "critical", scope, "policy", id, "DEC-050",
				fmt.Sprintf("policy v%d proposal_expiry_days %d outside 1..%d", p.Version, p.ProposalExpiryDays, domain.MaxProposalExpiryDays))
		}
		if p.DisputeWindowDays < 1 || p.DisputeWindowDays > domain.MaxDisputeWindowDays {
			res.addFailure(ErrAdminPolicyViolation, "admin", "critical", scope, "policy", id, "DEC-050",
				fmt.Sprintf("policy v%d dispute_window_days %d outside 1..%d", p.Version, p.DisputeWindowDays, domain.MaxDisputeWindowDays))
		}
		if p.SignupGrant < 0 || p.SignupGrant > domain.MaxPolicyAmount {
			res.addFailure(ErrAdminPolicyViolation, "admin", "critical", scope, "policy", id, "DEC-050",
				fmt.Sprintf("policy v%d signup_grant %d outside 0..%d", p.Version, p.SignupGrant, domain.MaxPolicyAmount))
		}
		if p.DualControlThreshold < 0 || p.DualControlThreshold > domain.MaxPolicyAmount {
			res.addFailure(ErrAdminPolicyViolation, "admin", "critical", scope, "policy", id, "DEC-050",
				fmt.Sprintf("policy v%d dual_control_threshold %d outside 0..%d", p.Version, p.DualControlThreshold, domain.MaxPolicyAmount))
		}
		if p.ChangedByBreakGlass || isBreakGlassOnlyActor(ev, p.ChangedBy, p.EffectiveAtUnixMs) {
			res.addFailure(ErrAdminPolicyViolation, "admin", "critical", scope, "policy", id, "SEC-013",
				fmt.Sprintf("policy v%d was changed by break-glass actor %q", p.Version, p.ChangedBy))
		}
		if p.Version > 1 {
			if strings.TrimSpace(p.ChangedBy) == "" {
				res.addFailure(ErrAdminPolicyViolation, "admin", "critical", scope, "policy", id, "DOM-030",
					fmt.Sprintf("policy v%d missing authorized changed_by actor", p.Version))
			} else if len(ev.AdminGrants) > 0 && p.ChangedBy != "system" && p.ChangedBy != "platform_operator" {
				if !hasLastingAdminGrantAt(ev.AdminGrants, p.ChangedBy, p.EffectiveAtUnixMs) {
					res.addFailure(ErrAdminPolicyViolation, "admin", "critical", scope, "policy", id, "DOM-030",
						fmt.Sprintf("policy v%d actor %q lacked active lasting admin authority at %d", p.Version, p.ChangedBy, p.EffectiveAtUnixMs))
				}
			}
		}
	}
}

func verifyBreakGlassScope(ev AdminTransitionEvidence, scope string, res *VerificationResult) {
	res.addCheck("admin.break_glass_scope")
	sessionsByID := make(map[string]BreakGlassRecord, len(ev.BreakGlassSessions))

	for _, bg := range ev.BreakGlassSessions {
		sessionsByID[bg.ID] = bg
		if strings.TrimSpace(bg.SecondOperator) == "" {
			res.addFailure(ErrAdminBreakGlassViolation, "admin", "critical", scope, "break_glass_session", bg.ID, "SEC-013",
				fmt.Sprintf("break-glass session %s missing mandatory second_operator", bg.ID))
		} else if strings.EqualFold(strings.TrimSpace(bg.SecondOperator), strings.TrimSpace(bg.OperatorLabel)) {
			res.addFailure(ErrAdminBreakGlassViolation, "admin", "critical", scope, "break_glass_session", bg.ID, "SEC-013",
				fmt.Sprintf("break-glass session %s second_operator %q must be distinct from primary operator", bg.ID, bg.SecondOperator))
		}
		dur := bg.ExpiresAtUnixMs - bg.OpenedAtUnixMs
		if dur <= 0 || dur > breakGlassMaxDurationMs {
			res.addFailure(ErrAdminBreakGlassViolation, "admin", "critical", scope, "break_glass_session", bg.ID, "DEC-014",
				fmt.Sprintf("break-glass session %s duration %dms exceeds allowed range (1..%dms / 4h)", bg.ID, dur, breakGlassMaxDurationMs))
		}
		if bg.ClosedAtUnixMs != nil {
			actualDur := *bg.ClosedAtUnixMs - bg.OpenedAtUnixMs
			if actualDur < 0 || actualDur > breakGlassMaxDurationMs {
				res.addFailure(ErrAdminBreakGlassViolation, "admin", "critical", scope, "break_glass_session", bg.ID, "DEC-014",
					fmt.Sprintf("break-glass session %s closed duration %dms exceeds 4h limit", bg.ID, actualDur))
			}
		}
	}

	// Build active break-glass actor windows from BreakGlassSessions.ActorIDs and BreakGlassGrants.
	type bgWindow struct {
		sessionID string
		actorID   string
		startMs   int64
		endMs     int64
	}
	var windows []bgWindow
	for _, bg := range ev.BreakGlassSessions {
		endMs := bg.ExpiresAtUnixMs
		if bg.ClosedAtUnixMs != nil && *bg.ClosedAtUnixMs < endMs {
			endMs = *bg.ClosedAtUnixMs
		}
		for _, actorID := range bg.ActorIDs {
			if actorID != "" {
				windows = append(windows, bgWindow{sessionID: bg.ID, actorID: actorID, startMs: bg.OpenedAtUnixMs, endMs: endMs})
			}
		}
	}
	for _, g := range ev.BreakGlassGrants {
		bg, exists := sessionsByID[g.SessionID]
		if !exists {
			res.addFailure(ErrAdminBreakGlassViolation, "admin", "critical", scope, "break_glass_grant", g.MemberID, "SEC-013",
				fmt.Sprintf("break-glass grant for %s references unknown session %s", g.MemberID, g.SessionID))
			continue
		}
		endMs := bg.ExpiresAtUnixMs
		if bg.ClosedAtUnixMs != nil && *bg.ClosedAtUnixMs < endMs {
			endMs = *bg.ClosedAtUnixMs
		}
		startMs := g.GrantedAtUnixMs
		if startMs == 0 {
			startMs = bg.OpenedAtUnixMs
		}
		windows = append(windows, bgWindow{sessionID: bg.ID, actorID: g.MemberID, startMs: startMs, endMs: endMs})
	}

	// Verify ZERO value-moving, credential, policy, dual-control, or erasure actions under break-glass.
	for _, aev := range ev.AuditEvents {
		if !isForbiddenBreakGlassAction(aev.Action) {
			continue
		}
		actorUnderBG := false
		var matchedSession string
		if aev.ActorType == "break_glass" {
			actorUnderBG = true
			matchedSession = "actor_type:break_glass"
		}
		if !actorUnderBG {
			for _, w := range windows {
				if aev.ActorID == w.actorID && aev.OccurredAtUnixMs >= w.startMs && aev.OccurredAtUnixMs <= w.endMs {
					// If the member does NOT hold an independent active lasting admin grant,
					// they were acting strictly under break-glass authority (A3-F02).
					if !hasLastingAdminGrantAt(ev.AdminGrants, aev.ActorID, aev.OccurredAtUnixMs) {
						actorUnderBG = true
						matchedSession = w.sessionID
						break
					}
				}
			}
		}
		if actorUnderBG {
			res.addFailure(ErrAdminBreakGlassViolation, "admin", "critical", scope, "audit_event", aev.ID, "A3-F02",
				fmt.Sprintf("forbidden action %q performed by break-glass actor %q (session %s)", aev.Action, aev.ActorID, matchedSession))
		}
	}
}

func isForbiddenBreakGlassAction(action string) bool {
	if action == "member.erased" || action == domain.ActMemberAnonymised ||
		action == domain.ActLimitChanged || action == "person.password_reset" || action == "person.recovered" {
		return true
	}
	for _, prefix := range []string{
		"transaction.",
		"adjustment.",
		"reversal.",
		"policy.",
		"credit_limit.",
		"dual_control.",
	} {
		if strings.HasPrefix(action, prefix) {
			return true
		}
	}
	return false
}

func verifyDualControlAdjustments(ev AdminTransitionEvidence, scope string, res *VerificationResult) {
	res.addCheck("admin.dual_control")
	if len(ev.Adjustments) == 0 {
		return
	}

	pendingByID := make(map[string]PendingAdjustmentRecord, len(ev.PendingAdjustments))
	for _, pa := range ev.PendingAdjustments {
		pendingByID[pa.ID] = pa
	}

	// Sort chronologically by PostedAtUnixMs (stable on TxID) so 24-hour rolling totals replay accurately.
	adjs := make([]AdjustmentRecord, len(ev.Adjustments))
	copy(adjs, ev.Adjustments)
	sort.Slice(adjs, func(i, j int) bool {
		if adjs[i].PostedAtUnixMs != adjs[j].PostedAtUnixMs {
			return adjs[i].PostedAtUnixMs < adjs[j].PostedAtUnixMs
		}
		return adjs[i].TxID < adjs[j].TxID
	})

	type directEntry struct {
		postedAtMs int64
		amount     int64
	}
	directHistoryByAdmin := make(map[string][]directEntry)

	for _, adj := range adjs {
		isAdjustment := adj.Kind == "" || adj.Kind == string(domain.KindAdjustment)
		isAdjReversal := adj.Kind == string(domain.KindReversal) && adj.OriginalKind == string(domain.KindAdjustment)
		if !isAdjustment && !isAdjReversal {
			continue
		}
		if adj.Amount <= 0 {
			res.addFailure(ErrAdminDualControlViolation, "admin", "critical", scope, "adjustment", adj.TxID, "LED-7",
				fmt.Sprintf("adjustment %s has non-positive amount %d", adj.TxID, adj.Amount))
			continue
		}
		if adj.ViaBreakGlass || isBreakGlassOnlyActor(ev, adj.ActorID, adj.PostedAtUnixMs) {
			res.addFailure(ErrAdminBreakGlassViolation, "admin", "critical", scope, "adjustment", adj.TxID, "A3-F02",
				fmt.Sprintf("adjustment %s executed under break-glass authority by %q", adj.TxID, adj.ActorID))
		}

		threshold := resolveDualControlThreshold(ev.Policies, adj)
		activeAdmins := resolveActiveAdminCount(ev, adj)

		// Compute rolling 24h prior direct adjustments + adjustment reversals by this admin (CPS-011).
		// Cutoff is strictly greater than PostedAt - 24h (86,400,000 ms exactly is outside the window).
		cutoffMs := adj.PostedAtUnixMs - rollingCapWindowMs
		var rollingPrior, amtBig, threshBig, combined big.Int
		for _, prev := range directHistoryByAdmin[adj.ActorID] {
			if prev.postedAtMs > cutoffMs && prev.postedAtMs <= adj.PostedAtUnixMs {
				rollingPrior.Add(&rollingPrior, amtBig.SetInt64(prev.amount))
			}
		}

		needsDualControl := false
		reason := ""
		if threshold > 0 {
			if isAdjustment && adj.Amount > threshold {
				needsDualControl = true
				reason = fmt.Sprintf("amount %d exceeds dual_control_threshold %d", adj.Amount, threshold)
			} else if isAdjReversal && activeAdmins >= 2 && adj.Amount > threshold {
				needsDualControl = true
				reason = fmt.Sprintf("adjustment reversal amount %d exceeds dual_control_threshold %d", adj.Amount, threshold)
			} else if activeAdmins >= 2 && adj.PendingAdjustmentID == "" {
				combined.Add(&rollingPrior, amtBig.SetInt64(adj.Amount))
				threshBig.SetInt64(threshold)
				if combined.Cmp(&threshBig) > 0 {
					needsDualControl = true
					reason = fmt.Sprintf("rolling 24h direct total %s exceeds dual_control_threshold %d", combined.String(), threshold)
				}
			}
		}

		if needsDualControl || adj.PendingAdjustmentID != "" {
			if adj.PendingAdjustmentID == "" {
				res.addFailure(ErrAdminDualControlViolation, "admin", "critical", scope, "adjustment", adj.TxID, "CPS-011",
					fmt.Sprintf("adjustment %s bypassed dual control (%s)", adj.TxID, reason))
			} else {
				verifyPendingApproval(ev, scope, adj, pendingByID, res)
			}
		}

		// Direct postings (without pending approval) AND adjustment reversals count toward rolling 24h cap (CPS-011).
		if adj.PendingAdjustmentID == "" || isAdjReversal {
			directHistoryByAdmin[adj.ActorID] = append(directHistoryByAdmin[adj.ActorID], directEntry{
				postedAtMs: adj.PostedAtUnixMs,
				amount:     adj.Amount,
			})
		}
	}
}

func verifyPendingApproval(
	ev AdminTransitionEvidence,
	scope string,
	adj AdjustmentRecord,
	pendingByID map[string]PendingAdjustmentRecord,
	res *VerificationResult,
) {
	pa, exists := pendingByID[adj.PendingAdjustmentID]
	if !exists {
		res.addFailure(ErrAdminDualControlViolation, "admin", "critical", scope, "adjustment", adj.TxID, "CPS-011",
			fmt.Sprintf("adjustment %s references missing pending_adjustment %q", adj.TxID, adj.PendingAdjustmentID))
		return
	}
	if pa.Status != "approved" {
		res.addFailure(ErrAdminDualControlViolation, "admin", "critical", scope, "pending_adjustment", pa.ID, "CPS-011",
			fmt.Sprintf("adjustment %s references pending_adjustment %s with status %q (must be approved)", adj.TxID, pa.ID, pa.Status))
	}
	if pa.Amount != adj.Amount {
		res.addFailure(ErrAdminDualControlViolation, "admin", "critical", scope, "pending_adjustment", pa.ID, "CPS-011",
			fmt.Sprintf("adjustment %s amount %d does not match approved pending_adjustment %s amount %d", adj.TxID, adj.Amount, pa.ID, pa.Amount))
	}
	if pa.ProposerID == "" || pa.ApproverID == "" || pa.ApproverID == pa.ProposerID {
		res.addFailure(ErrAdminDualControlViolation, "admin", "critical", scope, "pending_adjustment", pa.ID, "SEC-011",
			fmt.Sprintf("pending_adjustment %s must have distinct non-empty proposer %q and approver %q", pa.ID, pa.ProposerID, pa.ApproverID))
	}
	if pa.ProposerBreakGlass || isBreakGlassOnlyActor(ev, pa.ProposerID, pa.ProposedAtUnixMs) {
		res.addFailure(ErrAdminDualControlViolation, "admin", "critical", scope, "pending_adjustment", pa.ID, "SEC-013",
			fmt.Sprintf("pending_adjustment %s proposer %q acted under break-glass", pa.ID, pa.ProposerID))
	}
	if pa.ApproverBreakGlass || isBreakGlassOnlyActor(ev, pa.ApproverID, pa.DecidedAtUnixMs) {
		res.addFailure(ErrAdminDualControlViolation, "admin", "critical", scope, "pending_adjustment", pa.ID, "SEC-013",
			fmt.Sprintf("pending_adjustment %s approver %q acted under break-glass", pa.ID, pa.ApproverID))
	}
	// Verify approver is an active lasting admin with >= 24h tenure at approval time (SEC-011).
	if len(ev.AdminGrants) > 0 {
		okTenure := false
		activeLasting := false
		for _, g := range ev.AdminGrants {
			if g.MemberID != pa.ApproverID || !g.isActiveLastingAt(pa.DecidedAtUnixMs) {
				continue
			}
			activeLasting = true
			if pa.DecidedAtUnixMs-g.GrantedAtUnixMs >= newAdminApprovalDelayMs {
				okTenure = true
				break
			}
		}
		if !activeLasting {
			res.addFailure(ErrAdminDualControlViolation, "admin", "critical", scope, "pending_adjustment", pa.ID, "SEC-011",
				fmt.Sprintf("pending_adjustment %s approver %q was not an active lasting admin at %d", pa.ID, pa.ApproverID, pa.DecidedAtUnixMs))
		} else if !okTenure {
			res.addFailure(ErrAdminDualControlViolation, "admin", "critical", scope, "pending_adjustment", pa.ID, "SEC-011",
				fmt.Sprintf("pending_adjustment %s approver %q lacked mandatory 24h admin tenure at %d", pa.ID, pa.ApproverID, pa.DecidedAtUnixMs))
		}
	}
}

func verifyDisputeIndependence(ev AdminTransitionEvidence, scope string, res *VerificationResult) {
	res.addCheck("admin.dispute_independence")
	for _, d := range ev.DisputeDecisions {
		if d.ReviewerID == "" {
			res.addFailure(ErrAdminDisputeConflict, "admin", "critical", scope, "dispute", d.DisputeID, "CPS-012",
				fmt.Sprintf("dispute %s decision has empty reviewer_id", d.DisputeID))
			continue
		}
		if d.ReviewerBreakGlass || isBreakGlassOnlyActor(ev, d.ReviewerID, d.DecidedAtUnixMs) {
			res.addFailure(ErrAdminDisputeConflict, "admin", "critical", scope, "dispute", d.DisputeID, "DEC-014",
				fmt.Sprintf("dispute %s decided under break-glass authority by %q", d.DisputeID, d.ReviewerID))
		}

		// Build set of transaction-conflicted member IDs.
		conflictIDs := map[string]string{}
		addConflict := func(id, role string) {
			if id != "" {
				if _, exists := conflictIDs[id]; !exists {
					conflictIDs[id] = role
				}
			}
		}
		addConflict(d.PayerID, "payer")
		addConflict(d.PayeeID, "payee")
		addConflict(d.ProposerID, "proposer")
		addConflict(d.AcceptorID, "acceptor")
		addConflict(d.OpenerID, "opener")
		for _, revID := range d.PriorReverserIDs {
			addConflict(revID, "prior_reverser")
		}
		if d.IsReReview {
			addConflict(d.OriginalReviewerID, "original_reviewer")
		}

		if role, conflicted := conflictIDs[d.ReviewerID]; conflicted {
			res.addFailure(ErrAdminDisputeConflict, "admin", "critical", scope, "dispute", d.DisputeID, "CPS-012",
				fmt.Sprintf("dispute %s reviewer %q is conflicted (%s on transaction %s)", d.DisputeID, d.ReviewerID, role, d.TxID))
		}

		// AUD4-F02 Layer 1: 72-hour credential recovery cooldown (strictly < resetAt + 72h).
		if d.ReviewerLastRecoveredAtUnixMs != nil {
			if d.DecidedAtUnixMs < *d.ReviewerLastRecoveredAtUnixMs+credentialRecoveryCooldownMs {
				res.addFailure(ErrAdminDisputeConflict, "admin", "critical", scope, "dispute", d.DisputeID, "AUD4-F02",
					fmt.Sprintf("dispute %s reviewer %q decided within 72h credential recovery cooldown", d.DisputeID, d.ReviewerID))
			}
		}
		for _, cr := range ev.CredentialResets {
			if cr.OccurredAtUnixMs > d.DecidedAtUnixMs {
				continue
			}
			isReviewerTarget := (cr.TargetMemberID != "" && cr.TargetMemberID == d.ReviewerID) ||
				(d.ReviewerPersonID != "" && cr.TargetPersonID == d.ReviewerPersonID)
			if isReviewerTarget && d.DecidedAtUnixMs < cr.OccurredAtUnixMs+credentialRecoveryCooldownMs {
				res.addFailure(ErrAdminDisputeConflict, "admin", "critical", scope, "dispute", d.DisputeID, "AUD4-F02",
					fmt.Sprintf("dispute %s reviewer %q decided within 72h of credential reset at %d", d.DisputeID, d.ReviewerID, cr.OccurredAtUnixMs))
			}
		}

		// AUD4-F02 Layer 2: resetter conflicts (both directions).
		// (a) Admin who reset the reviewer's credential is conflicted on the transaction (CPS-012 §6).
		resetters := make(map[string]bool)
		for _, rID := range d.ResetterMemberIDs {
			if rID != "" {
				resetters[rID] = true
			}
		}
		for _, cr := range ev.CredentialResets {
			isReviewerTarget := (cr.TargetMemberID != "" && cr.TargetMemberID == d.ReviewerID) ||
				(d.ReviewerPersonID != "" && cr.TargetPersonID == d.ReviewerPersonID)
			if isReviewerTarget && cr.PerformedByMemberID != "" {
				resetters[cr.PerformedByMemberID] = true
			}
			// (b) Reviewer performed a credential reset on either party / transaction actor (resetter_conflict).
			reviewerPerformed := (cr.PerformedByMemberID != "" && cr.PerformedByMemberID == d.ReviewerID) ||
				(d.ReviewerPersonID != "" && cr.PerformedByPersonID == d.ReviewerPersonID)
			if reviewerPerformed && cr.TargetMemberID != "" {
				if role, conflicted := conflictIDs[cr.TargetMemberID]; conflicted {
					res.addFailure(ErrAdminDisputeConflict, "admin", "critical", scope, "dispute", d.DisputeID, "AUD4-F02",
						fmt.Sprintf("dispute %s reviewer %q has resetter_conflict: performed credential reset on %s (%s)",
							d.DisputeID, d.ReviewerID, role, cr.TargetMemberID))
				}
			}
		}
		for resetterID := range resetters {
			if role, conflicted := conflictIDs[resetterID]; conflicted {
				res.addFailure(ErrAdminDisputeConflict, "admin", "critical", scope, "dispute", d.DisputeID, "AUD4-F02",
					fmt.Sprintf("dispute %s reviewer %q has resetter_conflict: credential resetter %q is %s on transaction %s",
						d.DisputeID, d.ReviewerID, resetterID, role, d.TxID))
			}
		}
	}
}

func resolveDualControlThreshold(policies []PolicyVersionRecord, adj AdjustmentRecord) int64 {
	if adj.DualControlThreshold > 0 {
		return adj.DualControlThreshold
	}
	var best *PolicyVersionRecord
	for i := range policies {
		p := &policies[i]
		if p.EffectiveAtUnixMs <= adj.PostedAtUnixMs {
			if best == nil || p.Version > best.Version {
				best = p
			}
		}
	}
	if best != nil {
		return best.DualControlThreshold
	}
	return 0
}

func resolveActiveAdminCount(ev AdminTransitionEvidence, adj AdjustmentRecord) int {
	if adj.ActiveAdminCount > 0 {
		return adj.ActiveAdminCount
	}
	if ev.ActiveAdminCount > 0 {
		return ev.ActiveAdminCount
	}
	active := make(map[string]bool)
	for _, g := range ev.AdminGrants {
		if g.isActiveLastingAt(adj.PostedAtUnixMs) {
			active[g.MemberID] = true
		}
	}
	return len(active)
}

func hasLastingAdminGrantAt(grants []AdminRoleRecord, memberID string, atMs int64) bool {
	for _, g := range grants {
		if g.MemberID == memberID && g.isActiveLastingAt(atMs) {
			return true
		}
	}
	return false
}

func isBreakGlassOnlyActor(ev AdminTransitionEvidence, actorID string, atMs int64) bool {
	if actorID == "" {
		return false
	}
	if hasLastingAdminGrantAt(ev.AdminGrants, actorID, atMs) {
		return false
	}
	sessionsByID := make(map[string]BreakGlassRecord, len(ev.BreakGlassSessions))
	for _, bg := range ev.BreakGlassSessions {
		sessionsByID[bg.ID] = bg
		endMs := bg.ExpiresAtUnixMs
		if bg.ClosedAtUnixMs != nil && *bg.ClosedAtUnixMs < endMs {
			endMs = *bg.ClosedAtUnixMs
		}
		if atMs >= bg.OpenedAtUnixMs && atMs <= endMs {
			for _, id := range bg.ActorIDs {
				if id == actorID {
					return true
				}
			}
		}
	}
	for _, g := range ev.BreakGlassGrants {
		if g.MemberID != actorID {
			continue
		}
		bg, ok := sessionsByID[g.SessionID]
		if !ok {
			continue
		}
		endMs := bg.ExpiresAtUnixMs
		if bg.ClosedAtUnixMs != nil && *bg.ClosedAtUnixMs < endMs {
			endMs = *bg.ClosedAtUnixMs
		}
		startMs := g.GrantedAtUnixMs
		if startMs == 0 {
			startMs = bg.OpenedAtUnixMs
		}
		if atMs >= startMs && atMs <= endMs {
			return true
		}
	}
	return false
}
