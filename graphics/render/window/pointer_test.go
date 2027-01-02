package window

import (
	"testing"
	"testing/synctest"
	"time"

	"github.com/gogpu/gpucontext"
	"github.com/trogonengine/trogon/foundation/core"
)

type cursorStub struct {
	mode     gpucontext.CursorMode
	shape    gpucontext.CursorShape
	requests int
	decline  bool
}

func (c *cursorStub) SetCursorMode(m gpucontext.CursorMode) {
	c.requests++
	if !c.decline || m == gpucontext.CursorModeNormal {
		c.mode = m
	}
}
func (c *cursorStub) CursorMode() gpucontext.CursorMode  { return c.mode }
func (c *cursorStub) SetCursor(s gpucontext.CursorShape) { c.shape = s }

func TestMouseLookWithoutLock(t *testing.T) {
	for _, scale := range []float32{1, 1.5, 2} {
		var p Plugin
		c := cursorStub{decline: true}
		var tracker pointerTracker
		tracker.motion(100, 100, scale, cursorFree)
		p.syncPointerWith(&c, true)
		if c.shape != gpucontext.CursorNone || p.pointerMode.Load() != cursorFallback {
			t.Fatal("missing fallback")
		}
		var x, y float32
		for i := range 100 {
			p.syncPointerWith(&c, true)
			dx, dy := tracker.motion(float32(200+i*2), float32(200-i), scale, p.pointerMode.Load())
			x += dx
			y += dy
		}
		if x != 198 || y != -99 || c.requests != 1 {
			t.Fatal(scale, x, y, c.requests)
		}
		c.mode = gpucontext.CursorModeLocked
		p.syncPointerWith(&c, true)
		if dx, dy := tracker.motion(720, 450, scale, p.pointerMode.Load()); dx != 0 || dy != 0 || p.pointerMode.Load() != cursorLocked {
			t.Fatal("double motion on late grant")
		}
	}
}

// clicks is a window whose focus and mouse a test moves.
type clicks struct {
	gpucontext.NullEventSource
	focus          func(bool)
	press, release func(gpucontext.MouseButton, float64, float64)
}

func (c *clicks) OnFocus(f func(bool))                                            { c.focus = f }
func (c *clicks) OnMousePress(f func(gpucontext.MouseButton, float64, float64))   { c.press = f }
func (c *clicks) OnMouseRelease(f func(gpucontext.MouseButton, float64, float64)) { c.release = f }

// Only the click that brings the focus is dropped. After a return by keyboard
// the first click belongs to the game.
func TestClickAfterRefocus(t *testing.T) {
	for _, c := range []struct {
		wait time.Duration
		want bool
	}{{0, false}, {20 * time.Millisecond, false}, {time.Second, true}} {
		synctest.Test(t, func(t *testing.T) {
			var es clicks
			app := core.NewApp()
			NewPlugin(Config{}).bindEvents(&es, app.Input())
			es.focus(true)
			es.focus(false)
			es.focus(true)
			time.Sleep(c.wait)
			es.press(gpucontext.MouseButtonLeft, 5, 10)
			es.release(gpucontext.MouseButtonLeft, 5, 10)
			if _, _, got := app.Input().PendingClick(); got != c.want {
				t.Errorf("%v after the focus: the game got the click: %v, want %v", c.wait, got, c.want)
			}
		})
	}
}

func TestRefocusClickSwallowed(t *testing.T) {
	var s pointerTracker
	s.focus(true)
	if s.swallow(core.InputPress, 0) {
		t.Fatal("initial focus")
	}
	s.focus(false)
	s.focus(true)
	if !s.swallow(core.InputPress, 0) || !s.swallow(core.InputRelease, 0) || s.swallow(core.InputPress, 0) || s.swallow(core.InputRelease, 0) {
		t.Fatal("refocus click")
	}
}

// A browser grants the lock after the request has returned. The game asks once.
func TestLateLockTurnsTheView(t *testing.T) {
	p := NewPlugin(Config{})
	app, w := core.NewApp(), &events{}
	p.bindEvents(w, app.Input())
	c := cursorStub{decline: true}
	p.syncPointerWith(&c, true)
	p.noticeLock(&c)
	if p.PointerLocked() {
		t.Fatal("locked before the grant")
	}
	c.mode = gpucontext.CursorModeLocked
	p.noticeLock(&c)
	for range 10 {
		w.pointer(gpucontext.PointerEvent{Type: gpucontext.PointerMove, PointerType: gpucontext.PointerTypeMouse, X: 100, Y: 100, DeltaX: 7})
	}
	if x, _ := app.Input().PendingMotion(); x != 70 || !p.PointerLocked() || c.requests != 1 {
		t.Errorf("motion %v, want 70; locked %v after %d requests", x, p.PointerLocked(), c.requests)
	}
	p.syncPointerWith(&c, false)
	c.mode = gpucontext.CursorModeLocked
	if p.noticeLock(&c); p.PointerLocked() {
		t.Error("locked again without a request")
	}
}

// A window that opens behind another one gets no event about the focus.
func TestOpensWithoutFocus(t *testing.T) {
	for _, c := range []struct {
		name    string
		events  []bool
		focused bool
		open    time.Duration
		want    bool
	}{
		{name: "just opened", want: true},
		{name: "never focused", open: time.Second},
		{name: "focused", events: []bool{true}, focused: true, open: time.Second, want: true},
		{name: "left again", events: []bool{true, false}, open: time.Second},
	} {
		t.Run(c.name, func(t *testing.T) {
			app, es := core.NewApp(), &clicks{}
			if err := app.Start(); err != nil {
				t.Fatal(err)
			}
			defer func() { _ = app.Shutdown() }()
			w := NewPlugin(Config{}).bindEvents(es, app.Input())
			for _, on := range c.events {
				es.focus(on)
			}
			for range 3 {
				w.opened(c.focused, c.open)
			}
			if err := app.FrameUpdate(20 * time.Millisecond); err != nil {
				t.Fatal(err)
			}
			if got := app.Input().Snapshot().Focused(); got != c.want {
				t.Errorf("the game has the focus: %v, want %v", got, c.want)
			}
			if n := len(app.Input().Snapshot().Events()); n > max(1, len(c.events)) {
				t.Errorf("%d events", n)
			}
			if c.want {
				return
			}
			es.focus(true)
			es.press(gpucontext.MouseButtonLeft, 5, 10)
			if _, _, got := app.Input().PendingClick(); got {
				t.Error("the click that brought the focus acts")
			}
		})
	}
}

func TestPauseUnlocksAndRelocks(t *testing.T) {
	var p Plugin
	var c cursorStub
	for _, want := range []uint32{cursorLocked, cursorFree, cursorLocked} {
		p.syncPointerWith(&c, want == cursorLocked)
		if p.pointerMode.Load() != want || want == cursorFree && c.shape != gpucontext.CursorDefault {
			t.Fatal(want, c)
		}
	}
	if c.requests != 3 {
		t.Fatal(c.requests)
	}
}

func TestLockIsRequestedOnce(t *testing.T) {
	var p Plugin
	var c cursorStub
	for range 60 {
		p.syncPointerWith(&c, true)
	}
	if c.requests != 1 || c.mode != gpucontext.CursorModeLocked || !p.PointerLocked() {
		t.Fatal(c)
	}
	p.syncPointerWith(&c, false)
	if c.mode != gpucontext.CursorModeNormal || c.shape != gpucontext.CursorDefault {
		t.Fatal("menu retained cursor", c)
	}
}
