package gi

import (
	"math"
	"testing"
)

// mesh builds a test scene's geometry.
type mesh struct{ s Scene }

// grid adds an n×n grid of quads from origin spanning edges u and v, with
// its front face towards u×v, unless skip says to leave the cell out.
func (m *mesh) grid(origin, u, v vec3, n int, albedo, emissive vec3, skip func(i, j int) bool) {
	base := uint32(len(m.s.Positions))
	for j := 0; j <= n; j++ {
		for i := 0; i <= n; i++ {
			p := madd(madd(origin, u, float32(i)/float32(n)), v, float32(j)/float32(n))
			m.s.Positions = append(m.s.Positions, p)
		}
	}
	at := func(i, j int) uint32 { return base + uint32(j*(n+1)+i) }
	for j := range n {
		for i := range n {
			if skip != nil && skip(i, j) {
				continue
			}
			a, b, c, d := at(i, j), at(i+1, j), at(i+1, j+1), at(i, j+1)
			m.s.Triangles = append(m.s.Triangles, [3]uint32{a, b, c}, [3]uint32{a, c, d})
			m.s.Albedo = append(m.s.Albedo, albedo, albedo)
			m.s.Emissive = append(m.s.Emissive, emissive, emissive)
		}
	}
}

// box adds the six faces of box lo..hi, each an n×n grid, facing in or
// out. skip, if set, leaves cells of the face at +x out (a window).
func (m *mesh) box(lo, hi vec3, n int, inward bool, albedo vec3, skip func(i, j int) bool) {
	for a := range 3 {
		b, c := (a+1)%3, (a+2)%3
		var u, v vec3
		u[b] = hi[b] - lo[b]
		v[c] = hi[c] - lo[c]
		for side := range 2 {
			origin := lo
			want := vec3{}
			want[a] = 1 // the outward normal at hi
			if side == 0 {
				want[a] = -1
			} else {
				origin[a] = hi[a]
			}
			if inward {
				want = scale(want, -1)
			}
			fu, fv := u, v
			if dot(cross(fu, fv), want) < 0 {
				fu, fv = fv, fu
			}
			var sk func(i, j int) bool
			if a == 0 && side == 1 {
				sk = skip
			}
			m.grid(origin, fu, fv, n, albedo, vec3{}, sk)
		}
	}
}

func near(t *testing.T, what string, got, want vec3, tol float32) {
	t.Helper()
	for i := range 3 {
		if d := abs32(got[i] - want[i]); d > tol*max(abs32(want[i]), 1e-3) {
			t.Fatalf("%s = %v, want %v (±%.0f%%)", what, got, want, tol*100)
		}
	}
}

var normals = []vec3{{0, 1, 0}, {0, -1, 0}, {1, 0, 0}, {-1, 0, 0}, {0, 0, 1}, {0, 0, -1}, {0.6, 0.48, -0.64}}

// TestWhiteFurnace: under a uniform sky of radiance L and no geometry,
// every normal's E/π is L·SkyIntensity. That is what the renderer's IBL
// gives for a uniform environment: its irradiance cube holds the
// cosine-weighted mean radiance (env.wgsl fs_irradiance), L, which it
// multiplies by the albedo and the environment intensity.
func TestWhiteFurnace(t *testing.T) {
	l := vec3{0.5, 0.7, 1.2}
	s := &Scene{Sky: Sky{Zenith: l, Horizon: l, Ground: l}, SkyIntensity: 2}
	v, err := Bake(s, vec3{-1, -1, -1}, vec3{1, 1, 1}, [3]int{2, 2, 2}, Options{Seed: 7})
	if err != nil {
		t.Fatal(err)
	}
	want := scale(l, 2)
	for _, n := range normals {
		near(t, "E/π", v.Eval(vec3{0.3, -0.2, 0.1}, n), want, 0.03)
	}
	for i, ok := range v.Valid {
		if ok != 1 {
			t.Fatalf("probe %d valid %v in empty space", i, ok)
		}
	}
}

// TestGroundUnderSun: a probe above a lit plane, with no sky, sees only
// the plane, whose radiance is albedo·sun·cosθ everywhere.
func TestGroundUnderSun(t *testing.T) {
	var m mesh
	const size = 1000
	albedo := vec3{0.5, 0.6, 0.7}
	m.grid(vec3{-size, 0, -size}, vec3{0, 0, 2 * size}, vec3{2 * size, 0, 0}, 1, albedo, vec3{}, nil)
	m.s.Emissive = nil
	dir := normalize(vec3{1, -2, 0.5})
	sun := vec3{3, 2.5, 2}
	m.s.Sun = Sun{Direction: dir, Color: sun}
	p := vec3{0, 1, 0}
	v, err := Bake(&m.s, p, p, [3]int{1, 1, 1}, Options{Seed: 1})
	if err != nil {
		t.Fatal(err)
	}
	want := scale(mul(albedo, sun), -dir[1])
	near(t, "E/π facing down", v.Eval(p, vec3{0, -1, 0}), want, 0.03)
	if up := v.Eval(p, vec3{0, 1, 0}); maxComp(up) > 0.02*maxComp(want) {
		t.Fatalf("E/π facing up = %v, want about 0", up)
	}
	// Sideways, half the field of view is the plane.
	near(t, "E/π sideways", v.Eval(p, vec3{1, 0, 0}), scale(want, 0.5), 0.05)
}

// TestClosedBox: a sealed room lit only by the sky outside is dark, and
// probes inside a solid (facing out) are invalid.
func TestClosedBox(t *testing.T) {
	l := vec3{2, 2, 2}
	for _, inward := range []bool{true, false} {
		var m mesh
		m.box(vec3{-2, 0, -2}, vec3{2, 3, 2}, 2, inward, vec3{0.8, 0.8, 0.8}, nil)
		m.s.Sky = Sky{Zenith: l, Horizon: l, Ground: l}
		m.s.Sun = Sun{Direction: vec3{0, -1, 0}, Color: vec3{5, 5, 5}}
		v, err := Bake(&m.s, vec3{-1.5, 0.5, -1.5}, vec3{1.5, 2.5, 1.5}, [3]int{3, 3, 3}, Options{Samples: 128, Seed: 3})
		if err != nil {
			t.Fatal(err)
		}
		for i := range v.SH {
			want := float32(1)
			if !inward {
				want = 0
			}
			if v.Valid[i] != want {
				t.Fatalf("inward %v: probe %d valid %v, want %v", inward, i, v.Valid[i], want)
			}
		}
		for _, n := range normals {
			if e := v.Eval(vec3{0.2, 1.3, -0.4}, n); maxComp(e) > 1e-3 {
				t.Fatalf("inward %v: E/π at normal %v = %v, want 0", inward, n, e)
			}
		}
	}
}

// TestEmissiveCeiling: a glowing quad above a probe lights normals that
// face it and not those that face away.
func TestEmissiveCeiling(t *testing.T) {
	var m mesh
	glow := vec3{4, 3, 2}
	// Facing down: u×v must be -y.
	m.grid(vec3{-1, 2, -1}, vec3{2, 0, 0}, vec3{0, 0, 2}, 1, vec3{}, glow, nil)
	p := vec3{0, 1, 0}
	v, err := Bake(&m.s, p, p, [3]int{1, 1, 1}, Options{Samples: 1024, Seed: 5})
	if err != nil {
		t.Fatal(err)
	}
	// The square, 2×2 and 1 m up, subtends Ω = 4·asin(1/2) and has form
	// factor F = 4·(1/2π)·√2·atan(1/√2) to the probe facing up. Its L1
	// projection gives E/π(up) = L·(Ω/4π + F/2): L·0.4437, against the
	// exact L·F = L·0.5541 (L1 smooths a compact source).
	omega := 4 * math.Asin(0.5)
	f := 4 / (2 * math.Pi) * math.Sqrt2 * math.Atan(1/math.Sqrt2)
	want := scale(glow, float32(omega/(4*math.Pi)+f/2))
	up := v.Eval(p, vec3{0, 1, 0})
	near(t, "E/π facing up", up, want, 0.03)
	if down := v.Eval(p, vec3{0, -1, 0}); maxComp(down) > 0.02*maxComp(up) {
		t.Fatalf("E/π facing down = %v, want about 0 (up %v)", down, up)
	}
}

// room returns a lit room: a box of n×n grids per face with a window in
// the +x wall, sky, sun, a point light and an emissive panel.
func room(n int) *Scene {
	var m mesh
	m.box(vec3{-4, 0, -4}, vec3{4, 3, 4}, n, true, vec3{0.7, 0.65, 0.6}, func(i, j int) bool {
		return i > n/3 && i < 2*n/3 && j > n/3 && j < 2*n/3
	})
	m.grid(vec3{-1, 2.9, -1}, vec3{2, 0, 0}, vec3{0, 0, 2}, 1, vec3{0.5, 0.5, 0.5}, vec3{2, 2, 1.5}, nil)
	m.s.Sky = Sky{Zenith: vec3{0.25, 0.45, 1}, Horizon: vec3{0.9, 0.95, 1}, Ground: vec3{0.25, 0.22, 0.2}}
	m.s.Sun = Sun{Direction: vec3{-1, -0.6, 0.2}, Color: vec3{4, 3.6, 3}}
	m.s.Lights = []PointLight{{Position: vec3{-2, 2, 2}, Color: vec3{3, 2, 1}, Range: 6}, {Position: vec3{2, 1, -3}, Color: vec3{1, 1, 2}}}
	return &m.s
}

// TestDeterministic: the worker count does not change a bit.
func TestDeterministic(t *testing.T) {
	s := room(4)
	lo, hi, res := vec3{-3.5, 0.5, -3.5}, vec3{3.5, 2.5, 3.5}, [3]int{3, 2, 3}
	a, err := Bake(s, lo, hi, res, Options{Samples: 64, Bounces: 4, Seed: 11, Workers: 1})
	if err != nil {
		t.Fatal(err)
	}
	b, err := Bake(s, lo, hi, res, Options{Samples: 64, Bounces: 4, Seed: 11, Workers: 8})
	if err != nil {
		t.Fatal(err)
	}
	lit := false
	for i := range a.SH {
		if a.Valid[i] != b.Valid[i] {
			t.Fatalf("probe %d validity %v with 1 worker, %v with 8", i, a.Valid[i], b.Valid[i])
		}
		for k := range 4 {
			for ch := range 3 {
				x, y := a.SH[i][k][ch], b.SH[i][k][ch]
				if math.Float32bits(x) != math.Float32bits(y) {
					t.Fatalf("probe %d coefficient %d.%d: %v with 1 worker, %v with 8", i, k, ch, x, y)
				}
				lit = lit || x != 0
			}
		}
	}
	if !lit {
		t.Fatal("the room baked black")
	}
	c, err := Bake(s, lo, hi, res, Options{Samples: 64, Bounces: 4, Seed: 12})
	if err != nil {
		t.Fatal(err)
	}
	if c.SH[0] == a.SH[0] {
		t.Fatal("another seed gave the same probe")
	}
}

func TestVolumeEval(t *testing.T) {
	v := &Volume{Min: vec3{0, 0, 0}, Max: vec3{2, 4, 6}, Res: [3]int{2, 3, 1}}
	v.SH = make([][4][3]float32, 6)
	v.Valid = make([]float32, 6)
	for i := range v.SH {
		// A uniform E/π of i.
		v.SH[i][0] = vec3{float32(i) / shY0, 0, 0}
	}
	if p := v.Probe(1, 2, 0); p != (vec3{2, 4, 3}) {
		t.Fatalf("Probe(1, 2, 0) = %v", p)
	}
	// Halfway between probes (0,0), (1,0), (0,1), (1,1): 0, 1, 2, 3.
	near(t, "Eval", v.Eval(vec3{1, 1, 3}, vec3{0, 3, 0}), vec3{1.5, 0, 0}, 1e-5)
	// Clamped past the box: probe (1, 2) = 5.
	near(t, "Eval", v.Eval(vec3{9, 9, 9}, vec3{1, 0, 0}), vec3{5, 0, 0}, 1e-5)
}

func TestBakeRejects(t *testing.T) {
	ok := Scene{Positions: [][3]float32{{0, 0, 0}, {1, 0, 0}, {0, 1, 0}}, Triangles: [][3]uint32{{0, 1, 2}}, Albedo: [][3]float32{{1, 1, 1}}}
	cases := map[string]func(s *Scene, res *[3]int, hi *vec3, o *Options){
		"resolution": func(_ *Scene, res *[3]int, _ *vec3, _ *Options) { res[1] = 0 },
		"box":        func(_ *Scene, _ *[3]int, hi *vec3, _ *Options) { hi[2] = -1 },
		"albedo":     func(s *Scene, _ *[3]int, _ *vec3, _ *Options) { s.Albedo = nil },
		"emissive":   func(s *Scene, _ *[3]int, _ *vec3, _ *Options) { s.Emissive = [][3]float32{{}, {}} },
		"index":      func(s *Scene, _ *[3]int, _ *vec3, _ *Options) { s.Triangles = [][3]uint32{{0, 1, 3}} },
		"samples":    func(_ *Scene, _ *[3]int, _ *vec3, o *Options) { o.Samples = -1 },
	}
	for name, f := range cases {
		s, res, hi, o := ok, [3]int{1, 1, 1}, vec3{1, 1, 1}, Options{Samples: 4}
		f(&s, &res, &hi, &o)
		if _, err := Bake(&s, vec3{}, hi, res, o); err == nil {
			t.Errorf("%s: no error", name)
		}
	}
	if _, err := Bake(nil, vec3{}, vec3{}, [3]int{1, 1, 1}, Options{}); err == nil {
		t.Error("nil scene: no error")
	}
	s := ok
	if _, err := Bake(&s, vec3{}, vec3{1, 1, 1}, [3]int{1, 1, 1}, Options{Samples: 4}); err != nil {
		t.Errorf("valid scene: %v", err)
	}
}

// BenchmarkBake bakes an 8×4×8 volume in a room of about 10k triangles
// (9,932) with the default options: 256 probes, 256 rays each.
func BenchmarkBake(b *testing.B) {
	s := room(29)
	for b.Loop() {
		if _, err := Bake(s, vec3{-3.5, 0.3, -3.5}, vec3{3.5, 2.7, 3.5}, [3]int{8, 4, 8}, Options{Seed: 1}); err != nil {
			b.Fatal(err)
		}
	}
}
