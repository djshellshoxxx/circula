package econ

import (
	"encoding/binary"
	"reflect"
	"strconv"
	"testing"
)

// These inputs are both accepted, including their non-printable category IDs
// and breached-signal names. In v2 the second category's bytes could instead
// be read as the first input's breached-name trailer.
func TestInputHashCategoryBoundaryRegression(t *testing.T) {
	p := Policy{
		Version: 1,
		Tuning:  Tuning{StepCapBP: 500, AlphaNum: 1, AlphaDen: 1, MinWindows: 1, MinCohort: 1},
		Categories: []Category{{
			ID: "\x00", Direction: RaiseBelowTarget, LowerBP: 20, UpperBP: 20,
		}},
	}
	q := p
	q.Categories = append([]Category(nil), p.Categories...)
	q.Categories = append(q.Categories, Category{
		ID: "\x00\x00", TargetBP: 655360, Direction: RaiseBelowTarget, GainBP: 88,
		LowerBP: 20, UpperBP: 20,
	})
	var tail [88]byte
	for i, word := range [...]uint64{20, 20, 0, 20, 0, 0, 0, 0, 0, 0, 0} {
		binary.BigEndian.PutUint64(tail[i*8:], word)
	}
	pInput := Snapshot{WindowEnd: "d", Breached: map[string]bool{
		"\x00\x00\x00\x00\x00\x00\x00\x00\x00\x01": true,
		string(tail[:]): true,
	}}
	qInput := Snapshot{WindowEnd: "d"}
	var candidates [2]Candidate
	for i, fixture := range []struct {
		policy Policy
		input  Snapshot
	}{{p, pInput}, {q, qInput}} {
		if err := fixture.policy.Validate(); err != nil {
			t.Fatalf("fixture %d policy refused: %v", i, err)
		}
		state, err := NewState(fixture.policy)
		if err != nil {
			t.Fatalf("fixture %d state refused: %v", i, err)
		}
		candidates[i], err = Step(fixture.policy, state, fixture.input)
		if err != nil {
			t.Fatalf("fixture %d Step refused: %v", i, err)
		}
		if len(candidates[i].Changes) != i+1 {
			t.Fatalf("fixture %d changes = %d, want %d", i, len(candidates[i].Changes), i+1)
		}
		for _, change := range candidates[i].Changes {
			if change.Reason != ReasonMissing {
				t.Fatalf("fixture %d reason = %q, want %q", i, change.Reason, ReasonMissing)
			}
		}
	}
	if candidates[0].InputHash == candidates[1].InputHash {
		t.Fatalf("accepted one-category and two-category runs share input hash %s", candidates[0].InputHash)
	}
}

func TestWarmupUpperBoundRegression(t *testing.T) {
	if strconv.IntSize < 64 {
		t.Skip("unsupported warmup above 2147483647 cannot be represented by a 32-bit int")
	}
	p := onePolicy(t, nil)
	state, err := NewState(p)
	if err != nil {
		t.Fatal(err)
	}
	// Convert a variable so this source also compiles for 32-bit targets.
	tooMany := int64(2147483648)
	p.Tuning.MinWindows = int(tooMany)
	if err := p.Validate(); err != ErrPolicy {
		t.Errorf("MinWindows %d: Validate error = %v, want %v", p.Tuning.MinWindows, err, ErrPolicy)
	}
	if _, err := NewState(p); err != ErrPolicy {
		t.Errorf("MinWindows %d: NewState error = %v, want %v", p.Tuning.MinWindows, err, ErrPolicy)
	}
	state.Categories["participation"] = CategoryState{WeightBP: BaselineWeightBP, Windows: 2147483647}
	if candidate, err := Step(p, state, snap("d", 4000, 50)); err != ErrPolicy {
		t.Errorf("MinWindows %d: Step error = %v, want %v; changes = %+v", p.Tuning.MinWindows, err, ErrPolicy, candidate.Changes)
	}
}

func TestWarmupMaximumSupportedBoundary(t *testing.T) {
	p := onePolicy(t, func(p *Policy) { p.Tuning.MinWindows = 2147483647 })
	state, err := NewState(p)
	if err != nil {
		t.Fatal(err)
	}
	state.Categories["participation"] = CategoryState{WeightBP: BaselineWeightBP, Windows: 2147483646}
	for i := 0; i < 2; i++ {
		candidate, err := Step(p, state, snap("d", 4000, 50))
		if err != nil {
			t.Fatalf("boundary step %d: %v", i, err)
		}
		if got := candidate.Next.Categories["participation"].Windows; got != 2147483647 {
			t.Fatalf("boundary step %d windows = %d, want 2147483647", i, got)
		}
		if change := candidate.Changes[0]; change.Reason != ReasonMoved || change.DeltaBP <= 0 {
			t.Fatalf("boundary step %d must finish warmup and move: %+v", i, change)
		}
		state = candidate.Next
	}
}

func TestInputHashMapOrderAndReplayControls(t *testing.T) {
	p := onePolicy(t, func(p *Policy) {
		p.Tuning.MinWindows = 1
		other := p.Categories[0]
		other.ID = "z"
		p.Categories = append(p.Categories, other)
	})
	state, err := NewState(p)
	if err != nil {
		t.Fatal(err)
	}
	reordered := State{PolicyVersion: state.PolicyVersion, Categories: make(map[string]CategoryState)}
	reordered.Categories["z"] = state.Categories["z"]
	reordered.Categories["participation"] = state.Categories["participation"]
	first := Snapshot{WindowEnd: "d", Observed: make(map[string]Observation), Breached: make(map[string]bool)}
	first.Observed["participation"] = Observation{ValueBP: 4000, Cohort: 50}
	first.Observed["z"] = Observation{ValueBP: 5000, Cohort: 60}
	first.Breached["budget"] = true
	first.Breached["disputes"] = true
	second := Snapshot{WindowEnd: "d", Observed: make(map[string]Observation), Breached: make(map[string]bool)}
	second.Observed["z"] = first.Observed["z"]
	second.Observed["participation"] = first.Observed["participation"]
	second.Breached["disputes"] = true
	second.Breached["budget"] = true
	before := state.clone()
	a, err := Step(p, state, first)
	if err != nil {
		t.Fatal(err)
	}
	b, err := Step(p, reordered, second)
	if err != nil {
		t.Fatal(err)
	}
	replay, err := Step(p, state, first)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(a, b) || !reflect.DeepEqual(a, replay) {
		t.Fatal("map insertion order or identical retry changed the candidate")
	}
	if !reflect.DeepEqual(state, before) {
		t.Fatal("Step changed the prior state")
	}
}
