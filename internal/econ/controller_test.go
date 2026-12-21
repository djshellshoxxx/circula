package econ

import (
	"math"
	"math/rand/v2"
	"reflect"
	"testing"
)

func onePolicy(t *testing.T, mut func(*Policy)) Policy {
	t.Helper()
	p := Policy{Version: 1, Tuning: DefaultTuning(), Categories: []Category{{
		ID: "participation", TargetBP: 7000, Direction: RaiseBelowTarget, GainBP: 2000,
		LowerBP: 5000, UpperBP: 20000, Guardrails: []string{"budget", "disputes"},
	}}}
	if mut != nil {
		mut(&p)
	}
	if err := p.Validate(); err != nil {
		t.Fatalf("test policy invalid: %v", err)
	}
	return p
}

func snap(day string, v, cohort int64) Snapshot {
	return Snapshot{WindowEnd: day, Observed: map[string]Observation{"participation": {ValueBP: v, Cohort: cohort}}}
}

// The worked example of the design: weight 10000, target 7000, observed 4000,
// gain 2000 gives a raw rise of 600, capped at 500.
func TestStepWorkedExampleCapsTheRise(t *testing.T) {
	p := onePolicy(t, func(p *Policy) { p.Tuning.MinWindows = 1 })
	st, _ := NewState(p)
	c, err := Step(p, st, snap("2026-12-01", 4000, 50))
	if err != nil {
		t.Fatal(err)
	}
	got := c.Changes[0]
	if got.PriorBP != 10000 || got.NextBP != 10500 || got.DeltaBP != 500 || got.Reason != ReasonMoved {
		t.Fatalf("got %+v", got)
	}
}

func TestStepIsPureAndReplaysIdentically(t *testing.T) {
	p := onePolicy(t, func(p *Policy) { p.Tuning.MinWindows = 1 })
	st, _ := NewState(p)
	before := st.clone()
	a, err := Step(p, st, snap("2026-12-01", 4000, 50))
	if err != nil {
		t.Fatal(err)
	}
	b, _ := Step(p, st, snap("2026-12-01", 4000, 50))
	if !reflect.DeepEqual(a, b) || a.InputHash != b.InputHash {
		t.Fatal("same inputs gave different candidates")
	}
	if !reflect.DeepEqual(st, before) {
		t.Fatal("Step changed the prior state")
	}
	other, _ := Step(p, st, snap("2026-12-01", 4001, 50))
	if other.InputHash == a.InputHash {
		t.Fatal("different observation, same input hash")
	}
}

func TestStepFreezesOnMissingOrThinData(t *testing.T) {
	p := onePolicy(t, func(p *Policy) { p.Tuning.MinWindows = 1 })
	st, _ := NewState(p)
	miss, _ := Step(p, st, Snapshot{WindowEnd: "2026-12-01"})
	if c := miss.Changes[0]; c.Reason != ReasonMissing || c.DeltaBP != 0 {
		t.Fatalf("missing: %+v", c)
	}
	if !reflect.DeepEqual(miss.Next, st) {
		t.Fatal("missing data must leave the memory untouched")
	}
	thin, _ := Step(p, st, snap("2026-12-01", 1000, p.Tuning.MinCohort-1))
	if c := thin.Changes[0]; c.Reason != ReasonSmallCohort || c.DeltaBP != 0 {
		t.Fatalf("thin: %+v", c)
	}
}

func TestStepWarmupThenMoves(t *testing.T) {
	p := onePolicy(t, nil)
	st, _ := NewState(p)
	for i := 1; i <= p.Tuning.MinWindows; i++ {
		c, err := Step(p, st, snap("2026-12-01", 4000, 50))
		if err != nil {
			t.Fatal(err)
		}
		want := ReasonWarmup
		if i == p.Tuning.MinWindows {
			want = ReasonMoved
		}
		if c.Changes[0].Reason != want {
			t.Fatalf("window %d: %s, want %s", i, c.Changes[0].Reason, want)
		}
		st = c.Next
	}
	if st.Categories["participation"].WeightBP != 10500 {
		t.Fatalf("weight %d", st.Categories["participation"].WeightBP)
	}
}

func TestStepDirectionAndDeadband(t *testing.T) {
	p := onePolicy(t, func(p *Policy) {
		p.Tuning.MinWindows = 1
		p.Categories[0].Direction = RaiseAboveTarget
	})
	st, _ := NewState(p)
	// Observed above target with RaiseAboveTarget raises the weight.
	up, _ := Step(p, st, snap("2026-12-01", 9000, 50))
	if up.Changes[0].DeltaBP <= 0 {
		t.Fatalf("up: %+v", up.Changes[0])
	}
	// Observed below target lowers it.
	down, _ := Step(p, st, snap("2026-12-01", 1000, 50))
	if down.Changes[0].DeltaBP >= 0 {
		t.Fatalf("down: %+v", down.Changes[0])
	}
	// Inside the deadband nothing moves.
	held, _ := Step(p, st, snap("2026-12-01", 7000+p.Tuning.DeadbandBP-1, 50))
	if c := held.Changes[0]; c.DeltaBP != 0 || c.Reason != ReasonHeld {
		t.Fatalf("held: %+v", c)
	}
}

func TestGuardrailAndPauseBlockRisesButNotFalls(t *testing.T) {
	p := onePolicy(t, func(p *Policy) { p.Tuning.MinWindows = 1 })
	st, _ := NewState(p)
	rise := snap("2026-12-01", 4000, 50)
	rise.Breached = map[string]bool{"disputes": true}
	c, _ := Step(p, st, rise)
	if ch := c.Changes[0]; ch.DeltaBP != 0 || ch.Reason != ReasonGuardrail {
		t.Fatalf("breach: %+v", ch)
	}
	paused := snap("2026-12-01", 4000, 50)
	paused.Paused = true
	c, _ = Step(p, st, paused)
	if ch := c.Changes[0]; ch.DeltaBP != 0 || ch.Reason != ReasonGuardrail {
		t.Fatalf("pause: %+v", ch)
	}
	fall := snap("2026-12-01", 9800, 50) // above target: error negative
	fall.Breached = map[string]bool{"budget": true}
	fall.Paused = true
	c, _ = Step(p, st, fall)
	if c.Changes[0].DeltaBP >= 0 {
		t.Fatalf("a breach or pause must still allow a fall: %+v", c.Changes[0])
	}
	// A guardrail that is not breached, or is false, does nothing.
	ok := snap("2026-12-01", 4000, 50)
	ok.Breached = map[string]bool{"budget": false, "unrelated": true}
	c, _ = Step(p, st, ok)
	if c.Changes[0].DeltaBP != 500 {
		t.Fatalf("clear guardrails: %+v", c.Changes[0])
	}
}

func TestStepRefusesStaleOrBrokenInput(t *testing.T) {
	p := onePolicy(t, nil)
	st, _ := NewState(p)
	stale := st.clone()
	stale.PolicyVersion++
	if _, err := Step(p, stale, snap("d", 1, 50)); err != ErrStalePolicy {
		t.Fatalf("stale: %v", err)
	}
	if _, err := Step(p, st, Snapshot{}); err != ErrSnapshot {
		t.Fatalf("no window: %v", err)
	}
	if _, err := Step(p, st, snap("d", -1, 50)); err != ErrSnapshot {
		t.Fatalf("negative: %v", err)
	}
	if _, err := Step(p, st, snap("d", MaxObservedBP+1, 50)); err != ErrSnapshot {
		t.Fatalf("huge: %v", err)
	}
	out := st.clone()
	out.Categories["participation"] = CategoryState{WeightBP: p.Categories[0].UpperBP + 1}
	if _, err := Step(p, out, snap("d", 1, 50)); err != ErrState {
		t.Fatalf("out of bounds: %v", err)
	}
	if _, err := Step(p, State{PolicyVersion: 1}, snap("d", 1, 50)); err != ErrState {
		t.Fatalf("missing category: %v", err)
	}
}

func TestPolicyValidateRejects(t *testing.T) {
	bad := map[string]func(*Policy){
		"no categories":                 func(p *Policy) { p.Categories = nil },
		"duplicate id":                  func(p *Policy) { p.Categories = append(p.Categories, p.Categories[0]) },
		"unsorted":                      func(p *Policy) { c := p.Categories[0]; c.ID = "a"; p.Categories = append(p.Categories, c) },
		"empty id":                      func(p *Policy) { p.Categories[0].ID = "" },
		"bad direction":                 func(p *Policy) { p.Categories[0].Direction = 0 },
		"lower above upper":             func(p *Policy) { p.Categories[0].LowerBP = 30000 },
		"zero lower":                    func(p *Policy) { p.Categories[0].LowerBP = 0 },
		"weight too small to ever move": func(p *Policy) { p.Categories[0].LowerBP = 19 }, // 19*500/10000 truncates to 0
		"upper over hard":               func(p *Policy) { p.Categories[0].UpperBP = HardMaxWeightBP + 1 },
		"negative gain":                 func(p *Policy) { p.Categories[0].GainBP = -1 },
		"gain over limit":               func(p *Policy) { p.Categories[0].GainBP = MaxGainBP + 1 },
		"negative target":               func(p *Policy) { p.Categories[0].TargetBP = -1 },
		"step cap over 1":               func(p *Policy) { p.Tuning.StepCapBP = BPScale + 1 },
		"alpha zero":                    func(p *Policy) { p.Tuning.AlphaNum = 0 },
		"alpha over one":                func(p *Policy) { p.Tuning.AlphaNum = 16 },
		"no warmup":                     func(p *Policy) { p.Tuning.MinWindows = 0 },
		"no cohort floor":               func(p *Policy) { p.Tuning.MinCohort = 0 },
		"empty guardrail":               func(p *Policy) { p.Categories[0].Guardrails = []string{""} },
	}
	for name, mut := range bad {
		p := Policy{Version: 1, Tuning: DefaultTuning(), Categories: []Category{{ID: "participation", TargetBP: 7000, Direction: RaiseBelowTarget, GainBP: 2000, LowerBP: 5000, UpperBP: 20000}}}
		mut(&p)
		if err := p.Validate(); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
}

// checkInvariants asserts what every candidate must satisfy.
func checkInvariants(t *testing.T, p Policy, prev State, in Snapshot, c Candidate) {
	t.Helper()
	for i, ch := range c.Changes {
		cat := p.Categories[i]
		if ch.NextBP < cat.LowerBP || ch.NextBP > cat.UpperBP {
			t.Fatalf("%s: weight %d outside [%d,%d]", ch.ID, ch.NextBP, cat.LowerBP, cat.UpperBP)
		}
		if ch.NextBP-ch.PriorBP != ch.DeltaBP {
			t.Fatalf("%s: delta does not match weights", ch.ID)
		}
		maxStep := ch.PriorBP * p.Tuning.StepCapBP / BPScale
		if abs64(ch.DeltaBP) > maxStep {
			t.Fatalf("%s: step %d over cap %d", ch.ID, ch.DeltaBP, maxStep)
		}
		if ch.DeltaBP > 0 && (in.Paused || breached(cat, in)) {
			t.Fatalf("%s: rose under pause or breach", ch.ID)
		}
		if ch.Reason == ReasonMissing || ch.Reason == ReasonSmallCohort || ch.Reason == ReasonWarmup {
			if ch.DeltaBP != 0 {
				t.Fatalf("%s: frozen category moved", ch.ID)
			}
		}
		if c.Next.Categories[ch.ID].WeightBP != ch.NextBP {
			t.Fatalf("%s: next state disagrees with change", ch.ID)
		}
	}
}

// Negative acceptance example of the design: alternate extreme observations
// for 365 days. Weights stay bounded, steps stay capped, and the oscillation
// signal fires so that the service can pause.
func TestAlternatingExtremesStayBoundedForAYear(t *testing.T) {
	p := onePolicy(t, func(p *Policy) { p.Tuning.MinWindows = 1; p.Tuning.AlphaNum = 15 }) // alpha 1: no smoothing
	st, _ := NewState(p)
	var deltas []int64
	for day := 0; day < 365; day++ {
		v := int64(0)
		if day%2 == 1 {
			v = MaxObservedBP
		}
		in := snap("d"+string(rune('a'+day%26)), v, 50)
		c, err := Step(p, st, in)
		if err != nil {
			t.Fatal(err)
		}
		checkInvariants(t, p, st, in, c)
		deltas = append(deltas, c.Changes[0].DeltaBP)
		st = c.Next
	}
	if !Oscillating(deltas, 10) {
		t.Fatal("365 alternating windows were not flagged as oscillation")
	}
	if Oscillating(deltas[:3], 10) || Oscillating(nil, 1) || Oscillating(deltas, 0) {
		t.Fatal("oscillation flag is too eager")
	}
}

// Seeded random walks over a multi-category policy.
func TestRandomWalksKeepEveryInvariant(t *testing.T) {
	p := Policy{Version: 7, Tuning: DefaultTuning(), Categories: []Category{
		{ID: "a", TargetBP: 5000, Direction: RaiseBelowTarget, GainBP: 50000, LowerBP: 5000, UpperBP: 20000, Guardrails: []string{"x"}},
		{ID: "b", TargetBP: 300, Direction: RaiseAboveTarget, GainBP: 10000, LowerBP: 20, UpperBP: 50000},
		{ID: "c", TargetBP: 0, Direction: RaiseBelowTarget, GainBP: 0, LowerBP: 10000, UpperBP: 10000},
	}}
	if err := p.Validate(); err != nil {
		t.Fatal(err)
	}
	r := rand.New(rand.NewPCG(1, 2))
	for run := 0; run < 50; run++ {
		st, _ := NewState(p)
		for day := 0; day < 400; day++ {
			in := Snapshot{WindowEnd: "w", Observed: map[string]Observation{}, Breached: map[string]bool{}, Paused: r.IntN(40) == 0}
			for _, c := range p.Categories {
				if r.IntN(10) != 0 {
					in.Observed[c.ID] = Observation{ValueBP: r.Int64N(MaxObservedBP + 1), Cohort: r.Int64N(60)}
				}
			}
			in.Breached["x"] = r.IntN(5) == 0
			c, err := Step(p, st, in)
			if err != nil {
				t.Fatal(err)
			}
			checkInvariants(t, p, st, in, c)
			st = c.Next
		}
	}
}

func TestZeroGainIsTheStaticBaseline(t *testing.T) {
	p := onePolicy(t, func(p *Policy) { p.Tuning.MinWindows = 1; p.Categories[0].GainBP = 0 })
	st, _ := NewState(p)
	for i := 0; i < 100; i++ {
		c, _ := Step(p, st, snap("d", int64(i*100), 50))
		if c.Changes[0].DeltaBP != 0 {
			t.Fatalf("zero gain moved the weight: %+v", c.Changes[0])
		}
		st = c.Next
	}
	if st.Categories["participation"].WeightBP != BaselineWeightBP {
		t.Fatal("baseline lost")
	}
}

func FuzzStep(f *testing.F) {
	f.Add(int64(4000), int64(50), int64(10000), int64(7), true, false)
	f.Add(MaxObservedBP, int64(0), int64(math.MaxInt64), int64(0), false, true)
	f.Fuzz(func(t *testing.T, value, cohort, prior, windows int64, breach, pause bool) {
		p := Policy{Version: 1, Tuning: DefaultTuning(), Categories: []Category{{
			ID: "participation", TargetBP: 7000, Direction: RaiseBelowTarget, GainBP: MaxGainBP,
			LowerBP: 5000, UpperBP: 20000, Guardrails: []string{"g"},
		}}}
		st := State{PolicyVersion: 1, Categories: map[string]CategoryState{"participation": {
			WeightBP: clamp(prior, 5000, 20000), PrevErrorBP: clamp(value, -MaxObservedBP, MaxObservedBP),
			HasPrev: windows%2 == 0, Windows: int(clamp(windows, 0, 100)),
		}}}
		in := Snapshot{WindowEnd: "w", Observed: map[string]Observation{"participation": {ValueBP: value, Cohort: cohort}}, Breached: map[string]bool{"g": breach}, Paused: pause}
		c, err := Step(p, st, in)
		if err != nil {
			if value >= 0 && value <= MaxObservedBP && cohort >= 0 {
				t.Fatalf("valid input refused: %v", err)
			}
			return
		}
		checkInvariants(t, p, st, in, c)
	})
}

// A policy edited under a reused version number must not look like the same run.
func TestInputHashCoversThePolicyContent(t *testing.T) {
	p := onePolicy(t, nil)
	st, _ := NewState(p)
	in := snap("2026-12-01", 4000, 50)
	base := InputHash(p, st, in)
	for name, mut := range map[string]func(*Policy){
		"target":    func(p *Policy) { p.Categories[0].TargetBP = 1000 },
		"gain":      func(p *Policy) { p.Categories[0].GainBP = 1 },
		"bounds":    func(p *Policy) { p.Categories[0].UpperBP = 19000 },
		"direction": func(p *Policy) { p.Categories[0].Direction = RaiseAboveTarget },
		"guardrail": func(p *Policy) { p.Categories[0].Guardrails = []string{"budget"} },
		"step cap":  func(p *Policy) { p.Tuning.StepCapBP = 400 },
		"deadband":  func(p *Policy) { p.Tuning.DeadbandBP = 100 },
		"alpha":     func(p *Policy) { p.Tuning.AlphaNum = 3 },
		"warmup":    func(p *Policy) { p.Tuning.MinWindows = 3 },
		"cohort":    func(p *Policy) { p.Tuning.MinCohort = 10 },
	} {
		q := onePolicy(t, mut) // same Version
		if InputHash(q, st, in) == base {
			t.Errorf("%s: changed policy, same input hash", name)
		}
	}
}

// A move that rounds to nothing is reported as held, not as a move.
func TestZeroMoveIsReportedAsHeld(t *testing.T) {
	p := onePolicy(t, func(p *Policy) { p.Tuning.MinWindows = 1; p.Categories[0].GainBP = 1 })
	st, _ := NewState(p)
	c, _ := Step(p, st, snap("d", 4000, 50)) // 1 * 3000 / 10000 truncates to 0
	if ch := c.Changes[0]; ch.DeltaBP != 0 || ch.Reason != ReasonHeld {
		t.Fatalf("%+v", ch)
	}
}
