package econapp

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"math/big"
	"strconv"
	"strings"
	"time"

	"github.com/djshellshoxxx/circula/internal/domain"
	"github.com/djshellshoxxx/circula/internal/econ"
)

const promoGrantOp = "promo_grant"

// PromoGrantInput describes a budget-backed promotional grant from a network's
// system account to an active member account.
type PromoGrantInput struct {
	NetworkIDOrSlug string
	MemberID        string
	AmountMinor     int64
	DebtOnly        bool
	Reason          string
	AuthorizedBy    string
	IdempotencyKey  string
	// Policy optionally specifies explicit campaign rules (per-member cap,
	// minimum completed trades/partners, DebtRepaymentOnly, AllowProbationary).
	// When non-nil, Policy.DebtRepaymentOnly takes precedence over DebtOnly.
	Policy *econ.PromoGrantPolicy
}

// PromoGrantResult records the committed (or idempotently replayed) funded
// promotional grant.
type PromoGrantResult struct {
	ID                string `json:"id"`
	NetworkID         string `json:"network_id"`
	TransactionID     string `json:"transaction_id"`
	MemberID          string `json:"member_id"`
	AmountMinor       int64  `json:"amount_minor"`
	BudgetBeforeMinor int64  `json:"budget_before_minor"`
	BudgetAfterMinor  int64  `json:"budget_after_minor"`
	DebtOnly          bool   `json:"debt_only"`
	Reason            string `json:"reason"`
	AuthorizedBy      string `json:"authorized_by"`
	CreatedAt         int64  `json:"created_at"`
	Replayed          bool   `json:"replayed"`
}

// PostFundedPromoGrant atomically verifies campaign budget conservation via
// econ.EvaluatePromoGrant and econ.Budget, posts a balanced double-entry
// kind='grant' transaction from the network system account, writes the
// posting_credit_checks witness, appends promo_grant_ledger, and appends a
// hash-chained audit_events/audit_heads record inside one BEGIN IMMEDIATE tx.
func PostFundedPromoGrant(ctx context.Context, db *sql.DB, in PromoGrantInput, now time.Time) (*PromoGrantResult, error) {
	if db == nil {
		return nil, fmt.Errorf("%w: nil database handle", ErrInvalidConfig)
	}
	if strings.TrimSpace(in.AuthorizedBy) == "" {
		return nil, ErrUnauthorized
	}
	if strings.TrimSpace(in.Reason) == "" {
		return nil, fmt.Errorf("%w: reason is required", ErrInvalidConfig)
	}
	if in.MemberID == "" {
		return nil, fmt.Errorf("%w: member_id is required", ErrInvalidConfig)
	}
	if in.AmountMinor <= 0 {
		return nil, fmt.Errorf("%w: amount_minor must be positive", ErrInvalidConfig)
	}
	if in.Policy != nil {
		if err := in.Policy.Validate(); err != nil {
			return nil, fmt.Errorf("%w: %v", ErrInvalidConfig, err)
		}
	}
	if now.IsZero() {
		now = time.Now().UTC()
	}
	now = now.UTC().Truncate(time.Millisecond)

	authorizedBy := strings.TrimSpace(in.AuthorizedBy)
	reason := strings.TrimSpace(in.Reason)

	conn, release, err := beginImmediate(ctx, db)
	if err != nil {
		return nil, err
	}
	defer release()

	net, err := resolveNetwork(ctx, conn, in.NetworkIDOrSlug)
	if err != nil {
		return nil, err
	}
	if net.Status != "active" {
		return nil, fmt.Errorf("%w: network %s is %s", ErrDisabled, net.Slug, net.Status)
	}
	cfg, err := loadEconPolicyConfig(ctx, conn, net.ID)
	if err != nil {
		return nil, err
	}
	if cfg.PromoBudgetMinor <= 0 {
		return nil, fmt.Errorf("%w: no promo_budget_minor configured for network %s", ErrBudgetExceeded, net.Slug)
	}

	var fp string
	if in.IdempotencyKey != "" {
		debtOnlyFlag := in.DebtOnly
		if in.Policy != nil {
			debtOnlyFlag = in.Policy.DebtRepaymentOnly
		}
		fp = requestFingerprint(
			in.MemberID,
			strconv.FormatInt(in.AmountMinor, 10),
			strconv.FormatBool(debtOnlyFlag),
			reason,
		)
		oldFP, ref, found, err := getIdem(ctx, conn, net.ID, authorizedBy, promoGrantOp, in.IdempotencyKey)
		if err != nil {
			return nil, err
		}
		if found {
			if oldFP != fp {
				return nil, ErrIdempotencyConflict
			}
			existing, err := loadPromoGrantByID(ctx, conn, net.ID, ref)
			if err != nil {
				return nil, err
			}
			existing.Replayed = true
			return existing, nil
		}
	}

	polVer, netPol, err := activeNetworkPolicy(ctx, conn, net.ID, now)
	if err != nil {
		return nil, err
	}

	sysAcc, err := loadSystemAccount(ctx, conn, net.ID)
	if err != nil {
		return nil, err
	}
	mem, memAcc, err := loadActiveMemberAndAccount(ctx, conn, net.ID, in.MemberID)
	if err != nil {
		return nil, err
	}

	spentTotal, err := sumPromoGrantsNetwork(ctx, conn, net.ID)
	if err != nil {
		return nil, err
	}
	memberSpent, err := sumPromoGrantsMember(ctx, conn, net.ID, in.MemberID)
	if err != nil {
		return nil, err
	}

	budget := econ.Budget{Limit: cfg.PromoBudgetMinor, Committed: 0, Spent: spentTotal}
	if !budget.Valid() {
		return nil, fmt.Errorf("%w: invalid budget state (limit=%d spent=%d)", ErrBudgetExceeded, cfg.PromoBudgetMinor, spentTotal)
	}
	budgetBefore := budget.Remaining()

	promoPolicy := econ.PromoGrantPolicy{
		Version:           cfg.PolicyVersion,
		CampaignID:        "network-promo",
		PerMemberCapMinor: cfg.PromoBudgetMinor,
		DebtRepaymentOnly: in.DebtOnly,
		AllowProbationary: !cfg.ProbationEnabled,
	}
	if in.Policy != nil {
		promoPolicy = *in.Policy
	}

	trades, partners, err := countSettledMemberTrades(ctx, conn, net.ID, in.MemberID, now)
	if err != nil {
		return nil, err
	}
	probationary := false
	if cfg.ProbationEnabled {
		probPol, err := cfg.ToProbationPolicy()
		if err != nil {
			return nil, err
		}
		ldec, err := econ.ComputeMemberLimit(probPol, econ.TrustLimitSchedule{Enabled: false}, econ.MemberLimitInput{
			DaysSinceJoin:    daysSince(mem.joinedAt, now),
			CompletedTrades:  int(trades),
			DistinctPartners: int(partners),
			DefaultFlagged:   mem.defaultFlag,
			Suspended:        mem.status != "active",
		})
		if err != nil {
			return nil, err
		}
		probationary = ldec.Probationary
	}

	dec, err := econ.EvaluatePromoGrant(promoPolicy, econ.PromoGrantRequest{
		MemberID:                  in.MemberID,
		RequestedMinor:            in.AmountMinor,
		MemberAlreadyGrantedMinor: memberSpent,
		MemberBalanceMinor:        memAcc.Balance,
		CompletedTrades:           trades,
		DistinctPartners:          partners,
		Probationary:              probationary,
	}, &budget)
	if err != nil {
		return nil, err
	}
	if !dec.Allowed {
		switch dec.Reason {
		case econ.PromoDeniedBudgetExhausted:
			return nil, fmt.Errorf("%w: %s", ErrBudgetExceeded, dec.Reason)
		case econ.PromoDeniedNoEligibleDebt:
			return nil, fmt.Errorf("%w: %s", ErrDebtOnlyViolation, dec.Reason)
		default:
			return nil, fmt.Errorf("%w: promo grant denied (%s)", ErrInvalidConfig, dec.Reason)
		}
	}
	if dec.GrantedMinor != in.AmountMinor {
		_ = econ.RollbackPromoGrant(&budget, dec.GrantedMinor)
		switch dec.BindingCap {
		case econ.CapBudget:
			return nil, fmt.Errorf("%w: requested %d exceeds remaining budget %d", ErrBudgetExceeded, in.AmountMinor, budgetBefore)
		case econ.CapDebt:
			return nil, fmt.Errorf("%w: requested %d exceeds eligible debt %d", ErrDebtOnlyViolation, in.AmountMinor, dec.GrantedMinor)
		default:
			return nil, fmt.Errorf("%w: requested %d exceeds %s cap (max %d)", ErrBudgetExceeded, in.AmountMinor, dec.BindingCap, dec.GrantedMinor)
		}
	}
	if err := econ.CommitPromoGrant(&budget, dec.GrantedMinor); err != nil {
		_ = econ.RollbackPromoGrant(&budget, dec.GrantedMinor)
		return nil, fmt.Errorf("%w: %v", ErrBudgetExceeded, err)
	}
	budgetAfter := budget.Remaining()

	// Hard balance bounds (A3-03).
	if _, ok := domain.AddBounded(sysAcc.Balance, -in.AmountMinor); !ok {
		return nil, fmt.Errorf("%w: grant overflows system account balance", ErrInvalidConfig)
	}
	if _, ok := domain.AddBounded(memAcc.Balance, in.AmountMinor); !ok {
		return nil, fmt.Errorf("%w: grant overflows member account balance", ErrInvalidConfig)
	}

	grantID := newID()
	txID := newID()
	seq, err := nextLedgerSeq(ctx, conn, net.ID)
	if err != nil {
		return nil, err
	}
	if _, err := conn.ExecContext(ctx, `INSERT INTO transactions(
		id, network_id, kind, status, payer_account_id, payee_account_id, amount,
		note, reason, created_by, reversed_total, proposed_at
	) VALUES (?,?, 'grant', 'proposed', ?,?,?,?,?, NULL, 0, ?)`,
		txID, net.ID, sysAcc.ID, memAcc.ID, in.AmountMinor,
		"", reason, ms(now),
	); err != nil {
		return nil, err
	}
	if _, err := conn.ExecContext(ctx, `INSERT INTO transaction_status_events(
		id, network_id, tx_id, from_status, to_status, actor_id, request_id, occurred_at
	) VALUES (?,?,?, '', 'proposed', ?, '', ?)`,
		newID(), net.ID, txID, authorizedBy, ms(now),
	); err != nil {
		return nil, err
	}

	sysEffLimit := sysAcc.effectiveLimit(netPol.DefaultCreditLimit, now)
	for _, e := range []struct {
		accID string
		amt   int64
	}{
		{accID: sysAcc.ID, amt: -in.AmountMinor},
		{accID: memAcc.ID, amt: in.AmountMinor},
	} {
		eid := newID()
		if _, err := conn.ExecContext(ctx, `INSERT INTO entries(
			id, network_id, tx_id, account_id, amount, ledger_seq, posted_at
		) VALUES (?,?,?,?,?,?,?)`,
			eid, net.ID, txID, e.accID, e.amt, seq, ms(now),
		); err != nil {
			return nil, err
		}
		if e.amt < 0 {
			if _, err := conn.ExecContext(ctx, `INSERT INTO posting_credit_checks(
				entry_id, network_id, legacy_unverified, checked_at, policy_version,
				balance_before, is_system, limit_override, limit_override_until, effective_limit
			) VALUES (?,?, 0, ?,?,?, 1, NULL, NULL, ?)`,
				eid, net.ID, ms(now), polVer, sysAcc.Balance, sysEffLimit,
			); err != nil {
				return nil, err
			}
		}
		if _, err := conn.ExecContext(ctx, `UPDATE accounts SET balance = balance + ? WHERE network_id = ? AND id = ?`,
			e.amt, net.ID, e.accID,
		); err != nil {
			return nil, err
		}
	}

	if _, err := conn.ExecContext(ctx, `UPDATE transactions SET status = 'completed', completed_at = ?, ledger_seq = ?
		WHERE network_id = ? AND id = ?`,
		ms(now), seq, net.ID, txID,
	); err != nil {
		return nil, err
	}
	if _, err := conn.ExecContext(ctx, `INSERT INTO transaction_status_events(
		id, network_id, tx_id, from_status, to_status, actor_id, request_id, occurred_at
	) VALUES (?,?,?, 'proposed', 'completed', ?, '', ?)`,
		newID(), net.ID, txID, authorizedBy, ms(now),
	); err != nil {
		return nil, err
	}

	if _, err := conn.ExecContext(ctx, `INSERT INTO promo_grant_ledger(
		id, network_id, transaction_id, member_id, amount_minor,
		budget_before_minor, budget_after_minor, debt_only, reason, authorized_by, created_at
	) VALUES (?,?,?,?,?,?,?,?,?,?,?)`,
		grantID, net.ID, txID, in.MemberID, in.AmountMinor,
		budgetBefore, budgetAfter, b2i(promoPolicy.DebtRepaymentOnly), reason, authorizedBy, ms(now),
	); err != nil {
		return nil, err
	}

	if in.IdempotencyKey != "" {
		if err := putIdem(ctx, conn, net.ID, authorizedBy, promoGrantOp, in.IdempotencyKey, fp, grantID, now); err != nil {
			return nil, err
		}
	}

	summary, err := json.Marshal(map[string]any{
		"transaction_id":      txID,
		"amount_minor":        in.AmountMinor,
		"budget_before_minor": budgetBefore,
		"budget_after_minor":  budgetAfter,
		"debt_only":           promoPolicy.DebtRepaymentOnly,
		"campaign_id":         promoPolicy.CampaignID,
	})
	if err != nil {
		return nil, err
	}
	if err := appendAudit(ctx, conn, &domain.AuditEvent{
		NetworkID:    net.ID,
		OccurredAt:   now,
		ActorType:    domain.ActorOperator,
		ActorID:      authorizedBy,
		Action:       ActPromoGrantPosted,
		TargetType:   "promo_grant",
		TargetID:     grantID,
		IdemRef:      in.IdempotencyKey,
		SummaryAfter: string(summary),
		Reason:       reason,
		SubjectIDs:   []string{in.MemberID},
	}); err != nil {
		return nil, err
	}

	if err := commitImmediate(ctx, conn); err != nil {
		return nil, err
	}

	return &PromoGrantResult{
		ID:                grantID,
		NetworkID:         net.ID,
		TransactionID:     txID,
		MemberID:          in.MemberID,
		AmountMinor:       in.AmountMinor,
		BudgetBeforeMinor: budgetBefore,
		BudgetAfterMinor:  budgetAfter,
		DebtOnly:          promoPolicy.DebtRepaymentOnly,
		Reason:            reason,
		AuthorizedBy:      authorizedBy,
		CreatedAt:         ms(now),
		Replayed:          false,
	}, nil
}

func loadSystemAccount(ctx context.Context, q sqlQuerier, netID string) (accountRow, error) {
	var a accountRow
	var isSys int
	err := q.QueryRowContext(ctx, `SELECT id, network_id, is_system, balance
		FROM accounts WHERE network_id = ? AND is_system = 1`, netID).
		Scan(&a.ID, &a.NetworkID, &isSys, &a.Balance)
	if errors.Is(err, sql.ErrNoRows) {
		return accountRow{}, fmt.Errorf("%w: system account for network %s", ErrNotFound, netID)
	}
	if err != nil {
		return accountRow{}, err
	}
	a.IsSystem = isSys == 1
	return a, nil
}

func sumPromoGrantsNetwork(ctx context.Context, q sqlQuerier, netID string) (int64, error) {
	return sumPromoGrantsQuery(ctx, q, `SELECT amount_minor FROM promo_grant_ledger WHERE network_id = ?`, netID)
}

func sumPromoGrantsMember(ctx context.Context, q sqlQuerier, netID, memberID string) (int64, error) {
	return sumPromoGrantsQuery(ctx, q, `SELECT amount_minor FROM promo_grant_ledger WHERE network_id = ? AND member_id = ?`, netID, memberID)
}

func sumPromoGrantsQuery(ctx context.Context, q sqlQuerier, query string, args ...any) (int64, error) {
	rows, err := q.QueryContext(ctx, query, args...)
	if err != nil {
		return 0, err
	}
	defer func() { _ = rows.Close() }()
	total := new(big.Int)
	val := new(big.Int)
	for rows.Next() {
		var amt int64
		if err := rows.Scan(&amt); err != nil {
			return 0, err
		}
		total.Add(total, val.SetInt64(amt))
	}
	if err := rows.Err(); err != nil {
		return 0, err
	}
	if !total.IsInt64() {
		return 0, econ.ErrOverflow
	}
	return total.Int64(), nil
}

func loadPromoGrantByID(ctx context.Context, q sqlQuerier, netID, id string) (*PromoGrantResult, error) {
	var r PromoGrantResult
	var debtOnly int
	err := q.QueryRowContext(ctx, `SELECT id, network_id, transaction_id, member_id, amount_minor,
		budget_before_minor, budget_after_minor, debt_only, reason, authorized_by, created_at
		FROM promo_grant_ledger WHERE network_id = ? AND id = ?`, netID, id).Scan(
		&r.ID, &r.NetworkID, &r.TransactionID, &r.MemberID, &r.AmountMinor,
		&r.BudgetBeforeMinor, &r.BudgetAfterMinor, &debtOnly, &r.Reason, &r.AuthorizedBy, &r.CreatedAt,
	)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, fmt.Errorf("%w: promo grant %s", ErrNotFound, id)
	}
	if err != nil {
		return nil, err
	}
	r.DebtOnly = debtOnly == 1
	return &r, nil
}
