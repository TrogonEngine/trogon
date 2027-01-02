package main

import (
	"math"
	"os"
	"testing"

	"github.com/trogonengine/trogon/foundation/core"
	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
	"github.com/trogonengine/trogon/foundation/core/contracts/platform"
	"github.com/trogonengine/trogon/graphics/render"
	"github.com/trogonengine/trogon/graphics/render/backend/wgpu"
)

func TestWindCarvedRidges(t *testing.T) {
	for i, d := range ridges {
		// Both ends must curve away from the straight tangent at the centre.
		left, _ := d.crest(-.55, 0)
		right, _ := d.crest(.55, 0)
		if math.Abs(float64(left+right)) < .15*float64(d.width) {
			t.Errorf("ridge %d has lost its sweep", i)
		}
		for _, v := range []float32{-.5, 0, .5} {
			x, _ := d.crest(v, 0)
			z := d.z + v*d.depth
			at := func(offset float32) float32 {
				return d.sample(x+offset*d.width, z, 0)[0]
			}
			if !(at(0) > at(-.15) && at(-.15) > at(.15) && at(.15) > 0) {
				t.Errorf("ridge %d at %.1f needs a higher crest and steeper lee face", i, v)
			}
		}
	}
}

func TestTravellingCrest(t *testing.T) {
	for i, d := range ridges {
		// Bend changes relative to the translating centre. Both endpoints
		// of the wrapped interval have the same bend and tangent.
		x0, _ := d.crest(0, 0)
		x1, _ := d.crest(0, .225*d.width)
		if math.Abs(float64(x0-x1)) < .02*float64(d.width) {
			t.Errorf("ridge %d only translates", i)
		}
		for _, v := range []float32{-.73, -.32, 0, .29, .68} {
			x, slope := d.crest(v, -1.8*d.width)
			wrapped, tangent := d.crest(v, 1.8*d.width)
			if math.Abs(float64(x-wrapped)) > 1e-5 || math.Abs(float64(slope-tangent)) > 1e-5 {
				t.Fatalf("ridge %d changes at wrap", i)
			}
		}
	}
}

func TestDuneSurface(t *testing.T) {
	motion := sandMotion()
	for k, d := range ridges {
		wrap := (1.8*float64(d.width) - float64(d.start)) / float64(d.speed)
		before, after := centers(wrap-.0001), centers(wrap+.0001)
		if before[k] < 0 || after[k] > 0 {
			t.Fatal("missed a crest wrap")
		}
		for i := -16; i <= 16; i++ {
			x, z := d.width*float32(i)*.15, d.z+.32*d.depth
			h := func(x, z float32) float32 { return surface(x, z, before) }
			if math.Abs(float64(h(x, z)-surface(x, z, after))) > .001 {
				t.Fatalf("ridge %d jumped across its boundary", k)
			}
			const e = .005
			p := vec{x, bed(x, z), z}
			n := vec{bed(x-e, z) - bed(x+e, z), 2 * e, bed(x, z-e) - bed(x, z+e)}.Normalize()
			pos, normal := motion.Vertex(0, p, n, before)
			if pos[1] != h(x, z) || pos.Sub(p).Len() > motion.MaxDisplacement {
				t.Fatalf("collision and mesh heights disagree at %v", p)
			}
			want := vec{h(x-e, z) - h(x+e, z), 2 * e, h(x, z-e) - h(x, z+e)}.Normalize()
			if diff := normal.Sub(want).Len(); !(diff < .002) {
				t.Fatalf("bad normal at %v, error %f", p, diff)
			}
		}
	}
}

func TestWindAndReset(t *testing.T) {
	var s scene
	o := options{storm: true, noSand: true}
	s.reset(o)
	initial := s.wind.travel
	for range core.DefaultTickRate {
		s.wind.advance()
	}
	saved := s.wind
	var p gfx.FramePacket
	s.wind.appendSand(&p, s.dust)
	var dust, bounces int
	c := centers(s.wind.travel)
	for i, b := range p.Billboards {
		if b.Look != 0 {
			dust++
		}
		if b.Position[1] < surface(b.Position[0], b.Position[2], c) {
			t.Fatalf("particle %d below the moving terrain", i)
		}
	}
	for _, g := range s.wind.sand[:grains] {
		if g.bounced {
			bounces++
		}
	}
	if dust < plumes/2 || len(p.Billboards)-dust < grains/2 || bounces == 0 {
		t.Fatalf("expected grains, dust and bouncing, got %d sprites, %d dust, %d bounces", len(p.Billboards), dust, bounces)
	}
	s.reset(options{})
	if s.wind.travel >= initial || s.noSand {
		t.Fatal("storm should start stronger than the breeze")
	}
	s.paused, s.yaw = true, .2
	s.reset(o)
	if s.paused || !s.noSand || s.yaw != 0 || s.wind.travel != initial {
		t.Fatal("reset did not restore startup state")
	}
	for range core.DefaultTickRate {
		s.wind.advance()
	}
	if s.wind.sand != saved.sand || s.wind.travel != saved.travel {
		t.Fatal("wind did not replay deterministically")
	}
}

func TestControls(t *testing.T) {
	var p player
	p.reset(p.options)
	app := core.NewApp()
	if err := p.bindControls(app); err != nil {
		t.Fatal(err)
	}
	if err := app.Start(); err != nil {
		t.Fatal(err)
	}
	defer app.Shutdown()
	step := func(keys ...platform.Key) {
		t.Helper()
		for _, key := range keys {
			if !app.Input().Push(core.InputEvent{Kind: core.InputPress, Device: core.DeviceKeyboard, Code: uint16(key)}) {
				t.Fatal("key rejected", key)
			}
		}
		if err := (core.ManualDriver{}).Step(app); err != nil {
			t.Fatal(err)
		}
	}
	tick := p.wind.tick
	step(platform.KeySpace, platform.KeyW, platform.KeyG, platform.KeyP, platform.KeyRight, platform.KeyC, platform.KeyUp)
	yaw := p.yaw
	step()
	if p.wind.tick != tick || !p.wind.storm || !p.noSand || !p.noRays || !(p.yaw > yaw && yaw > 0) || !p.glide || p.cameraTick != 0 || p.lift <= 0 {
		t.Fatal("a toggle repeated or the camera stopped while paused")
	}
	step(platform.KeyR)
	if p.wind.tick != tick || p.paused || p.wind.storm || p.noSand || p.noRays || p.yaw != 0 || p.lift != 0 || p.glide {
		t.Fatal("reset did not restore the opening frame")
	}
	step()
	if p.wind.tick != tick+1 {
		t.Fatal("expected the wind to resume")
	}
	step(platform.KeyEscape)
	if !app.QuitRequested() {
		t.Fatal("escape did not stop playback")
	}
}

func TestGlide(t *testing.T) {
	var s scene
	o := options{glide: true}
	s.reset(o)
	start, _ := s.camera()
	s.advance()
	moving, _ := s.camera()
	s.glide = false
	s.advance()
	held, _ := s.camera()
	if start == moving || moving != held {
		t.Fatal("glide should move, then hold its position")
	}
	// Try both orbit limits at the lowest manual setting over a full pass.
	s.lift = -2.35
	for tick := range 16 * core.DefaultTickRate {
		s.cameraTick = uint64(tick)
		s.wind.travel = 2 * float64(tick) / core.DefaultTickRate
		for _, yaw := range []float32{-.44, 0, .44} {
			s.yaw = yaw
			eye, aim := s.camera()
			floor := surface(eye[0], eye[2], centers(s.wind.travel))
			if !(eye[1] > floor+.5 && eye[2] > aim[2]) {
				t.Fatalf("camera intersects the dune or faces away at tick %d", tick)
			}
		}
	}
	s.reset(o)
	if eye, _ := s.camera(); eye != start || !s.glide {
		t.Fatal("reset should return to the start of the glide")
	}
}

func TestTimedDemo(t *testing.T) {
	p := player{options: options{demo: true}}
	p.reset(p.options)
	app := core.NewApp()
	if err := p.bindControls(app); err != nil {
		t.Fatal(err)
	}
	if err := app.Start(); err != nil {
		t.Fatal(err)
	}
	defer app.Shutdown()
	const end = 8 * core.DefaultTickRate
	for tick := 1; tick <= end; tick++ {
		if err := (core.ManualDriver{}).Step(app); err != nil {
			t.Fatal(err)
		}
		if app.QuitRequested() != (tick == end) {
			t.Fatalf("unexpected demo exit state at tick %d", tick)
		}
	}
}

func TestVulkanDunes(t *testing.T) {
	if testing.Short() || os.Getenv("GOD3_GFX_BACKEND") != "vulkan" {
		t.Skip("requires Vulkan")
	}
	dev, err := wgpu.Open(wgpu.Config{Backend: gfx.BackendVulkan})
	if err != nil {
		t.Fatal(err)
	}
	defer dev.Close()
	r, err := render.New(dev, settings())
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	var s scene
	if err = s.build(r, options{}); err != nil {
		t.Fatal(err)
	}
	defer s.sand.Close()
	if err = r.PrewarmBuiltins(); err != nil {
		t.Fatal(err)
	}
	if err = r.PrewarmMaterials(); err != nil {
		t.Fatal(err)
	}
	t.Logf("GPU deformation %v", s.sand.GPU())
	const w, h = 320, 180
	var frame uint64
	var rippleOffset pair
	draw := func() []byte {
		t.Helper()
		frame++
		p := gfx.FramePacket{Frame: frame}
		if err := s.frame(&p, w, h, gfx.TargetOffscreen); err != nil {
			t.Fatal(err)
		}
		// Control the sand shader independently of the mesh so texture
		// motion alone cannot make the geometry check pass.
		p.Environment.Wind.Offset = rippleOffset
		pixels := make([]byte, w*h*4)
		if err := readFrame(r, &p, pixels); err != nil {
			t.Fatal(err)
		}
		return pixels
	}
	check := func(name string, a, b []byte, threshold float64) {
		t.Helper()
		var sum float64
		for i, v := range a {
			if i%4 != 3 {
				sum += math.Abs(float64(v) - float64(b[i]))
			}
		}
		diff := sum / (w * h * 3)
		t.Logf("%s mean change %.3f/255", name, diff)
		if diff < threshold {
			t.Errorf("missing %s", name)
		}
	}
	full := draw()
	s.noRays = true
	grains := draw()
	check("god rays", full, grains, 1)
	s.noSand = true
	bare := draw()
	check("particles", grains, bare, .03)
	rippleOffset[0] = -.016
	check("wind ripples", bare, draw(), .05)
	rippleOffset[0] = 0
	s.wind.travel += 3
	migrated := draw()
	check("dune motion", bare, migrated, 1)
	s.cameraTick = 8 * core.DefaultTickRate
	check("glide", migrated, draw(), 1)
}
