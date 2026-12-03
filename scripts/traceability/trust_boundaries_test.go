package main

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// ARC-010: docs/security/trust-boundaries.md maps TB1..TB6 to the code that
// enforces each control and the tests that prove it. This test keeps that
// checklist honest: every cited test or fuzz function must exist in a
// _test.go file of the cited package, every cited source path must exist, and
// every boundary, SEC and ARC identifier must exist in the specifications.
// It proves the citation resolves, not that the test passes or asserts the
// control; the latter is a review step recorded in the document.

const trustBoundariesDoc = "../../docs/security/trust-boundaries.md"

var (
	testCitation = regexp.MustCompile("`([a-z][A-Za-z0-9_/.-]*)\\.((?:Test|Fuzz)[A-Za-z0-9_]*)`")
	pathCitation = regexp.MustCompile("`((?:internal|cmd|scripts)/[A-Za-z0-9_*/.-]*)`")
	reqCitation  = regexp.MustCompile(`\b(SEC|ARC)-(\d{3})\b`)
	tbHeading    = regexp.MustCompile(`(?m)^## (TB\d)\. `)
)

func TestTrustBoundaryChecklistCitationsExist(t *testing.T) {
	raw, err := os.ReadFile(trustBoundariesDoc)
	if err != nil {
		t.Fatalf("trust-boundary checklist missing (ARC-010): %v", err)
	}
	doc := string(raw)

	// Every boundary of section 4 has a section with at least one cited test.
	sections := tbHeading.FindAllStringSubmatchIndex(doc, -1)
	if len(sections) != 6 {
		t.Fatalf("checklist has %d boundary sections, want TB1..TB6", len(sections))
	}
	for i, m := range sections {
		want := "TB" + string(rune('1'+i))
		if got := doc[m[2]:m[3]]; got != want {
			t.Errorf("section %d is %s, want %s", i+1, got, want)
		}
		end := len(doc)
		if i+1 < len(sections) {
			end = sections[i+1][0]
		}
		if !testCitation.MatchString(doc[m[0]:end]) {
			t.Errorf("%s cites no test", want)
		}
	}

	// Cited tests exist in the cited package.
	cited := testCitation.FindAllStringSubmatch(doc, -1)
	if len(cited) < 40 {
		t.Fatalf("only %d test citations parsed; the checklist format changed", len(cited))
	}
	declared := map[string]string{} // package dir -> concatenated _test.go sources
	for _, c := range cited {
		dir, name := c[1], c[2]
		src, ok := declared[dir]
		if !ok {
			files, _ := filepath.Glob(filepath.Join("..", "..", filepath.FromSlash(dir), "*_test.go"))
			if len(files) == 0 {
				t.Errorf("%s.%s: no _test.go files in package %s", dir, name, dir)
			}
			var sb strings.Builder
			for _, f := range files {
				b, err := os.ReadFile(f)
				if err != nil {
					t.Fatal(err)
				}
				sb.Write(b)
				sb.WriteByte('\n')
			}
			src = sb.String()
			declared[dir] = src
		}
		if !regexp.MustCompile(`(?m)^func ` + regexp.QuoteMeta(name) + `\(`).MatchString(src) {
			t.Errorf("%s.%s is cited by the trust-boundary checklist but is not declared in %s/*_test.go", dir, name, dir)
		}
	}

	// Cited source paths exist (a * matches by glob).
	for _, c := range pathCitation.FindAllStringSubmatch(doc, -1) {
		if testCitation.MatchString("`" + c[1] + "`") {
			continue
		}
		p := filepath.Join("..", "..", filepath.FromSlash(c[1]))
		if m, _ := filepath.Glob(p); len(m) == 0 {
			t.Errorf("cited path %s does not exist", c[1])
		}
	}

	// Cited requirements exist in the specifications.
	specs := map[string]string{}
	for prefix, file := range map[string]string{"SEC": "09-security-privacy.md", "ARC": "05-architecture.md"} {
		b, err := os.ReadFile(filepath.Join("..", "..", "docs", "specs", file))
		if err != nil {
			t.Fatal(err)
		}
		specs[prefix] = string(b)
	}
	for _, m := range reqCitation.FindAllStringSubmatch(doc, -1) {
		if !strings.Contains(specs[m[1]], "| "+m[0]+" |") {
			t.Errorf("%s is cited but has no row in the specification status table", m[0])
		}
	}
}
