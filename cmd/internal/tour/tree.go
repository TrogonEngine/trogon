package tour

import (
	"fmt"
	"math"

	"github.com/go-gl/mathgl/mgl32"

	"github.com/trogonengine/trogon/foundation/core/contracts/assets"
	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
	"github.com/trogonengine/trogon/graphics/render/scene/shapes"
)

// The assets of the tree.
const (
	treeMesh = iota
	treeBark
	treeLeaves
)

func treeAsset(n int) assets.GUID {
	return assets.MustParseGUID(fmt.Sprintf("0193a000-0000-7000-8000-%012x", 0x3800+n))
}

// Assets are the baked assets that the game draws with: the basic
// shapes and a tree.
func Assets() [][]byte {
	paint := func(n int, name string, color [4]float32) []byte {
		m := assets.DefaultMaterial()
		m.Name, m.BaseColor, m.Metallic, m.Roughness = name, color, 0, .9
		m.Features = m.DerivedFeatures()
		return assets.EncodeMaterial(treeAsset(n), &m)
	}
	return append(shapes.Assets(), assets.EncodeMesh(treeAsset(treeMesh), tree()),
		paint(treeBark, "bark", [4]float32{.13, .075, .04, 1}),
		paint(treeLeaves, "leaves", [4]float32{.045, .15, .03, 1}))
}

// tree is a trunk that people walk around and a crown over their heads, four
// metres high.
func tree() *assets.Mesh {
	out := &gfx.MeshData{Label: "tree"}
	const sides = 9
	for i := range sides + 1 { // the trunk, with a foot in the ground of a slope
		sin, cos := math.Sincos(2 * math.Pi * float64(i) / sides)
		n := mgl32.Vec3{float32(cos), .05, float32(sin)}.Normalize()
		for _, ring := range [2][2]float32{{-.6, .24}, {2.6, .12}} {
			out.Vertices = append(out.Vertices, float32(cos)*ring[1], ring[0], float32(sin)*ring[1], n[0], n[1], n[2])
		}
		if a := uint32(2 * i); i < sides {
			out.Indices = append(out.Indices, a, a+1, a+2, a+2, a+1, a+3)
		}
	}
	bark := uint32(len(out.Indices))
	ball := shapes.SphereMesh(8, 12)
	for _, b := range []struct{ at, size mgl32.Vec3 }{
		{mgl32.Vec3{0, 3.0, 0}, mgl32.Vec3{1.15, .95, 1.1}},
		{mgl32.Vec3{.55, 2.65, .35}, mgl32.Vec3{.75, .6, .7}},
		{mgl32.Vec3{-.5, 2.75, -.4}, mgl32.Vec3{.8, .65, .75}},
		{mgl32.Vec3{-.1, 3.65, .1}, mgl32.Vec3{.7, .6, .7}},
	} {
		first := uint32(len(out.Vertices) / gfx.MeshVertexFloats)
		for v := ball.Vertices; len(v) > 0; v = v[gfx.MeshVertexFloats:] {
			n := mgl32.Vec3{v[3] / b.size[0], v[4] / b.size[1], v[5] / b.size[2]}.Normalize()
			out.Vertices = append(out.Vertices, b.at[0]+v[0]*b.size[0], b.at[1]+v[1]*b.size[1], b.at[2]+v[2]*b.size[2], n[0], n[1], n[2])
		}
		for _, i := range ball.Indices {
			out.Indices = append(out.Indices, first+i)
		}
	}
	m := shapes.MeshAsset(out)
	all := m.Submeshes[0]
	m.Submeshes = []assets.Submesh{
		{IndexCount: bark, Bounds: all.Bounds},
		{FirstIndex: bark, IndexCount: all.IndexCount - bark, Material: 1, Bounds: all.Bounds},
	}
	m.Materials = []assets.GUID{treeAsset(treeBark), treeAsset(treeLeaves)}
	return m
}
