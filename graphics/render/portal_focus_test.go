package render

import (
	"math"
	"testing"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
	"github.com/trogonengine/trogon/graphics/render/scene/shapes"
)

func TestPortalRackFocus(t *testing.T) {
	const n = 256
	s := newStage(t, n, n, Config{AntiAliasing: AAOff, NoBackgroundPrewarm: true})
	p := s.p
	v := &p.Views[0]
	v.Proj = gfx.PerspectiveReverseZ(.8, 1, .05)
	p.Environment.Intensity = .00001
	p.Portals = []gfx.Portal{{
		Transform: mgl32.Translate3D(0, 0, -1), Size: mgl32.Vec2{.47, .8},
		Exit: mgl32.Translate3D(30, 0, 0).Mul4(mgl32.HomogRotate3DY(math.Pi)), Depth: 2,
	}}
	pixels := [3]int{42, 114, 171}
	distances := [3]float32{1, 2, 5}
	for j, z := range distances {
		x := float32(2*pixels[j]-n) / n * z / v.Proj[0]
		at := mgl32.Vec3{x, 0, -z}
		if j != 0 {
			at[0] += 30
			at[2] += 1
		}
		mat := matte(0)
		mat.Emissive[j] = 1
		s.put(shapes.CubeMesh(), mat, at, mgl32.Vec3{2 * z / n / v.Proj[0], .3 * z, .0001})
	}
	// Use the same stripes without a doorway to account for pixel
	// coverage and the half-resolution gather at a silhouette.
	diameter := func(px []mgl32.Vec3, j, at int) float64 {
		var mass, moment float64
		for y := n/2 - 15; y < n/2+15; y++ {
			for x := at - 12; x < at+12; x++ {
				w := float64(px[y*n+x][j])
				mass += w
				moment += w * math.Pow(float64(x-at)+.5, 2)
			}
		}
		if !(mass > 5) {
			t.Fatal("missing stripe", j)
		}
		return 4 * math.Sqrt(moment/mass)
	}
	doors := p.Portals
	for focus, z := range distances {
		v.Lens = gfx.Lens{FStop: .10, FocusDistance: z}
		p.Portals = nil
		remote := p.Instances
		p.Instances = append([]gfx.Instance(nil), remote...)
		for j := 1; j < 3; j++ {
			p.Instances[j].Transform[12] -= 30
			p.Instances[j].Transform[14] -= 1
		}
		control := s.settle(3)
		p.Portals, p.Instances = doors, remote
		px := s.settle(3)
		target := s.r.views[0].lens.portalDepth
		depths := make([]byte, n*n*4)
		if err := s.r.dev.ReadTextureRegion(target, n, n, depths); err != nil {
			t.Fatal(err)
		}
		for j, at := range pixels {
			depth := halfValue(depths[4*(n*n/2+at):])
			want, actual := diameter(control, j, at), diameter(px, j, at)
			t.Logf("focus %.1f m stripe %d depth %.3f m diameter %.2f px, direct %.2f", z, j, depth, actual, want)
			if !(j == 0 && depth == 0 || j != 0 && mgl32.Abs(depth-distances[j]) < .02) {
				t.Error("wrong portal distance")
			}
			if !(math.Abs(actual-want) < .3 && (j == focus && actual < 5 || j != focus && actual > 9)) {
				t.Error("incorrect blur diameter")
			}
		}
	}
	// The same image through a second doorway must still use the
	// distance from the original camera, including both intervening legs.
	p.Portals = append(p.Portals, gfx.Portal{Transform: mgl32.Translate3D(30, 0, -.5), Exit: mgl32.Translate3D(30, 0, -.5).Mul4(mgl32.HomogRotate3DY(math.Pi)), Size: mgl32.Vec2{1, 1}, Depth: 2})
	s.settle(3)
	depths := make([]byte, n*n*4)
	if err := s.r.dev.ReadTextureRegion(s.r.views[0].lens.portalDepth, n, n, depths); err != nil {
		t.Fatal(err)
	}
	if z := halfValue(depths[4*(n*n/2+pixels[2]):]); mgl32.Abs(z-5) > .02 {
		t.Fatal("nested distance", z)
	}
	p.Portals = nil
	s.settle(1)
	if l := s.r.views[0].lens; l.focusInput == l.portalDepth || l.portalOn {
		t.Fatal("removed aperture kept stale depth")
	}
}
