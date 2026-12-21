package api

import (
	"encoding/json"
	"os"
	"strconv"
	"testing"
)

// CPS-017 uses signed strings for balances but strictly unsigned inputs for
// payments and limits. Match the shared fixtures at the real API codec boundary.
func TestCPSMinorUnits(t *testing.T) {
	raw, err := os.ReadFile("../../docs/protocols/minor-unit-vectors.json")
	if err != nil {
		t.Fatal(err)
	}
	var corpus struct {
		Cases []struct {
			ID, JSON                      string
			Signed, Positive, Nonnegative bool
		}
	}
	if err := json.Unmarshal(raw, &corpus); err != nil {
		t.Fatal(err)
	}
	if len(corpus.Cases) != 35 {
		t.Fatalf("unexpected fixture count %d", len(corpus.Cases))
	}
	for _, tc := range corpus.Cases {
		t.Run(tc.ID, func(t *testing.T) {
			var s string
			decoded := json.Unmarshal([]byte(tc.JSON), &s) == nil
			n, err := strconv.ParseInt(s, 10, 64)
			if got := decoded && err == nil && minor(n) == s; got != tc.Signed {
				t.Errorf("signed round trip = %t, want %t", got, tc.Signed)
			}
			for _, allowZero := range []bool{false, true} {
				want := tc.Positive
				if allowZero {
					want = tc.Nonnegative
				}
				got, err := parseMinor("amount_minor", s, allowZero)
				if (decoded && err == nil) != want || (want && minor(got) != s) {
					t.Errorf("allowZero=%t got %d, %v, want accepted=%t", allowZero, got, err, want)
				}
			}
		})
	}
}
