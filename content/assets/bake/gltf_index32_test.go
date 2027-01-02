package bake_test

import (
	"math"
	"testing"

	"github.com/trogonengine/trogon/content/assets/bake/glbtest"
	"github.com/trogonengine/trogon/foundation/core/contracts/assets"
)

// TestImportPast16BitIndices bakes a mesh of more than 65,535 vertices
// (§15.12 hard limits): it takes the 32-bit index path, keeps every vertex
// and index, decodes again, and converts for the renderer with the large
// indices intact. cmd/headless draws the same mesh on the software
// backend.
func TestImportPast16BitIndices(t *testing.T) {
	const n = 130 // 130² quads of 4 vertices: 67,600
	in, err := importBytes(t, "models/grid.glb", glbtest.Grid(n), nil)
	if err != nil {
		t.Fatal(err)
	}
	if w := in.Warnings(); len(w) != 0 {
		t.Errorf("warnings: %q", w)
	}
	m, ok := decoded(t, in)["mesh/0"].(*assets.Mesh)
	if !ok {
		t.Fatal("no mesh/0 output")
	}
	if m.VertexCount != 4*n*n || m.VertexCount <= math.MaxUint16 {
		t.Fatalf("%d vertices, want %d", m.VertexCount, 4*n*n)
	}
	if m.IndexFormat != assets.Index32 || m.IndexCount() != 6*n*n {
		t.Fatalf("index format %v with %d indices, want Index32 with %d", m.IndexFormat, m.IndexCount(), 6*n*n)
	}
	var top uint32
	for i := range m.IndexCount() {
		top = max(top, m.Index(i))
	}
	if top != m.VertexCount-1 {
		t.Fatalf("largest index %d, want %d: vertices past 65,535 are not used", top, m.VertexCount-1)
	}
	if err := m.Validate(assets.DefaultLimits()); err != nil {
		t.Fatal(err)
	}
	for _, l := range m.LODs {
		if len(l.Indices)%4 != 0 {
			t.Fatalf("an LOD's index bytes (%d) are not 32-bit indices", len(l.Indices))
		}
	}
	d, err := m.MeshData()
	if err != nil {
		t.Fatal(err)
	}
	if len(d.Vertices) != int(m.VertexCount)*12 || len(d.Indices) != m.IndexCount() {
		t.Fatalf("renderer data: %d floats, %d indices", len(d.Vertices), len(d.Indices))
	}
	over := 0
	for i, x := range d.Indices {
		if x != m.Index(i) {
			t.Fatalf("index %d is %d for the renderer, %d baked", i, x, m.Index(i))
		}
		if x > math.MaxUint16 {
			over++
		}
	}
	// 2,064 vertices lie past 65,535: 516 quads, 3,096 indices before any
	// reordering of the vertices.
	if want := 6 * (int(m.VertexCount) - (math.MaxUint16 + 1)) / 4; over < want/2 {
		t.Fatalf("%d indices past 65,535 for the renderer, want about %d", over, want)
	}
}
