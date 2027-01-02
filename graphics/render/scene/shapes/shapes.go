// Package shapes has basic meshes: a cube, a sphere, a flat square and a
// prism. Use a mesh directly with a renderer, or add [Assets] to an asset
// source and name a mesh by its [MeshGUID] in a scene.
package shapes

import (
	"encoding/binary"
	"fmt"
	"math"

	"github.com/go-gl/mathgl/mgl32"

	"github.com/trogonengine/trogon/foundation/core/contracts/assets"
	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
)

// Shape is a mesh that [Assets] holds under a fixed ID.
type Shape uint8

// The shapes with a fixed ID.
const (
	Cube Shape = iota
	Sphere
	Floor
)

// MeshGUID returns the asset GUID of a shape's mesh in [Assets].
func MeshGUID(s Shape) assets.GUID {
	return assets.MustParseGUID(fmt.Sprintf("0193a000-0000-7000-8000-%012x", int(s)+1))
}

// Assets returns the cube, sphere and floor as baked assets, for an asset source.
func Assets() [][]byte {
	return [][]byte{
		assets.EncodeMesh(MeshGUID(Cube), MeshAsset(CubeMesh())),
		assets.EncodeMesh(MeshGUID(Sphere), MeshAsset(SphereMesh(24, 32))),
		assets.EncodeMesh(MeshGUID(Floor), MeshAsset(QuadMesh())),
	}
}

// MeshAsset converts a position-and-normal mesh to a mesh asset with one
// submesh. It uses 16-bit indices when they fit.
func MeshAsset(m *gfx.MeshData) *assets.Mesh {
	n := len(m.Vertices) / gfx.MeshVertexFloats
	a := &assets.Mesh{Name: m.Label, Layout: assets.AttrPosition | assets.AttrNormal, VertexCount: uint32(n)}
	a.Vertices = make([]byte, 0, len(m.Vertices)*4)
	b := assets.AABB{Min: [3]float32{math.MaxFloat32, math.MaxFloat32, math.MaxFloat32},
		Max: [3]float32{-math.MaxFloat32, -math.MaxFloat32, -math.MaxFloat32}}
	for i, f := range m.Vertices {
		a.Vertices = binary.LittleEndian.AppendUint32(a.Vertices, math.Float32bits(f))
		if c := i % gfx.MeshVertexFloats; c < 3 {
			b.Min[c], b.Max[c] = min(b.Min[c], f), max(b.Max[c], f)
		}
	}
	a.IndexFormat = assets.Index32
	if n <= math.MaxUint16 {
		a.IndexFormat = assets.Index16
	}
	for _, i := range m.Indices {
		if a.IndexFormat == assets.Index16 {
			a.Indices = binary.LittleEndian.AppendUint16(a.Indices, uint16(i))
		} else {
			a.Indices = binary.LittleEndian.AppendUint32(a.Indices, i)
		}
	}
	a.Submeshes = []assets.Submesh{{IndexCount: uint32(len(m.Indices)), Bounds: b}}
	a.Materials = []assets.GUID{{}} // the zero GUID: the default material
	a.Bounds = b
	a.Meshlets = m.Meshlets
	return a
}

type meshBuilder struct{ m gfx.MeshData }

func (b *meshBuilder) vertex(p, n mgl32.Vec3) uint32 {
	i := uint32(len(b.m.Vertices) / gfx.MeshVertexFloats)
	b.m.Vertices = append(b.m.Vertices, p[0], p[1], p[2], n[0], n[1], n[2])
	return i
}

// CubeMesh is a cube from -1 to 1 with flat per-face normals.
func CubeMesh() *gfx.MeshData {
	b := meshBuilder{gfx.MeshData{Label: "cube"}}
	// Each face: normal n and tangents u, v with u x v = n (CCW outside).
	faces := [6][3]mgl32.Vec3{
		{{1, 0, 0}, {0, 1, 0}, {0, 0, 1}},
		{{-1, 0, 0}, {0, 0, 1}, {0, 1, 0}},
		{{0, 1, 0}, {0, 0, 1}, {1, 0, 0}},
		{{0, -1, 0}, {1, 0, 0}, {0, 0, 1}},
		{{0, 0, 1}, {1, 0, 0}, {0, 1, 0}},
		{{0, 0, -1}, {0, 1, 0}, {1, 0, 0}},
	}
	for _, f := range faces {
		n, u, v := f[0], f[1], f[2]
		corner := func(su, sv float32) mgl32.Vec3 { return n.Add(u.Mul(su)).Add(v.Mul(sv)) }
		i0 := b.vertex(corner(-1, -1), n)
		i1 := b.vertex(corner(1, -1), n)
		i2 := b.vertex(corner(1, 1), n)
		i3 := b.vertex(corner(-1, 1), n)
		b.m.Indices = append(b.m.Indices, i0, i1, i2, i0, i2, i3)
	}
	return &b.m
}

// SphereMesh is a unit UV sphere with smooth normals.
func SphereMesh(rings, segments int) *gfx.MeshData {
	b := meshBuilder{gfx.MeshData{Label: "sphere"}}
	for r := 0; r <= rings; r++ {
		phi := math.Pi * float64(r) / float64(rings)
		for s := 0; s <= segments; s++ {
			theta := 2 * math.Pi * float64(s) / float64(segments)
			n := mgl32.Vec3{
				float32(math.Sin(phi) * math.Cos(theta)),
				float32(math.Cos(phi)),
				float32(math.Sin(phi) * math.Sin(theta)),
			}
			b.vertex(n, n)
		}
	}
	row := uint32(segments + 1)
	for r := uint32(0); r < uint32(rings); r++ {
		for s := uint32(0); s < uint32(segments); s++ {
			a := r*row + s
			c := a + row
			if r != 0 {
				b.m.Indices = append(b.m.Indices, a, a+1, c)
			}
			if r != uint32(rings)-1 {
				b.m.Indices = append(b.m.Indices, a+1, c+1, c)
			}
		}
	}
	return &b.m
}

// QuadMesh is a horizontal square from -1 to 1 facing +Y.
func QuadMesh() *gfx.MeshData {
	b := meshBuilder{gfx.MeshData{Label: "floor"}}
	n := mgl32.Vec3{0, 1, 0}
	i0 := b.vertex(mgl32.Vec3{-1, 0, -1}, n)
	i1 := b.vertex(mgl32.Vec3{-1, 0, 1}, n)
	i2 := b.vertex(mgl32.Vec3{1, 0, 1}, n)
	i3 := b.vertex(mgl32.Vec3{1, 0, -1}, n)
	b.m.Indices = append(b.m.Indices, i0, i1, i2, i0, i2, i3)
	return &b.m
}
