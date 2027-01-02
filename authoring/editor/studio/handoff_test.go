package studio

import (
	"bytes"
	"encoding/json"
	"errors"
	"image"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/trogonengine/trogon/authoring/editor/workspace/document"
	"github.com/trogonengine/trogon/authoring/editor/workspace/project"
	"github.com/trogonengine/trogon/foundation/core"
	"github.com/trogonengine/trogon/foundation/core/contracts/platform"
	"github.com/trogonengine/trogon/foundation/core/store"
)

func openForUpdate(t *testing.T, root string, r *Resume) *studio {
	t.Helper()
	a := core.NewApp(store.NewPlugin(), previewTypes{}, &lift{})
	if err := a.Start(); err != nil {
		t.Fatal(err)
	}
	e := &studio{root: root, path: "scenes/marker.scene,scenes/platform.scene",
		screenPath: "screens/hud.screen", recover: r != nil, resume: r}
	if err := e.Init(a); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = a.Shutdown() })
	return e
}

func sampleProject(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	if err := os.CopyFS(dir, os.DirFS("../examples/minimal")); err != nil {
		t.Fatal(err)
	}
	return dir
}

func TestHandoffReplaysEdits(t *testing.T) {
	root := sampleProject(t)
	e := openForUpdate(t, root, nil)
	e.execute(platform.KeyN, true)
	first := e.current().id
	e.execute(platform.KeyTab, true)
	e.execute(platform.KeyN, true)
	second := e.current().id
	e.pick((e.selected+1)%len(e.nodes), true)
	wanted := e.selection()
	e.flat = true
	e.view.yaw, e.view.distance, e.view.focus = 1.25, 11, vec{5, 4, 1}
	e.design.s.SetText("// Unsaved change\n" + e.design.s.Text())
	text := e.design.s.Text()
	e.openDesigner()
	var data []byte
	e.restart = func(tag string, r Resume) error {
		var err error
		data, err = json.Marshal(&r)
		return err
	}
	e.idle = time.Minute
	e.updateVersion = "v0.1.0-alpha.7"
	start := time.Now()
	if e.tryRestart(start, false) || e.tryRestart(start.Add(time.Minute), true) || e.tryRestart(start.Add(90*time.Second), false) {
		t.Fatal("switched before an uninterrupted idle period")
	}
	if !e.tryRestart(start.Add(2*time.Minute), false) {
		t.Fatal(e.status)
	}
	if e.tryRestart(start.Add(3*time.Minute), false) {
		t.Fatal("second handoff")
	}
	for _, sc := range e.open {
		if err := sc.Document.Close(); err != nil {
			t.Fatal(err)
		}
	}
	if err := e.design.s.Close(); err != nil {
		t.Fatal(err)
	}
	var state Resume
	if err := json.Unmarshal(data, &state); err != nil {
		t.Fatal(err)
	}
	s := openForUpdate(t, root, &state)
	if !state.Opened || s.scene.Path != "scenes/platform.scene" || len(s.open) != 2 ||
		!s.design.on || !s.flat || s.view.yaw != 1.25 || s.view.distance != 11 || s.view.focus != (vec{5, 4, 1}) ||
		!slices.Equal(s.selection(), wanted) || !s.marked(second) || s.design.s.Text() != text || s.design.s.Dirty() || s.unsaved() {
		t.Fatal("session lost state", s.status, s.scene.Path, s.selection(), wanted, s.design.s.Dirty())
	}
	s.design.on = false
	s.execute(platform.KeyTab, true)
	if s.current().id != first {
		t.Fatal("lost inactive selection")
	}
	s.execute(platform.KeyZ, true)
	if s.scene.Path != "scenes/platform.scene" {
		t.Fatal("lost cross-scene undo")
	}
	for _, name := range []string{"scenes/marker.scene", "scenes/platform.scene", "screens/hud.screen"} {
		got, err := os.ReadFile(filepath.Join(root, name))
		want, _ := os.ReadFile(filepath.Join("../examples/minimal", name))
		if err != nil || bytes.Equal(got, want) || strings.HasSuffix(name, ".screen") && string(got) != text {
			t.Fatal("did not save project file", name, err)
		}
	}
}

func TestHandoffDefersAndFailsClosed(t *testing.T) {
	e := openForUpdate(t, sampleProject(t), nil)
	e.updateVersion = "v0.1.0-alpha.7"
	e.idle = time.Minute
	called := false
	e.restart = func(_ string, _ Resume) error { called = true; return errors.New("bad update") }
	now := time.Now()
	for _, set := range []func(){
		func() { e.drag = &drag{} }, func() { e.conflict = &document.Conflict{} },
		func() { e.design.button = true }, func() { e.play = &project.Preview{} },
	} {
		set()
		e.quietSince = now.Add(-2 * time.Minute)
		if e.tryRestart(now, false) || called {
			t.Fatal("interrupted an interaction")
		}
		e.drag, e.conflict, e.design.button, e.play = nil, nil, false, nil
	}
	if e.tryRestart(now.Add(time.Minute), false) || !called || !strings.Contains(e.status, "bad update") {
		t.Fatal("failed start closed the editor", e.status)
	}
	called = false
	e.restart = func(_ string, _ Resume) error { called = true; return nil }
	path := project.SessionPath(e.root, e.key())
	if err := os.Rename(path, path+".previous"); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(path, 0700); err != nil {
		t.Fatal(err)
	}
	if e.tryRestart(now.Add(3*time.Minute), false) || called || !strings.Contains(e.status, "deferred") {
		t.Fatal("failed checkpoint closed the editor", e.status)
	}
}

func TestLiveToolsAndTheme(t *testing.T) {
	e := openForUpdate(t, sampleProject(t), nil)
	e.initLive()
	settings := []byte(`{"theme":{"status":"#123456"},"extensions":[{"id":"raise","label":"Raise","script":[{"move":[0,1.7,0]},{"snap":1}]}]}`)
	e.applyLive(LiveChange{Data: settings})
	e.paint(image.Pt(960, 600))
	if e.layer.RGBAAt(0, 590) != rgba(0x123456) {
		t.Fatal("theme did not change")
	}
	tools := e.commands.List()
	if len(tools) != 3 || tools[2].ID != "raise" {
		t.Fatal("lost compiled or live commands", tools)
	}
	old := e.current().local
	e.extend(tools[2])
	if e.current().local[1] != old[1]+2 {
		t.Fatal("script", old, e.current().local, e.status)
	}
	e.execute(platform.KeyZ, true)
	if e.current().local != old {
		t.Fatal("script is not a single undo step")
	}
	prev := e.commands
	for _, invalid := range []string{`{"theme":{"text":"red"}}`, `{"extensions":[{"id":"x","label":"x","script":[{"move":[1]}]}]}`, `{"exec":"bad"}`, `{}` + "{}"} {
		e.applyLive(LiveChange{Data: []byte(invalid)})
		if e.commands != prev {
			t.Fatal("invalid settings replaced the working tools")
		}
	}
	e.applyLive(LiveChange{Version: "v0.1.0-alpha.7", Data: []byte(`{"theme":{"status":"#abcdef"}}`)})
	if e.commands != prev {
		t.Fatal("release overrode project preferences")
	}
	e.applyLive(LiveChange{})
	e.paint(image.Pt(960, 600))
	if len(e.commands.List()) != 2 || e.layer.RGBAAt(0, 590) != rgba(0xabcdef) {
		t.Fatal("did not restore release settings")
	}
}
