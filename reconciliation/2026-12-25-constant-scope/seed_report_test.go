package testutil

import (
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"go/types"
	"io/fs"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

// QA-041 (seeded randomness): a failing randomised test must report its seed.
// A seed is any non-constant argument to a math/rand or math/rand/v2 seeding
// constructor (NewSource, Seed, NewPCG, NewChaCha8): a parameter, a loop
// variable, a derived value or a crypto-random value. Constant literal seeds
// are exempt. The top-level function that seeds must also pass the seed (by
// name) to t.Log, t.Logf, t.Error, t.Errorf, t.Fatal or t.Fatalf. The baseline
// is empty: no unlogged non-constant seed is allowed anywhere in the module.

var seedConstructors = map[string]bool{"NewSource": true, "Seed": true, "NewPCG": true, "NewChaCha8": true}

var seedLogMethods = map[string]bool{"Log": true, "Logf": true, "Error": true, "Errorf": true, "Fatal": true, "Fatalf": true}

// seedPackages maps the seeded packages to their default local name.
var seedPackages = map[string]string{"math/rand": "rand", "math/rand/v2": "rand"}

var seedBasicTypes = map[string]bool{
	"int": true, "int8": true, "int16": true, "int32": true, "int64": true,
	"uint": true, "uint8": true, "uint16": true, "uint32": true, "uint64": true,
	"uintptr": true, "byte": true,
}

// isConstExpr reports whether e is a compile-time constant as far as a
// syntactic check can tell: literals, names bound to const declarations in
// their lexical scope, and basic-type conversions, operators and parentheses
// over them.
func isConstExpr(e ast.Expr, uses map[*ast.Ident]types.Object) bool {
	switch x := e.(type) {
	case *ast.BasicLit:
		return true
	case *ast.ParenExpr:
		return isConstExpr(x.X, uses)
	case *ast.UnaryExpr:
		return isConstExpr(x.X, uses)
	case *ast.BinaryExpr:
		return isConstExpr(x.X, uses) && isConstExpr(x.Y, uses)
	case *ast.Ident:
		_, ok := uses[x].(*types.Const)
		return ok
	case *ast.CallExpr:
		id, ok := x.Fun.(*ast.Ident)
		return ok && seedBasicTypes[id.Name] && len(x.Args) == 1 && isConstExpr(x.Args[0], uses)
	}
	return false
}

// collectIdents records input identifier names under e. Call targets are
// excluded so conversion and function names cannot stand in for seed inputs.
func collectIdents(e ast.Expr, into map[string]bool) {
	ast.Inspect(e, func(n ast.Node) bool {
		if call, ok := n.(*ast.CallExpr); ok {
			for _, a := range call.Args {
				collectIdents(a, into)
			}
			return false
		}
		if id, ok := n.(*ast.Ident); ok {
			into[id.Name] = true
		}
		return true
	})
}

// seedViolations returns one message per math/rand seeding call with a
// non-constant argument lacking a logged input identifier. src may be nil to
// read the file at filename.
func seedViolations(filename string, src any) ([]string, error) {
	fset := token.NewFileSet()
	f, err := parser.ParseFile(fset, filename, src, parser.SkipObjectResolution)
	if err != nil {
		return nil, err
	}
	locals := map[string]bool{}
	for _, imp := range f.Imports {
		path, err := strconv.Unquote(imp.Path.Value)
		if err != nil {
			continue
		}
		def, ok := seedPackages[path]
		if !ok {
			continue
		}
		name := def
		if imp.Name != nil {
			name = imp.Name.Name
		}
		if name != "_" && name != "." {
			locals[name] = true
		}
	}
	if len(locals) == 0 {
		return nil, nil
	}
	// Collect partial bindings from this file without an importer. Missing
	// fixture/package symbols are expected. Only positive *types.Const bindings
	// exempt names; missing uses remain nonconstant. Ignoring Check errors here
	// does not establish full Go source validity.
	info := types.Info{Uses: map[*ast.Ident]types.Object{}}
	conf := types.Config{Error: func(error) {}}
	_, _ = conf.Check("seedcheck", fset, []*ast.File{f}, &info)
	var msgs []string
	for _, decl := range f.Decls {
		fn, ok := decl.(*ast.FuncDecl)
		if !ok || fn.Body == nil {
			continue
		}
		type site struct {
			pos    token.Pos
			inputs []map[string]bool
		}
		var sites []site
		logged := map[string]bool{}
		ast.Inspect(fn.Body, func(n ast.Node) bool {
			call, ok := n.(*ast.CallExpr)
			if !ok {
				return true
			}
			sel, ok := call.Fun.(*ast.SelectorExpr)
			if !ok {
				return true
			}
			if id, ok := sel.X.(*ast.Ident); ok && locals[id.Name] && seedConstructors[sel.Sel.Name] {
				s := site{pos: call.Pos()}
				for _, a := range call.Args {
					if isConstExpr(a, info.Uses) {
						continue
					}
					idents := map[string]bool{}
					collectIdents(a, idents)
					s.inputs = append(s.inputs, idents)
				}
				if len(s.inputs) > 0 {
					sites = append(sites, s)
				}
			}
			if seedLogMethods[sel.Sel.Name] {
				for _, a := range call.Args {
					collectIdents(a, logged)
				}
			}
			return true
		})
		for _, s := range sites {
			reported := true
			for _, idents := range s.inputs {
				argumentReported := false
				for name := range idents {
					if logged[name] {
						argumentReported = true
						break
					}
				}
				if !argumentReported {
					reported = false
					break
				}
			}
			if !reported {
				msgs = append(msgs, fmt.Sprintf("%s:%d: %s seeds math/rand from a non-constant value but never logs the seed; add t.Logf(\"seed=%%d\", seed) in the same function",
					filename, fset.Position(s.pos).Line, fn.Name.Name))
			}
		}
	}
	return msgs, nil
}

// scanSeeds walks every .go file below root (skipping testdata, vendor,
// node_modules and dot directories) and returns the seed violations.
func scanSeeds(root string) ([]string, error) {
	var msgs []string
	err := filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			switch name := d.Name(); {
			case p == root:
			case name == "testdata", name == "vendor", name == "node_modules", strings.HasPrefix(name, "."):
				return filepath.SkipDir
			}
			return nil
		}
		if !strings.HasSuffix(p, "_test.go") {
			return nil
		}
		m, err := seedViolations(p, nil)
		if err != nil {
			return fmt.Errorf("%s: %w", p, err)
		}
		msgs = append(msgs, m...)
		return nil
	})
	return msgs, err
}

func TestQA041RandomisedTestsReportSeed(t *testing.T) {
	msgs, err := scanSeeds(moduleRoot(t))
	if err != nil {
		t.Fatal(err)
	}
	for _, m := range msgs {
		t.Error(m)
	}
}

// The detector itself: planted violations must fire, and the compliant forms
// (logged seed, constant seed, unrelated lookalikes) must not.
func TestQA041SeedDetectorSeesPlantedViolations(t *testing.T) {
	const pre = "package p\nimport \"math/rand\"\n"
	const pre2 = "package p\nimport \"math/rand/v2\"\n"
	cases := []struct {
		name, src string
		want      int
	}{
		{"unlogged parameter seed", pre + "func f(seed int64) { _ = rand.NewSource(seed) }\n", 1},
		{"logged parameter seed", pre + "func f(t tb, seed int64) { t.Logf(\"seed=%d\", seed); _ = rand.NewSource(seed) }\n", 0},
		{"logged a different name", pre + "func f(t tb, seed int64) { t.Logf(\"x=%d\", 3); _ = rand.NewSource(seed) }\n", 1},
		{"constant literal", pre + "func f() { _ = rand.NewSource(1) }\n", 0},
		{"constant declaration", pre + "const s = 5\nfunc f() { _ = rand.NewSource(s) }\n", 0},
		{"loop variable logged in closure", pre + "func f(t tb) { for wi := 0; wi < 2; wi++ { go func() { _ = rand.NewSource(int64(wi) + 7) }(); t.Errorf(\"wi=%d\", wi) } }\n", 0},
		{"loop variable unlogged", pre + "func f(t tb) { for wi := 0; wi < 2; wi++ { _ = rand.NewSource(int64(wi) + 7) } }\n", 1},
		{"v2 PCG derived seed unlogged", pre2 + "func f(w int) { _ = rand.NewPCG(uint64(w)+1, 42) }\n", 1},
		{"v2 PCG derived seed logged", pre2 + "func f(t tb, w int) { t.Logf(\"w=%d\", w); _ = rand.NewPCG(uint64(w)+1, 42) }\n", 0},
		{"v2 PCG constant", pre2 + "func f() { _ = rand.NewPCG(1, 2) }\n", 0},
		{"aliased v2 import", "package p\nimport r \"math/rand/v2\"\nfunc f(s uint64) { _ = r.NewPCG(s, 1) }\n", 1},
		{"crypto-random seed unlogged", pre + "import crand \"crypto/rand\"\nimport \"encoding/binary\"\nfunc f() { var b [8]byte; crand.Read(b[:]); _ = rand.NewSource(int64(binary.LittleEndian.Uint64(b[:]))) }\n", 1},
		{"lookalike without rand import", "package p\nfunc f(seed int64) { _ = NewSource(seed) }\n", 0},
		{"package-level Seed call", pre + "func init() { rand.Seed(runSeed) }\nvar runSeed int64\n", 1},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got, err := seedViolations("x_test.go", c.src)
			if err != nil || len(got) != c.want {
				t.Fatalf("got %d violations (%v), want %d: %v", len(got), err, c.want, got)
			}
		})
	}
}

// Independent non-constant arguments each need a logged input identifier;
// conversion and function names shared by arguments are not seed inputs.
func TestQA041SeedDetectorRequiresEachNonconstantArgument(t *testing.T) {
	const pre = "package p\nimport \"math/rand/v2\"\n"
	const pre1 = "package p\nimport \"math/rand\"\n"
	cases := []struct {
		name, src string
		want      int
	}{
		{"PCG only first seed logged", pre + "func f(t tb, a, b uint64) { t.Logf(\"a=%d\", a); _ = rand.NewPCG(a, b) }\n", 1},
		{"PCG only second seed logged", pre + "func f(t tb, a, b uint64) { t.Logf(\"b=%d\", b); _ = rand.NewPCG(a, b) }\n", 1},
		{"PCG converted only first seed logged", pre + "func f(t tb, a, b int) { t.Logf(\"a=%d\", uint64(a)); _ = rand.NewPCG(uint64(a), uint64(b)) }\n", 1},
		{"PCG called only first seed logged", pre + "func input(s uint64) uint64 { return s }\nfunc f(t tb, a, b uint64) { t.Logf(\"a=%d\", input(a)); _ = rand.NewPCG(input(a), input(b)) }\n", 1},
		{"NewSource unrelated converted value logged", pre1 + "func f(t tb, seed, other int) { t.Logf(\"other=%d\", int64(other)); _ = rand.NewSource(int64(seed)) }\n", 1},
		{"NewSource unrelated called value logged", pre1 + "func derive(s int64) int64 { return s }\nfunc f(t tb, seed, other int64) { t.Logf(\"other=%d\", derive(other)); _ = rand.NewSource(derive(seed)) }\n", 1},
		{"PCG both converted seeds logged", pre + "func f(t tb, a, b int) { t.Logf(\"a=%d b=%d\", uint64(a), uint64(b)); _ = rand.NewPCG(uint64(a), uint64(b)) }\n", 0},
		{"PCG first seed logged second constant", pre + "func f(t tb, a uint64) { t.Logf(\"a=%d\", a); _ = rand.NewPCG(a, 42) }\n", 0},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got, err := seedViolations("x_test.go", c.src)
			if err != nil || len(got) != c.want {
				t.Fatalf("got %d violations (%v), want %d: %v", len(got), err, c.want, got)
			}
		})
	}
}

// Constant exemptions follow lexical bindings, including shadowing and closures.
func TestQA041SeedDetectorRespectsConstantScope(t *testing.T) {
	const pre = "package p\nimport \"math/rand\"\n"
	const pre2 = "package p\nimport \"math/rand/v2\"\n"
	cases := []struct {
		name, src string
		want      int
	}{
		{"unrelated function constant", pre + "func other() { const seed = 7; _ = seed }\nfunc f(seed int64) { _ = rand.NewSource(seed) }\n", 1},
		{"expired nested block constant", pre + "func f(seed int64) { { const seed = 7; _ = seed }; _ = rand.NewSource(seed) }\n", 1},
		{"package constant shadowed by parameter", pre + "const seed = 7\nfunc f(seed int64) { _ = rand.NewSource(seed) }\n", 1},
		{"package constant shadowed by short declaration", pre + "const seed = 7\nfunc f(input int64) { seed := input; _ = rand.NewSource(seed) }\n", 1},
		{"package constant shadowed by var declaration", pre + "const seed = 7\nfunc f(input int64) { var seed = input; _ = rand.NewSource(seed) }\n", 1},
		{"package constant shadowed by range variable", pre + "const seed = 7\nfunc f(seeds []int64) { for _, seed := range seeds { _ = rand.NewSource(seed) } }\n", 1},
		{"package constant shadowed by closure parameter", pre + "const seed = 7\nfunc f() { func(seed int64) { _ = rand.NewSource(seed) }(9) }\n", 1},
		{"PCG second argument masked by constant", pre2 + "const b = 7\nfunc f(t tb, a, b uint64) { t.Logf(\"a=%d\", a); _ = rand.NewPCG(a, b) }\n", 1},
		{"package constant declared after function", pre + "func f() { _ = rand.NewSource(seed) }\nconst seed = 7\n", 0},
		{"local constant", pre + "func f() { const seed = 7; _ = rand.NewSource(seed) }\n", 0},
		{"nested block constant within scope", pre + "func f() { { const seed = 7; _ = rand.NewSource(seed) } }\n", 0},
		{"captured local constant", pre + "func f() { const seed = 7; func() { _ = rand.NewSource(seed) }() }\n", 0},
		{"constant conversion arithmetic", pre + "const seed = 7\nfunc f() { _ = rand.NewSource(int64((seed + 3) * 2)) }\n", 0},
		{"logged shadowing parameter", pre + "const seed = 7\nfunc f(t tb, seed int64) { t.Logf(\"seed=%d\", seed); _ = rand.NewSource(seed) }\n", 0},
		{"PCG first argument logged second named constant", pre2 + "const b = 7\nfunc f(t tb, a uint64) { t.Logf(\"a=%d\", a); _ = rand.NewPCG(a, b) }\n", 0},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got, err := seedViolations("x_test.go", c.src)
			if err != nil || len(got) != c.want {
				t.Fatalf("got %d violations (%v), want %d: %v", len(got), err, c.want, got)
			}
		})
	}
}
