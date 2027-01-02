package meshshader

import (
	"math"
	"math/rand/v2"
	"testing"

	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
)

func TestPackedSubmeshes(t *testing.T) {
	m := triangles(110)
	rng := rand.New(rand.NewPCG(33, 181))
	for i := range len(m.Indices) {
		v := m.Vertices[i*m.Format.Floats():]
		for axis := range 3 {
			v[axis] = (rng.Float32() - .5) * 1e6
		}
	}
	// 63 distinct vertices, then a triangle that needs two more slots.
	m.Indices[63] = 0
	for i := 66; i < 300; i++ {
		m.Indices[i] = uint32(i % 5)
	}
	m.Submeshes = []gfx.IndexRange{{Count: 300}, {First: 300, Count: 30}}
	words, parts, err := pack([]uint32{99, 98}, m)
	if err != nil {
		t.Fatal(err)
	}
	if len(parts) != 2 {
		t.Fatal("lost submesh")
	}
	for i, p := range parts {
		idx := m.Indices[m.Submeshes[i].First:][:m.Submeshes[i].Count]
		for group := range p.groups {
			r := words[p.clusters+group*clusterWords:]
			if r[0] == 0 || r[0] > 64 || r[1] == 0 || r[1] > 64 {
				t.Fatal("invalid workgroup", r[:2])
			}
			radius := float64(math.Float32frombits(r[133]))
			for _, tri := range r[66 : 66+r[1]] {
				for k := range 3 {
					id := (tri >> uint(k*8)) & 255
					if id >= r[0] || len(idx) == 0 || r[2+id] != idx[0] {
						t.Fatal("changed index order or split a triangle", group, id, idx)
					}
					var d2 float64
					for axis := range 3 {
						d := float64(m.Vertices[int(idx[0])*m.Format.Floats()+axis]) - float64(math.Float32frombits(r[130+axis]))
						d2 += d * d
					}
					if math.Sqrt(d2) > radius {
						t.Fatal("sphere omitted a vertex")
					}
					idx = idx[1:]
				}
			}
		}
		if len(idx) != 0 {
			t.Fatalf("missing %d indices", len(idx))
		}
	}
}

func BenchmarkPackPreview(b *testing.B) {
	m := triangles(4096)
	b.ReportAllocs()
	for b.Loop() {
		if _, _, err := pack(nil, m); err != nil {
			b.Fatal(err)
		}
	}
}
