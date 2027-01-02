package render

import (
	"github.com/go-gl/mathgl/mgl32"
	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
	"math"
	"os"
	"testing"
)

func TestRiverFalls(t *testing.T) {
	up := coastTank(t, 8, .5, func(x, z int) float32 { return -.48 })
	down := coastTank(t, 8, .5, func(x, z int) float32 { return -1 })
	for i := range up.cells {
		up.cells[i].Bed += 3
		up.cells[i].Sediment = .02
	}
	down.Min = mgl32.Vec2{4, 0}
	w := Waterfall{Lip: [2]int{7, 4}, Landing: [2]int{2, 4}, Width: .42, Sill: 2.8}
	before := coastMass(up) + coastMass(down)
	feed := SeaBoundary{Edge: WestEdge, Start: 3, End: 3}
	drain := SeaBoundary{Edge: EastEdge}
	var p gfx.FramePacket
	var gap, foam float32
	const dt = 1. / 60
	for frame := range 180 * 60 {
		if err := up.StepCoast(dt, Forecast{}, nil, 0, CoastForcing{Sea: &feed}); err != nil {
			t.Fatal(err)
		}
		if err := down.StepCoast(dt, Forecast{}, nil, 0, CoastForcing{Sea: &drain}); err != nil {
			t.Fatal(err)
		}
		if err := w.Step(dt, up, down); err != nil {
			t.Fatal(err)
		}
		if frame%60 != 59 {
			continue
		}
		p.Reset()
		if err := w.Append(&p, up, down); err != nil {
			t.Fatal(err)
		}
		if len(p.Billboards) < 30 {
			t.Fatal("broken sheet")
		}
		pool := fallCell(down, w.Landing)
		foam = pool.Foam
		low, high := pool.Bed+pool.Depth, fallCell(up, w.Lip).Depth+fallCell(up, w.Lip).Bed
		for _, b := range p.Billboards {
			dy := b.HalfSize[1] * mgl32.Abs(b.Up[1])
			gap = max(gap, b.Position[1]-dy-low)
			low = max(low, b.Position[1]+dy)
		}
		gap = max(gap, high-low)
		if mgl32.Abs(p.Billboards[0].Position[0]-5) > .05 {
			t.Fatal("wrong splash position")
		}
	}
	flight, _ := w.InFlight()
	balance := coastMass(up) + coastMass(down) + flight - before - feed.Exchange - drain.Exchange
	t.Logf("180 s feed %.6f, drain %.6f, airborne %.6f, residual %.8f m³, maximum vertical gap %.6f m, foam %.3f", feed.Exchange, drain.Exchange, flight, balance, gap, foam)
	if gap > .001 || foam < .1 || feed.Exchange < 8 || math.Abs(balance) > .001 {
		t.Fatal("fall failed")
	}
}

func TestVulkanRiverFalls(t *testing.T) {
	if testing.Short() || os.Getenv("GOD3_GFX_BACKEND") != "vulkan" {
		t.Skip("Vulkan")
	}
	const side = 192
	s := newStage(t, side, side, Config{AntiAliasing: AAOff})
	p := s.p
	p.Sun = gfx.DirectionalLight{Direction: mgl32.Vec3{0, -1, 0}, Color: mgl32.Vec3{1, 1, 1}, Ambient: .5}
	p.Views[0].View = mgl32.Translate3D(-4.25, -1.5, -6)
	a := s.draw()
	up := coastTank(t, 8, .5, func(x, z int) float32 { return -.48 })
	down := coastTank(t, 8, .5, func(x, z int) float32 { return -1 })
	for i := range up.cells {
		up.cells[i].Bed += 3
	}
	down.Min = mgl32.Vec2{4, 0}
	w := Waterfall{Lip: [2]int{7, 4}, Landing: [2]int{2, 4}, Width: .42, Sill: 2.8}
	for range 90 {
		if err := w.Step(1./60, up, down); err != nil {
			t.Fatal(err)
		}
		fallCell(up, w.Lip).Depth = .48
		fallCell(down, w.Landing).Depth = 1
	}
	if err := w.Append(p, up, down); err != nil {
		t.Fatal(err)
	}
	b := s.draw()
	first, last, rows := side, 0, 0
	for y := range side {
		for x := range side {
			if math.Abs(float64(b.NRGBAAt(x, y).B)-float64(a.NRGBAAt(x, y).B)) > 8 {
				first = min(first, y)
				last = y
				rows++
				break
			}
		}
	}
	t.Logf("lit sheet covers %d rows between %d and %d", rows, first, last)
	if rows < 90 || rows != last-first+1 {
		t.Fatal("gap in falling water")
	}
}
