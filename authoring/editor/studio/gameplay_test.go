package studio

import (
	"bytes"
	"image"
	"image/png"
	"os"
	"path/filepath"
	"testing"

	"github.com/trogonengine/trogon/authoring/editor/workspace/document"
	"github.com/trogonengine/trogon/authoring/editor/workspace/project"
	"github.com/trogonengine/trogon/foundation/core"
	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
	"github.com/trogonengine/trogon/foundation/core/contracts/platform"
	"github.com/trogonengine/trogon/foundation/core/contracts/world"
	"github.com/trogonengine/trogon/foundation/core/gameplay"
	"github.com/trogonengine/trogon/foundation/core/store"
)

type logicTypes struct{ core.BasePlugin }

func (logicTypes) ID() string                  { return "test.logic" }
func (logicTypes) Requires() []core.Capability { return []core.Capability{world.Capability} }
func (logicTypes) Build(a *core.App) error {
	if err := world.Register(a, world.Define[gfx.SceneLight](gfx.DefaultSceneLight())); err != nil {
		return err
	}
	return gameplay.Register(a)
}

func logicCheck(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}
func logicStudio(t *testing.T, nested bool) (*studio, func(string, int), func()) {
	t.Helper()
	a := core.NewApp(store.NewPlugin(), previewTypes{}, logicTypes{})
	logicCheck(t, a.Start())
	e := &studio{root: t.TempDir(), path: "marker.scene"}
	if nested {
		e.path = "lamps.scene"
		logicCheck(t, os.CopyFS(e.root, os.DirFS("../examples/prefabs")))
		path := filepath.Join(e.root, "lamp.prefab")
		src, err := os.ReadFile(path)
		logicCheck(t, err)
		src = bytes.Replace(src, []byte(`"world.transform": {}`), []byte(`"world.transform": {}, "gameplay.graph": {"rules":["move x 0.5"]}`), 1)
		logicCheck(t, os.WriteFile(path, src, 0600))
	} else {
		for _, suffix := range []string{"", ".meta"} {
			file := e.path + suffix
			data, err := os.ReadFile(filepath.Join("../examples/minimal/scenes", file))
			logicCheck(t, err)
			logicCheck(t, os.WriteFile(filepath.Join(e.root, file), data, 0600))
		}
	}
	logicCheck(t, e.Init(a))
	t.Cleanup(func() {
		if e.play != nil {
			logicCheck(t, e.play.Stop())
		}
		logicCheck(t, e.scene.Document.Close())
		logicCheck(t, a.Shutdown())
	})
	reopen := func() {
		id := e.current().id
		e.execute(platform.KeyS, true)
		if e.scene.Document.Dirty() {
			t.Fatal(e.status)
		}
		logicCheck(t, e.scene.Document.Close())
		s, err := project.Open(a, e.root, e.path, document.Recovery{})
		logicCheck(t, err)
		e.scene, e.open[0] = s, s
		e.refresh(id)
	}
	return e, logicClick(t, e), reopen
}

func logicClick(t *testing.T, e *studio) func(string, int) {
	return func(key string, step int) {
		t.Helper()
		size := image.Pt(960, 600)
		e.paint(size)
		for _, b := range e.buttons {
			if b.field != "gameplay/"+key || b.step != step {
				continue
			}
			if !b.bounds.In(image.Rectangle{Max: size}) || b.disabled {
				t.Fatal("unavailable", key, b.bounds, e.status)
			}
			e.hit(center(b.bounds), size, false)
			return
		}
		if key == "open" { // an object without a graph
			pressField(t, e, "inspector/more", 0)
			menuPress(t, e, "Gameplay graph")
			return
		}
		t.Fatal("missing control", key, e.status)
	}
}

func TestGameplayPlayAndLiveEdit(t *testing.T) {
	e, click, reopen := logicStudio(t, false)
	click("open", 0)
	click("switch", 0)
	before, ok := e.logicGraph()
	if ops, err := gameplay.Decode(before.Nodes); !ok || err != nil || len(ops) != 5 {
		t.Fatal(before, e.status)
	}
	e.execute(platform.KeyZ, true)
	if _, ok := e.logicGraph(); ok {
		t.Fatal("undo attach")
	}
	e.execute(platform.KeyY, true)
	click("node/4", 0)
	click("mode", 0)
	click("value", 1)
	changed, _ := e.logicGraph()
	if changed.Nodes == before.Nodes {
		t.Fatal("action unchanged", e.status)
	}
	reopen()
	if got, _ := e.logicGraph(); got != changed {
		t.Fatal("lost graph on reopen")
	}
	click("open", 0)
	e.execute(keyPlay, false)
	if e.play == nil {
		t.Fatal(e.status)
	}
	click("pulse", 0)
	e.advance(1)
	if e.current().local[1] != 1.05 || e.play.Graphs.Visited != 15 {
		t.Fatal("wrong true path", e.current().local, e.play.Graphs.Visited, e.status)
	}
	if out := os.Getenv("TROGON_GAMEPLAY_OUT"); out != "" {
		e.paint(image.Pt(960, 600))
		f, err := os.Create(out)
		logicCheck(t, err)
		logicCheck(t, png.Encode(f, e.layer))
		logicCheck(t, f.Close())
	}
	click("pause", 0)
	e.advance(5)
	if e.play.Tick != 1 {
		t.Fatal("pause did not hold tick")
	}
	click("node/5", 0)
	click("mode", 0)
	click("value", 1)
	click("pulse", 0)
	click("step", 0)
	if e.current().local[1] != .05 || e.play.Graphs.Visited != 23 {
		t.Fatal("wrong false path after live edit", e.current().local, e.play.Graphs.Visited, e.status)
	}
	e.execute(platform.KeyEscape, false)
	if got, _ := e.logicGraph(); got != changed || e.scene.Document.Dirty() || e.current().local[1] != 0 {
		t.Fatal("Play leaked into document", got, e.current().local)
	}
	click("remove", 0)
	if _, ok := e.logicGraph(); ok {
		t.Fatal("remove")
	}
	e.execute(platform.KeyZ, true)
	if got, _ := e.logicGraph(); got != changed {
		t.Fatal("undo remove")
	}
}

func TestGameplayGraphLinks(t *testing.T) {
	e, click, _ := logicStudio(t, false)
	click("open", 0)
	click("timer", 0)
	click("mode", 0)
	click("add", 0)
	click("op", 1)
	click("axis", 1)
	click("node/1", 0)
	click("wire/-1", 0)
	click("node/3", 0)
	g, _ := e.logicGraph()
	program, err := gameplay.Decode(g.Nodes)
	logicCheck(t, err)
	if len(program) != 3 || program[0].Else != 3 || program[2].Op != gameplay.Set || program[2].Axis != 1 {
		t.Fatal(program)
	}
	beforeDelete := g.Nodes
	click("node/2", 0)
	click("delete", 0)
	g, _ = e.logicGraph()
	program, err = gameplay.Decode(g.Nodes)
	logicCheck(t, err)
	if len(program) != 2 || program[0].Next != 0 || program[0].Else != 2 {
		t.Fatal(program)
	}
	e.execute(platform.KeyZ, true)
	g, _ = e.logicGraph()
	if g.Nodes != beforeDelete {
		t.Fatal("node undo lost")
	}
}

func TestGameplayNestedPrefab(t *testing.T) {
	e, click, reopen := logicStudio(t, true)
	for _, n := range e.nodes {
		if n.name == "Nested" {
			e.refresh(n.id)
			break
		}
	}
	if e.current().name != "Nested" {
		t.Fatal(e.current().name)
	}
	click("open", 0)
	click("mode", 0)
	click("value", 1)
	ref := core.FieldRef{Entity: e.current().id, Component: gameplay.GraphComponentID, Field: 1}
	if f, ok := e.scene.Document.PrefabField(ref); !ok || !f.Overridden {
		t.Fatal("missing override", e.status)
	}
	reopen()
	if f, ok := e.scene.Document.PrefabField(ref); !ok || !f.Overridden {
		t.Fatal("lost override", e.status)
	}
	click("open", 0)
	e.execute(keyPlay, false)
	e.advance(1)
	if e.current().local[0] != 2.05 {
		t.Fatal("nested graph did not execute", e.current().local, e.status)
	}
	e.execute(keyPlay, false)
	click("revert", 0)
	reopen()
	if f, ok := e.scene.Document.PrefabField(ref); !ok || f.Overridden || f.Resolved != f.Base {
		t.Fatal("revert lost", e.status)
	}
}

func TestGameplayDebugWithoutStartingExternalGame(t *testing.T) {
	e, click, _ := logicStudio(t, false)
	e.game.dir = "separate-preview"
	click("open", 0)
	click("start", 0)
	click("mode", 0)
	click("add", 0)
	click("test", 0)
	if !e.held || e.play == nil || e.game.host != nil {
		t.Fatal("expected local debug copy")
	}
	e.advance(60)
	if e.play.Tick != 0 {
		t.Fatal("initial pause lost")
	}
	click("step", 0)
	if e.play.Tick != 1 || e.current().local[0] != 1.1 {
		t.Fatal("start event did not fire", e.status)
	}
	click("pause", 0)
	e.advance(6)
	if e.play.Tick != 7 || e.current().local[0] != 1.1 {
		t.Fatal("start repeated", e.status)
	}
	e.execute(keyPlay, false)
	if e.play != nil || e.current().local[0] != 1 {
		t.Fatal("debug changes persisted")
	}
}

// The top bar and the graph panel share one pause.
func TestGameplayPauseFromTheTopBar(t *testing.T) {
	e, click, _ := logicStudio(t, false)
	click("open", 0)
	click("start", 0)
	click("mode", 0)
	click("add", 0)
	click("test", 0)
	e.pressKey(platform.KeyPeriod, false)
	if e.play.Tick != 1 || !e.held {
		t.Fatal("the period key did not step", e.play.Tick, e.status)
	}
	e.pressKey(platform.KeySpace, false)
	e.advance(6)
	if e.play.Tick != 7 {
		t.Fatal("Space did not let the game go on", e.play.Tick, e.status)
	}
	e.pressKey(platform.KeySpace, false)
	e.advance(6)
	click("pause", 0)
	e.advance(6)
	if e.play.Tick != 13 {
		t.Fatal("the panel did not let the game go on after Space", e.play.Tick, e.status)
	}
	click("pause", 0)
	e.advance(6)
	if !e.held || e.play.Tick != 13 {
		t.Fatal("the panel did not pause", e.play.Tick, e.status)
	}
}

func TestGameplayInteractiveLight(t *testing.T) {
	e, click, reopen := logicStudio(t, false)
	lamp := func() *gfx.SceneLight {
		st := e.store()
		obj, _ := st.Lookup(e.current().id)
		l, _ := st.Get(obj, gfx.SceneLightComponentID).(*gfx.SceneLight)
		return l
	}
	click("open", 0)
	click("lamp", 0)
	if lamp() == nil || lamp().Intensity != 1 {
		t.Fatal("missing scene light", e.status)
	}
	e.execute(platform.KeyZ, true)
	if _, ok := e.logicGraph(); ok || lamp() != nil {
		t.Fatal("attachment was not atomic")
	}
	e.execute(platform.KeyY, true)
	reopen()
	click("open", 0)
	click("test", 0)
	for _, want := range []float32{0, 1} {
		click("pulse", 0)
		click("step", 0)
		if lamp() == nil || lamp().Intensity != want {
			t.Fatalf("want %g, got %v", want, lamp())
		}
	}
	e.execute(keyPlay, false)
}
