//go:build ignore

// Offline CPS conformance adapter for synthetic, harness-validated inputs only.
// It is not an API, an authorization layer, or an activation command.
package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"os"

	"github.com/djshellshoxxx/circula/internal/econ"
)

type request struct {
	Policy   econ.Policy   `json:"policy"`
	Prior    econ.State    `json:"prior"`
	Snapshot econ.Snapshot `json:"snapshot"`
}

type response struct {
	Candidate *econ.Candidate `json:"candidate,omitempty"`
	Error     string          `json:"error,omitempty"`
}

func run() error {
	var requests []request
	raw, err := io.ReadAll(io.LimitReader(os.Stdin, (16<<20)+1))
	if err != nil {
		return err
	}
	if len(raw) > 16<<20 {
		return fmt.Errorf("input size")
	}
	d := json.NewDecoder(bytes.NewReader(raw))
	d.DisallowUnknownFields()
	if err := d.Decode(&requests); err != nil {
		return err
	}
	if err := d.Decode(new(any)); err != io.EOF {
		return fmt.Errorf("trailing input")
	}
	if len(requests) == 0 || len(requests) > 4096 {
		return fmt.Errorf("request count")
	}
	results := make([]response, 0, len(requests))
	for _, r := range requests {
		c, err := econ.Step(r.Policy, r.Prior, r.Snapshot)
		if err != nil {
			results = append(results, response{Error: err.Error()})
		} else {
			results = append(results, response{Candidate: &c})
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
