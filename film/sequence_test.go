package film

import (
	"bytes"
	"context"
	"github.com/go-gl/mathgl/mgl32"
	"github.com/trogonengine/core/contracts/gfx"
	"github.com/trogonengine/render"
	"github.com/trogonengine/render/testscene"
	"github.com/trogonengine/render/wgpu"
	"os"
	"path/filepath"
	"reflect"
	"testing"
)

func scene() (Sequence, *gfx.FramePacket) {
	lens := render.StandardCamera()
	lens.Focal = 35
	s := Sequence{FPS: 24, Lens: lens, Tracks: []Track{
		{Kind: Camera, Keys: []Key{{0, mgl32.Vec4{}, false}, {2, mgl32.Vec4{1, 0, 0}, true}}},
		{Kind: Aim, Keys: []Key{{0, mgl32.Vec4{0, 0, -4}, false}}},
		{Kind: Actor, Keys: []Key{{0, mgl32.Vec4{-.2, 0, -4}, false}, {2, mgl32.Vec4{.2, 0, -4}, false}}},
		{Kind: Tint, Keys: []Key{{0, mgl32.Vec4{1, .2, .03, 1}, false}, {4, mgl32.Vec4{.1, .6, 1, 1}, false}}},
		{Kind: Lamp, Keys: []Key{{0, mgl32.Vec4{.2, 2, 0, 30}, false}}},
		{Kind: Sound, Name: "boom", Keys: []Key{{1, mgl32.Vec4{.85}, false}}},
		{Kind: FX, Keys: []Key{{1, mgl32.Vec4{0, 0, -2, 1}, false}}},
	}}
	p := &gfx.FramePacket{Views: []gfx.View{{View: mgl32.Ident4(), Width: 64, Height: 48}}, Instances: []gfx.Instance{{MotionID: 1, Transform: mgl32.Ident4()}}, Lights: []gfx.Light{{Color: mgl32.Vec3{1, 1, 1}, Range: 8}}, GPUEmitters: []gfx.GPUEmitter{{Seed: 27, Count: 12, Lifetime: 120, Start: mgl32.Vec2{.08, .08}, Color: mgl32.Vec4{1, .8, .2, 1}}}}
	return s, p
}
func TestScrub(t *testing.T) {
	s, p := scene()
	a, c, err := s.Sample(p, 1.5)
	if err != nil || a.Views[0].Lens.Cut || a.Views[0].View != mgl32.Ident4() || a.Instances[0].Transform[12] < .09 || len(c) != 1 || c[0].Seconds != .5/24 || a.GPUEmitters[0].StartTick != 2 {
		t.Fatal(a, c, err)
	}
	b, _, err := s.Sample(p, 2)
	if err != nil || !b.Views[0].Lens.Cut {
		t.Fatal(b, err)
	}
	d, _, err := s.Sample(p, 1.5)
	if err != nil || !reflect.DeepEqual(a, d) || p.Instances[0].Transform != mgl32.Ident4() {
		t.Fatal("scrub", err)
	}
}
func TestVulkanBatch(t *testing.T) {
	if testing.Short() || os.Getenv("GOD3_GFX_BACKEND") != "vulkan" {
		t.Skip("Vulkan")
	}
	s, p := scene()
	dev, err := wgpu.Open(wgpu.Config{Backend: gfx.BackendVulkan})
	if err != nil {
		t.Fatal(err)
	}
	defer dev.Close()
	r, err := render.New(dev, render.Config{NoBackgroundPrewarm: true, HardwareRayQueries: true, ShadowSize: 128, ProbeSize: 16, AntiAliasing: render.AAOff})
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	if err = r.PrewarmBuiltins(); err != nil {
		t.Fatal(err)
	}
	p.Instances[0].Mesh, err = r.CreateMesh(testscene.CubeMesh())
	if err != nil {
		t.Fatal(err)
	}
	job := Job{First: 0, Last: 2, Warmup: 1, Subframes: 2, Samples: 2, Bounces: 2, SceneKey: "test"}
	dir := t.TempDir()
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if s.Run(ctx, r, p, dir, job) == nil {
		t.Fatal("cancel")
	}
	run := func() {
		t.Helper()
		if err := s.Run(t.Context(), r, p, dir, job); err != nil {
			t.Fatal(err)
		}
	}
	run()
	path := filepath.Join(dir, "00000001.exr")
	read := func() []byte {
		data, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		return data
	}
	a := read()
	if le.Uint32(a) != 20000630 || !bytes.Contains(a, []byte("Raster.R")) || !bytes.Contains(a, []byte("Motion.Y")) || len(a) < 64*48*27*4 {
		t.Fatal("EXR", len(a))
	}
	if out := os.Getenv("TROGON_EXR_TEST"); out != "" {
		if err = os.WriteFile(out, a, 0600); err != nil {
			t.Fatal(err)
		}
	}
	intact := filepath.Join(dir, "00000000.exr")
	first, err := os.Stat(intact)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Truncate(path, 12); err != nil {
		t.Fatal(err)
	}
	run()
	next, err := os.Stat(intact)
	if err != nil || !os.SameFile(first, next) || !bytes.Equal(a, read()) {
		t.Fatal("resume", err)
	}
	job.Seed++
	if s.Run(t.Context(), r, p, dir, job) == nil {
		t.Fatal("accepted incompatible batch")
	}
	t.Log("3 frames, two subframes each, reproduced damaged EXR", len(a))
}
