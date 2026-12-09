package service_test

import (
	"go/ast"
	"go/parser"
	"go/token"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

// QA-041: domain and service production code must obtain time through the
// injected domain.Clock rather than calling time.Now() directly (only the
// single default wallClock wiring in service.go is allowlisted), and every
// randomized property test in domain and service must log its seed on failure.
func TestQA041NoDirectTimeNowAndSeededPropertyTests(t *testing.T) {
	fset := token.NewFileSet()

	for _, dir := range []string{"../domain", "."} {
		files, err := filepath.Glob(filepath.Join(dir, "*.go"))
		if err != nil {
			t.Fatal(err)
		}
		for _, path := range files {
			if strings.HasSuffix(path, "_test.go") {
				continue
			}
			f, err := parser.ParseFile(fset, path, nil, 0)
			if err != nil {
				t.Fatalf("parse %s: %v", path, err)
			}
			timeAliases := map[string]bool{}
			for _, imp := range f.Imports {
				p, _ := strconv.Unquote(imp.Path.Value)
				if p == "time" {
					if imp.Name != nil {
						timeAliases[imp.Name.Name] = true
					} else {
						timeAliases["time"] = true
					}
				}
			}
			if len(timeAliases) == 0 {
				continue
			}
			for _, decl := range f.Decls {
				fn, ok := decl.(*ast.FuncDecl)
				if !ok || fn.Body == nil {
					continue
				}
				// Allowlist the single default wallClock.Now() implementation in service.go.
				if filepath.Base(path) == "service.go" && fn.Name.Name == "Now" && fn.Recv != nil && len(fn.Recv.List) == 1 {
					if id, ok := fn.Recv.List[0].Type.(*ast.Ident); ok && id.Name == "wallClock" {
						continue
					}
				}
				ast.Inspect(fn.Body, func(n ast.Node) bool {
					sel, ok := n.(*ast.SelectorExpr)
					if !ok || sel.Sel.Name != "Now" {
						return true
					}
					if pkg, ok := sel.X.(*ast.Ident); ok && timeAliases[pkg.Name] {
						pos := fset.Position(sel.Pos())
						t.Errorf("QA-041: %s:%d calls %s.Now() directly instead of using injected Clock", filepath.ToSlash(path), pos.Line, pkg.Name)
					}
					return true
				})
			}
		}
	}

	// Verify every randomized property test using math/rand in domain and service
	// records/logs its seed on failure.
	for _, dir := range []string{"../domain", "."} {
		files, err := filepath.Glob(filepath.Join(dir, "*_test.go"))
		if err != nil {
			t.Fatal(err)
		}
		for _, path := range files {
			f, err := parser.ParseFile(fset, path, nil, 0)
			if err != nil {
				t.Fatalf("parse %s: %v", path, err)
			}
			randAliases := map[string]bool{}
			for _, imp := range f.Imports {
				p, _ := strconv.Unquote(imp.Path.Value)
				if p == "math/rand" || p == "math/rand/v2" {
					if imp.Name != nil {
						randAliases[imp.Name.Name] = true
					} else {
						randAliases["rand"] = true
					}
				}
			}
			if len(randAliases) == 0 {
				continue
			}
			for _, decl := range f.Decls {
				fn, ok := decl.(*ast.FuncDecl)
				if !ok || fn.Body == nil {
					continue
				}
				usesRand := false
				hasSeedRef := false
				ast.Inspect(fn.Body, func(n ast.Node) bool {
					switch x := n.(type) {
					case *ast.SelectorExpr:
						if pkg, ok := x.X.(*ast.Ident); ok && randAliases[pkg.Name] && (x.Sel.Name == "New" || x.Sel.Name == "NewSource" || x.Sel.Name == "NewPCG") {
							usesRand = true
						}
					case *ast.Ident:
						if strings.Contains(strings.ToLower(x.Name), "seed") {
							hasSeedRef = true
						}
					case *ast.BasicLit:
						if x.Kind == token.STRING && strings.Contains(strings.ToLower(x.Value), "seed") {
							hasSeedRef = true
						}
					}
					return true
				})
				if usesRand && !hasSeedRef {
					pos := fset.Position(fn.Pos())
					t.Errorf("QA-041: %s:%d (%s) uses math/rand without referencing/logging a seed", filepath.ToSlash(path), pos.Line, fn.Name.Name)
				}
			}
		}
	}
}
