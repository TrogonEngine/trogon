package render

import (
	"math"
	"testing"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
	"github.com/trogonengine/trogon/graphics/render/scene/shapes"
)

// Remove a foreground column to expose an indirectly lit wall. Count
// skipped and doubled paths in the raw output, before spatial filtering.
func TestPathReveal(t *testing.T) {
	const w, h = 96, 64
	s := causticStage(t, w, h, Config{})
	p := s.p
	p.Views[0].Proj = gfx.PerspectiveReverseZ(1, float32(w)/h, .05)
	s.put(shapes.CubeMesh(), matte(.75), mgl32.Vec3{0, 0, -4.1}, mgl32.Vec3{5, 4, .1})
	light := matte(0)
	light.Emissive = mgl32.Vec3{4, 3, 2}
	s.put(shapes.CubeMesh(), light, mgl32.Vec3{0, 2, .6}, mgl32.Vec3{3, 1.8, .1})
	s.put(shapes.CubeMesh(), matte(.12), mgl32.Vec3{-.86, 0, -2}, mgl32.Vec3{.34, 2, .08})
	column := p.Instances[2].Transform
	offscreen := mgl32.Translate3D(-30, 0, 0).Mul4(column)
	p.Instances[2].Transform = offscreen
	want := beauty(t, s, ReferenceSettings{Samples: 512, Bounces: 2, Seed: 71})
	type errors [5][2]float64
	run := func(transfer bool) (result errors) {
		p.Environment.LightTracing = gfx.LightTracing{Mode: gfx.TracedFull, History: 48, Bounces: 1, NoFilter: true, Reveal: transfer}
		p.Instances[2].Transform = column
		p.Views[0].Lens.Cut = true
		s.traced(gfx.TracedFull, 1)
		p.Views[0].Lens.Cut = false
		s.settle(40)
		p.Instances[2].Transform = offscreen
		for j := range result {
			frame := s.settle(1)
			view := &s.r.views[0]
			raw := make([]byte, 16*int(view.bw)*h)
			if err := s.r.dev.(gfx.BufferReader).ReadBuffer(view.path.tiles[0].buf, pathPixelsAt, raw); err != nil {
				t.Fatal(err)
			}
			var count [2]int
			added, saved := 0, 0
			for i, c := range frame {
				x, y := i%w, i/w
				tag := halfValue(raw[16*(y*int(view.bw)+x)+14:])
				if tag > 0 {
					added++
				} else if tag < 0 {
					saved++
				}
				region := 1
				if x >= 14 && x <= 30 {
					region = 0
				} else if x < 37 {
					continue
				}
				d := c.Sub(want[i])
				result[j][region] += float64(d.LenSqr())
				count[region]++
			}
			for k, n := range count {
				result[j][k] = math.Sqrt(result[j][k] / float64(n))
			}
			t.Logf("transfer %v, frame %d doubled/held %d/%d, exposed and rest RMS %.5f %.5f", transfer, j+1, added, saved, result[j][0], result[j][1])
			if added != saved || transfer && added < 600 || !transfer && added != 0 {
				t.Error("path balance or allocation", added, saved)
			}
		}
		return result
	}
	baseline, reveal := run(false), run(true)
	var a, b [2]float64
	for i := range baseline {
		for k := range a {
			a[k] += baseline[i][k]
			b[k] += reveal[i][k]
		}
	}
	t.Logf("five-frame RMS ratios exposed %.4f elsewhere %.4f", b[0]/a[0], b[1]/a[1])
	if !(b[0] < .88*a[0] && b[1] < 1.12*a[1]) {
		t.Fatal("poor redistribution")
	}
}
