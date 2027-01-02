package physics_test

import (
	"testing"

	"github.com/trogonengine/trogon/foundation/core/contracts/physics"
	physicsplugin "github.com/trogonengine/trogon/simulation/physics"
)

// A cube that falls past a ledge with a gap between them is not touched:
// it gets no spin and no push.
func TestFallsPastALedge(t *testing.T) {
	var pts []vec3
	for k := range 8 {
		pts = append(pts, vec3{float32(k&1) - .5, float32(k>>1&1) - .5, float32(k>>2&1) - .5})
	}
	proxy, err := physicsplugin.NewConvexHull(pts)
	if err != nil {
		t.Fatal(err)
	}
	mesh := hullOf(cubeMesh)
	mesh.Shape = physics.ShapeMesh
	for _, kind := range []string{"box", "hull", "mesh", "compound"} {
		for _, gap := range []float32{.005, .02, .08} {
			for k := range 12 {
				sc := hullScene(t)
				mover, ledge := cube(.5), cube(.5)
				switch kind {
				case "hull":
					mover, ledge = hullOf(cubeMesh), hullOf(cubeMesh)
				case "mesh":
					ledge = mesh
				case "compound":
					parts := physicsplugin.Compound{{Hull: proxy}}
					mover, ledge = sc.compound(2, parts), sc.compound(1, parts)
				}
				sc.solid(1, vec3{}, ident(), ledge)
				e := sc.body(2, vec3{1 + gap, 2 + .037*float32(k), 0}, ident(), mover, nil)
				sc.tick(60)
				if w, x := sc.rigid(e).AngularVelocity.Len(), sc.pos(e)[0]; w > .01 || !near(x, 1+gap, 1e-3) {
					t.Errorf("%s, gap %v, fall %d: spin %v rad/s, pushed %v m", kind, gap, k, w, x-1-gap)
					break
				}
			}
		}
	}
}
