package integrity

import (
	"crypto/subtle"
	"fmt"
	"math/big"
	"strings"

	"github.com/djshellshoxxx/circula/internal/domain"
	"github.com/djshellshoxxx/circula/internal/repository"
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

// StructuredReport extends Report with machine-readable findings without
// altering the source-blob-pinned CheckLedger / CheckAudit implementations.
type StructuredReport struct {
	Report
	StructuredFindings []Finding
}

func (r *StructuredReport) addFinding(class FailureClass, severity Severity, entityType, entityID, invariant, detail string) {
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

// CheckLedgerStructured evaluates ledger and audit invariants (including A3-03
// ±MaxBalance bounds) and returns both legacy string Findings and typed
// StructuredFindings. It performs no writes.
func CheckLedgerStructured(tx LedgerReader, netID string, options Options) (*StructuredReport, error) {
	rep := &StructuredReport{}
	mm, err := tx.BalanceMismatches(netID)
	if err != nil {
		return nil, err
	}
	for _, m := range mm {
		rep.addFinding(
			FailureLedgerBalanceMismatch,
			SeverityCritical,
			"account",
			m.AccountID,
			"LED-3",
			fmt.Sprintf("account %s cached balance %d != sum of entries %d", m.AccountID, m.Cached, m.Summed),
		)
	}
	probs, err := tx.TxProblems(netID)
	if err != nil {
		return nil, err
	}
	for _, p := range probs {
		entityType, entityID := parseProblemEntity(p, "transaction")
		rep.addFinding(FailureLedgerDoubleEntryViolation, SeverityCritical, entityType, entityID, "LED-1", p)
	}
	bal, ent, err := tx.Totals(netID)
	if err != nil {
		return nil, err
	}
	if bal != 0 || ent != 0 {
		rep.addFinding(
			FailureLedgerNonzeroTotals,
			SeverityCritical,
			"network",
			netID,
			"LED-1",
			fmt.Sprintf("network totals not zero: balances %d, entries %d", bal, ent),
		)
	}
	rev, err := tx.ReversalMismatches(netID)
	if err != nil {
		return nil, err
	}
	for _, r := range rev {
		entityType, entityID := parseProblemEntity(r, "transaction")
		rep.addFinding(FailureLedgerReversalMismatch, SeverityCritical, entityType, entityID, "DOM-020", r)
	}
	if !options.LegacyCreditLimitsWithoutWitness {
		if err := checkHistoricalLimitsStructured(tx, netID, rep); err != nil {
			return nil, err
		}
	}
	if err := checkAuditStructured(tx, netID, rep, options); err != nil {
		return nil, err
	}
	if rep.LedgerSeq, err = tx.LedgerSeq(netID); err != nil {
		return nil, err
	}
	return rep, nil
}

// CheckAuditStructured verifies one network or platform audit scope without
// writing it and emits both legacy string Findings and typed StructuredFindings.
func CheckAuditStructured(tx AuditReader, netID string, options Options) (*StructuredReport, error) {
	rep := &StructuredReport{}
	if err := checkAuditStructured(tx, netID, rep, options); err != nil {
		return nil, err
	}
	return rep, nil
}

func checkHistoricalLimitsStructured(tx repository.VerifyRepo, netID string, rep *StructuredReport) error {
	coverage := &repository.HistoricalLimitCoverage{Status: "complete"}
	var accountID string
	var balance, amount, next, minimum, maxBalance, minBalance big.Int
	maxBalance.SetInt64(domain.MaxBalance)
	minBalance.SetInt64(-domain.MaxBalance)
	err := tx.CreditLimitHistory(netID, func(r repository.CreditLimitHistoryRow) error {
		entry := r.Entry
		if entry.AccountID != accountID {
			accountID = entry.AccountID
			balance.SetInt64(0)
		}
		next.Add(&balance, amount.SetInt64(entry.Amount))
		defer balance.Set(&next)
		add := func(class FailureClass, entityType, entityID, invariant, message string) {
			rep.addFinding(class, SeverityCritical, entityType, entityID, invariant,
				fmt.Sprintf("entry %s historical credit check: %s", entry.ID, message))
		}
		if next.Cmp(&maxBalance) > 0 || next.Cmp(&minBalance) < 0 {
			add(FailureLedgerBalanceBoundExceeded, "account", accountID, "A3-03",
				fmt.Sprintf("balance %s for account %s exceeds allowed bound +-%d", next.String(), accountID, domain.MaxBalance))
		}
		if entry.Amount >= 0 {
			if r.Problem != "" {
				add(FailureLedgerCreditWitnessInvalid, "entry", entry.ID, "LED-5", r.Problem)
			}
			if r.Check != nil || r.LegacyUnverified {
				add(FailureLedgerCreditWitnessInvalid, "entry", entry.ID, "LED-5", "credit evidence is attached to a non-debit entry")
			}
			return nil // incoming credits improve the position without a limit test
		}
		if r.Problem != "" {
			coverage.UnverifiableDebits++
			add(FailureLedgerCreditWitnessInvalid, "entry", entry.ID, "LED-5", r.Problem)
			return nil
		}
		if r.LegacyUnverified {
			coverage.LegacyUnverifiedDebits++
			return nil
		}
		w := r.Check
		if w == nil || r.Policy == nil {
			coverage.UnverifiableDebits++
			if w == nil {
				add(FailureLedgerCreditWitnessInvalid, "entry", entry.ID, "LED-5", "forward debit has no immutable witness")
			} else {
				add(FailureLedgerCreditWitnessInvalid, "entry", entry.ID, "LED-5", "witness policy version is missing")
			}
			return nil
		}
		if w.EntryID != entry.ID || w.NetworkID != netID || w.CheckedAt.UnixMilli() != entry.PostedAt.UnixMilli() || w.IsSystem != r.AccountIsSystem {
			coverage.UnverifiableDebits++
			add(FailureLedgerCreditWitnessInvalid, "entry", entry.ID, "LED-5", "witness does not match its entry, posting time or account")
			return nil
		}
		payer := domain.Account{LimitOverride: w.LimitOverride, LimitOverrideExpires: w.LimitOverrideUntil}
		limit := payer.EffectiveLimit(r.Policy.DefaultCreditLimit, w.CheckedAt)
		if limit < 0 || limit != w.EffectiveLimit {
			coverage.UnverifiableDebits++
			add(FailureLedgerCreditWitnessInvalid, "entry", entry.ID, "LED-5", "recorded effective limit does not match the immutable policy and override inputs")
			return nil
		}
		if !balance.IsInt64() || balance.Int64() != w.BalanceBefore {
			add(FailureLedgerCreditWitnessInvalid, "entry", entry.ID, "LED-5",
				fmt.Sprintf("recorded prior balance %d does not match entry history %s", w.BalanceBefore, balance.String()))
		}
		if w.IsSystem {
			coverage.SystemDebits++
			return nil
		}
		coverage.CheckedDebits++
		minimum.SetInt64(-limit)
		if next.Cmp(&minimum) < 0 {
			add(FailureLedgerCreditLimitViolation, "entry", entry.ID, "LED-5",
				fmt.Sprintf("debit leaves account %s at %s below its then-effective limit %d", accountID, next.String(), limit))
		}
		return nil
	})
	if err != nil {
		return err
	}
	if coverage.LegacyUnverifiedDebits != 0 || coverage.UnverifiableDebits != 0 {
		coverage.Status = "partial"
	}
	rep.HistoricalLimits = coverage
	return nil
}

func checkAuditStructured(tx AuditReader, netID string, rep *StructuredReport, options Options) error {
	var after int64
	prev := ""
	for {
		evs, err := tx.ListAudit(netID, repository.AuditFilter{AfterSeq: after, Limit: 500})
		if err != nil {
			return err
		}
		if len(evs) == 0 {
			break
		}
		for _, e := range evs {
			rep.AuditEvents++
			entityID := auditEventEntityID(netID, e.ID, e.Seq)
			switch {
			case e.Seq != after+1:
				rep.addFinding(
					FailureAuditSequenceGap,
					SeverityCritical,
					"audit_event",
					entityID,
					"DAT-030",
					fmt.Sprintf("audit sequence gap before %d", e.Seq),
				)
			case !ctEqualHash(e.PrevHash, prev):
				rep.addFinding(
					FailureAuditChainBroken,
					SeverityCritical,
					"audit_event",
					entityID,
					"DAT-030",
					fmt.Sprintf("audit event %d breaks the hash chain", e.Seq),
				)
			case !ctEqualHash(AuditHash(e), e.Hash):
				rep.addFinding(
					FailureAuditHashMismatch,
					SeverityCritical,
					"audit_event",
					entityID,
					"DAT-030",
					fmt.Sprintf("audit event %d content does not match its hash", e.Seq),
				)
			}
			after, prev = e.Seq, e.Hash
		}
	}
	// The chain must end exactly at the head recorded in the same unit as the
	// last append; this catches deletion of the newest events (SA-09).
	if options.LegacyAuditWithoutHead {
		return nil
	}
	hs, hh, found, err := tx.AuditHead(netID)
	if err != nil {
		return err
	}
	scopeID := auditScopeLabel(netID)
	switch {
	case !found && after > 0:
		rep.addFinding(
			FailureAuditHeadMissing,
			SeverityCritical,
			"audit_head",
			scopeID,
			"SA-09",
			fmt.Sprintf("audit head record missing (chain ends at %d)", after),
		)
	case found && hs <= 0:
		rep.addFinding(
			FailureAuditHeadInvalid,
			SeverityCritical,
			"audit_head",
			scopeID,
			"SA-09",
			fmt.Sprintf("recorded audit head has invalid sequence %d", hs),
		)
	case found && (hs != after || !ctEqualHash(hh, prev)):
		rep.addFinding(
			FailureAuditHeadMismatch,
			SeverityCritical,
			"audit_head",
			scopeID,
			"SA-09",
			fmt.Sprintf(
				"audit chain ends at event %d but the recorded head is %d: events were removed or the head was altered", after, hs),
		)
	}
	return nil
}

func ctEqualHash(a, b string) bool {
	return subtle.ConstantTimeCompare([]byte(a), []byte(b)) == 1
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
