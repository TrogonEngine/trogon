package trogon_test

// Every range-over-func iterator is benchmarked for zero allocations
// (docs/blueprint/04-go-native-strategy.md, section 4.6). The test finds
// every exported function or method of the module that returns an
// iterator (iter.Seq, iter.Seq2 or a func(yield func(...) bool)) and checks
// that iteratorGates lists it, that its allocation test and benchmark
// exist, and that tools/lint/benchgates.txt gates both at zero.

import (
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
)

// iterGate names the allocation test (testing.AllocsPerRun, asserting 0)
// and the benchmark of one iterator, both in the iterator's package.
type iterGate struct{ Test, Bench string }

// iteratorGates lists every exported iterator of the module, keyed as
// "<package dir>.<Func>" or "<package dir>.<Type>.<Method>".
var iteratorGates = map[string]iterGate{
	"core.Arena.All": {"TestArenaAllAllocs", "BenchmarkArenaAll"},
}

func TestIteratorsAreGated(t *testing.T) {
	found := map[string]string{} // key -> package dir
	pkgs := map[string]string{}
	for mod, root := range sdkRoots(t) {
		err := walkModuleGoFiles(root, func(name string) error {
			if strings.HasSuffix(name, "_test.go") {
				return nil
			}
			src, err := os.ReadFile(name)
			if err != nil {
				return err
			}
			dir := filepath.Dir(name)
			rel, err := filepath.Rel(root, dir)
			if err != nil {
				return err
			}
			pkg := mod
			if rel != "." {
				pkg += "/" + filepath.ToSlash(rel)
			}
			pkgs[dir] = pkg
			keys, err := exportedIterators(name, src)
			if err != nil {
				return err
			}
			for _, k := range keys {
				found[strings.TrimPrefix(architecturePath(pkg), modulePath+"/")+"."+k] = dir
			}
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
	}
	if len(found) == 0 {
		t.Fatal("found no iterator; core.Arena.All exists, so the scan is broken")
	}

	gates, err := os.ReadFile("tools/lint/benchgates.txt")
	if err != nil {
		t.Fatal(err)
	}
	for key, dir := range found {
		g, ok := iteratorGates[key]
		if !ok {
			t.Errorf("%s returns an iterator but iteratorGates does not list it: add an AllocsPerRun test asserting 0 and a benchmark, list them here and gate them in tools/lint/benchgates.txt", key)
			continue
		}
		tests := testFuncs(t, dir)
		pkg := pkgs[dir]
		for _, name := range []string{g.Test, g.Bench} {
			if !slices.Contains(tests, name) {
				t.Errorf("%s: %s not found in the _test.go files of %s", key, name, dir)
			}
		}
		if !hasGateLine(string(gates), "test", pkg, g.Test) {
			t.Errorf("%s: tools/lint/benchgates.txt has no line: test %s %s", key, pkg, g.Test)
		}
		if !hasGateLine(string(gates), "bench", pkg, g.Bench, "0") {
			t.Errorf("%s: tools/lint/benchgates.txt has no line: bench %s %s 0", key, pkg, g.Bench)
		}
	}
	for key := range iteratorGates {
		if _, ok := found[key]; !ok {
			t.Errorf("iteratorGates lists %s, which is not an exported iterator any more; remove it", key)
		}
	}
}

// TestIteratorScanFindsIterators proves the scan sees each iterator shape.
func TestIteratorScanFindsIterators(t *testing.T) {
	src := `package p

import (
	"iter"
	it "iter"
)

type Set[T any] struct{}
type list struct{}

func (s *Set[T]) All() iter.Seq[T]                    { return nil }
func (s Set[T]) Pairs() it.Seq2[int, T]               { return nil }
func (*list) Each() func(yield func(int) bool)        { return nil }
func Walk(n int) func(func(int, string) bool)         { return nil }
func Keys() iter.Seq[string]                          { return nil }
func hidden() iter.Seq[int]                           { return nil }
func (s *Set[T]) Len() int                            { return 0 }
func Visit(f func(int) bool)                          {}
func Callback() func(int) bool                        { return nil }
func Both() (iter.Seq[int], error)                    { return nil, nil }
`
	got, err := exportedIterators("p.go", []byte(src))
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"Keys", "Set.All", "Set.Pairs", "Walk", "list.Each"}
	slices.Sort(got)
	if !slices.Equal(got, want) {
		t.Errorf("found %q, want %q", got, want)
	}
}

// exportedIterators returns the exported functions and methods of a file
// that return a single iterator, as Func or Type.Method.
func exportedIterators(name string, src []byte) ([]string, error) {
	f, err := parser.ParseFile(token.NewFileSet(), name, src, parser.SkipObjectResolution)
	if err != nil {
		return nil, err
	}
	iterNames := map[string]bool{}
	for _, spec := range f.Imports {
		if p, _ := strconv.Unquote(spec.Path.Value); p == "iter" {
			n := "iter"
			if spec.Name != nil {
				n = spec.Name.Name
			}
			iterNames[n] = true
		}
	}
	var out []string
	for _, d := range f.Decls {
		fd, ok := d.(*ast.FuncDecl)
		if !ok || !fd.Name.IsExported() || fd.Type.Results == nil || len(fd.Type.Results.List) != 1 ||
			len(fd.Type.Results.List[0].Names) > 1 || !isIterType(fd.Type.Results.List[0].Type, iterNames) {
			continue
		}
		key := fd.Name.Name
		if fd.Recv != nil && len(fd.Recv.List) == 1 {
			key = recvName(fd.Recv.List[0].Type) + "." + key
		}
		out = append(out, key)
	}
	return out, nil
}

// isIterType reports whether e is iter.Seq[...], iter.Seq2[...] or a func
// taking one func(...) bool and returning nothing.
func isIterType(e ast.Expr, iterNames map[string]bool) bool {
	switch x := e.(type) {
	case *ast.IndexExpr:
		return isIterType(x.X, iterNames)
	case *ast.IndexListExpr:
		return isIterType(x.X, iterNames)
	case *ast.SelectorExpr:
		id, ok := x.X.(*ast.Ident)
		return ok && iterNames[id.Name] && (x.Sel.Name == "Seq" || x.Sel.Name == "Seq2")
	case *ast.FuncType:
		if x.Results != nil && len(x.Results.List) > 0 || x.Params == nil || len(x.Params.List) != 1 {
			return false
		}
		yield, ok := x.Params.List[0].Type.(*ast.FuncType)
		if !ok || yield.Results == nil || len(yield.Results.List) != 1 {
			return false
		}
		b, ok := yield.Results.List[0].Type.(*ast.Ident)
		return ok && b.Name == "bool"
	}
	return false
}

// recvName returns the type name of a method receiver.
func recvName(e ast.Expr) string {
	for {
		switch x := e.(type) {
		case *ast.StarExpr:
			e = x.X
		case *ast.IndexExpr:
			e = x.X
		case *ast.IndexListExpr:
			e = x.X
		case *ast.Ident:
			return x.Name
		default:
			return "?"
		}
	}
}

// testFuncs returns the names of the top-level functions in a directory's
// _test.go files.
func testFuncs(t *testing.T, dir string) []string {
	t.Helper()
	files, err := filepath.Glob(filepath.Join(dir, "*_test.go"))
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, name := range files {
		f, err := parser.ParseFile(token.NewFileSet(), name, nil, parser.SkipObjectResolution)
		if err != nil {
			t.Fatal(err)
		}
		for _, d := range f.Decls {
			if fd, ok := d.(*ast.FuncDecl); ok && fd.Recv == nil {
				names = append(names, fd.Name.Name)
			}
		}
	}
	return names
}

// hasGateLine reports whether the gates file has a line with exactly these
// fields.
func hasGateLine(gates string, fields ...string) bool {
	for line := range strings.Lines(gates) {
		if slices.Equal(strings.Fields(line), fields) {
			return true
		}
	}
	return false
}

func TestIteratorWalkUsesModuleSources(t *testing.T) {
	root := t.TempDir()
	for _, rel := range []string{"arena.go", "tools/vendor/acme/arena.go", "vendor/a/arena.go", "vendorized/owned.go"} {
		file := filepath.Join(root, rel)
		if err := os.MkdirAll(filepath.Dir(file), 0755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(file, []byte("package example"), 0644); err != nil {
			t.Fatal(err)
		}
	}
	var got []string
	if err := walkModuleGoFiles(root, func(name string) error {
		rel, err := filepath.Rel(root, name)
		got = append(got, filepath.ToSlash(rel))
		return err
	}); err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(got, []string{"arena.go", "vendorized/owned.go"}) {
		t.Fatal(got)
	}
}

// Scan each module's own Go sources. Vendored copies belong to their
// original modules and would otherwise be counted again under each owner.
func walkModuleGoFiles(root string, fn func(name string) error) error {
	return filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			if p == root {
				return nil
			}
			base := path.Base(filepath.ToSlash(p))
			if base == "vendor" || base == "testdata" || strings.HasPrefix(base, ".") || strings.HasPrefix(base, "_") {
				return filepath.SkipDir
			}
			if _, err := os.Stat(filepath.Join(p, "go.mod")); err == nil {
				return filepath.SkipDir
			}
			return nil
		}
		if strings.HasSuffix(p, ".go") {
			return fn(p)
		}
		return nil
	})
}
