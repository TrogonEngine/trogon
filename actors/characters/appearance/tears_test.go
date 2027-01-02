package appearance

import (
	"math"
	"testing"

	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
)

func TestWetEyeBlink(t *testing.T) {
	const radius = .012
	const cols = 96
	last := math.Inf(1)
	clearance := math.Inf(1)
	vertex := func(m *gfx.MeshData, i int) vec {
		j := i * gfx.MeshFullVertexFloats
		return vec(m.Vertices[j : j+3])
	}
	for frame := 0; frame <= 20; frame++ {
		eye, err := BuildWetEye(radius, 48, float32(frame)/20)
		if err != nil {
			t.Fatal(err)
		}
		area := 0.0
		for _, mesh := range []*gfx.MeshData{&eye.Lids, &eye.Film, &eye.Meniscus} {
			for i := 0; i < len(mesh.Indices); i += 3 {
				p := vertex(mesh, int(mesh.Indices[i]))
				q := vertex(mesh, int(mesh.Indices[i+1]))
				r := vertex(mesh, int(mesh.Indices[i+2]))
				n := q.Sub(p).Cross(r.Sub(p))
				if !(n[2] > 0) {
					t.Fatalf("frame %d, %s triangle %d folded", frame, mesh.Label, i/3)
				}
				if mesh != &eye.Lids {
					area += float64(n[2]) * .5
				}
				for _, v := range []vec{p.Add(q).Add(r).Mul(1.0 / 3), p.Add(r).Mul(.5), q.Add(r).Mul(.5), q.Add(p).Mul(.5)} {
					gap := float64(v[2]) - radius*eyeFront(float64(v[0])/radius, float64(v[1])/radius)
					clearance = min(clearance, gap)
					if !(gap > 0) {
						t.Fatalf("frame %d %s triangle %d entered the eye %v", frame, mesh.Label, i/3, gap)
					}
				}
			}
			for j := 0; j < len(mesh.Vertices); j += gfx.MeshFullVertexFloats {
				n := vec(mesh.Vertices[j+3 : j+6])
				if !(n[2] > 0 && math.Abs(float64(n.LenSqr())-1) < .001) {
					t.Fatal("bad normal", frame, mesh.Label, n)
				}
			}
		}
		if !(area < last && (area == 0) == (frame == 20)) {
			t.Fatal("aperture", frame, area, last)
		}
		last = area
		for x := 0; x <= cols; x++ {
			at := func(m *gfx.MeshData, y int) vec { return vertex(m, y*(cols+1)+x) }
			seam := func(a, b vec) {
				if a.Sub(b).Len() > 1e-8 {
					t.Fatalf("open seam frame %d at %d: %v vs %v", frame, x, a, b)
				}
			}
			if frame == 20 {
				seam(at(&eye.Lids, 64), at(&eye.Lids, 65))
				continue
			}
			seam(at(&eye.Lids, 64), at(&eye.Meniscus, 0))
			seam(at(&eye.Meniscus, 8), at(&eye.Film, 0))
			seam(at(&eye.Film, 40), at(&eye.Meniscus, 9))
			seam(at(&eye.Meniscus, 17), at(&eye.Lids, 65))
		}
	}
	t.Logf("minimum clearance %.2f micrometres", clearance*1e6)
	for _, b := range []float32{float32(math.NaN()), -.01, 1.1} {
		if _, err := BuildWetEye(radius, 48, b); err == nil {
			t.Fatal("accepted blink", b)
		}
	}
}
