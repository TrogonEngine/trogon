package surfaces

import (
	"testing"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
)

// The green channel is the lean against V, as in glTF and in imported scans.
func TestFinishNormalsLeanUphill(t *testing.T) {
	const n = 256
	for _, kind := range []Finish{Cobble, Clay, Timber, Slate, Plaster, Linen} {
		s, err := Generate(kind, n)
		if err != nil {
			t.Fatal(err)
		}
		right, wrong := 0, 0
		at := func(x, y int) int { return 4 * ((y+n)%n*n + (x+n)%n) }
		for y := range n {
			for x := range n {
				h, normal := s.Packed.Mips[0], s.Normal.Mips[0][at(x, y):]
				rise := mgl32.Vec2{float32(h[at(x+1, y)]) - float32(h[at(x-1, y)]), float32(h[at(x, y-1)]) - float32(h[at(x, y+1)])}
				for k, r := range rise {
					// The surface leans away from the higher side.
					if lean := float32(normal[k]) - 127.5; mgl32.Abs(r) > 12 && r*lean < 0 {
						right++
					} else if mgl32.Abs(r) > 12 {
						wrong++
					}
				}
			}
		}
		if wrong > 0 || right < 100 {
			t.Errorf("%s: %d slopes lean the right way, %d the other", kind, right, wrong)
		}
	}
}

// Every mesh of the package has its bitangent against V, as the maps need.
func TestBitangentsPointAgainstV(t *testing.T) {
	block, tube := &gfx.MeshData{Format: gfx.MeshPosNormalUVTangent}, &gfx.MeshData{Format: gfx.MeshPosNormalUVTangent}
	if err := (RoundedBlock{Half: vec{1, 1, 1}, Radius: .1}).AppendTo(block); err != nil {
		t.Fatal(err)
	}
	if err := (Tube{Path: []vec{{}, {1, 0, 0}, {2, 1, 0}}, Radius: .5, Sides: 16}).AppendTo(tube); err != nil {
		t.Fatal(err)
	}
	stones, err := Paving("stones", []Paver{{Corners: [4]uv{{0, 0}, {0, 1}, {1, 1}, {1, 0}}, Rise: .1, Bevel: .1, Color: vec{1, 1, 1}}})
	if err != nil {
		t.Fatal(err)
	}
	for name, m := range map[string]*gfx.MeshData{"block": block, "tube": tube, "paving": stones} {
		stride := m.Format.Floats()
		for i := 0; i < len(m.Indices); i += 3 {
			at := func(k int) []float32 { return m.Vertices[int(m.Indices[i+k])*stride:] }
			a, b, c := at(0), at(1), at(2)
			e1, e2 := vec(b[:3]).Sub(vec(a[:3])), vec(c[:3]).Sub(vec(a[:3]))
			d1, d2 := uv(b[6:8]).Sub(uv(a[6:8])), uv(c[6:8]).Sub(uv(a[6:8]))
			det := cross(d1, d2)
			if mgl32.Abs(det) < 1e-9 {
				continue
			}
			down := e2.Mul(d1[0]).Sub(e1.Mul(d2[0])).Mul(1 / det) // along V
			if vec(a[3:6]).Cross(vec(a[8:11])).Mul(a[11]).Dot(down) >= 0 {
				t.Fatalf("%s: the bitangent of triangle %d points along V", name, i/3)
			}
		}
	}
}
