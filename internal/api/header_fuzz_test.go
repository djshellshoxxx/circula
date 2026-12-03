package api

import (
	"strings"
	"testing"

	"github.com/djshellshoxxx/circula/internal/domain"
)

// FuzzParseStatuses: the status filter must never admit a status outside the
// public set (accepted is internal) and must be lossless for what it admits.
func FuzzParseStatuses(f *testing.F) {
	for _, s := range []string{"", "completed", "completed,declined", "accepted", "x", ",", "completed,", " completed", "COMPLETED", "completed,completed"} {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, raw string) {
		got, err := parseStatuses(raw)
		if err != nil {
			if got != nil {
				t.Fatalf("partial result with error for %q", raw)
			}
			return
		}
		if raw == "" {
			if got != nil {
				t.Fatalf("empty filter produced %v", got)
			}
			return
		}
		parts := strings.Split(raw, ",")
		if len(got) != len(parts) {
			t.Fatalf("%q: %d parts -> %d statuses", raw, len(parts), len(got))
		}
		for i, st := range got {
			if st == domain.TxAccepted || string(st) != parts[i] {
				t.Fatalf("%q: bad status %q at %d", raw, st, i)
			}
			known := false
			for _, k := range domain.AllTxStatuses {
				known = known || k == st
			}
			if !known {
				t.Fatalf("unknown status %q admitted", st)
			}
		}
	})
}

// FuzzParseTimeRoundTrip: an accepted RFC 3339 instant must survive the
// response formatter at millisecond precision.
func FuzzParseTimeRoundTrip(f *testing.F) {
	for _, s := range []string{"2026-01-02T03:04:05Z", "2026-01-02T03:04:05.123456789+05:30", "0001-01-01T00:00:00Z", "9999-12-31T23:59:59Z", "2026-02-30T00:00:00Z", ""} {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, s string) {
		tm, err := parseTime("f", s)
		if err != nil {
			return
		}
		out := ts(tm)
		back, err := parseTime("f", out)
		if err != nil {
			t.Fatalf("formatted %q (from %q) does not parse: %v", out, s, err)
		}
		if !back.Equal(tm.UTC().Truncate(1e6)) {
			t.Fatalf("round trip %q -> %q -> %v", s, out, back)
		}
	})
}
