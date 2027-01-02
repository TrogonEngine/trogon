package window

import (
	"strings"
	"testing"
	"time"

	"github.com/gogpu/gpucontext"

	"github.com/trogonengine/trogon/foundation/core"
	"github.com/trogonengine/trogon/foundation/core/contracts/platform"
)

// TestHIDKeys checks the mapping from gogpu's keys to HID usage IDs: known
// positions land on their HID codes, every key gogpu names outside the
// media, volume, browser and launch groups is mapped, and no two keys
// share a code.
func TestHIDKeys(t *testing.T) {
	spot := map[gpucontext.Key]platform.Key{
		gpucontext.KeyA: 0x04, gpucontext.KeyZ: 0x1D, gpucontext.Key1: 0x1E, gpucontext.Key0: 0x27,
		gpucontext.KeyEnter: 0x28, gpucontext.KeySpace: 0x2C, gpucontext.KeyF1: 0x3A, gpucontext.KeyF12: 0x45,
		gpucontext.KeyF13: 0x68, gpucontext.KeyF24: 0x73, gpucontext.KeyNumpad1: 0x59, gpucontext.KeyNumpad9: 0x61,
		gpucontext.KeyNumpad0: 0x62, gpucontext.KeyRightSuper: 0xE7, gpucontext.KeyUp: 0x52,
	}
	for k, want := range spot {
		if got, ok := hidKey(k); !ok || got != want {
			t.Errorf("hidKey(%v) = %#x, %v; want %#x", k, got, ok, want)
		}
	}
	seen := map[platform.Key]gpucontext.Key{}
	for k := gpucontext.Key(1); k < 512; k++ {
		name := k.String()
		if name == "Unknown" || strings.HasPrefix(name, "Key(") {
			continue // not a key gogpu names
		}
		code, ok := hidKey(k)
		if !ok {
			if k >= gpucontext.KeyMediaPlayPause && k != gpucontext.KeyContextMenu {
				continue // media, volume, browser and launch keys have no HID keyboard-page code
			}
			t.Errorf("gogpu key %v (%d) has no HID code", k, k)
			continue
		}
		if code == 0 || code >= 256 {
			t.Errorf("gogpu key %v maps to %#x, outside the snapshot's codes", k, code)
		}
		if prev, dup := seen[code]; dup {
			t.Errorf("gogpu keys %v and %v both map to %#x", prev, k, code)
		}
		seen[code] = k
	}
	if _, ok := hidKey(gpucontext.KeyUnknown); ok {
		t.Error("KeyUnknown has a HID code")
	}
}

// wheel is a window that sends both kinds of scroll event, as gogpu does.
type wheel struct {
	gpucontext.NullEventSource
	plain  func(dx, dy float64)
	detail func(gpucontext.ScrollEvent)
}

func (w *wheel) OnScroll(f func(dx, dy float64))              { w.plain = f }
func (w *wheel) OnScrollEvent(f func(gpucontext.ScrollEvent)) { w.detail = f }

func (w *wheel) turn(dx, dy float64, mode gpucontext.ScrollDeltaMode) {
	if w.detail != nil {
		w.detail(gpucontext.ScrollEvent{DeltaX: dx, DeltaY: dy, DeltaMode: mode})
	}
	if w.plain != nil {
		w.plain(dx, dy)
	}
}

// A touchpad reports pixels and a wheel lines. The game gets lines.
func TestScrollInLines(t *testing.T) {
	app := core.NewApp()
	if err := app.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() { _ = app.Shutdown() }()
	es := &wheel{}
	NewPlugin(Config{}).bindEvents(es, app.Input())
	for _, c := range []struct {
		dx, dy       float64
		mode         gpucontext.ScrollDeltaMode
		wantX, wantY float32
	}{
		{0, 1, gpucontext.ScrollDeltaLine, 0, 1},
		{-2, 0, gpucontext.ScrollDeltaLine, -2, 0},
		{-3, 30, gpucontext.ScrollDeltaPixel, -.2, 2},
		{0, -1, gpucontext.ScrollDeltaPage, 0, -20},
	} {
		es.turn(c.dx, c.dy, c.mode)
		if err := app.FrameUpdate(20 * time.Millisecond); err != nil {
			t.Fatal(err)
		}
		if x, y := app.Input().Snapshot().Scroll(); x != c.wantX || y != c.wantY {
			t.Errorf("%v %v in %v scrolls %v, %v lines, want %v, %v", c.dx, c.dy, c.mode, x, y, c.wantX, c.wantY)
		}
	}
}

func TestWindowInputOverflow(t *testing.T) {
	app := core.NewApp()
	if err := app.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() { _ = app.Shutdown() }()
	in := app.Input()
	w := windowInput{in: in}
	tick := func() {
		if err := app.FrameUpdate(20 * time.Millisecond); err != nil {
			t.Fatal(err)
		}
		w.retry()
	}
	press := core.InputEvent{Kind: core.InputPress, Device: core.DeviceKeyboard, Code: 4}
	release := press
	release.Kind = core.InputRelease
	fill := func() {
		for range core.MaxQueuedInput {
			w.push(core.InputEvent{Kind: core.InputText, Device: core.DeviceKeyboard, X: 'a'})
		}
	}
	w.push(press)
	tick()
	if !in.Snapshot().Down(press.Device, press.Code) {
		t.Fatal("missing initial press")
	}
	fill()
	for range 100 {
		w.push(release)
	}
	if len(w.pending) != 1 {
		t.Fatalf("one repeated release queued %d retries", len(w.pending))
	}
	tick()
	tick()
	if in.Snapshot().Down(press.Device, press.Code) {
		t.Fatal("key stuck after queue overflow")
	}

	w.push(press)
	tick()
	fill()
	w.push(core.InputEvent{Kind: core.InputFocus})
	w.push(core.InputEvent{Kind: core.InputFocus, X: 1})
	tick()
	tick()
	if !in.Snapshot().Focused() || in.Snapshot().Down(press.Device, press.Code) {
		t.Fatal("lost focus transition during overflow")
	}

	// A second tap can reuse a touch slot while its first release waits.
	w.push(core.InputEvent{Kind: core.InputPress, Device: core.DeviceTouch, X: 10})
	tick()
	fill()
	w.push(core.InputEvent{Kind: core.InputRelease, Device: core.DeviceTouch, X: 11})
	w.push(core.InputEvent{Kind: core.InputPress, Device: core.DeviceTouch, X: 80})
	w.push(core.InputEvent{Kind: core.InputRelease, Device: core.DeviceTouch, X: 81})
	tick()
	tick()
	if got := in.Snapshot().Touches(nil); len(got) != 1 || got[0].Down || got[0].X != 11 {
		t.Fatalf("first finger lost its release: %+v", got)
	}

	// A deferred hardware event cannot release a key held by a replay.
	in.SetAccepted(core.Sources(core.SourceReplay))
	press.Source = core.SourceReplay
	in.Push(press)
	tick()
	fill()
	w.push(release)
	tick()
	tick()
	if !in.Snapshot().Down(press.Device, press.Code) {
		t.Fatal("deferred hardware release bypassed the source mask")
	}
}
