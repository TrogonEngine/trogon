package project

import (
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"testing"
)

func writeFiles(t *testing.T, root string, files map[string]string) {
	t.Helper()
	for name, data := range files {
		path := filepath.Join(root, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(data), 0o600); err != nil {
			t.Fatal(err)
		}
	}
}

func TestPrograms(t *testing.T) {
	root := t.TempDir()
	writeFiles(t, root, map[string]string{
		"main.go":                         "// Game.\npackage main\n",
		"cmd/game/main.go":                "package main\nfunc main() {}\n",
		"play/play.go":                    "package play\n",
		"tool/gen.go":                     "//go:build ignore\n\npackage main\n",
		"only/main_test.go":               "package main\n",
		".hidden/main.go":                 "package main\n",
		"testdata/main.go":                "package main\n",
		"tools/placements/stairs/main.go": "package main\nfunc main() {}\n",
		"broken/main.go":                  "packag",
	})
	got, err := Programs(root)
	if err != nil || !slices.Equal(got, []string{".", "cmd/game"}) {
		t.Fatal(got, err)
	}
	if dir, err := ProgramDir(root, "cmd/game"); err != nil || dir != filepath.Join(root, "cmd", "game") {
		t.Fatal(dir, err)
	}
	for _, name := range []string{"", "..", "../x", "/bin", "cmd/../..", `cmd\game`, "play", "main.go", "missing", "a,b", "tools/placements/stairs"} {
		if dir, err := ProgramDir(root, name); err == nil {
			t.Error(name, "gave", dir)
		}
	}
	for _, name := range []string{"..", "/bin", "a/../../b"} {
		s := DefaultSettings()
		s.GameProgram = name
		if s.Validate() == nil {
			t.Error("settings accept", name)
		}
	}
}

func TestProgramLinkOutside(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("links need rights on Windows")
	}
	root, other := t.TempDir(), t.TempDir()
	writeFiles(t, other, map[string]string{"main.go": "package main\n"})
	if err := os.Symlink(other, filepath.Join(root, "game")); err != nil {
		t.Fatal(err)
	}
	if dir, err := ProgramDir(root, "game"); err == nil {
		t.Fatal("a link leads out of the project to", dir)
	}
	if got, err := Programs(root); err != nil || len(got) != 0 {
		t.Fatal(got, err)
	}
}
