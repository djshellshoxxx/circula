package service

import (
	"context"
	"fmt"
	"testing"
)

// A stored hash whose parameters exceed the product's bounds is unusable: a
// damaged or restored row must not make a login burn gigabytes or minutes.
// Parameters this product writes, and the test fixtures' small ones, parse.
func TestParsePHCBoundsStoredParameters(t *testing.T) {
	salt, key := phc64.EncodeToString(make([]byte, 16)), phc64.EncodeToString(make([]byte, 32))
	phc := func(m, tm, p int, s, k string) string {
		return fmt.Sprintf("$argon2id$v=19$m=%d,t=%d,p=%d$%s$%s", m, tm, p, s, k)
	}
	long := phc64.EncodeToString(make([]byte, maxPHCBytes+1))
	cases := []struct {
		name string
		enc  string
		ok   bool
	}{
		{"default", phc(64*1024, 3, 2, salt, key), true},
		{"fixture", phc(64, 1, 1, salt, key), true},
		{"at bounds", phc(maxPHCMemoryKiB, maxPHCTime, maxPHCThreads, salt, key), true},
		{"memory over", phc(maxPHCMemoryKiB+1, 3, 2, salt, key), false},
		{"old 2GiB bound", phc(1<<21, 3, 2, salt, key), false},
		{"memory zero", phc(0, 3, 2, salt, key), false},
		{"time over", phc(64*1024, maxPHCTime+1, 2, salt, key), false},
		{"threads over", phc(64*1024, 3, maxPHCThreads+1, salt, key), false},
		{"key too long", phc(64*1024, 3, 2, salt, long), false},
		{"salt too long", phc(64*1024, 3, 2, long, key), false},
	}
	for _, c := range cases {
		if _, _, _, ok := parsePHC(c.enc); ok != c.ok {
			t.Errorf("%s: parsePHC ok = %v, want %v", c.name, ok, c.ok)
		}
	}
	// An out-of-bounds hash verifies as a plain mismatch without hashing work.
	ok, err := verifyPassword(context.Background(), nil, "pw", phc(1<<21, 64, 255, salt, key))
	if ok || err != nil {
		t.Fatalf("verifyPassword(out of bounds) = %v, %v", ok, err)
	}
}
