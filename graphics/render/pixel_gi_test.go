package render

import (
	"encoding/binary"
	"math"
	"testing"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
	"github.com/trogonengine/trogon/foundation/core/contracts/weather"
	"github.com/trogonengine/trogon/graphics/render/scene/shapes"
)

// newIndirectStage skips on the software device: paths through these
// scenes take it minutes. TestPixelGIToggle covers the passes there.
func newIndirectStage(t *testing.T, w, h int, cfg Config) *stage {
	t.Helper()
	s := newStage(t, w, h, cfg)
	if !s.r.dev.Caps().Backend.DesktopCompute() {
		t.Skip("requires a desktop GPU backend")
	}
	return s
}

// A closed room with a red and a blue wall, a block and one lamp. No
// skylight enters, so everything the lamp does not reach is bounced light.
func indirectRoom(s *stage) {
	p := s.p
	cube := s.mesh(shapes.CubeMesh())
	box := func(center, half, color mgl32.Vec3) {
		p.Instances = append(p.Instances, gfx.Instance{Mesh: cube, Color: color.Vec4(1),
			Transform: mgl32.Translate3D(center[0], center[1], center[2]).Mul4(mgl32.Scale3D(half[0], half[1], half[2]))})
	}
	white := mgl32.Vec3{.75, .75, .75}
	box(mgl32.Vec3{0, -2.1, -3}, mgl32.Vec3{2.2, .1, 4}, white)
	box(mgl32.Vec3{0, 2.1, -3}, mgl32.Vec3{2.2, .1, 4}, white)
	box(mgl32.Vec3{0, 0, -7}, mgl32.Vec3{2.2, 2.2, .1}, white)
	box(mgl32.Vec3{0, 0, 1}, mgl32.Vec3{2.2, 2.2, .1}, white)
	box(mgl32.Vec3{-2.1, 0, -3}, mgl32.Vec3{.1, 2.2, 4}, mgl32.Vec3{.8, .08, .05})
	box(mgl32.Vec3{2.1, 0, -3}, mgl32.Vec3{.1, 2.2, 4}, mgl32.Vec3{.05, .15, .8})
	box(mgl32.Vec3{-.4, -1.3, -5}, mgl32.Vec3{.6, .7, .6}, white)
	p.Environment.RayTracing = true
	p.Environment.Intensity = .00001
	p.Environment.Exposure = 1
	p.Lights = []gfx.Light{{Position: mgl32.Vec3{.9, 1.2, -4}, Intensity: 3, Range: 12, Color: mgl32.Vec3{1, 1, 1}, Shadows: true}}
}

func (s *stage) hdr() []mgl32.Vec3 {
	s.t.Helper()
	t := &s.r.views[0]
	raw := make([]byte, s.w*s.h*8)
	if err := s.r.dev.ReadTextureRegion(t.hdr, t.w, t.h, raw); err != nil {
		s.t.Fatal(err)
	}
	out := make([]mgl32.Vec3, s.w*s.h)
	for i := range out {
		for j := range 3 {
			out[i][j] = halfValue(raw[8*i+2*j:])
		}
	}
	return out
}

func (s *stage) settle(frames int) []mgl32.Vec3 {
	s.t.Helper()
	for range frames {
		s.p.Frame++
		s.draw()
	}
	return s.hdr()
}

func meanColor(px []mgl32.Vec3) (m mgl32.Vec3) {
	for _, c := range px {
		m = m.Add(c)
	}
	return m.Mul(1 / float32(len(px)))
}

func TestPixelGIReference(t *testing.T) {
	pixelGIReference(t, newIndirectStage(t, 120, 90, Config{NoBackgroundPrewarm: true, AntiAliasing: AAOff}), false)
}

// Many-light reflections share the trace pass with indirect light and must
// not change it.
func TestPixelGIReservoirs(t *testing.T) {
	pixelGIReference(t, newIndirectStage(t, 120, 90, Config{NoBackgroundPrewarm: true, AntiAliasing: AAOff, RayReservoirs: true}), false)
}

func pixelGIReference(t *testing.T, s *stage, native bool) {
	t.Helper()
	indirectRoom(s)
	direct := s.settle(2)
	if s.r.PixelGIActive(0) {
		t.Fatal("indirect light is on by default")
	}
	if err := s.r.SetPixelGI(true); err != nil {
		t.Fatal(err)
	}
	lit := s.settle(48)
	if !s.r.PixelGIActive(0) || s.r.HardwareRayQueriesActive() != native {
		t.Fatalf("indirect light active %v, native rays %v", s.r.PixelGIActive(0), s.r.HardwareRayQueriesActive())
	}
	ref, err := s.r.TraceReference(t.Context(), s.p, ReferenceSettings{Samples: 128, Bounces: 8, Seed: 3})
	if err != nil {
		t.Fatal(err)
	}
	// Compare blocks of 5x5 pixels: the reference is noisy too.
	const block = 5
	var gap, sum float64
	var got, want mgl32.Vec3
	for y := 0; y < s.h; y += block {
		for x := 0; x < s.w; x += block {
			var g, w mgl32.Vec3
			for j := range block * block {
				i := (y+j/block)*s.w + x + j%block
				g = g.Add(lit[i].Sub(direct[i]))
				// The raster passes leave 1/pi out of diffuse light.
				w = w.Add(ref.Pixels[i].Indirect.Mul(math.Pi))
			}
			for c := range 3 {
				gap += math.Abs(float64(g[c] - w[c]))
				sum += float64(w[c])
			}
			got, want = got.Add(g), want.Add(w)
		}
	}
	t.Logf("sum %v, reference %v, relative error %.3f", got, want, gap/sum)
	for c := range 3 {
		if math.Abs(float64(got[c]/want[c]-1)) > .06 {
			t.Errorf("channel %d: %.1f, reference %.1f", c, got[c], want[c])
		}
	}
	if gap/sum > .08 {
		t.Errorf("relative error %.3f", gap/sum)
	}
}

// An open floor receives the whole sky: tracing must agree with the
// environment's irradiance map. A roof over it then takes the light away,
// also from the sky's reflection.
func TestPixelGISky(t *testing.T) {
	s := newIndirectStage(t, 64, 48, Config{NoBackgroundPrewarm: true, AntiAliasing: AAOff})
	p := s.p
	p.Environment.RayTracing = true
	p.Environment.Sky = weather.Sky{Zenith: mgl32.Vec3{.3, .5, .9}, Horizon: mgl32.Vec3{.7, .75, .8}, Ground: mgl32.Vec3{.2, .18, .15}}
	cube := s.mesh(shapes.CubeMesh())
	grey := mgl32.Vec4{.5, .5, .5, 1}
	p.Instances = []gfx.Instance{{Mesh: cube, Color: grey, Transform: mgl32.Translate3D(0, -1, 0).Mul4(mgl32.Scale3D(40, .05, 40))}}
	middle := func(px []mgl32.Vec3) float32 { return px[40*s.w+s.w/2][1] }
	plain := middle(s.settle(2))
	if err := s.r.SetPixelGI(true); err != nil {
		t.Fatal(err)
	}
	open := middle(s.settle(32))
	if plain <= 0 || math.Abs(float64(open/plain-1)) > .05 {
		t.Errorf("open floor %v, from the irradiance map %v", open, plain)
	}
	p.Instances = append(p.Instances, gfx.Instance{Mesh: cube, Color: mgl32.Vec4{0, 0, 0, 1},
		Transform: mgl32.Translate3D(0, 1, 0).Mul4(mgl32.Scale3D(40, .05, 40))})
	if roofed := middle(s.settle(32)); roofed > .15*plain {
		t.Errorf("roofed floor %v, open %v", roofed, plain)
	}
}

// Indirect light follows a lamp within a few frames, both ways, and
// survives a moving camera with temporal anti-aliasing.
func TestPixelGIHistory(t *testing.T) {
	s := newIndirectStage(t, 96, 72, Config{NoBackgroundPrewarm: true, AntiAliasing: AATemporal, PixelGI: true})
	indirectRoom(s)
	p := s.p
	level := func(frames int) float32 { return meanColor(s.settle(frames)).Dot(mgl32.Vec3{1, 1, 1}) }
	lit := level(40)
	lamp := p.Lights
	p.Lights = nil
	for step := 1; step <= 6; step++ {
		dark := level(1)
		t.Logf("after switch-off frame %d residual %.6f", step, dark/lit)
		if !(dark < .03*lit) {
			t.Errorf("frame %d after the lamp went out: %v of %v", step, dark, lit)
		}
	}
	p.Lights = lamp
	if back := level(8); back < .85*lit || back > 1.15*lit {
		t.Errorf("eight frames after the lamp came back: %v of %v", back, lit)
	}
	level(24)
	for i := range 12 {
		p.Views[0].View = mgl32.Translate3D(-.02*float32(i+1), 0, 0)
		if moving := level(1); moving < .9*lit || moving > 1.1*lit {
			t.Fatalf("camera step %d: %v of %v", i, moving, lit)
		}
	}
	g := &s.r.views[0].indirect
	kept := func() bool {
		s.settle(1)
		return g.header[5*4] == 1
	}
	if !kept() {
		t.Error("no history after a small camera step")
	}
	p.Views[0].Lens.Cut = true
	if kept() {
		t.Error("history kept across a cut")
	}
}

// Turning the setting off gives back its memory and the exact old picture.
func TestPixelGIToggle(t *testing.T) {
	sideBySide(t)
	s := newStage(t, 32, 24, Config{NoBackgroundPrewarm: true, AntiAliasing: AAOff})
	indirectRoom(s)
	before := s.settle(4)
	held := s.r.dev.Stats().Memory
	for range 2 {
		if err := s.r.SetPixelGI(true); err != nil {
			t.Fatal(err)
		}
		if on := s.settle(3); meanColor(on)[2] < 1.05*meanColor(before)[2] || !s.r.PixelGI() {
			t.Error("no indirect light")
		}
		if err := s.r.SetPixelGI(false); err != nil {
			t.Fatal(err)
		}
		after := s.settle(6)
		if s.r.PixelGIActive(0) {
			t.Error("still active")
		}
		for i := range after {
			if after[i] != before[i] {
				t.Fatalf("pixel %d is %v, was %v", i, after[i], before[i])
			}
		}
	}
	if now := s.r.dev.Stats().Memory; now != held {
		t.Errorf("memory %v, was %v", now, held)
	}
	// Without rays there is nothing to trace.
	s.p.Environment.RayTracing = false
	if err := s.r.SetPixelGI(true); err != nil {
		t.Fatal(err)
	}
	s.settle(2)
	if s.r.PixelGIActive(0) || s.r.views[0].indirect.buf != 0 {
		t.Error("active without ray tracing")
	}
}

// A view too large for the device's limits keeps the usual ambient light.
func TestPixelGILimits(t *testing.T) {
	s := newStage(t, 64, 48, Config{NoBackgroundPrewarm: true, AntiAliasing: AAOff, PixelGI: true})
	indirectRoom(s)
	s.r.limits.MaxStorageBufferBindingSize = pixelGIBytes(64, 48) - 1
	s.settle(2)
	if s.r.PixelGIActive(0) || !s.r.views[0].rtOn {
		t.Error("indirect light must be off and ray tracing on")
	}
}

func TestPixelGILampRegions(t *testing.T) {
	lamp := gfx.Light{Position: mgl32.Vec3{4, 3, 0}, Intensity: 2, Color: mgl32.Vec3{1, 1, 1}, Range: 6}
	g := pixelGITargets{lamps: []gfx.Light{lamp}}
	now := lamp
	now.Position[0] -= 3
	g.lampChanges([]gfx.Light{now}, mgl32.Vec3{3, 0, 0})
	if g.header[40] != 0 {
		t.Fatal("rebase invalidated history")
	}
	now.Intensity = 0
	g.lampChanges([]gfx.Light{now}, mgl32.Vec3{3, 0, 0})
	if binary.LittleEndian.Uint32(g.header[40:]) != 1 || math.Float32frombits(binary.LittleEndian.Uint32(g.header[36*4:])) != 1 {
		t.Fatal("missing or misplaced lamp region")
	}
	g.header[20] = 1
	g.lamps = nil
	lamps := make([]gfx.Light, 8)
	for i := range lamps {
		lamps[i] = lamp
	}
	g.lampChanges(lamps, mgl32.Vec3{})
	if g.header[20] != 0 {
		t.Fatal("region overflow kept stale frame")
	}
}

func TestPixelGILampChanges(t *testing.T) {
	lamp := gfx.Light{Type: gfx.LightSpot, Position: mgl32.Vec3{4, 3, 0}, Intensity: 2, Color: mgl32.Vec3{1, 1, 1}, Inner: .3, Outer: .5}
	panel := lamp
	panel.Type, panel.Direction, panel.Width, panel.Height = gfx.LightRect, mgl32.Vec3{0, -1, 0}, 2, 1
	for _, tc := range []struct {
		name string
		from gfx.Light
		edit func(*gfx.Light)
		want uint32
	}{
		{"automatic range switched off", lamp, func(l *gfx.Light) { l.Intensity = 0 }, 1},
		{"a little dimmer", lamp, func(l *gfx.Light) { l.Intensity *= .95 }, 0},
		{"same range written out", lamp, func(l *gfx.Light) { l.Range = effectiveRange(l) }, 0},
		{"narrower cone", lamp, func(l *gfx.Light) { l.Inner, l.Outer = .05, .1 }, 1},
		{"slightly narrower cone", lamp, func(l *gfx.Light) { l.Outer = .49 }, 0},
		{"new profile", lamp, func(l *gfx.Light) { l.Profile = mgl32.Vec4{1, 0, 0, 0} }, 1},
		{"larger panel", panel, func(l *gfx.Light) { l.Width = 4 }, 2},
		{"two sides", panel, func(l *gfx.Light) { l.TwoSided = true }, 1},
		{"turned panel", panel, func(l *gfx.Light) { l.Up = mgl32.Vec3{1, 0, 0} }, 1},
	} {
		now := tc.from
		tc.edit(&now)
		g := pixelGITargets{lamps: []gfx.Light{tc.from}}
		g.lampChanges([]gfx.Light{now}, mgl32.Vec3{})
		if got := binary.LittleEndian.Uint32(g.header[40:]); got != tc.want {
			t.Errorf("%s: %d regions, want %d", tc.name, got, tc.want)
		}
		if got := math.Float32frombits(binary.LittleEndian.Uint32(g.header[39*4:])); tc.want != 0 && got < effectiveRange(&tc.from) {
			t.Errorf("%s: region of %v m", tc.name, got)
		}
	}
}

func TestPixelGILampSwitch(t *testing.T) {
	s := newIndirectStage(t, 96, 72, Config{NoBackgroundPrewarm: true, AntiAliasing: AAOff, PixelGI: true})
	indirectRoom(s)
	l := &s.p.Lights[0]
	l.Range = 0
	lit := meanColor(s.settle(40))
	l.Intensity = 0
	if dark := meanColor(s.settle(1)); lit.Len() < .1 || dark.Len() > .001*lit.Len() {
		t.Error("lit", lit, "first dark frame", dark)
	}
	l.Intensity, l.Type, l.Direction, l.Inner, l.Outer = 3, gfx.LightSpot, mgl32.Vec3{0, -1, 0}, 1.2, 1.4
	wide := meanColor(s.settle(40))
	l.Inner, l.Outer = .05, .1
	first := meanColor(s.settle(1))
	narrow := meanColor(s.settle(40))
	if first[0]-narrow[0] > .02*(wide[0]-narrow[0]) {
		t.Error("wide", wide, "first narrow frame", first, "settled", narrow)
	}
}

func TestPixelGIMetal(t *testing.T) {
	s := causticStage(t, 96, 96, Config{PixelGI: true})
	s.looksDown(1.5)
	s.put(shapes.QuadMesh(), matte(.8), mgl32.Vec3{}, mgl32.Vec3{3, 1, 3})
	for _, x := range []float32{-1, 1} {
		panel := matte(0)
		if x < 0 {
			panel.Emissive[0] = 5
		} else {
			panel.Emissive[2] = 5
		}
		s.put(shapes.CubeMesh(), panel, mgl32.Vec3{x * 3, 3.2, 0}, mgl32.Vec3{.05, 1.1, 2})
		s.put(shapes.CubeMesh(), matte(0), mgl32.Vec3{x * 1.65, 1.25, 0}, mgl32.Vec3{.04, 1.25, 3})
	}
	steel := matte(.92)
	steel.Metallic, steel.Roughness = 1, .08
	s.put(shapes.QuadMesh(), steel, mgl32.Vec3{}, mgl32.Vec3{1, 1, 1})
	turn := func(angle float32) mgl32.Vec3 {
		s.p.Instances[5].Transform = mgl32.Translate3D(0, 3.2, 0).Mul4(mgl32.HomogRotate3DZ(angle)).Mul4(mgl32.Scale3D(1.5, 1, 1.5))
		s.p.Views[0].Lens.Cut = true
		s.settle(1)
		s.p.Views[0].Lens.Cut = false
		return around(s.settle(64), 48*96+48, 96, 10)
	}
	a, b := turn(math.Pi/4), turn(-math.Pi/4)
	t.Log("opposing reflector orientations", a, b)
	if !(a[2] > .01 && a[2] > 2*a[0] && b[0] > .01 && b[0] > 2*b[2]) {
		t.Fatal("conductor did not redirect bounced light")
	}
}

func TestPixelGITransparent(t *testing.T) {
	s := causticStage(t, 80, 80, Config{PixelGI: true})
	s.looksDown(3)
	s.put(shapes.QuadMesh(), matte(0), mgl32.Vec3{}, mgl32.Vec3{5, 1, 5})
	panel := matte(0)
	panel.Emissive = mgl32.Vec3{5, 0, 0}
	s.put(shapes.CubeMesh(), panel, mgl32.Vec3{-1.1, 1.75, 0}, mgl32.Vec3{.04, .74, 1})
	s.put(shapes.CubeMesh(), matte(0), mgl32.Vec3{0, 1.25, 0}, mgl32.Vec3{.04, 1.25, 3})
	mask, err := s.r.CreateMaterial(&gfx.MaterialDesc{Alpha: gfx.AlphaBlend, Params: gfx.MaterialParams{BaseColor: mgl32.Vec4{1, 1, 1, .7}, Roughness: 1}})
	if err != nil {
		t.Fatal(err)
	}
	s.p.Instances = append(s.p.Instances, gfx.Instance{Mesh: s.mesh(shapes.QuadMesh()), Color: mgl32.Vec4{1, 1, 1, 1}, Material: mask})
	draw := func(x float32) mgl32.Vec3 {
		s.p.Instances[3].Transform = mgl32.Translate3D(x, 1, 0).Mul4(mgl32.Scale3D(.3, 1, .32))
		pix := s.settle(40)
		if !s.r.PixelGIActive(0) || s.r.views[0].indirect.layers != 1 {
			t.Fatal("missing transparent receiver")
		}
		return around(pix, s.floorPixel(1.5*x, 0), 80, 3)
	}
	lit := draw(-.44)
	shade := draw(.44)
	t.Log("translucent sheet by emitter and behind wall", lit, shade)
	if !(lit[0] > .04 && lit[0] > 4*shade[0] && lit[1] < .01) {
		t.Fatal("transparent illumination did not follow receiver")
	}
}

func TestPixelGIAreaLightHistory(t *testing.T) {
	a := gfx.Light{Type: gfx.LightRect, Color: mgl32.Vec3{1, 1, 1}, Intensity: 10, Width: 1, Height: 4, Range: 10}
	for _, tc := range []struct {
		width, height float32
		count         uint32
		radius        float32
	}{
		{8, 4, 2, 23}, {1, 9, 2, 24}, {1, 1, 1, 19}, {4, 1, 1, 19}, {1.01, 4.1, 0, 0},
	} {
		b := a
		b.Width, b.Height = tc.width, tc.height
		g := pixelGITargets{lamps: []gfx.Light{a}}
		g.lampChanges([]gfx.Light{b}, mgl32.Vec3{})
		count := binary.LittleEndian.Uint32(g.header[10*4:])
		if count != tc.count {
			t.Fatalf("%+v: %d regions", tc, count)
		}
		if count > 0 {
			radius := math.Float32frombits(binary.LittleEndian.Uint32(g.header[(36+count*4-1)*4:]))
			if radius != tc.radius {
				t.Fatalf("%+v: radius %v", tc, radius)
			}
		}
	}
}
