package econ

import (
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"sort"
)

// Hard platform limits. Governance bounds must lie inside them.
const (
	HardMaxWeightBP      int64 = 50000   // five times the baseline
	MaxObservedBP        int64 = 1000000 // ratios above 100x are data errors
	MaxGainBP            int64 = 50000
	BaselineWeightBP     int64 = 10000
	maxCategoryNameLn          = 64
	maxControllerWindows       = 2147483647 // existing saturation ceiling for qualifying windows
)

// Direction says which side of its target a metric needs more incentive.
type Direction int8

const (
	// RaiseBelowTarget raises the weight while the observation is under target.
	RaiseBelowTarget Direction = 1
	// RaiseAboveTarget raises the weight while the observation is over target.
	RaiseAboveTarget Direction = -1
)

// Tuning holds the smoothing and safety constants. The defaults are
// simulation candidates, not approved policy.
type Tuning struct {
	StepCapBP  int64 `json:"step_cap_bp"` // largest relative move per window
	DeadbandBP int64 `json:"deadband_bp"` // smoothed errors below this do nothing
	AlphaNum   int64 `json:"alpha_num"`   // EWMA weight of the newest error
	AlphaDen   int64 `json:"alpha_den"`
	MinWindows int   `json:"min_windows"` // complete windows before any move
	MinCohort  int64 `json:"min_cohort"`  // smaller samples are suppressed
}

// DefaultTuning returns the draft defaults: 500 bp step cap, 200 bp deadband,
// alpha 2/15, seven windows and a cohort floor of 20.
func DefaultTuning() Tuning {
	return Tuning{StepCapBP: 500, DeadbandBP: 200, AlphaNum: 2, AlphaDen: 15, MinWindows: 7, MinCohort: 20}
}

// Category is one governance-defined incentive with a primary metric.
type Category struct {
	ID        string    `json:"id"`
	TargetBP  int64     `json:"target_bp"`
	Direction Direction `json:"direction"`
	GainBP    int64     `json:"gain_bp"`
	LowerBP   int64     `json:"lower_bp"`
	UpperBP   int64     `json:"upper_bp"`
	// Guardrails are signal names; when any is breached the weight may only
	// hold or fall.
	Guardrails []string `json:"guardrails,omitempty"`
}

// Policy is one immutable, versioned controller configuration.
type Policy struct {
	Version    uint64     `json:"version"`
	Tuning     Tuning     `json:"tuning"`
	Categories []Category `json:"categories"` // strictly ascending by ID
}

// Errors returned by Validate and Step.
var (
	ErrPolicy      = errors.New("econ: invalid policy")
	ErrStalePolicy = errors.New("econ: state belongs to another policy version")
	ErrState       = errors.New("econ: invalid controller state")
	ErrSnapshot    = errors.New("econ: invalid snapshot")
)

// Validate checks every bound. A policy that fails must not be activated.
func (p Policy) Validate() error {
	t := p.Tuning
	if t.StepCapBP < 0 || t.StepCapBP > BPScale || t.DeadbandBP < 0 || t.DeadbandBP > MaxObservedBP ||
		t.AlphaNum < 1 || t.AlphaDen < t.AlphaNum || t.AlphaDen > 1000 ||
		t.MinWindows < 1 || t.MinWindows > maxControllerWindows || t.MinCohort < 1 {
		return ErrPolicy
	}
	prev := ""
	for i, c := range p.Categories {
		if c.ID == "" || len(c.ID) > maxCategoryNameLn || (i > 0 && c.ID <= prev) {
			return ErrPolicy
		}
		prev = c.ID
		if c.Direction != RaiseBelowTarget && c.Direction != RaiseAboveTarget {
			return ErrPolicy
		}
		if c.TargetBP < 0 || c.TargetBP > MaxObservedBP || c.GainBP < 0 || c.GainBP > MaxGainBP {
			return ErrPolicy
		}
		if c.LowerBP < 1 || c.LowerBP > c.UpperBP || c.UpperBP > HardMaxWeightBP {
			return ErrPolicy
		}
		// A step is weight*cap/10000 truncated: below this weight it is zero and
		// the category could never move.
		if t.StepCapBP > 0 && c.LowerBP < (BPScale+t.StepCapBP-1)/t.StepCapBP {
			return ErrPolicy
		}
		for _, g := range c.Guardrails {
			if g == "" {
				return ErrPolicy
			}
		}
	}
	if len(p.Categories) == 0 {
		return ErrPolicy
	}
	return nil
}

// CategoryState is the controller memory for one category.
type CategoryState struct {
	WeightBP    int64 `json:"weight_bp"`
	PrevErrorBP int64 `json:"prev_error_bp"`
	HasPrev     bool  `json:"has_prev"`
	Windows     int   `json:"windows"`
}

// State is the controller memory after the last accepted window.
type State struct {
	PolicyVersion uint64                   `json:"policy_version"`
	Categories    map[string]CategoryState `json:"categories"`
}

// NewState starts every category at the baseline weight, moved inside its bounds.
func NewState(p Policy) (State, error) {
	if err := p.Validate(); err != nil {
		return State{}, err
	}
	s := State{PolicyVersion: p.Version, Categories: make(map[string]CategoryState, len(p.Categories))}
	for _, c := range p.Categories {
		s.Categories[c.ID] = CategoryState{WeightBP: clamp(BaselineWeightBP, c.LowerBP, c.UpperBP)}
	}
	return s, nil
}

func (s State) clone() State {
	n := State{PolicyVersion: s.PolicyVersion, Categories: make(map[string]CategoryState, len(s.Categories))}
	for k, v := range s.Categories {
		n.Categories[k] = v
	}
	return n
}

// Observation is one closed window's aggregate for a category. A metric whose
// denominator is zero is simply absent from Snapshot.Observed.
type Observation struct {
	ValueBP int64 `json:"value_bp"`
	Cohort  int64 `json:"cohort"`
}

// Snapshot is the immutable input of one closed UTC window.
type Snapshot struct {
	WindowEnd string                 `json:"window_end"` // UTC date, for example 2026-12-11
	Observed  map[string]Observation `json:"observed"`
	Breached  map[string]bool        `json:"breached,omitempty"` // guardrail signal -> breached
	Paused    bool                   `json:"paused,omitempty"`   // emergency pause
}

// Reason explains one category's outcome.
type Reason string

// Outcomes of one category in one window.
const (
	ReasonMoved       Reason = "moved"
	ReasonHeld        Reason = "held_at_target"      // inside the deadband
	ReasonMissing     Reason = "frozen_missing"      // no observation
	ReasonSmallCohort Reason = "frozen_small_cohort" // sample below the floor
	ReasonWarmup      Reason = "frozen_warmup"       // fewer than MinWindows windows
	ReasonGuardrail   Reason = "increase_blocked"    // guardrail breach or pause stopped a rise
	ReasonBounded     Reason = "bounded"             // governance bound limited the move
)

// Change is the proposed move of one category.
type Change struct {
	ID       string `json:"id"`
	PriorBP  int64  `json:"prior_bp"`
	NextBP   int64  `json:"next_bp"`
	DeltaBP  int64  `json:"delta_bp"`
	Reason   Reason `json:"reason"`
	SmoothBP int64  `json:"smoothed_error_bp"`
}

// Candidate is the result of one window: proposed weights and the next state.
// It is a proposal. Activation is a separate, governed step, and a candidate
// never changes rewards already awarded.
type Candidate struct {
	PolicyVersion uint64   `json:"policy_version"`
	WindowEnd     string   `json:"window_end"`
	InputHash     string   `json:"input_hash"`
	Changes       []Change `json:"changes"`
	Next          State    `json:"next"`
}

// Step computes the candidate for one closed window. It is pure: equal inputs
// give an equal candidate and the same InputHash, so a retry after a crash
// returns the same run. prev is not modified.
func Step(p Policy, prev State, in Snapshot) (Candidate, error) {
	if err := p.Validate(); err != nil {
		return Candidate{}, err
	}
	if prev.PolicyVersion != p.Version {
		return Candidate{}, ErrStalePolicy
	}
	if len(prev.Categories) != len(p.Categories) {
		return Candidate{}, ErrState
	}
	if in.WindowEnd == "" {
		return Candidate{}, ErrSnapshot
	}
	for _, o := range in.Observed {
		if o.ValueBP < 0 || o.ValueBP > MaxObservedBP || o.Cohort < 0 {
			return Candidate{}, ErrSnapshot
		}
	}
	t := p.Tuning
	next := prev.clone()
	cand := Candidate{PolicyVersion: p.Version, WindowEnd: in.WindowEnd, InputHash: InputHash(p, prev, in)}
	for _, c := range p.Categories {
		cs, ok := prev.Categories[c.ID]
		if !ok || cs.WeightBP < c.LowerBP || cs.WeightBP > c.UpperBP || cs.Windows < 0 {
			return Candidate{}, ErrState
		}
		ch := Change{ID: c.ID, PriorBP: cs.WeightBP, NextBP: cs.WeightBP, Reason: ReasonMissing}
		obs, seen := in.Observed[c.ID]
		switch {
		case !seen:
			// Missing data freezes the weight and leaves the memory untouched.
		case obs.Cohort < t.MinCohort:
			ch.Reason = ReasonSmallCohort
		default:
			e := int64(c.Direction) * (c.TargetBP - obs.ValueBP) // |e| <= 2*MaxObservedBP
			smoothed := e
			if cs.HasPrev {
				// (alpha*e + (den-alpha)*prev) / den, truncated toward zero.
				a, err := mulDivTrunc(t.AlphaNum, e, 1)
				if err != nil {
					return Candidate{}, err
				}
				b, err := mulDivTrunc(t.AlphaDen-t.AlphaNum, cs.PrevErrorBP, 1)
				if err != nil {
					return Candidate{}, err
				}
				sum, err := addChecked(a, b)
				if err != nil {
					return Candidate{}, err
				}
				smoothed = sum / t.AlphaDen
			}
			cs.PrevErrorBP, cs.HasPrev = smoothed, true
			if cs.Windows < maxControllerWindows {
				cs.Windows++
			}
			ch.SmoothBP = smoothed
			if cs.Windows < t.MinWindows {
				ch.Reason = ReasonWarmup
				break
			}
			delta, err := mulDivTrunc(c.GainBP, smoothed, BPScale)
			if err != nil {
				return Candidate{}, err
			}
			maxStep, err := mulDivTrunc(cs.WeightBP, t.StepCapBP, BPScale)
			if err != nil {
				return Candidate{}, err
			}
			delta = clamp(delta, -maxStep, maxStep)
			ch.Reason = ReasonMoved
			if abs64(smoothed) < t.DeadbandBP {
				delta, ch.Reason = 0, ReasonHeld
			}
			if delta > 0 && (in.Paused || breached(c, in)) {
				delta, ch.Reason = 0, ReasonGuardrail
			}
			target, err := addChecked(cs.WeightBP, delta)
			if err != nil {
				return Candidate{}, err
			}
			bounded := clamp(target, c.LowerBP, c.UpperBP)
			if bounded != target {
				ch.Reason = ReasonBounded
			}
			ch.NextBP, ch.DeltaBP = bounded, bounded-cs.WeightBP
			if ch.DeltaBP == 0 && ch.Reason == ReasonMoved {
				ch.Reason = ReasonHeld // nothing changed: do not report a move
			}
			cs.WeightBP = bounded
		}
		next.Categories[c.ID] = cs
		cand.Changes = append(cand.Changes, ch)
	}
	cand.Next = next
	return cand, nil
}

func breached(c Category, in Snapshot) bool {
	for _, g := range c.Guardrails {
		if in.Breached[g] {
			return true
		}
	}
	return false
}

// InputHash is a SHA-256 over the policy (version, tuning and categories),
// prior state and snapshot in a canonical, length-prefixed order. Two runs with
// the same hash are the same run.
func InputHash(p Policy, prev State, in Snapshot) string {
	h := sha256.New()
	put := func(v int64) {
		var b [8]byte
		binary.BigEndian.PutUint64(b[:], uint64(v)) //nolint:gosec // G115: the two's-complement bit pattern is hashed on purpose
		h.Write(b[:])
	}
	str := func(s string) {
		put(int64(len(s)))
		h.Write([]byte(s))
	}
	flag := func(b bool) {
		if b {
			put(1)
		} else {
			put(0)
		}
	}
	str("econ.input.v3")
	put(int64(p.Version)) //nolint:gosec // G115: only the bit pattern is hashed; a wrapped version still hashes uniquely
	// The policy content is hashed too, so a changed policy under a reused
	// version number cannot pass as the same run.
	t := p.Tuning
	put(t.StepCapBP)
	put(t.DeadbandBP)
	put(t.AlphaNum)
	put(t.AlphaDen)
	put(int64(t.MinWindows))
	put(t.MinCohort)
	str(in.WindowEnd)
	flag(in.Paused)
	put(int64(len(p.Categories)))
	for _, c := range p.Categories {
		str(c.ID)
		put(c.TargetBP)
		put(int64(c.Direction))
		put(c.GainBP)
		put(c.LowerBP)
		put(c.UpperBP)
		put(int64(len(c.Guardrails)))
		for _, g := range c.Guardrails {
			str(g)
		}
		cs := prev.Categories[c.ID]
		put(cs.WeightBP)
		put(cs.PrevErrorBP)
		flag(cs.HasPrev)
		put(int64(cs.Windows))
		o, ok := in.Observed[c.ID]
		flag(ok)
		put(o.ValueBP)
		put(o.Cohort)
	}
	names := make([]string, 0, len(in.Breached))
	for k, v := range in.Breached {
		if v {
			names = append(names, k)
		}
	}
	sort.Strings(names)
	put(int64(len(names)))
	for _, n := range names {
		str(n)
	}
	return hex.EncodeToString(h.Sum(nil))
}

// Oscillating reports whether the recent non-zero weight changes alternate in
// sign at least maxFlips times, the signal that should pause the controller.
func Oscillating(deltas []int64, maxFlips int) bool {
	flips, last := 0, int64(0)
	for _, d := range deltas {
		if d == 0 {
			continue
		}
		if last != 0 && (d > 0) != (last > 0) {
			flips++
		}
		last = d
	}
	return maxFlips > 0 && flips >= maxFlips
}
