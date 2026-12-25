package verifyevidence

import (
	"encoding/json"
	"strings"

	"github.com/djshellshoxxx/circula/internal/statecommit"
)

// Portable schema version identifiers for offline verification inputs and outputs.
const (
	EvidenceSchemaVersion = "circula.verification.evidence.v1"
	ResultSchemaVersion   = "circula.verification.result.v1"
)

// GuaranteeLevel explicitly classifies the trust guarantee achieved by a verification run.
type GuaranteeLevel string

const (
	GuaranteeFailed                 GuaranteeLevel = "failed"
	GuaranteeSelfConsistentOnly     GuaranteeLevel = "self_consistent_only"
	GuaranteeHMACAnchored           GuaranteeLevel = "hmac_anchored"
	GuaranteeExternallyCheckpointed GuaranteeLevel = "externally_checkpointed"
	GuaranteeQuorumAttested         GuaranteeLevel = "quorum_attested"
)

// FailureCode is a stable machine-readable code for each verification failure class.
type FailureCode string

const (
	ErrInputInvalid               FailureCode = "E_INPUT_INVALID"
	ErrSchemaUnsupported          FailureCode = "E_SCHEMA_UNSUPPORTED"
	ErrBalanceMismatch            FailureCode = "E_BALANCE_MISMATCH"
	ErrBalanceBoundExceeded       FailureCode = "E_BALANCE_BOUND_EXCEEDED"
	ErrDoubleEntryViolation       FailureCode = "E_DOUBLE_ENTRY_VIOLATION"
	ErrConservationViolation      FailureCode = "E_CONSERVATION_VIOLATION"
	ErrReversalMismatch           FailureCode = "E_REVERSAL_MISMATCH"
	ErrCreditLimitViolation       FailureCode = "E_CREDIT_LIMIT_VIOLATION" //nolint:gosec // G101 false positive: failure code enum constant, not a credential
	ErrCreditWitnessInvalid       FailureCode = "E_CREDIT_WITNESS_INVALID"
	ErrLedgerSeqViolation         FailureCode = "E_LEDGER_SEQ_VIOLATION"
	ErrSystemAccountViolation     FailureCode = "E_SYSTEM_ACCOUNT_VIOLATION"
	ErrAuditSequenceGap           FailureCode = "E_AUDIT_SEQUENCE_GAP"
	ErrAuditChainBroken           FailureCode = "E_AUDIT_CHAIN_BROKEN"
	ErrAuditHashMismatch          FailureCode = "E_AUDIT_HASH_MISMATCH"
	ErrAuditHeadMismatch          FailureCode = "E_AUDIT_HEAD_MISMATCH"
	ErrAuditDelimiterViolation    FailureCode = "E_AUDIT_DELIMITER_VIOLATION"
	ErrAnchorMACInvalid           FailureCode = "E_ANCHOR_MAC_INVALID"
	ErrAnchorDBIDMismatch         FailureCode = "E_ANCHOR_DBID_MISMATCH"
	ErrAnchorHistoryMismatch      FailureCode = "E_ANCHOR_HISTORY_MISMATCH"
	ErrCheckpointSignatureInvalid FailureCode = "E_CHECKPOINT_SIGNATURE_INVALID"
	ErrRollbackDetected           FailureCode = "E_ROLLBACK_DETECTED"
	ErrEquivocationDetected       FailureCode = "E_EQUIVOCATION_DETECTED"
	ErrMirrorDivergence           FailureCode = "E_MIRROR_DIVERGENCE"
	ErrAdminDualControlViolation  FailureCode = "E_ADMIN_DUAL_CONTROL_VIOLATION"
	ErrAdminBreakGlassViolation   FailureCode = "E_ADMIN_BREAK_GLASS_VIOLATION"
	ErrAdminDisputeConflict       FailureCode = "E_ADMIN_DISPUTE_CONFLICT"
	ErrAdminPolicyViolation       FailureCode = "E_ADMIN_POLICY_VIOLATION"
	ErrSelectiveProofInvalid      FailureCode = "E_SELECTIVE_PROOF_INVALID"
	ErrDisclosureInvalid          FailureCode = "E_DISCLOSURE_INVALID"
	ErrStateCommitmentInvalid     FailureCode = "E_STATE_COMMITMENT_INVALID"
)

// Trust warning constants reused consistently across verification results.
const (
	WarnLocalHashChainOnly = "local hash chain alone does not prevent a malicious operator with database write access from rewriting history; supply externally retained checkpoints for rollback and equivocation resistance"
	WarnHMACKeyHolderRisk  = "symmetric HMAC anchor defends against a storage-only attacker without the key, but does not prevent a key-holding operator from rewriting history and forging a new anchor"
	WarnUnkeyedAnchor      = "audit anchor was verified without an HMAC key; anchor contents are unauthenticated and could be forged by any party able to edit the anchor file"
	WarnUnsignedCheckpoint = "external checkpoint observations were checked without cryptographic signature verification; supply a CheckpointSignatureVerifier (e.g., Ed25519 / M-of-N quorum) to resist operator forgery"
	WarnMirrorBestEffort   = "auditMirror records are best-effort and omit summary_before, summary_after, reason, and subject_ids by design (CPS-013 §4.2 / SEC-018), so mirror checks detect hash divergence on captured records but cannot recompute full AuditHash preimages or prove no lines were dropped"
)

// VerificationFailure describes one machine-readable verification violation.
type VerificationFailure struct {
	Code       FailureCode `json:"code"`
	Category   string      `json:"category"`
	Severity   string      `json:"severity"`
	Scope      string      `json:"scope"`
	EntityType string      `json:"entity_type"`
	EntityID   string      `json:"entity_id"`
	Invariant  string      `json:"invariant"`
	Message    string      `json:"message"`
}

// AccountDigest matches service/export.go: SHA-256 of "<account_id>,<balance>\n"
// sorted by account_id in byte order for accounts with non-zero balance.
type AccountDigest struct {
	NonZero int64  `json:"nonzero"`
	SHA256  string `json:"sha256"`
}

// HistoricalLimitCoverage reports the completeness of CPS-002 §9.1(5)
// historical credit-limit witness replay across forward debit entries.
type HistoricalLimitCoverage struct {
	Status                 string `json:"status"`
	CheckedDebits          int64  `json:"checked_debits"`
	SystemDebits           int64  `json:"system_debits"`
	LegacyUnverifiedDebits int64  `json:"legacy_unverified_debits"`
	UnverifiableDebits     int64  `json:"unverifiable_debits"`
}

// VerificationResult is the machine-readable output emitted by all verifiers
// in this package (schema_version: "circula.verification.result.v1").
type VerificationResult struct {
	SchemaVersion           string                   `json:"schema_version"`
	OK                      bool                     `json:"ok"`
	GuaranteeLevel          GuaranteeLevel           `json:"guarantee_level"`
	FailureSummary          map[FailureCode]int      `json:"failure_summary"`
	Failures                []VerificationFailure    `json:"failures"`
	ChecksExecuted          []string                 `json:"checks_executed"`
	TrustAssumptions        []string                 `json:"trust_assumptions"`
	ResidualRisks           []string                 `json:"residual_risks"`
	AccountDigest           *AccountDigest           `json:"account_digest,omitempty"`
	Stats                   map[string]int64         `json:"stats,omitempty"`
	HistoricalLimitCoverage *HistoricalLimitCoverage `json:"historical_limit_coverage,omitempty"`
}

func newResult() *VerificationResult {
	return &VerificationResult{
		SchemaVersion:    ResultSchemaVersion,
		OK:               true,
		GuaranteeLevel:   GuaranteeSelfConsistentOnly,
		FailureSummary:   map[FailureCode]int{},
		Failures:         []VerificationFailure{},
		ChecksExecuted:   []string{},
		TrustAssumptions: []string{},
		ResidualRisks:    []string{},
		Stats:            map[string]int64{},
	}
}

func (r *VerificationResult) addCheck(name string) {
	for _, existing := range r.ChecksExecuted {
		if existing == name {
			return
		}
	}
	r.ChecksExecuted = append(r.ChecksExecuted, name)
}

func (r *VerificationResult) addTrustAssumption(msg string) {
	if msg == "" {
		return
	}
	for _, existing := range r.TrustAssumptions {
		if existing == msg {
			return
		}
	}
	r.TrustAssumptions = append(r.TrustAssumptions, msg)
}

func (r *VerificationResult) addResidualRisk(msg string) {
	if msg == "" {
		return
	}
	for _, existing := range r.ResidualRisks {
		if existing == msg {
			return
		}
	}
	r.ResidualRisks = append(r.ResidualRisks, msg)
}

func (r *VerificationResult) addFailure(code FailureCode, category, severity, scope, entityType, entityID, invariant, message string) {
	r.OK = false
	r.GuaranteeLevel = GuaranteeFailed
	r.FailureSummary[code]++
	r.Failures = append(r.Failures, VerificationFailure{
		Code:       code,
		Category:   category,
		Severity:   severity,
		Scope:      scope,
		EntityType: entityType,
		EntityID:   entityID,
		Invariant:  invariant,
		Message:    message,
	})
}

func (r *VerificationResult) finalize(okLevel GuaranteeLevel) *VerificationResult {
	if len(r.ChecksExecuted) == 0 {
		r.addCheck("verification.input_validation")
	}
	if len(r.TrustAssumptions) == 0 {
		r.addTrustAssumption("offline verification evaluates only the supplied evidence artifacts under fail-closed protocol rules")
	}
	if len(r.Failures) > 0 || !r.OK {
		r.OK = false
		r.GuaranteeLevel = GuaranteeFailed
		return r
	}
	r.OK = true
	r.GuaranteeLevel = okLevel
	return r
}

func (r *VerificationResult) merge(other *VerificationResult) {
	if other == nil {
		return
	}
	for _, c := range other.ChecksExecuted {
		r.addCheck(c)
	}
	for _, ta := range other.TrustAssumptions {
		r.addTrustAssumption(ta)
	}
	for _, rr := range other.ResidualRisks {
		r.addResidualRisk(rr)
	}
	for _, f := range other.Failures {
		r.addFailure(f.Code, f.Category, f.Severity, f.Scope, f.EntityType, f.EntityID, f.Invariant, f.Message)
	}
	if other.AccountDigest != nil && r.AccountDigest == nil {
		cp := *other.AccountDigest
		r.AccountDigest = &cp
	}
	if other.HistoricalLimitCoverage != nil {
		if r.HistoricalLimitCoverage == nil {
			cp := *other.HistoricalLimitCoverage
			r.HistoricalLimitCoverage = &cp
		} else {
			r.HistoricalLimitCoverage.CheckedDebits += other.HistoricalLimitCoverage.CheckedDebits
			r.HistoricalLimitCoverage.SystemDebits += other.HistoricalLimitCoverage.SystemDebits
			r.HistoricalLimitCoverage.LegacyUnverifiedDebits += other.HistoricalLimitCoverage.LegacyUnverifiedDebits
			r.HistoricalLimitCoverage.UnverifiableDebits += other.HistoricalLimitCoverage.UnverifiableDebits
			if r.HistoricalLimitCoverage.LegacyUnverifiedDebits > 0 || r.HistoricalLimitCoverage.UnverifiableDebits > 0 {
				r.HistoricalLimitCoverage.Status = "partial"
			}
		}
	}
	for k, v := range other.Stats {
		r.Stats[k] += v
	}
}

func guaranteeRank(level GuaranteeLevel) int {
	switch level {
	case GuaranteeFailed:
		return 0
	case GuaranteeSelfConsistentOnly:
		return 1
	case GuaranteeHMACAnchored:
		return 2
	case GuaranteeExternallyCheckpointed:
		return 3
	case GuaranteeQuorumAttested:
		return 4
	default:
		return 0
	}
}

// CheckpointSignatureResult reports the outcome of verifying cryptographic
// signature(s) on a CheckpointObservation.
type CheckpointSignatureResult struct {
	Verified        bool
	Quorum          bool
	VerifiedSigners int
	Threshold       int
	Detail          string
}

// CheckpointSignatureVerifier is the clean extension interface allowing
// callers (such as a future Ed25519 / M-of-N quorum state-commitment module)
// to supply asymmetric checkpoint signature verification without duplicating
// elliptic-curve logic in verifyevidence.
type CheckpointSignatureVerifier interface {
	VerifyCheckpoint(obs CheckpointObservation) (CheckpointSignatureResult, error)
}

// InclusionProofVerifier is the clean extension interface allowing callers to
// plug in an external Merkle inclusion proof verifier. When nil,
// VerifySelectiveInclusion uses the built-in RFC 6962-style SHA-256 verifier.
type InclusionProofVerifier interface {
	VerifyInclusion(bundle SelectiveInclusionBundle) error
}

// EvidenceBundle is the portable top-level container carrying offline evidence
// artifacts for composite verification (schema_version: "circula.verification.evidence.v1").
type EvidenceBundle struct {
	SchemaVersion       string                     `json:"schema_version"`
	Snapshot            *LedgerSnapshot            `json:"snapshot,omitempty"`
	AuditEvents         []AuditEventSnapshot       `json:"audit_events,omitempty"`
	AuditHead           *AuditHeadSnapshot         `json:"audit_head,omitempty"`
	ExternalAnchors     []json.RawMessage          `json:"external_anchors,omitempty"`
	ExternalCheckpoints []CheckpointObservation    `json:"external_checkpoints,omitempty"`
	MirrorRecords       []json.RawMessage          `json:"mirror_records,omitempty"`
	AdminEvidence       *AdminTransitionEvidence   `json:"admin_evidence,omitempty"`
	SelectiveClaims     []SelectiveInclusionBundle `json:"selective_claims,omitempty"`
}

// BundleVerifyOptions supplies optional verifier hooks and anchor credentials
// for VerifyEvidenceBundle.
type BundleVerifyOptions struct {
	AnchorHMACKey     []byte
	ExpectedDBID      string
	SignatureVerifier CheckpointSignatureVerifier
	InclusionVerifier InclusionProofVerifier
}

// VerifyEvidenceBundle evaluates all evidence sections present in bundle and
// aggregates failures, trust assumptions, residual risks, and achieved guarantee level.
func VerifyEvidenceBundle(bundle EvidenceBundle, opts BundleVerifyOptions) *VerificationResult {
	res := newResult()
	res.addCheck("bundle.schema_and_sections")
	if bundle.SchemaVersion != EvidenceSchemaVersion {
		res.addTrustAssumption("offline evidence bundle verification enforces strict circula.verification.evidence.v1 schema versioning")
		res.addFailure(
			ErrSchemaUnsupported, "input", "critical", "bundle", "evidence_bundle", "",
			"CPS-017", "unsupported evidence bundle schema_version "+bundle.SchemaVersion,
		)
		return res.finalize(GuaranteeFailed)
	}

	bestLevel := GuaranteeSelfConsistentOnly
	ranAny := false

	// Collect audit events for cross-checking anchors, checkpoints, and mirrors.
	var allAudit []AuditEventSnapshot
	if bundle.Snapshot != nil {
		ranAny = true
		snapRes := VerifySnapshot(*bundle.Snapshot)
		res.merge(snapRes)
		allAudit = append(allAudit, bundle.Snapshot.AuditEvents...)
	}
	if len(bundle.AuditEvents) > 0 {
		allAudit = append(allAudit, bundle.AuditEvents...)
		if bundle.Snapshot == nil {
			ranAny = true
			scope := bundle.AuditEvents[0].NetworkID
			auditRes := verifyAuditChainSlice(scope, bundle.AuditEvents, bundle.AuditHead, false)
			res.merge(auditRes)
		}
	}

	for _, rawAnchor := range bundle.ExternalAnchors {
		ranAny = true
		aRes := VerifyAuditAnchorV2(rawAnchor, opts.AnchorHMACKey, opts.ExpectedDBID, allAudit)
		res.merge(aRes)
		if aRes.OK && guaranteeRank(aRes.GuaranteeLevel) > guaranteeRank(bestLevel) {
			bestLevel = aRes.GuaranteeLevel
		}
	}

	if len(bundle.ExternalCheckpoints) > 0 {
		ranAny = true
		hRes := DetectInconsistentHistoriesWithChain(bundle.ExternalCheckpoints, allAudit, opts.SignatureVerifier)
		res.merge(hRes)
		if hRes.OK && guaranteeRank(hRes.GuaranteeLevel) > guaranteeRank(bestLevel) {
			bestLevel = hRes.GuaranteeLevel
		}
	}

	if len(bundle.MirrorRecords) > 0 {
		ranAny = true
		lines := make([][]byte, len(bundle.MirrorRecords))
		for i, raw := range bundle.MirrorRecords {
			lines[i] = raw
		}
		mRes := VerifyMirrorConsistency(lines, allAudit, bundle.ExternalCheckpoints)
		res.merge(mRes)
	}

	if bundle.AdminEvidence != nil {
		ranAny = true
		admRes := VerifyAdminTransitions(*bundle.AdminEvidence)
		res.merge(admRes)
	}

	for _, claim := range bundle.SelectiveClaims {
		ranAny = true
		sRes := VerifySelectiveInclusionWithVerifier(claim, opts.InclusionVerifier, opts.SignatureVerifier)
		res.merge(sRes)
		if sRes.OK && guaranteeRank(sRes.GuaranteeLevel) > guaranteeRank(bestLevel) {
			bestLevel = sRes.GuaranteeLevel
		}
	}

	if !ranAny {
		res.addTrustAssumption("offline evidence bundle verification requires at least one verifiable evidence section")
		res.addFailure(
			ErrInputInvalid, "input", "error", "bundle", "evidence_bundle", "",
			"CPS-017", "evidence bundle contains no verifiable sections",
		)
		return res.finalize(GuaranteeFailed)
	}

	return res.finalize(bestLevel)
}

func ctEqualString(a, b string) bool {
	return statecommit.ConstantTimeEqualStrings(a, b)
}

func validLowerHex64(s string) bool {
	return statecommit.IsLowerHex64(s)
}

func scopeLabel(netID string) string {
	if netID == "" {
		return "platform"
	}
	return netID
}

func hasUnitSeparator(s string) bool {
	return strings.IndexByte(s, 0x1f) >= 0
}
