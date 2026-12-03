package main

import (
	"fmt"
	"testing"
	"time"
)

// Config parsers sit on the operator-input boundary (env, flags, config file).
// Invariants: never panic; when no failure is reported the value is inside the
// documented bounds.

type failRec struct {
	n    int
	last string
}

func (r *failRec) fail(key, format string, a ...any) {
	r.n++
	r.last = key + ": " + fmt.Sprintf(format, a...)
}

func FuzzConfigParseRate(f *testing.F) {
	for _, s := range []string{"5/1m", "off", "0", "50/24h", "0/1m", "-1/1s", "1/0s", "1/1500ms", " 3 / 2s ", "9999999999999999999/1s", "1/", "/1s", "1/1s/2"} {
		f.Add(s, true)
		f.Add(s, false)
	}
	f.Fuzz(func(t *testing.T, s string, allowOff bool) {
		var r failRec
		got := parseRate(s, "k", r.fail, allowOff)
		if r.n > 0 {
			return
		}
		if got == (rateSpec{}) {
			if !allowOff {
				t.Fatalf("zero rate accepted without allowOff for %q", s)
			}
			return
		}
		if got.N < 1 || got.N > maxRateCount || got.Window < time.Second || got.Window > maxRateWindow || got.Window%time.Second != 0 {
			t.Fatalf("out-of-bounds rate %+v accepted for %q", got, s)
		}
	})
}

func FuzzConfigParsePrefixes(f *testing.F) {
	for _, s := range []string{"none", "", "10.0.0.0/8", "10.1.2.3/8", "::1", "fe80::1%eth0", "1.2.3.4, 5.6.7.8/32", ",,", "10.0.0.0/33", "::ffff:1.2.3.4/96"} {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, s string) {
		var r failRec
		got := parsePrefixes(s, r.fail, "k")
		if r.n > 0 {
			if got != nil {
				t.Fatalf("partial result %v returned alongside failure for %q", got, s)
			}
			return
		}
		for _, p := range got {
			if !p.IsValid() || p != p.Masked() {
				t.Fatalf("invalid or unmasked prefix %v from %q", p, s)
			}
		}
	})
}
