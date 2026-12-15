package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// TestNewGame creates a project beside the checkout, as a new user does,
// then vets, tests and builds it as a module of its own, offline.
func TestNewGame(t *testing.T) {
	if testing.Short() {
		t.Skip("builds a whole game")
	}
	root, err := engineRoot()
	if err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(t.TempDir(), "my game") // a space in the path
	if err := create(root, dir, "example.com/mygame", true); err != nil {
		t.Fatal(err)
	}
	for _, args := range [][]string{
		{"vet", "./..."}, {"test", "-count=1", "./..."}, {"build", "-trimpath", "-o", "mygame", "."},
	} {
		cmd := exec.Command("go", args...)
		cmd.Dir = dir
		for _, v := range os.Environ() {
			if !strings.HasPrefix(v, "GOWORK=") && !strings.HasPrefix(v, "GOFLAGS=") {
				cmd.Env = append(cmd.Env, v)
			}
		}
		cmd.Env = append(cmd.Env, "GOPROXY=off", "CGO_ENABLED=0", "GOFLAGS=-buildvcs=false")
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("go %s: %v\n%s", strings.Join(args, " "), err, out)
		}
	}
	if info, err := os.Stat(filepath.Join(dir, "mygame")); err != nil || info.Mode()&0o111 == 0 {
		t.Fatal("no program", err)
	}
	if err := filepath.WalkDir(dir, func(file string, d os.DirEntry, err error) error {
		if err != nil || d.IsDir() || filepath.Ext(file) != ".go" {
			return err
		}
		data, err := os.ReadFile(file)
		if strings.Contains(string(data), imported) {
			t.Errorf("%s still imports the template", file)
		}
		return err
	}); err != nil {
		t.Fatal(err)
	}
}

func TestNewGameRefuses(t *testing.T) {
	root, err := engineRoot()
	if err != nil {
		t.Fatal(err)
	}
	full := t.TempDir()
	mine := filepath.Join(full, "mine.txt")
	if err := os.WriteFile(mine, []byte("mine"), 0o600); err != nil {
		t.Fatal(err)
	}
	if create(root, full, "example.com/mygame", true) == nil {
		t.Error("wrote into a directory with files")
	}
	for _, bad := range []string{"", "my game", "../x", "a//b", "a\nreplace x => y"} {
		if create(root, filepath.Join(t.TempDir(), "new"), bad, true) == nil {
			t.Errorf("accepted module path %q", bad)
		}
	}
}

func TestGoModKeepsForks(t *testing.T) {
	root, err := engineRoot()
	if err != nil {
		t.Fatal(err)
	}
	mod, err := os.ReadFile(filepath.Join(root, "go.mod"))
	if err != nil {
		t.Fatal(err)
	}
	got := goMod(string(mod), "example.com/mygame", "v1.2.3")
	for _, want := range []string{"module example.com/mygame\n", "\t" + engine + " v1.2.3\n"} {
		if !strings.Contains(got, want) {
			t.Errorf("no %q", want)
		}
	}
	if strings.Contains(got, "tool (") || strings.Count(got, "=>") != strings.Count(string(mod), "=>") {
		t.Errorf("wrong tools or replacements:\n%s", got)
	}
}
