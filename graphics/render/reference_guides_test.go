package render

import (
	"encoding/binary"
	"math"
	"testing"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
	"github.com/trogonengine/trogon/graphics/render/scene/shapes"
)

// Both receivers have identical primary guides. Alternate their order in
// neighbouring pixels so slot-based matching would exchange red and green.
func TestReferencePreviewTwoReceivers(t *testing.T) {
	p := ReferencePreview{width: 4, height: 1, pixels: make([]previewPixel, 4)}
	n := referenceNoise{radius: 2, worldRadius: 1, photons: make([]photonEstimate, 4), secondary: make([]photonGuide, 4)}
	red, green := mgl32.Vec3{1, 0, 0}, mgl32.Vec3{0, 1, 0}
	a, b := photonGuide{receiver: 7, depth: 1}, photonGuide{receiver: 17, depth: 1}
	n.record(0, photonEstimate{red, 1}, a, false)
	n.record(1, photonEstimate{}, b, false)
	n.record(1, photonEstimate{}, a, true)
	n.record(2, photonEstimate{}, a, false)
	n.record(2, photonEstimate{}, b, true)
	n.record(3, photonEstimate{green, 1}, b, false)
	dst := make([]photonEstimate, 6)
	for range 6 {
		p.filterPhotons(make([]ReferencePixel, 4), n.photons, dst, &n, 1, false)
		n.photons, dst = dst, n.photons
	}
	var total mgl32.Vec3
	for i, q := range n.photons {
		total = total.Add(q.flux)
		color := red
		if n.secondary[i].receiver == b.receiver {
			color = green
		}
		if q.flux.Dot(color) <= 0 || q.flux.Cross(color).LenSqr() != 0 {
			t.Fatal("receiver leakage or broken exchange", i, q.flux)
		}
	}
	if total.Sub(red.Add(green)).Len() > 1e-6 {
		t.Fatal("flux", total)
	}
}

type countedGuides struct {
	width      int
	mixed, lit int
}

func (g *countedGuides) RestoreStrip(int, int, int, uint32, []byte) (bool, error) { return false, nil }
func (g *countedGuides) SaveStrip(_, _, rows int, _ uint32, src []byte) error {
	stride := len(src) / (rows * g.width)
	for i := range rows * g.width {
		p := src[i*stride:]
		a, b := binary.LittleEndian.Uint32(p[36*4:]), binary.LittleEndian.Uint32(p[47*4:])
		if a == 0 || b == 0 || a == b {
			continue
		}
		g.mixed++
		if binary.LittleEndian.Uint32(p[32*4:]) != 0 && binary.LittleEndian.Uint32(p[43*4:]) != 0 {
			g.lit++
		}
	}
	return nil
}

// The left half of a rough mirror is behind a clear pane. Paths through
// one pixel can see the two tiles sharing the central edge of the floor.
func TestReferenceCausticTwoReceivers(t *testing.T) {
	s := referenceCausticStage(t)
	s.p.Instances = nil
	white := mgl32.Vec4{1, 1, 1, 1}
	for i, color := range []mgl32.Vec4{{.8, 0, 0, 1}, {0, .8, 0, 1}} {
		s.put(shapes.QuadMesh(), gfx.MaterialParams{BaseColor: color, Roughness: 1}, mgl32.Vec3{0, 0, float32(i*6 - 3)}, mgl32.Vec3{6, 1, 3})
	}
	plate := gfx.MaterialParams{BaseColor: white, GlassIOR: 1, Optics: gfx.MaterialOptics{SolidGlass: true}}
	s.put(shapes.CubeMesh(), plate, mgl32.Vec3{1.6, 1.2, 0}, mgl32.Vec3{.6, .06, .65})
	s.p.Views[0].View = mgl32.LookAtV(mgl32.Vec3{0, 1, 0}, mgl32.Vec3{0, 3.5, 0}, mgl32.Vec3{0, 0, -1})
	s.put(shapes.QuadMesh(), gfx.MaterialParams{BaseColor: white, Metallic: 1, Roughness: .16}, mgl32.Vec3{0, 3.5, 0}, mgl32.Vec3{.74, 1, .74})
	s.put(shapes.QuadMesh(), gfx.MaterialParams{BaseColor: white, GlassIOR: 1}, mgl32.Vec3{-.4, 3.46, 0}, mgl32.Vec3{.4, 1, .8})
	g := &countedGuides{width: s.w}
	c := ReferenceSettings{Samples: 32, Bounces: 4, Seed: 71, ResetHistory: true, Caustics: ReferenceCaustics{Photons: 4096, Radius: .11}, DenoisePasses: 1, Strips: g}
	img := captureCaustics(t, s, c)
	c.Strips = nil
	c.DenoisePasses = 0
	raw := captureCaustics(t, s, c)
	var total, wrong, plain, leak float64
	for i, p := range img.Pixels {
		if p.Beauty() != raw.Pixels[i].Beauty() {
			t.Fatal("changed raw light", i)
		}
		x, y := i%s.w-64, i/s.w-64
		if x < -10 || x > 10 || y < -11 || y >= 11 || y >= -4 && y < 4 {
			continue
		}
		side := 0
		if y < 0 {
			side = 1
		}
		v := img.Denoised[i]
		total += float64(v[0] + v[1])
		wrong += float64(v[side])
		b := p.Beauty()
		plain += float64(b[0] + b[1])
		leak += float64(b[side])
	}
	t.Logf("mixed %d, both lit %d, opposite colour %.5f -> %.5f, edge contrast %.5f -> %.5f", g.mixed, g.lit, leak/plain, wrong/total, 1-2*leak/plain, 1-2*wrong/total)
	if g.lit < 5 || !(total > 0 && math.Abs(wrong/total-leak/plain) < .04 && wrong/total < .25) {
		t.Error("receiver bleed or missing guides")
	}
}
