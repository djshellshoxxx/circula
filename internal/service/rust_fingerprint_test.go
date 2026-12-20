package service

import (
	"encoding/json"
	"os"
	"testing"
)

// Verify fixtures shared with circula-crypto against production command types,
// including field order, HTML escaping and the omitted idempotency key.
func TestRustServiceFingerprints(t *testing.T) {
	raw, err := os.ReadFile("../../sdk/rust/crates/circula-crypto/tests/service-fingerprints.json")
	if err != nil {
		t.Fatal(err)
	}
	var cases []struct {
		Payload json.RawMessage
		SHA256  string
	}
	if err := json.Unmarshal(raw, &cases); err != nil {
		t.Fatal(err)
	}
	commands := []any{
		&ProposeInput{IdempotencyKey: "pay"}, &ProposeInput{IdempotencyKey: "request"},
		&TxRef{IdempotencyKey: "accept"},
		&ReverseInput{IdempotencyKey: "full"}, &ReverseInput{IdempotencyKey: "partial"},
	}
	if len(cases) != len(commands) {
		t.Fatalf("got %d fixtures, expected %d", len(cases), len(commands))
	}
	for i, command := range commands {
		if err := json.Unmarshal(cases[i].Payload, command); err != nil {
			t.Fatal(err)
		}
		if got := fingerprint(command); got != cases[i].SHA256 {
			t.Errorf("case %d (%T): fingerprint %s, want %s", i, command, got, cases[i].SHA256)
		}
	}
}
