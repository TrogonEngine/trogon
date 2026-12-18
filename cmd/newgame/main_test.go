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
		{"run", "./cmd/cubeplayer"},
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
	// Exercise the real pack adapter and the script runtime from outside
	// the game directory. Each invocation reloads the saved preferences.
	for _, step := range []struct {
		args []string
		want string
	}{
		{[]string{"install", filepath.Join(dir, "examples", "quickstep")}, `"quickstep"`},
		{[]string{"verify"}, "Enabled mods verified."},
		{[]string{"order", "quickstep", "cubeplayer"}, `1  "quickstep"`},
		{[]string{"disable", "quickstep"}, `off  "quickstep"`},
		{[]string{"list"}, `1  "cubeplayer"`},
		{[]string{"enable", "quickstep"}, `1  "quickstep"`},
		{[]string{"list"}, `2  "cubeplayer"`},
		{[]string{"profile", "save", "initial"}, `2  "cubeplayer"`},
		{[]string{"install", filepath.Join(dir, "examples", "longroad")}, "requires unavailable mod"},
		{[]string{"install", filepath.Join(dir, "examples", "courier")}, `"courier"`},
		{[]string{"verify"}, "Enabled mods verified."},
		{[]string{"schema"}, `"location"`},
		{[]string{"records", "courier:bell"}, `"x": 2`},
		{[]string{"conflicts"}, `"winner": "longroad"`},
		{[]string{"install", filepath.Join(dir, "examples", "crew")}, `"crew"`},
		{[]string{"install", filepath.Join(dir, "examples", "watch")}, `"watch"`},
		{[]string{"verify"}, "Enabled mods verified."},
		{[]string{"refs", "watch:post"}, `"from": "crew:ada"`},
		{[]string{"records", "crew:east"}, `"x": 2`},
		{[]string{"profile", "use", "initial"}, `off  "courier"`},
	} {
		cmd := exec.Command(filepath.Join(dir, "mygame"), append([]string{"mods"}, step.args...)...)
		cmd.Dir = t.TempDir()
		if out, err := cmd.CombinedOutput(); err != nil || !strings.Contains(string(out), step.want) {
			t.Fatalf("mods %v: expected %q, got %v\n%s", step.args, step.want, err, out)
		}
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
	for _, bad := range []string{"", engine, "my game", "../x", "a//b", "a\nreplace x => y"} {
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
	if strings.Contains(got, "tool (") || strings.Contains(got, "=>") {
		t.Errorf("a tool or a replacement:\n%s", got)
	}
}

// The last component of a module path is also a common source directory
// name. A fresh git add must include all game files regardless of that name.
func TestNewGameTracksSources(t *testing.T) {
	root, err := engineRoot()
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"game", "scenes", "go.mod", "main.go"} {
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			if err := create(root, dir, "example.com/"+name, true); err != nil {
				t.Fatal(err)
			}
			if out, err := exec.Command("git", "-C", dir, "init", "-q").CombinedOutput(); err != nil {
				t.Fatalf("git init: %v\n%s", err, out)
			}
			ignored, err := exec.Command("git", "-C", dir, "ls-files", "--others", "--ignored", "--exclude-per-directory=.gitignore").Output()
			if err != nil {
				t.Fatal(err)
			}
			if string(ignored) != "go.work\n" {
				t.Errorf("ignored %q, want only go.work", ignored)
			}
		})
	}
}

func TestNextSteps(t *testing.T) {
	const cd = "\tcd -- 'player'\\''s game'\n"
	if got := nextSteps("player's game", true); got != cd+"\tGOWORK=off go mod tidy\n\tGOWORK=off go test ./...\n\tGOWORK=off go run .\n" {
		t.Fatalf("pinned instructions: %q", got)
	}
	if got := nextSteps("player's game", false); got != cd+"\tgo test ./...\n\tgo run .\n" {
		t.Fatalf("workspace instructions: %q", got)
	}
}
