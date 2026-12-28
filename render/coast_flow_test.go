package render

import (
	"math"
	"testing"

	"github.com/go-gl/mathgl/mgl32"
)

func coastTank(t *testing.T, n int, spacing float32, bed func(x, z int) float32) *Catchment {
	t.Helper()
	cells := make([]WaterCell, n*n)
	for i := range cells {
		y := bed(i%n, i/n)
		cells[i] = WaterCell{Bed: y, Depth: max(0, -y)}
	}
	h, err := NewCatchment(mgl32.Vec2{}, spacing, n, cells)
	if err != nil {
		t.Fatal(err)
	}
	return h
}
func coastMass(h *Catchment) float64 {
	var v float64
	for _, c := range h.cells {
		v += float64(c.Depth)
	}
	return v * float64(h.spacing) * float64(h.spacing)
}

func TestHullDisplacement(t *testing.T) {
	run := func(beam float32) (float64, float32, float32) {
		h := coastTank(t, 81, .25, func(x, z int) float32 { return -2 })
		start := coastMass(h)
		boat := WaterHull{Center: mgl32.Vec2{6, 10}, Forward: mgl32.Vec2{1, 0}, Sections: []HullSection{{-2, 0, .35}, {-1.5, beam, .35}, {1, beam, .35}, {2, 0, .35}}}
		for i := range 120 {
			if i >= 60 {
				boat.Velocity[0] = 3
			}
			if err := h.StepCoast(1./30, Forecast{}, nil, 0, CoastForcing{Hulls: []WaterHull{boat}}); err != nil {
				t.Fatal(err)
			}
			boat.Center[0] += boat.Velocity[0] / 30
		}
		var volume float64
		for _, c := range h.cells {
			volume += float64(c.Displaced) * .0625
		}
		var peak, x float32
		for i := 56; i < 81; i++ {
			y, _, _, _ := h.Sample(float32(i)*.25, 10)
			if y > peak {
				peak, x = y, float32(i)*.25
			}
		}
		ref := float64(beam) * math.Pi * .5 * 3.25 * .35
		t.Logf("beam %.2f m, displaced %.4f m³ (expected %.4f), bow %.3f at x=%.2f", 2*beam, volume, ref, peak, x)
		if math.Abs(volume/ref-1) > .015 || math.Abs(coastMass(h)-start) > .001 || x < 14 || x > 15.5 || peak < .005 {
			t.Fatal("wrong displacement or bow position")
		}
		return volume, x, peak
	}
	v1, _, p1 := run(.5)
	v2, _, p2 := run(1.5)
	if v2 < 2.9*v1 || p2 < p1 {
		t.Fatal("barge should displace more")
	}
}

func TestWaveRunup(t *testing.T) {
	run := func(slope float32) int {
		h := coastTank(t, 49, .25, func(x, z int) float32 { return float32(x-14) * .25 * slope })
		b := SeaBoundary{Edge: WestEdge}
		var reach, last, arrive int
		start := coastMass(h)
		for i := 1; i <= 300; i++ {
			b.Start, b.End = b.End, 0
			if i < 48 {
				b.End = .53 * float32(math.Pow(math.Sin(math.Pi*float64(i)/48), 2))
			}
			if err := h.StepCoast(1./30, Forecast{}, nil, 0, CoastForcing{Sea: &b}); err != nil {
				t.Fatal(err)
			}
			for j, c := range h.cells[24*h.n : 25*h.n] {
				if c.Depth > .005 && j >= reach {
					if j > reach {
						arrive = i
					}
					reach, last = j, i
				}
			}
		}
		c := h.cells[24*h.n+reach]
		t.Logf("slope %.2f, reach %.2fm, arrived %.2fs, retreated %.2fs, depth %.5f wetness %.3f", slope, float64(reach-14)*.25, float64(arrive)/30, float64(last)/30, c.Depth, c.Wetness)
		if reach <= 14 || last >= 300 || c.Depth > .005 || c.Wetness < .7 || math.Abs(coastMass(h)-start-b.Exchange) > .001 {
			t.Fatal("run-up, drying or mass error")
		}
		return reach
	}
	if run(.10) <= run(.22) {
		t.Fatal("shallower beach should wet farther")
	}
}

func TestEstuaryFlow(t *testing.T) {
	h := coastTank(t, 33, .25, func(x, z int) float32 {
		if z < 10 || z > 22 {
			return .18
		}
		return -1
	})
	start := coastMass(h)
	f := OceanFrame{Water: h, Channel: []WaterNode{{Center: mgl32.Vec2{0, 4}, Width: 2}, {Center: mgl32.Vec2{8, 4}, Width: 2}}}
	b := SeaBoundary{Edge: EastEdge}
	var flood, ebb, plain, jump, previous float32
	for i := 1; i <= 720; i++ {
		b.Start, b.End = b.End, .45*float32(math.Sin(2*math.Pi*float64(i)/720))
		if err := h.StepCoast(1./30, Forecast{}, nil, 0, CoastForcing{Sea: &b}); err != nil {
			t.Fatal(err)
		}
		view := f.AtTide(b)
		mouth := view.Surface(8, 4)
		if err := view.validate(); err != nil || mgl32.Abs(mouth-b.End) > 1e-5 {
			t.Fatal("discontinuous mouth", mouth, b.End, err)
		}
		jump = max(jump, mgl32.Abs(mouth-previous))
		previous = mouth
		speed := h.Current(5, 4)[0]
		if i < 180 {
			flood = min(flood, speed)
		}
		if i > 180 && i < 540 {
			ebb = max(ebb, speed)
		}
		_, depth, _, _ := h.Sample(5, 1)
		plain = max(plain, depth)
	}
	t.Logf("flood %.3f m/s ebb %.3f m/s, floodplain %.3f m, largest mouth step %.5f", flood, ebb, plain, jump)
	if flood > -.04 || ebb < .04 || jump > .004 || plain < .05 || math.Abs(coastMass(h)-start-b.Exchange) > .001 || f.Channel[1].Level != 0 {
		t.Fatal("tide response")
	}
}
