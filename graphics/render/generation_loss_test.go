//go:build !nullbackend

package render

import (
	"context"
	"errors"
	"fmt"
	"os"
	"slices"
	"testing"
	"time"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
	"github.com/trogonengine/trogon/graphics/render/scene/shapes"
)

func TestGenerationLoss(t *testing.T) {
	if testing.Short() || os.Getenv("GOD3_GFX_BACKEND") != "vulkan" {
		t.Skip("Vulkan")
	}
	s := newStage(t, 128, 96, Config{AntiAliasing: AATemporal, ResolutionScale: .5, DisableRayTracing: true, NoBackgroundPrewarm: true})
	r, p := s.r, s.p
	p.Instances = []gfx.Instance{{Mesh: s.mesh(shapes.CubeMesh()), MotionID: 1, Material: s.unlit(mgl32.Vec4{1, .02, .02, 1}), Transform: mgl32.Translate3D(0, 0, -4), Color: mgl32.Vec4{1, 1, 1, 1}}}
	up, err := r.cache.Get(temporalKey())
	if err != nil {
		t.Fatal(err)
	}
	mid, err := r.cache.Get(fullscreenKey(interpolateShader, 0, gfx.FormatRGBA8Unorm))
	if err != nil {
		t.Fatal(err)
	}
	draw := func(c *gfx.CommandList, d TemporalDispatch, pipe gfx.PipelineID) {
		drawLayer(&gfx.PassContext{Cmds: c, FrameGroup: d.FrameGroup}, "loss", d.Output, pipe, d.InputGroup, d.Width, d.Height)
	}
	var calls, real, cuts int
	fail := error(errors.ErrUnsupported)
	provider := TemporalAdapter{Name: "injected loss", Backend: r.Caps().Backend,
		Upscale: func(c *gfx.CommandList, d TemporalDispatch) error {
			real++
			if d.Reset {
				cuts++
			}
			draw(c, d, up)
			return nil
		},
		Generate: func(c *gfx.CommandList, d TemporalDispatch) error {
			calls++
			if calls == 3 && fail != nil {
				// A failed encoder can leave partial commands. Never submit them.
				c.BeginPass(gfx.RenderPassDesc{Label: "abandoned"})
				return fmt.Errorf("generation unavailable: %w", fail)
			}
			draw(c, d, mid)
			return nil
		},
	}
	if err := r.SetTemporalAdapter(&provider); err != nil {
		t.Fatal(err)
	}
	clock := time.Unix(200, 0)
	pacer := FramePacer{Interval: time.Millisecond * 10, now: func() time.Time { return clock }, wait: func(_ context.Context, d time.Time) error { clock = d; return nil }}
	var events []int
	var deadlines []time.Time
	// Composite the HUD once for each presented image, including the
	// real image whose candidate midpoint was declined.
	hud := func(f PacedFrame) error {
		if f.Texture == 0 || f.Generated == (f.Texture == r.views[0].out) {
			t.Fatal("wrong presentation image")
		}
		id := int(p.Frame)
		if f.Generated {
			id = -id
		}
		events = append(events, id)
		deadlines = append(deadlines, clock)
		return nil
	}
	for i := 1; i <= 7; i++ {
		p.Frame = uint64(i)
		s.draw()
		for range 2 {
			if err := pacer.Present(t.Context(), r, 0, hud); err != nil {
				t.Fatal(err)
			}
		}
		if i >= 4 {
			if _, ok, err := r.InterpolateView(0); ok || err != nil || !r.FrameGenerationUnavailable() {
				t.Fatal("stale midpoint", err)
			}
		}
	}
	t.Logf("HUD presentation order (negative = generated) %v, upscales %d, generation requests %d", events, real, calls)
	if !slices.Equal(events, []int{1, -2, 2, -3, 3, 4, 5, 6, 7}) || calls != 3 || real < 7 || cuts != real-6 {
		t.Fatal("history or presentation discontinuity", calls, real, cuts)
	}
	for i := 1; i < len(deadlines); i++ {
		if deadlines[i].Sub(deadlines[i-1]) != pacer.Interval {
			t.Fatal("HUD timing gap", i)
		}
	}
	if err := r.SetTemporalAdapter(&provider); err != nil || r.FrameGenerationUnavailable() {
		t.Fatal("did not rearm", err)
	}
	for range 2 {
		p.Frame++
		s.draw()
	}
	if _, ok, err := r.InterpolateView(0); !ok || err != nil {
		t.Fatal("missing rearmed generation", err)
	}
	fatal := errors.New("submission failed")
	fail, calls = fatal, 2
	p.Frame++
	s.draw()
	if _, ok, err := r.InterpolateView(0); ok || !errors.Is(err, fatal) || r.FrameGenerationUnavailable() {
		t.Fatal("masked a different failure", err)
	}
	fail, calls = gfx.ErrUnsupported, 2
	if _, ok, err := r.InterpolateView(0); ok || err != nil || !r.FrameGenerationUnavailable() {
		t.Fatal("gfx decline", err)
	}
}
