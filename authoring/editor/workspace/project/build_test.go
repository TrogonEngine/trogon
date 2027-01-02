package project

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"testing/fstest"
)

func TestBuild(t *testing.T) {
	t.Setenv("GOWORK", "off")
	t.Setenv("GOFLAGS", "")
	root, out := t.TempDir(), t.TempDir()
	writeFiles(t, root, map[string]string{
		"go.mod":                "module example.test/game\n\ngo 1.27\n",
		"main.go":               "package main\n\nimport (\n\t\"fmt\"\n\t\"os\"\n)\n\nfunc main() {\n\tb, _ := os.ReadFile(\"scenes/main.scene\")\n\tfmt.Print(string(b))\n}\n",
		SettingsFile:            "{}\n",
		"scenes/main.scene":     "hello",
		"scenes/helper.go":      "package scenes\n",
		".engine/journal/x":     "secret",
		"assets/.hidden/x":      "secret",
		"assets/tree.gltf.meta": "{}",
	})
	b := Build{Root: root, Program: root, Name: "My game!", Out: out, Target: Targets[HostTarget()]}
	var steps []string
	b.Step = func(text string, _, _ int) { steps = append(steps, text) }
	folder, err := b.Run(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if filepath.Dir(folder) != out || !strings.HasPrefix(filepath.Base(folder), "My-game-") || len(steps) < 3 {
		t.Fatal(folder, steps)
	}
	exe := filepath.Join(folder, "My-game")
	if b.Target.OS == "windows" {
		exe += ".exe"
	}
	cmd := exec.Command(exe)
	cmd.Dir = folder
	if said, err := cmd.Output(); err != nil || string(said) != "hello" {
		t.Fatalf("%q %v", said, err)
	}
	for _, name := range []string{"main.go", "go.mod", "scenes/helper.go", ".engine", "assets/.hidden"} {
		if _, err := os.Lstat(filepath.Join(folder, name)); err == nil {
			t.Error(name, "is in the game")
		}
	}
	if _, err := os.Stat(filepath.Join(folder, "assets", "tree.gltf.meta")); err != nil {
		t.Error(err)
	}

	// An older build stays as it is.
	second, err := b.Run(t.Context())
	if err != nil || second != folder+"-2" {
		t.Fatal(second, err)
	}

	// What goes wrong leaves nothing behind.
	count := func() int {
		list, err := os.ReadDir(out)
		if err != nil {
			t.Fatal(err)
		}
		return len(list)
	}
	writeFiles(t, root, map[string]string{"main.go": "package main\n\nfunc main() { missing() }\n"})
	if _, err := b.Run(t.Context()); err == nil || !strings.Contains(err.Error(), "main.go:3") || count() != 2 {
		t.Fatal(err, count())
	}
	stopped, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := b.Run(stopped); !errors.Is(err, context.Canceled) || count() != 2 {
		t.Fatal(err, count())
	}
	t.Setenv("TROGON_GO", "")
	t.Setenv("PATH", "")
	if _, err := b.Run(t.Context()); err == nil || !strings.Contains(err.Error(), "go.dev/dl") {
		t.Fatal(err)
	}
	b.Out = filepath.Join(root, "scenes")
	if _, err := b.Run(t.Context()); err == nil || !strings.Contains(err.Error(), "outside") {
		t.Fatal(err)
	}
}

// Folders of the Go tool stay out of a game, but not assets in folders with
// the same names.
func TestGameFilesKeepAssets(t *testing.T) {
	files := fstest.MapFS{}
	want := []string{"assets/node_modules/b.png", "assets/testdata/a.png", "assets/tree.png", "assets/vendor/rock.png", "mods/sprint/game.tmod", "screens/vendor/x.screen", "scripts/lift.tmod", "tools/icon.png"}
	for _, name := range append([]string{
		"go.mod", "main.go", "main_test.go", "train/play.pprof", "default.pgo", "testdata/golden.png", "vendor/modules.txt", "vendor/example.test/x/x.png",
		"tools/placements/stairs/shape.json", "tools/line.tmod", "web/package.json", "web/node_modules/x/x.js",
	}, want...) {
		files[name] = &fstest.MapFile{}
	}
	want = append(want, "web/package.json")
	if got, err := gameFiles(files); err != nil || !slices.Equal(got, want) {
		t.Fatal(got, err)
	}
}
