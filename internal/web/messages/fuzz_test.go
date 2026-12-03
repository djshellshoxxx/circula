package messages

import (
	"strings"
	"testing"
	"time"
)

// FuzzDateFormatting: catalogue-backed date rendering must work for any
// instant and zone offset, and never leak a fmt error marker or slot sentinel.
func FuzzDateFormatting(f *testing.F) {
	f.Add(int64(0), int32(0))
	f.Add(int64(1767225600), int32(19800))
	f.Add(int64(-62135596800), int32(-43200))
	f.Add(int64(253402300799), int32(50400))
	f.Fuzz(func(t *testing.T, sec int64, off int32) {
		tm := time.Unix(sec, 0).In(time.FixedZone("Z", int(off)%86400))
		for _, s := range []string{Date(tm), DateTime(tm)} {
			if s == "" || strings.Contains(s, "%!") || strings.Contains(s, "\x00") || strings.Contains(s, "date.") {
				t.Fatalf("bad rendering %q for %v", s, tm)
			}
		}
	})
}
