package studio

import (
	"fmt"
	"image"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/trogonengine/trogon/authoring/editor/examples/golift"
	"github.com/trogonengine/trogon/authoring/editor/internal/codewatch"
	"github.com/trogonengine/trogon/foundation/core/contracts/platform"
	"github.com/trogonengine/trogon/foundation/core/gameplay/code"
)

// Exercise the same worker, atomic saves and UI handoff used by -code.
// Only the scene and the engine are available to the child process.
func TestGameplayCodeWatch(t *testing.T) {
	dir := t.TempDir()
	engineDir, err := exec.Command("go", "list", "-m", "-f", "{{.Dir}}", "github.com/trogonengine/trogon").Output()
	logicCheck(t, err)
	work := filepath.Join(dir, "go.work")
	logicCheck(t, os.WriteFile(filepath.Join(dir, "go.mod"), []byte("module example.test/lift\n\ngo 1.27.0\n"), 0600))
	logicCheck(t, os.WriteFile(work, fmt.Appendf(nil, "go 1.27.1\nuse .\nuse %q\n", strings.TrimSpace(string(engineDir))), 0600))
	t.Setenv("GOWORK", work)
	input, err := os.ReadFile("../examples/golift/lift.go")
	logicCheck(t, err)
	save := func(source string) {
		t.Helper()
		path := filepath.Join(dir, "lift.go")
		logicCheck(t, os.WriteFile(path+".tmp", []byte(source), 0600))
		logicCheck(t, os.Rename(path+".tmp", path))
	}
	// Initializers in imported packages can log before the scene factory runs.
	logicCheck(t, os.WriteFile(filepath.Join(dir, "logging.go"), []byte(`package golift
import "fmt"
func init(){fmt.Println("loading scene")}
`), 0600))
	source := string(input)
	save(source)
	w, err := codewatch.Start(t.Context(), dir)
	logicCheck(t, err)
	t.Cleanup(func() { logicCheck(t, w.Close()) })
	e := codeStudio(t, golift.Scene())
	e.program.watch = w
	click := logicClick(t, e)
	wait := func(label string, done func() bool) {
		t.Helper()
		start := time.Now()
		for {
			e.pollCode()
			if done() {
				t.Log(label, time.Since(start).Round(time.Millisecond))
				return
			}
			if time.Since(start) > 30*time.Second {
				t.Fatalf("%s: %s / %v", label, e.status, e.program.problem)
			}
			time.Sleep(5 * time.Millisecond)
		}
	}
	doc := e.scene.Document
	app := doc.World().App()
	count := len(app.Worlds())
	wait("initial build", func() bool { return doc != e.scene.Document })
	if doc.World().Alive() || len(app.Worlds()) != count || !e.logic.mapView {
		t.Fatal("old world retained or map lost")
	}
	size := image.Pt(1280, 800)
	signalPanelSize(t, e, "go-live", size)
	lift := code.New("Lift controls").Entity("Lift").ID()
	click("map/1/"+lift.String(), 0)
	click("node/4", 0)
	doc = e.scene.Document
	save(strings.Replace(source, "2.4", "unknownHeight", 1))
	wait("compile error", func() bool { return e.program.problem != nil })
	if !strings.Contains(e.status, "lift.go:") || !strings.Contains(e.status, "unknownHeight") || e.scene.Document != doc || e.current().id != lift || e.logic.nodes[3].Value != 2.4 {
		t.Fatal("lost the last good graph", e.status)
	}
	signalPanelSize(t, e, "go-error", size)
	signalPanel(t, e, "go-small")
	higher := strings.Replace(source, "2.4", "2.8", 1)
	save(higher)
	// Keep displaying the diagnostic until the compiler sees this edit.
	wait("next compile", func() bool { return e.program.problem == nil })
	wait("repaired build", func() bool { return e.scene.Document != doc })
	signalPanelSize(t, e, "go-reloaded", size)
	if e.current().id != lift || e.logic.mapView || e.logic.selected != 3 || e.logic.nodes[3].Value != 2.8 {
		t.Fatal("selection or height lost", e.status)
	}
	click("checks", 0)
	c := finishChecks(t, e)
	if c.report.Failed != 2 || c.report.Checks[c.at].Tick != 128 {
		t.Fatal("expected the outdated descent check", c.report)
	}
	signalPanelSize(t, e, "go-mismatch", size)
	repaired := strings.Replace(higher, ".825", "1.225", 1)
	repaired = strings.Replace(repaired, "At(160)", "At(180)", 1)
	repaired = strings.Replace(repaired, "trip :=", `s.Test("Other").At(1).Flag(lift, false)
	trip :=`, 1)
	save(repaired)
	wait("rerun after save", func() bool { return e.logic.checks != c })
	c = finishChecks(t, e)
	if c.report.Name != "Round trip" || c.report.Passed != 11 || c.report.Failed != 0 || c.caseIndex != 1 || c.report.Checks[c.at].Tick != 128 {
		t.Fatal("failed to rerun by name", c.report)
	}
	signalPanelSize(t, e, "go-fixed", size)
	click("tick/64", 0)
	signalPanelSize(t, e, "go-repaired", size)
	click("checks-back", 0)
	click("test", 0)
	doc = e.scene.Document
	play := e.play
	save(source)
	wait("pending in Play", func() bool { return e.program.pending != nil })
	if play == nil || play != e.play || doc != e.scene.Document {
		t.Fatal("changed a running copy")
	}
	signalPanelSize(t, e, "go-pending", size)
	click("step", 0)
	if e.play.Tick != 1 {
		t.Fatal("cannot step while reload pending")
	}
	e.execute(platform.KeyEscape, false)
	e.pollCode()
	e.paint(size)
	if e.program.pending != nil || e.scene.Document == doc || doc.World().Alive() || e.logic.nodes[3].Value != 2.4 || len(app.Worlds()) != count {
		t.Fatal("stop did not apply new code", e.status)
	}
	doc = e.scene.Document
	click("reload", 0)
	wait("manual reload", func() bool { return e.scene.Document != doc })
	entries, err := os.ReadDir(e.root)
	logicCheck(t, err)
	if len(entries) != 0 {
		t.Fatal("wrote a project", entries)
	}
}
