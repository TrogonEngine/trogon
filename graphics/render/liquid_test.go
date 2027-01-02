package render

import (
	"encoding/binary"
	"errors"
	"math"
	"os"
	"slices"
	"testing"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
	"github.com/trogonengine/trogon/graphics/render/backend/null"
	"github.com/trogonengine/trogon/graphics/render/scene/shapes"
)

func TestLiquidConfig(t *testing.T) {
	r, d := newRenderer(t, null.Config{}, Config{})
	defer closeAll(t, r, d)
	box := LiquidConfig{Min: mgl32.Vec3{-1, -1, -1}, Max: mgl32.Vec3{1, 1, 1}}
	if _, err := r.NewLiquid(box); !errors.Is(err, gfx.ErrUnsupported) {
		t.Fatal(err)
	}
	for name, change := range map[string]func(*LiquidConfig){
		"empty box":  func(c *LiquidConfig) { c.Max = c.Min },
		"huge box":   func(c *LiquidConfig) { c.Max = mgl32.Vec3{100, 100, 100} },
		"spacing":    func(c *LiquidConfig) { c.Spacing = float32(math.NaN()) },
		"particles":  func(c *LiquidConfig) { c.Particles = 1 << 20 },
		"viscosity":  func(c *LiquidConfig) { c.Viscosity = 2 },
		"bubbles":    func(c *LiquidConfig) { c.Bubbles = 1 << 19 },
		"capillary":  func(c *LiquidConfig) { c.CapillaryLength = -1 },
		"angle":      func(c *LiquidConfig) { c.ContactAngle = 181 },
		"look":       func(c *LiquidConfig) { c.Look.Scatter = -1 },
		"samples":    func(c *LiquidConfig) { c.Look.ReflectionSamples = 3 },
		"field size": func(c *LiquidConfig) { c.Field = &LiquidField{Cell: 1, Size: [3]int{2, 2, 2}} },
	} {
		c := box
		change(&c)
		if _, err := r.NewLiquid(c); err == nil || errors.Is(err, gfx.ErrUnsupported) {
			t.Error(name, err)
		}
	}
}

func TestLiquidReflectionSamples(t *testing.T) {
	for _, samples := range []int{-2, gfx.AdaptiveReflectionSamples, 0, 1, 2, 4, 7, 8, 9} {
		v := gfx.Liquid{ReflectionSamples: samples}
		want := samples
		if want == 0 {
			want = 1
		}
		valid := want == gfx.AdaptiveReflectionSamples || want == 1 || want == 4 || want == 8
		if err := liquidLookOf(&v); (err == nil) != valid || valid && v.ReflectionSamples != want {
			t.Errorf("%d samples became %d, error %v", samples, v.ReflectionSamples, err)
		}
	}
}

func TestLiquidField(t *testing.T) {
	f, err := NewLiquidGround(mgl32.Vec3{0, -1, 0}, mgl32.Vec3{2, 1, 1}, .5, func(x, z float32) float32 { return x })
	if err != nil || f.Size != [3]int{5, 5, 3} || f.validate() != nil {
		t.Fatal(f, err)
	}
	// Half a metre above a slope of 45 degrees.
	if d := f.Distance[2+5*(2+1)+5*0]; mgl32.Abs(d-(.5-1)/math.Sqrt2) > 1e-5 {
		t.Fatal(d)
	}
	if _, err := NewLiquidField(mgl32.Vec3{}, mgl32.Vec3{1, 1, 1}, 0, nil); err == nil {
		t.Fatal("a cell of nothing")
	}
}

// A source pours what its opening and speed say, whatever the ticks are.
func TestLiquidSourceRate(t *testing.T) {
	for _, dt := range []float32{1. / 30, 1. / 60, 1. / 144} {
		l := Liquid{cfg: LiquidConfig{Spacing: .05}}
		n := 0
		step := LiquidStep{Seconds: dt, Sources: []LiquidSource{{Velocity: mgl32.Vec3{0, -2, 0}, Radius: .2}}}
		for range int(2/dt + .5) {
			if err := l.pour(&step, 1<<20); err != nil {
				t.Fatal(err)
			}
			n += len(l.added) / 32
		}
		want := math.Pi * .2 * .2 * 4 / (.05 * .05 * .05)
		if math.Abs(float64(n)-want) > .06*want {
			t.Error(dt, n, want)
		}
	}
}

// liquidStage is a stage whose liquids can be read back.
func liquidStage(t *testing.T, cfg Config) *stage {
	s := volumeStage(t, cfg)
	dev := s.r.dev
	s.r.dev = readableStorage{dev}
	return s
}

func (s *stage) liquid(cfg LiquidConfig) *Liquid {
	s.t.Helper()
	l, err := s.r.NewLiquid(cfg)
	if err != nil {
		s.t.Fatal(err)
	}
	return l
}

func (s *stage) run(l *Liquid, first, then LiquidStep, ticks int) []mgl32.Vec4 {
	s.t.Helper()
	first.Seconds, then.Seconds = 1./60, 1./60
	for i := range ticks {
		step := &then
		if i == 0 {
			step = &first
		}
		if err := l.Step(*step); err != nil {
			s.t.Fatal(err)
		}
	}
	return l.particles(s.t)
}

// particles returns where the live particles are; w is the foam.
func (l *Liquid) particles(t testing.TB) (all []mgl32.Vec4) {
	t.Helper()
	if l.used == 0 {
		return nil
	}
	data := make([]byte, l.used*16)
	if err := l.r.dev.(readableStorage).Device.(gfx.BufferReader).ReadBuffer(l.place, 0, data); err != nil {
		t.Fatal(err)
	}
	return l.particlesIn(t, data)
}

func (l *Liquid) particlesIn(t testing.TB, data []byte) (all []mgl32.Vec4) {
	t.Helper()
	for i := 0; i < len(data); i += 16 {
		var v mgl32.Vec4
		for k := range v {
			v[k] = math.Float32frombits(binary.LittleEndian.Uint32(data[i+k*4:]))
		}
		if !finite(v[:]...) {
			t.Fatal("not a number", v)
		}
		if v[3] >= 0 {
			v[3] -= float32(math.Floor(float64(v[3])))
			all = append(all, v)
		}
	}
	return all
}

// top is the height below which 98 % of the particles are.
func top(all []mgl32.Vec4) float32 {
	h := make([]float32, len(all))
	for i, p := range all {
		h[i] = p[1]
	}
	slices.Sort(h)
	return h[len(h)*98/100]
}

// A block that falls becomes a pool as high as its volume says, level, and
// at rest, with every particle still there.
func TestVulkanLiquidPool(t *testing.T) {
	s := liquidStage(t, Config{})
	l := s.liquid(LiquidConfig{Min: mgl32.Vec3{-1, 0, -.5}, Max: mgl32.Vec3{1, 2, .5}})
	const deep = .5
	start := LiquidStep{Reset: true, Blocks: []LiquidBlock{{Min: mgl32.Vec3{-1, 0, -.5}, Max: mgl32.Vec3{0, 2 * deep, .5}}}}
	early := s.run(l, start, LiquidStep{}, 1)
	if want := 20 * 20 * 20; len(early) != want {
		t.Fatal("poured", len(early), want)
	}
	moving := s.run(l, LiquidStep{}, LiquidStep{}, 40)
	// It sloshes from side to side as long as waves of that length take in
	// water of that depth: 2 pi / sqrt(g k tanh(k h)), 1.98 s.
	var turns []int
	side := float32(-1)
	for i := range 48 {
		var x float32
		for _, p := range s.run(l, LiquidStep{}, LiquidStep{}, 10) {
			x += p[0]
		}
		if x*side < 0 {
			turns, side = append(turns, i*10), x
		}
	}
	if n := len(turns); n < 4 {
		t.Error("does not slosh", turns)
	} else if period := float64(turns[n-1]-turns[0]) / float64(n-1) * 2 / 60; math.Abs(period-1.98) > .2 {
		t.Error("period", period, turns)
	}
	still := s.run(l, LiquidStep{}, LiquidStep{}, 1000)
	if len(still) != len(early) {
		t.Fatal("lost some", len(still))
	}
	var foam, calm, drift float32
	for _, p := range moving {
		foam += p[3]
	}
	var left, right []mgl32.Vec4
	for _, p := range still {
		calm += p[3]
		if min(p[0]+1, 1-p[0], p[1], p[2]+.5, .5-p[2]) < .02 || p[1] > 1 {
			t.Fatal("outside", p)
		}
		if p[0] < -.5 {
			left = append(left, p)
		} else if p[0] > .5 {
			right = append(right, p)
		}
	}
	if h := top(still); !within(h, deep, .07) {
		t.Error("height", h)
	}
	if a, b := top(left), top(right); !within(a, b, .06) {
		t.Error("not level", a, b)
	}
	if foam < 20 || calm > .05*foam {
		t.Error("foam while it falls, and at rest", foam, calm)
	}
	// Particles change places in the buffer, so the test is on their mean.
	next := s.run(l, LiquidStep{}, LiquidStep{}, 1)
	for i := range next {
		drift += next[i][1] - still[i][1]
	}
	if drift = mgl32.Abs(drift) / float32(len(next)); drift > .001 {
		t.Error("still moving", drift)
	}
}

// Liquid stays out of solids, even those that move, and drains take it.
func TestVulkanLiquidSolids(t *testing.T) {
	s := liquidStage(t, Config{})
	ground, err := NewLiquidGround(mgl32.Vec3{-1, -.2, -1}, mgl32.Vec3{1, 1, 1}, .1, func(x, z float32) float32 { return .15 + .15*x })
	if err != nil {
		t.Fatal(err)
	}
	l := s.liquid(LiquidConfig{Min: mgl32.Vec3{-1, -.2, -1}, Max: mgl32.Vec3{1, 1.6, 1}, Particles: 20000, Field: ground})
	turned := mgl32.QuatRotate(.6, mgl32.Vec3{0, 1, 0})
	shapes := []LiquidShape{
		{Type: LiquidSphere, Center: mgl32.Vec3{-.5, .3, -.5}, Radius: .3},
		{Type: LiquidBox, Center: mgl32.Vec3{.4, .4, .4}, Half: mgl32.Vec3{.3, .3, .1}, Rotation: turned},
		{Type: LiquidCapsule, Center: mgl32.Vec3{-.6, .4, .6}, End: mgl32.Vec3{0, .6, .5}, Radius: .15},
	}
	block := []LiquidBlock{{Min: mgl32.Vec3{-1, .7, -1}, Max: mgl32.Vec3{1, 1.3, 1}}}
	all := s.run(l, LiquidStep{Reset: true, Blocks: block, Shapes: shapes}, LiquidStep{Shapes: shapes}, 150)
	if len(all) < 15000 {
		t.Fatal(len(all))
	}
	const skin = .015 // of the .025 it keeps
	for _, q := range all {
		p := q.Vec3()
		if d := p.Sub(shapes[0].Center).Len() - .3; d < skin {
			t.Fatal("in the sphere", p, d)
		}
		in := turned.Inverse().Rotate(p.Sub(shapes[1].Center))
		if mgl32.Abs(in[0]) < .3+skin && mgl32.Abs(in[1]) < .3+skin && mgl32.Abs(in[2]) < .1+skin {
			t.Fatal("in the box", in)
		}
		a := shapes[2].End.Sub(shapes[2].Center)
		k := min(1, max(0, p.Sub(shapes[2].Center).Dot(a)/a.Dot(a)))
		if d := p.Sub(shapes[2].Center.Add(a.Mul(k))).Len() - .15; d < skin {
			t.Fatal("in the capsule", p, d)
		}
		if p[1] < .15+.15*p[0]+skin {
			t.Fatal("under the ground", p)
		}
	}
	drain := []LiquidShape{{Type: LiquidBox, Center: mgl32.Vec3{-1, 0, 0}, Half: mgl32.Vec3{.3, 1, 1}, Drain: true}}
	if left := s.run(l, LiquidStep{Shapes: drain}, LiquidStep{Shapes: drain}, 400); len(left) > len(all)/20 {
		t.Fatal("does not drain", len(left), len(all))
	}
	// A plate that moves pushes the liquid ahead of it.
	l = s.liquid(LiquidConfig{Min: mgl32.Vec3{-1, 0, -.3}, Max: mgl32.Vec3{1, 1, .3}, Particles: 8000})
	s.run(l, LiquidStep{Reset: true, Blocks: []LiquidBlock{{Min: mgl32.Vec3{-1, 0, -.3}, Max: mgl32.Vec3{1, .2, .3}}}}, LiquidStep{}, 60)
	for i := range 60 {
		x := -1 + float32(i)/60
		all = s.run(l, LiquidStep{Shapes: []LiquidShape{{Type: LiquidBox, Center: mgl32.Vec3{x - .2, .5, 0}, Half: mgl32.Vec3{.2, .5, .3}, Velocity: mgl32.Vec3{1, 0, 0}}}}, LiquidStep{}, 1)
	}
	for _, p := range all {
		if p[0] < -.02 {
			t.Fatal("behind the plate", p)
		}
	}
}

// Light through a tank follows Beer's law over its depth, and the surface
// sorts with what is before and behind it, with every kind of antialiasing.
func TestVulkanLiquidDrawn(t *testing.T) {
	for _, aa := range []AntiAliasing{AAOff, AAMSAA4x, AATemporal} {
		s := liquidStage(t, Config{AntiAliasing: aa})
		s.p.Environment.Intensity = .00001
		cube := s.mesh(shapes.CubeMesh())
		white := s.unlit(mgl32.Vec4{1, 1, 1, 1})
		put := func(m gfx.MaterialID, z, half float32) gfx.Instance {
			return gfx.Instance{Mesh: cube, Material: m, Color: mgl32.Vec4{1, 1, 1, 1}, Transform: mgl32.Translate3D(0, 0, z).Mul4(mgl32.Scale3D(half, half, .05))}
		}
		pane, err := s.r.CreateMaterial(&gfx.MaterialDesc{Label: "pane", Features: []string{"UNLIT"}, Alpha: gfx.AlphaBlend, Params: gfx.MaterialParams{BaseColor: mgl32.Vec4{1, 0, 0, .5}, Roughness: 1}})
		if err != nil {
			t.Fatal(err)
		}
		s.p.Instances = []gfx.Instance{put(white, -12, 30)}
		l := s.liquid(LiquidConfig{Min: mgl32.Vec3{-1, -1, -6}, Max: mgl32.Vec3{1, 1, -5}, Particles: 40000,
			Look: gfx.Liquid{Absorption: mgl32.Vec3{2, .5, .01}}})
		look := func() mgl32.Vec3 {
			s.p.Liquids = s.p.Liquids[:0]
			l.Append(s.p)
			return around(s.settle(12), 32*64+32, 64, 2)
		}
		if got := look(); len(s.p.Liquids) != 0 || !within(got[0], 1, .01) {
			t.Fatal("an empty liquid", got)
		}
		s.run(l, LiquidStep{Reset: true, Blocks: []LiquidBlock{{Min: mgl32.Vec3{-1, -1, -6}, Max: mgl32.Vec3{1, 1, -5}}}}, LiquidStep{}, 60)
		got := look()
		for c, a := range []float64{2, .5, .01} {
			if want := float32(.98 * math.Exp(-a)); !within(got[c], want, .06) {
				t.Error(aa, "channel", c, got[c], want)
			}
		}
		if s.r.stats.Liquids.Drawn != 1 || s.r.stats.Liquids.Bytes != l.size {
			t.Error(s.r.stats.Liquids)
		}
		wall := s.p.Instances[0]
		s.p.Instances = []gfx.Instance{wall, put(pane, -4, 1)}
		if front := look(); !within(front[0], .5+.5*got[0], .03) || !within(front[1], .5*got[1], .03) {
			t.Error(aa, "a pane in front", front, got)
		}
		s.p.Instances[1] = put(pane, -8, 1)
		if back := look(); !within(back[0], got[0], .03) || !within(back[1], got[1], .03) {
			t.Error(aa, "a pane behind shows in front", back, got)
		}
		s.p.Instances[1] = put(white, -4, 1)
		if hid := look(); !within(hid[0], 1, .01) {
			t.Error(aa, "seen through a solid", hid)
		}
		if err := l.Close(); err != nil || s.r.liquids.bytes != 0 {
			t.Fatal("leak", err, s.r.liquids.bytes)
		}
		if err := l.Step(LiquidStep{Seconds: .01}); !errors.Is(err, gfx.ErrClosed) {
			t.Fatal(err)
		}
	}
}

func TestVulkanLiquidInMirror(t *testing.T) {
	s := liquidStage(t, Config{AntiAliasing: AAOff})
	s.p.Environment.Intensity = .00001
	white := s.unlit(mgl32.Vec4{1, 1, 1, 1})
	s.p.Instances = []gfx.Instance{{Mesh: s.mesh(shapes.CubeMesh()), Material: white, Color: mgl32.Vec4{1, 1, 1, 1}, Transform: mgl32.Translate3D(0, 0, 9).Mul4(mgl32.Scale3D(30, 30, .1))}}
	s.p.Portals = []gfx.Portal{{Transform: mgl32.Translate3D(0, 0, -3), Size: mgl32.Vec2{4, 4}}}
	clear := s.settle(3)[32*64+32]
	l := s.liquid(LiquidConfig{Min: mgl32.Vec3{-1, -1, 2}, Max: mgl32.Vec3{1, 1, 3}, Particles: 40000, Look: gfx.Liquid{Absorption: mgl32.Vec3{3, .01, .01}}})
	s.run(l, LiquidStep{Reset: true, Blocks: []LiquidBlock{{Min: mgl32.Vec3{-1, -1, 2}, Max: mgl32.Vec3{1, 1, 3}}}}, LiquidStep{}, 30)
	l.Append(s.p)
	if got := s.settle(3)[32*64+32]; clear[0] < .8 || got[0] > .3 || got[1] < .7 {
		t.Fatal(clear, got)
	}
}

func TestVulkanLiquidBudget(t *testing.T) {
	s := liquidStage(t, Config{VolumeMemory: 24 << 20})
	cfg := LiquidConfig{Min: mgl32.Vec3{-1, -1, -6}, Max: mgl32.Vec3{1, 1, -5}}
	var made []*Liquid
	for {
		l, err := s.r.NewLiquid(cfg)
		if err != nil {
			break
		}
		s.run(l, LiquidStep{Reset: true, Blocks: []LiquidBlock{{Min: mgl32.Vec3{0, 0, -6}, Max: mgl32.Vec3{.2, .2, -5}}}}, LiquidStep{}, 1)
		l.Append(s.p)
		made = append(made, l)
	}
	if len(made) != 6 || s.r.liquids.bytes > 24<<20 {
		t.Fatal(len(made), s.r.liquids.bytes)
	}
	s.settle(1)
	if q := s.r.stats.Liquids; q.Drawn != gfx.MaxLiquids || q.Overflow != 2 {
		t.Fatal(q)
	}
	// More than it holds: the rest is lost, and nothing else happens.
	if all := s.run(made[0], LiquidStep{Blocks: []LiquidBlock{{Min: cfg.Min, Max: cfg.Max}, {Min: cfg.Min, Max: cfg.Max}}}, LiquidStep{}, 3); len(all) != 32768 {
		t.Fatal(len(all))
	}
}

func TestVulkanUnderwaterCamera(t *testing.T) {
	s := liquidStage(t, Config{AntiAliasing: AAOff})
	s.p.Environment.Intensity = .00001
	s.p.Instances = []gfx.Instance{{Mesh: s.mesh(shapes.CubeMesh()), Material: s.unlit(mgl32.Vec4{1, 1, 1, 1}), Color: mgl32.Vec4{1, 1, 1, 1}, Transform: mgl32.Translate3D(0, 0, -4).Mul4(mgl32.Scale3D(10, 10, .05))}}
	cfg := LiquidConfig{Min: mgl32.Vec3{-1, -1, -2}, Max: mgl32.Vec3{1, 1, 0}, Particles: 80000, Spacing: .05, Look: gfx.Liquid{Absorption: mgl32.Vec3{2, .6, .02}}}
	l := s.liquid(cfg)
	defer l.Close()
	s.run(l, LiquidStep{Reset: true, Blocks: []LiquidBlock{{Min: cfg.Min, Max: mgl32.Vec3{1, .35, 0}}}}, LiquidStep{}, 25)
	l.Append(s.p)
	see := func(y, z float32) mgl32.Vec3 {
		s.look(mgl32.Vec3{0, y, z}, mgl32.Vec3{0, y, z - 1})
		return around(s.settle(3), 32*64+32, 64, 4)
	}
	above, inside, exit := see(.75, -.6), see(-.25, -.6), see(-.25, -1.6)
	t.Logf("above %v immersed %v near exit %v", above, inside, exit)
	if above[0] < .95 || inside[0] > .22 || inside[2] < .65 || exit[0] < inside[0]+.18 || exit[2] < .65 {
		t.Fatal("immersion failed to track optical distance")
	}
}

func TestVulkanLiquidShadow(t *testing.T) {
	s := liquidStage(t, Config{AntiAliasing: AAOff})
	s.looksDown(5)
	s.p.Environment.Intensity = .00001
	s.put(shapes.CubeMesh(), matte(.9), mgl32.Vec3{0, -.05, 0}, mgl32.Vec3{10, .05, 10})
	s.p.Sun = gfx.DirectionalLight{Direction: mgl32.Vec3{1, -1, 0}, Color: mgl32.Vec3{3, 3, 3}, Shadows: true}
	cfg := LiquidConfig{Min: mgl32.Vec3{-1, 1, -1}, Max: mgl32.Vec3{1, 2, 1}, Particles: 20000, Spacing: .04, Look: gfx.Liquid{Absorption: mgl32.Vec3{3, .25, .01}}}
	l := s.liquid(cfg)
	defer l.Close()
	read := func(x, height float32) mgl32.Vec3 {
		s.run(l, LiquidStep{Reset: true, Blocks: []LiquidBlock{{Min: mgl32.Vec3{x - .4, 1, -.5}, Max: mgl32.Vec3{x + .4, 1 + height, .5}}}}, LiquidStep{}, 1)
		s.p.Liquids = nil
		l.Append(s.p)
		return around(s.settle(2), s.floorPixel(1.22, 0), s.w, 1)
	}
	thin, deep, moved := read(0, .14), read(0, .45), read(-.57, .45)
	t.Logf("thin %v deep %v moved %v", thin, deep, moved)
	if !(deep[0]+.05 < thin[0] && thin[0]+.05 < moved[0] && deep[2] > deep[0]*2) {
		t.Fatal("liquid shadow did not track depth and motion")
	}
}

func TestVulkanLiquidReflection(t *testing.T) {
	s := liquidStage(t, Config{AntiAliasing: AAOff})
	s.look(mgl32.Vec3{0, 1.35, 1.3}, mgl32.Vec3{0, 0, -2})
	s.p.Environment.Intensity = .00001
	cfg := LiquidConfig{Min: mgl32.Vec3{-1.5, -.24, -3.8}, Max: mgl32.Vec3{1.5, .6, -.2}, Particles: 50000, Spacing: .05}
	l := s.liquid(cfg)
	defer l.Close()
	s.run(l, LiquidStep{Reset: true, Blocks: []LiquidBlock{{Min: cfg.Min, Max: mgl32.Vec3{1.5, 0, -.2}}}}, LiquidStep{}, 3)
	l.Append(s.p)
	s.p.Instances = []gfx.Instance{{Mesh: s.mesh(shapes.CubeMesh()), Color: mgl32.Vec4{1, 1, 1, 1}, Material: s.unlit(mgl32.Vec4{8, 0, 0, 1})}}
	measure := func(x float32) (int, int) {
		s.p.Instances[0].Transform = mgl32.Translate3D(x, .75, -3.5).Mul4(mgl32.Scale3D(.65, .52, .05))
		img := s.settle(2)
		var hits [2]int
		for y := 30; y < 47; y++ {
			for x := 12; x < 52; x++ {
				p := img[y*64+x]
				if p[0] > p[2]+.06 {
					hits[x/32]++
				}
			}
		}
		return hits[0], hits[1]
	}
	a, b := measure(-.82)
	c, d := measure(.82)
	t.Logf("reflection left/right %d/%d then %d/%d", a, b, c, d)
	if a <= b+6 || d <= c+6 {
		t.Fatal("reflection did not follow object")
	}
}

func liquidFireStage(t *testing.T) *stage {
	s, _ := liquidFireHistoryStage(t, 0)
	return s
}

func liquidFireHistoryStage(t *testing.T, history float32) (*stage, *Liquid) {
	t.Helper()
	if os.Getenv("GOD3_GFX_BACKEND") != "vulkan" {
		t.Skip("requires Vulkan")
	}
	s := newStage(t, 64, 64, Config{AntiAliasing: AAOff, NoBackgroundPrewarm: true, LiquidReflectionHistory: history})
	s.look(mgl32.Vec3{0, 1.35, 1.3}, mgl32.Vec3{0, 0, -2})
	s.p.Environment.Intensity = .00001
	cfg := LiquidConfig{Min: mgl32.Vec3{-1.5, -.24, -3.8}, Max: mgl32.Vec3{1.5, .6, -.2}, Particles: 50000, Spacing: .05,
		Look: gfx.Liquid{Absorption: mgl32.Vec3{.05, .05, .05}}}
	l := s.liquid(cfg)
	t.Cleanup(func() { _ = l.Close() })
	if err := l.Step(LiquidStep{Seconds: 1. / 60, Reset: true, Blocks: []LiquidBlock{{Min: cfg.Min, Max: mgl32.Vec3{1.5, 0, -.2}}}}); err != nil {
		t.Fatal(err)
	}
	l.Append(s.p)
	return s, l
}

// One volume has two separated columns of fire and a dark centre. The
// centroid lamp alone would put a single highlight inside the gap.
func TestVulkanLiquidFireReflection(t *testing.T) {
	s := liquidFireStage(t)
	grid, err := gfx.NewVolumeData("split fire", [3]uint32{4, 1, 1}, mgl32.Vec3{-1.2, -.5, -.18}, mgl32.Vec3{1.2, .5, .18},
		func(b [3]uint32, pts *[gfx.VolumeBrickPoints]gfx.VolumePoint) bool {
			for k := range pts {
				x := int(b[0])*8 + k%9
				if x >= 3 && x <= 9 || x >= 23 && x <= 29 {
					pts[k].Emission = 1
				}
			}
			return true
		})
	if err != nil {
		t.Fatal(err)
	}
	// Project the column centres through the flat mirror. Count equal
	// four-pixel strips around each centre and the gap between them.
	measure := func() (hits [3]int) {
		img := s.settle(2)
		v := s.p.Views[0]
		for i, x := range []float32{-.75, 0, .75} {
			clip := v.Proj.Mul4(v.View).Mul4x1(mgl32.Vec4{x, -1.25, -3.5, 1})
			mid := int(math.Round(float64(32 * (1 + clip[0]/clip[3]))))
			for y := 31; y < 51; y++ {
				for col := mid - 2; col < mid+2; col++ {
					p := img[y*64+col]
					if p[0] > p[2]+.1 {
						hits[i]++
					}
				}
			}
		}
		return
	}
	fire := gfx.Volume{Volume: s.volume(grid), Transform: mgl32.Translate3D(0, 1.25, -3.5), Emission: mgl32.Vec3{18, 0, 0}}
	wall := gfx.Instance{Mesh: s.mesh(shapes.CubeMesh()), Material: s.unlit(mgl32.Vec4{0, 0, 0, 1}), Color: mgl32.Vec4{1, 1, 1, 1},
		Transform: mgl32.Translate3D(-.72, .9, -2.95).Mul4(mgl32.Scale3D(.55, 1, .04))}
	screen := board(s.mesh(boardMesh()), s.mirrorPattern(true), 0)
	screen.Transform = mgl32.Translate3D(0, .9, -2.95).Mul4(mgl32.Scale3D(1.4, 1, 1))
	for _, samples := range []int{1, 4, 8, gfx.AdaptiveReflectionSamples} {
		s.p.Liquids[0].ReflectionSamples = samples
		before := measure()
		s.p.Volumes = []gfx.Volume{fire}
		open := measure()
		s.p.Instances = []gfx.Instance{wall}
		blocked := measure()
		s.p.Instances = []gfx.Instance{screen}
		cutout := measure()
		s.p.Instances[0].Transform[0] *= -1
		moved := measure()
		t.Log("masked fire and flipped mask", cutout, moved)
		if cutout[0] > open[0]/5 || moved[2] > open[2]/5 || cutout[2] < open[2]*4/5 || moved[0] < open[0]*4/5 {
			t.Error("flame occlusion does not follow cutout")
		}
		s.p.Instances = nil
		s.p.Volumes = nil
		after := measure()
		t.Log(samples, "rays, left / gap / right before, lit, blocked, extinguished", before, open, blocked, after)
		if before != [3]int{} || after != before || min(open[0], open[2], blocked[2]) < 8 ||
			open[1] > min(open[0], open[2])/2 || blocked[0] > open[0]/5 {
			t.Fatal("missing, misplaced or occluded fire in the liquid reflection")
		}
	}
}

// Slide a thin luminous ribbon through one projected pixel on still water.
// Integrating the pixel should reduce flicker without losing the reflection.
func TestVulkanLiquidFireSubpixel(t *testing.T) {
	s := liquidFireStage(t)
	grid, err := gfx.NewVolumeData("ribbon", [3]uint32{1, 1, 1}, mgl32.Vec3{-.017, -.4, -.025}, mgl32.Vec3{.017, .4, .025},
		func(_ [3]uint32, pts *[gfx.VolumeBrickPoints]gfx.VolumePoint) bool {
			for i := range pts {
				pts[i].Emission = 1
			}
			return true
		})
	if err != nil {
		t.Fatal(err)
	}
	v := s.p.Views[0]
	clip := v.Proj.Mul4(v.View).Mul4x1(mgl32.Vec4{0, -1.25, -3.5, 1})
	width := clip.W() / (32 * v.Proj[0])
	s.p.Volumes = []gfx.Volume{{Volume: s.volume(grid), Transform: mgl32.Translate3D(0, 1.25, -3.5), Emission: mgl32.Vec3{80, 0, 0}}}
	s.settle(2)
	measure := func(samples int) (mean, rms float64) {
		s.p.Liquids[0].ReflectionSamples = samples
		const frames = 16
		for i := range frames {
			s.p.Volumes[0].Transform[12] = width * (float32(i) + .5) / frames
			img := s.settle(1)
			var energy float64
			for y := 31; y < 51; y++ {
				for x := 28; x < 37; x++ {
					p := img[y*64+x]
					energy += float64(max(0, p[0]-p[2]))
				}
			}
			mean += energy / frames
			rms += energy * energy / frames
		}
		return mean, math.Sqrt(max(0, rms-mean*mean))
	}
	base, noise := measure(1)
	var eight float64
	for _, samples := range []int{4, 8} {
		mean, rms := measure(samples)
		t.Logf("%d rays: mean %.4f -> %.4f, RMS %.4f -> %.4f", samples, base, mean, noise, rms)
		if !(base > 0 && math.Abs(mean/base-1) < .2 && rms < .6*noise) {
			t.Fatalf("%d rays lost light or failed to suppress subpixel flicker", samples)
		}
		eight = mean
	}
	mean, rms := measure(gfx.AdaptiveReflectionSamples)
	t.Logf("adaptive mean %.4f (eight %.4f), RMS %.4f", mean, eight, rms)
	if !(math.Abs(mean/eight-1) < .1 && rms < .16) {
		t.Fatal("adaptive reflection missed the thin source")
	}
}

// Put single-cell peaks at brick boundaries and in their interiors,
// separated by empty space. Move them in depth to vary the march phase.
func TestVulkanLiquidFireAdaptiveDepth(t *testing.T) {
	s := liquidFireStage(t)
	grid, err := gfx.NewVolumeData("flame tips", [3]uint32{4, 2, 16}, mgl32.Vec3{-1, -.45, -.5}, mgl32.Vec3{1, .45, .5},
		func(b [3]uint32, pts *[gfx.VolumeBrickPoints]gfx.VolumePoint) bool {
			for i := range pts {
				x, y, z := int(b[0])*8+i%9, int(b[1])*8+i/9%9, int(b[2])*8+i/81
				if (z == 32 || z == 69 || z == 119) && y <= 16-(x%8) {
					pts[i].Emission = 1
				}
			}
			return true
		})
	if err != nil {
		t.Fatal(err)
	}
	s.p.Volumes = []gfx.Volume{{Volume: s.volume(grid), Transform: mgl32.Translate3D(0, 1.25, -3.5), Emission: mgl32.Vec3{120, 0, 0}}}
	s.settle(2)
	var dense, adaptive, diff, power float64
	var tips, missing int
	for frame := range 8 {
		s.p.Volumes[0].Transform[14] = -3.5 + float32(frame)/512
		s.p.Liquids[0].ReflectionSamples = 8
		ref := s.settle(1)
		s.p.Liquids[0].ReflectionSamples = gfx.AdaptiveReflectionSamples
		got := s.settle(1)
		for i := 31 * 64; i < 51*64; i++ {
			a := float64(max(0, ref[i][0]-ref[i][2]))
			b := float64(max(0, got[i][0]-got[i][2]))
			if a > .04 {
				tips++
				if b < .25*a {
					missing++
				}
			}
			dense += a
			adaptive += b
			diff += (a - b) * (a - b)
			power += a * a
		}
	}
	t.Logf("adaptive/dense energy %.4f, relative RMS %.4f, missing tips %d/%d", adaptive/dense, math.Sqrt(diff/power), missing, tips)
	if !(tips >= 64 && missing == 0 && math.Abs(adaptive/dense-1) < .05 && diff < .04*power) {
		t.Fatal("adaptive march lost a flame peak or biased its energy")
	}
}

// Use a motionless particle lattice to isolate reconstruction from solver drift.
func TestVulkanLiquidSheet(t *testing.T) {
	s := liquidStage(t, Config{AntiAliasing: AAOff})
	s.p.Environment.Intensity = .00001
	s.p.Instances = []gfx.Instance{{Mesh: s.mesh(shapes.CubeMesh()), Material: s.unlit(mgl32.Vec4{1, 1, 1, 1}), Color: mgl32.Vec4{1, 1, 1, 1}, Transform: mgl32.Translate3D(0, 0, -4).Mul4(mgl32.Scale3D(10, 10, .05))}}
	for _, spacing := range []float32{.04, .065} {
		cfg := LiquidConfig{Min: mgl32.Vec3{-1, -1, -1}, Max: mgl32.Vec3{1, 1, 0}, Particles: 2048, Spacing: spacing, Look: gfx.Liquid{Absorption: mgl32.Vec3{16, 2, .1}}}
		l := s.liquid(cfg)
		var raw []byte
		var scratch [16]byte
		for y := -10; y <= 10; y++ {
			for x := -10; x <= 10; x++ {
				putFloats(scratch[:], []float32{float32(x) * spacing, float32(y) * spacing, -.45, 15})
				raw = append(raw, scratch[:]...)
			}
		}
		id, err := s.r.dev.CreateBuffer(&gfx.BufferDesc{Size: uint64(len(raw)), Usage: gfx.BufferCopyDst | gfx.BufferVertex})
		if err != nil {
			t.Fatal(err)
		}
		if err = s.r.dev.WriteBuffer(id, 0, raw); err != nil {
			t.Fatal(err)
		}
		l.place, l.used = id, uint32(len(raw)/16)
		s.p.Liquids = nil
		l.Append(s.p)
		img := s.settle(2)
		var sum, square float64
		for y := 14; y < 50; y++ {
			for x := 14; x < 50; x++ {
				r := float64(img[y*64+x][0])
				sum += r
				square += r * r
			}
		}
		mean := sum / (36 * 36)
		std := math.Sqrt(max(0, square/(36*36)-mean*mean))
		t.Logf("spacing %.3f red mean %.3f deviation %.4f", spacing, mean, std)
		if mean > .94 || std > .025 {
			t.Error("sheet has holes or particle contours")
		}
		s.r.Defer(id.Resource())
		l.Close()
	}
}
func TestVulkanLiquidOffscreen(t *testing.T) {
	if os.Getenv("GOD3_GFX_BACKEND") != "vulkan" {
		t.Skip("requires Vulkan")
	}
	s := newStage(t, 64, 64, Config{AntiAliasing: AAOff, NoBackgroundPrewarm: true})
	s.look(mgl32.Vec3{0, 1.35, 1.3}, mgl32.Vec3{0, 0, -2})
	s.p.Environment.Intensity = .00001
	cfg := LiquidConfig{Min: mgl32.Vec3{-1.5, -.24, -3.8}, Max: mgl32.Vec3{1.5, .6, -.2}, Particles: 50000, Spacing: .05}
	l := s.liquid(cfg)
	defer l.Close()
	if err := l.Step(LiquidStep{Seconds: 1. / 60, Reset: true, Blocks: []LiquidBlock{{Min: cfg.Min, Max: mgl32.Vec3{1.5, 0, -.2}}}}); err != nil {
		t.Fatal(err)
	}
	s.p.Instances = []gfx.Instance{{Mesh: s.mesh(shapes.CubeMesh()), Color: mgl32.Vec4{1, 1, 1, 1}, Material: s.unlit(mgl32.Vec4{16, 0, 0, 1})}}
	measure := func(x float32) [2]int {
		s.p.Instances[0].Transform = mgl32.Translate3D(x, 2.65, -3.5).Mul4(mgl32.Scale3D(.72, .55, .05))
		img := s.settle(3)
		var hits [2]int
		for i, p := range img {
			if p[0] > p[2]+.06 {
				hits[i%64/32]++
			}
		}
		return hits
	}
	hidden := measure(-.9)
	l.Append(s.p)
	a, b := measure(-.9), measure(.9)
	t.Log("opaque, reflected left, right", hidden, a, b, s.r.WorldTraceStats())
	if hidden != [2]int{} || a[0] < a[1]+3 || b[1] < b[0]+3 {
		t.Fatal("missing offscreen object")
	}
	// Animate the same reflector with a joint, leaving the instance
	// transform untouched. A masked material must remain in the table.
	skinned := shapes.CubeMesh()
	skinned.Skin = make([]gfx.Influence, len(skinned.Vertices)/skinned.Format.Floats())
	for i := range skinned.Skin {
		skinned.Skin[i].Weights[0] = 1
	}
	pal, joints := s.p.AddPalette(1)
	masked, err := s.r.CreateMaterial(&gfx.MaterialDesc{Alpha: gfx.AlphaMask, Params: gfx.MaterialParams{BaseColor: mgl32.Vec4{1, 1, 1, 1}, Roughness: 1, Emissive: mgl32.Vec3{16, 0, 0}, AlphaCutoff: .5}})
	if err != nil {
		t.Fatal(err)
	}
	in := &s.p.Instances[0]
	in.Mesh, in.Material, in.Palette = s.mesh(skinned), masked, pal
	joints[0] = mgl32.Translate3D(-1.25, 0, 0)
	left := measure(0)
	joints[0] = mgl32.Translate3D(1.25, 0, 0)
	right := measure(0)
	stats := s.r.WorldTraceStats()
	t.Log("skinned mask", left, right, stats)
	if stats.Animated != 1 || stats.Masked != 1 || stats.Omitted != 0 || left[0] < left[1]+3 || right[1] < right[0]+3 {
		t.Fatal("masked reflection did not follow pose")
	}
	in.Color[3] = .1
	if covered := measure(0); covered != [2]int{} || s.r.WorldTraceStats().Faces != 0 {
		t.Fatal("rejected cutout still reflected", covered, s.r.WorldTraceStats())
	}
}
