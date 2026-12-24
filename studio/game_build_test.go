package studio

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func waitBuild(t *testing.T, e *studio) {
	t.Helper()
	for end := time.Now().Add(3 * time.Minute); e.flow.build.running(); {
		if time.Now().After(end) {
			t.Fatal("the build does not end")
		}
		if err := e.view.w.App().Frame(time.Millisecond); err != nil {
			t.Fatal(err)
		}
		time.Sleep(5 * time.Millisecond)
	}
}

func TestBuildGame(t *testing.T) {
	t.Setenv("GOWORK", "off")
	t.Setenv("GOFLAGS", "")
	e := programStudio(t)
	write := func(name, text string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(e.root, name), []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	write("go.mod", "module example.test/game\n\ngo 1.27\n")
	out := t.TempDir()
	e.runCommand(findCommand(e.commandList(), "game.build"))
	if e.sheet == nil || e.sheet.name != "build" {
		t.Fatal(e.status)
	}
	e.flow.build.out = out
	clickField(t, e, "sheet/foot/Build")
	if e.flow.build.running() || e.sheet == nil || e.sheet.name != "trust" {
		t.Fatal("a build runs the Go tool on code of the project: it must ask")
	}
	clickField(t, e, "sheet/trust/yes")
	if !e.flow.build.running() || e.sheet == nil || e.sheet.name != "building" {
		t.Fatal(e.status)
	}
	e.paint(testSize)
	waitBuild(t, e)
	b := &e.flow.build
	if b.failed == nil || !strings.Contains(b.failed.Error(), "main") {
		t.Fatal("a program without main cannot build", b.failed)
	}
	e.paint(testSize)

	write("game/main.go", "package main\n\nfunc main() {}\n")
	clickField(t, e, "sheet/foot/Try again")
	clickField(t, e, "sheet/foot/Build")
	waitBuild(t, e)
	if b.failed != nil || filepath.Dir(b.folder) != out {
		t.Fatal(b.failed, b.folder)
	}
	if _, err := os.Stat(filepath.Join(b.folder, "marker.scene")); err != nil {
		t.Fatal(err)
	}
	var opened string
	e.browse = func(dir string) error { opened = dir; return nil }
	clickField(t, e, "sheet/building/open")
	if opened != b.folder {
		t.Fatal(opened)
	}

	// Closing the sheet leaves the build alone, and Stop ends it.
	clickField(t, e, "sheet/foot/Build again")
	clickField(t, e, "sheet/foot/Build")
	clickField(t, e, "sheet/foot/Stop")
	waitBuild(t, e)
	if list, err := os.ReadDir(out); err != nil || len(list) != 1 {
		t.Fatal("a stopped build leaves nothing", list, err)
	}
	if e.failed == e.status {
		t.Fatal(e.status)
	}
}

func TestBuildNeedsProgram(t *testing.T) {
	e := hierarchyStudio(t)
	e.openBuild()
	e.paint(testSize)
	for _, b := range e.buttons {
		if b.field == "sheet/foot/Build" && !b.disabled {
			t.Fatal("nothing to build")
		}
	}
	e.startBuild()
	if e.flow.build.running() {
		t.Fatal("built nothing")
	}
	clickField(t, e, "sheet/build/program")
	if e.draft == nil || e.sheet != nil {
		t.Fatal("the row must lead to the setting")
	}
	e.paint(testSize)
	found := false
	for _, b := range e.buttons {
		found = found || strings.Contains(b.field, "game-program")
	}
	if !found {
		t.Fatal("wrong page")
	}
}
