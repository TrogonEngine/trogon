package render

import (
	"math"
	"testing"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/trogonengine/trogon/core/contracts/gfx"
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
