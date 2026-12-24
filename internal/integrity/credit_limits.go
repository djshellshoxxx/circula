package integrity

import (
	"fmt"
	"math/big"

	"github.com/djshellshoxxx/circula/internal/domain"
	"github.com/djshellshoxxx/circula/internal/repository"
)

func checkHistoricalLimits(tx repository.VerifyRepo, netID string, rep *Report) error {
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
