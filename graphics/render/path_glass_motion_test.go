package render

import (
	"math"
	"testing"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
	"github.com/trogonengine/trogon/graphics/render/scene/shapes"
)

// A translating pane shows a checkerboard five metres away and reflects
// a sign with a six-metre virtual distance moving in the opposite direction.
// The two colours allow measuring the individual trails in the final image.
func TestPathGlassMotion(t *testing.T) {
	const w = 80
	s := causticStage(t, w, w, Config{})
	p := s.p
	p.Views[0].Proj = gfx.PerspectiveReverseZ(math.Pi/2, 1, .05)
	quad := s.mesh(shapes.QuadMesh())
	layer := func(x, y, z, a, b float32, mat gfx.MaterialID) {
		turn := float32(math.Pi / 2)
		if z > 0 {
			turn = -turn
		}
		p.Instances = append(p.Instances, gfx.Instance{Mesh: quad, Material: mat, MotionID: uint64(len(p.Instances) + 1), Color: mgl32.Vec4{1, 1, 1, 1},
			Transform: mgl32.Translate3D(x, y, z).Mul4(mgl32.HomogRotate3DX(turn)).Mul4(mgl32.Scale3D(a, 1, b))})
	}
	white := mgl32.Vec4{1, 1, 1, 1}
	layer(0, 0, -2, 1.8, 1.8, s.surface(gfx.MaterialParams{GlassIOR: 1.5, BaseColor: white, Roughness: .03}))
	emission := func(red, blue float32) gfx.MaterialID {
		m := matte(0)
		m.Emissive = mgl32.Vec3{red, 0, blue}
		return s.surface(m)
	}
	layer(0, 0, 2, .75, 1.8, emission(0, 12))
	dark := emission(0, 0)
	layer(0, 0, 2.1, 9, 9, dark)
	materials := [2]gfx.MaterialID{dark, emission(1, 0)}
	for y := -4; y < 4; y++ {
		for x := -7; x < 6; x++ {
			layer(float32(x)+.5, float32(y)+.5, -5, .5, .5, materials[(x+y)&1])
		}
	}
	initial := make([]float32, len(p.Instances))
	for i := range p.Instances {
		initial[i] = p.Instances[i].Transform[12]
	}
	move := func(step int) {
		p.Instances[0].Transform[12] = float32(step) * .025
		p.Instances[1].Transform[12] = float32(8-2*step) * 6 / 40
		for i := 3; i < len(initial); i++ {
			p.Instances[i].Transform[12] = initial[i] + float32(2*step)*5/40
		}
	}
	run := func(split bool) (ghost, signal [2]float64) {
		move(0)
		p.Environment.LightTracing = gfx.LightTracing{Mode: gfx.TracedFull, Bounces: 1, History: 48, NoFilter: true, SplitGlass: split, Reveal: true}
		p.Views[0].Lens.Cut = true
		s.traced(gfx.TracedFull, 1)
		p.Views[0].Lens.Cut = false
		s.settle(32)
		for step := 1; step <= 8; step++ {
			move(step)
			img := s.settle(1)
			for y := -10; y < 10; y++ {
				for x := -20; x < 20; x++ {
					c := img[(w/2+y)*w+w/2+x]
					tile := int(math.Floor((float64(x-2*step)+.5)/8)) + int(math.Floor((-float64(y)-.5)/8))
					if tile&1 == 0 {
						ghost[0] += float64(c[0])
					} else {
						signal[0] += float64(c[0])
					}
					if x < 8-2*step-5 || x >= 8-2*step+5 {
						ghost[1] += float64(c[2])
					} else {
						signal[1] += float64(c[2])
					}
				}
			}
		}
		if split {
			view := &s.r.views[0]
			g := &view.path
			raw := make([]byte, 24*int(view.bw)*w)
			at := pathPixelsAt + 4*(8+6*g.flip)*view.bw*view.bh
			if err := s.r.dev.(gfx.BufferReader).ReadBuffer(g.tiles[0].buf, uint64(at), raw); err != nil {
				t.Fatal(err)
			}
			// A fresh sample from each lobe alone can look clean, so also
			// check that both sets of hits actually retain their history.
			var age, travel [2]float32
			for y := w/2 - 4; y < w/2+4; y++ {
				for x := w/2 - 11; x < w/2-5; x++ {
					b := raw[24*(y*int(view.bw)+x):]
					for j := range 2 {
						age[j] += halfValue(b[16+2*j:]) / 48
						travel[j] += halfValue(b[20+2*j:]) / 48
					}
				}
			}
			t.Log("mean ages and distances through pane and in mirror", age, travel)
			if !(age[0] > 10 && age[1] > 10 && travel[0] > 5 && travel[0] < 5.4 && travel[1] > 6 && travel[1] < 6.4) {
				t.Error("missing separate histories")
			}
		}
		for j := range 2 {
			ghost[j] /= signal[j]
		}
		t.Log("split", split, "ghost/signal and lit energy", ghost, signal)
		return ghost, signal
	}
	base, _ := run(false)
	split, light := run(true)
	for k := range 2 {
		if !(split[k] < .05 && split[k] < base[k]*.25 && light[k] > 1100) {
			t.Error("motion trail or missing signal", k)
		}
	}
}
