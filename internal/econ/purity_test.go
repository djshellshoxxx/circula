package econ

import (
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// The package must stay pure: no floating point (reward arithmetic is integer
// only), no wall clock, no randomness of its own, and no I/O or project imports.
func TestPackageStaysPure(t *testing.T) {
	banned := map[string]string{
		"time": "wall clock", "math/rand": "randomness", "math/rand/v2": "randomness", "os": "I/O", "net": "I/O",
		"net/http": "I/O", "database/sql": "storage", "io/ioutil": "I/O",
	}
	files, _ := filepath.Glob("*.go")
	for _, f := range files {
		if strings.HasSuffix(f, "_test.go") {
			continue
		}
		fset := token.NewFileSet()
		af, err := parser.ParseFile(fset, f, nil, 0)
		if err != nil {
			t.Fatal(err)
		}
		for _, im := range af.Imports {
			path := strings.Trim(im.Path.Value, `"`)
			if why, bad := banned[path]; bad {
				t.Errorf("%s imports %s (%s)", f, path, why)
			}
			if strings.Contains(path, "djshellshoxxx/circula") {
				t.Errorf("%s imports project package %s", f, path)
			}
		}
		ast.Inspect(af, func(n ast.Node) bool {
			if id, ok := n.(*ast.Ident); ok && (id.Name == "float32" || id.Name == "float64") {
				t.Errorf("%s uses %s", f, id.Name)
			}
			if bl, ok := n.(*ast.BasicLit); ok && bl.Kind == token.FLOAT {
				t.Errorf("%s has float literal %s", f, bl.Value)
			}
			return true
		})
	}
	if _, err := os.Stat("doc.go"); err != nil {
		t.Fatal(err)
	}
}
