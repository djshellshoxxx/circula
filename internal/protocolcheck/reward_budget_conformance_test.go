package protocolcheck

import (
	"encoding/json"
	"errors"
	"strconv"
	"testing"

	"github.com/djshellshoxxx/circula/internal/econ"
)

type rewardVectorsDoc struct {
	Vectors []struct {
		ID    string `json:"id"`
		Input struct {
			Base              string `json:"base"`
			WeightBP          int64  `json:"weight_bp"`
			PrivacyBP         int64  `json:"privacy_bp"`
			QualityBP         int64  `json:"quality_bp"`
			MemberRemaining   string `json:"member_remaining"`
			CategoryRemaining string `json:"category_remaining"`
			BudgetRemaining   string `json:"budget_remaining"`
		} `json:"input"`
		Expected struct {
			Uncapped string `json:"uncapped"`
			Amount   string `json:"amount"`
			Binding  string `json:"binding"`
			Error    string `json:"error"`
		} `json:"expected"`
	} `json:"vectors"`
}

type budgetTracesDoc struct {
	Traces []struct {
		ID      string            `json:"id"`
		Initial [3]string         `json:"initial"`
		Steps   []json.RawMessage `json:"steps"`
	} `json:"traces"`
}

func parseInt64Field(t *testing.T, label, s string) int64 {
	t.Helper()
	v, err := strconv.ParseInt(s, 10, 64)
	if err != nil {
		t.Fatalf("parse %s %q: %v", label, s, err)
	}
	return v
}

func verifyRewardVectorsFile(t *testing.T, filename string) {
	t.Helper()
	var doc rewardVectorsDoc
	loadProtocolJSON(t, filename, &doc)
	if len(doc.Vectors) == 0 {
		t.Fatalf("%s has no vectors", filename)
	}

	for _, vec := range doc.Vectors {
		t.Run(filename+"/"+vec.ID, func(t *testing.T) {
			in := econ.RewardInput{
				Base:              parseInt64Field(t, "base", vec.Input.Base),
				WeightBP:          vec.Input.WeightBP,
				PrivacyBP:         vec.Input.PrivacyBP,
				QualityBP:         vec.Input.QualityBP,
				MemberRemaining:   parseInt64Field(t, "member_remaining", vec.Input.MemberRemaining),
				CategoryRemaining: parseInt64Field(t, "category_remaining", vec.Input.CategoryRemaining),
				BudgetRemaining:   parseInt64Field(t, "budget_remaining", vec.Input.BudgetRemaining),
			}
			got, err := econ.ComputeReward(in)
			if vec.Expected.Error != "" {
				if err == nil {
					t.Fatalf("ComputeReward = %+v, want error %q", got, vec.Expected.Error)
				}
				switch vec.Expected.Error {
				case "overflow":
					if !errors.Is(err, econ.ErrOverflow) {
						t.Fatalf("error = %v, want ErrOverflow", err)
					}
				case "input":
					if !errors.Is(err, econ.ErrInput) {
						t.Fatalf("error = %v, want ErrInput", err)
					}
				default:
					t.Fatalf("unknown expected error %q", vec.Expected.Error)
				}
				return
			}
			if err != nil {
				t.Fatalf("ComputeReward unexpected error: %v", err)
			}
			wantUncapped := parseInt64Field(t, "expected.uncapped", vec.Expected.Uncapped)
			wantAmount := parseInt64Field(t, "expected.amount", vec.Expected.Amount)
			if got.Uncapped != wantUncapped {
				t.Errorf("Uncapped = %d, want %d", got.Uncapped, wantUncapped)
			}
			if got.Amount != wantAmount {
				t.Errorf("Amount = %d, want %d", got.Amount, wantAmount)
			}
			if string(got.Binding) != vec.Expected.Binding {
				t.Errorf("Binding = %q, want %q", got.Binding, vec.Expected.Binding)
			}
			if got.Denied() != (wantAmount <= 0) {
				t.Errorf("Denied() = %t, want %t", got.Denied(), wantAmount <= 0)
			}
		})
	}
}

func TestRewardConformance(t *testing.T) {
	verifyRewardVectorsFile(t, "reward-vectors.json")
	verifyRewardVectorsFile(t, "reward-boundary-vectors.json")
}

func TestBudgetTracesConformance(t *testing.T) {
	var doc budgetTracesDoc
	loadProtocolJSON(t, "budget-traces.json", &doc)
	if len(doc.Traces) == 0 {
		t.Fatal("budget-traces.json has no traces")
	}

	for _, tr := range doc.Traces {
		t.Run(tr.ID, func(t *testing.T) {
			b := econ.Budget{
				Limit:     parseInt64Field(t, "initial.limit", tr.Initial[0]),
				Committed: parseInt64Field(t, "initial.committed", tr.Initial[1]),
				Spent:     parseInt64Field(t, "initial.spent", tr.Initial[2]),
			}
			for stepIdx, rawStep := range tr.Steps {
				var tuple []json.RawMessage
				if err := json.Unmarshal(rawStep, &tuple); err != nil {
					t.Fatalf("step %d decode tuple: %v", stepIdx, err)
				}
				if len(tuple) != 6 {
					t.Fatalf("step %d tuple len = %d, want 6", stepIdx, len(tuple))
				}

				var op, nStr, wantCode, wantRemStr string
				var wantTuple [3]string
				var wantValid bool
				if err := json.Unmarshal(tuple[0], &op); err != nil {
					t.Fatalf("step %d op: %v", stepIdx, err)
				}
				if err := json.Unmarshal(tuple[1], &nStr); err != nil {
					t.Fatalf("step %d amount: %v", stepIdx, err)
				}
				if err := json.Unmarshal(tuple[2], &wantCode); err != nil {
					t.Fatalf("step %d code: %v", stepIdx, err)
				}
				if err := json.Unmarshal(tuple[3], &wantTuple); err != nil {
					t.Fatalf("step %d state tuple: %v", stepIdx, err)
				}
				if err := json.Unmarshal(tuple[4], &wantValid); err != nil {
					t.Fatalf("step %d valid: %v", stepIdx, err)
				}
				if err := json.Unmarshal(tuple[5], &wantRemStr); err != nil {
					t.Fatalf("step %d remaining: %v", stepIdx, err)
				}

				n := parseInt64Field(t, "step.amount", nStr)
				var err error
				switch op {
				case "reserve":
					err = b.Reserve(n)
				case "settle":
					err = b.Settle(n)
				case "release":
					err = b.Release(n)
				default:
					t.Fatalf("step %d unknown op %q", stepIdx, op)
				}

				gotCode := "ok"
				switch {
				case err == nil:
				case errors.Is(err, econ.ErrInput):
					gotCode = "input"
				case errors.Is(err, econ.ErrBudgetState):
					gotCode = "state"
				case errors.Is(err, econ.ErrBudgetExhausted):
					gotCode = "exhausted"
				default:
					t.Fatalf("step %d unexpected error: %v", stepIdx, err)
				}
				if gotCode != wantCode {
					t.Errorf("step %d (%s %s) code = %q, want %q (err=%v)", stepIdx, op, nStr, gotCode, wantCode, err)
				}

				wantBudget := econ.Budget{
					Limit:     parseInt64Field(t, "want.limit", wantTuple[0]),
					Committed: parseInt64Field(t, "want.committed", wantTuple[1]),
					Spent:     parseInt64Field(t, "want.spent", wantTuple[2]),
				}
				if b != wantBudget {
					t.Errorf("step %d (%s %s) budget = %+v, want %+v", stepIdx, op, nStr, b, wantBudget)
				}
				if b.Valid() != wantValid {
					t.Errorf("step %d (%s %s) Valid() = %t, want %t", stepIdx, op, nStr, b.Valid(), wantValid)
				}
				wantRem := parseInt64Field(t, "want.remaining", wantRemStr)
				if b.Remaining() != wantRem {
					t.Errorf("step %d (%s %s) Remaining() = %d, want %d", stepIdx, op, nStr, b.Remaining(), wantRem)
				}
			}
		})
	}
}
