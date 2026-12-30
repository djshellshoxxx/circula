package econapp

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"math/big"
	"sort"
	"time"

	"github.com/djshellshoxxx/circula/internal/domain"
	"github.com/djshellshoxxx/circula/internal/econ"
	"github.com/djshellshoxxx/circula/internal/integrity"
)

// EvalOptions customizes EvaluateNetworkEconomicsWithOptions without altering
// pure internal/econ defaults or leaking private social graphs.
type EvalOptions struct {
	// CirculationPolicy overrides the diagnostic circulation thresholds used
	// when computing econ.CirculationMetrics. When nil, a structural fallback
	// using policy.Participation.MinCohort is used.
	CirculationPolicy *econ.CirculationPolicy
	// PrivacyModeByMember supplies optional per-member privacy mode flags.
	// By invariant (CPS-009), PrivacyModeUsed never affects TrustScore or
	// credit limits.
	PrivacyModeByMember map[string]bool
	// IncludeReviewerCodes controls whether detailed ABU-001 reviewer reason
	// codes are included in MemberStandingSummary. Member-facing callers must
	// leave this false.
	IncludeReviewerCodes bool
}

// AbuseWindowSummary holds non-PII aggregate counts from ABU-001 screening.
type AbuseWindowSummary struct {
	QualifiedTrades int                          `json:"qualified_trades"`
	DeferredTrades  int                          `json:"deferred_trades"`
	DeniedTrades    int                          `json:"denied_trades"`
	ReasonCounts    map[econ.AbuseReasonCode]int `json:"reason_counts"`
}

// MemberStandingSummary summarizes one member's deterministic economic standing
// using opaque member IDs only (no login/display name PII, no raw social graph
// or counterparty edge lists). CoarseReasons are member-safe; ReviewerCodes are
// populated only when EvalOptions.IncludeReviewerCodes is true.
type MemberStandingSummary struct {
	MemberID                 string                   `json:"member_id"`
	Status                   string                   `json:"status"`
	BalanceMinor             int64                    `json:"balance_minor"`
	ReservedOutgoingMinor    int64                    `json:"reserved_outgoing_minor"`
	EffectiveLimitMinor      int64                    `json:"effective_limit_minor"`
	Probationary             bool                     `json:"probationary"`
	VerifiedTrades           int64                    `json:"verified_trades"`
	VerifiedDistinctPartners int64                    `json:"verified_distinct_partners"`
	AbuseFlaggedTrades       int                      `json:"abuse_flagged_trades"`
	CoarseReasons            []string                 `json:"coarse_reasons,omitempty"`
	ReviewerCodes            []econ.AbuseReasonCode   `json:"reviewer_codes,omitempty"`
	SponsorshipTrustUpliftBP int64                    `json:"sponsorship_trust_uplift_bp"`
	Trust                    econ.TrustScore          `json:"trust"`
	Limit                    econ.MemberLimitDecision `json:"limit"`
	PrivacyModeUsed          bool                     `json:"privacy_mode_used"`
}

// NetworkEconomicReport is the deterministic, independently reproducible
// economic evaluation of a network's real SQLite state.
type NetworkEconomicReport struct {
	NetworkID        string                          `json:"network_id"`
	NetworkSlug      string                          `json:"network_slug"`
	EvaluatedAt      time.Time                       `json:"evaluated_at"`
	Config           EconPolicyConfig                `json:"config"`
	ZeroSumOK        bool                            `json:"zero_sum_ok"`
	BalancesSumExact string                          `json:"balances_sum_exact"`
	EntriesSumExact  string                          `json:"entries_sum_exact"`
	Circulation      econ.CirculationMetrics         `json:"circulation"`
	Cohort           econ.CohortParticipationMetrics `json:"cohort"`
	AbuseSummary     AbuseWindowSummary              `json:"abuse_summary"`
	MemberStandings  []MemberStandingSummary         `json:"member_standings"`
}

// ReconciliationReport verifies ledger conservation, debt-only sponsorship
// invariants, promotional grant budget conservation, posting_credit_checks
// coverage, and audit chain integrity.
type ReconciliationReport struct {
	NetworkID              string              `json:"network_id"`
	NetworkSlug            string              `json:"network_slug"`
	CheckedAt              time.Time           `json:"checked_at"`
	OK                     bool                `json:"ok"`
	ZeroSumOK              bool                `json:"zero_sum_ok"`
	BalancesSumExact       string              `json:"balances_sum_exact"`
	EntriesSumExact        string              `json:"entries_sum_exact"`
	AccountCount           int                 `json:"account_count"`
	PostedTxCount          int                 `json:"posted_tx_count"`
	SponsorshipCount       int                 `json:"sponsorship_count"`
	SponsorshipTotalMinor  int64               `json:"sponsorship_total_minor"`
	SponsorshipTainted     int                 `json:"sponsorship_tainted"`
	SponsorshipCycleLegs   int                 `json:"sponsorship_cycle_legs"`
	PromoGrantCount        int                 `json:"promo_grant_count"`
	PromoGrantSpentMinor   int64               `json:"promo_grant_spent_minor"`
	PromoBudgetMinor       int64               `json:"promo_budget_minor"`
	PromoBudgetRemainMinor int64               `json:"promo_budget_remaining_minor"`
	WitnessedEconDebits    int                 `json:"witnessed_econ_debits"`
	AuditEvents            int                 `json:"audit_events"`
	AbuseSummary           *AbuseWindowSummary `json:"abuse_summary,omitempty"`
	Findings               []string            `json:"findings"`
	Config                 EconPolicyConfig    `json:"config"`
}

type memberRec struct {
	id          string
	status      string
	defaultFlag bool
	joinedAt    time.Time
	accountID   string
	balance     int64
	limitOver   *int64
	limitUntil  *time.Time
	reserved    int64
}

type tradeRec struct {
	id            string
	payerMemberID string
	payeeMemberID string
	amount        int64
	listingID     string
	status        string
	reversedTotal int64
	txTime        time.Time
}

type sponsorshipRec struct {
	id                    string
	txID                  string
	sponsorMemberID       string
	recipientMemberID     string
	amountMinor           int64
	recipientDebtBefore   int64
	recipientBalanceAfter int64
	separationBucket      string
	anonymousPool         bool
	tainted               bool
	taintReason           string
	pointsAwarded         int64
	createdAt             int64
}

// EvaluateNetworkEconomics performs a read-only, deterministic reconstruction
// of a network's real SQLite state and evaluates circulation metrics, cohort
// participation, ABU-001 screening, sponsorship synergy, trust scores, and
// credit limits via internal/econ.
func EvaluateNetworkEconomics(ctx context.Context, db *sql.DB, networkIDOrSlug string, policy econ.EconomicStandingPolicy, now time.Time) (*NetworkEconomicReport, error) {
	return EvaluateNetworkEconomicsWithOptions(ctx, db, networkIDOrSlug, policy, now, EvalOptions{})
}

// EvaluateNetworkEconomicsWithOptions is EvaluateNetworkEconomics with
// explicit EvalOptions for circulation thresholds, privacy-mode flags, and
// reviewer-code visibility.
func EvaluateNetworkEconomicsWithOptions(ctx context.Context, db *sql.DB, networkIDOrSlug string, policy econ.EconomicStandingPolicy, now time.Time, opts EvalOptions) (*NetworkEconomicReport, error) {
	if db == nil {
		return nil, fmt.Errorf("%w: nil database handle", ErrInvalidConfig)
	}
	if err := policy.Validate(); err != nil {
		return nil, fmt.Errorf("%w: %v", ErrInvalidConfig, err)
	}
	if now.IsZero() {
		now = time.Now().UTC()
	}
	now = now.UTC().Truncate(time.Millisecond)

	circPol := econ.CirculationPolicy{
		Version:               policy.Probation.Version,
		MinCohort:             policy.Participation.MinCohort,
		HighUtilizationBP:     7500,
		CriticalUtilizationBP: 9000,
		TargetVelocityBP:      10000,
	}
	if opts.CirculationPolicy != nil {
		circPol = *opts.CirculationPolicy
	}
	if err := circPol.Validate(); err != nil {
		return nil, fmt.Errorf("%w: %v", ErrInvalidConfig, err)
	}

	net, err := resolveNetwork(ctx, db, networkIDOrSlug)
	if err != nil {
		return nil, err
	}
	cfg, err := loadEconPolicyConfig(ctx, db, net.ID)
	if err != nil {
		return nil, err
	}

	members, memberByID, accounts, balSumExact, err := loadMembersAndAccounts(ctx, db, net.ID, now)
	if err != nil {
		return nil, err
	}
	entSumExact, err := exactEntriesSum(ctx, db, net.ID)
	if err != nil {
		return nil, err
	}
	zeroSumOK := balSumExact.Sign() == 0 && entSumExact.Sign() == 0

	listings, err := loadListings(ctx, db, net.ID, net.CreatedAt)
	if err != nil {
		return nil, err
	}
	trades, err := loadSettledTrades(ctx, db, net.ID)
	if err != nil {
		return nil, err
	}
	disputedTx, upheldByMember, err := loadDisputeSignals(ctx, db, net.ID)
	if err != nil {
		return nil, err
	}
	sponsors, err := loadSponsorshipRows(ctx, db, net.ID)
	if err != nil {
		return nil, err
	}

	// Build deterministic ActivityRecords and TradeSamples strictly sorted by
	// (Day, ID) so DB scan order never influences economic outputs.
	activityRecords := make([]econ.SettledActivityRecord, 0, len(listings)+2*len(trades))
	activityRecords = append(activityRecords, listings...)

	tradeSamples := make([]econ.TradeSample, 0, len(trades))
	for _, tr := range trades {
		if tr.payerMemberID == "" || tr.payeeMemberID == "" {
			continue
		}
		day := dayIndex(net.CreatedAt, tr.txTime)
		payerJoined := memberByID[tr.payerMemberID].joinedAt
		payeeJoined := memberByID[tr.payeeMemberID].joinedAt
		isReversed := tr.status == "reversed" || (tr.amount > 0 && tr.reversedTotal == tr.amount)
		isDisputed := tr.status == "disputed" || disputedTx[tr.id]
		item := tr.listingID
		if item == "" {
			item = "tx:" + tr.id
		}
		tradeSamples = append(tradeSamples, econ.TradeSample{
			TxID:                tr.id,
			Payer:               tr.payerMemberID,
			Payee:               tr.payeeMemberID,
			AmountMinor:         tr.amount,
			Day:                 day,
			Reversed:            isReversed,
			Disputed:            isDisputed,
			PayerAccountAgeDays: daysSince(payerJoined, tr.txTime),
			PayeeAccountAgeDays: daysSince(payeeJoined, tr.txTime),
		})
		_, payerKnown := memberByID[tr.payerMemberID]
		_, payeeKnown := memberByID[tr.payeeMemberID]
		activityRecords = append(activityRecords,
			econ.SettledActivityRecord{
				Kind:                   econ.ActivityPurchase,
				Member:                 tr.payerMemberID,
				Counterparty:           tr.payeeMemberID,
				Item:                   item,
				AmountMinor:            tr.amount,
				Day:                    day,
				Reversed:               isReversed,
				Disputed:               isDisputed,
				VerifiedDistinctPerson: payeeKnown && tr.payerMemberID != tr.payeeMemberID,
			},
			econ.SettledActivityRecord{
				Kind:                   econ.ActivitySale,
				Member:                 tr.payeeMemberID,
				Counterparty:           tr.payerMemberID,
				Item:                   item,
				AmountMinor:            tr.amount,
				Day:                    day,
				Reversed:               isReversed,
				Disputed:               isDisputed,
				VerifiedDistinctPerson: payerKnown && tr.payerMemberID != tr.payeeMemberID,
			},
		)
	}
	sort.SliceStable(tradeSamples, func(i, j int) bool {
		if tradeSamples[i].Day != tradeSamples[j].Day {
			return tradeSamples[i].Day < tradeSamples[j].Day
		}
		return tradeSamples[i].TxID < tradeSamples[j].TxID
	})
	sort.SliceStable(activityRecords, func(i, j int) bool {
		if activityRecords[i].Day != activityRecords[j].Day {
			return activityRecords[i].Day < activityRecords[j].Day
		}
		if activityRecords[i].Member != activityRecords[j].Member {
			return activityRecords[i].Member < activityRecords[j].Member
		}
		if activityRecords[i].Kind != activityRecords[j].Kind {
			return activityRecords[i].Kind < activityRecords[j].Kind
		}
		if activityRecords[i].Item != activityRecords[j].Item {
			return activityRecords[i].Item < activityRecords[j].Item
		}
		if activityRecords[i].Counterparty != activityRecords[j].Counterparty {
			return activityRecords[i].Counterparty < activityRecords[j].Counterparty
		}
		return activityRecords[i].AmountMinor < activityRecords[j].AmountMinor
	})

	// Build chronological unique-ID SponsorshipEvents.
	sponsorshipEvents, err := buildSponsorshipEvents(sponsors, memberByID, trades, net.CreatedAt)
	if err != nil {
		return nil, err
	}

	// Compute network-wide ABU-001 trade screening summary (counting each tx once)
	// and genuine WindowTradeSummary from qualified trades only.
	listingCountByMember := make(map[string]int, len(members))
	for _, rec := range listings {
		listingCountByMember[rec.Member]++
	}
	abuseSummary := AbuseWindowSummary{ReasonCounts: make(map[econ.AbuseReasonCode]int)}
	activeEligibleBuy := make(map[string]bool)
	activeEligibleSell := make(map[string]bool)
	var qualifiedVol, qualifiedCount, reversedVol int64

	for _, s := range tradeSamples {
		if s.Reversed {
			if next, ok := domain.AddChecked(reversedVol, s.AmountMinor); ok {
				reversedVol = next
			}
		}
		dec, err := econ.EvaluateTradeEligibility(
			policy.Abuse,
			policy.Participation.MinTradeValueMinor,
			s,
			tradeSamples,
			listingCountByMember[s.Payee],
		)
		if err != nil {
			return nil, err
		}
		switch dec.Status {
		case econ.EligibilityQualify:
			abuseSummary.QualifiedTrades++
			qualifiedCount++
			if next, ok := domain.AddChecked(qualifiedVol, s.AmountMinor); ok {
				qualifiedVol = next
			}
			if m, ok := memberByID[s.Payer]; ok && m.status == "active" {
				activeEligibleBuy[s.Payer] = true
			}
			if m, ok := memberByID[s.Payee]; ok && m.status == "active" {
				activeEligibleSell[s.Payee] = true
			}
		case econ.EligibilityDefer:
			abuseSummary.DeferredTrades++
		case econ.EligibilityDeny:
			abuseSummary.DeniedTrades++
		}
		for _, rc := range dec.ReviewerCodes {
			abuseSummary.ReasonCounts[rc]++
		}
	}

	// Evaluate per-member standing in sorted MemberID order.
	standings := make([]MemberStandingSummary, 0, len(members))
	participationReports := make([]econ.ParticipationReport, 0, len(members))
	limitByAccountID := make(map[string]int64, len(members))
	var eligibleMembers int64

	for _, m := range members {
		if m.status == "active" {
			eligibleMembers++
		}
		priv := opts.PrivacyModeByMember[m.id]
		st, err := econ.EvaluateMemberEconomicStanding(policy, econ.MemberEconomicInput{
			MemberID:              m.id,
			DaysSinceJoin:         daysSince(m.joinedAt, now),
			DefaultFlagged:        m.defaultFlag,
			Suspended:             m.status == "suspended" || m.status == "departed",
			PrivacyModeUsed:       priv,
			DisputesUpheldAgainst: upheldByMember[m.id],
			ActivityRecords:       activityRecords,
			SponsorshipEvents:     sponsorshipEvents,
			TradeSamples:          tradeSamples,
		})
		if err != nil {
			return nil, err
		}
		participationReports = append(participationReports, st.Participation)
		limitByAccountID[m.accountID] = st.Limit.EffectiveLimitMinor

		coarseSet := make(map[string]struct{})
		codeSet := make(map[econ.AbuseReasonCode]struct{})
		for _, dec := range st.AbuseDecisions {
			if dec.CoarseMemberReason != "" {
				coarseSet[dec.CoarseMemberReason] = struct{}{}
			}
			for _, rc := range dec.ReviewerCodes {
				codeSet[rc] = struct{}{}
			}
		}
		coarse := sortedStringKeys(coarseSet)
		var revCodes []econ.AbuseReasonCode
		if opts.IncludeReviewerCodes && len(codeSet) > 0 {
			revCodes = make([]econ.AbuseReasonCode, 0, len(codeSet))
			for rc := range codeSet {
				revCodes = append(revCodes, rc)
			}
			sort.Slice(revCodes, func(i, j int) bool { return revCodes[i] < revCodes[j] })
		}

		standings = append(standings, MemberStandingSummary{
			MemberID:                 m.id,
			Status:                   m.status,
			BalanceMinor:             m.balance,
			ReservedOutgoingMinor:    m.reserved,
			EffectiveLimitMinor:      st.Limit.EffectiveLimitMinor,
			Probationary:             st.Limit.Probationary,
			VerifiedTrades:           st.VerifiedTrades,
			VerifiedDistinctPartners: st.VerifiedDistinctPartners,
			AbuseFlaggedTrades:       st.AbuseFlaggedTrades,
			CoarseReasons:            coarse,
			ReviewerCodes:            revCodes,
			SponsorshipTrustUpliftBP: st.Sponsorship.TrustUpliftBP,
			Trust:                    st.Trust,
			Limit:                    st.Limit,
			PrivacyModeUsed:          priv,
		})
	}

	// Build AccountSnapshot slice deterministically sorted by Account.ID.
	snapshots := make([]econ.AccountSnapshot, 0, len(accounts))
	for _, a := range accounts {
		eff := int64(0)
		if !a.IsSystem {
			eff = limitByAccountID[a.ID]
		}
		snapshots = append(snapshots, econ.AccountSnapshot{
			ID:               a.ID,
			Balance:          a.Balance,
			EffectiveLimit:   eff,
			ReservedOutgoing: a.reserved,
			IsSystem:         a.IsSystem,
		})
	}
	sort.Slice(snapshots, func(i, j int) bool { return snapshots[i].ID < snapshots[j].ID })

	var activeTrading, twoWayTrading int64
	activeSet := make(map[string]struct{})
	for id := range activeEligibleBuy {
		activeSet[id] = struct{}{}
	}
	for id := range activeEligibleSell {
		activeSet[id] = struct{}{}
	}
	activeTrading = int64(len(activeSet))
	for id := range activeSet {
		if activeEligibleBuy[id] && activeEligibleSell[id] {
			twoWayTrading++
		}
	}
	if activeTrading > eligibleMembers {
		activeTrading = eligibleMembers
	}
	if twoWayTrading > activeTrading {
		twoWayTrading = activeTrading
	}

	circMetrics, err := econ.ComputeCirculationMetrics(circPol, snapshots, econ.WindowTradeSummary{
		CompletedTradeVolume: qualifiedVol,
		CompletedTradeCount:  qualifiedCount,
		ReversedVolume:       reversedVol,
		ActiveTradingMembers: activeTrading,
		EligibleMembers:      eligibleMembers,
		TwoWayTradingMembers: twoWayTrading,
	})
	if err != nil {
		return nil, err
	}

	cohort := econ.ComputeCohortParticipationMetrics(policy.Participation.MinCohort, participationReports)

	return &NetworkEconomicReport{
		NetworkID:        net.ID,
		NetworkSlug:      net.Slug,
		EvaluatedAt:      now,
		Config:           cfg,
		ZeroSumOK:        zeroSumOK,
		BalancesSumExact: balSumExact.String(),
		EntriesSumExact:  entSumExact.String(),
		Circulation:      circMetrics,
		Cohort:           cohort,
		AbuseSummary:     abuseSummary,
		MemberStandings:  standings,
	}, nil
}

// ComputeGraphSeparationBucket computes the shortest-path undirected trade-graph
// degree of separation between sponsorMemberID and recipientMemberID directly
// from settled completed trades in SQLite without persisting any social graph.
func ComputeGraphSeparationBucket(ctx context.Context, db *sql.DB, networkID, sponsorMemberID, recipientMemberID string, anonymousPool bool) (econ.DegreeBucket, error) {
	if anonymousPool {
		return econ.DegreeAnonymousPool, nil
	}
	if sponsorMemberID == "" || recipientMemberID == "" {
		return "", fmt.Errorf("%w: sponsor and recipient member IDs are required", ErrInvalidConfig)
	}
	if sponsorMemberID == recipientMemberID {
		return econ.DegreeSelf, nil
	}
	if db == nil {
		return "", fmt.Errorf("%w: nil database handle", ErrInvalidConfig)
	}
	net, err := resolveNetwork(ctx, db, networkID)
	if err != nil {
		return "", err
	}
	return computeSeparationFromDB(ctx, db, net.ID, sponsorMemberID, recipientMemberID, false)
}

func computeSeparationFromDB(ctx context.Context, q sqlQuerier, netID, sponsorMemberID, recipientMemberID string, anonymousPool bool) (econ.DegreeBucket, error) {
	if anonymousPool {
		return econ.DegreeAnonymousPool, nil
	}
	if sponsorMemberID == recipientMemberID {
		return econ.DegreeSelf, nil
	}
	rows, err := q.QueryContext(ctx, `SELECT COALESCE(pa.member_id,''), COALESCE(pb.member_id,'')
		FROM transactions t
		JOIN accounts pa ON pa.id = t.payer_account_id
		JOIN accounts pb ON pb.id = t.payee_account_id
		WHERE t.network_id = ? AND t.kind = 'trade' AND t.status = 'completed'
		  AND pa.is_system = 0 AND pb.is_system = 0`, netID)
	if err != nil {
		return "", err
	}
	defer func() { _ = rows.Close() }()

	adjSet := make(map[string]map[string]struct{})
	addEdge := func(u, v string) {
		if u == "" || v == "" || u == v {
			return
		}
		if adjSet[u] == nil {
			adjSet[u] = make(map[string]struct{})
		}
		adjSet[u][v] = struct{}{}
		if adjSet[v] == nil {
			adjSet[v] = make(map[string]struct{})
		}
		adjSet[v][u] = struct{}{}
	}
	for rows.Next() {
		var u, v string
		if err := rows.Scan(&u, &v); err != nil {
			return "", err
		}
		addEdge(u, v)
	}
	if err := rows.Err(); err != nil {
		return "", err
	}
	adj := make(map[string][]string, len(adjSet))
	for u, nbrs := range adjSet {
		list := make([]string, 0, len(nbrs))
		for v := range nbrs {
			list = append(list, v)
		}
		sort.Strings(list)
		adj[u] = list
	}
	return computeSeparationFromEdges(adj, sponsorMemberID, recipientMemberID, false), nil
}

func computeSeparationFromEdges(adj map[string][]string, sponsor, recipient string, anonymousPool bool) econ.DegreeBucket {
	if anonymousPool {
		return econ.DegreeAnonymousPool
	}
	if sponsor == recipient {
		return econ.DegreeSelf
	}
	type node struct {
		id    string
		depth int
	}
	visited := map[string]bool{sponsor: true}
	queue := []node{{id: sponsor, depth: 0}}
	for len(queue) > 0 {
		cur := queue[0]
		queue = queue[1:]
		if cur.depth >= 2 {
			continue
		}
		for _, next := range adj[cur.id] {
			if next == recipient {
				if cur.depth+1 == 1 {
					return econ.DegreeHop1
				}
				return econ.DegreeHop2
			}
			if !visited[next] {
				visited[next] = true
				queue = append(queue, node{id: next, depth: cur.depth + 1})
			}
		}
	}
	return econ.DegreeHop3Plus
}

// ReconcileNetworkEconomics runs a read-only reconciliation check across
// accounts, entries, transactions, sponsorship_donations, promo_grant_ledger,
// posting_credit_checks, and audit_events/audit_heads for the network.
func ReconcileNetworkEconomics(ctx context.Context, db *sql.DB, networkIDOrSlug string, now time.Time) (*ReconciliationReport, error) {
	if db == nil {
		return nil, fmt.Errorf("%w: nil database handle", ErrInvalidConfig)
	}
	if now.IsZero() {
		now = time.Now().UTC()
	}
	now = now.UTC().Truncate(time.Millisecond)

	net, err := resolveNetwork(ctx, db, networkIDOrSlug)
	if err != nil {
		return nil, err
	}
	cfg, err := loadEconPolicyConfig(ctx, db, net.ID)
	if err != nil {
		return nil, err
	}

	rep := &ReconciliationReport{
		NetworkID:        net.ID,
		NetworkSlug:      net.Slug,
		CheckedAt:        now,
		Config:           cfg,
		PromoBudgetMinor: cfg.PromoBudgetMinor,
		Findings:         []string{},
	}
	add := func(format string, args ...any) {
		rep.Findings = append(rep.Findings, fmt.Sprintf(format, args...))
	}

	// 1. Accounts & exact zero-sum balances.
	accounts, accountByMember, balSumExact, err := loadRawAccounts(ctx, db, net.ID)
	if err != nil {
		return nil, err
	}
	rep.AccountCount = len(accounts)
	rep.BalancesSumExact = balSumExact.String()

	// 2. Entries exact sum and per-account cached balance parity.
	entrySums := make(map[string]*big.Int, len(accounts))
	entSumExact := new(big.Int)
	erows, err := db.QueryContext(ctx, `SELECT account_id, tx_id, amount FROM entries WHERE network_id = ?`, net.ID)
	if err != nil {
		return nil, err
	}
	type entryLeg struct {
		accountID string
		amount    int64
	}
	entriesByTx := make(map[string][]entryLeg)
	val := new(big.Int)
	for erows.Next() {
		var accID, txID string
		var amt int64
		if err := erows.Scan(&accID, &txID, &amt); err != nil {
			_ = erows.Close()
			return nil, err
		}
		val.SetInt64(amt)
		entSumExact.Add(entSumExact, val)
		if entrySums[accID] == nil {
			entrySums[accID] = new(big.Int)
		}
		entrySums[accID].Add(entrySums[accID], val)
		entriesByTx[txID] = append(entriesByTx[txID], entryLeg{accountID: accID, amount: amt})
	}
	if err := erows.Err(); err != nil {
		_ = erows.Close()
		return nil, err
	}
	_ = erows.Close()

	rep.EntriesSumExact = entSumExact.String()
	rep.ZeroSumOK = balSumExact.Sign() == 0 && entSumExact.Sign() == 0
	if balSumExact.Sign() != 0 {
		add("account balances do not sum to zero: %s", balSumExact.String())
	}
	if entSumExact.Sign() != 0 {
		add("ledger entries do not sum to zero: %s", entSumExact.String())
	}
	for _, a := range accounts {
		s := entrySums[a.ID]
		if s == nil {
			s = new(big.Int)
		}
		if big.NewInt(a.Balance).Cmp(s) != 0 {
			add("account %s cached balance %d != entry sum %s", a.ID, a.Balance, s.String())
		}
	}

	// 3. Posted transactions have 2 balanced legs matching payer/payee.
	type txCheckRow struct {
		id, kind, status, payerAcc, payeeAcc string
		amount                               int64
	}
	txMap := make(map[string]txCheckRow)
	trows, err := db.QueryContext(ctx, `SELECT id, kind, status, payer_account_id, payee_account_id, amount
		FROM transactions WHERE network_id = ? ORDER BY id`, net.ID)
	if err != nil {
		return nil, err
	}
	for trows.Next() {
		var tr txCheckRow
		if err := trows.Scan(&tr.id, &tr.kind, &tr.status, &tr.payerAcc, &tr.payeeAcc, &tr.amount); err != nil {
			_ = trows.Close()
			return nil, err
		}
		txMap[tr.id] = tr
		posted := tr.status == "completed" || tr.status == "disputed" || tr.status == "reversed"
		legs := entriesByTx[tr.id]
		if posted {
			rep.PostedTxCount++
			if len(legs) != 2 {
				add("transaction %s has %d entries, want 2", tr.id, len(legs))
				continue
			}
			sum := new(big.Int).Add(big.NewInt(legs[0].amount), big.NewInt(legs[1].amount))
			if sum.Sign() != 0 {
				add("transaction %s entries sum to %s, want 0", tr.id, sum.String())
			}
			var payerOK, payeeOK bool
			for _, l := range legs {
				if l.accountID == tr.payerAcc && l.amount == -tr.amount {
					payerOK = true
				}
				if l.accountID == tr.payeeAcc && l.amount == tr.amount {
					payeeOK = true
				}
			}
			if !payerOK || !payeeOK {
				add("transaction %s entries do not match payer/payee legs", tr.id)
			}
		} else if len(legs) != 0 {
			add("unposted transaction %s (%s) has %d entries", tr.id, tr.status, len(legs))
		}
	}
	if err := trows.Err(); err != nil {
		_ = trows.Close()
		return nil, err
	}
	_ = trows.Close()

	// 4. Sponsorship donation debt-only bounds, linked tx, and causal cycle check.
	// Because sponsorship_donations is append-only, each row's settlement-time
	// tainted/points_awarded decision is checked against prior rows in (created_at, id)
	// order, while closed-window retroactive cycle legs are counted separately.
	sponsors, err := loadSponsorshipRows(ctx, db, net.ID)
	if err != nil {
		return nil, err
	}
	causalEdges := make(map[string]map[string]bool)
	spEdges := make(map[string]map[string]bool)
	spTotal := new(big.Int)
	econTxIDs := make([]string, 0)
	for _, s := range sponsors {
		rep.SponsorshipCount++
		spTotal.Add(spTotal, big.NewInt(s.amountMinor))
		if s.tainted {
			rep.SponsorshipTainted++
		}
		if s.sponsorMemberID == s.recipientMemberID {
			add("sponsorship %s is self-sponsorship", s.id)
		}
		if s.recipientDebtBefore <= 0 {
			add("sponsorship %s recipient_debt_before %d <= 0", s.id, s.recipientDebtBefore)
		}
		if s.amountMinor <= 0 || s.amountMinor > s.recipientDebtBefore {
			add("sponsorship %s amount %d exceeds debt_before %d", s.id, s.amountMinor, s.recipientDebtBefore)
		}
		wantAfter := -(s.recipientDebtBefore - s.amountMinor)
		if s.recipientBalanceAfter > 0 || s.recipientBalanceAfter != wantAfter {
			add("sponsorship %s recipient_balance_after %d != %d (must be <= 0)", s.id, s.recipientBalanceAfter, wantAfter)
		}
		if s.tainted && s.pointsAwarded != 0 {
			add("sponsorship %s is tainted yet points_awarded = %d", s.id, s.pointsAwarded)
		}
		if !s.anonymousPool && !s.tainted && s.pointsAwarded > 0 {
			if causalEdges[s.recipientMemberID][s.sponsorMemberID] {
				add("sponsorship %s completed a reciprocal pair yet is untainted with points %d", s.id, s.pointsAwarded)
			} else if hasDirectedPath(causalEdges, s.recipientMemberID, s.sponsorMemberID, defaultStructuralCycleLength-1) {
				add("sponsorship %s completed a circular ring yet is untainted with points %d", s.id, s.pointsAwarded)
			}
		}
		tr, ok := txMap[s.txID]
		if !ok {
			add("sponsorship %s references missing transaction %s", s.id, s.txID)
		} else {
			econTxIDs = append(econTxIDs, s.txID)
			if tr.status != "completed" {
				add("sponsorship %s transaction %s status %s != completed", s.id, s.txID, tr.status)
			}
			if tr.amount != s.amountMinor {
				add("sponsorship %s amount %d != transaction amount %d", s.id, s.amountMinor, tr.amount)
			}
			if sAcc, ok := accountByMember[s.sponsorMemberID]; !ok || tr.payerAcc != sAcc {
				add("sponsorship %s transaction %s payer account mismatch", s.id, s.txID)
			}
			if rAcc, ok := accountByMember[s.recipientMemberID]; !ok || tr.payeeAcc != rAcc {
				add("sponsorship %s transaction %s payee account mismatch", s.id, s.txID)
			}
		}
		if !s.anonymousPool {
			if causalEdges[s.sponsorMemberID] == nil {
				causalEdges[s.sponsorMemberID] = make(map[string]bool)
			}
			causalEdges[s.sponsorMemberID][s.recipientMemberID] = true
			if spEdges[s.sponsorMemberID] == nil {
				spEdges[s.sponsorMemberID] = make(map[string]bool)
			}
			spEdges[s.sponsorMemberID][s.recipientMemberID] = true
		}
	}
	if spTotal.IsInt64() {
		rep.SponsorshipTotalMinor = spTotal.Int64()
	} else {
		add("sponsorship total overflows int64: %s", spTotal.String())
	}
	for _, s := range sponsors {
		if !s.anonymousPool && (spEdges[s.recipientMemberID][s.sponsorMemberID] ||
			hasDirectedPath(spEdges, s.recipientMemberID, s.sponsorMemberID, defaultStructuralCycleLength-1)) {
			rep.SponsorshipCycleLegs++
		}
	}

	// 5. Promotional grant budget conservation & linked grant transactions.
	sysAccID := ""
	for _, a := range accounts {
		if a.IsSystem {
			sysAccID = a.ID
			break
		}
	}
	prows, err := db.QueryContext(ctx, `SELECT id, transaction_id, member_id, amount_minor,
		budget_before_minor, budget_after_minor, debt_only
		FROM promo_grant_ledger WHERE network_id = ? ORDER BY rowid`, net.ID)
	if err != nil {
		return nil, err
	}
	promoTotal := new(big.Int)
	var prevBudgetAfter int64
	hasPrevPromo := false
	for prows.Next() {
		var id, txID, memberID string
		var amt, before, after int64
		var debtOnly int
		if err := prows.Scan(&id, &txID, &memberID, &amt, &before, &after, &debtOnly); err != nil {
			_ = prows.Close()
			return nil, err
		}
		rep.PromoGrantCount++
		promoTotal.Add(promoTotal, big.NewInt(amt))
		if amt <= 0 || before < 0 || after < 0 || after != before-amt {
			add("promo grant %s invalid budget arithmetic (before=%d amount=%d after=%d)", id, before, amt, after)
		}
		if hasPrevPromo && before > prevBudgetAfter {
			// A top-up between grants is allowed (budget increased), so only flag
			// if before exceeds the currently configured budget_minor.
			if cfg.PromoBudgetMinor > 0 && before > cfg.PromoBudgetMinor {
				add("promo grant %s budget_before %d exceeds configured budget %d", id, before, cfg.PromoBudgetMinor)
			}
		}
		if hasPrevPromo && before < prevBudgetAfter {
			add("promo grant %s budget discontinuity (before=%d < previous after=%d)", id, before, prevBudgetAfter)
		}
		hasPrevPromo = true
		prevBudgetAfter = after

		tr, ok := txMap[txID]
		if !ok {
			add("promo grant %s references missing transaction %s", id, txID)
		} else {
			econTxIDs = append(econTxIDs, txID)
			if tr.kind != "grant" || tr.status != "completed" {
				add("promo grant %s transaction %s expected completed grant, got %s/%s", id, txID, tr.kind, tr.status)
			}
			if tr.amount != amt {
				add("promo grant %s amount %d != transaction amount %d", id, amt, tr.amount)
			}
			if sysAccID == "" || tr.payerAcc != sysAccID {
				add("promo grant %s transaction %s payer is not system account", id, txID)
			}
			if mAcc, ok := accountByMember[memberID]; !ok || tr.payeeAcc != mAcc {
				add("promo grant %s transaction %s payee account mismatch", id, txID)
			}
		}
	}
	if err := prows.Err(); err != nil {
		_ = prows.Close()
		return nil, err
	}
	_ = prows.Close()
	if promoTotal.IsInt64() {
		rep.PromoGrantSpentMinor = promoTotal.Int64()
		if rep.PromoGrantSpentMinor > cfg.PromoBudgetMinor {
			add("promo grants spent %d exceed configured promo_budget_minor %d", rep.PromoGrantSpentMinor, cfg.PromoBudgetMinor)
		} else {
			rep.PromoBudgetRemainMinor = cfg.PromoBudgetMinor - rep.PromoGrantSpentMinor
		}
	} else {
		add("promo grant total overflows int64: %s", promoTotal.String())
	}

	// 6. Verify posting_credit_checks witness exists for every econ debit entry.
	for _, txID := range econTxIDs {
		var entryID string
		var legacy int
		err := db.QueryRowContext(ctx, `SELECT e.id, COALESCE(w.legacy_unverified, -1)
			FROM entries e
			LEFT JOIN posting_credit_checks w ON w.entry_id = e.id
			WHERE e.network_id = ? AND e.tx_id = ? AND e.amount < 0`, net.ID, txID).Scan(&entryID, &legacy)
		if errors.Is(err, sql.ErrNoRows) {
			add("econ transaction %s missing negative debit entry", txID)
		} else if err != nil {
			return nil, err
		} else if legacy != 0 {
			add("econ transaction %s debit entry %s missing non-legacy posting_credit_checks witness", txID, entryID)
		} else {
			rep.WitnessedEconDebits++
		}
	}

	// 7. Audit hash chain & audit_heads integrity.
	auditCount, auditFindings, err := verifyNetworkAuditChain(ctx, db, net.ID)
	if err != nil {
		return nil, err
	}
	rep.AuditEvents = auditCount
	rep.Findings = append(rep.Findings, auditFindings...)

	rep.OK = len(rep.Findings) == 0
	return rep, nil
}

// ---------------------------------------------------------------------------
// Internal loaders and deterministic sorting helpers.
// ---------------------------------------------------------------------------

type accountWithReserved struct {
	accountRow
	reserved int64
}

func loadRawAccounts(ctx context.Context, q sqlQuerier, netID string) ([]accountRow, map[string]string, *big.Int, error) {
	rows, err := q.QueryContext(ctx, `SELECT id, network_id, COALESCE(member_id,''), is_system, balance,
		limit_override, limit_override_until
		FROM accounts WHERE network_id = ? ORDER BY id`, netID)
	if err != nil {
		return nil, nil, nil, err
	}
	defer func() { _ = rows.Close() }()

	var out []accountRow
	byMember := make(map[string]string)
	sum := new(big.Int)
	for rows.Next() {
		var a accountRow
		var isSys int
		var over, until sql.NullInt64
		if err := rows.Scan(&a.ID, &a.NetworkID, &a.MemberID, &isSys, &a.Balance, &over, &until); err != nil {
			return nil, nil, nil, err
		}
		a.IsSystem = isSys == 1
		if over.Valid {
			v := over.Int64
			a.LimitOverride = &v
		}
		if until.Valid {
			t := fromMS(until.Int64)
			a.LimitOverrideUntil = &t
		}
		sum.Add(sum, big.NewInt(a.Balance))
		if a.MemberID != "" {
			byMember[a.MemberID] = a.ID
		}
		out = append(out, a)
	}
	return out, byMember, sum, rows.Err()
}

func loadMembersAndAccounts(ctx context.Context, q sqlQuerier, netID string, now time.Time) ([]memberRec, map[string]memberRec, []accountWithReserved, *big.Int, error) {
	rawAccs, _, balSum, err := loadRawAccounts(ctx, q, netID)
	if err != nil {
		return nil, nil, nil, nil, err
	}
	accByMember := make(map[string]accountWithReserved, len(rawAccs))
	accs := make([]accountWithReserved, 0, len(rawAccs))
	for _, a := range rawAccs {
		res, err := reservedOutgoingMinor(ctx, q, netID, a.ID, now)
		if err != nil {
			return nil, nil, nil, nil, err
		}
		aw := accountWithReserved{accountRow: a, reserved: res}
		accs = append(accs, aw)
		if a.MemberID != "" {
			accByMember[a.MemberID] = aw
		}
	}

	rows, err := q.QueryContext(ctx, `SELECT id, status, default_flag, joined_at
		FROM members WHERE network_id = ? ORDER BY id`, netID)
	if err != nil {
		return nil, nil, nil, nil, err
	}
	defer func() { _ = rows.Close() }()

	var members []memberRec
	byID := make(map[string]memberRec)
	for rows.Next() {
		var m memberRec
		var def int
		var joined int64
		if err := rows.Scan(&m.id, &m.status, &def, &joined); err != nil {
			return nil, nil, nil, nil, err
		}
		m.defaultFlag = def == 1
		m.joinedAt = fromMS(joined)
		if a, ok := accByMember[m.id]; ok {
			m.accountID = a.ID
			m.balance = a.Balance
			m.limitOver = a.LimitOverride
			m.limitUntil = a.LimitOverrideUntil
			m.reserved = a.reserved
		}
		members = append(members, m)
		byID[m.id] = m
	}
	if err := rows.Err(); err != nil {
		return nil, nil, nil, nil, err
	}
	return members, byID, accs, balSum, nil
}

func exactEntriesSum(ctx context.Context, q sqlQuerier, netID string) (*big.Int, error) {
	rows, err := q.QueryContext(ctx, `SELECT amount FROM entries WHERE network_id = ?`, netID)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	sum := new(big.Int)
	val := new(big.Int)
	for rows.Next() {
		var amt int64
		if err := rows.Scan(&amt); err != nil {
			return nil, err
		}
		sum.Add(sum, val.SetInt64(amt))
	}
	return sum, rows.Err()
}

func loadListings(ctx context.Context, q sqlQuerier, netID string, origin time.Time) ([]econ.SettledActivityRecord, error) {
	rows, err := q.QueryContext(ctx, `SELECT id, member_id, created_at
		FROM listings WHERE network_id = ? ORDER BY created_at, id`, netID)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	var out []econ.SettledActivityRecord
	for rows.Next() {
		var id, memberID string
		var created int64
		if err := rows.Scan(&id, &memberID, &created); err != nil {
			return nil, err
		}
		out = append(out, econ.SettledActivityRecord{
			Kind:   econ.ActivityListing,
			Member: memberID,
			Item:   id,
			Day:    dayIndex(origin, fromMS(created)),
		})
	}
	return out, rows.Err()
}

func loadSettledTrades(ctx context.Context, q sqlQuerier, netID string) ([]tradeRec, error) {
	rows, err := q.QueryContext(ctx, `SELECT t.id, COALESCE(pa.member_id,''), COALESCE(pb.member_id,''),
		t.amount, COALESCE(t.listing_id,''), t.status, t.reversed_total, COALESCE(t.completed_at, t.proposed_at)
		FROM transactions t
		JOIN accounts pa ON pa.id = t.payer_account_id
		JOIN accounts pb ON pb.id = t.payee_account_id
		WHERE t.network_id = ? AND t.kind = 'trade' AND t.status IN ('completed','disputed','reversed')
		ORDER BY COALESCE(t.completed_at, t.proposed_at), t.id`, netID)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	var out []tradeRec
	for rows.Next() {
		var tr tradeRec
		var at int64
		if err := rows.Scan(&tr.id, &tr.payerMemberID, &tr.payeeMemberID, &tr.amount, &tr.listingID, &tr.status, &tr.reversedTotal, &at); err != nil {
			return nil, err
		}
		tr.txTime = fromMS(at)
		out = append(out, tr)
	}
	return out, rows.Err()
}

func loadDisputeSignals(ctx context.Context, q sqlQuerier, netID string) (map[string]bool, map[string]int64, error) {
	rows, err := q.QueryContext(ctx, `SELECT d.tx_id, d.opened_by, d.status, COALESCE(d.outcome,''),
		COALESCE(pa.member_id,''), COALESCE(pb.member_id,'')
		FROM disputes d
		JOIN transactions t ON t.id = d.tx_id AND t.network_id = d.network_id
		JOIN accounts pa ON pa.id = t.payer_account_id
		JOIN accounts pb ON pb.id = t.payee_account_id
		WHERE d.network_id = ? ORDER BY d.id`, netID)
	if err != nil {
		return nil, nil, err
	}
	defer func() { _ = rows.Close() }()
	disputedTx := make(map[string]bool)
	upheldAgainst := make(map[string]int64)
	for rows.Next() {
		var txID, openedBy, status, outcome, payer, payee string
		if err := rows.Scan(&txID, &openedBy, &status, &outcome, &payer, &payee); err != nil {
			return nil, nil, err
		}
		if status == "open" || status == "under_review" || status == "posting_pending" {
			disputedTx[txID] = true
		}
		if outcome == "upheld" || outcome == "partially_upheld" {
			disputedTx[txID] = true
			if openedBy == payer && payee != "" {
				upheldAgainst[payee]++
			} else if openedBy == payee && payer != "" {
				upheldAgainst[payer]++
			}
		}
	}
	return disputedTx, upheldAgainst, rows.Err()
}

func loadSponsorshipRows(ctx context.Context, q sqlQuerier, netID string) ([]sponsorshipRec, error) {
	rows, err := q.QueryContext(ctx, `SELECT id, transaction_id, sponsor_member_id, recipient_member_id,
		amount_minor, recipient_debt_before, recipient_balance_after, separation_bucket,
		anonymous_pool, tainted, taint_reason, points_awarded, created_at
		FROM sponsorship_donations WHERE network_id = ? ORDER BY created_at, id`, netID)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	var out []sponsorshipRec
	for rows.Next() {
		var s sponsorshipRec
		var pool, tainted int
		if err := rows.Scan(&s.id, &s.txID, &s.sponsorMemberID, &s.recipientMemberID,
			&s.amountMinor, &s.recipientDebtBefore, &s.recipientBalanceAfter, &s.separationBucket,
			&pool, &tainted, &s.taintReason, &s.pointsAwarded, &s.createdAt); err != nil {
			return nil, err
		}
		s.anonymousPool = pool == 1
		s.tainted = tainted == 1
		out = append(out, s)
	}
	return out, rows.Err()
}

func buildSponsorshipEvents(rows []sponsorshipRec, memberByID map[string]memberRec, trades []tradeRec, origin time.Time) ([]econ.SponsorshipEvent, error) {
	events := make([]econ.SponsorshipEvent, 0, len(rows))
	for _, s := range rows {
		deg, err := mapSQLToDegree(s.separationBucket)
		if err != nil {
			return nil, err
		}
		at := fromMS(s.createdAt)
		var settledTrades int64
		for _, tr := range trades {
			if tr.txTime.After(at) || tr.status != "completed" {
				continue
			}
			if tr.payerMemberID == s.sponsorMemberID || tr.payeeMemberID == s.sponsorMemberID {
				settledTrades++
			}
		}
		sponsorAge := int64(0)
		if m, ok := memberByID[s.sponsorMemberID]; ok {
			sponsorAge = int64(daysSince(m.joinedAt, at))
		}
		recipient := s.recipientMemberID
		if deg == econ.DegreeAnonymousPool {
			recipient = ""
		}
		events = append(events, econ.SponsorshipEvent{
			ID:                          s.id,
			Sponsor:                     s.sponsorMemberID,
			Recipient:                   recipient,
			AmountMinor:                 s.amountMinor,
			RecipientBalanceBeforeMinor: -s.recipientDebtBefore,
			SponsorAvailableMinor:       s.amountMinor,
			Degree:                      deg,
			SponsorSettledTrades:        settledTrades,
			SponsorAccountDays:          sponsorAge,
			WindowDay:                   dayIndex(origin, at),
		})
	}
	return events, nil
}

func verifyNetworkAuditChain(ctx context.Context, q sqlQuerier, netID string) (int, []string, error) {
	rows, err := q.QueryContext(ctx, `SELECT id, network_id, seq, occurred_at, actor_type, actor_id, action,
		target_type, target_id, request_id, idem_ref, summary_before, summary_after, reason, prev_hash, hash
		FROM audit_events WHERE network_id = ? ORDER BY seq`, netID)
	if err != nil {
		return 0, nil, err
	}
	defer func() { _ = rows.Close() }()

	var evs []*domain.AuditEvent
	for rows.Next() {
		var e domain.AuditEvent
		var at int64
		var actorType string
		if err := rows.Scan(&e.ID, &e.NetworkID, &e.Seq, &at, &actorType, &e.ActorID, &e.Action,
			&e.TargetType, &e.TargetID, &e.RequestID, &e.IdemRef, &e.SummaryBefore, &e.SummaryAfter,
			&e.Reason, &e.PrevHash, &e.Hash); err != nil {
			return 0, nil, err
		}
		e.OccurredAt = fromMS(at)
		e.ActorType = domain.ActorType(actorType)
		evs = append(evs, &e)
	}
	if err := rows.Err(); err != nil {
		return 0, nil, err
	}

	if len(evs) > 0 {
		srows, err := q.QueryContext(ctx, `SELECT audit_id, member_id FROM audit_subjects WHERE network_id = ? ORDER BY audit_id, member_id`, netID)
		if err != nil {
			return 0, nil, err
		}
		byID := make(map[string]*domain.AuditEvent, len(evs))
		for _, e := range evs {
			byID[e.ID] = e
		}
		for srows.Next() {
			var aid, mid string
			if err := srows.Scan(&aid, &mid); err != nil {
				_ = srows.Close()
				return 0, nil, err
			}
			if e, ok := byID[aid]; ok {
				e.SubjectIDs = append(e.SubjectIDs, mid)
			}
		}
		if err := srows.Err(); err != nil {
			_ = srows.Close()
			return 0, nil, err
		}
		_ = srows.Close()
	}

	var findings []string
	var after int64
	prev := ""
	for _, e := range evs {
		switch {
		case e.Seq != after+1:
			findings = append(findings, fmt.Sprintf("audit sequence gap before %d", e.Seq))
		case e.PrevHash != prev:
			findings = append(findings, fmt.Sprintf("audit event %d breaks the hash chain", e.Seq))
		case integrity.AuditHash(e) != e.Hash:
			findings = append(findings, fmt.Sprintf("audit event %d content does not match its hash", e.Seq))
		}
		after, prev = e.Seq, e.Hash
	}

	var headSeq int64
	var headHash string
	err = q.QueryRowContext(ctx, `SELECT seq, hash FROM audit_heads WHERE network_id = ?`, netID).Scan(&headSeq, &headHash)
	if errors.Is(err, sql.ErrNoRows) {
		if after > 0 {
			findings = append(findings, fmt.Sprintf("audit head record missing (chain ends at %d)", after))
		}
	} else if err != nil {
		return 0, nil, err
	} else if headSeq != after || headHash != prev {
		findings = append(findings, fmt.Sprintf("audit chain ends at %d but audit_heads records %d", after, headSeq))
	}
	return len(evs), findings, nil
}

func sortedStringKeys(m map[string]struct{}) []string {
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
