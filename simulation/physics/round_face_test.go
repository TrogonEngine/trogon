package physics_test

import (
	"encoding/binary"
	"math"
	"testing"
	"uuid"

	"github.com/trogonengine/trogon/foundation/core/contracts/assets"
	"github.com/trogonengine/trogon/foundation/core/contracts/physics"
	physicsplugin "github.com/trogonengine/trogon/simulation/physics"
)

// ring is a circle of n points at the height y.
func ring(n int, r, y float32) (p []vec3) {
	for i := range n {
		s, c := math.Sincos(2 * math.Pi * float64(i) / float64(n))
		p = append(p, vec3{r * float32(c), y, r * float32(s)})
	}
	return p
}

// cloud is a mesh with a corner at each point, for the hull of them.
func cloud(pts []vec3) *assets.Mesh {
	m := &assets.Mesh{Layout: assets.AttrPosition, IndexFormat: assets.Index32, VertexCount: uint32(len(pts))}
	for i, p := range pts {
		for _, x := range p {
			m.Vertices = binary.LittleEndian.AppendUint32(m.Vertices, math.Float32bits(x))
		}
		for k := range 3 {
			m.Indices = binary.LittleEndian.AppendUint32(m.Indices, uint32((i+k)%len(pts)))
		}
	}
	return m
}

// A hull stands on a round face, however many corners it has.
func TestHullStandsOnRoundFace(t *testing.T) {
	g := uuid.UUID{0x71}
	for _, n := range []int{16, 20, 24, 32, 48} {
		for name, pts := range map[string][]vec3{
			"cone":     append(ring(n, .5, 0), vec3{0, 1, 0}),
			"cylinder": append(ring(n, .5, 0), ring(n, .5, 1)...),
			"bucket":   append(ring(n, .5, 0), ring(n, .3, .8)...),
		} {
			for _, floor := range []string{"box", "mesh", "ground"} {
				sc := newScene(t, physicsplugin.NewMeshes(map[uuid.UUID]*assets.Mesh{g: cloud(pts), flatMesh: quad(20)}))
				switch floor {
				case "box":
					sc.floor()
				case "mesh":
					c := hullOf(flatMesh)
					c.Shape = physics.ShapeMesh
					sc.solid(1, vec3{}, ident(), c)
				case "ground":
					sc.ground(0, ground(-8, -8, 1, 17, 17, flat))
				}
				e := sc.body(2, vec3{0, .01, 0}, ident(), hullOf(g), nil)
				sc.tick(200)
				sc.noneRefused()
				if up := sc.xf(e).Rotation.Rotate(vec3{0, 1, 0}); up[1] < .999 || !near(sc.pos(e)[1], 0, .02) {
					t.Errorf("%s of %d sides on a %s: up %v at %v", name, n, floor, up, sc.pos(e))
				}
			}
		}
	}
}
