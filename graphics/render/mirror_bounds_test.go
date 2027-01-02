package render

import (
	"testing"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
)

func TestMirrorBoundsWaterline(t *testing.T) {
	f := gpuFrame{View: mgl32.LookAtV(mgl32.Vec3{0, 2, 0}, mgl32.Vec3{0, 0, -6}, mgl32.Vec3{0, 1, 0}), Proj: gfx.PerspectiveReverseZ(1, 2, .1), CameraPos: mgl32.Vec4{0, 2, 0, 0}}
	reflectCamera(&f, 0, 512)
	frustum := cameraFrustum(f.ViewProj, false)
	m := mesh{half: mgl32.Vec3{1, 1, 1}}
	test := func(name string, transform mgl32.Mat4, want bool) {
		t.Helper()
		if got := frustum.seesBox(casterBox(&transform, &m)); got != want {
			t.Errorf("%s: got %t, want %t", name, got, want)
		}
	}
	// The enclosing sphere of this wide, flat dock intersects the frustum
	// even when the entire deck lies below the water.
	dock := mgl32.Translate3D(0, -.5, -7).Mul4(mgl32.Scale3D(24, .1, 2))
	test("submerged", dock, false)
	dock[13] = -.1
	test("touching", dock, true)
	dock[13] = -.5
	dock[1] = .55
	test("sheared", dock, true)
	dock[12] = 50
	test("beyond side", dock, false)
}
