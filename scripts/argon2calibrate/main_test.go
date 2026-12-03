package main

import (
	"strings"
	"testing"
	"time"
)

func res(t uint32, msec int) result {
	d := time.Duration(msec) * time.Millisecond
	return result{passes: t, median: d, min: d, max: d}
}

// The DEC-006 rule: keep the default inside the band, else the smallest t inside it, else the closest side.
func TestRecommend(t *testing.T) {
	cases := []struct {
		name    string
		in      []result
		current uint32
		want    uint32
		reason  string
	}{
		{"nothing measured", nil, 6, 0, "nothing"},
		{"keep current inside band", []result{res(5, 240), res(6, 290), res(7, 340)}, 6, 6, "keep"},
		{"current too fast: smallest t inside", []result{res(6, 150), res(7, 180), res(8, 255), res(9, 290)}, 6, 8, "smallest"},
		{"current too slow: smallest t inside", []result{res(2, 180), res(3, 270), res(4, 360), res(6, 540)}, 6, 3, "smallest"},
		{"band skipped: largest t at or below upper bound", []result{res(4, 200), res(5, 520)}, 6, 4, "largest"},
		{"everything too slow", []result{res(2, 600), res(3, 900)}, 6, 2, "slower"},
		{"band edges are inside", []result{res(6, 250)}, 6, 6, "keep"},
		{"upper edge is inside", []result{res(6, 500)}, 6, 6, "keep"},
	}
	for _, c := range cases {
		got, why := recommend(c.in, c.current)
		if got != c.want || !strings.Contains(why, c.reason) {
			t.Errorf("%s: recommend = %d (%q), want %d containing %q", c.name, got, why, c.want, c.reason)
		}
	}
}

// A real, short run prints the table and a recommendation without error.
func TestRunSmoke(t *testing.T) {
	var out strings.Builder
	if err := run([]string{"-runs", "1", "-tmin", "2", "-tmax", "2"}, &out); err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"product default: m=65536 KiB", "recommendation: t=2", "two hashes at once"} {
		if !strings.Contains(out.String(), want) {
			t.Errorf("output lacks %q:\n%s", want, out.String())
		}
	}
	if err := run([]string{"-runs", "0"}, &out); err == nil {
		t.Error("-runs 0 accepted")
	}
	if err := run([]string{"-tmin", "1"}, &out); err == nil {
		t.Error("-tmin 1 accepted")
	}
}
