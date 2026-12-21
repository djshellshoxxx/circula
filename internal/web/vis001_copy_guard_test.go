package web

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// VIS-001: user-facing copy and README must never present mutual-credit units
// as redeemable money, cash-out instruments, guaranteed value, or investments.
var vis001Prohibited = []struct {
	name string
	re   *regexp.Regexp
}{
	{"redeem", regexp.MustCompile(`(?i)\bredeem(?:able|ed|ing|s)?\b`)},
	{"cash out", regexp.MustCompile(`(?i)\bcash[\s-]+out\b`)},
	{"guaranteed value", regexp.MustCompile(`(?i)\bguaranteed\s+value\b`)},
	{"investment", regexp.MustCompile(`(?i)\binvestment(?:s)?\b`)},
}

func scanVIS001Violations(path, content string) []string {
	var hits []string
	for _, rule := range vis001Prohibited {
		for _, loc := range rule.re.FindAllStringIndex(content, -1) {
			lineNo := strings.Count(content[:loc[0]], "\n") + 1
			matched := strings.Join(strings.Fields(content[loc[0]:loc[1]]), " ")
			hits = append(hits, path+":"+itoa(lineNo)+": prohibited "+rule.name+" wording "+`"`+matched+`"`)
		}
	}
	return hits
}

func TestVIS001CopyGuard(t *testing.T) {
	var targets []string
	tmplDir := filepath.Join("templates")
	entries, err := os.ReadDir(tmplDir)
	if err != nil {
		t.Fatalf("read templates dir: %v", err)
	}
	for _, e := range entries {
		if !e.IsDir() && strings.HasSuffix(e.Name(), ".html") {
			targets = append(targets, filepath.Join(tmplDir, e.Name()))
		}
	}
	targets = append(targets,
		filepath.Join("messages", "en.json"),
		filepath.Join("..", "..", "README.md"),
		filepath.Join("..", "..", "site", "index.html"),
		filepath.Join("..", "..", "site", "app.js"),
	)

	var violations []string
	for _, path := range targets {
		data, err := os.ReadFile(path)
		if err != nil {
			t.Fatalf("read %s: %v", path, err)
		}
		violations = append(violations, scanVIS001Violations(path, string(data))...)
	}
	for _, v := range violations {
		t.Error(v)
	}
}

// TestVIS001CopyGuardSelfTest proves the detector catches every prohibited term
// while permitting legitimate negations such as "no value" and "not guaranteed".
func TestVIS001CopyGuardSelfTest(t *testing.T) {
	planted := []struct {
		text string
		rule string
	}{
		{"Members may redeem credits for goods.", "redeem"},
		{"Tokens are redeemable at the counter.", "redeem"},
		{"You can cash out your balance weekly.", "cash out"},
		{"No cash-out fees apply.", "cash out"},
		{"Credits carry a guaranteed value in dollars.", "guaranteed value"},
		{"Credits carry a guaranteed\nvalue in dollars.", "guaranteed value"},
		{"Members may cash\n  out balances anytime.", "cash out"},
		{"Treat your balance as an investment.", "investment"},
		{"Long-term investments grow over time.", "investment"},
	}
	for _, tc := range planted {
		hits := scanVIS001Violations("fixture.txt", tc.text)
		if len(hits) == 0 {
			t.Errorf("detector missed prohibited %s wording in %q", tc.rule, tc.text)
			continue
		}
		if !strings.Contains(hits[0], tc.rule) {
			t.Errorf("detector reported %q, want rule %q for %q", hits[0], tc.rule, tc.text)
		}
	}

	allowed := []string{
		"Credits are accounting units used inside one network. They are a record of who has given and received value; they have no value outside it and are not guaranteed to be accepted.",
		"This network has no external currency backing and value is not guaranteed.",
	}
	for _, text := range allowed {
		if hits := scanVIS001Violations("allowed.txt", text); len(hits) > 0 {
			t.Errorf("detector flagged legitimate wording %q: %v", text, hits)
		}
	}
}
