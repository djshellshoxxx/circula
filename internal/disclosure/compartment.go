package disclosure

import (
	"encoding/json"
	"fmt"
	"reflect"
	"regexp"
	"sort"
	"strings"

	"github.com/djshellshoxxx/circula/internal/statecommit"
)

const maxCompartmentDepth = 32

// TrustBoundary enumerates Circula's enforceable data-crossing boundaries
// between the TB2 domain core and downstream operational, member, witness, and
// external verifier planes.
type TrustBoundary string

const (
	// TB2ToTB4AuditMirror governs metadata-only auditMirror lines (CPS-013 §4.2 / SEC-018).
	TB2ToTB4AuditMirror TrustBoundary = "tb2_to_tb4_audit_mirror"

	// TB2ToTB4AuditAnchor governs off-host audit-anchor v2 checkpoint files (CPS-013 §4.1).
	TB2ToTB4AuditAnchor TrustBoundary = "tb2_to_tb4_audit_anchor"

	// TB2ToTB7BlindedWitness governs blinded witness summaries and attestations (TB7b).
	TB2ToTB7BlindedWitness TrustBoundary = "tb2_to_tb7_blinded_witness"

	// TB2ToMemberAuditView governs member-scoped audit history views (internal/service/audit_read.go).
	TB2ToMemberAuditView TrustBoundary = "tb2_to_member_audit_view"

	// TB2ToExternalVerifier governs selective disclosure and public verification artifacts (TB7a).
	TB2ToExternalVerifier TrustBoundary = "tb2_to_external_verifier"
)

// Valid reports whether b is a recognized TrustBoundary constant.
func (b TrustBoundary) Valid() bool {
	switch b {
	case TB2ToTB4AuditMirror,
		TB2ToTB4AuditAnchor,
		TB2ToTB7BlindedWitness,
		TB2ToMemberAuditView,
		TB2ToExternalVerifier:
		return true
	default:
		return false
	}
}

// BoundaryViolation describes a single fail-closed compartment policy failure
// detected by ValidateBoundaryCrossing.
type BoundaryViolation struct {
	Path   string `json:"path"`
	Key    string `json:"key,omitempty"`
	Code   string `json:"code"`
	Reason string `json:"reason"`
}

// BoundaryValidationResult is the deterministic, fail-closed result of
// ValidateBoundaryCrossing.
type BoundaryValidationResult struct {
	Boundary   TrustBoundary       `json:"boundary"`
	Allowed    bool                `json:"allowed"`
	Violations []BoundaryViolation `json:"violations,omitempty"`
}

// globalSecretPIIKeys are unconditionally blocked across EVERY trust boundary.
var globalSecretPIIKeys = map[string]struct{}{
	"password_hash":    {},
	"mfa_secret":       {},
	"recovery_code":    {},
	"session_token":    {},
	"api_token":        {},
	"email":            {},
	"phone":            {},
	"ip_address":       {},
	"activity_signals": {},
	"raw_person_id":    {},
}

var auditMirrorForbiddenKeys = map[string]struct{}{
	"summary_before": {},
	"summary_after":  {},
	"reason":         {},
	"subject_ids":    {},
	"idem_ref":       {},
	"balance":        {},
	"amount":         {},
	"note":           {},
	"display_name":   {},
	"handle":         {},
}

var auditMirrorAllowedKeys = map[string]struct{}{
	"network_id":  {},
	"seq":         {},
	"id":          {},
	"occurred_at": {},
	"actor_type":  {},
	"actor_id":    {},
	"action":      {},
	"target_type": {},
	"target_id":   {},
	"request_id":  {},
	"prev_hash":   {},
	"hash":        {},
}

var auditAnchorForbiddenKeys = map[string]struct{}{
	"summary_before": {},
	"summary_after":  {},
	"reason":         {},
	"subject_ids":    {},
	"member_id":      {},
	"account_id":     {},
	"actor_id":       {},
	"target_id":      {},
	"amount":         {},
	"balance":        {},
	"note":           {},
	"request_id":     {},
	"idem_ref":       {},
}

var auditAnchorTopAllowedKeys = map[string]struct{}{
	"version":    {},
	"created_at": {},
	"db_id":      {},
	"networks":   {},
	"platform":   {},
	"mac":        {},
}

var auditAnchorNetworkAllowedKeys = map[string]struct{}{
	"network_id": {},
	"slug":       {},
	"seq":        {},
	"hash":       {},
}

var auditAnchorPlatformAllowedKeys = map[string]struct{}{
	"seq":  {},
	"hash": {},
}

var blindedWitnessForbiddenKeys = map[string]struct{}{
	"network_id":     {},
	"slug":           {},
	"member_id":      {},
	"account_id":     {},
	"amount":         {},
	"balance":        {},
	"reason":         {},
	"summary_before": {},
	"summary_after":  {},
	"subject_ids":    {},
	"note":           {},
	"request_id":     {},
	"idem_ref":       {},
}

var blindedWitnessTopAllowedKeys = map[string]struct{}{
	"schema_version":   {},
	"blinded_scope_id": {},
	"audit_seq":        {},
	"audit_hash":       {},
	"ledger_seq":       {},
	"backup_seq":       {},
	"state_root":       {},
	"created_at_ms":    {},
	"attestations":     {},
}

var blindedWitnessAttestationAllowedKeys = map[string]struct{}{
	"witness_id":    {},
	"signature_hex": {},
}

var memberAuditForbiddenKeys = map[string]struct{}{
	"prev_hash":   {},
	"hash":        {},
	"subject_ids": {},
	"request_id":  {},
	"idem_ref":    {},
}

var memberAuditTopAllowedKeys = map[string]struct{}{
	"id":             {},
	"network_id":     {},
	"seq":            {},
	"occurred_at":    {},
	"actor_type":     {},
	"actor_id":       {},
	"action":         {},
	"target_type":    {},
	"target_id":      {},
	"reason":         {},
	"summary_before": {},
	"summary_after":  {},
}

// memberAuditSummaryAllowedKeys matches memberSafeKeys in internal/service/audit_read.go.
var memberAuditSummaryAllowedKeys = map[string]struct{}{
	"status":             {},
	"amount":             {},
	"outcome":            {},
	"transaction_status": {},
	"original_status":    {},
	"reversed_total":     {},
	"effective_limit":    {},
}

var externalVerifierExtraForbiddenKeys = map[string]struct{}{
	"raw_network_id":  {},
	"slug":            {},
	"member_id":       {},
	"account_id":      {},
	"counterparty_id": {},
	"note":            {},
	"reason":          {},
	"summary_before":  {},
	"summary_after":   {},
	"subject_ids":     {},
}

var externalVerifierAllowedKeys = map[string]struct{}{
	// DisclosureBundle envelope & proof fields.
	"schema_version":        {},
	"protocol_version":      {},
	"network_commitment_id": {},
	"purpose":               {},
	"audience":              {},
	"issued_at_ms":          {},
	"expires_at_ms":         {},
	"nonce":                 {},
	"public_context":        {},
	"fields_root":           {},
	"disclosed_fields":      {},
	"issuer_id":             {},
	"signature_hex":         {},
	"ledger_seq":            {},
	"audit_seq":             {},
	"audit_hash":            {},
	"state_root":            {},
	"conservation_verified": {},
	"name":                  {},
	"value":                 {},
	"salt_hex":              {},
	"commitment":            {},
	"proof":                 {},
	"leaf_index":            {},
	"total_leaves":          {},
	"audit_path":            {},

	// Selective ledger & conservation bundle fields.
	"accounts_root":           {},
	"entries_root":            {},
	"audit_root":              {},
	"account_count":           {},
	"entry_count":             {},
	"net_balance_sum":         {},
	"net_entry_sum":           {},
	"committed_entries_root":  {},
	"committed_accounts_root": {},
	"entry_inclusion_proof":   {},
	"account_inclusion_proof": {},
	"tree_size":               {},
	"leaf_hash":               {},
	"blinded_scope_id":        {},
	"backup_seq":              {},
	"created_at_ms":           {},
	"attestations":            {},
	"witness_id":              {},

	// Union of allowlisted purpose fields.
	"pseudonym":              {},
	"balance":                {},
	"effective_limit":        {},
	"as_of_ms":               {},
	"trade_ref":              {},
	"counterparty_pseudonym": {},
	"amount":                 {},
	"unit_code":              {},
	"status":                 {},
	"completed_at_ms":        {},
	"prev_hash":              {},
	"action":                 {},
	"target_type":            {},
	"occurred_at_ms":         {},
	"subject_pseudonym":      {},
	"net_sum_zero":           {},
	"limits_verified":        {},
	"audit_chain_verified":   {},

	// Allowed ONLY when blinded/committed (64-char lowercase hex); raw values rejected.
	"network_id": {},
}

// ValidateBoundaryCrossing enforces fail-closed compartment policies across
// nested maps and slices for the given TrustBoundary.
func ValidateBoundaryCrossing(boundary TrustBoundary, fields map[string]any) BoundaryValidationResult {
	res := BoundaryValidationResult{
		Boundary: boundary,
		Allowed:  false,
	}
	if !boundary.Valid() {
		res.Violations = []BoundaryViolation{{
			Path:   "$",
			Code:   "invalid_boundary",
			Reason: fmt.Sprintf("unknown trust boundary %q", boundary),
		}}
		return res
	}
	if len(fields) == 0 {
		res.Violations = []BoundaryViolation{{
			Path:   "$",
			Code:   "empty_payload",
			Reason: "payload crossing trust boundary must be non-empty",
		}}
		return res
	}

	var violations []BoundaryViolation
	validateMapAtBoundary(boundary, "$", "", fields, 0, &violations)

	sort.Slice(violations, func(i, j int) bool {
		if violations[i].Path != violations[j].Path {
			return violations[i].Path < violations[j].Path
		}
		if violations[i].Code != violations[j].Code {
			return violations[i].Code < violations[j].Code
		}
		return violations[i].Key < violations[j].Key
	})

	res.Violations = violations
	res.Allowed = len(violations) == 0
	return res
}

func validateMapAtBoundary(
	boundary TrustBoundary,
	path string,
	parentKey string,
	m map[string]any,
	depth int,
	violations *[]BoundaryViolation,
) {
	if depth > maxCompartmentDepth {
		*violations = append(*violations, BoundaryViolation{
			Path:   path,
			Code:   "max_depth_exceeded",
			Reason: fmt.Sprintf("nesting depth exceeds %d", maxCompartmentDepth),
		})
		return
	}

	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)

	for _, rawKey := range keys {
		val := m[rawKey]
		normKey := strings.ToLower(strings.TrimSpace(rawKey))
		childPath := path + "." + rawKey

		// Unconditional global secret/PII check on every boundary.
		if _, isGlobalSecret := globalSecretPIIKeys[normKey]; isGlobalSecret {
			*violations = append(*violations, BoundaryViolation{
				Path:   childPath,
				Key:    rawKey,
				Code:   "forbidden_key",
				Reason: fmt.Sprintf("key %q is globally forbidden PII or secret material", normKey),
			})
			inspectNestedValue(boundary, childPath, normKey, val, depth+1, violations)
			continue
		}

		switch boundary {
		case TB2ToTB4AuditMirror:
			validateAuditMirrorField(childPath, rawKey, normKey, val, depth, violations)
		case TB2ToTB4AuditAnchor:
			validateAuditAnchorField(childPath, parentKey, rawKey, normKey, val, depth, violations)
		case TB2ToTB7BlindedWitness:
			validateBlindedWitnessField(childPath, parentKey, rawKey, normKey, val, depth, violations)
		case TB2ToMemberAuditView:
			validateMemberAuditField(childPath, parentKey, rawKey, normKey, val, depth, violations)
		case TB2ToExternalVerifier:
			validateExternalVerifierField(childPath, parentKey, rawKey, normKey, val, depth, violations)
		}
	}
}

func validateAuditMirrorField(
	childPath, rawKey, normKey string,
	val any,
	depth int,
	violations *[]BoundaryViolation,
) {
	if _, bad := auditMirrorForbiddenKeys[normKey]; bad {
		*violations = append(*violations, BoundaryViolation{
			Path:   childPath,
			Key:    rawKey,
			Code:   "forbidden_key",
			Reason: fmt.Sprintf("key %q is excluded from TB4 auditMirror (CPS-013 §4.2 / SEC-018)", normKey),
		})
	} else if depth > 0 {
		*violations = append(*violations, BoundaryViolation{
			Path:   childPath,
			Key:    rawKey,
			Code:   "key_not_allowlisted",
			Reason: fmt.Sprintf("nested key %q is not permitted in flat TB4 auditMirror record", normKey),
		})
	} else if _, ok := auditMirrorAllowedKeys[normKey]; !ok {
		*violations = append(*violations, BoundaryViolation{
			Path:   childPath,
			Key:    rawKey,
			Code:   "key_not_allowlisted",
			Reason: fmt.Sprintf("key %q is not on TB4 auditMirror allowlist", normKey),
		})
	}
	inspectNestedValue(TB2ToTB4AuditMirror, childPath, normKey, val, depth+1, violations)
}

func validateAuditAnchorField(
	childPath, parentKey, rawKey, normKey string,
	val any,
	depth int,
	violations *[]BoundaryViolation,
) {
	if _, bad := auditAnchorForbiddenKeys[normKey]; bad {
		*violations = append(*violations, BoundaryViolation{
			Path:   childPath,
			Key:    rawKey,
			Code:   "forbidden_key",
			Reason: fmt.Sprintf("key %q is forbidden in TB4 auditAnchor", normKey),
		})
	} else {
		var allowed bool
		switch {
		case depth == 0:
			_, allowed = auditAnchorTopAllowedKeys[normKey]
		case depth == 1 && parentKey == "networks":
			_, allowed = auditAnchorNetworkAllowedKeys[normKey]
		case depth == 1 && parentKey == "platform":
			_, allowed = auditAnchorPlatformAllowedKeys[normKey]
		default:
			allowed = false
		}
		if !allowed {
			*violations = append(*violations, BoundaryViolation{
				Path:   childPath,
				Key:    rawKey,
				Code:   "key_not_allowlisted",
				Reason: fmt.Sprintf("key %q is not allowlisted at TB4 auditAnchor path %q", normKey, childPath),
			})
		}
	}
	inspectNestedValue(TB2ToTB4AuditAnchor, childPath, normKey, val, depth+1, violations)
}

func validateBlindedWitnessField(
	childPath, parentKey, rawKey, normKey string,
	val any,
	depth int,
	violations *[]BoundaryViolation,
) {
	if _, bad := blindedWitnessForbiddenKeys[normKey]; bad {
		*violations = append(*violations, BoundaryViolation{
			Path:   childPath,
			Key:    rawKey,
			Code:   "forbidden_key",
			Reason: fmt.Sprintf("key %q is forbidden on TB7 blinded witness boundary", normKey),
		})
	} else {
		var allowed bool
		switch {
		case depth == 0:
			_, allowed = blindedWitnessTopAllowedKeys[normKey]
		case depth == 1 && parentKey == "attestations":
			_, allowed = blindedWitnessAttestationAllowedKeys[normKey]
		default:
			allowed = false
		}
		if !allowed {
			*violations = append(*violations, BoundaryViolation{
				Path:   childPath,
				Key:    rawKey,
				Code:   "key_not_allowlisted",
				Reason: fmt.Sprintf("key %q is not allowlisted for TB7 blinded witness", normKey),
			})
		}
	}
	inspectNestedValue(TB2ToTB7BlindedWitness, childPath, normKey, val, depth+1, violations)
}

func validateMemberAuditField(
	childPath, parentKey, rawKey, normKey string,
	val any,
	depth int,
	violations *[]BoundaryViolation,
) {
	if _, bad := memberAuditForbiddenKeys[normKey]; bad {
		*violations = append(*violations, BoundaryViolation{
			Path:   childPath,
			Key:    rawKey,
			Code:   "forbidden_key",
			Reason: fmt.Sprintf("key %q must be stripped from member audit view (SEC-019 / FR-082)", normKey),
		})
		inspectNestedValue(TB2ToMemberAuditView, childPath, normKey, val, depth+1, violations)
		return
	}

	inSummary := parentKey == "summary_before" || parentKey == "summary_after"
	if depth == 0 {
		if _, ok := memberAuditTopAllowedKeys[normKey]; !ok {
			*violations = append(*violations, BoundaryViolation{
				Path:   childPath,
				Key:    rawKey,
				Code:   "key_not_allowlisted",
				Reason: fmt.Sprintf("key %q is not allowlisted on member audit view", normKey),
			})
		}
		if normKey == "summary_before" || normKey == "summary_after" {
			// Also inspect JSON-encoded summary strings matching internal/service/audit_read.go.
			if s, ok := val.(string); ok && strings.TrimSpace(s) != "" {
				var parsed map[string]any
				if err := json.Unmarshal([]byte(s), &parsed); err != nil {
					*violations = append(*violations, BoundaryViolation{
						Path:   childPath,
						Key:    rawKey,
						Code:   "non_allowlisted_summary_key",
						Reason: fmt.Sprintf("%q must be empty or a JSON object containing only member-safe keys", normKey),
					})
					return
				}
				validateMapAtBoundary(TB2ToMemberAuditView, childPath, normKey, parsed, depth+1, violations)
				return
			}
		}
	} else if inSummary {
		if _, ok := memberAuditSummaryAllowedKeys[normKey]; !ok {
			*violations = append(*violations, BoundaryViolation{
				Path:   childPath,
				Key:    rawKey,
				Code:   "non_allowlisted_summary_key",
				Reason: fmt.Sprintf("summary key %q is not in memberSafeKeys allowlist", normKey),
			})
		}
	} else {
		*violations = append(*violations, BoundaryViolation{
			Path:   childPath,
			Key:    rawKey,
			Code:   "key_not_allowlisted",
			Reason: fmt.Sprintf("unexpected nested key %q in member audit view", normKey),
		})
	}

	inspectNestedValue(TB2ToMemberAuditView, childPath, normKey, val, depth+1, violations)
}

func validateExternalVerifierField(
	childPath, parentKey, rawKey, normKey string,
	val any,
	depth int,
	violations *[]BoundaryViolation,
) {
	if IsForbiddenField(normKey) {
		*violations = append(*violations, BoundaryViolation{
			Path:   childPath,
			Key:    rawKey,
			Code:   "forbidden_key",
			Reason: fmt.Sprintf("key %q is on the unconditional global forbidden denylist", normKey),
		})
		inspectNestedValue(TB2ToExternalVerifier, childPath, normKey, val, depth+1, violations)
		return
	}
	if _, bad := externalVerifierExtraForbiddenKeys[normKey]; bad {
		*violations = append(*violations, BoundaryViolation{
			Path:   childPath,
			Key:    rawKey,
			Code:   "forbidden_key",
			Reason: fmt.Sprintf("key %q is forbidden on external verifier boundary", normKey),
		})
		inspectNestedValue(TB2ToExternalVerifier, childPath, normKey, val, depth+1, violations)
		return
	}
	if normKey == "network_id" {
		s, ok := val.(string)
		if !ok || !statecommit.IsLowerHex64(s) {
			*violations = append(*violations, BoundaryViolation{
				Path:   childPath,
				Key:    rawKey,
				Code:   "raw_network_id",
				Reason: "raw network_id is forbidden on external verifier boundary unless blinded/committed as 64 lowercase hex",
			})
		}
		return
	}
	if _, ok := externalVerifierAllowedKeys[normKey]; !ok {
		*violations = append(*violations, BoundaryViolation{
			Path:   childPath,
			Key:    rawKey,
			Code:   "key_not_allowlisted",
			Reason: fmt.Sprintf("key %q is not allowlisted for external verifier boundary", normKey),
		})
	}
	// If inspecting a disclosed_fields entry, verify its declared "name" is neither
	// globally forbidden nor a raw network_id.
	if parentKey == "disclosed_fields" && normKey == "name" {
		if fieldName, ok := val.(string); ok {
			normName := strings.ToLower(strings.TrimSpace(fieldName))
			if IsForbiddenField(normName) || normName == "network_id" {
				*violations = append(*violations, BoundaryViolation{
					Path:   childPath,
					Key:    fieldName,
					Code:   "forbidden_key",
					Reason: fmt.Sprintf("disclosed field name %q is forbidden on external verifier boundary", fieldName),
				})
			}
		}
	}
	inspectNestedValue(TB2ToExternalVerifier, childPath, normKey, val, depth+1, violations)
}

func inspectNestedValue(
	boundary TrustBoundary,
	path string,
	parentKey string,
	val any,
	nextDepth int,
	violations *[]BoundaryViolation,
) {
	if val == nil {
		return
	}
	switch typed := val.(type) {
	case map[string]any:
		validateMapAtBoundary(boundary, path, parentKey, typed, nextDepth, violations)
		return
	case []any:
		if nextDepth > maxCompartmentDepth {
			*violations = append(*violations, BoundaryViolation{
				Path:   path,
				Code:   "max_depth_exceeded",
				Reason: fmt.Sprintf("nesting depth exceeds %d", maxCompartmentDepth),
			})
			return
		}
		for i, elem := range typed {
			elemPath := fmt.Sprintf("%s[%d]", path, i)
			inspectNestedValue(boundary, elemPath, parentKey, elem, nextDepth, violations)
		}
		return
	case []map[string]any:
		if nextDepth > maxCompartmentDepth {
			*violations = append(*violations, BoundaryViolation{
				Path:   path,
				Code:   "max_depth_exceeded",
				Reason: fmt.Sprintf("nesting depth exceeds %d", maxCompartmentDepth),
			})
			return
		}
		for i, elem := range typed {
			elemPath := fmt.Sprintf("%s[%d]", path, i)
			validateMapAtBoundary(boundary, elemPath, parentKey, elem, nextDepth, violations)
		}
		return
	case string, bool, int, int8, int16, int32, int64, uint, uint8, uint16, uint32, uint64, float32, float64:
		return
	}

	// Reflection fallback prevents smuggling forbidden keys inside typed maps/slices.
	rv := reflect.ValueOf(val)
	for rv.Kind() == reflect.Pointer || rv.Kind() == reflect.Interface {
		if rv.IsNil() {
			return
		}
		rv = rv.Elem()
	}
	switch rv.Kind() {
	case reflect.Map:
		if rv.Type().Key().Kind() == reflect.String {
			converted := make(map[string]any, rv.Len())
			iter := rv.MapRange()
			for iter.Next() {
				converted[iter.Key().String()] = iter.Value().Interface()
			}
			validateMapAtBoundary(boundary, path, parentKey, converted, nextDepth, violations)
		}
	case reflect.Slice, reflect.Array:
		if rv.Type().Elem().Kind() == reflect.Uint8 {
			return
		}
		if nextDepth > maxCompartmentDepth {
			*violations = append(*violations, BoundaryViolation{
				Path:   path,
				Code:   "max_depth_exceeded",
				Reason: fmt.Sprintf("nesting depth exceeds %d", maxCompartmentDepth),
			})
			return
		}
		for i := 0; i < rv.Len(); i++ {
			elemPath := fmt.Sprintf("%s[%d]", path, i)
			inspectNestedValue(boundary, elemPath, parentKey, rv.Index(i).Interface(), nextDepth, violations)
		}
	}
}

// RiskSeverity classifies a pre-release correlation risk finding.
type RiskSeverity string

const (
	SeverityWarning  RiskSeverity = "warning"
	SeverityHigh     RiskSeverity = "high"
	SeverityCritical RiskSeverity = "critical"
)

// CorrelationRiskCode identifies the category of privacy correlation hazard
// detected by AnalyzeCorrelationRisk.
type CorrelationRiskCode string

const (
	RiskSaltReuse              CorrelationRiskCode = "risk_salt_reuse"
	RiskNonceReuse             CorrelationRiskCode = "risk_nonce_reuse"
	RiskCrossAudiencePseudonym CorrelationRiskCode = "risk_cross_audience_pseudonym"
	RiskTimestampCorrelation   CorrelationRiskCode = "risk_timestamp_correlation"
	RiskRawUUIDLeak            CorrelationRiskCode = "risk_raw_uuid_leak"
)

// CorrelationFinding records one privacy correlation hazard detected across a
// batch of DisclosureBundles.
type CorrelationFinding struct {
	Code          CorrelationRiskCode `json:"code"`
	Severity      RiskSeverity        `json:"severity"`
	BundleIndices []int               `json:"bundle_indices"`
	FieldName     string              `json:"field_name,omitempty"`
	Audiences     []string            `json:"audiences,omitempty"`
	Message       string              `json:"message"`
}

// CorrelationReport summarizes the pre-release privacy correlation audit across
// a batch of DisclosureBundles.
type CorrelationReport struct {
	BundlesAnalyzed int                  `json:"bundles_analyzed"`
	HasCritical     bool                 `json:"has_critical"`
	HasHigh         bool                 `json:"has_high"`
	Pass            bool                 `json:"pass"`
	Findings        []CorrelationFinding `json:"findings"`
}

// uuidv7Pattern matches canonical RFC 9562 UUIDv7 strings (version nibble 7,
// variant nibble 8/9/a/b) anywhere inside a disclosed field value.
var uuidv7Pattern = regexp.MustCompile(`(?i)\b[0-9a-f]{8}-[0-9a-f]{4}-7[0-9a-f]{3}-[89ab][0-9a-f]{3}-[0-9a-f]{12}\b`)

var blindedExpectedFields = map[string]struct{}{
	"pseudonym":              {},
	"counterparty_pseudonym": {},
	"subject_pseudonym":      {},
	"network_commitment_id":  {},
}

var pseudonymFieldNames = map[string]struct{}{
	"pseudonym":              {},
	"counterparty_pseudonym": {},
	"subject_pseudonym":      {},
}

// AnalyzeCorrelationRisk scans a batch of DisclosureBundles prior to release
// and flags five privacy/correlation hazards:
//  1. risk_salt_reuse (critical): reused field commitment salt_hex across any two fields or bundles.
//  2. risk_nonce_reuse (high): reused replay nonce across two bundles.
//  3. risk_cross_audience_pseudonym (critical): identical pseudonym disclosed to distinct audiences.
//  4. risk_timestamp_correlation (warning): identical exact millisecond issued_at_ms across distinct audiences.
//  5. risk_raw_uuid_leak (high on blinded fields, warning on other fields): raw UUIDv7 leaked in disclosed value.
func AnalyzeCorrelationRisk(bundles []DisclosureBundle) CorrelationReport {
	type saltHit struct {
		bundleIdx int
		fieldName string
		audience  string
	}
	type pseudoHit struct {
		bundleIdx int
		fieldName string
		audience  string
	}

	saltHits := make(map[string][]saltHit)
	nonceBundles := make(map[string][]int)
	nonceAudiences := make(map[string]map[string]struct{})
	pseudoHits := make(map[string][]pseudoHit)
	tsBundles := make(map[int64][]int)
	tsAudiences := make(map[int64]map[string]struct{})

	findings := make([]CorrelationFinding, 0)

	for i, b := range bundles {
		if b.Nonce != "" {
			nonceBundles[b.Nonce] = append(nonceBundles[b.Nonce], i)
			if nonceAudiences[b.Nonce] == nil {
				nonceAudiences[b.Nonce] = make(map[string]struct{})
			}
			if b.Audience != "" {
				nonceAudiences[b.Nonce][b.Audience] = struct{}{}
			}
		}

		if b.IssuedAtMs > 0 {
			tsBundles[b.IssuedAtMs] = append(tsBundles[b.IssuedAtMs], i)
			if tsAudiences[b.IssuedAtMs] == nil {
				tsAudiences[b.IssuedAtMs] = make(map[string]struct{})
			}
			if b.Audience != "" {
				tsAudiences[b.IssuedAtMs][b.Audience] = struct{}{}
			}
		}

		for _, f := range b.DisclosedFields {
			normSalt := strings.ToLower(strings.TrimSpace(f.SaltHex))
			if normSalt != "" {
				saltHits[normSalt] = append(saltHits[normSalt], saltHit{
					bundleIdx: i,
					fieldName: f.Name,
					audience:  b.Audience,
				})
			}

			normName := strings.ToLower(strings.TrimSpace(f.Name))
			if _, isPseudo := pseudonymFieldNames[normName]; isPseudo && f.Value != "" {
				pseudoHits[f.Value] = append(pseudoHits[f.Value], pseudoHit{
					bundleIdx: i,
					fieldName: f.Name,
					audience:  b.Audience,
				})
			}

			// 5. Raw UUIDv7 pattern leaked in disclosed field value.
			if uuidv7Pattern.MatchString(f.Value) {
				sev := SeverityWarning
				msg := fmt.Sprintf("disclosed field %q contains a raw UUIDv7 pattern; consider omitting or blinding", f.Name)
				if _, expectedBlinded := blindedExpectedFields[normName]; expectedBlinded {
					sev = SeverityHigh
					msg = fmt.Sprintf("blinded/pseudonym field %q leaked a raw UUIDv7 identifier", f.Name)
				}
				var auds []string
				if b.Audience != "" {
					auds = []string{b.Audience}
				}
				findings = append(findings, CorrelationFinding{
					Code:          RiskRawUUIDLeak,
					Severity:      sev,
					BundleIndices: []int{i},
					FieldName:     f.Name,
					Audiences:     auds,
					Message:       msg,
				})
			}
		}
	}

	// 1. Reused field commitment salt_hex.
	for _, hits := range saltHits {
		if len(hits) < 2 {
			continue
		}
		idxSet := make(map[int]struct{}, len(hits))
		audSet := make(map[string]struct{}, len(hits))
		fieldSet := make(map[string]struct{}, len(hits))
		for _, h := range hits {
			idxSet[h.bundleIdx] = struct{}{}
			if h.audience != "" {
				audSet[h.audience] = struct{}{}
			}
			fieldSet[h.fieldName] = struct{}{}
		}
		fieldNames := sortedStringSet(fieldSet)
		findings = append(findings, CorrelationFinding{
			Code:          RiskSaltReuse,
			Severity:      SeverityCritical,
			BundleIndices: sortedIntSet(idxSet),
			FieldName:     strings.Join(fieldNames, ","),
			Audiences:     sortedStringSet(audSet),
			Message:       fmt.Sprintf("field commitment salt_hex reused across %d disclosed field occurrences (%s), breaking commitment hiding", len(hits), strings.Join(fieldNames, ", ")),
		})
	}

	// 2. Reused nonce across two or more bundles.
	for _, idxs := range nonceBundles {
		if len(idxs) < 2 {
			continue
		}
		auds := sortedStringSet(nonceAudiences[bundles[idxs[0]].Nonce])
		findings = append(findings, CorrelationFinding{
			Code:          RiskNonceReuse,
			Severity:      SeverityHigh,
			BundleIndices: sortedUniqueInts(idxs),
			Audiences:     auds,
			Message:       fmt.Sprintf("bundle replay nonce reused across %d bundles, enabling replay and cross-bundle linkability", len(idxs)),
		})
	}

	// 3. Identical pseudonym disclosed to two or more distinct audiences.
	for _, hits := range pseudoHits {
		audSet := make(map[string]struct{}, len(hits))
		idxSet := make(map[int]struct{}, len(hits))
		fieldSet := make(map[string]struct{}, len(hits))
		for _, h := range hits {
			if h.audience != "" {
				audSet[h.audience] = struct{}{}
			}
			idxSet[h.bundleIdx] = struct{}{}
			fieldSet[h.fieldName] = struct{}{}
		}
		if len(audSet) < 2 {
			continue
		}
		auds := sortedStringSet(audSet)
		fieldNames := sortedStringSet(fieldSet)
		findings = append(findings, CorrelationFinding{
			Code:          RiskCrossAudiencePseudonym,
			Severity:      SeverityCritical,
			BundleIndices: sortedIntSet(idxSet),
			FieldName:     strings.Join(fieldNames, ","),
			Audiences:     auds,
			Message:       fmt.Sprintf("identical pseudonym disclosed to %d distinct audiences (%s), defeating pairwise unlinkability", len(auds), strings.Join(auds, ", ")),
		})
	}

	// 4. Identical exact millisecond issued_at_ms across distinct audiences.
	for ts, idxs := range tsBundles {
		audSet := tsAudiences[ts]
		if len(audSet) < 2 {
			continue
		}
		auds := sortedStringSet(audSet)
		findings = append(findings, CorrelationFinding{
			Code:          RiskTimestampCorrelation,
			Severity:      SeverityWarning,
			BundleIndices: sortedUniqueInts(idxs),
			Audiences:     auds,
			Message:       fmt.Sprintf("identical millisecond issued_at_ms (%d) shared across %d distinct audiences; apply coarse time bucketing", ts, len(auds)),
		})
	}

	sort.Slice(findings, func(i, j int) bool {
		if findings[i].Code != findings[j].Code {
			return findings[i].Code < findings[j].Code
		}
		if findings[i].FieldName != findings[j].FieldName {
			return findings[i].FieldName < findings[j].FieldName
		}
		if len(findings[i].BundleIndices) > 0 && len(findings[j].BundleIndices) > 0 {
			if findings[i].BundleIndices[0] != findings[j].BundleIndices[0] {
				return findings[i].BundleIndices[0] < findings[j].BundleIndices[0]
			}
		}
		return findings[i].Message < findings[j].Message
	})

	var hasCritical, hasHigh bool
	for _, f := range findings {
		switch f.Severity {
		case SeverityCritical:
			hasCritical = true
		case SeverityHigh:
			hasHigh = true
		}
	}

	return CorrelationReport{
		BundlesAnalyzed: len(bundles),
		HasCritical:     hasCritical,
		HasHigh:         hasHigh,
		Pass:            !hasCritical && !hasHigh,
		Findings:        findings,
	}
}

func sortedStringSet(m map[string]struct{}) []string {
	if len(m) == 0 {
		return nil
	}
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

func sortedIntSet(m map[int]struct{}) []int {
	if len(m) == 0 {
		return nil
	}
	out := make([]int, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	sort.Ints(out)
	return out
}

func sortedUniqueInts(in []int) []int {
	m := make(map[int]struct{}, len(in))
	for _, v := range in {
		m[v] = struct{}{}
	}
	return sortedIntSet(m)
}
