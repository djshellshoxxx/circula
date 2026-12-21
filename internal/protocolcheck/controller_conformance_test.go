package protocolcheck

import (
	"reflect"
	"strconv"
	"testing"

	"github.com/djshellshoxxx/circula/internal/econ"
)

type controllerTuningJSON struct {
	StepCapBP  int64 `json:"step_cap_bp"`
	DeadbandBP int64 `json:"deadband_bp"`
	AlphaNum   int64 `json:"alpha_num"`
	AlphaDen   int64 `json:"alpha_den"`
	MinWindows int   `json:"min_windows"`
	MinCohort  int64 `json:"min_cohort"`
}

type controllerCategoryJSON struct {
	ID         string   `json:"id"`
	TargetBP   int64    `json:"target_bp"`
	Direction  int8     `json:"direction"`
	GainBP     int64    `json:"gain_bp"`
	LowerBP    int64    `json:"lower_bp"`
	UpperBP    int64    `json:"upper_bp"`
	Guardrails []string `json:"guardrails"`
}

type controllerPolicyJSON struct {
	Version    string                   `json:"version"`
	Tuning     controllerTuningJSON     `json:"tuning"`
	Categories []controllerCategoryJSON `json:"categories"`
}

type controllerStateJSON struct {
	PolicyVersion string                        `json:"policy_version"`
	Categories    map[string]econ.CategoryState `json:"categories"`
}

type controllerChangeJSON struct {
	ID       string `json:"id"`
	PriorBP  int64  `json:"prior_bp"`
	NextBP   int64  `json:"next_bp"`
	DeltaBP  int64  `json:"delta_bp"`
	Reason   string `json:"reason"`
	SmoothBP int64  `json:"smoothed_error_bp"`
}

type controllerVectorsDoc struct {
	Policy  controllerPolicyJSON `json:"policy"`
	Prior   controllerStateJSON  `json:"prior"`
	Vectors []struct {
		ID       string        `json:"id"`
		Snapshot econ.Snapshot `json:"snapshot"`
		Expected struct {
			InputHash string               `json:"input_hash"`
			Change    controllerChangeJSON `json:"change"`
			Next      controllerStateJSON  `json:"next"`
		} `json:"expected"`
	} `json:"vectors"`
}

type controllerMultiVectorsDoc struct {
	Policy  controllerPolicyJSON `json:"policy"`
	Prior   controllerStateJSON  `json:"prior"`
	Vectors []struct {
		ID       string        `json:"id"`
		Snapshot econ.Snapshot `json:"snapshot"`
		Expected struct {
			InputHash string                 `json:"input_hash"`
			Changes   []controllerChangeJSON `json:"changes"`
			Next      controllerStateJSON    `json:"next"`
		} `json:"expected"`
	} `json:"vectors"`
}

func parseUint64Field(t *testing.T, label, s string) uint64 {
	t.Helper()
	v, err := strconv.ParseUint(s, 10, 64)
	if err != nil {
		t.Fatalf("parse %s %q: %v", label, s, err)
	}
	return v
}

func toEconPolicy(t *testing.T, p controllerPolicyJSON) econ.Policy {
	t.Helper()
	cats := make([]econ.Category, len(p.Categories))
	for i, c := range p.Categories {
		cats[i] = econ.Category{
			ID:         c.ID,
			TargetBP:   c.TargetBP,
			Direction:  econ.Direction(c.Direction),
			GainBP:     c.GainBP,
			LowerBP:    c.LowerBP,
			UpperBP:    c.UpperBP,
			Guardrails: append([]string(nil), c.Guardrails...),
		}
	}
	return econ.Policy{
		Version: parseUint64Field(t, "policy.version", p.Version),
		Tuning: econ.Tuning{
			StepCapBP:  p.Tuning.StepCapBP,
			DeadbandBP: p.Tuning.DeadbandBP,
			AlphaNum:   p.Tuning.AlphaNum,
			AlphaDen:   p.Tuning.AlphaDen,
			MinWindows: p.Tuning.MinWindows,
			MinCohort:  p.Tuning.MinCohort,
		},
		Categories: cats,
	}
}

func toEconState(t *testing.T, s controllerStateJSON) econ.State {
	t.Helper()
	cats := make(map[string]econ.CategoryState, len(s.Categories))
	for k, v := range s.Categories {
		cats[k] = v
	}
	return econ.State{
		PolicyVersion: parseUint64Field(t, "state.policy_version", s.PolicyVersion),
		Categories:    cats,
	}
}

func toEconChanges(in []controllerChangeJSON) []econ.Change {
	out := make([]econ.Change, len(in))
	for i, c := range in {
		out[i] = econ.Change{
			ID:       c.ID,
			PriorBP:  c.PriorBP,
			NextBP:   c.NextBP,
			DeltaBP:  c.DeltaBP,
			Reason:   econ.Reason(c.Reason),
			SmoothBP: c.SmoothBP,
		}
	}
	return out
}

func verifyControllerCase(
	t *testing.T,
	name string,
	policy econ.Policy,
	prior econ.State,
	snap econ.Snapshot,
	wantHash string,
	wantChanges []econ.Change,
	wantNext econ.State,
) {
	t.Helper()
	priorSnapshot := toEconStateCopy(prior)

	cand, err := econ.Step(policy, prior, snap)
	if err != nil {
		t.Fatalf("%s: econ.Step failed: %v", name, err)
	}
	if !reflect.DeepEqual(prior, priorSnapshot) {
		t.Errorf("%s: econ.Step mutated prior state", name)
	}
	if cand.PolicyVersion != policy.Version {
		t.Errorf("%s: PolicyVersion = %d, want %d", name, cand.PolicyVersion, policy.Version)
	}
	if cand.WindowEnd != snap.WindowEnd {
		t.Errorf("%s: WindowEnd = %q, want %q", name, cand.WindowEnd, snap.WindowEnd)
	}
	if cand.InputHash != wantHash {
		t.Errorf("%s: InputHash = %s, want %s", name, cand.InputHash, wantHash)
	}
	if direct := econ.InputHash(policy, prior, snap); direct != wantHash {
		t.Errorf("%s: econ.InputHash = %s, want %s", name, direct, wantHash)
	}
	if !reflect.DeepEqual(cand.Changes, wantChanges) {
		t.Errorf("%s: Changes = %+v, want %+v", name, cand.Changes, wantChanges)
	}
	if !reflect.DeepEqual(cand.Next, wantNext) {
		t.Errorf("%s: Next = %+v, want %+v", name, cand.Next, wantNext)
	}

	// Replay determinism check.
	cand2, err := econ.Step(policy, prior, snap)
	if err != nil {
		t.Fatalf("%s: replay econ.Step failed: %v", name, err)
	}
	if !reflect.DeepEqual(cand, cand2) {
		t.Errorf("%s: replay candidate mismatch", name)
	}
}

func toEconStateCopy(s econ.State) econ.State {
	cats := make(map[string]econ.CategoryState, len(s.Categories))
	for k, v := range s.Categories {
		cats[k] = v
	}
	return econ.State{PolicyVersion: s.PolicyVersion, Categories: cats}
}

func TestControllerConformance(t *testing.T) {
	var singleDoc controllerVectorsDoc
	loadProtocolJSON(t, "controller-vectors.json", &singleDoc)
	if len(singleDoc.Vectors) == 0 {
		t.Fatal("controller-vectors.json has no vectors")
	}

	singlePolicy := toEconPolicy(t, singleDoc.Policy)
	singlePrior := toEconState(t, singleDoc.Prior)
	for _, vec := range singleDoc.Vectors {
		t.Run("single/"+vec.ID, func(t *testing.T) {
			verifyControllerCase(
				t,
				vec.ID,
				singlePolicy,
				singlePrior,
				vec.Snapshot,
				vec.Expected.InputHash,
				toEconChanges([]controllerChangeJSON{vec.Expected.Change}),
				toEconState(t, vec.Expected.Next),
			)
		})
	}

	var multiDoc controllerMultiVectorsDoc
	loadProtocolJSON(t, "controller-multicategory-vectors.json", &multiDoc)
	if len(multiDoc.Vectors) == 0 {
		t.Fatal("controller-multicategory-vectors.json has no vectors")
	}

	multiPolicy := toEconPolicy(t, multiDoc.Policy)
	multiPrior := toEconState(t, multiDoc.Prior)
	for _, vec := range multiDoc.Vectors {
		t.Run("multicategory/"+vec.ID, func(t *testing.T) {
			verifyControllerCase(
				t,
				vec.ID,
				multiPolicy,
				multiPrior,
				vec.Snapshot,
				vec.Expected.InputHash,
				toEconChanges(vec.Expected.Changes),
				toEconState(t, vec.Expected.Next),
			)
		})
	}
}
