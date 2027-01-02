package app

import (
	"testing"
	"time"

	"github.com/gogpu/gpucontext"
	"github.com/trogonengine/trogon/presentation/ui/input/event"
	"github.com/trogonengine/trogon/presentation/ui/input/gesture"
)

// stepClock is a clock a test advances by hand.
type stepClock struct{ t time.Time }

func newStepClock() *stepClock              { return &stepClock{t: time.Unix(1_000_000, 0)} }
func (c *stepClock) now() time.Time         { return c.t }
func (c *stepClock) step(d time.Duration)   { c.t = c.t.Add(d) }
func (c *stepClock) equal(t time.Time) bool { return c.t.Equal(t) }
func (c *stepClock) stamp() time.Duration   { return time.Duration(c.t.UnixNano()) }

func TestWithClock_FrameAndEventTime(t *testing.T) {
	clock := newStepClock()
	a := New(WithClock(clock.now))
	a.SetRoot(newMockWidget())
	ctx := a.Window().Context()

	a.Frame()
	if got := ctx.Now(); !clock.equal(got) {
		t.Fatalf("Now after first frame = %v, want the clock's %v", got, clock.t)
	}
	if got := ctx.DeltaTime(); got != 0 {
		t.Fatalf("DeltaTime of the first frame = %v, want 0 (rebased on the clock)", got)
	}

	clock.step(16 * time.Millisecond)
	a.Frame()
	if got := ctx.DeltaTime(); got != 16*time.Millisecond {
		t.Errorf("DeltaTime = %v, want 16ms (one clock step)", got)
	}

	// A frame with no clock step has no elapsed time, however long it took.
	a.Frame()
	if got := ctx.DeltaTime(); got != 0 {
		t.Errorf("DeltaTime with a stopped clock = %v, want 0", got)
	}

	clock.step(5 * time.Millisecond)
	a.HandleEvent(event.NewKeyEvent(event.KeyPress, event.KeyA, 'a', event.ModNone))
	if got := ctx.Now(); !clock.equal(got) {
		t.Errorf("Now during event = %v, want the clock's %v", got, clock.t)
	}
}

func TestWindow_SetClock(t *testing.T) {
	a := New()
	a.SetRoot(newMockWidget())
	w := a.Window()

	clock := newStepClock()
	w.SetClock(clock.now)
	if got := w.Context().Now(); !clock.equal(got) {
		t.Fatalf("Now after SetClock = %v, want %v", got, clock.t)
	}
	clock.step(10 * time.Millisecond)
	w.Frame()
	if got := w.Context().DeltaTime(); got != 10*time.Millisecond {
		t.Errorf("DeltaTime after SetClock = %v, want 10ms", got)
	}

	// nil restores the wall clock.
	before := time.Now()
	w.SetClock(nil)
	w.Frame()
	if got := w.Context().Now(); got.Before(before) {
		t.Errorf("Now after SetClock(nil) = %v, want wall time at or after %v", got, before)
	}
}

func TestWindow_DefaultClockIsWallClock(t *testing.T) {
	a := New()
	before := time.Now()
	got := a.Window().now()
	if got.Before(before) || got.After(time.Now()) {
		t.Errorf("default clock = %v, want wall time near %v", got, before)
	}
}

// legacyEventSource hides mockEventSource's OnPointer so the bridge takes
// the legacy mouse path, which synthesizes pointer events.
type legacyEventSource struct{ gpucontext.EventSource }

// Double-click timing follows the clock, not the wall time between calls.
func TestWithClock_SynthesizedPointerTimestamps(t *testing.T) {
	clock := newStepClock()
	es := &mockEventSource{}
	a := New(WithEventSource(legacyEventSource{es}), WithClock(clock.now))
	var counts []int
	var last time.Duration
	click := gesture.NewClickRecognizer(gesture.ClickConfig{
		OnClick: func(d gesture.ClickDetails) {
			counts = append(counts, d.ClickCount)
			last = d.Timestamp
		},
	})
	a.SetRoot(newGestureAwareMock(click))
	a.Frame()

	tap := func() {
		es.onMousePress(gpucontext.MouseButtonLeft, 10, 10)
		es.onMouseMove(10, 10) // a held-button move is synthesized too
		es.onMouseRelease(gpucontext.MouseButtonLeft, 10, 10)
	}

	tap()
	clock.step(100 * time.Millisecond) // inside the double-click window
	tap()
	clock.step(time.Second) // far outside it
	tap()

	want := []int{1, 2, 1}
	if len(counts) != len(want) {
		t.Fatalf("click counts = %v, want %v", counts, want)
	}
	for i := range want {
		if counts[i] != want[i] {
			t.Fatalf("click counts = %v, want %v", counts, want)
		}
	}
	if got, want := last, clock.stamp(); got != want {
		t.Errorf("last click timestamp = %v, want the clock's %v", got, want)
	}
}
