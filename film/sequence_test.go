package film

import (
	"bytes"
	"context"
	"github.com/go-gl/mathgl/mgl32"
	"github.com/trogonengine/trogon/core/contracts/gfx"
	"github.com/trogonengine/trogon/render"
	"github.com/trogonengine/trogon/render/testscene"
	"github.com/trogonengine/trogon/render/wgpu"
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

func TestVulkanBatch(t *testing.T) { checkBatch(t, gfx.BackendVulkan) }
func TestDX12Batch(t *testing.T)   { checkBatch(t, gfx.BackendDX12) }
func TestMetalBatch(t *testing.T)  { checkBatch(t, gfx.BackendMetal) }

func checkBatch(t *testing.T, backend gfx.Backend) {
	if testing.Short() || os.Getenv("GOD3_GFX_BACKEND") != string(backend) {
		t.Skipf("select GOD3_GFX_BACKEND=%s for film export", backend)
	}
	s, p := scene()
	dev, err := wgpu.Open(wgpu.Config{Backend: backend, NoFallback: true})
	if err != nil {
		t.Fatal(err)
	}
	defer dev.Close()
	r, err := render.New(dev, render.Config{NoBackgroundPrewarm: true, HardwareRayQueries: backend == gfx.BackendVulkan, ShadowSize: 128, ProbeSize: 16, AntiAliasing: render.AAOff})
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
	job.First, job.Last, job.Samples = 1, 1, 16
	job.Spectral, job.ThinLens = true, true
	s.Lens.Iris = gfx.Iris{Blades: 5, Squeeze: 1.5}
	dir = t.TempDir()
	path = filepath.Join(dir, "00000001.exr")
	run()
	if b := read(); len(b) != len(a) || bytes.Equal(a, b) {
		t.Fatal("spectral thin-lens EXR", len(b))
	}
}

func TestJointAndMorphScrub(t *testing.T) {
	s, p := scene()
	_, j := p.AddPalette(1)
	j[0] = mgl32.Scale3D(2, 1, 1)
	p.Morphs = []gfx.MorphWeight{{Weight: .3}}
	s.Tracks = append(s.Tracks, Track{Kind: Joint, Keys: []Key{{Frame: 0}, {Frame: 2, Value: mgl32.Vec4{2, 4, 6}}}}, Track{Kind: Morph, Keys: []Key{{Frame: 0}, {Frame: 2, Value: mgl32.Vec4{1}}}})
	sample, _, err := s.Sample(p, 1)
	if err != nil {
		t.Fatal(err)
	}
	if sample.Joints[0][0] != 2 || sample.Joints[0].Col(3) != (mgl32.Vec4{1, 2, 3, 1}) || sample.Morphs[0].Weight != .5 || p.Joints[0][12] != 0 || p.Morphs[0].Weight != .3 {
		t.Fatal("seek mutated the base or lost deformation")
	}
}
