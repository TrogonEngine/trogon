package main

import (
	"io"
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

// TestOutputMode checks that other users can read a new pak or sky, and
// that baking again keeps the mode the file has.
func TestOutputMode(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("no permission bits")
	}
	root := t.TempDir()
	writePakTree(t, root)
	for _, c := range []struct {
		name, out string
		args      []string
	}{
		{"pak", "game.pak", []string{"pak", "-root", root}},
		{"sky", "sky.ibl", []string{"sky", "-size", "8"}},
	} {
		t.Run(c.name, func(t *testing.T) {
			dst := filepath.Join(t.TempDir(), c.out)
			args := append(c.args, "-out", dst)
			if c.name == "sky" {
				args = append(args, "testdata/sky_day.hdr")
			}
			bake := func(want os.FileMode) {
				t.Helper()
				if err := run(args, io.Discard); err != nil {
					t.Fatal(err)
				}
				info, err := os.Stat(dst)
				if err != nil {
					t.Fatal(err)
				}
				if got := info.Mode().Perm(); got != want {
					t.Errorf("mode %#o, want %#o", got, want)
				}
			}
			bake(0o644)
			if err := os.Chmod(dst, 0o640); err != nil {
				t.Fatal(err)
			}
			bake(0o640)
		})
	}
}
