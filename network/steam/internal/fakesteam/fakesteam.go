// Package fakesteam builds a stand-in for the Steam library, for tests. It
// keeps its state in memory and never contacts Steam.
package fakesteam

import (
	_ "embed"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"testing"
)

// Source is the C code of the library. It is written from scratch and has
// nothing from Valve's SDK but the names and layouts a caller sees.
//
//go:embed testdata/steam.c
var Source string

// Build compiles the library into a folder of its own and returns its path.
// Each library starts empty. defines are for the compiler, such as RESTART=1:
// see the start of the source. The test is skipped where that is not possible.
func Build(t testing.TB, defines ...string) string {
	t.Helper()
	if runtime.GOOS != "linux" || runtime.GOARCH != "amd64" {
		t.Skip("the fake Steam library is built on Linux x86-64 only")
	}
	cc, err := exec.LookPath("cc")
	if err != nil {
		t.Skip("no C compiler")
	}
	dir := t.TempDir()
	source, lib := filepath.Join(dir, "steam.c"), filepath.Join(dir, "libsteam_api.so")
	if err := os.WriteFile(source, []byte(Source), 0o600); err != nil {
		t.Fatal(err)
	}
	args := []string{"-shared", "-fPIC", "-O1", "-Wall", "-Werror", "-Wl,-Bsymbolic", "-o", lib, source}
	for _, d := range defines {
		args = append(args, "-D"+d)
	}
	if out, err := exec.Command(cc, args...).CombinedOutput(); err != nil {
		t.Fatalf("build the fake library: %v\n%s", err, out)
	}
	return lib
}
