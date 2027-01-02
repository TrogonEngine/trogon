package render

import (
	"github.com/go-gl/mathgl/mgl32"
	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
	"testing"
)

func TestRainBalcony(t *testing.T) {
	r := RainField{Min: mgl32.Vec3{-6, 0, -6}, Max: mgl32.Vec3{6, 6, 6}, Count: 4096, Seed: 2001}
	balcony := RainShelter{{Min: mgl32.Vec3{-2, 2.6, -5}, Max: mgl32.Vec3{2, 3, 5}}}
	run := func(wind float32, trace RainSweep) (int, int, int) {
		var p gfx.FramePacket
		p.Environment.Wind.Velocity[0] = wind
		p.Environment.Climate.Rain = 1
		var under, side, ground int
		for tick := range 60 {
			prev := float32(tick) / 60
			p.Environment.Climate.Seconds = float32(tick+1) / 60
			p.Billboards = p.Billboards[:0]
			hit, err := r.AppendSwept(&p, prev, trace, nil, nil, nil)
			if err != nil {
				t.Fatal(err)
			}
			for _, h := range hit {
				x := h.Position
				if h.Normal[0] < 0 {
					side++
					if mgl32.Abs(x[0]+2) > 1e-5 || x[1] < 2.59999 || x[1] > 3.0001 {
						t.Fatal("wrong fascia contact", h)
					}
				}
				if x[1] == 0 && mgl32.Abs(x[0]) < 2 && mgl32.Abs(x[2]) < 5 {
					ground++
				}
			}
			for _, b := range p.Billboards {
				x := b.Position
				if x[1] < 2.55 && mgl32.Abs(x[0]) < 2 && mgl32.Abs(x[2]) < 5 && b.HalfSize[1] != .012 {
					under++
				}
			}
		}
		t.Logf("wind %.1f, under balcony samples %d, side %d, floor hits %d", wind, under, side, ground)
		return under, side, ground
	}
	empty, _, all := run(10, nil)
	under, side, ground := run(10, balcony.Sweep)
	closed, _, floor := run(0, balcony.Sweep)
	if closed != 0 || floor != 0 || under < 500 || side < 20 || ground == 0 || under >= empty || ground >= all {
		t.Fatal("incorrect shelter")
	}
}

func TestRainContactSync(t *testing.T) {
	r := RainField{Min: mgl32.Vec3{-2, 0, -2}, Max: mgl32.Vec3{2, 3, 2}, Count: 192, Seed: 82}
	h := coastTank(t, 17, .25, func(x, z int) float32 { return -.35 })
	h.Min = mgl32.Vec2{-2, -2}
	var p gfx.FramePacket
	p.Environment.Wind.Velocity[0] = 14
	p.Environment.Climate.Rain = 1
	var contacts int
	var previous, maxDelay, maxError float32
	var f OceanFrame
	for i := 1; i <= 240; i++ {
		now := float32(i) / 240
		p.Environment.Climate.Seconds = now
		p.Billboards = p.Billboards[:0]
		hits, err := r.AppendSwept(&p, previous, nil, nil, nil, nil)
		if err != nil {
			t.Fatal(err)
		}
		f.Impacts = f.Impacts[:0]
		if h.ApplyRain(hits, &f, .25, -.006) != len(hits) {
			t.Fatal("impulse count")
		}
		for k, hit := range hits {
			if !(hit.Seconds > previous && hit.Seconds <= now) {
				t.Fatal("late or duplicate event")
			}
			maxDelay = max(maxDelay, now-hit.Seconds)
			found := false
			for _, b := range p.Billboards {
				if b.Seed != hit.Seed || b.HalfSize[1] != .012 {
					continue
				}
				found = true
				q := mgl32.Vec2{b.Position[0], b.Position[2]}
				maxError = max(maxError, q.Sub(f.Impacts[k].Position).Len())
				col, row := int((q[0]+2)*4+.5), int((q[1]+2)*4+.5)
				if h.cells[row*h.n+col].Wetness < .2499 {
					t.Fatal("wet mark missed")
				}
			}
			if !found {
				t.Fatal("missing splash")
			}
			contacts++
		}
		previous = now
	}
	t.Logf("%d contacts, ripple displacement %.8f m, worst delay %.6f s", contacts, maxError, maxDelay)
	if contacts < 300 || maxDelay > 1./240+.00001 || maxError > 1e-6 {
		t.Fatal("bad rain timing")
	}
}
