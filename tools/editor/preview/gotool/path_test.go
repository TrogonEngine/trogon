package gotool

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

func TestCompilerWrapper(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the local wrapper is a shell script")
	}
	root := t.TempDir()
	t.Chdir(root)
	const version = "go1.27.5-trogon9"
	file := filepath.Join(root, "trogon", "go")
	if got := compilerWrapper(version, root); got != "go" {
		t.Fatal("missing wrapper", got)
	}
	if err := os.Mkdir(filepath.Dir(file), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(file, []byte("#!/bin/sh\nexit 0\n"), 0755); err != nil {
		t.Fatal(err)
	}
	if got := compilerWrapper(version, root); got != file {
		t.Fatal(got)
	}
	for _, tc := range []struct{ version, root string }{{version, "."}, {version, ""}, {"go1.27.5", root}} {
		if got := compilerWrapper(tc.version, tc.root); got != "go" {
			t.Fatal("unexpected wrapper", tc, got)
		}
	}
}
