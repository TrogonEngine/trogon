package main

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func TestRepoURL(t *testing.T) {
	for mod, want := range map[string]string{
		"github.com/gogpu/wgpu":           "https://github.com/gogpu/wgpu",
		"github.com/go-gl/mathgl":         "https://github.com/go-gl/mathgl",
		"github.com/go-gl/glfw/v3.3/glfw": "https://github.com/go-gl/glfw",
	} {
		if got := repoURL(mod); got != want {
			t.Errorf("repoURL(%q) = %q, want %q", mod, got, want)
		}
	}
}

func TestMoved(t *testing.T) {
	before := "example.com/main\na v1.0.0\nb v1.0.0\n"
	after := "example.com/main\na v1.1.0\nb v1.0.0\nc v0.1.0\n"
	got := moved(before, after)
	want := []string{"a v1.0.0 -> v1.1.0", "c (none) -> v0.1.0"}
	if !slices.Equal(got, want) {
		t.Errorf("moved = %q, want %q", got, want)
	}
}

func TestCopyTree(t *testing.T) {
	top, err := output("", nil, "git", "rev-parse", "--show-toplevel")
	if err != nil {
		t.Skip("not in a git checkout:", err)
	}
	dst := t.TempDir()
	if err := copyTree(filepath.Clean(top[:len(top)-1]), dst); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"go.mod", "go.sum", "tools/canary/main.go"} {
		if _, err := os.Stat(filepath.Join(dst, name)); err != nil {
			t.Errorf("the copy has no %s: %v", name, err)
		}
	}
}

func TestCheckGPUPatches(t *testing.T) {
	if _, err := exec.LookPath("bash"); err != nil {
		t.Skip("patchstatus requires bash")
	}
	dir := t.TempDir()
	write := func(path, data string) {
		t.Helper()
		path = filepath.Join(dir, path)
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(data), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	const mod = "module example.com/game\n\ngo 1.25\n"
	write("gpu/go.mod", "module github.com/trogonengine/gpu\n\ngo 1.25\n")
	write("go.mod", mod+"require github.com/trogonengine/gpu v0.2.3\nreplace github.com/trogonengine/gpu => ./gpu\n")
	write("tools/forks/patchstatus.sh", "echo \"$1 $2\" && test -f \"$3\"\n")
	write("tools/forks/wgpu/patches/metal.patch", "")
	env := []string{"GOWORK=off", "GOPROXY=off"}
	var out bytes.Buffer
	r := report{w: &out}
	r.checkGPUPatches(dir, env)
	if r.steps != 1 || r.failed != 0 || !strings.Contains(out.String(), "github.com/trogonengine/gpu v0.2.3") {
		t.Fatalf("expected one check against the selected GPU fork, got %q", out.String())
	}

	write("go.mod", mod)
	out.Reset()
	r = report{w: &out}
	r.checkGPUPatches(dir, env)
	if r.steps != 1 || r.failed != 1 || !strings.Contains(out.String(), "resolve github.com/trogonengine/gpu") {
		t.Fatalf("expected a visible failure for a missing fork, got %q", out.String())
	}
}
