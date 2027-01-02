package render

import (
	"github.com/go-gl/mathgl/mgl32"
	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
	"math"
	"testing"
)

func TestPondIce(t *testing.T) {
	h := coastTank(t, 33, .25, func(x, z int) float32 { return -.25 })
	mass := coastMass(h)
	check := func() {
		var total float64
		for _, c := range h.cells {
			total += (float64(c.Depth) + float64(c.Ice)) * .0625
			if c.Depth < 0 || c.Ice < 0 || mgl32.Abs(c.Depth+c.floor()) > 1e-5 {
				t.Fatal("discontinuous stage")
			}
		}
		if math.Abs(total-mass) > 1e-5 {
			t.Fatal("water loss", total, mass)
		}
	}
	for range 12 {
		if err := h.StepIce(3600, func(x, z float32) float32 { return -8 + x }); err != nil {
			t.Fatal(err)
		}
		if err := h.Step(.2, Forecast{}, nil, 0); err != nil {
			t.Fatal(err)
		}
		check()
	}
	t.Log("ice thickness left/centre/right, liquid under ice", h.cells[0].IceThickness(), h.cells[16].IceThickness(), h.cells[32].IceThickness(), h.cells[0].Depth)
	if h.cells[0].Depth <= 0 || h.cells[0].IceThickness() < .05 || h.cells[32].Ice != 0 {
		t.Fatal("wrong freeze")
	}
	if err := h.StepIce(3600, func(x, z float32) float32 { return 3 * x }); err != nil {
		t.Fatal(err)
	}
	check()
	if h.cells[0].Ice <= 0 || h.cells[22].Ice != 0 {
		t.Fatal("thaw pattern")
	}
	if err := h.StepIce(86400, func(x, z float32) float32 { return 8 }); err != nil {
		t.Fatal(err)
	}
	check()
	if h.cells[0].Ice != 0 {
		t.Fatal("incomplete melt")
	}
}

func TestIceEdge(t *testing.T) {
	s := newStage(t, 96, 96, Config{GroundGrid: 16, AntiAliasing: AAOff})
	p := s.p
	p.Sun = gfx.DirectionalLight{Direction: mgl32.Vec3{0, -1, 0}, Color: mgl32.Vec3{1, 1, 1}, Ambient: .3}
	p.Views[0].View = mgl32.LookAtV(mgl32.Vec3{0, 5, 0}, mgl32.Vec3{}, mgl32.Vec3{0, 0, -1})
	o, err := s.r.NewOcean(OceanConfig{Grid: 48, CellSize: .25})
	if err != nil {
		t.Fatal(err)
	}
	defer o.Close()
	h := coastTank(t, 16, .5, func(x, z int) float32 { return -.3 })
	h.Min = mgl32.Vec2{-3.75, -3.75}
	draw := func(mm float32) int {
		for i := range h.cells {
			c := &h.cells[i]
			c.Ice = mm * .000917
			c.Depth = .3 - c.Ice
		}
		p.Instances = nil
		if err := s.r.SetLocalWeather(h, nil, p.Sun.Direction); err != nil {
			t.Fatal(err)
		}
		if err := o.Append(p, OceanFrame{Water: h}); err != nil {
			t.Fatal(err)
		}
		img := s.draw()
		var red int
		for y := 32; y < 64; y++ {
			for x := 32; x < 64; x++ {
				red += int(img.NRGBAAt(x, y).R)
			}
		}
		return red / 1024
	}
	a, b, c := draw(0), draw(7), draw(70)
	t.Log("mean red clear / 7mm / 70mm", a, b, c)
	if !(a+2 < b && b+5 < c) {
		t.Fatal("ice edge opacity")
	}
}
