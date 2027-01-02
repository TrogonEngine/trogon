package film

import (
	"context"
	"errors"
	"math"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/go-gl/mathgl/mgl32"

	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
	"github.com/trogonengine/trogon/graphics/render"
	"github.com/trogonengine/trogon/graphics/render/backend/wgpu"
	"github.com/trogonengine/trogon/graphics/render/scene/shapes"
)

// stopInFrame cancels a job once a frame has some strips.
type stopInFrame struct {
	context.Context
	cancel context.CancelFunc
	strips string
}

func (c *stopInFrame) Err() error {
	if files, _ := filepath.Glob(c.strips); len(files) >= 4 {
		c.cancel()
	}
	return c.Context.Err()
}

// A program that starts again in the middle of a frame has not drawn the
// frames before. The IDs, mattes and motion of its strips must not change.
func TestVulkanResumeProcess(t *testing.T) {
	if testing.Short() || os.Getenv("GOD3_GFX_BACKEND") != string(gfx.BackendVulkan) {
		t.Skip("select GOD3_GFX_BACKEND=vulkan for film export")
	}
	at := func(x float32) mgl32.Vec4 { return mgl32.Vec4{x, 0, -5} }
	// The left and the right cube change places.
	s := Sequence{FPS: 24, Lens: render.StandardCamera(), Tracks: []Track{
		{Kind: Actor, Target: 0, Keys: []Key{{0, at(-1), false}, {2, at(1), false}}},
		{Kind: Actor, Target: 2, Keys: []Key{{0, at(1), false}, {2, at(-1), false}}},
	}}
	job := Job{SceneKey: "swap", Last: 2, Subframes: 1, Samples: 4, Bounces: 2, Mattes: true, CheckpointRows: 8}
	run := func(ctx context.Context, dir string) error {
		dev, err := wgpu.Open(wgpu.Config{Backend: gfx.BackendVulkan, NoFallback: true})
		if err != nil {
			t.Fatal(err)
		}
		defer dev.Close()
		r, err := render.New(dev, render.Config{NoBackgroundPrewarm: true, ShadowSize: 128, ProbeSize: 16, AntiAliasing: render.AAOff})
		if err != nil {
			t.Fatal(err)
		}
		defer r.Close()
		if err := r.PrewarmBuiltins(); err != nil {
			t.Fatal(err)
		}
		mesh, err := r.CreateMesh(shapes.CubeMesh())
		if err != nil {
			t.Fatal(err)
		}
		p := &gfx.FramePacket{Views: []gfx.View{{View: mgl32.Ident4(), Width: 64, Height: 48}}, Lights: []gfx.Light{{Position: mgl32.Vec3{0, 2, 0}, Intensity: 30, Color: mgl32.Vec3{1, 1, 1}, Range: 8}}}
		for i := range 3 {
			p.Instances = append(p.Instances, gfx.Instance{Mesh: mesh, MotionID: uint64(i + 1), Color: mgl32.Vec4{1, 1, 1, 1},
				Transform: mgl32.Translate3D(float32(i)-1, 0, -5).Mul4(mgl32.Scale3D(.4, .4, .4))})
		}
		return s.Run(ctx, r, p, dir, job)
	}
	whole, part := t.TempDir(), t.TempDir()
	if err := run(t.Context(), whole); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	stop := &stopInFrame{Context: ctx, cancel: cancel, strips: filepath.Join(part, "00000002.exr.*.parts", "*.strip")}
	if err := run(stop, part); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
	if err := run(t.Context(), part); err != nil {
		t.Fatal(err)
	}
	var channels [2]map[string][]float32
	for i, dir := range []string{whole, part} {
		b, err := os.ReadFile(filepath.Join(dir, "00000002.exr"))
		if err != nil {
			t.Fatal(err)
		}
		channels[i] = readChannels(t, b, 64, 48)
	}
	for name, want := range channels[0] {
		if !slices.EqualFunc(want, channels[1][name], func(a, b float32) bool { return math.Float32bits(a) == math.Float32bits(b) }) {
			t.Errorf("the resumed frame has another %s", name)
		}
	}
	if left, _ := filepath.Glob(filepath.Join(part, "*.parts")); len(left) != 0 {
		t.Errorf("strips stay: %v", left)
	}
}

// Whenever the program was killed, the strips of a frame go once it is done.
func TestStripsGo(t *testing.T) {
	s, p := scene()
	dir := filepath.Join(t.TempDir(), "take [1]")
	if err := os.Mkdir(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	job := Job{SceneKey: "k", Subframes: 1, Samples: 1, Bounces: 1, CheckpointRows: 8}
	name := filepath.Join(dir, "00000000.exr")
	signature, err := s.signature(p, job)
	if err != nil {
		t.Fatal(err)
	}
	save := func() *frameStrips {
		t.Helper()
		parts, err := newFrameStrips(name, signature)
		if err != nil {
			t.Fatal(err)
		}
		if err := (stripSample{parts, scanBand{rows: 48}, 0}).SaveStrip(0, 0, 8, 0, make([]byte, 64)); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(parts.dir, ".saving-1"), nil, 0600); err != nil {
			t.Fatal(err)
		}
		return parts
	}
	gone := func(parts *frameStrips) {
		t.Helper()
		if _, err := os.Stat(parts.dir); !errors.Is(err, os.ErrNotExist) {
			t.Errorf("the strips stay: %v", err)
		}
	}
	// In the middle of a strip, before another run ended the frame.
	parts := save()
	if err := parts.cleanup(); err != nil {
		t.Fatal(err)
	}
	gone(parts)
	// After the frame was in place.
	parts = save()
	f := &render.ReferenceFrame{Width: 64, Height: 48, Pixels: make([]render.ReferencePixel, 64*48)}
	if err := publish(name, f, receipt{Job: signature}, false, frameHeader{}); err != nil {
		t.Fatal(err)
	}
	if err := s.Run(t.Context(), new(render.Renderer), p, dir, job); err != nil {
		t.Fatal(err)
	}
	gone(parts)
}
