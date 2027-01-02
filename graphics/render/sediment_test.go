package render

import (
	"github.com/go-gl/mathgl/mgl32"
	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
	"github.com/trogonengine/trogon/foundation/core/contracts/weather"
	"math"
	"testing"
)

func TestSedimentCurrent(t *testing.T) {
	h := coastTank(t, 49, .25, func(x, z int) float32 {
		if z < 18 || z > 30 {
			return 2
		}
		return -1
	})
	for i := range h.cells {
		if i%h.n < h.n-1 && h.cells[i].Depth > 0 {
			h.cells[i].Flux[0] = 1.5
		}
	}
	for z := 20; z <= 28; z++ {
		if err := h.PourSediment(14, z, .25, 4); err != nil {
			t.Fatal(err)
		}
	}
	f := OceanFrame{Water: h}
	medium := func(x float32) weather.WaterMedium { return f.medium(mgl32.Vec3{x, -.2, 6}, f.Surface) }
	clear := medium(7)
	for range 24 {
		if err := h.Step(1./30, Forecast{}, nil, 0); err != nil {
			t.Fatal(err)
		}
	}
	var total, cx float64
	var peak, at float32
	for i, c := range h.cells {
		x := float32(i%h.n) * .25
		total += float64(c.Sediment)
		cx += float64(x * c.Sediment)
		if i/h.n == 24 && c.mud() > peak {
			peak, at = c.mud(), x
		}
	}
	muddy := medium(at)
	trans := func(m weather.WaterMedium, d float64) float64 { return math.Exp(-float64(m.Absorption[2]) * d) }
	t.Logf("kg %.6f, centroid 3.5 → %.3f m, peak %.4f, blue transmittance at .5/3m: clear %.3f/%.3f muddy %.3f/%.3f", total*.0625, cx/total, peak, trans(clear, .5), trans(clear, 3), trans(muddy, .5), trans(muddy, 3))
	if math.Abs(total-9) > .0001 || cx/total < 4.2 || trans(muddy, 3) > trans(clear, 3)*.4 || muddy.Inscatter[0] <= clear.Inscatter[0] || trans(muddy, .5) <= trans(muddy, 3) {
		t.Fatal("sediment did not advect or attenuate")
	}
}
func TestSedimentSurface(t *testing.T) {
	s := newStage(t, 96, 96, Config{GroundGrid: 16, AntiAliasing: AAOff})
	o, err := s.r.NewOcean(OceanConfig{CellSize: .25, Grid: 64})
	if err != nil {
		t.Fatal(err)
	}
	defer o.Close()
	p := s.p
	p.Sun = gfx.DirectionalLight{Direction: mgl32.Vec3{.6, -.8, 0}, Color: mgl32.Vec3{1, 1, 1}}
	p.Views[0].View = mgl32.LookAtV(mgl32.Vec3{0, 5, 0}, mgl32.Vec3{}, mgl32.Vec3{0, 0, -1})
	h := coastTank(t, 16, .5, func(x, z int) float32 { return -1 })
	h.Min = mgl32.Vec2{-3.75, -3.75}
	if err := o.Append(p, OceanFrame{Water: h}); err != nil {
		t.Fatal(err)
	}
	if err := s.r.SetLocalWeather(h, nil, p.Sun.Direction); err != nil {
		t.Fatal(err)
	}
	before := s.draw()
	for i := range h.cells {
		if i%16 < 8 {
			h.cells[i].Sediment = 1
		}
	}
	if err := s.r.SetLocalWeather(h, nil, p.Sun.Direction); err != nil {
		t.Fatal(err)
	}
	after := s.draw()
	a, b := before.NRGBAAt(32, 48), after.NRGBAAt(32, 48)
	t.Log("clear", a, "silt", b)
	if int(b.R)-int(a.R) < 12 || b.B >= a.B || before.NRGBAAt(64, 48) != after.NRGBAAt(64, 48) {
		t.Fatal("plume coverage or color")
	}
}
