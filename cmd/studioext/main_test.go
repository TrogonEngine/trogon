package main

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"
)

func TestPinnedModule(t *testing.T) {
	for _, src := range []string{"github.com/team/tool@latest", "../tool@v1.0.0", "example.com/x/y@v1.2.3", "github.com/a/b@v2.0.0", "github.com/owner/repo@v1"} {
		if _, _, err := pinned(src); err == nil {
			t.Fatal(src)
		}
	}
	if _, _, err := pinned("github.com/owner/repo@v1.2.3"); err != nil {
		t.Fatal(err)
	}
}

func TestExtensionDistribution(t *testing.T) {
	root := t.TempDir()
	dir := filepath.Join(root, "workshop")
	exe := filepath.Join(root, "custom-studio")
	var out bytes.Buffer
	call := func(args ...string) {
		t.Helper()
		if err := run(t.Context(), args, &out); err != nil {
			t.Fatalf("%v: %v\n%s", args, err, out.String())
		}
	}
	call("new", dir, "github.com/example/workshop")
	if scaffold(dir, "github.com/example/replacement") == nil {
		t.Fatal("overwrote existing module")
	}
	if testing.Short() {
		return
	}
	t.Setenv("GOPROXY", "off")
	call("test", dir)
	call("install", exe, dir)
	if info, err := os.Stat(exe); err != nil || info.Size() == 0 {
		t.Fatal("missing custom Studio", err)
	}
	if err := run(t.Context(), []string{"install", exe, dir}, &out); err == nil {
		t.Fatal("overwrote existing binary")
	}
}
