//go:build ignore

// Offline CPS-007 adapter for trusted synthetic test cases, not a public API.
package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"

	"github.com/djshellshoxxx/circula/internal/econ"
)

type response struct {
	Uncapped string   `json:"uncapped"`
	Amount   string   `json:"amount"`
	Binding  econ.Cap `json:"binding"`
}

func run() error {
	raw, err := io.ReadAll(io.LimitReader(os.Stdin, (16<<20)+1))
	if err != nil {
		return err
	}
	if len(raw) > 16<<20 {
		return fmt.Errorf("input size")
	}
	var inputs []econ.RewardInput
	d := json.NewDecoder(bytes.NewReader(raw))
	d.DisallowUnknownFields()
	if err := d.Decode(&inputs); err != nil {
		return err
	}
	if err := d.Decode(new(any)); err != io.EOF {
		return fmt.Errorf("trailing input")
	}
	if len(inputs) == 0 || len(inputs) > 4096 {
		return fmt.Errorf("request count")
	}
	results := make([]any, 0, len(inputs))
	for _, in := range inputs {
		r, err := econ.ComputeReward(in)
		switch {
		case errors.Is(err, econ.ErrInput):
			results = append(results, map[string]string{"error": "input"})
		case errors.Is(err, econ.ErrOverflow):
			results = append(results, map[string]string{"error": "overflow"})
		case err != nil:
			return err
		default:
			results = append(results, response{fmt.Sprint(r.Uncapped), fmt.Sprint(r.Amount), r.Binding})
		}
	}
	return json.NewEncoder(os.Stdout).Encode(results)
}

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
