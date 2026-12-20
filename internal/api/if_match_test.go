package api

import (
	"net/http"
	"testing"
)

func TestETagListComparison(t *testing.T) {
	for _, tc := range []struct {
		header                string
		weak, match, wildcard bool
	}{
		{`"v1"`, false, true, false},
		{`W/"v1"`, false, false, false},
		{`W/"v1"`, true, true, false},
		{`"other,*,tag"`, false, false, false},
		{`"other,*,tag"`, true, false, false},
		{`"other,*,tag", "v1"`, false, true, false},
		{`"other", *`, false, true, true},
		{`"v1", "unterminated`, false, false, false},
		{`"v1" "next"`, false, false, false},
		{`W/*`, true, false, false},
		{`*"v1"`, false, false, false},
		{"\t* ", false, true, true},
	} {
		match, wildcard := matchETags(tc.header, `"v1"`, tc.weak)
		if match != tc.match || wildcard != tc.wildcard {
			t.Errorf("%q weak=%v: match=%v wildcard=%v, want %v %v", tc.header, tc.weak, match, wildcard, tc.match, tc.wildcard)
		}
	}
}

func TestRepeatedIfMatchHeaders(t *testing.T) {
	h := make(http.Header)
	c := reqCtx{r: &http.Request{Header: h}}
	h.Add("If-Match", `"old,*,tag"`)
	h.Add("If-Match", `W/"v1"`)
	if wildcard, err := c.requireIfMatch(`"v1"`); err == nil || wildcard {
		t.Fatalf("stale and weak validators: wildcard=%v, err=%v", wildcard, err)
	}
	h.Add("If-Match", `"v1"`)
	if wildcard, err := c.requireIfMatch(`"v1"`); err != nil || wildcard {
		t.Fatalf("explicit revision in later header: wildcard=%v, err=%v", wildcard, err)
	}
}
