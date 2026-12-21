package testutil

import (
	"flag"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"testing"
)

// QA-041 (test determinism): tests read time from injected clocks (Clock in
// this package), not from time.Now. This ratchet forbids new direct uses.
// Files that already used time.Now when the check was added are listed in
// testdata/time_now_baseline.txt with their counts; a count may fall (the
// baseline must then be lowered, so the list only shrinks) but never rise, and
// a file not in the list may not use time.Now at all. Wall-clock reads that are
// genuinely needed (timeouts, elapsed-time measurements) belong in an existing
// listed file or behind the injected clock.

var updateTimeNowBaseline = flag.Bool("update-qa041-baseline", false,
	"rewrite testdata/time_now_baseline.txt from the current tree (only to lower counts)")

// timeNowUses counts references to time.Now (calls and function values) in one
// Go source file, resolving the local name of the "time" import.
func timeNowUses(filename string, src any) (int, error) {
	f, err := parser.ParseFile(token.NewFileSet(), filename, src, parser.SkipObjectResolution)
	if err != nil {
		return 0, err
	}
	local := ""
	for _, imp := range f.Imports {
		path, err := strconv.Unquote(imp.Path.Value)
		if err != nil || path != "time" {
			continue
		}
		local = "time"
		if imp.Name != nil {
			local = imp.Name.Name
		}
	}
	if local == "" || local == "_" || local == "." {
		return 0, nil
	}
	n := 0
	ast.Inspect(f, func(node ast.Node) bool {
		sel, ok := node.(*ast.SelectorExpr)
		if !ok || sel.Sel.Name != "Now" {
			return true
		}
		if id, ok := sel.X.(*ast.Ident); ok && id.Name == local {
			n++
		}
		return true
	})
	return n, nil
}

func moduleRoot(t *testing.T) string {
	t.Helper()
	_, file, _, ok := runtime.Caller(0)
	if !ok {
		t.Fatal("cannot locate source file")
	}
	return filepath.Clean(filepath.Join(filepath.Dir(file), "..", ".."))
}

// scanTimeNow walks every *_test.go file below root (skipping testdata,
// node_modules and dot directories) and returns slash paths with their counts.
func scanTimeNow(root string) (map[string]int, error) {
	out := map[string]int{}
	err := filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			switch name := d.Name(); {
			case p == root:
			case name == "testdata", name == "node_modules", strings.HasPrefix(name, "."):
				return filepath.SkipDir
			}
			return nil
		}
		if !strings.HasSuffix(p, "_test.go") {
			return nil
		}
		n, err := timeNowUses(p, nil)
		if err != nil {
			return fmt.Errorf("%s: %w", p, err)
		}
		if n > 0 {
			rel, _ := filepath.Rel(root, p)
			out[filepath.ToSlash(rel)] = n
		}
		return nil
	})
	return out, err
}

func readTimeNowBaseline(path string) (map[string]int, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	out := map[string]int{}
	for i, line := range strings.Split(string(b), "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		f := strings.Fields(line)
		if len(f) != 2 {
			return nil, fmt.Errorf("%s:%d: want \"<path> <count>\"", path, i+1)
		}
		n, err := strconv.Atoi(f[1])
		if err != nil || n <= 0 {
			return nil, fmt.Errorf("%s:%d: bad count %q", path, i+1, f[1])
		}
		out[f[0]] = n
	}
	return out, nil
}

// compareTimeNow returns one message per violation: a new or increased use, or
// a baseline entry that is stale because the count fell.
func compareTimeNow(have, base map[string]int) []string {
	var msgs []string
	for p, n := range have {
		switch b, listed := base[p]; {
		case !listed:
			msgs = append(msgs, fmt.Sprintf("%s: %d new use(s) of time.Now; use the injected Clock (internal/testutil)", p, n))
		case n > b:
			msgs = append(msgs, fmt.Sprintf("%s: time.Now uses rose from %d to %d; use the injected Clock", p, b, n))
		case n < b:
			msgs = append(msgs, fmt.Sprintf("%s: time.Now uses fell from %d to %d; lower the baseline (go test ./internal/testutil -run TestQA041 -update-qa041-baseline)", p, b, n))
		}
	}
	for p := range base {
		if _, ok := have[p]; !ok {
			msgs = append(msgs, fmt.Sprintf("%s: no longer uses time.Now; remove it from the baseline (go test ./internal/testutil -run TestQA041 -update-qa041-baseline)", p))
		}
	}
	sort.Strings(msgs)
	return msgs
}

func TestQA041NoNewDirectTimeNowInTests(t *testing.T) {
	root := moduleRoot(t)
	basePath := filepath.Join(root, "internal", "testutil", "testdata", "time_now_baseline.txt")
	have, err := scanTimeNow(root)
	if err != nil {
		t.Fatal(err)
	}
	if *updateTimeNowBaseline {
		old, _ := readTimeNowBaseline(basePath)
		for p, n := range have {
			if b, listed := old[p]; !listed || n > b {
				t.Fatalf("%s: the baseline may only shrink; use the injected Clock instead of adding time.Now", p)
			}
		}
		paths := make([]string, 0, len(have))
		for p := range have {
			paths = append(paths, p)
		}
		sort.Strings(paths)
		var sb strings.Builder
		sb.WriteString("# QA-041 baseline: test files that still call time.Now directly, with their counts.\n")
		sb.WriteString("# The list only shrinks. Regenerate with -update-qa041-baseline after removing uses.\n")
		for _, p := range paths {
			fmt.Fprintf(&sb, "%s %d\n", p, have[p])
		}
		if err := os.WriteFile(basePath, []byte(sb.String()), 0o644); err != nil {
			t.Fatal(err)
		}
		return
	}
	base, err := readTimeNowBaseline(basePath)
	if err != nil {
		t.Fatal(err)
	}
	for _, m := range compareTimeNow(have, base) {
		t.Error(m)
	}
}

// The detector itself: it must see calls, function values and aliased imports,
// and must not count lookalikes.
func TestQA041DetectorSeesPlantedUses(t *testing.T) {
	cases := []struct {
		name, src string
		want      int
	}{
		{"call", "package p\nimport \"time\"\nvar _ = time.Now()\n", 1},
		{"function value", "package p\nimport \"time\"\nvar f = time.Now\n", 1},
		{"aliased import", "package p\nimport t \"time\"\nvar _ = t.Now().Add(t.Second)\n", 1},
		{"two uses", "package p\nimport \"time\"\nfunc f() { _ = time.Now(); _ = time.Now() }\n", 2},
		{"injected clock", "package p\nimport \"time\"\ntype c struct{}\nfunc (c) Now() time.Time { return time.Time{} }\nvar _ = c{}.Now()\n", 0},
		{"string literal", "package p\nvar s = \"time.Now()\"\n", 0},
		{"no time import", "package p\ntype time struct{}\nfunc (time) Now() {}\nvar _ = time{}.Now\n", 0},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got, err := timeNowUses("x_test.go", c.src)
			if err != nil || got != c.want {
				t.Fatalf("got %d, %v; want %d", got, err, c.want)
			}
		})
	}
}

func TestQA041RatchetRefusesNewAndRisingUses(t *testing.T) {
	base := map[string]int{"a_test.go": 2, "b_test.go": 1}
	if m := compareTimeNow(map[string]int{"a_test.go": 2, "b_test.go": 1}, base); len(m) != 0 {
		t.Fatalf("unchanged tree refused: %v", m)
	}
	for name, have := range map[string]map[string]int{
		"new file":   {"a_test.go": 2, "b_test.go": 1, "c_test.go": 1},
		"rising":     {"a_test.go": 3, "b_test.go": 1},
		"fell":       {"a_test.go": 1, "b_test.go": 1},
		"entry gone": {"a_test.go": 2},
	} {
		if m := compareTimeNow(have, base); len(m) != 1 {
			t.Fatalf("%s: want exactly one message, got %v", name, m)
		}
	}
}
