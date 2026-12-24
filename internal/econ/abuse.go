package econ

import (
	"errors"
	"fmt"
	"math/big"
	"sort"
)

// Deterministic artificial activity and manipulation detector (ABU-001 draft,
// NOT wired).
//
// Guarantees:
//   - Only defers or denies incentive/reward eligibility with deterministic,
//     explainable reason codes (minimal-disclosure coarse member reason plus
//     detailed reviewer codes). NEVER confiscates ordinary balances or bans members.
//   - Uses ledger-shaped trade attributes only: never device fingerprints, IP
//     addresses, or private social graph disclosure.
//   - Pure integer arithmetic (no floats, wall clock, randomness, I/O, or
//     project imports) and causal rolling-window replay safety.
//   - No default policy thresholds exist; AbusePolicy must be supplied explicitly.

// MaxAbuseCycleLength bounds BFS ring search depth to avoid unbounded work
// (implementation safety limit, not approved policy).
const MaxAbuseCycleLength int = 10

// ErrAbusePolicy is the sentinel for an invalid AbusePolicy or minTradeMinor.
var ErrAbusePolicy = errors.New("econ: invalid abuse policy")

// ErrInvalidTrade is the sentinel for a malformed TradeSample or listing count.
var ErrInvalidTrade = errors.New("econ: invalid trade sample")

// AbusePolicyError names the abuse policy field that failed validation.
type AbusePolicyError struct {
	Field  string
	Reason string
}

func (e *AbusePolicyError) Error() string {
	return fmt.Sprintf("econ: abuse policy: %s %s", e.Field, e.Reason)
}

// Unwrap lets errors.Is(err, ErrAbusePolicy) match.
func (e *AbusePolicyError) Unwrap() error { return ErrAbusePolicy }

// AbusePolicy holds owner-supplied thresholds for trade reward eligibility
// checks. Validate enforces structural bounds only and supplies no defaults.
type AbusePolicy struct {
	Version                   string
	RollingWindowDays         int
	MinAccountAgeDays         int
	MinDistinctCounterparties int
	MaxPairTradesPerWindow    int
	WashAmountToleranceBP     int64
	MaxCycleLength            int
	MaxDustSplitTradesPerDay  int
	ListingSpamMinListings    int
	MaxInternalClusterRatioBP int64
	CohortMaxAgeDays          int
}

// Validate checks every field of AbusePolicy.
func (p AbusePolicy) Validate() error {
	bad := func(field, reason string) error {
		return &AbusePolicyError{Field: field, Reason: reason}
	}
	if p.Version == "" {
		return bad("Version", "is empty")
	}
	if p.RollingWindowDays < 1 || p.RollingWindowDays > MaxParticipationWindowDays {
		return bad("RollingWindowDays", "out of range")
	}
	if p.MinAccountAgeDays < 0 || p.MinAccountAgeDays > MaxParticipationWindowDays {
		return bad("MinAccountAgeDays", "out of range")
	}
	if p.MinDistinctCounterparties < 1 {
		return bad("MinDistinctCounterparties", "must be >= 1")
	}
	if p.MaxPairTradesPerWindow < 1 {
		return bad("MaxPairTradesPerWindow", "must be >= 1")
	}
	if p.WashAmountToleranceBP < 0 || p.WashAmountToleranceBP > BPScale {
		return bad("WashAmountToleranceBP", "must be in [0, BPScale]")
	}
	if p.MaxCycleLength < 2 || p.MaxCycleLength > MaxAbuseCycleLength {
		return bad("MaxCycleLength", "must be in [2, MaxAbuseCycleLength]")
	}
	if p.MaxDustSplitTradesPerDay < 1 {
		return bad("MaxDustSplitTradesPerDay", "must be >= 1")
	}
	if p.ListingSpamMinListings < 1 {
		return bad("ListingSpamMinListings", "must be >= 1")
	}
	if p.MaxInternalClusterRatioBP < 1 || p.MaxInternalClusterRatioBP > BPScale {
		return bad("MaxInternalClusterRatioBP", "must be in [1, BPScale]")
	}
	if p.CohortMaxAgeDays < 1 || p.CohortMaxAgeDays > MaxParticipationWindowDays {
		return bad("CohortMaxAgeDays", "out of range")
	}
	return nil
}

// TradeSample describes one trade using privacy-preserving ledger fields only.
type TradeSample struct {
	TxID                string
	Payer               string
	Payee               string
	AmountMinor         int64
	Day                 int
	Reversed            bool
	Disputed            bool
	PayerAccountAgeDays int
	PayeeAccountAgeDays int
	DuplicateOrReplayed bool
}

// EligibilityStatus is the reward/incentive eligibility outcome. Ordinary trade
// settlement and member balances are never blocked or confiscated by these values.
type EligibilityStatus string

const (
	EligibilityQualify EligibilityStatus = "qualify"
	EligibilityDefer   EligibilityStatus = "defer"
	EligibilityDeny    EligibilityStatus = "deny"
)

// AbuseReasonCode is a deterministic reviewer-facing evidence code.
type AbuseReasonCode string

const (
	ReasonDuplicateOrReplay     AbuseReasonCode = "duplicate_or_replay"
	ReasonSelfTrade             AbuseReasonCode = "self_trade"
	ReasonReversedOrDisputed    AbuseReasonCode = "reversed_or_disputed"
	ReasonBelowMinValue         AbuseReasonCode = "below_min_value"
	ReasonInsufficientMaturity  AbuseReasonCode = "insufficient_maturity"
	ReasonPairLimitExceeded     AbuseReasonCode = "pair_limit_exceeded"
	ReasonWashTradeReciprocity  AbuseReasonCode = "wash_trade_reciprocity"
	ReasonCircularRing          AbuseReasonCode = "circular_ring"
	ReasonDustSplitBurst        AbuseReasonCode = "dust_split_burst"
	ReasonListingSpamOnly       AbuseReasonCode = "listing_spam_only"
	ReasonSybilClusterIsolation AbuseReasonCode = "sybil_cluster_isolation"
)

// EligibilityDecision returns a minimal-disclosure member reason alongside
// deterministic reviewer evidence codes.
type EligibilityDecision struct {
	Status             EligibilityStatus
	CoarseMemberReason string
	ReviewerCodes      []AbuseReasonCode
	MatchedRingSize    int
	PairTradesInWindow int
}

// EvaluateTradeEligibility evaluates reward eligibility for target against
// rolling-window trades ending causally at target.Day (s.Day > target.Day - RollingWindowDays
// && s.Day <= target.Day). Rule evaluation order is fixed and deterministic:
//  1. Hard denies (duplicate/replay, self-trade, reversed/disputed, below minTradeMinor).
//  2. Explainable defers for reviewer release (insufficient maturity, pair limit,
//     wash-trade reciprocity, circular trading ring, dust-split burst, listing spam
//     without settled trades, Sybil closed newbie cluster isolation).
//  3. Otherwise EligibilityQualify.
func EvaluateTradeEligibility(
	p AbusePolicy,
	minTradeMinor int64,
	target TradeSample,
	window []TradeSample,
	memberListingCount int,
) (EligibilityDecision, error) {
	if err := p.Validate(); err != nil {
		return EligibilityDecision{}, err
	}
	if minTradeMinor < 1 {
		return EligibilityDecision{}, &AbusePolicyError{Field: "MinTradeMinor", Reason: "must be >= 1"}
	}
	if memberListingCount < 0 {
		return EligibilityDecision{}, fmt.Errorf("%w: memberListingCount must be >= 0", ErrInvalidTrade)
	}
	if err := validateTradeSample(target); err != nil {
		return EligibilityDecision{}, fmt.Errorf("%w: target: %v", ErrInvalidTrade, err)
	}
	for i, s := range window {
		if err := validateTradeSample(s); err != nil {
			return EligibilityDecision{}, fmt.Errorf("%w: window[%d]: %v", ErrInvalidTrade, i, err)
		}
	}

	// Phase 1: Hard denies.
	var denyCodes []AbuseReasonCode
	replayConflict := false
	for _, s := range window {
		if s.TxID == target.TxID && !sameTradeCore(s, target) {
			replayConflict = true
			break
		}
	}
	if target.DuplicateOrReplayed || replayConflict {
		denyCodes = append(denyCodes, ReasonDuplicateOrReplay)
	}
	if target.Payer == target.Payee {
		denyCodes = append(denyCodes, ReasonSelfTrade)
	}
	if target.Reversed || target.Disputed {
		denyCodes = append(denyCodes, ReasonReversedOrDisputed)
	}
	if target.AmountMinor < minTradeMinor {
		denyCodes = append(denyCodes, ReasonBelowMinValue)
	}
	if len(denyCodes) > 0 {
		return EligibilityDecision{
			Status:             EligibilityDeny,
			CoarseMemberReason: "ineligible",
			ReviewerCodes:      denyCodes,
		}, nil
	}

	// Phase 2: Causal rolling window deduplicated by TxID.
	active := buildActiveWindow(p.RollingWindowDays, minTradeMinor, target, window)

	// Phase 3: Explainable defers.
	var deferCodes []AbuseReasonCode
	matchedRingSize := 0

	// 3a. Insufficient maturity: account age on both parties, and distinct
	// counterparties of the reward recipient (target.Payee), matching sim.go.
	payeePartners := map[string]struct{}{target.Payer: {}}
	payeePriorSettled := 0
	for _, s := range active {
		if s.Payee == target.Payee {
			payeePartners[s.Payer] = struct{}{}
			payeePriorSettled++
		} else if s.Payer == target.Payee {
			payeePartners[s.Payee] = struct{}{}
			payeePriorSettled++
		}
	}
	if target.PayerAccountAgeDays < p.MinAccountAgeDays ||
		target.PayeeAccountAgeDays < p.MinAccountAgeDays ||
		len(payeePartners) < p.MinDistinctCounterparties {
		deferCodes = append(deferCodes, ReasonInsufficientMaturity)
	}

	// 3b. Unordered pair frequency limit within rolling window.
	pairCount := 1
	for _, s := range active {
		if sameUnorderedPair(s.Payer, s.Payee, target.Payer, target.Payee) {
			pairCount++
		}
	}
	if pairCount > p.MaxPairTradesPerWindow {
		deferCodes = append(deferCodes, ReasonPairLimitExceeded)
	}

	// 3c. Wash-trade reciprocity (2-cycle ping-pong with conserved amount).
	washDetected := false
	for _, s := range active {
		if s.Payer == target.Payee && s.Payee == target.Payer &&
			withinAmountTolerance(s.AmountMinor, target.AmountMinor, p.WashAmountToleranceBP) {
			washDetected = true
			break
		}
	}
	if washDetected {
		deferCodes = append(deferCodes, ReasonWashTradeReciprocity)
		matchedRingSize = 2
	}

	// 3d. Circular trading rings of length 3..MaxCycleLength with conserved amounts.
	if p.MaxCycleLength >= 3 {
		if ringSize := findShortestConservedRing(active, target, p.MaxCycleLength, p.WashAmountToleranceBP); ringSize >= 3 {
			deferCodes = append(deferCodes, ReasonCircularRing)
			if matchedRingSize == 0 || ringSize < matchedRingSize {
				matchedRingSize = ringSize
			}
		}
	}

	// 3e. Dust-split burst: same payer sending > MaxDustSplitTradesPerDay trades
	// on target.Day inside the provisional [minTradeMinor, 2*minTradeMinor] band.
	if isNearMinValue(target.AmountMinor, minTradeMinor) {
		dustCount := 1
		for _, s := range active {
			if s.Payer == target.Payer && s.Day == target.Day && isNearMinValue(s.AmountMinor, minTradeMinor) {
				dustCount++
			}
		}
		if dustCount > p.MaxDustSplitTradesPerDay {
			deferCodes = append(deferCodes, ReasonDustSplitBurst)
		}
	}

	// 3f. Listing spam burst with zero prior settled trades for payee.
	if payeePriorSettled == 0 && memberListingCount >= p.ListingSpamMinListings {
		deferCodes = append(deferCodes, ReasonListingSpamOnly)
	}

	// 3g. Sybil closed newbie cluster isolation.
	if isIsolatedNewbieCluster(active, target, p.CohortMaxAgeDays, p.MaxInternalClusterRatioBP) {
		deferCodes = append(deferCodes, ReasonSybilClusterIsolation)
	}

	if len(deferCodes) > 0 {
		return EligibilityDecision{
			Status:             EligibilityDefer,
			CoarseMemberReason: "under_review",
			ReviewerCodes:      deferCodes,
			MatchedRingSize:    matchedRingSize,
			PairTradesInWindow: pairCount,
		}, nil
	}

	return EligibilityDecision{
		Status:             EligibilityQualify,
		CoarseMemberReason: "qualified",
		PairTradesInWindow: pairCount,
	}, nil
}

func validateTradeSample(s TradeSample) error {
	if s.TxID == "" {
		return errors.New("tx_id is empty")
	}
	if s.Payer == "" || s.Payee == "" {
		return errors.New("payer and payee must be non-empty")
	}
	if s.AmountMinor < 0 {
		return errors.New("amount must be >= 0")
	}
	if s.Day < 0 {
		return errors.New("day must be >= 0")
	}
	if s.PayerAccountAgeDays < 0 || s.PayeeAccountAgeDays < 0 {
		return errors.New("account age must be >= 0")
	}
	return nil
}

func sameTradeCore(a, b TradeSample) bool {
	return a.Payer == b.Payer && a.Payee == b.Payee && a.AmountMinor == b.AmountMinor && a.Day == b.Day
}

func sameUnorderedPair(a1, a2, b1, b2 string) bool {
	return (a1 == b1 && a2 == b2) || (a1 == b2 && a2 == b1)
}

func buildActiveWindow(windowDays int, minTradeMinor int64, target TradeSample, window []TradeSample) []TradeSample {
	minDay := target.Day - windowDays
	seenTx := map[string]struct{}{target.TxID: {}}
	active := make([]TradeSample, 0, len(window))
	for _, s := range window {
		if s.Day <= minDay || s.Day > target.Day {
			continue
		}
		if _, dup := seenTx[s.TxID]; dup {
			continue
		}
		if s.DuplicateOrReplayed || s.Reversed || s.Disputed || s.Payer == s.Payee || s.AmountMinor < minTradeMinor {
			continue
		}
		seenTx[s.TxID] = struct{}{}
		active = append(active, s)
	}
	return active
}

// withinAmountTolerance checks |a - b| * BPScale <= tolBP * max(a, b) with exact big.Int math.
func withinAmountTolerance(a, b, tolBP int64) bool {
	if a == b {
		return true
	}
	if a < 0 || b < 0 || tolBP <= 0 {
		return false
	}
	hi, lo := a, b
	if lo > hi {
		hi, lo = lo, hi
	}
	diff := new(big.Int).Sub(big.NewInt(hi), big.NewInt(lo))
	lhs := new(big.Int).Mul(diff, big.NewInt(BPScale))
	rhs := new(big.Int).Mul(big.NewInt(hi), big.NewInt(tolBP))
	return lhs.Cmp(rhs) <= 0
}

// isNearMinValue reports whether minTradeMinor <= amount <= 2*minTradeMinor
// without int64 overflow.
func isNearMinValue(amount, minTradeMinor int64) bool {
	if amount < minTradeMinor || minTradeMinor <= 0 {
		return false
	}
	limit := new(big.Int).Mul(big.NewInt(minTradeMinor), big.NewInt(2))
	return big.NewInt(amount).Cmp(limit) <= 0
}

// findShortestConservedRing searches for a shortest directed path from
// target.Payee back to target.Payer using 2..(maxCycleLen-1) edges in active
// whose amounts match target.AmountMinor within tolBP.
func findShortestConservedRing(active []TradeSample, target TradeSample, maxCycleLen int, tolBP int64) int {
	adjSet := make(map[string]map[string]struct{})
	for _, s := range active {
		if !withinAmountTolerance(s.AmountMinor, target.AmountMinor, tolBP) {
			continue
		}
		nbrs := adjSet[s.Payer]
		if nbrs == nil {
			nbrs = make(map[string]struct{})
			adjSet[s.Payer] = nbrs
		}
		nbrs[s.Payee] = struct{}{}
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

	type state struct {
		node  string
		depth int
	}
	start := target.Payee
	goal := target.Payer
	queue := []state{{node: start, depth: 0}}
	visited := map[string]bool{start: true}

	for len(queue) > 0 {
		cur := queue[0]
		queue = queue[1:]
		for _, next := range adj[cur.node] {
			if next == goal {
				if cur.depth >= 1 {
					return cur.depth + 2
				}
				// Depth 0 edge start->goal is a 2-cycle handled by wash-trade detection.
				continue
			}
			if !visited[next] && cur.depth+1 < maxCycleLen-1 {
				visited[next] = true
				queue = append(queue, state{node: next, depth: cur.depth + 1})
			}
		}
	}
	return 0
}

type accountAgeObservation struct {
	day int
	age int
}

// isIsolatedNewbieCluster builds the connected component of newly joined
// accounts (latest observed age <= cohortMaxAgeDays) reachable from target via
// newbie-to-newbie edges, and checks whether internal trade share reaches
// maxInternalRatioBP (requiring at least 2 accounts and 2 touching trades).
func isIsolatedNewbieCluster(active []TradeSample, target TradeSample, cohortMaxAgeDays int, maxInternalRatioBP int64) bool {
	ages := make(map[string]accountAgeObservation)
	recordAge := func(id string, day, age int) {
		prev, ok := ages[id]
		if !ok || day > prev.day || (day == prev.day && age > prev.age) {
			ages[id] = accountAgeObservation{day: day, age: age}
		}
	}
	for _, s := range active {
		recordAge(s.Payer, s.Day, s.PayerAccountAgeDays)
		recordAge(s.Payee, s.Day, s.PayeeAccountAgeDays)
	}
	recordAge(target.Payer, target.Day, target.PayerAccountAgeDays)
	recordAge(target.Payee, target.Day, target.PayeeAccountAgeDays)

	isNewbie := func(id string) bool {
		obs, ok := ages[id]
		return ok && obs.age <= cohortMaxAgeDays
	}
	if !isNewbie(target.Payer) || !isNewbie(target.Payee) {
		return false
	}

	all := make([]TradeSample, 0, len(active)+1)
	all = append(all, active...)
	all = append(all, target)

	adj := make(map[string][]string)
	for _, s := range all {
		if isNewbie(s.Payer) && isNewbie(s.Payee) {
			adj[s.Payer] = append(adj[s.Payer], s.Payee)
			adj[s.Payee] = append(adj[s.Payee], s.Payer)
		}
	}
	cluster := map[string]bool{target.Payer: true, target.Payee: true}
	queue := []string{target.Payer, target.Payee}
	for len(queue) > 0 {
		u := queue[0]
		queue = queue[1:]
		for _, v := range adj[u] {
			if !cluster[v] {
				cluster[v] = true
				queue = append(queue, v)
			}
		}
	}
	if len(cluster) < 2 {
		return false
	}

	var internal, total int64
	for _, s := range all {
		inPayer := cluster[s.Payer]
		inPayee := cluster[s.Payee]
		if inPayer || inPayee {
			total++
			if inPayer && inPayee {
				internal++
			}
		}
	}
	if total < 2 {
		return false
	}
	lhs := new(big.Int).Mul(big.NewInt(internal), big.NewInt(BPScale))
	rhs := new(big.Int).Mul(big.NewInt(total), big.NewInt(maxInternalRatioBP))
	return lhs.Cmp(rhs) >= 0
}
