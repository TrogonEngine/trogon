package menu

import (
	"fmt"
	"image"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"

	"github.com/trogonengine/trogon/content/mods/manager"
	"github.com/trogonengine/trogon/content/mods/records"
	"github.com/trogonengine/trogon/content/mods/scripting"
	"github.com/trogonengine/trogon/foundation/core"
	"github.com/trogonengine/trogon/foundation/core/contracts/platform"
)

func TestMenu(t *testing.T) {
	o := manager.Options{Dir: t.TempDir(), API: scripting.API{"start": {}}}
	m := New(nil, o)
	if err := m.Init(nil); err != nil {
		t.Fatal(err)
	}
	defer m.Shutdown(nil)
	key := func(k platform.Key) { m.key(k); m.settle() }
	key(platform.KeyF1)
	if !m.Visible || m.paint() == nil || len(m.items) != 0 {
		t.Fatal("empty menu")
	}
	for i := range visibleRows + 2 {
		name := fmt.Sprintf("item%d", i)
		dir := filepath.Join(o.Dir, name)
		if err := os.Mkdir(dir, 0755); err != nil {
			t.Fatal(err)
		}
		for file, s := range map[string]string{"mod.json": fmt.Sprintf(`{"id":%q}`, name), "game.tmod": "func start(){}"} {
			if err := os.WriteFile(filepath.Join(dir, file), []byte(s), 0600); err != nil {
				t.Fatal(err)
			}
		}
	}
	key(platform.KeyR)
	if len(m.items) != 8 {
		t.Fatal(m.items)
	}
	for range 10 {
		key(platform.KeyDown)
	}
	if m.top != 2 || m.selected != 7 {
		t.Fatalf("end: %d/%d", m.top, m.selected)
	}
	m.pointer(row(1).Min.Add(image.Pt(4, 4)), true)
	if m.selected != 3 {
		t.Fatal("wrong row after scroll")
	}
	m.pointer(image.Pt(640, 330), true)
	m.settle()
	if !m.items[3].Disabled {
		t.Fatal("click failed")
	}
	key(platform.KeyEnter)
	key(platform.KeyPageUp)
	if m.items[2].ID != "item3" || m.selected != 2 || m.items[2].Disabled {
		t.Fatal(m.items)
	}
	key(platform.KeyEscape)
	if m.Visible {
		t.Fatal("failed to close")
	}
	key(platform.KeyF1)
	if m.items[2].ID != "item3" {
		t.Fatal("order did not persist")
	}
	if err := os.WriteFile(filepath.Join(o.Dir, "loadout.json"), []byte("{"), 0600); err != nil {
		t.Fatal(err)
	}
	key(platform.KeyR)
	if !m.failed || m.paint() == nil || len(m.items) != 0 {
		t.Fatal("invalid loadout kept stale results")
	}
}

// surface shows the panel pixel for pixel.
type surface struct{}

func (surface) DrawPanel(*image.RGBA) error { return nil }
func (surface) PanelPoint(_ *image.RGBA, x, y float32) (float32, float32) {
	return x, y
}

// drawing stands for the renderer, whose system the menu draws after.
type drawing struct{ core.BasePlugin }

func (drawing) ID() string { return "render" }
func (drawing) Build(app *core.App) error {
	return app.AddSystem(core.Render, core.System{Name: "render.draw", Run: func(*core.SystemCtx) {}})
}

// A click counts also in the frame in which the list moved.
func TestClickAfterScroll(t *testing.T) {
	o := manager.Options{Dir: t.TempDir(), API: scripting.API{"start": {}}}
	for i := range visibleRows + 2 {
		dir := filepath.Join(o.Dir, fmt.Sprintf("item%d", i))
		if err := os.Mkdir(dir, 0755); err != nil {
			t.Fatal(err)
		}
		for file, s := range map[string]string{"mod.json": fmt.Sprintf(`{"id":"item%d"}`, i), "game.tmod": "func start(){}"} {
			if err := os.WriteFile(filepath.Join(dir, file), []byte(s), 0600); err != nil {
				t.Fatal(err)
			}
		}
	}
	m := New(surface{}, o)
	m.Visible = true
	app := core.NewApp(drawing{}, m)
	if err := app.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() { _ = app.Shutdown() }()
	at := row(3).Min.Add(image.Pt(4, 4))
	frame := func(events ...core.InputEvent) {
		t.Helper()
		for _, ev := range events {
			if !app.Input().Push(ev) {
				t.Fatalf("refused %+v", ev)
			}
		}
		if err := app.FrameUpdate(20 * time.Millisecond); err != nil {
			t.Fatal(err)
		}
	}
	click := []core.InputEvent{
		{Kind: core.InputPointer, Device: core.DeviceMouse, X: float32(at.X), Y: float32(at.Y)},
		{Kind: core.InputPress, Device: core.DeviceMouse, Code: platform.MouseLeft},
		{Kind: core.InputRelease, Device: core.DeviceMouse, Code: platform.MouseLeft},
	}
	frame()
	for name, first := range map[string]core.InputEvent{
		"wheel": {Kind: core.InputScroll, Device: core.DeviceMouse, Y: -1},
		"arrow": {Kind: core.InputPress, Device: core.DeviceKeyboard, Code: platform.KeyDown},
	} {
		m.selected, m.top = 0, 0
		frame(append([]core.InputEvent{first}, click...)...)
		if m.selected != 3 {
			t.Errorf("%s: row %d is selected after a click on row 3", name, m.selected)
		}
		frame()
	}
	m.selected, m.top = 0, 0
	for i := range 4 { // a touchpad
		frame(core.InputEvent{Kind: core.InputScroll, Device: core.DeviceMouse, Y: -.25})
		if want := i / 3; m.selected != want {
			t.Errorf("row %d after %d quarters of a notch, want %d", m.selected, i+1, want)
		}
	}
}

// The menu works the same while the game is paused, and does not see the
// input of the pause again after it.
func TestPausedClock(t *testing.T) {
	m := New(surface{}, manager.Options{Dir: t.TempDir()})
	app := core.NewApp(drawing{}, m)
	if err := app.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() { _ = app.Shutdown() }()
	frames := func(events ...core.InputEvent) {
		t.Helper()
		for _, ev := range events {
			if !app.Input().Push(ev) {
				t.Fatalf("refused %+v", ev)
			}
		}
		for range 3 {
			if err := app.FrameUpdate(20 * time.Millisecond); err != nil {
				t.Fatal(err)
			}
			m.settle()
		}
	}
	tap := func(k platform.Key) {
		t.Helper()
		press := core.InputEvent{Kind: core.InputPress, Device: core.DeviceKeyboard, Code: k}
		frames(press, press, core.InputEvent{Kind: core.InputRelease, Device: core.DeviceKeyboard, Code: k})
	}
	expect := func(when string, visible bool, selected int) {
		t.Helper()
		if m.Visible != visible || m.selected != selected {
			t.Errorf("%s: visible %t, row %d", when, m.Visible, m.selected)
		}
	}
	tap(platform.KeyF1)
	expect("F1", true, 0)
	app.Clock().SetPaused(true)
	tap(platform.KeyEscape)
	expect("paused, Escape", false, 0)
	tap(platform.KeyF1)
	expect("paused, F1", true, 0)
	m.items = make([]manager.Info, 5)
	tap(platform.KeyDown)
	expect("paused, arrow", true, 1)
	for range 2 {
		frames(core.InputEvent{Kind: core.InputScroll, Device: core.DeviceMouse, Y: -1})
	}
	expect("paused, wheel", true, 3)
	at := row(2).Min.Add(image.Pt(4, 4))
	frames(core.InputEvent{Kind: core.InputPointer, Device: core.DeviceMouse, X: float32(at.X), Y: float32(at.Y)},
		core.InputEvent{Kind: core.InputPress, Device: core.DeviceMouse, Code: platform.MouseLeft},
		core.InputEvent{Kind: core.InputRelease, Device: core.DeviceMouse, Code: platform.MouseLeft})
	expect("paused, click", true, 2)
	app.Clock().SetPaused(false)
	frames()
	expect("running again", true, 2)
	tap(platform.KeyDown)
	expect("running, arrow", true, 3)
}

// The frames go on while a look at the mods takes long, and what the player
// does meanwhile is done afterwards, in order.
func TestSlowMods(t *testing.T) {
	var gate atomic.Pointer[chan struct{}]
	var ended atomic.Int32
	o := manager.Options{Dir: t.TempDir(), API: scripting.API{"start": {}}, Content: &records.Definition{Schema: records.Schema{"item": {"name": {Type: records.Text}}}}}
	o.ValidateContent = func(*records.Catalog) error {
		if g := gate.Load(); g != nil {
			select {
			case <-*g:
			case <-time.After(10 * time.Second):
			}
		}
		ended.Add(1)
		return nil
	}
	for i := range 4 {
		dir := filepath.Join(o.Dir, fmt.Sprintf("item%d", i))
		if err := os.Mkdir(dir, 0o755); err != nil {
			t.Fatal(err)
		}
		for file, s := range map[string]string{"mod.json": fmt.Sprintf(`{"id":"item%d"}`, i), "game.tmod": "func start(){}"} {
			if err := os.WriteFile(filepath.Join(dir, file), []byte(s), 0o600); err != nil {
				t.Fatal(err)
			}
		}
	}
	m := New(surface{}, o)
	app := core.NewApp(drawing{}, m)
	if err := app.Start(); err != nil {
		t.Fatal(err)
	}
	stopped := false
	defer func() {
		if !stopped {
			_ = app.Shutdown()
		}
	}()
	tap := func(keys ...platform.Key) {
		t.Helper()
		for _, k := range keys {
			for _, kind := range []core.InputKind{core.InputPress, core.InputRelease} {
				if !app.Input().Push(core.InputEvent{Kind: kind, Device: core.DeviceKeyboard, Code: k}) {
					t.Fatal("refused a key")
				}
			}
		}
		if err := app.FrameUpdate(20 * time.Millisecond); err != nil {
			t.Fatal(err)
		}
	}
	shut := make(chan struct{})
	gate.Store(&shut)
	before := ended.Load()
	tap(platform.KeyF1)
	if ended.Load() != before {
		t.Fatal("the frame waited for the mods")
	}
	if !m.Visible || !m.loading || m.panel == nil {
		t.Fatal("no menu while the mods are read")
	}
	tap(platform.KeyEscape)
	if m.Visible {
		t.Fatal("the menu does not close while the mods are read")
	}
	tap(platform.KeyF1)
	tap(platform.KeyPageDown, platform.KeyPageDown, platform.KeyEnter)
	close(shut)
	for range 4 { // the first look, and one after each change
		m.settle()
		tap()
	}
	if m.loading || len(m.queued) != 0 || m.failed || m.message == "" {
		t.Fatalf("loading %t, %d inputs wait, message %q", m.loading, len(m.queued), m.message)
	}
	// Item 0 went down twice and is off.
	if m.selected != 2 || m.items[2].ID != "item0" || !m.items[2].Disabled {
		t.Fatalf("row %d of %+v", m.selected, m.items)
	}
	// A change under way as the game ends is still written.
	tap(platform.KeyEnter)
	stopped = true
	if err := app.Shutdown(); err != nil {
		t.Fatal(err)
	}
	next, err := manager.Open(o)
	if err != nil {
		t.Fatal(err)
	}
	defer next.Close()
	if c := next.List()[2]; c.ID != "item0" || c.Disabled {
		t.Errorf("the last change is lost: %+v", c)
	}
}
