package render

import (
	"math"
	"testing"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
)

// The open roof and two missing walls let an isometric camera see
// the same room at two distances, including the metal and emissive props.
func TestPathOrthographic(t *testing.T) {
	const size = 80
	s := newIndirectStage(t, size, size, Config{NoBackgroundPrewarm: true, AntiAliasing: AAOff})
	pathRoom(s)
	p := s.p
	a := p.Instances
	p.Instances = []gfx.Instance{a[0], a[2], a[4], a[6], a[7], a[8]}
	v := &p.Views[0]
	v.Proj = orthoReverseZ(4.6, 4.6, .05, 100)
	v.Proj[12], v.Proj[13] = .0625, -.0375
	center := mgl32.Vec3{0, 0, -3}
	look := func(distance float32) {
		v.View = mgl32.LookAtV(center.Add(mgl32.Vec3{distance, distance, distance}), center, mgl32.Vec3{0, 1, 0})
	}
	look(7)
	p.Environment.LightTracing = gfx.LightTracing{Mode: gfx.TracedFull, Bounces: 4, History: 512}
	near := s.traced(gfx.TracedFull, 192)
	look(28)
	far := s.settle(192)
	if s.r.views[0].path.header[5*4] == 0 {
		t.Fatal("lost history while moving along the viewing axis")
	}
	p.Environment.LightTracing = gfx.LightTracing{}
	ref, err := s.r.TraceReference(t.Context(), p, ReferenceSettings{Scene: true, Centred: true, Samples: 256, Bounces: 5, Seed: 41})
	if err != nil {
		t.Fatal(err)
	}
	want := make([]mgl32.Vec3, len(ref.Pixels))
	var count int
	var errorPx float32
	// Independently reconstruct the world-space spacing of pixel
	// centres in the two axes of the image, independent of surface z.
	for i, px := range ref.Pixels {
		want[i] = px.Beauty()
		if px.Depth <= 0 {
			continue
		}
		count++
		q := v.View.Mul4x1(px.Position.Vec4(1))
		x := (q[0]/4.6+v.Proj[12]+1)*size/2 - .5
		y := (1-v.Proj[13]-q[1]/4.6)*size/2 - .5
		errorPx = max(errorPx, mgl32.Abs(x-float32(i%size)), mgl32.Abs(y-float32(i/size)))
	}
	d, _, _ := blockError(near, far, size, size, 4)
	n, _, _ := blockError(near, want, size, size, 4)
	f, _, _ := blockError(far, want, size, size, 4)
	t.Logf("occupied %d, max projection error %.5f px, near/far %.5f, vs reference %.5f / %.5f", count, errorPx, d, n, f)
	if count < 1000 || !(errorPx < .002) || math.IsNaN(d+n+f) || d > .04 || n > .07 || f > .07 {
		t.Fatal("orthographic geometry or light changed")
	}
	for _, c := range []ReferenceSettings{{ThinLens: true}, {Panorama: true}} {
		c.Samples, c.Bounces = 1, 1
		if _, err := s.r.TraceReference(t.Context(), p, c); err == nil {
			t.Error("incompatible camera accepted")
		}
	}
}
