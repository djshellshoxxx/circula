package integrity

import (
	"fmt"
	"strings"
)

// FailureClass is a machine-readable classification for a verification finding.
type FailureClass string

// Machine-readable failure classes for ledger and audit invariant checks.
const (
	FailureLedgerBalanceMismatch      FailureClass = "ledger_balance_mismatch"
	FailureLedgerDoubleEntryViolation FailureClass = "ledger_double_entry_violation"
	FailureLedgerNonzeroTotals        FailureClass = "ledger_nonzero_totals"
	FailureLedgerReversalMismatch     FailureClass = "ledger_reversal_mismatch"
	FailureLedgerCreditLimitViolation FailureClass = "ledger_credit_limit_violation"
	FailureLedgerCreditWitnessInvalid FailureClass = "ledger_credit_witness_invalid"
	FailureLedgerBalanceBoundExceeded FailureClass = "ledger_balance_bound_exceeded"

	FailureAuditSequenceGap  FailureClass = "audit_sequence_gap"
	FailureAuditChainBroken  FailureClass = "audit_chain_broken"
	FailureAuditHashMismatch FailureClass = "audit_hash_mismatch"
	FailureAuditHeadMissing  FailureClass = "audit_head_missing"
	FailureAuditHeadInvalid  FailureClass = "audit_head_invalid"
	FailureAuditHeadMismatch FailureClass = "audit_head_mismatch"
)

// Severity classifies the operational severity of a verification finding.
type Severity string

// Finding severity levels.
const (
	SeverityCritical Severity = "critical"
	SeverityError    Severity = "error"
	SeverityWarning  Severity = "warning"
)

// Finding is a structured, machine-readable verification finding emitted
// alongside legacy Report.Findings strings.
type Finding struct {
	Class      FailureClass `json:"class"`
	Severity   Severity     `json:"severity"`
	EntityType string       `json:"entity_type"`
	EntityID   string       `json:"entity_id"`
	Invariant  string       `json:"invariant"`
	Detail     string       `json:"detail"`
}

func (r *Report) addFinding(class FailureClass, severity Severity, entityType, entityID, invariant, detail string) {
	r.Findings = append(r.Findings, detail)
	r.StructuredFindings = append(r.StructuredFindings, Finding{
		Class:      class,
		Severity:   severity,
		EntityType: entityType,
		EntityID:   entityID,
		Invariant:  invariant,
		Detail:     detail,
	})
}

func auditScopeLabel(netID string) string {
	if netID == "" {
		return "platform"
	}
	return netID
}

func auditEventEntityID(netID, eventID string, seq int64) string {
	if eventID != "" {
		return eventID
	}
	return fmt.Sprintf("%s:%d", auditScopeLabel(netID), seq)
}

func parseProblemEntity(problem, defaultType string) (entityType, entityID string) {
	fields := strings.Fields(problem)
	if len(fields) >= 2 {
		switch fields[0] {
		case "transaction":
			return "transaction", fields[1]
		case "entry":
			return "entry", fields[1]
		case "account":
			return "account", fields[1]
		}
	}
	return defaultType, ""
}
