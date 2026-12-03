package httpx

import (
	"net/url"
	"strings"
	"testing"
)

// FuzzSafeNext: whatever SafeNext lets through must be a same-origin path
// (SEC-024): never protocol-relative, never carrying a scheme, host,
// userinfo, backslash or control character, in raw or decoded form, and it
// must be returned unchanged.
func FuzzSafeNext(f *testing.F) {
	for _, s := range []string{"", "/", "/a", "//evil", "/\\evil", "/\t/evil", "/%2f/evil", "/%5cevil",
		"/%0d%0a", "/a?b=c#d", "http://evil", "/@evil", "/a b", "/%2F%2Fevil", "/;//x", "/.//x", "///x"} {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, in string) {
		out := SafeNext(in)
		if out == "" {
			return
		}
		if out != in {
			t.Fatalf("modified %q -> %q", in, out)
		}
		if out[0] != '/' || strings.HasPrefix(out, "//") {
			t.Fatalf("not a rooted single-slash path: %q", out)
		}
		u, err := url.Parse(out)
		if err != nil || u.Scheme != "" || u.Host != "" || u.User != nil || u.Opaque != "" {
			t.Fatalf("accepted %q (err=%v)", out, err)
		}
		dec, err := url.PathUnescape(out)
		if err != nil || strings.HasPrefix(dec, "//") {
			t.Fatalf("decoded form is protocol-relative: %q", out)
		}
		if strings.Contains(out, " ") {
			t.Fatalf("raw space in %q", out)
		}
		for _, s := range []string{out, dec} {
			if strings.ContainsAny(s, "\\\x7f") || strings.ContainsFunc(s, func(r rune) bool { return r < 0x20 }) {
				t.Fatalf("control or backslash in %q", s)
			}
		}
	})
}
