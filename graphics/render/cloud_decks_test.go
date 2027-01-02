package render

import (
	"github.com/go-gl/mathgl/mgl32"
	"github.com/trogonengine/trogon/foundation/core/contracts/weather"
	"testing"
)

func TestCloudDecks(t *testing.T) {
	s := cloudStage(t)
	p := s.p
	lo := &p.Environment.CloudCover
	lo.Thickness = 2500
	lo.Resolution = weather.CloudFull
	hi := &p.Environment.UpperCloudCover
	*hi = weather.CloudCover{Base: 4400, Thickness: 3200, Scale: 1750, Size: lo.Size, Map: weather.NewCloudMap(16, 16)}
	for i := range 256 {
		if i%16 < 8 {
			copy(hi.Map.Texels[4*i:], []byte{255, 140, 255, 0})
		}
	}
	floor := p.Instances[0].Transform
	view := func(x, y float32, up bool) float32 {
		eye := mgl32.Vec3{x, y + 2, 0}
		dir := mgl32.Vec3{0, -2, .5}
		if up {
			dir = mgl32.Vec3{0, 1000, .001}
		}
		p.Instances[0].Transform = mgl32.Translate3D(0, y, 0).Mul4(floor)
		s.look(eye, eye.Add(dir))
		p.Views[0].Lens.Cut = true
		p.Frame++
		s.draw()
		rgb := s.middle()
		if up {
			return rgb[2] / max(.001, rgb[0])
		}
		return rgb[0]
	}
	baseW, baseE := view(-8000, 0, false), view(8000, 0, false)
	midW, midE := view(-8000, 4000, false), view(8000, 4000, false)
	top := view(-8000, 8000, false)
	low, above, upper, sky := view(8000, 0, true), view(8000, 4000, true), view(-8000, 4000, true), view(-8000, 8000, true)
	t.Logf("ground west/east %.3f/%.3f, between %.3f/%.3f, top %.3f. Blue/red below %.2f, between east/west %.2f/%.2f, above %.2f", baseW, baseE, midW, midE, top, low, above, upper, sky)
	if max(baseW, baseE, midW) > .55*min(midE, top) || max(low, upper) > .75*min(above, sky) {
		t.Fatal("cloud altitude or shade")
	}
	// Simultaneous displacement by distinct winds. The two banks now
	// leave a gap, and neither can shadow either original receiver.
	hi.Offset[0] = -17000
	lo.Offset[0] = 15000
	w, e := view(-8000, 0, false), view(8000, 0, false)
	t.Logf("after independent winds ground %.3f/%.3f", w, e)
	if min(w, e) < .7*top {
		t.Fatal("stale cloud shadows")
	}
	hi.Offset[0] = 0
	if view(-8000, 0, false) > .55*top || view(8000, 0, false) < .7*top {
		t.Fatal("upper motion moved lower deck")
	}
	*hi = weather.CloudCover{}
	if view(-8000, 0, false) < .7*top {
		t.Fatal("removed upper deck still visible")
	}
}
