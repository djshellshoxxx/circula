// Package sim is the offline economic simulator of the proposed incentive
// engine (draft SIM design). It runs synthetic agents against an in-memory
// ledger model with the same pure controller and reward arithmetic as
// internal/econ. It never touches a database, the clock or real member data,
// and its output is a pure function of the scenario: equal scenarios give
// byte-equal reports.
//
// A simulation shows how a policy behaves under stated assumptions. It does
// not show that the policy works for real members, and it must never be the
// only reason to activate one.
package sim

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math/big"
	"sort"

	"github.com/djshellshoxxx/circula/internal/econ"
)

// Faults that tests inject to prove the invariant checks can fail.
const (
	FaultNone          = ""
	FaultSkipCreditLeg = "skip-credit-leg" // a posting loses its credit leg
	FaultDoubleReward  = "double-reward"   // a reward is posted outside the budget
)

// Scenario is the versioned input. Money is int64 minor units, ratios are
// basis points.
type Scenario struct {
	Version int    `json:"version"` // 1
	Name    string `json:"name"`
	Seed    uint64 `json:"seed"`

	Members int `json:"members"`
	Days    int `json:"days"`

	// Population: ColludingBP of the members form rings of RingSize that pass
	// the same amount around once a day. The rest are honest.
	ColludingBP int64 `json:"colluding_bp"`
	RingSize    int   `json:"ring_size"`
	ChurnBP     int64 `json:"churn_bp"` // honest members leaving per day

	TradeBPPerDay int64 `json:"trade_bp_per_day"` // honest proposal rate at weight 1.0
	TradeAmount   int64 `json:"trade_amount"`
	CreditLimit   int64 `json:"credit_limit"`

	// Rewards. The payee of a completed, eligible trade earns BaseReward scaled
	// by the active weight.
	BaseReward     int64 `json:"base_reward"`
	BudgetPerDay   int64 `json:"budget_per_day"`
	MemberDailyCap int64 `json:"member_daily_cap"`
	AbuseChecks    bool  `json:"abuse_checks"`
	// MinCounterparties: 0 or 1 turns the maturity rule off; 2 defers rewards to a
	// member with fewer than two distinct counterparties. Larger values are
	// refused because only two are tracked.
	MinCounterparties int `json:"min_counterparties"`
	PairLimit         int `json:"pair_limit"` // rewarded trades per pair per 30-day window

	// Controller.
	Adaptive              bool  `json:"adaptive"`
	TargetParticipationBP int64 `json:"target_participation_bp"`
	GainBP                int64 `json:"gain_bp"`

	Fault string `json:"fault,omitempty"`
}

// Limits keep a scenario file from asking for unbounded work.
const (
	MaxMembers   = 100000
	MaxDays      = 3650
	maxFileBytes = 1 << 20
	windowDays   = 30
	// maxMoney keeps every sum of members, days and amounts inside int64. Products
	// with basis points are formed with wide arithmetic (see topDecileShare).
	maxMoney int64 = 1 << 40
)

// ErrScenario means a scenario is invalid.
var ErrScenario = errors.New("sim: invalid scenario")

// ErrFaultNotFired means the scenario asked for an injected fault that the run
// never reached, so a clean report would prove nothing.
var ErrFaultNotFired = errors.New("sim: requested fault was never injected")

// Validate checks every field.
func (s Scenario) Validate() error {
	switch {
	case s.Version != 1,
		s.Members < 20 || s.Members > MaxMembers,
		s.Days < 1 || s.Days > MaxDays,
		s.ColludingBP < 0 || s.ColludingBP > econ.BPScale,
		s.ChurnBP < 0 || s.ChurnBP > econ.BPScale,
		s.TradeBPPerDay < 0 || s.TradeBPPerDay > econ.BPScale,
		s.TradeAmount <= 0, s.TradeAmount > maxMoney, s.CreditLimit < 0, s.CreditLimit > maxMoney,
		s.BaseReward < 0, s.BaseReward > maxMoney, s.BudgetPerDay < 0, s.BudgetPerDay > maxMoney,
		s.MemberDailyCap < 0, s.MemberDailyCap > maxMoney,
		s.MinCounterparties < 0, s.MinCounterparties > 2, s.PairLimit < 0,
		s.TargetParticipationBP < 0 || s.TargetParticipationBP > econ.MaxObservedBP,
		s.GainBP < 0 || s.GainBP > econ.MaxGainBP,
		s.Fault != FaultNone && s.Fault != FaultSkipCreditLeg && s.Fault != FaultDoubleReward:
		return ErrScenario
	}
	if s.ColludingBP > 0 && (s.RingSize < 3 || s.RingSize > s.Members) {
		return ErrScenario
	}
	return nil
}

// Hash is the SHA-256 of the canonical JSON of the scenario.
func (s Scenario) Hash() string {
	b, _ := json.Marshal(s) // plain struct of scalars: cannot fail
	h := sha256.Sum256(b)
	return hex.EncodeToString(h[:])
}

// LoadScenario reads one JSON scenario. Unknown fields, any data after the
// object and files over 1 MiB are refused. encoding/json still accepts
// duplicate keys (the last wins) and matches field names without regard to case.
func LoadScenario(r io.Reader) (Scenario, error) {
	data, err := io.ReadAll(io.LimitReader(r, maxFileBytes+1))
	if err != nil || len(data) > maxFileBytes {
		return Scenario{}, ErrScenario
	}
	var s Scenario
	dec := json.NewDecoder(bytesReader(data))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&s); err != nil {
		return Scenario{}, fmt.Errorf("%w: %v", ErrScenario, err)
	}
	if _, err := dec.Token(); err != io.EOF {
		return Scenario{}, ErrScenario
	}
	if err := s.Validate(); err != nil {
		return Scenario{}, err
	}
	return s, nil
}

// Report is the deterministic result. It holds no wall-clock timing.
type Report struct {
	ScenarioHash string   `json:"scenario_hash"`
	Seed         uint64   `json:"seed"`
	Adaptive     bool     `json:"adaptive"`
	Days         int      `json:"days"`
	Violations   []string `json:"violations"`

	CompletedTrades   int64 `json:"completed_trades"`
	CountedTrades     int64 `json:"counted_trades"` // completed, not flagged as circular
	RefusedTrades     int64 `json:"refused_trades"`
	MinMemberBalance  int64 `json:"min_member_balance"`
	GrossRewards      int64 `json:"gross_rewards"`
	HonestRewards     int64 `json:"honest_rewards"`
	CollusionRewards  int64 `json:"collusion_rewards"`
	DeferredRewards   int64 `json:"deferred_rewards"` // trades held back by the abuse checks
	BudgetDenials     int64 `json:"budget_denials"`
	MaxDayRewards     int64 `json:"max_day_rewards"`
	WeightMinBP       int64 `json:"weight_min_bp"`
	WeightMaxBP       int64 `json:"weight_max_bp"`
	WeightFinalBP     int64 `json:"weight_final_bp"`
	WeightChanges     int   `json:"weight_changes"`
	ActiveFinal       int   `json:"active_final"`
	RetentionBP       int64 `json:"retention_bp"`
	TopDecileRewardBP int64 `json:"top_decile_reward_bp"`
}

// OK reports a run without invariant violations.
func (r Report) OK() bool { return len(r.Violations) == 0 }

// JSON renders the report. Equal reports give equal bytes.
func (r Report) JSON() []byte {
	b, _ := json.MarshalIndent(r, "", "  ")
	return append(b, '\n')
}

// ledger is the model of the real ledger: a system account at index 0 and one
// account per member. net is maintained leg by leg, independently of the
// balances, so a posting that loses a leg shows as a non-zero net.
type ledger struct {
	bal []int64
	net int64
}

func (l *ledger) post(from, to int, amount int64, skipCredit bool) error {
	d, err := checkedSub(l.bal[from], amount)
	if err != nil {
		return err
	}
	l.bal[from] = d
	l.net -= amount
	if skipCredit {
		return nil
	}
	c, err := checkedAdd(l.bal[to], amount)
	if err != nil {
		return err
	}
	l.bal[to] = c
	l.net += amount
	return nil
}

func (l *ledger) sum() (int64, error) {
	var t int64
	for _, b := range l.bal {
		var err error
		if t, err = checkedAdd(t, b); err != nil {
			return 0, err
		}
	}
	return t, nil
}

type agent struct {
	ring     int // ring id, or -1 for an honest member
	next     int // account index of the next ring member, 0 when none
	active   bool
	cp1, cp2 int // first two distinct counterparties (account index), 0 = none
}

// Run executes the scenario. It returns an error only for an invalid scenario
// or controller failure; invariant violations are reported in the Report.
func Run(s Scenario) (Report, error) {
	if err := s.Validate(); err != nil {
		return Report{}, err
	}
	n := s.Members
	rep := Report{ScenarioHash: s.Hash(), Seed: s.Seed, Adaptive: s.Adaptive, Days: s.Days, Violations: []string{}}

	// Population: the first colluding members go into rings, in index order.
	ag := make([]agent, n+1) // index 0 is the system account
	colluding := int(int64(n) * s.ColludingBP / econ.BPScale)
	if colluding < s.RingSize {
		colluding = 0
	}
	colluding -= colluding % max(s.RingSize, 1)
	for i := 1; i <= n; i++ {
		ag[i] = agent{ring: -1, active: true}
	}
	for i := 1; i <= colluding; i++ {
		r := (i - 1) / s.RingSize
		ag[i].ring = r
		ag[i].next = i + 1
		if i%s.RingSize == 0 {
			ag[i].next = i - s.RingSize + 1
		}
	}

	led := &ledger{bal: make([]int64, n+1)}
	rewarded := make([]int64, n+1) // gross rewards per account
	today := make([]int64, n+1)

	policy := econ.Policy{Version: 1, Tuning: econ.DefaultTuning(), Categories: []econ.Category{{
		ID: "participation", TargetBP: s.TargetParticipationBP, Direction: econ.RaiseBelowTarget, GainBP: s.GainBP,
		LowerBP: 5000, UpperBP: 20000, Guardrails: []string{"abuse", "budget"},
	}}}
	state, err := econ.NewState(policy)
	if err != nil {
		return Report{}, err
	}
	weight := func() int64 { return state.Categories["participation"].WeightBP }
	rep.WeightMinBP, rep.WeightMaxBP = weight(), weight()

	pair := pairHistory{} // unordered pair -> days of its trades in the last 30 days
	activeCount := n
	violate := func(day, seq int, format string, a ...any) {
		if len(rep.Violations) < 20 {
			rep.Violations = append(rep.Violations, fmt.Sprintf("day=%d seq=%d seed=%d: %s", day, seq, s.Seed, fmt.Sprintf(format, a...)))
		}
	}
	faultFired := false

	for day := 0; day < s.Days; day++ {
		if day%windowDays == 0 {
			pair.sweep(day)
		}
		for i := range today {
			today[i] = 0
		}
		budget := econ.Budget{Limit: s.BudgetPerDay}
		var dayCompleted, dayCounted, dayDeferred, dayRewards int64
		seq := 0

		for i := 1; i <= n; i++ {
			a := &ag[i]
			if !a.active {
				continue
			}
			seq++
			payee := 0
			if a.ring >= 0 {
				payee = a.next
			} else {
				if rnd(s.Seed, day, i, 1)%uint64(econ.BPScale) < uint64(s.ChurnBP) { //nolint:gosec // G115: Validate keeps ChurnBP in 0..10000
					a.active = false
					activeCount--
					continue
				}
				eff := s.TradeBPPerDay * weight() / econ.BPScale
				if eff > econ.BPScale {
					eff = econ.BPScale
				}
				if rnd(s.Seed, day, i, 2)%uint64(econ.BPScale) >= uint64(eff) {
					continue
				}
				payee = 1 + int(rnd(s.Seed, day, i, 3)%uint64(n)) //nolint:gosec // G115: Validate keeps n in 20..MaxMembers
				if payee == i || ag[payee].ring >= 0 {
					continue // no matching partner
				}
			}
			if !ag[payee].active {
				continue
			}
			// The payer may not go below minus the credit limit.
			if led.bal[i]-s.TradeAmount < -s.CreditLimit {
				rep.RefusedTrades++
				continue
			}
			skip := s.Fault == FaultSkipCreditLeg && !faultFired && rep.CompletedTrades == 50
			if skip {
				faultFired = true
			}
			if err := led.post(i, payee, s.TradeAmount, skip); err != nil {
				return Report{}, err
			}
			rep.CompletedTrades++
			dayCompleted++
			rep.MinMemberBalance = min(rep.MinMemberBalance, led.bal[i])
			if led.net != 0 {
				violate(day, seq, "trade left ledger net %d", led.net)
			}

			// Counterparty history of both sides, for the maturity rule.
			noteCounterparty(&ag[i], payee)
			noteCounterparty(&ag[payee], i)
			lo, hi := i, payee
			if lo > hi {
				lo, hi = hi, lo
			}
			key := uint64(lo)<<32 | uint64(hi)
			recent := pair.record(key, day)

			deferred := false
			if s.AbuseChecks {
				mature := ag[payee].cp2 != 0 || s.MinCounterparties <= 1
				if !mature || recent > s.PairLimit {
					deferred = true
				}
			}
			if deferred {
				rep.DeferredRewards++
				dayDeferred++
				continue
			}
			dayCounted++

			memberLeft := s.MemberDailyCap - today[payee]
			res, err := econ.ComputeReward(econ.RewardInput{
				Base: s.BaseReward, WeightBP: weight(), PrivacyBP: econ.BPScale, QualityBP: econ.BPScale,
				MemberRemaining: memberLeft, CategoryRemaining: 1<<62 - 1, BudgetRemaining: budget.Remaining(),
			})
			if err != nil {
				return Report{}, err
			}
			if res.Denied() {
				if res.Binding == econ.CapBudget && res.Uncapped > 0 {
					rep.BudgetDenials++
				}
				continue
			}
			amount := res.Amount
			if s.Fault == FaultDoubleReward && !faultFired {
				faultFired = true
				amount += s.BudgetPerDay // posted outside the budget
			} else {
				if err := budget.Reserve(amount); err != nil {
					violate(day, seq, "reservation refused after cap check: %v", err)
					continue
				}
				if err := budget.Settle(amount); err != nil {
					return Report{}, err
				}
			}
			if err := led.post(0, payee, amount, false); err != nil {
				return Report{}, err
			}
			if led.net != 0 {
				violate(day, seq, "reward left ledger net %d", led.net)
			}
			today[payee] += amount
			rewarded[payee] += amount
			dayRewards += amount
			rep.GrossRewards += amount
			if ag[payee].ring >= 0 {
				rep.CollusionRewards += amount
			} else {
				rep.HonestRewards += amount
			}
		}

		if dayRewards > rep.MaxDayRewards {
			rep.MaxDayRewards = dayRewards
		}
		if dayRewards > s.BudgetPerDay {
			violate(day, seq, "day rewards %d exceed budget %d", dayRewards, s.BudgetPerDay)
		}
		if sum, err := led.sum(); err != nil {
			return Report{}, err
		} else if sum != 0 || led.net != 0 {
			violate(day, seq, "ledger sums to %d (net %d), want 0", sum, led.net)
		}
		rep.CountedTrades += dayCounted

		if s.Adaptive {
			snap := econ.Snapshot{WindowEnd: fmt.Sprintf("day-%04d", day), Observed: map[string]econ.Observation{}, Breached: map[string]bool{}}
			if activeCount > 0 {
				snap.Observed["participation"] = econ.Observation{ValueBP: dayCounted * econ.BPScale / int64(activeCount), Cohort: int64(activeCount)}
			}
			snap.Breached["budget"] = budget.Spent*10 >= s.BudgetPerDay*9 && s.BudgetPerDay > 0
			snap.Breached["abuse"] = dayCompleted > 0 && dayDeferred*10 >= dayCompleted*3
			cand, err := econ.Step(policy, state, snap)
			if err != nil {
				return Report{}, err
			}
			if cand.Changes[0].DeltaBP != 0 {
				rep.WeightChanges++
			}
			state = cand.Next
		}
		w := weight()
		rep.WeightMinBP, rep.WeightMaxBP = min(rep.WeightMinBP, w), max(rep.WeightMaxBP, w)
	}

	if s.Fault != FaultNone && !faultFired {
		return Report{}, ErrFaultNotFired
	}
	rep.WeightFinalBP = weight()
	rep.ActiveFinal = activeCount
	rep.RetentionBP = int64(activeCount) * econ.BPScale / int64(n)
	rep.TopDecileRewardBP = topDecileShare(rewarded[1:], rep.GrossRewards)
	return rep, nil
}

// pairHistory remembers, per unordered pair, the days of its recent trades. A
// rolling window matters: a calendar window that resets lets a ring farm
// rewards again at every boundary (found by this simulator).
type pairHistory map[uint64][]int32

// record adds a trade on day and returns how many trades the pair made in the
// 30 days ending that day, this one included.
func (p pairHistory) record(key uint64, day int) int {
	ds := p[key]
	k := 0
	for _, d := range ds {
		if int(d) > day-windowDays {
			ds[k] = d
			k++
		}
	}
	ds = append(ds[:k], int32(day)) //nolint:gosec // G115: day < MaxDays
	p[key] = ds
	return len(ds)
}

// sweep drops pairs with no trade in the last 30 days. Which keys go does not
// depend on map order, so runs stay deterministic.
func (p pairHistory) sweep(day int) {
	for k, ds := range p {
		if len(ds) == 0 || int(ds[len(ds)-1]) <= day-windowDays {
			delete(p, k)
		}
	}
}

func noteCounterparty(a *agent, other int) {
	switch {
	case a.cp1 == 0:
		a.cp1 = other
	case a.cp1 != other && a.cp2 == 0:
		a.cp2 = other
	}
}

// topDecileShare is the share, in basis points, of all rewards held by the
// top tenth of members.
func topDecileShare(per []int64, total int64) int64 {
	if total <= 0 || len(per) == 0 {
		return 0
	}
	c := append([]int64(nil), per...)
	sort.Slice(c, func(i, j int) bool { return c[i] > c[j] })
	top := new(big.Int)
	for _, v := range c[:max(len(c)/10, 1)] {
		top.Add(top, big.NewInt(v))
	}
	top.Mul(top, big.NewInt(econ.BPScale))
	top.Quo(top, big.NewInt(total))
	return top.Int64() // top <= total, so the share is at most 10000
}

// rnd is a counter-based generator (SplitMix64 over seed, day, agent and
// purpose). A draw depends only on those four values, so paired runs that
// differ in policy still see the same random world.
func rnd(seed uint64, day, agent int, purpose uint64) uint64 {
	x := seed + 0x9e3779b97f4a7c15*(uint64(day)+1)         //nolint:gosec // G115: day and agent are non-negative loop indexes
	x = splitmix(x ^ (uint64(agent)+1)*0xbf58476d1ce4e5b9) //nolint:gosec // G115: see above
	return splitmix(x + purpose*0x94d049bb133111eb)
}

func splitmix(x uint64) uint64 {
	x += 0x9e3779b97f4a7c15
	x = (x ^ (x >> 30)) * 0xbf58476d1ce4e5b9
	x = (x ^ (x >> 27)) * 0x94d049bb133111eb
	return x ^ (x >> 31)
}
