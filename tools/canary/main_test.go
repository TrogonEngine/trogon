package main

import (
	"os"
	"path/filepath"
	"slices"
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
