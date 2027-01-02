package studio

import (
	"image"
	"image/png"
	"math"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/trogonengine/trogon/foundation/core"
	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
	"github.com/trogonengine/trogon/foundation/core/contracts/platform"
	"github.com/trogonengine/trogon/foundation/core/contracts/world"
	"github.com/trogonengine/trogon/foundation/core/gameplay"
	"github.com/trogonengine/trogon/foundation/core/store"
)

func signalPanel(t *testing.T, e *studio, name string) {
	t.Helper()
	signalPanelSize(t, e, name, image.Pt(960, 600))
}

func signalPanelSize(t *testing.T, e *studio, name string, size image.Point) {
	t.Helper()
	e.paint(size)
	_, _, dock := e.docks(size)
	for _, b := range e.buttons {
		if b.field == "gameplay/follow" && !b.bounds.In(dock) {
			t.Fatal("signal target outside inspector", b.bounds, dock)
		}
	}
	if dir := os.Getenv("TROGON_SIGNALS_OUT"); dir != "" {
		f, err := os.Create(filepath.Join(dir, name+".png"))
		logicCheck(t, err)
		logicCheck(t, png.Encode(f, e.layer))
		logicCheck(t, f.Close())
	}
}

func TestGameplaySignalRoundTrip(t *testing.T) {
	e, click, reopen := logicStudio(t, false)
	sender := e.current().id
	click("open", 0)
	signalPanel(t, e, "presets")
	click("sender", 0)
	click("node/2", 0)
	click("mode", 0)
	click("channel", -1)
	channel := func() int {
		t.Helper()
		g, _ := e.logicGraph()
		nodes, err := gameplay.Decode(g.Nodes)
		logicCheck(t, err)
		return nodes[e.logic.selected].Channel
	}
	if channel() != gameplay.MaxChannels {
		t.Fatal("channel did not wrap")
	}
	e.execute(platform.KeyZ, true)
	if channel() != 1 {
		t.Fatal("undo channel")
	}
	e.execute(platform.KeyY, true)
	click("close", 0)
	e.execute(platform.KeyN, true)
	lift, base := e.current().id, e.current().local[1]
	if lift == sender {
		t.Fatal(e.status)
	}
	click("open", 0)
	click("receiver", 0)
	signalPanel(t, e, "unmatched")
	if len(e.logic.signals.matches) != 0 {
		t.Fatal("wrong channel")
	}
	click("mode", 0)
	click("channel", -1)
	click("node/4", 0)
	click("speed", 1)
	signalPanel(t, e, "speed")
	reopen()
	click("open", 0)
	click("follow", 0)
	if e.current().id != sender || e.logic.selected != 1 || channel() != 32 {
		t.Fatal("follow did not select saved sender node")
	}
	click("test", 0)
	click("pulse", 0)
	click("step", 0)
	signalPanel(t, e, "sent")
	click("follow", 0)
	e.advance(10)
	g, _ := e.logicGraph()
	if e.current().id != lift || e.logic.selected != 0 || !e.held || e.play.Tick != 1 || g.Pending != 1<<31 || e.current().local[1] != base {
		t.Fatal("following the signal lost the paused tick", e.status, g)
	}
	signalPanel(t, e, "queued")
	click("step", 0)
	signalPanel(t, e, "received")
	check := func(delta float32) {
		t.Helper()
		if y := e.current().local[1]; math.Abs(float64(y-(base+delta))) > 1e-5 {
			t.Fatalf("tick %d: local Y %f, want %f", e.play.Tick, y, base+delta)
		}
	}
	check(.06)
	if e.play.Graphs.Visited != 15 {
		t.Fatal("wrong receive path", e.play.Graphs.Visited)
	}
	click("step", 0)
	check(.12)
	click("follow", 0)
	click("pulse", 0)
	click("step", 0)
	click("follow", 0)
	check(.18)
	click("step", 0)
	check(.13)
	if e.play.Graphs.Visited != 23 {
		t.Fatal("wrong reverse path")
	}
	click("mode", 0)
	click("channel", 1)
	if channel() != 1 {
		t.Fatal("live channel edit")
	}
	e.execute(platform.KeyEscape, false)
	if e.play != nil || e.scene.Document.Dirty() || channel() != 32 || e.current().local[1] != base {
		t.Fatal("play state or edits leaked into the scene")
	}
}

func TestGameplaySignalMultipleReceivers(t *testing.T) {
	e, click, _ := logicStudio(t, false)
	sender := e.current().id
	click("open", 0)
	click("sender", 0)
	click("close", 0)
	e.execute(platform.KeyN, true)
	click("open", 0)
	click("receiver", 0)
	click("close", 0)
	e.execute(platform.KeyN, true)
	light := e.current().id
	click("open", 0)
	click("signal-light", 0)
	click("follow", 0)
	signalPanel(t, e, "multiple")
	if e.current().id != sender || len(e.logic.signals.matches) != 2 {
		t.Fatal("missing receivers")
	}
	click("peer", 1)
	if e.logic.signals.selected != 1 {
		t.Fatal("receiver selection")
	}
	click("test", 0)
	click("pulse", 0)
	click("step", 0)
	click("step", 0)
	st := e.store()
	obj, _ := st.Lookup(light)
	if st.Get(obj, gfx.SceneLightComponentID).(*gfx.SceneLight).Intensity != 0 {
		t.Fatal("light did not switch off")
	}
	click("pulse", 0)
	click("step", 0)
	click("step", 0)
	if st.Get(obj, gfx.SceneLightComponentID).(*gfx.SceneLight).Intensity != 1 {
		t.Fatal("light did not switch back on")
	}
	click("mode", 0)
	click("channel", 1)
	signalPanel(t, e, "disconnected")
	if len(e.logic.signals.matches) != 0 {
		t.Fatal("stale receivers after live edit")
	}
}

func TestGameplaySignalLampPreview(t *testing.T) {
	e, click, _ := logicStudio(t, false)
	st, _ := world.StoreOf(e.view.w)
	preview := func() *gfx.SceneLight {
		v, _ := st.Get(e.view.cubes[e.selected], gfx.SceneLightComponentID).(*gfx.SceneLight)
		return v
	}
	click("open", 0)
	click("signal-light", 0)
	if preview() == nil || preview().Intensity != 1 {
		t.Fatal("missing light proxy")
	}
	e.execute(platform.KeyZ, true)
	if preview() != nil {
		t.Fatal("unexpected light after undo")
	}
	e.execute(platform.KeyY, true)
	click("test", 0)
	click("signal", 0)
	click("step", 0)
	if preview() == nil || preview().Intensity != 0 {
		t.Fatal("signal did not update the light proxy")
	}
	e.execute(platform.KeyEscape, false)
	if preview() == nil || preview().Intensity != 1 {
		t.Fatal("preview failed to restore the authored light")
	}
}

func TestGameplaySignalExample(t *testing.T) {
	a := core.NewApp(store.NewPlugin(), previewTypes{}, logicTypes{})
	logicCheck(t, a.Start())
	t.Cleanup(func() { logicCheck(t, a.Shutdown()) })
	e := &studio{root: t.TempDir(), path: "lift.scene"}
	logicCheck(t, os.CopyFS(e.root, os.DirFS("../examples/signals")))
	logicCheck(t, e.Init(a))
	t.Cleanup(func() { logicCheck(t, e.scene.Document.Close()) })
	if len(e.nodes) != 6 || e.current().name != "Switch" {
		t.Fatal("switch should be selected when the scene opens")
	}
	e.execute(keyPlay, false)
	if e.play == nil {
		t.Fatal(e.status)
	}
	st, _ := world.StoreOf(e.view.w)
	check := func(y, intensity float32) {
		t.Helper()
		tr := st.Get(e.view.cubes[1], world.TransformComponentID).(*world.Transform)
		lamp := st.Get(e.view.cubes[2], gfx.SceneLightComponentID).(*gfx.SceneLight)
		if e.nodes[1].name != "Lift" || e.nodes[2].name != "Lamp" || tr.Position[1] != y || lamp.Intensity != intensity {
			t.Fatalf("expected height %g and light %g, got %v and %g", y, intensity, tr.Position, lamp.Intensity)
		}
	}
	check(.1, 7)
	logicCheck(t, gameplay.Trigger(e.play.Store(), e.current().id))
	e.advance(1)
	check(.1, 7)
	e.pick(1, false)
	e.logic = logicPanel{id: e.current().id, doc: e.scene.Document}
	e.advance(1)
	e.held = true
	signalPanelSize(t, e, "lift-graph", image.Pt(1280, 800))
	e.held = false
	e.advance(61)
	check(1.6, 0)
	logicCheck(t, gameplay.Trigger(e.play.Store(), e.nodes[0].id))
	e.advance(63)
	check(.1, 7)
	e.execute(keyPlay, false)
	if e.scene.Document.Dirty() {
		t.Fatal("example mutated the authored scene")
	}
}

func TestGameplayGraphCanvas(t *testing.T) {
	e, click, _ := logicStudio(t, false)
	click("open", 0)
	click("receiver", 0)
	size := image.Pt(960, 600)
	signalPanel(t, e, "canvas")
	view := e.viewRect(size)
	var steps []image.Rectangle
	for _, b := range e.buttons {
		if strings.HasPrefix(b.field, "gameplay/node/") {
			if !b.bounds.In(view) {
				t.Fatalf("step %s outside viewport: %v", b.field, b.bounds)
			}
			for _, r := range steps {
				if b.bounds.Overlaps(r) {
					t.Fatal("overlapping operations")
				}
			}
			steps = append(steps, b.bounds)
		}
		if strings.HasPrefix(b.field, "gameplay/wire/") {
			t.Fatal("manual link exposed in rule view")
		}
	}
	if len(steps) != 5 || center(steps[0]).X != center(view).X || steps[3].Min.Y != steps[4].Min.Y || steps[3].Max.X >= steps[4].Min.X {
		t.Fatalf("expected centered flow with two branches, got %v", steps)
	}
	before, dist := e.current(), e.view.distance
	e.hit(view.Min.Add(image.Pt(15, 95)), size, false)
	e.execute(platform.KeyDown, false)
	e.scrollView(center(view), -1)
	if e.logic.selected != 2 || e.drag != nil || e.view.distance != dist || e.current().local != before.local {
		t.Fatal("canvas input reached the 3D scene")
	}
	click("rule/1", 0)
	if e.logic.selected != 0 {
		t.Fatal("rule did not select its first operation")
	}
	click("test", 0)
	click("view", 0)
	e.paint(size)
	if e.logicCanvas() || !e.held || e.layer.RGBAAt(center(view).X+70, center(view).Y+70).A != 0 { // clear of the icon in the middle
		t.Fatal("did not return to live viewport")
	}
	click("view", 0)
	if !e.logicCanvas() || !e.held {
		t.Fatal("returning to graph lost pause")
	}
}

func TestGameplayLongFlowFitsDocks(t *testing.T) {
	nodes := make([]gameplay.Node, gameplay.MaxNodes)
	for i := range nodes {
		nodes[i] = gameplay.Node{Op: gameplay.Toggle}
		if i+1 < len(nodes) {
			nodes[i].Next = i + 2
		}
	}
	for _, width := range []int{248, 358, 514, 1010} {
		area := image.Rect(209, 105, 209+width, 563)
		for selected := range nodes {
			layout := arrangeFlow(nodes, selected, area)
			if layout.rect[selected].Empty() {
				t.Fatal("missing active step", selected)
			}
			for _, r := range layout.rect {
				if !r.Empty() && !r.In(area) {
					t.Fatalf("row %v outside %v", r, area)
				}
			}
		}
	}
}
