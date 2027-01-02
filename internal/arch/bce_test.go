package arch_test

// Bounds-check elimination on kernels (docs/blueprint/04-go-native-
// strategy.md, section 4.2): the kernel packages are compiled with
// -d=ssa/check_bce/debug=1, which reports every bounds check the compiler
// keeps, and each must be on the allowlist tools/lint/bce.txt with its
// exact count per function.

import (
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"maps"
	"os"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"
)

// kernelPackages are the packages whose bounds checks are gated.
var kernelPackages = []string{"github.com/trogonengine/trogon/foundation/core/vec"}

// bceKey is one function's kind of bounds check in one package.
type bceKey struct{ Pkg, Func, Kind string }

func (k bceKey) String() string { return k.Pkg + " " + k.Func + " " + k.Kind }

var bceLineRE = regexp.MustCompile(`^(.+\.go):([0-9]+):[0-9]+: Found (IsInBounds|IsSliceInBounds)$`)

func TestKernelBoundsChecks(t *testing.T) {
	if testing.Short() {
		t.Skip("compiles the kernel packages twice; -short skips it")
	}
	allowed, err := readBCEAllowlist("tools/lint/bce.txt")
	if err != nil {
		t.Fatal(err)
	}
	for _, goarch := range []string{"amd64", "arm64"} {
		found := map[bceKey]int{}
		for _, pkg := range kernelPackages {
			out := goCommandCombined(t, []string{"GOOS=linux", "GOARCH=" + goarch, "CGO_ENABLED=0"},
				"build", "-gcflags="+pkg+"=-d=ssa/check_bce/debug=1", pkg)
			if err := parseBCE(pkg, out, found); err != nil {
				t.Fatal(err)
			}
		}
		for _, v := range compareBCE(found, allowed) {
			t.Errorf("linux/%s: %s", goarch, v)
		}
	}
}

// TestBoundsCheckRuleCatchesViolations proves the comparison fires.
func TestBoundsCheckRuleCatchesViolations(t *testing.T) {
	k := func(fn, kind string) bceKey { return bceKey{"p", fn, kind} }
	allowed := map[bceKey]int{k("lerp", "IsSliceInBounds"): 2}
	tests := []struct {
		name  string
		found map[bceKey]int
		want  string // substring of the single violation; "" for none
	}{
		{"exact", map[bceKey]int{k("lerp", "IsSliceInBounds"): 2}, ""},
		{"new function", map[bceKey]int{k("lerp", "IsSliceInBounds"): 2, k("mix", "IsInBounds"): 1}, "p mix IsInBounds: 1 bounds check"},
		{"new kind", map[bceKey]int{k("lerp", "IsSliceInBounds"): 2, k("lerp", "IsInBounds"): 1}, "p lerp IsInBounds: 1 bounds check"},
		{"more checks", map[bceKey]int{k("lerp", "IsSliceInBounds"): 3}, "3 bounds checks, the allowlist accepts 2"},
		{"fewer checks", map[bceKey]int{k("lerp", "IsSliceInBounds"): 1}, "lower the count"},
		{"none left", map[bceKey]int{}, "lower the count"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := compareBCE(tt.found, allowed)
			switch {
			case tt.want == "" && len(got) != 0:
				t.Errorf("unexpected violations: %q", got)
			case tt.want != "" && (len(got) != 1 || !strings.Contains(got[0], tt.want)):
				t.Errorf("violations = %q, want one containing %q", got, tt.want)
			}
		})
	}

	// The parser attributes each line of compiler output to its function.
	dir := t.TempDir()
	src := "package p\n\nfunc a(s []int) int {\n\treturn s[3]\n}\n\nfunc b(s []int) []int {\n\treturn s[1:]\n}\n"
	if err := os.WriteFile(dir+"/k.go", []byte(src), 0o644); err != nil {
		t.Fatal(err)
	}
	out := "# p\n" + dir + "/k.go:4:10: Found IsInBounds\n" + dir + "/k.go:8:10: Found IsSliceInBounds\n"
	found := map[bceKey]int{}
	if err := parseBCE("p", []byte(out), found); err != nil {
		t.Fatal(err)
	}
	want := map[bceKey]int{k("a", "IsInBounds"): 1, k("b", "IsSliceInBounds"): 1}
	if !maps.Equal(found, want) {
		t.Errorf("parsed %v, want %v", found, want)
	}
}

// compareBCE returns one message per function and kind whose count differs
// from the allowlist.
func compareBCE(found, allowed map[bceKey]int) []string {
	var out []string
	keys := slices.Collect(maps.Keys(found))
	for k := range allowed {
		if _, ok := found[k]; !ok {
			keys = append(keys, k)
		}
	}
	slices.SortFunc(keys, func(a, b bceKey) int { return strings.Compare(a.String(), b.String()) })
	for _, k := range keys {
		got, want := found[k], allowed[k]
		switch {
		case got > want && want == 0:
			out = append(out, fmt.Sprintf("%s: %d bounds check(s) not on the allowlist tools/lint/bce.txt; "+
				"restructure the kernel (reslice inputs before the loop) or allowlist it with a reason", k, got))
		case got > want:
			out = append(out, fmt.Sprintf("%s: %d bounds checks, the allowlist accepts %d", k, got, want))
		case got < want:
			out = append(out, fmt.Sprintf("%s: %d bounds checks, the allowlist accepts %d; lower the count in tools/lint/bce.txt", k, got, want))
		}
	}
	return out
}

// parseBCE adds the compiler's check_bce reports to found, attributed to
// the function each reported line is in.
func parseBCE(pkg string, out []byte, found map[bceKey]int) error {
	files := map[string]*fileFuncs{}
	for line := range strings.Lines(string(out)) {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		m := bceLineRE.FindStringSubmatch(line)
		if m == nil {
			return fmt.Errorf("unexpected compiler output: %q", line)
		}
		ff := files[m[1]]
		if ff == nil {
			var err error
			if ff, err = loadFileFuncs(m[1]); err != nil {
				return err
			}
			files[m[1]] = ff
		}
		n, _ := strconv.Atoi(m[2])
		found[bceKey{pkg, ff.at(n), m[3]}]++
	}
	return nil
}

// fileFuncs maps lines of one file to the functions that hold them.
type fileFuncs struct {
	names      []string
	start, end []int
}

func loadFileFuncs(name string) (*fileFuncs, error) {
	fset := token.NewFileSet()
	f, err := parser.ParseFile(fset, name, nil, parser.SkipObjectResolution)
	if err != nil {
		return nil, err
	}
	ff := &fileFuncs{}
	for _, d := range f.Decls {
		if fd, ok := d.(*ast.FuncDecl); ok {
			ff.names = append(ff.names, fd.Name.Name)
			ff.start = append(ff.start, fset.Position(fd.Pos()).Line)
			ff.end = append(ff.end, fset.Position(fd.End()).Line)
		}
	}
	return ff, nil
}

func (ff *fileFuncs) at(line int) string {
	for i, n := range ff.names {
		if ff.start[i] <= line && line <= ff.end[i] {
			return n
		}
	}
	return "(package level)"
}

// readBCEAllowlist reads tools/lint/bce.txt.
func readBCEAllowlist(name string) (map[bceKey]int, error) {
	data, err := os.ReadFile(name)
	if err != nil {
		return nil, err
	}
	out := map[bceKey]int{}
	n := 0
	for line := range strings.Lines(string(data)) {
		n++
		f := strings.Fields(line)
		if len(f) == 0 || strings.HasPrefix(f[0], "#") {
			continue
		}
		count, err := strconv.Atoi(f[min(3, len(f)-1)])
		if len(f) < 5 || err != nil || count <= 0 || (f[2] != "IsInBounds" && f[2] != "IsSliceInBounds") {
			return nil, fmt.Errorf("%s:%d: want <package> <function> <IsInBounds|IsSliceInBounds> <count> <reason>", name, n)
		}
		out[bceKey{f[0], f[1], f[2]}] = count
	}
	return out, nil
}

// goCommandCombined runs the go command in the module root and returns
// its combined output; the compiler writes check_bce reports to stderr.
func goCommandCombined(t *testing.T, env []string, args ...string) []byte {
	t.Helper()
	cmd := goCmd(t, env, args...)
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("go %s: %v\n%s", strings.Join(args, " "), err, out)
	}
	return out
}
