package studio

import (
	"errors"
	"image"
	"os"
	"strings"
	"testing"
	"uuid"

	"github.com/trogonengine/trogon/authoring/editor/examples/golift"
	"github.com/trogonengine/trogon/authoring/editor/workspace/document"
	"github.com/trogonengine/trogon/foundation/core"
	"github.com/trogonengine/trogon/foundation/core/contracts/platform"
	"github.com/trogonengine/trogon/foundation/core/contracts/world"
	"github.com/trogonengine/trogon/foundation/core/gameplay"
	"github.com/trogonengine/trogon/foundation/core/gameplay/code"
	"github.com/trogonengine/trogon/foundation/core/store"
)

func codeStudio(t *testing.T, s *code.Scene) *studio {
	t.Helper()
	a := core.NewApp(store.NewPlugin(), previewTypes{}, logicTypes{})
	logicCheck(t, a.Start())
	t.Cleanup(func() { logicCheck(t, a.Shutdown()) })
	p, err := buildCode(s)
	logicCheck(t, err)
	e := &studio{root: t.TempDir(), path: p.Name, program: p}
	logicCheck(t, e.Init(a))
	t.Cleanup(func() {
		if e.play != nil {
			logicCheck(t, e.play.Stop())
		}
		logicCheck(t, e.scene.Document.Close())
	})
	return e
}

func TestGameplayCodeStudio(t *testing.T) {
	e := codeStudio(t, golift.Scene())
	click := logicClick(t, e)
	size := image.Pt(1280, 800)
	signalPanelSize(t, e, "go-map", size)
	if e.current().name != "Switch" || !e.logic.mapView || !e.logicCanvas() || e.logic.route.channel != 2 {
		t.Fatal("expected centered map", e.status, e.current().name)
	}
	for _, b := range e.buttons {
		switch b.field {
		case "gameplay/review", "gameplay/remove", "gameplay/mode":
			t.Fatal("editing enabled", b.field)
		}
	}
	click("checks", 0)
	c := finishChecks(t, e)
	if c.report.Passed != 11 || c.report.Failed != 0 || c.report.Ticks != 160 {
		t.Fatal(c.report)
	}
	click("tick/64", 0)
	if !strings.HasPrefix(e.goLocation(e.logic.selected), "lift.go:") || code.Call(e.logic.nodes[e.logic.selected]) != "code.Approach(code.Y, 2.4, 0.05)" {
		t.Fatal("lost Go source for a trace")
	}
	signalPanelSize(t, e, "go-checks", size)
	click("case-next", 0)
	c = finishChecks(t, e)
	if c.report.Passed != 5 || c.report.Failed != 0 || c.report.Ticks != 2 {
		t.Fatal(c.report)
	}
	click("rerun", 0)
	if finishChecks(t, e).report.Passed != 5 {
		t.Fatal("rerun switched test cases")
	}
	click("checks-back", 0)
	click("map", 0)
	click("test", 0)
	click("pulse", 0)
	click("step", 0)
	click("follow", 0)
	click("step", 0)
	if e.play == nil || e.play.Tick != 2 {
		t.Fatal("play step failed", e.status)
	}
	e.execute(platform.KeyEscape, false)
	if e.play != nil {
		t.Fatal("play still running")
	}
	d := e.scene.Document
	id := e.current().id
	if err := d.Edit("test", core.SetField(id, world.NameComponentID, 1, core.TextValue(core.MustText("Changed")))); !errors.Is(err, document.ErrPreview) {
		t.Fatal(err)
	}
	if err := d.Replace("replace", nil, []world.SceneEntity{{ID: id}}); !errors.Is(err, document.ErrPreview) {
		t.Fatal(err)
	}
	if err := d.SetLights([]uuid.UUID{id}, true); !errors.Is(err, document.ErrPreview) {
		t.Fatal(err)
	}
	logicCheck(t, d.Save())
	e.execute(platform.KeyS, true)
	logicCheck(t, e.checkpoint())
	entries, err := os.ReadDir(e.root)
	logicCheck(t, err)
	if d.Dirty() || len(entries) > 0 {
		t.Fatal("preview must not create project files", entries)
	}
}

func TestGameplayCodeNoSignals(t *testing.T) {
	s := code.New("Spin")
	s.Entity("Cube").Do(code.Turn(code.Y, 1))
	e := codeStudio(t, s)
	signalPanel(t, e, "go-spin")
	if !e.logicCanvas() || e.logic.mapView || len(e.logic.nodes) != 1 {
		t.Fatal("no graph")
	}
	for _, b := range e.buttons {
		if b.field == "gameplay/checks" {
			t.Fatal("checks visible without tests")
		}
	}
}

func finishReplay(t *testing.T, e *studio, tick int) *checkReplay {
	t.Helper()
	c := e.logic.checks
	if c == nil || c.replay == nil || c.replay.target != tick {
		t.Fatal("wrong target", tick, e.status)
	}
	r := c.replay
	for r.run.Report.Ticks < tick {
		before := r.run.Report.Ticks
		e.pollGameplayChecks()
		if e.logic.checks != c || c.replay != r || r.run.Report.Ticks <= before {
			t.Fatal("replay did not advance", e.status)
		}
	}
	return r
}

func TestGameplayCodeReplay(t *testing.T) {
	e := codeStudio(t, golift.Scene())
	click := logicClick(t, e)
	click("checks", 0)
	c := finishChecks(t, e)
	click("tick/64", 0)
	at := c.at
	lift := e.current().id
	click("replay-next", 0)
	first := finishReplay(t, e, 65)
	obj, _ := first.st.Lookup(lift)
	if first.st.Get(obj, gameplay.GraphComponentID).(*gameplay.Graph).Pending != 2 || first.paths[lift].Received != 0 {
		t.Fatal("second interaction did not queue the signal")
	}
	click("replay-next", 0)
	r := finishReplay(t, e, 66)
	if first != r || r.paths[lift].Received != 2 || r.paths[lift].Visited != 23 || e.logic.selected != 4 {
		t.Fatal("lost descent path", r.paths[lift])
	}
	size := image.Pt(1280, 800)
	signalPanelSize(t, e, "go-replay", size)
	click("node/4", 0)
	if e.logic.selected != 3 || !strings.HasPrefix(e.goLocation(3), "lift.go:") {
		t.Fatal("could not inspect skipped step")
	}
	for _, b := range e.buttons {
		if b.role == "listitem" && b.name == "Lamp" {
			e.hit(center(b.bounds), image.Pt(960, 600), false)
			break
		}
	}
	if e.current().name != "Lamp" || c.replay != r || e.logic.checks != c || r.paths[e.current().id].Received != 2 {
		t.Fatal("changing graph lost replay")
	}
	signalPanel(t, e, "go-replay-small")
	click("replay-prev", 0)
	if finishReplay(t, e, 65) == r {
		t.Fatal("rewind reused future state")
	}
	click("replay-seek", 0)
	middle := c.replay.target
	if middle < 79 || middle > 82 {
		t.Fatal("track midpoint", middle)
	}
	r = finishReplay(t, e, middle)
	obj, _ = r.st.Lookup(lift)
	y := r.st.Get(obj, world.TransformComponentID).(*world.Transform).Position[1]
	if y < 1.97 || y > 2.06 || r.paths[lift].Received != 0 {
		t.Fatal("intermediate tick", y)
	}
	click("replay-return", 0)
	if c.replay != nil || c.at != at || c.report.Passed != 11 || e.current().id != lift || e.logic.selected != 3 {
		t.Fatal("lost original check")
	}
	obj, _ = e.store().Lookup(lift)
	if e.store().Get(obj, world.TransformComponentID).(*world.Transform).Position[1] != .1 || e.scene.Document.Dirty() {
		t.Fatal("changed author world")
	}
	click("tick/1", 0)
	click("replay-next", 0)
	click("case-next", 0)
	finishChecks(t, e)
	click("replay-next", 0)
	if r = finishReplay(t, e, 2); r.paths[lift].Received != 0 || r.paths[lift].Visited != 13 {
		t.Fatal("wrong case inputs")
	}
	click("checks-back", 0)
	if e.logic.checks != nil || !e.logic.mapView {
		t.Fatal("failed to close replay")
	}
}

func TestGameplayCodeReloadDuringReplay(t *testing.T) {
	scene := func(speed float32, fail bool) *code.Scene {
		s := code.New("Ramp")
		cube := s.Entity("Cube").Do(code.Move(code.X, speed))
		x := speed * 4
		if fail {
			x++
		}
		s.Test("Travel").At(1).Position(cube, code.X, speed).At(4).Position(cube, code.X, x)
		return s
	}
	e := codeStudio(t, scene(1, false))
	click := logicClick(t, e)
	click("checks", 0)
	finishChecks(t, e)
	click("replay-next", 0)
	old := finishReplay(t, e, 2)
	reload := func(speed float32, fail bool) *graphChecks {
		t.Helper()
		p, err := scene(speed, fail).Program()
		logicCheck(t, err)
		logicCheck(t, e.installCode(e.scene.Document.World().App(), p))
		return finishChecks(t, e)
	}
	reload(2, false)
	r := finishReplay(t, e, 2)
	obj, _ := r.st.Lookup(e.current().id)
	if old == r || r.st.Get(obj, world.TransformComponentID).(*world.Transform).Position[0] != 4 {
		t.Fatal("used state from old build")
	}
	c := reload(3, true)
	if c.replay != nil || c.report.Failed != 1 || c.report.Checks[c.at].Tick != 4 {
		t.Fatal("replay obscured new failure")
	}
}
