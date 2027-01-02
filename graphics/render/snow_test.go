package render

import (
	"math"
	"math/rand/v2"
	"testing"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
)

func TestFenceDrift(t *testing.T) {
	h := coastTank(t, 41, .25, func(x, z int) float32 { return 0 })
	for i := range h.cells {
		h.cells[i].Snow = .01
		h.cells[i].Packed = .002
	}
	if err := h.SetBarrier(20, 0, 20, 41, true); err != nil {
		t.Fatal(err)
	}
	for _, v := range []float32{9, -9} {
		for range 20 {
			if err := h.DriftSnow(.1, func(x, z float32) mgl32.Vec2 { return mgl32.Vec2{v, 0} }); err != nil {
				t.Fatal(err)
			}
		}
		var sum float64
		for _, c := range h.cells {
			sum += float64(c.Snow)
			if c.Packed != .002 {
				t.Fatal("compacted snow moved")
			}
		}
		west, east := h.cells[19].SnowHeight(), h.cells[20].SnowHeight()
		t.Logf("wind %.0f m/s, immediate west/east %.4f/%.4f m, mass drift %.8f kg", v, west, east, (sum-16.81)*62.5)
		if math.Abs(sum-16.81) > .00001 || v*(east-west) <= 0 {
			t.Fatal("incorrect drift")
		}
	}
}

func TestPackedTrack(t *testing.T) {
	h := coastTank(t, 33, .1, func(x, z int) float32 { return 0 })
	for i := range h.cells {
		h.cells[i].Snow = .02
	}
	s := gfx.TrailStamp{Shape: gfx.TrailBox, Half: mgl32.Vec2{.21, .22}, Depth: .07, Rim: .06, From: mgl32.Vec3{1.6, 0, .5}, To: mgl32.Vec3{1.6, 0, 2.6}}
	var first, last float32
	for j := range 32 {
		stamp := s
		if !h.CompactSnow(&stamp) {
			t.Fatal("no contact")
		}
		var mass, groove, ridges float64
		for _, c := range h.cells {
			mass += float64(c.Snow) * 10
			groove += max(0, .02-float64(c.Snow))
			ridges += max(0, float64(c.Snow)-.02)
			if c.Packed > c.Snow || c.Snow < 0 {
				t.Fatal("invalid density")
			}
		}
		mid := h.cells[16*h.n+16]
		if j == 0 {
			first = stamp.Depth
		}
		if j == 0 || j == 31 {
			t.Logf("pass %d: mass %.6f kg density %.2f depth %.5f rim %.5f", j+1, mass, mid.SnowDensity(), stamp.Depth, stamp.Rim)
		}
		if math.Abs(mass-217.8) > .0001 || math.Abs(groove-ridges) > 1e-5 || ridges < .01 || stamp.Rim <= 0 || stamp.Depth < last || stamp.Depth > .18 || j == 31 && (mid.SnowDensity() < 499 || stamp.Depth-first < .07 || stamp.Depth-last > .0001) {
			t.Fatal("snow loss or groove growth", j)
		}
		last = stamp.Depth
	}
	var r TrailRecorder
	r.MoveSnow(h, &TrailSource{ID: 1, Shape: s.Shape, Half: s.Half, At: s.From, Depth: .04, Rim: .03}, 1)
	var p gfx.FramePacket
	r.Fill(&p)
	if len(p.TrailStamps) != 1 || p.TrailStamps[0].Depth <= .04 {
		t.Fatal("missing accumulated track")
	}
}

// A foot that steps through a catchment as coarse as that of the guide leaves
// each print.
func TestSnowPrintsRecorded(t *testing.T) {
	h := coastTank(t, 41, .5, func(x, z int) float32 { return 0 })
	for i := range h.cells {
		h.cells[i].Snow = .02
	}
	var r TrailRecorder
	for i := range 40 {
		s := TrailSource{ID: 1, Shape: gfx.TrailFoot, At: mgl32.Vec3{3.2, 0, 2 + .37*float32(i)}, Half: mgl32.Vec2{.06, .15}, Depth: .1, Rim: .02}
		r.MoveSnow(h, &s, float64(i))
		r.MoveSnow(h, &s, float64(i)+.5)
	}
	var p gfx.FramePacket
	if r.Fill(&p); len(p.TrailStamps) != 40 {
		t.Fatalf("%d prints of 40 steps", len(p.TrailStamps))
	}
}

// Feet and wheels narrower than a column leave a track wherever they land,
// as deep as on a fine grid and with the same mass of snow pressed.
func TestSnowTrackGrids(t *testing.T) {
	for _, shape := range []struct {
		shape gfx.TrailShape
		half  mgl32.Vec2
		way   float32
		area  float64
	}{
		{gfx.TrailFoot, mgl32.Vec2{.06, .15}, 0, math.Pi * .06 * .15},
		{gfx.TrailBox, mgl32.Vec2{.12, .15}, .4, .24 * .7},
		{gfx.TrailRound, mgl32.Vec2{.04}, 0, math.Pi * .04 * .04},
	} {
		for _, spacing := range []float32{.1, .25, .5, 4} {
			n := int(12/spacing) + 1
			h := coastTank(t, n, spacing, func(x, z int) float32 { return 0 })
			for i := range h.cells {
				h.cells[i].Snow = .02
			}
			rng := rand.New(rand.NewPCG(3, 7))
			var packed, stamps float64
			for range 300 {
				for i := range h.cells {
					h.cells[i].Snow, h.cells[i].Packed, h.cells[i].SnowRelief = .02, 0, 0
				}
				from := h.Min.Add(mgl32.Vec2{4 + 4*rng.Float32(), 4 + 4*rng.Float32()})
				yaw := rng.Float64() * 2 * math.Pi
				to := from.Sub(mgl32.Vec2{float32(math.Sin(yaw)), float32(math.Cos(yaw))}.Mul(shape.way))
				s := gfx.TrailStamp{Shape: shape.shape, Half: shape.half, Heading: float32(yaw), Depth: .1, Rim: .02,
					From: mgl32.Vec3{from[0], 0, from[1]}, To: mgl32.Vec3{to[0], 0, to[1]}}
				if !h.CompactSnow(&s) {
					t.Fatalf("shape %d leaves no track on a grid of %v m at %v", shape.shape, spacing, from)
				}
				if s.Depth < .079 || s.Depth > .085 {
					t.Fatalf("shape %d is %v deep on a grid of %v m", shape.shape, s.Depth, spacing)
				}
				var mass float64
				for _, c := range h.cells {
					packed += float64(c.Packed)
					mass += float64(c.Snow)
				}
				if math.Abs(mass-.02*float64(n*n)) > 1e-5*float64(n) {
					t.Fatalf("snow lost: %v", mass)
				}
				stamps++
			}
			// Half of the snow under it is pressed, and up to a fifth of that
			// goes to the banks.
			area := packed / stamps * float64(spacing*spacing) / .01
			if area < .75*shape.area || area > 1.05*shape.area {
				t.Errorf("shape %d presses %.4f m2 on a grid of %v m, want %.4f", shape.shape, area, spacing, shape.area)
			}
		}
	}
}
