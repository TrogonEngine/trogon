package film

import (
	"bytes"
	"context"
	"github.com/go-gl/mathgl/mgl32"
	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
	"github.com/trogonengine/trogon/graphics/render"
	"github.com/trogonengine/trogon/graphics/render/backend/wgpu"
	"github.com/trogonengine/trogon/graphics/render/scene/shapes"
	"math"
	"os"
	"path/filepath"
	"reflect"
	"slices"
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

// A premultiplied colour holds its opacity, so both fade.
func TestPremultipliedOpacity(t *testing.T) {
	s, p := scene()
	p.Looks = []gfx.ParticleLook{{Blend: gfx.ParticlePremultiplied}}
	e := &p.GPUEmitters[0]
	e.Look = 1
	fx := &s.Tracks[len(s.Tracks)-1]
	for _, c := range []struct {
		color, half mgl32.Vec4
	}{{mgl32.Vec4{.5, .25, 0, 1}, mgl32.Vec4{.25, .125, 0, .5}}, {mgl32.Vec4{.5, .25, 0, .5}, mgl32.Vec4{.5, .25, 0, .5}}, {mgl32.Vec4{4, 2, 0, 0}, mgl32.Vec4{2, 1, 0, 0}}} {
		e.Color = c.color
		fx.Keys = []Key{{1, mgl32.Vec4{0, 0, -2, .5}, false}}
		for at, want := range map[float64]mgl32.Vec4{0: {}, 1: c.half} {
			if got, _, err := s.Sample(p, at); err != nil || got.GPUEmitters[0].Color != want {
				t.Errorf("%v at frame %v is %v, want %v: %v", c.color, at, got.GPUEmitters[0].Color, want, err)
			}
		}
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
	p.Instances[0].Mesh, err = r.CreateMesh(shapes.CubeMesh())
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
	original := job
	job.Samples, job.Adaptive, job.TemporalDenoise = 16, .03, true
	dir = t.TempDir()
	path = filepath.Join(dir, "00000001.exr")
	run()
	temporal := read()
	layers := readChannels(t, temporal, 64, 48)
	for _, count := range layers["Samples"] {
		if n := math.Float32bits(count); n < 24 || n > 32 {
			t.Fatal("wrong shutter sample count", n)
		}
	}
	if len(layers["Samples"]) != 64*48 || len(layers["Raw.R"]) != 64*48 {
		t.Fatal("missing adaptive temporal channels")
	}
	if err := os.Truncate(path, 12); err != nil {
		t.Fatal(err)
	}
	run()
	if !bytes.Equal(temporal, read()) {
		t.Fatal("temporal resume depends on earlier render order")
	}
	job.CompressEXR = true
	dir = t.TempDir()
	path = filepath.Join(dir, "00000001.exr")
	run()
	compressed := read()
	packed := readChannels(t, compressed, 64, 48)
	for name, values := range layers {
		if !slices.Equal(values, packed[name]) {
			t.Fatal("ZIP changed", name)
		}
	}
	t.Log("temporal EXR sizes", len(temporal), len(compressed))
	if err := os.Truncate(path, 12); err != nil {
		t.Fatal(err)
	}
	run()
	if !bytes.Equal(compressed, read()) {
		t.Fatal("compressed resume changed bytes")
	}
	path = filepath.Join(dir, "00000002.exr")
	cut := readChannels(t, read(), 64, 48)
	for _, ch := range []string{"R", "G", "B"} {
		if !slices.Equal(cut[ch], cut["Raw."+ch]) {
			t.Fatal("reused history on cut", ch)
		}
	}
	job.FutureDenoise = true
	job.CheckpointRows = 8
	dir = t.TempDir()
	path = filepath.Join(dir, "00000000.exr")
	run()
	firstFuture := read()
	if err := os.Truncate(path, 12); err != nil {
		t.Fatal(err)
	}
	run()
	if !bytes.Equal(firstFuture, read()) {
		t.Fatal("backward pass changed on resume")
	}
	path = filepath.Join(dir, "00000001.exr")
	if !bytes.Equal(compressed, read()) {
		t.Fatal("next camera cut leaked backward")
	}
	job = original
	checkRollingShutter(t, s, r, p)
	checkFilmCurves(t, s, r, p)
	checkFilmSpectral(t, s, r, p)
	checkOverscan(t, r, p.Instances[0].Mesh)
	checkInterruptedFrame(t, s, r, p)
	checkPanorama(t, r, p.Instances[0].Mesh)
	job.First, job.Last, job.Samples = 1, 1, 16
	job.Spectral, job.ThinLens = true, true
	s.Lens.Iris = gfx.Iris{Blades: 5, Squeeze: 1.5}
	dir = t.TempDir()
	path = filepath.Join(dir, "00000001.exr")
	run()
	if b := read(); slices.Equal(readChannels(t, b, 64, 48)["R"], readChannels(t, a, 64, 48)["R"]) {
		t.Fatal("spectral thin-lens EXR", len(b))
	}

	// A glass ball focuses sunlight onto the moving cube. Compare the
	// same subframes, then reproduce the map after a damaged output.
	ball, err := r.CreateMesh(shapes.SphereMesh(24, 48))
	if err != nil {
		t.Fatal(err)
	}
	white := mgl32.Vec4{1, 1, 1, 1}
	glass, err := r.CreateMaterial(&gfx.MaterialDesc{Alpha: gfx.AlphaBlend, Params: gfx.MaterialParams{
		BaseColor: white, GlassIOR: 1.5, Optics: gfx.MaterialOptics{SolidGlass: true, AbbeNumber: 15},
	}})
	if err != nil {
		t.Fatal(err)
	}
	p.Instances = append(p.Instances, gfx.Instance{Mesh: ball, Material: glass, Color: white,
		Transform: mgl32.Translate3D(-.95, 0, -1.55).Mul4(mgl32.Scale3D(.43, .43, .43))})
	p.Sun = gfx.DirectionalLight{Direction: mgl32.Vec3{.6, 0, -.8}, Color: white.Vec3(), Shadows: true}
	job.SceneKey = "glass"
	dir = t.TempDir()
	path = filepath.Join(dir, "00000001.exr")
	run()
	straight := read()
	job.Caustics = render.ReferenceCaustics{Photons: 1 << 15, Radius: .08}
	if s.Run(t.Context(), r, p, dir, job) == nil {
		t.Fatal("resumed a frame without its photon map")
	}
	dir = t.TempDir()
	path = filepath.Join(dir, "00000001.exr")
	run()
	focused := read()
	if slices.Equal(readChannels(t, straight, 64, 48)["R"], readChannels(t, focused, 64, 48)["R"]) {
		t.Fatal("caustics had no effect on the EXR")
	}
	if err := os.Truncate(path, 12); err != nil {
		t.Fatal(err)
	}
	run()
	if !bytes.Equal(focused, read()) {
		t.Fatal("photon map changed on resume")
	}
	t.Log("spectral caustics with thin lens reproduced exactly")

	job.DenoisePasses = 4
	if s.Run(t.Context(), r, p, dir, job) == nil {
		t.Fatal("reused unfiltered output for denoising")
	}
	dir = t.TempDir()
	path = filepath.Join(dir, "00000001.exr")
	run()
	denoised := read()
	plain, clean := readChannels(t, focused, 64, 48), readChannels(t, denoised, 64, 48)
	for _, name := range []string{"Z", "ID", "N.X", "N.Y", "N.Z", "Motion.X", "Motion.Y", "Raster.R", "Raster.G", "Raster.B"} {
		if !slices.Equal(plain[name], clean[name]) {
			t.Fatal("extra captures changed", name)
		}
	}
	changed := 0
	for _, name := range []string{"R", "G", "B"} {
		for k, value := range clean[name] {
			raw := clean["Raw."+name][k]
			if raw != clean["Direct."+name][k]+clean["Indirect."+name][k]+clean["Emission."+name][k] {
				t.Fatal("wrong raw sum", name, k)
			}
			if d := value - raw; d < -1e-5 || d > 1e-5 {
				changed++
			}
		}
	}
	if changed == 0 {
		t.Fatal("no filtered indirect light")
	}
	if err := os.Truncate(path, 12); err != nil {
		t.Fatal(err)
	}
	run()
	if !bytes.Equal(denoised, read()) {
		t.Fatal("denoised frame changed on resume")
	}
	t.Log("reproduced denoised spectral frame, changed RGB components", changed)

	// A single filtered capture keeps the same paths, photon map and
	// shutter samples as an unfiltered one. Match all original channels.
	job.DenoisePasses, job.Samples = 0, 32
	dir = t.TempDir()
	path = filepath.Join(dir, "00000001.exr")
	run()
	plain = readChannels(t, read(), 64, 48)
	job.DenoisePasses = 1
	dir = t.TempDir()
	path = filepath.Join(dir, "00000001.exr")
	run()
	clean = readChannels(t, read(), 64, 48)
	for name, values := range plain {
		if name == "R" || name == "G" || name == "B" {
			name = "Raw." + name
		}
		if !slices.Equal(values, clean[name]) {
			t.Fatal("single-pass denoising changed", name)
		}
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
