package render

import (
	"github.com/go-gl/mathgl/mgl32"
	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
	"github.com/trogonengine/trogon/graphics/render/backend/null"
	"math"
	"testing"
)

func TestBreakerSpray(t *testing.T) {
	r, d := newRenderer(t, null.Config{}, Config{})
	defer closeAll(t, r, d)
	o, err := r.NewOcean(OceanConfig{CellSize: .25, Grid: 80, Amplitude: 1})
	if err != nil {
		t.Fatal(err)
	}
	defer o.Close()
	for i := range o.waves {
		o.waves[i].height = 0
	}
	const band = 2
	w := &o.waves[band]
	w.height, w.x, w.z, w.phase = .67, 1, 0, math.Pi/2
	// NewOcean cached the original oblique swell. The synthetic wave
	// travels along X, so its phase offset along Z is zero in every row.
	for i := range o.rowPhases {
		o.rowPhases[i][band] = wavePhase{cos: 1}
	}
	o.chop, o.shiftBound = 0, 0
	f := OceanFrame{Bed: func(x, z float32) float32 { return -1.15 }}
	a := BreakerSpray{Side: 17, Min: mgl32.Vec2{-4, -4}, Spacing: .5, Count: 1024, Seed: 44}
	b := a
	var first, last, peak int
	var drift float32
	for frame := range 70 {
		f.Seconds = float64(frame) / 30
		if frame >= 35 {
			f.Calm = 1
		}
		var p, q gfx.FramePacket
		if err := o.Append(&p, f); err != nil {
			t.Fatal(err)
		}
		p.Environment.Wind.Velocity[1] = 5
		if err := a.Append(&p, o, f); err != nil {
			t.Fatal(err)
		}
		if err := b.Append(&q, o, f); err != nil {
			t.Fatal(err)
		}
		count := len(p.Billboards)
		peak = max(peak, count)
		if frame == 0 {
			first = count
		}
		if frame == 69 {
			last = count
		}
		if count != len(q.Billboards) {
			t.Fatal("crosswind on a uniform crest changed emission")
		}
		for i, drop := range p.Billboards {
			drift = max(drift, drop.Position[2]-q.Billboards[i].Position[2])
			if a.drops[i].age == 0 {
				x := float64(drop.Position[0])
				if math.Sin(w.k*x+w.phase-f.Seconds*w.speed) < .88 {
					t.Fatal("emission outside breaking crest", drop.Position)
				}
			}
		}
	}
	t.Logf("first / peak / calm %d / %d / %d, downwind drift %.3f m", first, peak, last, drift)
	if first != 0 || peak < 30 || last != 0 || drift < .5 {
		t.Fatal("incorrect spray response")
	}
}
