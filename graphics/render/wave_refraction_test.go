package render

import (
	"math"
	"testing"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
	"github.com/trogonengine/trogon/graphics/render/backend/null"
)

func TestWaveRefraction(t *testing.T) {
	r, d := newRenderer(t, null.Config{}, Config{})
	defer closeAll(t, r, d)
	o, err := r.NewOcean(OceanConfig{Grid: 64, CellSize: .5, Workers: 4, Amplitude: .2, WindAngle: .56})
	if err != nil {
		t.Fatal(err)
	}
	defer o.Close()
	const n = 257
	const alpha = .2
	sin, cos := math.Sincos(alpha)
	cells := make([]WaterCell, n*n)
	for i := range cells {
		x, z := float64(i%n-128)*.5, float64(i/n-128)*.5
		across := math.Abs(x*cos + z*sin)
		depth := min(60, 2.0+max(0, across-15)*3)
		cells[i] = WaterCell{Bed: -float32(depth), Depth: float32(depth)}
	}
	h, err := NewCatchment(mgl32.Vec2{-64, -64}, .5, n, cells)
	if err != nil {
		t.Fatal(err)
	}
	b, err := o.Refract(h)
	if err != nil {
		t.Fatal(err)
	}
	// Reconstruct local phase from two quarter-period height captures of
	// just the incoming 37 m swell. Horizontal chop is suppressed for the probe.
	for i := 1; i < waveCount; i++ {
		o.waves[i].height = 0
	}
	o.chop = 0
	w := o.waves[0]
	phase := func(field *WaveRefraction) [2]float64 {
		var q [2][4]float64
		for j := range 2 {
			f := OceanFrame{Water: h, Refraction: field, Seconds: float64(j) * math.Pi / (2 * w.speed)}
			if err := o.Append(&gfx.FramePacket{}, f); err != nil {
				t.Fatal(err)
			}
			for i, point := range [][2]float32{{-2, 0}, {2, 0}, {0, -2}, {0, 2}} {
				y, ok := o.HeightAt(point[0], point[1])
				if !ok {
					t.Fatal("missing sample")
				}
				q[j][i] = float64(y)
			}
		}
		var g [2]float64
		for i := range g {
			p := 2 * i
			g[i] = math.Remainder(math.Atan2(q[0][p+1], -q[1][p+1])-math.Atan2(q[0][p], -q[1][p]), 2*math.Pi) / 4
		}
		return [2]float64{math.Atan2(g[1], g[0]), 2 * math.Pi / math.Hypot(g[0], g[1])}
	}
	// Independent planar-layer solution. Conserve along-bar wavenumber,
	// solve the shallow wavelength by bisection at the centre of the bar.
	lo, hi := 1., 37.
	for range 60 {
		l := (lo + hi) * .5
		if l/37 < math.Tanh(4*math.Pi/l) {
			lo = l
		} else {
			hi = l
		}
	}
	a := alpha + math.Asin(math.Sin(.72-alpha)*lo/37)
	deep, shallow := phase(nil), phase(b)
	t.Logf("direction (rad), wavelength (m): offshore %v, sandbar %v, reference [%.5f %.5f]", deep, shallow, a, lo)
	if math.Abs(deep[0]-.72) > .002 || math.Abs(deep[1]-37) > .05 || math.Abs(shallow[0]-a) > .02 || math.Abs(shallow[1]/lo-1) > .015 {
		t.Fatal("incorrect refraction over bar")
	}
}
