package livego

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/trogonengine/trogon/content/plugin"
)

func TestProgramSelectsOnlyReachableDeclarations(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("GOWORK", "off")
	write := func(file, src string) {
		t.Helper()
		if err := os.MkdirAll(filepath.Dir(file), 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(file, []byte(src), 0600); err != nil {
			t.Fatal(err)
		}
	}
	write(filepath.Join(dir, "go.mod"), "module game.test\n\ngo 1.27\n")
	write(filepath.Join(dir, "values", "v2", "state.go"), "package motion\ntype State struct { X float64 }")
	file := filepath.Join(dir, "rule.go")
	const src = `package rules

import (
    m "math"
    "game.test/values/v2"
    "strings"
)

func Other(n string) string { return strings.ToLower(n) }
func X() {}
func Move(s motion.State) motion.State {
    Other := func(n float64) float64 { return n + 1 }
    return motion.State{X: m.Max(0, Other(step(s.X)))}
}
func step(x float64) float64 {
    f := scale
    return f(x)
}
func scale(x float64) float64 { return x * 2 }
`
	build := func(data string) plugin.LiveSource {
		t.Helper()
		write(file, data)
		p, err := program(t.Context(), file, "Move")
		if err != nil {
			t.Fatal(err)
		}
		return p
	}
	initial := build(src)
	if _, ok := initial.Packages[filepath.Join(dir, "values", "v2")]; len(initial.Packages) != 1 || !ok {
		t.Fatalf("wrong helper watches: %v", initial.Packages)
	}
	code := string(initial.Source)
	for _, required := range []string{`import m "math"`, `import motion "game.test/values/v2"`, "func Move(", "func step(", "func scale("} {
		if !strings.Contains(code, required) {
			t.Errorf("missing %s in %s", required, code)
		}
	}
	if strings.Contains(code, "func Other(") || strings.Contains(code, "func X(") || strings.Contains(code, `"strings"`) {
		t.Fatal("unrelated declaration or import in worker", code)
	}
	edited := strings.Replace(src, "return strings.ToLower(n)", "\nreturn strings.ToUpper(n)\n", 1)
	sibling := build(edited)
	if initial.Fingerprint != sibling.Fingerprint || string(initial.Source) == string(sibling.Source) {
		t.Fatal("source locations should change without invalidating the worker")
	}
	helper := build(strings.Replace(edited, "x * 2", "x * 3", 1))
	if helper.Fingerprint == sibling.Fingerprint {
		t.Fatal("transitive helper edit did not invalidate the worker")
	}
}

func TestProgramRecursionAndSelectors(t *testing.T) {
	file := filepath.Join(t.TempDir(), "recursive.go")
	const src = `package rules
func Move(n int64) int64 {
	s := struct{Value int64}{Value: n}
	return odd(s.Value)
}
func Value(n int64) int64 { return n }
func odd(n int64) int64 { if n == 0 {return 0}; return even(n-1) }
func even(n int64) int64 { if n == 0 {return 1}; return odd(n-1) }
`
	if err := os.WriteFile(file, []byte(src), 0600); err != nil {
		t.Fatal(err)
	}
	p, err := program(t.Context(), file, "Move")
	if err != nil {
		t.Fatal(err)
	}
	code := string(p.Source)
	if strings.Count(code, "func odd(") != 1 || strings.Count(code, "func even(") != 1 || strings.Contains(code, "func Value(") {
		t.Fatal(code)
	}
}
