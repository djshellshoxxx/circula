package econapp

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"math/big"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/djshellshoxxx/circula/internal/domain"
	"github.com/djshellshoxxx/circula/internal/econ"
)

const (
	sponsorshipOp                = "sponsorship_donation"
	defaultStructuralCycleLength = 6
)

// SponsorshipDonationInput describes a debt-only Sponsorship Credit donation
// from one active member to another active indebted member in the same network.
type SponsorshipDonationInput struct {
	NetworkIDOrSlug   string
	SponsorMemberID   string
	RecipientMemberID string
	AmountMinor       int64
	AnonymousPool     bool
	Reason            string
	IdempotencyKey    string
	// Policy optionally supplies explicit owner-approved CPS-008 scoring
	// weights. When nil, hard debt-only/capacity invariants and structural
	// cycle/reciprocal tainting still run, and points_awarded remains 0 (no
	// unapproved default weights are invented).
	Policy *econ.SponsorshipPolicy
	// ProbationPolicy optionally supplies explicit graduation/probation rules
	// when econ_policy_configs.probation_enabled is true or stricter screening
	// is requested.
	ProbationPolicy *econ.ProbationPolicy
}

// SponsorshipDonationResult records the committed (or idempotently replayed)
// debt-only sponsorship settlement.
type SponsorshipDonationResult struct {
	ID                    string `json:"id"`
	NetworkID             string `json:"network_id"`
	TransactionID         string `json:"transaction_id"`
	SponsorMemberID       string `json:"sponsor_member_id"`
	RecipientMemberID     string `json:"recipient_member_id"`
	AmountMinor           int64  `json:"amount_minor"`
	RecipientDebtBefore   int64  `json:"recipient_debt_before"`
	RecipientBalanceAfter int64  `json:"recipient_balance_after"`
	SeparationBucket      string `json:"separation_bucket"`
	AnonymousPool         bool   `json:"anonymous_pool"`
	Tainted               bool   `json:"tainted"`
	TaintReason           string `json:"taint_reason,omitempty"`
	PointsAwarded         int64  `json:"points_awarded"`
	Reason                string `json:"reason"`
	CreatedAt             int64  `json:"created_at"`
	Replayed              bool   `json:"replayed"`
}

// PostSponsorshipDonation atomically settles a debt-only Sponsorship Credit
// donation inside a single BEGIN IMMEDIATE SQLite transaction:
//   - Fails closed unless econ_policy_configs.sponsorship_enabled == 1.
//   - Enforces distinct active members in the same active network.
//   - Enforces strict debt-only invariant (recipient balance < 0 and
//     amount <= -recipient.balance so recipient_balance_after <= 0).
//   - Enforces LED-5 credit capacity accounting for unexpired outgoing
//     proposals plus optional probation limit (using the stricter bound).
//   - Screens reciprocal pairs and circular rings across settled donations,
//     forcing tainted=true and points_awarded=0 on collusion legs.
//   - Writes a balanced double-entry adjustment transaction, 2 entries,
//     posting_credit_checks witness, account balance updates,
//     networks.ledger_seq increment, transaction_status_events,
//     sponsorship_donations row, optional idempotency key, and hash-chained
//     audit_events/audit_heads rows.
func PostSponsorshipDonation(ctx context.Context, db *sql.DB, in SponsorshipDonationInput, now time.Time) (*SponsorshipDonationResult, error) {
	if db == nil {
		return nil, fmt.Errorf("%w: nil database handle", ErrInvalidConfig)
	}
	if in.SponsorMemberID == "" || in.RecipientMemberID == "" {
		return nil, fmt.Errorf("%w: sponsor and recipient member IDs are required", ErrInvalidConfig)
	}
	if in.SponsorMemberID == in.RecipientMemberID {
		return nil, fmt.Errorf("%w: self-sponsorship is forbidden", ErrDebtOnlyViolation)
	}
	if in.AmountMinor <= 0 {
		return nil, fmt.Errorf("%w: amount_minor must be positive", ErrDebtOnlyViolation)
	}
	if in.Policy != nil {
		if err := in.Policy.Validate(); err != nil {
			return nil, fmt.Errorf("%w: %v", ErrInvalidConfig, err)
		}
	}
	if in.ProbationPolicy != nil {
		if err := in.ProbationPolicy.Validate(); err != nil {
			return nil, fmt.Errorf("%w: %v", ErrInvalidConfig, err)
		}
	}
	if now.IsZero() {
		now = time.Now().UTC()
	}
	now = now.UTC().Truncate(time.Millisecond)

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
	if !cfg.SponsorshipEnabled {
		return nil, fmt.Errorf("%w: sponsorship_enabled is false for network %s", ErrDisabled, net.Slug)
	}

	var fp string
	if in.IdempotencyKey != "" {
		fp = requestFingerprint(
			in.SponsorMemberID,
			in.RecipientMemberID,
			strconv.FormatInt(in.AmountMinor, 10),
			strconv.FormatBool(in.AnonymousPool),
			strings.TrimSpace(in.Reason),
		)
		oldFP, ref, found, err := getIdem(ctx, conn, net.ID, in.SponsorMemberID, sponsorshipOp, in.IdempotencyKey)
		if err != nil {
			return nil, err
		}
		if found {
			if oldFP != fp {
				return nil, ErrIdempotencyConflict
			}
			existing, err := loadSponsorshipByID(ctx, conn, net.ID, ref)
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

	sponsorMem, sponsorAcc, err := loadActiveMemberAndAccount(ctx, conn, net.ID, in.SponsorMemberID)
	if err != nil {
		return nil, err
	}
	recipientMem, recipientAcc, err := loadActiveMemberAndAccount(ctx, conn, net.ID, in.RecipientMemberID)
	if err != nil {
		return nil, err
	}

	// STRICT DEBT-ONLY INVARIANT: recipient must be in debt and donation may
	// never push balance above zero.
	if recipientAcc.Balance >= 0 {
		return nil, fmt.Errorf("%w: recipient has no debt (balance %d)", ErrDebtOnlyViolation, recipientAcc.Balance)
	}
	debtBefore, ok := domain.AddChecked(0, -recipientAcc.Balance)
	if !ok || debtBefore <= 0 {
		return nil, fmt.Errorf("%w: recipient debt overflow", ErrDebtOnlyViolation)
	}
	if in.AmountMinor > debtBefore {
		return nil, fmt.Errorf("%w: donation %d exceeds recipient debt %d", ErrDebtOnlyViolation, in.AmountMinor, debtBefore)
	}
	recipientAfter := -(debtBefore - in.AmountMinor)

	// Hard balance bounds (A3-03) matching store triggers.
	if _, ok := domain.AddBounded(sponsorAcc.Balance, -in.AmountMinor); !ok {
		return nil, fmt.Errorf("%w: debit overflows sponsor balance", ErrInsufficientCapacity)
	}
	if _, ok := domain.AddBounded(recipientAcc.Balance, in.AmountMinor); !ok {
		return nil, fmt.Errorf("%w: credit overflows recipient balance", ErrDebtOnlyViolation)
	}

	// Compute real settled trades & partner counts for probation and CPS-008.
	sponsorTrades, sponsorPartners, err := countSettledMemberTrades(ctx, conn, net.ID, in.SponsorMemberID, now)
	if err != nil {
		return nil, err
	}
	recipientTrades, recipientPartners, err := countSettledMemberTrades(ctx, conn, net.ID, in.RecipientMemberID, now)
	if err != nil {
		return nil, err
	}
	sponsorAgeDays := daysSince(sponsorMem.joinedAt, now)
	recipientAgeDays := daysSince(recipientMem.joinedAt, now)

	// Resolve effective probation status and credit limit.
	netEffectiveLimit := sponsorAcc.effectiveLimit(netPol.DefaultCreditLimit, now)
	enforcedLimit := netEffectiveLimit
	var sponsorProb, recipientProb bool
	var probPol *econ.ProbationPolicy
	if in.ProbationPolicy != nil {
		p := *in.ProbationPolicy
		probPol = &p
	} else if cfg.ProbationEnabled {
		p, err := cfg.ToProbationPolicy()
		if err != nil {
			return nil, err
		}
		probPol = &p
	}
	if probPol != nil {
		spDec, err := econ.ComputeMemberLimit(*probPol, econ.TrustLimitSchedule{Enabled: false}, econ.MemberLimitInput{
			DaysSinceJoin:    sponsorAgeDays,
			CompletedTrades:  int(sponsorTrades),
			DistinctPartners: int(sponsorPartners),
			DefaultFlagged:   sponsorMem.defaultFlag,
			Suspended:        sponsorMem.status != "active",
		})
		if err != nil {
			return nil, err
		}
		rcDec, err := econ.ComputeMemberLimit(*probPol, econ.TrustLimitSchedule{Enabled: false}, econ.MemberLimitInput{
			DaysSinceJoin:    recipientAgeDays,
			CompletedTrades:  int(recipientTrades),
			DistinctPartners: int(recipientPartners),
			DefaultFlagged:   recipientMem.defaultFlag,
			Suspended:        recipientMem.status != "active",
		})
		if err != nil {
			return nil, err
		}
		sponsorProb = spDec.Probationary
		recipientProb = rcDec.Probationary
		if spDec.EffectiveLimitMinor < enforcedLimit {
			enforcedLimit = spDec.EffectiveLimitMinor
		}
	}

	// LED-5 CAPACITY CHECK with unexpired outgoing reservations.
	reservedOut, err := reservedOutgoingMinor(ctx, conn, net.ID, sponsorAcc.ID, now)
	if err != nil {
		return nil, err
	}
	availBig := new(big.Int).Add(big.NewInt(sponsorAcc.Balance), big.NewInt(enforcedLimit))
	availBig.Sub(availBig, big.NewInt(reservedOut))
	if availBig.Cmp(big.NewInt(in.AmountMinor)) < 0 {
		avail := int64(0)
		if availBig.Sign() > 0 && availBig.IsInt64() {
			avail = availBig.Int64()
		}
		return nil, fmt.Errorf("%w: sponsor has %d available after %d reserved (limit %d)", ErrInsufficientCapacity, avail, reservedOut, enforcedLimit)
	}
	sponsorAvail := availBig.Int64()
	if sponsorAvail < 0 {
		sponsorAvail = 0
	}

	// Real trade-graph degree of separation (computed in memory, never persisted).
	degree, err := computeSeparationFromDB(ctx, conn, net.ID, in.SponsorMemberID, in.RecipientMemberID, in.AnonymousPool)
	if err != nil {
		return nil, err
	}
	sqlBucket, err := mapDegreeToSQL(degree)
	if err != nil {
		return nil, err
	}

	// Load prior sponsorships for reciprocal/circular cycle screening and CPS-008.
	priorRows, err := loadSponsorshipRows(ctx, conn, net.ID)
	if err != nil {
		return nil, err
	}
	edges := make(map[string]map[string]bool)
	for _, r := range priorRows {
		if r.anonymousPool {
			continue
		}
		if edges[r.sponsorMemberID] == nil {
			edges[r.sponsorMemberID] = make(map[string]bool)
		}
		edges[r.sponsorMemberID][r.recipientMemberID] = true
	}

	donationID := newID()
	var tainted bool
	var taintReason string
	var pointsAwarded int64
	decisionReason := string(econ.ReasonAccepted)

	if in.Policy != nil {
		history, err := buildSponsorshipHistoryForEval(ctx, conn, net.ID, priorRows, net.CreatedAt, now)
		if err != nil {
			return nil, err
		}
		evRecipient := in.RecipientMemberID
		if degree == econ.DegreeAnonymousPool {
			evRecipient = ""
		}
		dec, err := econ.EvaluateSponsorship(*in.Policy, econ.SponsorshipEvent{
			ID:                          donationID,
			Sponsor:                     in.SponsorMemberID,
			Recipient:                   evRecipient,
			AmountMinor:                 in.AmountMinor,
			RecipientBalanceBeforeMinor: -debtBefore,
			SponsorAvailableMinor:       sponsorAvail,
			Degree:                      degree,
			SponsorProbationary:         sponsorProb,
			RecipientProbationary:       recipientProb,
			SponsorSettledTrades:        sponsorTrades,
			SponsorAccountDays:          int64(sponsorAgeDays),
			WindowDay:                   dayIndex(net.CreatedAt, now),
		}, history)
		if err != nil {
			return nil, err
		}
		if !dec.Allowed {
			return nil, fmt.Errorf("%w: sponsorship denied (%s)", ErrInvalidConfig, dec.Reason)
		}
		decisionReason = string(dec.Reason)
		switch {
		case dec.ReciprocalDetected:
			tainted, taintReason, pointsAwarded = true, string(econ.ReasonReciprocalPair), 0
		case dec.CycleDetected:
			tainted, taintReason, pointsAwarded = true, string(econ.ReasonCyclicRing), 0
		case dec.PairCapReached:
			tainted, taintReason, pointsAwarded = true, string(econ.ReasonPairCapReached), 0
		default:
			pointsAwarded = dec.WeightedCreditPoints
		}
		// Defense-in-depth: screen full directed sponsorship graph regardless of
		// historical eligibility thresholds so rings can never award points.
		if !in.AnonymousPool && !tainted {
			if edges[in.RecipientMemberID][in.SponsorMemberID] {
				tainted, taintReason, pointsAwarded = true, string(econ.ReasonReciprocalPair), 0
				decisionReason = taintReason
			} else if hasDirectedPath(edges, in.RecipientMemberID, in.SponsorMemberID, in.Policy.MaxCycleLength-1) {
				tainted, taintReason, pointsAwarded = true, string(econ.ReasonCyclicRing), 0
				decisionReason = taintReason
			}
		}
	} else if !in.AnonymousPool {
		if edges[in.RecipientMemberID][in.SponsorMemberID] {
			tainted, taintReason = true, string(econ.ReasonReciprocalPair)
			decisionReason = taintReason
		} else if hasDirectedPath(edges, in.RecipientMemberID, in.SponsorMemberID, defaultStructuralCycleLength-1) {
			tainted, taintReason = true, string(econ.ReasonCyclicRing)
			decisionReason = taintReason
		}
	}

	// Post balanced double-entry adjustment transaction so VerifyLedger and
	// integrity.CheckLedger pass with zero findings.
	txID := newID()
	txReason := "sponsorship-credit"
	if trimmed := strings.TrimSpace(in.Reason); trimmed != "" {
		txReason = "sponsorship-credit: " + trimmed
	}
	seq, err := nextLedgerSeq(ctx, conn, net.ID)
	if err != nil {
		return nil, err
	}
	if _, err := conn.ExecContext(ctx, `INSERT INTO transactions(
		id, network_id, kind, status, payer_account_id, payee_account_id, amount,
		note, reason, created_by, reversed_total, proposed_at
	) VALUES (?,?, 'adjustment', 'proposed', ?,?,?,?,?,?, 0, ?)`,
		txID, net.ID, sponsorAcc.ID, recipientAcc.ID, in.AmountMinor,
		strings.TrimSpace(in.Reason), txReason, in.SponsorMemberID, ms(now),
	); err != nil {
		return nil, err
	}
	if _, err := conn.ExecContext(ctx, `INSERT INTO transaction_status_events(
		id, network_id, tx_id, from_status, to_status, actor_id, request_id, occurred_at
	) VALUES (?,?,?, '', 'proposed', ?, '', ?)`,
		newID(), net.ID, txID, in.SponsorMemberID, ms(now),
	); err != nil {
		return nil, err
	}

	debitEntryID := newID()
	creditEntryID := newID()
	for _, e := range []struct {
		id    string
		accID string
		amt   int64
	}{
		{id: debitEntryID, accID: sponsorAcc.ID, amt: -in.AmountMinor},
		{id: creditEntryID, accID: recipientAcc.ID, amt: in.AmountMinor},
	} {
		if _, err := conn.ExecContext(ctx, `INSERT INTO entries(
			id, network_id, tx_id, account_id, amount, ledger_seq, posted_at
		) VALUES (?,?,?,?,?,?,?)`,
			e.id, net.ID, txID, e.accID, e.amt, seq, ms(now),
		); err != nil {
			return nil, err
		}
		if e.amt < 0 {
			if _, err := conn.ExecContext(ctx, `INSERT INTO posting_credit_checks(
				entry_id, network_id, legacy_unverified, checked_at, policy_version,
				balance_before, is_system, limit_override, limit_override_until, effective_limit
			) VALUES (?,?, 0, ?,?,?, 0, ?,?,?)`,
				e.id, net.ID, ms(now), polVer, sponsorAcc.Balance,
				nullInt64Ptr(sponsorAcc.LimitOverride), msPtr(sponsorAcc.LimitOverrideUntil), netEffectiveLimit,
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

	if _, err := conn.ExecContext(ctx, `UPDATE transactions SET status = 'completed', accepted_by = ?, completed_at = ?, ledger_seq = ?
		WHERE network_id = ? AND id = ?`,
		in.SponsorMemberID, ms(now), seq, net.ID, txID,
	); err != nil {
		return nil, err
	}
	if _, err := conn.ExecContext(ctx, `INSERT INTO transaction_status_events(
		id, network_id, tx_id, from_status, to_status, actor_id, request_id, occurred_at
	) VALUES (?,?,?, 'proposed', 'completed', ?, '', ?)`,
		newID(), net.ID, txID, in.SponsorMemberID, ms(now),
	); err != nil {
		return nil, err
	}

	if _, err := conn.ExecContext(ctx, `INSERT INTO sponsorship_donations(
		id, network_id, transaction_id, sponsor_member_id, recipient_member_id,
		amount_minor, recipient_debt_before, recipient_balance_after,
		separation_bucket, anonymous_pool, tainted, taint_reason, points_awarded, created_at
	) VALUES (?,?,?,?,?,?,?,?,?,?,?,?,?,?)`,
		donationID, net.ID, txID, in.SponsorMemberID, in.RecipientMemberID,
		in.AmountMinor, debtBefore, recipientAfter,
		sqlBucket, b2i(in.AnonymousPool), b2i(tainted), taintReason, pointsAwarded, ms(now),
	); err != nil {
		return nil, err
	}

	if in.IdempotencyKey != "" {
		if err := putIdem(ctx, conn, net.ID, in.SponsorMemberID, sponsorshipOp, in.IdempotencyKey, fp, donationID, now); err != nil {
			return nil, err
		}
	}

	// Keep audit summary coarse and avoid linking recipient identity in
	// anonymous_pool mode.
	summary := map[string]any{
		"transaction_id":    txID,
		"amount_minor":      in.AmountMinor,
		"separation_bucket": sqlBucket,
		"anonymous_pool":    in.AnonymousPool,
		"tainted":           tainted,
		"points_awarded":    pointsAwarded,
	}
	summaryJSON, err := json.Marshal(summary)
	if err != nil {
		return nil, err
	}
	subjects := []string{in.SponsorMemberID}
	if !in.AnonymousPool {
		subjects = append(subjects, in.RecipientMemberID)
	}
	if err := appendAudit(ctx, conn, &domain.AuditEvent{
		NetworkID:    net.ID,
		OccurredAt:   now,
		ActorType:    domain.ActorMember,
		ActorID:      in.SponsorMemberID,
		Action:       ActSponsorshipPosted,
		TargetType:   "sponsorship_donation",
		TargetID:     donationID,
		IdemRef:      in.IdempotencyKey,
		SummaryAfter: string(summaryJSON),
		Reason:       txReason,
		SubjectIDs:   subjects,
	}); err != nil {
		return nil, err
	}

	if err := commitImmediate(ctx, conn); err != nil {
		return nil, err
	}

	return &SponsorshipDonationResult{
		ID:                    donationID,
		NetworkID:             net.ID,
		TransactionID:         txID,
		SponsorMemberID:       in.SponsorMemberID,
		RecipientMemberID:     in.RecipientMemberID,
		AmountMinor:           in.AmountMinor,
		RecipientDebtBefore:   debtBefore,
		RecipientBalanceAfter: recipientAfter,
		SeparationBucket:      sqlBucket,
		AnonymousPool:         in.AnonymousPool,
		Tainted:               tainted,
		TaintReason:           taintReason,
		PointsAwarded:         pointsAwarded,
		Reason:                decisionReason,
		CreatedAt:             ms(now),
		Replayed:              false,
	}, nil
}

func loadActiveMemberAndAccount(ctx context.Context, q sqlQuerier, netID, memberID string) (memberRec, accountRow, error) {
	var m memberRec
	var def int
	var joined int64
	err := q.QueryRowContext(ctx, `SELECT id, status, default_flag, joined_at
		FROM members WHERE network_id = ? AND id = ?`, netID, memberID).
		Scan(&m.id, &m.status, &def, &joined)
	if errors.Is(err, sql.ErrNoRows) {
		return memberRec{}, accountRow{}, fmt.Errorf("%w: member %s", ErrNotFound, memberID)
	}
	if err != nil {
		return memberRec{}, accountRow{}, err
	}
	m.defaultFlag = def == 1
	m.joinedAt = fromMS(joined)
	if m.status != "active" {
		return memberRec{}, accountRow{}, fmt.Errorf("%w: member %s is %s", ErrDisabled, memberID, m.status)
	}

	var a accountRow
	var isSys int
	var over, until sql.NullInt64
	err = q.QueryRowContext(ctx, `SELECT id, network_id, COALESCE(member_id,''), is_system, balance,
		limit_override, limit_override_until
		FROM accounts WHERE network_id = ? AND member_id = ?`, netID, memberID).
		Scan(&a.ID, &a.NetworkID, &a.MemberID, &isSys, &a.Balance, &over, &until)
	if errors.Is(err, sql.ErrNoRows) {
		return memberRec{}, accountRow{}, fmt.Errorf("%w: account for member %s", ErrNotFound, memberID)
	}
	if err != nil {
		return memberRec{}, accountRow{}, err
	}
	a.IsSystem = isSys == 1
	if a.IsSystem {
		return memberRec{}, accountRow{}, fmt.Errorf("%w: system account cannot sponsor or receive sponsorship", ErrInvalidConfig)
	}
	if over.Valid {
		v := over.Int64
		a.LimitOverride = &v
	}
	if until.Valid {
		t := fromMS(until.Int64)
		a.LimitOverrideUntil = &t
	}
	return m, a, nil
}

func countSettledMemberTrades(ctx context.Context, q sqlQuerier, netID, memberID string, upTo time.Time) (trades int64, distinctPartners int64, err error) {
	rows, err := q.QueryContext(ctx, `SELECT COALESCE(pa.member_id,''), COALESCE(pb.member_id,'')
		FROM transactions t
		JOIN accounts pa ON pa.id = t.payer_account_id
		JOIN accounts pb ON pb.id = t.payee_account_id
		WHERE t.network_id = ? AND t.kind = 'trade' AND t.status = 'completed'
		  AND COALESCE(t.completed_at, t.proposed_at) <= ?
		  AND (pa.member_id = ? OR pb.member_id = ?)`, netID, ms(upTo), memberID, memberID)
	if err != nil {
		return 0, 0, err
	}
	defer func() { _ = rows.Close() }()
	partners := make(map[string]struct{})
	for rows.Next() {
		var payer, payee string
		if err := rows.Scan(&payer, &payee); err != nil {
			return 0, 0, err
		}
		if payer == payee {
			continue
		}
		trades++
		if payer == memberID {
			partners[payee] = struct{}{}
		} else {
			partners[payer] = struct{}{}
		}
	}
	return trades, int64(len(partners)), rows.Err()
}

func buildSponsorshipHistoryForEval(ctx context.Context, q sqlQuerier, netID string, priorRows []sponsorshipRec, origin, _ time.Time) ([]econ.SponsorshipEvent, error) {
	events := make([]econ.SponsorshipEvent, 0, len(priorRows))
	joinedCache := make(map[string]time.Time)
	for _, r := range priorRows {
		deg, err := mapSQLToDegree(r.separationBucket)
		if err != nil {
			return nil, err
		}
		at := fromMS(r.createdAt)
		joined, ok := joinedCache[r.sponsorMemberID]
		if !ok {
			var jms int64
			if err := q.QueryRowContext(ctx, `SELECT joined_at FROM members WHERE network_id = ? AND id = ?`, netID, r.sponsorMemberID).Scan(&jms); err != nil {
				return nil, err
			}
			joined = fromMS(jms)
			joinedCache[r.sponsorMemberID] = joined
		}
		sTrades, _, err := countSettledMemberTrades(ctx, q, netID, r.sponsorMemberID, at)
		if err != nil {
			return nil, err
		}
		recipient := r.recipientMemberID
		if deg == econ.DegreeAnonymousPool {
			recipient = ""
		}
		events = append(events, econ.SponsorshipEvent{
			ID:                          r.id,
			Sponsor:                     r.sponsorMemberID,
			Recipient:                   recipient,
			AmountMinor:                 r.amountMinor,
			RecipientBalanceBeforeMinor: -r.recipientDebtBefore,
			SponsorAvailableMinor:       r.amountMinor,
			Degree:                      deg,
			SponsorSettledTrades:        sTrades,
			SponsorAccountDays:          int64(daysSince(joined, at)),
			WindowDay:                   dayIndex(origin, at),
		})
	}
	return events, nil
}

func loadSponsorshipByID(ctx context.Context, q sqlQuerier, netID, id string) (*SponsorshipDonationResult, error) {
	var r SponsorshipDonationResult
	var pool, tainted int
	err := q.QueryRowContext(ctx, `SELECT id, network_id, transaction_id, sponsor_member_id, recipient_member_id,
		amount_minor, recipient_debt_before, recipient_balance_after, separation_bucket,
		anonymous_pool, tainted, taint_reason, points_awarded, created_at
		FROM sponsorship_donations WHERE network_id = ? AND id = ?`, netID, id).Scan(
		&r.ID, &r.NetworkID, &r.TransactionID, &r.SponsorMemberID, &r.RecipientMemberID,
		&r.AmountMinor, &r.RecipientDebtBefore, &r.RecipientBalanceAfter, &r.SeparationBucket,
		&pool, &tainted, &r.TaintReason, &r.PointsAwarded, &r.CreatedAt,
	)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, fmt.Errorf("%w: sponsorship %s", ErrNotFound, id)
	}
	if err != nil {
		return nil, err
	}
	r.AnonymousPool = pool == 1
	r.Tainted = tainted == 1
	if r.TaintReason != "" {
		r.Reason = r.TaintReason
	} else {
		r.Reason = string(econ.ReasonAccepted)
	}
	return &r, nil
}

// hasDirectedPath mirrors internal/econ/sponsorship.go's deterministic BFS
// cycle search so structural tainting runs identically even without owner
// point-scoring weights configured.
func hasDirectedPath(edges map[string]map[string]bool, start, target string, maxDepth int) bool {
	if maxDepth < 1 {
		return false
	}
	type nodeDepth struct {
		id    string
		depth int
	}
	visited := map[string]bool{start: true}
	queue := []nodeDepth{{id: start, depth: 0}}
	for len(queue) > 0 {
		cur := queue[0]
		queue = queue[1:]
		if cur.depth >= maxDepth {
			continue
		}
		nextMap := edges[cur.id]
		if len(nextMap) == 0 {
			continue
		}
		neighbors := make([]string, 0, len(nextMap))
		for n := range nextMap {
			neighbors = append(neighbors, n)
		}
		sort.Strings(neighbors)
		for _, n := range neighbors {
			if n == target {
				return true
			}
			if !visited[n] {
				visited[n] = true
				queue = append(queue, nodeDepth{id: n, depth: cur.depth + 1})
			}
		}
	}
	return false
}
