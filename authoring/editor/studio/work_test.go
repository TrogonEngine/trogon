package studio

import (
	"bytes"
	"log/slog"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/trogonengine/trogon/foundation/core"
	"github.com/trogonengine/trogon/foundation/core/contracts/platform"
	"github.com/trogonengine/trogon/foundation/core/contracts/world"
	"github.com/trogonengine/trogon/foundation/core/store"
	"github.com/trogonengine/trogon/graphics/render"
	"github.com/trogonengine/trogon/graphics/render/window"
)

// Slow steps must not pile up in the app's queue, which closes Studio when
// it is full.
func TestSlowFramesKeepUp(t *testing.T) {
	q := core.NewDoQueue(8)
	var w frameWork
	next, ran := 0, 0
	for frame := range 50 {
		for range 5 {
			n := next
			next++
			if err := w.add(q.Post, func() {
				if n != ran {
					t.Fatalf("step %d ran in place %d", n, ran)
				}
				ran++
			}); err != nil {
				t.Fatalf("frame %d: %v", frame, err)
			}
		}
		q.Drain(time.Nanosecond) // every step exceeds this budget
		if ran != next {
			t.Fatalf("frame %d leaves %d steps behind", frame, next-ran)
		}
	}
	// A step may add more, for the next safe point.
	if err := w.add(q.Post, func() { _ = w.add(q.Post, func() { ran = -1 }) }); err != nil {
		t.Fatal(err)
	}
	q.Drain(0)
	if ran == -1 {
		t.Fatal("ran in the same safe point")
	}
	if q.Drain(0); ran != -1 {
		t.Fatal("the added step is lost")
	}
}

func TestPassedOver(t *testing.T) {
	move, press := core.InputEvent{Kind: core.InputPointer}, core.InputEvent{Kind: core.InputPress}
	events := []core.InputEvent{move, move, press, move, move}
	for i, want := range []bool{true, false, false, true, false} {
		if passedOver(events, i) != want {
			t.Errorf("event %d: %v", i, !want)
		}
	}
}

func TestSlowStepIsNamed(t *testing.T) {
	var out bytes.Buffer
	w := frameWork{log: slog.New(slog.NewTextHandler(&out, nil))}
	q := core.NewDoQueue(8)
	slow := func() { time.Sleep(slowStep) }
	for range 3 {
		if err := w.add(q.Post, slow); err != nil {
			t.Fatal(err)
		}
		_ = w.add(q.Post, func() {})
		q.Drain(0)
	}
	if s := out.String(); strings.Count(s, "slow step") != 1 || !strings.Contains(s, "at=work_test.go:") {
		t.Fatalf("log: %q", s)
	}
}

// studioFrames registers the systems of a studio that a test sets up itself.
type studioFrames struct {
	core.BasePlugin
	s *studio
}

func (studioFrames) ID() string                  { return "test.studio" }
func (studioFrames) Requires() []core.Capability { return []core.Capability{world.Capability} }
func (p studioFrames) Build(a *core.App) error {
	if err := a.AddSystem(core.Render, core.System{Name: render.SystemDraw, Run: func(*core.SystemCtx) {}}); err != nil {
		return err
	}
	return p.s.Build(a)
}

// frameStudio is a studio whose frames run, with a window that never opens.
func frameStudio(t *testing.T) (*core.App, *studio) {
	t.Helper()
	root := t.TempDir()
	for _, name := range []string{"marker.scene", "marker.scene.meta"} {
		copyFile(t, "../examples/minimal/scenes/"+name, filepath.Join(root, name))
	}
	s := &studio{root: root, path: "marker.scene"}
	a := core.NewApp(store.NewPlugin(), previewTypes{}, studioFrames{s: s})
	if err := a.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = a.Shutdown() })
	if err := s.Init(a); err != nil {
		t.Fatal(err)
	}
	s.win = window.NewPlugin(window.Config{Width: testSize.X, Height: testSize.Y})
	return a, s
}

// sendFrame gives a studio, which is a plugin of a, one frame with events. It draws nothing.
func sendFrame(t *testing.T, a *core.App, s *studio, events ...core.InputEvent) {
	t.Helper()
	s.events = append(s.events, events...)
	for range 2 { // the work of a frame runs at the next safe point
		if err := a.FrameUpdate(time.Millisecond); err != nil {
			t.Fatal(err)
		}
	}
	if s.err != nil {
		t.Fatal(s.err)
	}
}

// A walking key that comes up under a sheet, or under the question on
// closing, is up.
func TestWalkKeyComesUpUnderADialog(t *testing.T) {
	a, s := frameStudio(t)
	addObject(t, s, "Floor")
	addObject(t, s, "Player")
	s.execute(keyPlay, false)
	s.advance(1)
	key := func(kind core.InputKind) core.InputEvent {
		return core.InputEvent{Kind: kind, Device: core.DeviceKeyboard, Code: platform.KeyW}
	}
	for _, c := range []struct {
		name        string
		open, close func()
		up          core.InputEvent
	}{
		{"sheet", func() { s.runByID("help.commands") }, s.closeSheet, key(core.InputRelease)},
		{"sheet without focus", func() { s.runByID("help.commands") }, s.closeSheet, core.InputEvent{Kind: core.InputFocus}},
		{"question", func() { s.closing = &closePrompt{} }, s.cancelClose, key(core.InputRelease)},
	} {
		sendFrame(t, a, s, key(core.InputPress))
		if s.sim == nil || s.sim.keys == 0 {
			t.Fatal(c.name, "the player does not walk", s.status)
		}
		c.open()
		if s.sheet == nil && s.closing == nil {
			t.Fatal(c.name, "is not open", s.status)
		}
		sendFrame(t, a, s, c.up)
		if c.close(); s.sim.keys != 0 {
			t.Error(c.name, "the player walks on")
		}
		s.sim.keys = 0
	}
}
