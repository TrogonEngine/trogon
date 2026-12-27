package render

import (
	"math"
	"slices"
	"testing"

	"github.com/go-gl/mathgl/mgl32"
)

func TestFloodTiles(t *testing.T) {
	const n = 16
	level := func(x, z int) float32 { return -.15 }
	full := coastTank(t, n*2, .5, level)
	var tiles []*Catchment
	for k := range 4 {
		a := coastTank(t, n, .5, level)
		a.Min = mgl32.Vec2{float32(k % 2 * 8), float32(k / 2 * 8)}
		tiles = append(tiles, a)
	}
	joint, err := JoinCatchments(tiles...)
	if err != nil {
		t.Fatal(err)
	}
	start := coastMass(full)
	var peak, speed float32
	for frame := range 150 {
		if frame%10 == 0 {
			for _, h := range []*Catchment{tiles[0], full} {
				if err := h.PourSediment(14, 14, 1.5, .5); err != nil {
					t.Fatal(err)
				}
			}
		}
		if err := joint.Step(1./30, Forecast{}, nil, 0); err != nil {
			t.Fatal(err)
		}
		if err := full.Step(1./30, Forecast{}, nil, 0); err != nil {
			t.Fatal(err)
		}
		if !slices.Equal(full.cells, joint.Domain().cells) {
			t.Fatalf("frame %d differs from single grid", frame)
		}
		for _, x := range []mgl32.Vec2{{7.75, 7}, {7, 7.75}, {7.75, 7.75}} {
			current := joint.Domain().Current(x[0], x[1])
			if current != full.Current(x[0], x[1]) {
				t.Fatal("seam velocity")
			}
			speed = max(speed, current.Len())
		}
		peak = max(peak, tiles[3].cells[0].Depth)
	}
	var sum float64
	for _, a := range tiles {
		sum += coastMass(a)
	}
	t.Logf("seam peak %.4f m/s, opposite tile %.4f m, mass error %.9f m³", speed, peak, sum-start-5.625)
	if math.Abs(sum-start-5.625) > 1e-4 || speed < .1 || peak < .17 {
		t.Fatal("missing flood")
	}
	tiles[2].Min[0] += .25
	if joint.Step(.1, Forecast{}, nil, 0) == nil {
		t.Fatal("overlap unreported")
	}
}
