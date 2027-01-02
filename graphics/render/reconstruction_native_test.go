//go:build !nullbackend

package render

import (
	"math"
	"os"
	"testing"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
	"github.com/trogonengine/trogon/graphics/render/scene/shapes"
)

func TestStackedDLSSD(t *testing.T) {
	path := os.Getenv("TROGON_DLSSD")
	if testing.Short() || path == "" {
		t.Skip("set TROGON_DLSSD to a trusted bridge")
	}
	const w, h = 640, 384
	s := newStage(t, w, h, Config{AntiAliasing: AATemporal, ResolutionScale: .5, NoBackgroundPrewarm: true})
	p := s.p
	if err := s.r.SetDLSSRayReconstruction(path); err != nil {
		t.Fatal(err)
	}
	p.Environment.RayTracing = true
	p.Elapsed = 1. / 60
	white := mgl32.Vec4{1, 1, 1, 1}
	cube := s.mesh(shapes.CubeMesh())
	box := func(id uint64, col mgl32.Vec4, z, r float32) gfx.Instance {
		d := gfx.MaterialDesc{Params: gfx.MaterialParams{BaseColor: col, Roughness: .28, Emissive: col.Vec3()}}
		if col[3] < 1 {
			d.Alpha = gfx.AlphaBlend
		}
		mat, err := s.r.CreateMaterial(&d)
		if err != nil {
			t.Fatal(err)
		}
		return gfx.Instance{MotionID: id, Mesh: cube, Material: mat, Color: white, Transform: mgl32.Translate3D(0, 0, z).Mul4(mgl32.Scale3D(r, r, .006))}
	}
	p.Instances = []gfx.Instance{
		box(1, mgl32.Vec4{1, .02, .02, 1}, -4, 4),
		box(2, mgl32.Vec4{.01, 1, .01, .5}, -3, .56),
		box(3, mgl32.Vec4{.01, .01, 1, .5}, -2, .31),
	}
	// The patch stays inside the overlap or outside both panes at
	// measurement time. Use the settled presentation of each as its own reference.
	patch := func(x float32) mgl32.Vec3 {
		p.Frame++
		p.Instances[1].Transform[12] = x
		p.Instances[2].Transform[12] = -x * .78
		frame := s.draw()
		var avg mgl32.Vec3
		for y := h/2 - 12; y < h/2+12; y++ {
			for u := w/2 - 12; u < w/2+12; u++ {
				c := frame.NRGBAAt(u, y)
				avg = avg.Add(mgl32.Vec3{float32(c.R), float32(c.G), float32(c.B)})
			}
		}
		return avg.Mul(1. / 576)
	}
	settle := func(x float32) mgl32.Vec3 {
		for range 8 {
			patch(x)
		}
		return patch(x)
	}
	empty := settle(-1)
	both := settle(0)
	view := s.r.fidelity.views[0]
	guide := readGuide(t, s.r, view.images[4], view.f.Width, view.f.Height)[w*h/8+w/4]
	if guide[0] < .21 || guide[1] < .21 || guide[2] < .45 || empty.Sub(both).Len() < 60 {
		t.Fatal("missing overlap", guide, empty, both)
	}
	var uncovered, covered float32
	for i := range 4 {
		dir := float32(math.Copysign(1, float64(2*(i%2)-1)))
		patch(.26 * dir)
		uncovered = max(uncovered, patch(dir).Sub(empty).Len())
		patch(.67 * dir)
		covered = max(covered, patch(0).Sub(both).Len())
	}
	t.Logf("DLSSD overlap guide %.4f, settled RGB %.2f -> %.2f, peak first-frame RGB residual clear %.2f overlap %.2f", guide, empty, both, uncovered, covered)
	if uncovered > empty.Sub(both).Len()*.4 || covered > empty.Sub(both).Len()*.4 {
		t.Fatal("persistent trail")
	}
}
