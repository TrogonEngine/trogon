package render

import (
	"math"
	"slices"
	"testing"
	"time"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
	"github.com/trogonengine/trogon/graphics/render/scene/shapes"
)

// The mesh of a pool is closed around its wet cells whatever their outline,
// faces outwards and keeps its triangles.
func TestLiquidMeshClosed(t *testing.T) {
	const side = 6
	s := liquidMesh{side: side}
	for i := range side * side {
		s.points = append(s.points, mgl32.Vec2{float32(i%side) - 20, float32(i / side)})
	}
	s.samples = make([]LiquidSurface, side*side)
	var indices []uint32
	for _, dry := range [][]int{nil, {0}, {14, 21}, {2, 8, 14, 20, 26, 32}} {
		for i := range s.samples {
			s.samples[i] = LiquidSurface{Wet: true, Height: -9 + .1*float32(i%3)}
		}
		for _, i := range dry {
			s.samples[i] = LiquidSurface{}
		}
		m, lo, hi := s.geometry(-10)
		if indices != nil && !slices.Equal(indices, m.Indices) {
			t.Fatal("other triangles")
		}
		indices = m.Indices
		if !finite(m.Vertices...) || lo[1] != -10 || hi[1] < -9 || hi[1] > -8.7 || lo[0] != -20 {
			t.Fatal("bounds or vertices", lo, hi)
		}
		at := func(i uint32) mgl32.Vec3 { return mgl32.Vec3(m.Vertices[12*i:][:3]) }
		edges := map[[2]mgl32.Vec3]int{}
		var volume, area float32
		for i := 0; i < len(m.Indices); i += 3 {
			a, b, c := at(m.Indices[i]), at(m.Indices[i+1]), at(m.Indices[i+2])
			n := b.Sub(a).Cross(c.Sub(a))
			if n.Len() == 0 {
				continue
			}
			if n.Dot(mgl32.Vec3(m.Vertices[12*m.Indices[i]+3:][:3])) <= 0 {
				t.Fatal("normal against its triangle", a, b, c)
			}
			// Measured from inside the box, or rounding hides the volume.
			o := mgl32.Vec3{-18, -10, 2}
			volume += a.Sub(o).Dot(b.Sub(o).Cross(c.Sub(o))) / 6
			if n[1] > .5 {
				area += n[1] / 2
			}
			for _, e := range [][2]mgl32.Vec3{{a, b}, {b, c}, {c, a}} {
				if back := [2]mgl32.Vec3{e[1], e[0]}; edges[back] > 0 {
					edges[back]--
				} else {
					edges[e]++
				}
			}
		}
		open := 0
		for _, n := range edges {
			if n > 0 {
				open++
			}
		}
		t.Log("dry", dry, "area", area, "volume", volume, "open edges", open)
		if open != 0 || volume < 1.0*area || volume > 1.2*area {
			t.Fatal("not closed")
		}
	}
}

func TestLiquidSurfaceFeedback(t *testing.T) {
	s := volumeStage(t, Config{})
	l := s.liquid(LiquidConfig{Min: mgl32.Vec3{-2, -1, -2}, Max: mgl32.Vec3{2, 2, 2}, Spacing: .1, Particles: 4096})
	defer l.Close()
	points := []mgl32.Vec2{{0, 0}, {1.5, 1.5}}
	dst := make([]LiquidSurface, 2)
	request := func() {
		t.Helper()
		if ok, err := l.RequestSurface(points); !ok || err != nil {
			t.Fatal(ok, err)
		}
		if ok, err := l.RequestSurface(points); ok || err != nil {
			t.Fatal("overwriting query", ok, err)
		}
	}
	read := func() {
		t.Helper()
		start := time.Now()
		for {
			ok, err := l.PollSurface(dst)
			if err != nil {
				t.Fatal(err)
			}
			if ok {
				t.Log("samples", dst, time.Since(start))
				return
			}
			if time.Since(start) > 10*time.Second {
				t.Fatal("feedback timeout")
			}
			time.Sleep(time.Millisecond)
		}
	}
	request()
	read()
	if dst[0].Wet || dst[1].Wet {
		t.Fatal(dst)
	}
	for _, v := range []float32{0, 1} {
		block := LiquidBlock{Min: mgl32.Vec3{-.5, 0, -.5}, Max: mgl32.Vec3{.5, .5, .5}, Velocity: mgl32.Vec3{v, 0, 0}}
		if err := l.Step(LiquidStep{Seconds: .01, Reset: true, Blocks: []LiquidBlock{block}}); err != nil {
			t.Fatal(err)
		}
		request()
		if err := l.Step(LiquidStep{Seconds: .01, Reset: true}); err != nil {
			t.Fatal(err)
		}
		read()
		if !dst[0].Wet || dst[1].Wet || mgl32.Abs(dst[0].Height-.5) > .12 || mgl32.Abs(dst[0].Velocity[0]-v) > .35 {
			t.Fatal(dst)
		}
	}
}

func TestLiquidRaySurface(t *testing.T) {
	s := causticStage(t, 48, 48, Config{})
	s.looksDown(3)
	floor := matte(.7)
	floor.Emissive = mgl32.Vec3{1, 1, 1}
	s.put(shapes.QuadMesh(), floor, mgl32.Vec3{0, -.1, 0}, mgl32.Vec3{3, 1, 3})
	const absorb = 2
	l := s.liquid(LiquidConfig{Min: mgl32.Vec3{-.75, 0, -.75}, Max: mgl32.Vec3{.75, 1, .75}, Spacing: .1, Particles: 4096,
		Look: gfx.Liquid{Absorption: mgl32.Vec3{absorb, 0, 0}}})
	defer l.Close()
	fill := func(y float32) {
		t.Helper()
		if err := l.Step(LiquidStep{Seconds: .01, Reset: true, Blocks: []LiquidBlock{{Min: l.cfg.Min, Max: mgl32.Vec3{.75, y, .75}}}}); err != nil {
			t.Fatal(err)
		}
		start := time.Now()
		for {
			s.p.Instances = s.p.Instances[:1]
			s.p.Liquids = nil
			ready, err := l.AppendTraced(s.p)
			if err != nil {
				t.Fatal(err)
			}
			if ready {
				break
			}
			if time.Since(start) > 5*time.Second {
				t.Fatal("timed out waiting for surface")
			}
			time.Sleep(time.Millisecond)
		}
	}
	// The water takes red from the glow of the floor, by its depth.
	measure := func() float32 {
		f := captureCaustics(t, s, ReferenceSettings{Samples: 1, Centred: true, Bounces: 3})
		c := f.Pixels[24*48+24].Beauty()
		return float32(math.Log(float64(c[1]/c[0]))) / absorb
	}
	fill(.3)
	a := measure()
	mesh := l.surface.mesh
	fill(.6)
	b := measure()
	t.Log("water depths", a, b)
	if mgl32.Abs(a-.3) > .1 || mgl32.Abs(b-.6) > .1 || mesh != l.surface.mesh {
		t.Fatal("rays miss the water's surface")
	}
	s.p.Sun = gfx.DirectionalLight{Direction: mgl32.Vec3{.2, -1, 0}, Color: mgl32.Vec3{1, 1, 1}, Shadows: true}
	s.p.Environment.Caustics = gfx.Caustics{Photons: 8192}
	s.focused(3)
	t.Log("photon casters", s.r.views[0].caustics.casters)
	if len(s.r.views[0].caustics.casters) != 1 {
		t.Fatal("water not selected")
	}
	s.p.Instances = s.p.Instances[:1]
	s.settle(3)
	if s.r.CausticsActive(0) {
		t.Fatal("stale caustics")
	}
}
