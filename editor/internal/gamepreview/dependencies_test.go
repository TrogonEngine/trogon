package gamepreview

import (
	"context"
	"image"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/fsnotify/fsnotify"
)

func TestSubscriptionDirectoryWrite(t *testing.T) {
	dir := t.TempDir()
	file := filepath.Join(dir, "a.bonus")
	dep := &dependencies{dirs: map[string]bool{dir: true}, files: map[string]bool{file: true}}
	for _, s := range []subscription{{accepted: dep}, {candidate: dep}} {
		for _, op := range []fsnotify.Op{fsnotify.Write, fsnotify.Write | fsnotify.Chmod} {
			if s.changed(fsnotify.Event{Name: dir, Op: op}) || !s.changed(fsnotify.Event{Name: file, Op: op}) {
				t.Errorf("%v should rebuild for the file alone", op)
			}
		}
		for _, op := range []fsnotify.Op{fsnotify.Create, fsnotify.Remove, fsnotify.Rename} {
			if !s.changed(fsnotify.Event{Name: dir, Op: op}) {
				t.Errorf("missed directory %v", op)
			}
		}
	}
}

func TestHostLocalDependencies(t *testing.T) {
	if testing.Short() {
		t.Skip("builds a preview using a workspace and local module replacements")
	}
	dir := fixture(t)
	write := func(name, body string) {
		t.Helper()
		path := filepath.Join(dir, name)
		if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path+".tmp", []byte(body), 0600); err != nil {
			t.Fatal(err)
		}
		if err := os.Rename(path+".tmp", path); err != nil {
			t.Fatal(err)
		}
	}
	move := func(from, to string) {
		t.Helper()
		if err := os.Rename(filepath.Join(dir, from), filepath.Join(dir, to)); err != nil {
			t.Fatal(err)
		}
	}
	work, err := os.ReadFile(filepath.Join(dir, "go.work"))
	if err != nil {
		t.Fatal(err)
	}
	workspace := string(work) + `
use ./controls
replace example.test/boost => ./boost
replace example.test/tuning => ./tuning
`
	write("go.work", workspace)
	const module = "\n\ngo 1.27.0\n"
	write("controls/go.mod", "module example.test/controls"+module+"require example.test/boost v0.0.0\n")
	write("boost/go.mod", "module example.test/boost"+module+"require example.test/tuning v0.0.0\n")
	write("tuning/go.mod", "module example.test/tuning"+module)
	const controls = `package controls
import "example.test/boost"
func Step() byte { return boost.Step() + `
	write("controls/step.go", controls+"1 }")
	write("boost/step.go", `package boost
import "example.test/tuning/options"
func Step() byte { return options.Step() }`)
	const options = `package options
import _ "embed"
//go:embed all:levels/.gain
var gain string
func Step() byte {return gain[0] + `
	write("tuning/options/options.go", options+"1 }")
	write("tuning/options/levels/.gain", "A")
	write("boost/other/step.go", "package boost\nfunc Step() byte{return 10}")
	body := strings.Replace(source, `"image"`, `"image"; "example.test/controls"`, 1)
	write("app/main.go", strings.Replace(body, "img.Pix[0]=11", "img.Pix[0]=controls.Step()", 1))
	root := filepath.Join(dir, "app")
	size := image.Pt(16, 16)
	h, err := Start(t.Context(), Config{Dir: root, WatchDir: root, Project: t.TempDir()}, size)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := h.Close(); err != nil {
			t.Error(err)
		}
	})
	wait := func(label string, want byte, problem bool) Status {
		t.Helper()
		deadline := time.Now().Add(30 * time.Second)
		for {
			status, img := h.Poll(size, nil)
			if !status.Building && (status.Problem != "") == problem && img != nil && img.Pix[0] == want {
				return status
			}
			if time.Now().After(deadline) || status.Problem != "" && status.PID == 0 {
				t.Fatalf("%s: wanted byte %d, problem %t, got %+v", label, want, problem, status)
			}
			time.Sleep(10 * time.Millisecond)
		}
	}
	first := wait("initial import graph", 'C', false)
	h.mu.Lock()
	dirs := h.active.dependencies.dirs
	h.mu.Unlock()
	for _, folder := range []string{"controls", "boost", "tuning/options", "tuning/options/levels"} {
		if !dirs[filepath.Join(dir, folder)] {
			t.Fatalf("missing local directory %s", folder)
		}
	}
	if dirs[filepath.Join(dir, "boost/other")] || dirs[root] {
		t.Fatal("watched an unrelated package or duplicated the main tree")
	}
	write("boost/other/step.go", "package boost\nfunc Step() byte{return 20}")
	write("boost/readme.md", "notes")
	write("controls/step_test.go", "package controls\nfunc testOnly() {}")
	write("controls/ignored.go", "//go:build ignore\n\npackage controls")
	write("tuning/options/levels/unrelated.txt", "not embedded")
	time.Sleep(350 * time.Millisecond)
	if s := wait("unrelated file edits", 'C', false); s.PID != first.PID {
		t.Fatalf("restarted on unrelated file edits: %+v", s)
	}
	write("controls/step.go", controls+"2 }")
	wait("workspace package", 'D', false)
	write("tuning/options/levels/.gain", "B")
	valid := wait("hidden embedded parameter", 'E', false)
	write("tuning/options/options.go", options+"missing }")
	if s := wait("broken dependency", 'E', true); s.PID != valid.PID {
		t.Fatal("replaced a valid game on a compiler error")
	}
	write("tuning/options/options.go", options+"2 }")
	valid = wait("corrected imported function", 'F', false)
	move("tuning/options/options.go", "tuning/options/options.disabled")
	if s := wait("missing dependency", 'F', true); s.PID != valid.PID {
		t.Fatal("lost game after source removal")
	}
	move("tuning/options/options.disabled", "tuning/options/options.go")
	wait("restored dependency", 'F', false)
	move("tuning/options", "tuning/options-off")
	wait("missing package folder", 'F', true)
	move("tuning/options-off", "tuning/options")
	wait("restored package folder", 'F', false)
	write("controls/step.go", strings.Replace(controls, "example.test/boost", "example.test/boost/other", 1)+"2 }")
	switched := wait("changed imports", 22, false)
	write("tuning/options/options.go", options+"4 }")
	time.Sleep(350 * time.Millisecond)
	if s := wait("retired dependency", 22, false); s.PID != switched.PID {
		t.Fatal("stale import still watched")
	}
	write("boost/other/step.go", "package boost\nfunc Step() byte{return 30}")
	wait("new import", 32, false)

	write("alternate/go.mod", "module example.test/boost"+module)
	write("alternate/other/step.go", "package boost\nfunc Step() byte{return 40}")
	write("go.work", strings.Replace(workspace, "=> ./boost", "=> ./alternate", 1))
	replaced := wait("changed workspace replacement", 42, false)
	write("controls/go.mod", "not a module")
	if s := wait("broken module directive", 42, true); s.PID != replaced.PID {
		t.Fatal("lost the active preview after an invalid go.mod")
	}
	write("controls/go.mod", "module example.test/controls"+module+"require example.test/boost v0.0.0\n")
	wait("restored module directive", 42, false)
}

func TestMissingPackageWatchFallsBackToPolling(t *testing.T) {
	// The directory cannot be registered with fsnotify when it is missing.
	// Only matching files inside that exact directory should prompt a build.
	ctx, cancel := context.WithCancel(t.Context())
	h := &Host{changed: make(chan struct{}, 1), subscriptions: make(chan subscription)}
	done := make(chan error, 1)
	go func() { done <- h.observe(ctx) }()
	t.Cleanup(func() {
		cancel()
		if err := <-done; err != nil {
			t.Error(err)
		}
	})
	dir := filepath.Join(t.TempDir(), "missing")
	input := filepath.Join(dir, "steps.go")
	d := &dependencies{dirs: map[string]bool{dir: true}, packages: map[string]bool{dir: true}, files: map[string]bool{input: true}}
	h.subscribe(ctx, d, nil)
	if err := os.MkdirAll(filepath.Join(dir, "unrelated"), 0700); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"unrelated/ignored.go", "README", "steps_test.go"} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte("package test"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	if got := (subscription{accepted: d}).snapshot(dir); len(got) != 0 {
		t.Fatalf("unrelated files included: %v", got)
	}
	if err := os.WriteFile(input, []byte("package test"), 0600); err != nil {
		t.Fatal(err)
	}
	select {
	case <-h.changed:
	case <-time.After(5 * time.Second):
		t.Fatal("missed restored dependency")
	}
}
