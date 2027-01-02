package bake_test

import (
	"bytes"
	"context"
	"encoding/binary"
	"fmt"
	"math"
	"testing"

	"github.com/trogonengine/trogon/content/assets/bake"
	"github.com/trogonengine/trogon/content/assets/bake/glbtest"
	"github.com/trogonengine/trogon/foundation/core/contracts/assets"
)

// gridGLB is a wavy n x n grid of quads: 2n² triangles in one primitive.
func gridGLB(n int) []byte {
	le := binary.LittleEndian
	var bin bytes.Buffer
	for j := 0; j <= n; j++ {
		for i := 0; i <= n; i++ {
			x, z := float64(i)/float64(n)*4-2, float64(j)/float64(n)*4-2
			y := 0.3 * math.Sin(2*x) * math.Cos(3*z)
			for _, f := range []float64{x, y, z} {
				_ = binary.Write(&bin, le, float32(f))
			}
		}
	}
	posBytes := bin.Len()
	// Smooth normals, so the vertices are shared (a mesh without normals
	// is flat-shaded: every corner its own vertex, nothing to simplify).
	for j := 0; j <= n; j++ {
		for i := 0; i <= n; i++ {
			x, z := float64(i)/float64(n)*4-2, float64(j)/float64(n)*4-2
			dx, dz := 0.6*math.Cos(2*x)*math.Cos(3*z), -0.9*math.Sin(2*x)*math.Sin(3*z)
			l := math.Sqrt(dx*dx + 1 + dz*dz)
			for _, f := range []float64{-dx / l, 1 / l, -dz / l} {
				_ = binary.Write(&bin, le, float32(f))
			}
		}
	}
	nrmBytes := bin.Len() - posBytes
	row := uint32(n + 1)
	for j := range uint32(n) {
		for i := range uint32(n) {
			a, b := j*row+i, (j+1)*row+i
			for _, v := range []uint32{a, b, a + 1, a + 1, b, b + 1} {
				_ = binary.Write(&bin, le, v)
			}
		}
	}
	verts, idx := (n+1)*(n+1), 6*n*n
	js := fmt.Sprintf(`{"asset":{"version":"2.0"},"scene":0,"scenes":[{"nodes":[0]}],"nodes":[{"mesh":0}],
"meshes":[{"name":"grid","primitives":[{"attributes":{"POSITION":0,"NORMAL":2},"indices":1}]}],
"buffers":[{"byteLength":%d}],
"bufferViews":[{"buffer":0,"byteLength":%d},{"buffer":0,"byteOffset":%d,"byteLength":%d},{"buffer":0,"byteOffset":%d,"byteLength":%d}],
"accessors":[{"bufferView":0,"componentType":5126,"count":%d,"type":"VEC3","min":[-2,-0.3,-2],"max":[2,0.3,2]},
{"bufferView":1,"componentType":5125,"count":%d,"type":"SCALAR"},
{"bufferView":2,"componentType":5126,"count":%d,"type":"VEC3"}]}`,
		bin.Len(), posBytes, posBytes+nrmBytes, bin.Len()-posBytes-nrmBytes, posBytes, nrmBytes, verts, idx, verts)
	return glbtest.GLB([]byte(js), bin.Bytes())
}

func TestGLTFBakesLODs(t *testing.T) {
	src := gridGLB(48) // 4608 triangles
	in, err := importBytes(t, "models/grid.glb", src, nil)
	if err != nil {
		t.Fatal(err)
	}
	mesh := decoded(t, in)["mesh/0"].(*assets.Mesh)
	if len(mesh.LODs) < 2 || len(mesh.Meshlets) == 0 {
		t.Fatalf("%d LODs and %d meshlets, want a chain with meshlets", len(mesh.LODs), len(mesh.Meshlets))
	}
	prev, prevErr := mesh.IndexCount(), float32(0)
	for k, l := range mesh.LODs {
		n := len(l.Indices) / mesh.IndexFormat.Size()
		if n >= prev || l.Error < prevErr || len(l.Meshlets) == 0 {
			t.Errorf("LOD %d: %d indices (last %d), error %v (last %v), %d meshlets", k+1, n, prev, l.Error, prevErr, len(l.Meshlets))
		}
		prev, prevErr = n, l.Error
	}
	// The meshlets cover level 0 exactly once.
	var covered uint32
	for _, m := range mesh.Meshlets {
		covered += m.IndexCount
	}
	if int(covered) != mesh.IndexCount() {
		t.Errorf("meshlets cover %d of %d indices", covered, mesh.IndexCount())
	}
	d, err := mesh.MeshData()
	if err != nil || len(d.LODs) != len(mesh.LODs) {
		t.Fatalf("MeshData: %d LODs, %v", len(d.LODs), err)
	}

	// no_lod turns it off; a small mesh has none.
	off := bake.NewImportContext("models/grid.glb", testGUID, src, []byte(`{"no_lod":true}`), assets.Limits{}, nil)
	if err := (bake.GLTFImporter{}).Import(context.Background(), off); err != nil {
		t.Fatal(err)
	}
	bake.CheckListing(t, bake.GLTFImporter{}, off)
	if m := decoded(t, off)["mesh/0"].(*assets.Mesh); len(m.LODs) != 0 || len(m.Meshlets) != 0 {
		t.Errorf("no_lod: %d LODs, %d meshlets", len(m.LODs), len(m.Meshlets))
	}
	small, err := importBytes(t, "models/grid.glb", gridGLB(8), nil)
	if err != nil {
		t.Fatal(err)
	}
	if m := decoded(t, small)["mesh/0"].(*assets.Mesh); len(m.LODs) != 0 {
		t.Errorf("a 128-triangle mesh got %d LODs", len(m.LODs))
	}
}
