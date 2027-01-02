package render

import (
	"context"
	"errors"
	"github.com/go-gl/mathgl/mgl32"
	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
	"github.com/trogonengine/trogon/graphics/render/scene/shapes"
	"os"
	"slices"
	"testing"
	"time"
)

func TestDisplayWaitCancelled(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if err := waitForDisplay(ctx, time.Now().Add(time.Minute)); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
}

func TestVulkanFramePacing(t *testing.T) {
	if os.Getenv("GOD3_GFX_BACKEND") != "vulkan" {
		t.Skip("requires Vulkan")
	}
	s := newStage(t, 128, 96, Config{AntiAliasing: AATemporal, DisableRayTracing: true})
	s.p.Instances = []gfx.Instance{{Mesh: s.mesh(shapes.CubeMesh()), Material: s.unlit(mgl32.Vec4{1, .2, .1, 1}), Transform: mgl32.Translate3D(0, 0, -4), Color: mgl32.Vec4{1, 1, 1, 1}}}
	const dt = 10 * time.Millisecond
	origin := time.Unix(100, 0)
	clock := origin
	pacer := FramePacer{Interval: dt, now: func() time.Time { return clock }, wait: func(ctx context.Context, d time.Time) error { clock = d; return ctx.Err() }}
	var ticks []int64
	var generated []bool
	present := func(frame PacedFrame) error {
		if frame.Texture == 0 || frame.Generated == (frame.Texture == s.r.views[0].out) || !frame.Deadline.Equal(clock) {
			t.Fatal("incorrect presentation", frame)
		}
		ticks = append(ticks, clock.Sub(origin).Milliseconds())
		generated = append(generated, frame.Generated)
		return nil
	}
	for i, delay := range []time.Duration{0, 4, 9, 26, 4, 6} {
		s.p.Frame++
		s.p.Views[0].Lens.Cut = i == 4
		s.draw()
		clock = clock.Add(delay * time.Millisecond)
		for range 2 {
			if err := pacer.Present(t.Context(), s.r, 0, present); err != nil {
				t.Fatal(err)
			}
		}
	}
	t.Logf("HUD ticks in ms %v generated %v", ticks, generated)
	if !slices.Equal(ticks, []int64{0, 10, 20, 30, 40, 66, 76, 86, 96}) || !slices.Equal(generated, []bool{false, true, false, true, false, false, false, true, false}) {
		t.Error("unexpected pacing around stall or cut")
	}
	// Miss the midpoint inside the timer, after the interpolation succeeded.
	before := clock
	late := before.Add(25 * time.Millisecond)
	pacer.wait = func(ctx context.Context, d time.Time) error {
		clock = d
		if clock.Before(late) {
			clock = late
		}
		return ctx.Err()
	}
	ticks, generated = nil, nil
	s.p.Frame++
	s.draw()
	if err := pacer.Present(t.Context(), s.r, 0, func(f PacedFrame) error {
		ticks = append(ticks, clock.Sub(before).Milliseconds())
		generated = append(generated, f.Generated)
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	t.Logf("delayed wake ticks %v generated %v", ticks, generated)
	if !slices.Equal(ticks, []int64{25}) || !slices.Equal(generated, []bool{false}) || !pacer.last.Equal(late) {
		t.Error("stale midpoint delayed the real frame")
	}
}
