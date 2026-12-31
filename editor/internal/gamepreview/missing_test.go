package gamepreview

import (
	"image"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestNeverResolvedLocalImports(t *testing.T) {
	if testing.Short() {
		t.Skip("builds a preview with initially missing modules")
	}
	dir := fixture(t)
	write := func(name, data string) {
		t.Helper()
		path := filepath.Join(dir, name)
		if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(data), 0600); err != nil {
			t.Fatal(err)
		}
	}
	work, err := os.ReadFile(filepath.Join(dir, "go.work"))
	if err != nil {
		t.Fatal(err)
	}
	write("go.work", string(work)+"\nuse ./controls\nreplace example.test/config => ./tuning\n")
	main := strings.Replace(source, `"image"`, `"image"; "preview.test/game/never"`, 1)
	write("app/main.go", strings.Replace(main, "img.Pix[0]=11", "img.Pix[0]=never.Value()", 1))
	size := image.Pt(8, 8)
	h, err := Start(t.Context(), Config{Dir: filepath.Join(dir, "app"), Project: t.TempDir()}, size)
	if err != nil {
		t.Fatal(err)
	}
	defer h.Close()
	wait := func(problem string, value byte) Status {
		t.Helper()
		deadline := time.Now().Add(30 * time.Second)
		for {
			s, img := h.Poll(size, nil)
			if !s.Building && (problem != "" && strings.Contains(s.Problem, problem) || problem == "" && s.Problem == "" && img != nil && img.Pix[0] == value) {
				return s
			}
			if time.Now().After(deadline) {
				t.Fatalf("waiting for problem %q or byte %d: %s", problem, value, s)
			}
			time.Sleep(10 * time.Millisecond)
		}
	}
	wait("controls", 0)
	write("controls/go.mod", "module example.test/controls\n\ngo 1.27.0\n")
	wait("preview.test/game/never", 0)
	write("never/step.go", `package never
import "example.test/controls/keys"
func Value() byte {return keys.Value()}`)
	wait("example.test/controls/keys", 0)
	write("controls/keys/step.go", "package keys\nfunc Value() byte {return 33}")
	first := wait("", 33)
	write("controls/go.mod", "module example.test/controls\n\ngo 1.27.0\nrequire example.test/config v0.0.0\n")
	write("controls/keys/step.go", `package keys
import "example.test/config/settings"
func Value() byte {return settings.Value()}`)
	broken := wait("tuning", 0)
	if first.PID != broken.PID {
		t.Fatal("lost previous game on missing local replacement")
	}
	write("tuning/go.mod", "module example.test/config\n\ngo 1.27.0\n")
	wait("example.test/config/settings", 0)
	write("tuning/settings/step.go", "package settings\nfunc Value() byte {return 44}")
	wait("", 44)
}

func TestResolveMissingUsesExactLocalPaths(t *testing.T) {
	dir := t.TempDir()
	app := filepath.Join(dir, "app")
	if err := os.Mkdir(app, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "go.mod"), []byte("module test.dev/game\n\nreplace test.dev/game/tools => ../kit\n"), 0600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("GOWORK", "off")
	d := newDependencies(app, app)
	d.resolveMissing(t.Context(), Config{Dir: app, WatchDir: app}, []string{"test.dev/game/tools/steps", "test.dev/games/other", "test.dev/game/../outside", "test.dev/gameplay"})
	if len(d.packages) != 1 || !d.packages[filepath.Join(dir, "..", "kit", "steps")] {
		t.Fatalf("watched wrong package directories: %v", d.packages)
	}
}

func TestWorkerRecoversNeverResolvedHelper(t *testing.T) {
	game := startLiveGame(t, map[string]string{
		"rules/move.go": "package rules\nfunc Move(n uint64) uint64 { return n+1 }",
		"rules/tick.go": "package rules\nfunc Tick(n uint64) uint64 { return n+1 }",
	})
	initial := game.wait("started", func(s Status) bool {
		return s.Workers[0].Generation == 1 && s.Workers[1].Generation == 1
	})
	game.write("rules/move.go", `package rules
import "preview.test/game/physics"
func Move(n uint64) uint64 {return n+physics.Step()}`)
	fail := func(path string) {
		t.Helper()
		s := game.wait(path, func(s Status) bool { return strings.Contains(s.Workers[0].Problem, path) })
		if s.PID != initial.PID || s.Workers[0].PID != initial.Workers[0].PID {
			t.Fatalf("a missing dependency interrupted live gameplay: %s", s)
		}
	}
	fail("game/physics")
	game.write("physics/step.go", `package physics
import "preview.test/game/options"
func Step() uint64 {return options.Speed}`)
	fail("game/options")
	game.write("options/speed.go", "package options\nconst Speed = 2")
	final := game.wait("nested helper arrived", func(s Status) bool { return s.Workers[0].Generation == 2 })
	if final.PID != initial.PID || final.Workers[1].PID != initial.Workers[1].PID || final.Workers[0].PID == initial.Workers[0].PID || game.x <= game.frames {
		t.Fatalf("unexpected restart on worker recovery: %s, %d vs %d", final, game.x, game.frames)
	}
}
