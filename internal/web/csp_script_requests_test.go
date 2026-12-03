package web

import (
	"io/fs"
	"regexp"
	"strings"
	"testing"
)

// cspAllows reports whether policy lets directive load from the page's own origin: the directive's own source list,
// or default-src when the policy does not name the directive.
func cspAllows(policy, directive string) bool {
	sources := map[string][]string{}
	for _, part := range strings.Split(policy, ";") {
		fields := strings.Fields(part)
		if len(fields) > 0 {
			sources[strings.ToLower(fields[0])] = fields[1:]
		}
	}
	list, ok := sources[directive]
	if !ok {
		list = sources["default-src"]
	}
	for _, src := range list {
		if strings.EqualFold(src, "'self'") {
			return true
		}
	}
	return false
}

// TestCSPAllowsPageScriptRequests: the session-expiry warning (UX-030, WCAG 2.2.1) calls fetch("/session/extend").
// With default-src 'none' the browser refuses that request unless connect-src names 'self', so the "Stay signed in"
// button always ended in its failure message while every other check ran with CSP bypassed. Any shipped script that
// makes a request needs the policy to allow it.
func TestCSPAllowsPageScriptRequests(t *testing.T) {
	for name, tc := range map[string]struct {
		policy string
		want   bool
	}{
		"default none only":       {"default-src 'none'; script-src 'self'", false},
		"connect-src self":        {"default-src 'none'; connect-src 'self'", true},
		"default self":            {"default-src 'self'", true},
		"connect none over self":  {"default-src 'self'; connect-src 'none'", false},
		"connect other origin":    {"default-src 'none'; connect-src https://elsewhere.example", false},
		"case insensitive source": {"default-src 'none'; Connect-Src 'SELF'", true},
	} {
		if got := cspAllows(tc.policy, "connect-src"); got != tc.want {
			t.Errorf("%s: cspAllows(%q) = %v, want %v", name, tc.policy, got, tc.want)
		}
	}

	requests := regexp.MustCompile(`\bfetch\s*\(|\bXMLHttpRequest\b|\bsendBeacon\s*\(|\bnew\s+(?:WebSocket|EventSource)\b`)
	scripts, err := fs.Glob(assets, "static/*.js")
	if err != nil || len(scripts) == 0 {
		t.Fatalf("no embedded scripts found: %v", err)
	}
	var making []string
	for _, name := range scripts {
		body, err := fs.ReadFile(assets, name)
		if err != nil {
			t.Fatal(err)
		}
		if requests.Match(body) {
			making = append(making, name)
		}
	}
	if len(making) == 0 {
		t.Fatal("no embedded script makes a request any more: delete this test or fix its pattern")
	}
	if !cspAllows(csp, "connect-src") {
		t.Errorf("CSP blocks the requests made by %v; add connect-src 'self': %s", making, csp)
	}
}
