package assets

import (
	"encoding/binary"
	"math"

	"github.com/trogonengine/trogon/foundation/core/contracts/assets"
)

// placeholders are the assets a handle that is not ready resolves to
// (§3 error policy: a missing or corrupt asset becomes its type's
// placeholder). They are built once per registry and never change.
type placeholders struct {
	texture  assets.Texture
	mesh     assets.Mesh
	material assets.Material
	shader   assets.Shader
	model    assets.Model
	blob     assets.Blob
	scene    assets.Scene
}

// Feature key of the placeholder material, so the renderer can draw it
// with its error look.
const FeaturePlaceholder = "PLACEHOLDER"

func newPlaceholders() *placeholders {
	p := &placeholders{}
	// A 2x2 magenta and black checker, sRGB, one mip.
	p.texture = assets.Texture{Name: "placeholder", Format: assets.TexRGBA8SRGB, Width: 2, Height: 2,
		Mips: [][]byte{{255, 0, 255, 255, 0, 0, 0, 255, 0, 0, 0, 255, 255, 0, 255, 255}}}
	p.mesh = placeholderCube()
	p.material = assets.DefaultMaterial()
	p.material.Name = "placeholder"
	p.material.BaseColor = [4]float32{1, 0, 1, 1}
	p.material.Metallic = 0
	p.material.Features = []string{FeaturePlaceholder}
	p.shader = assets.Shader{Name: "placeholder", Files: []string{"placeholder"}}
	p.model = assets.Model{Name: "placeholder"}
	p.scene = assets.Scene{Container: &assets.Container{Kind: assets.KindScene}}
	return p
}

func (p *placeholders) of(k assets.Kind) assets.Asset {
	switch k {
	case assets.KindTexture:
		return &p.texture
	case assets.KindMesh:
		return &p.mesh
	case assets.KindMaterial:
		return &p.material
	case assets.KindShader:
		return &p.shader
	case assets.KindModel:
		return &p.model
	case assets.KindScene:
		return &p.scene
	}
	return &p.blob
}

// placeholderCube is a 0.5 m cube in the standard layout, one submesh,
// flat normals.
func placeholderCube() assets.Mesh {
	l := assets.StandardLayout
	stride := int(l.Stride())
	m := assets.Mesh{Name: "placeholder", Layout: l, VertexCount: 24, IndexFormat: assets.Index16,
		Vertices: make([]byte, 24*stride), Materials: []assets.GUID{{}},
		Bounds: assets.AABB{Min: [3]float32{-0.25, -0.25, -0.25}, Max: [3]float32{0.25, 0.25, 0.25}}}
	put := func(off int, v ...float32) {
		for i, f := range v {
			binary.LittleEndian.PutUint32(m.Vertices[off+4*i:], math.Float32bits(f))
		}
	}
	// Each face: normal n, tangent t, bitangent b = n x t.
	faces := [6][3][3]float32{
		{{1, 0, 0}, {0, 0, -1}, {0, 1, 0}},
		{{-1, 0, 0}, {0, 0, 1}, {0, 1, 0}},
		{{0, 1, 0}, {1, 0, 0}, {0, 0, -1}},
		{{0, -1, 0}, {1, 0, 0}, {0, 0, 1}},
		{{0, 0, 1}, {1, 0, 0}, {0, 1, 0}},
		{{0, 0, -1}, {-1, 0, 0}, {0, 1, 0}},
	}
	uvs := [4][2]float32{{0, 1}, {1, 1}, {1, 0}, {0, 0}}
	corners := [4][2]float32{{-1, -1}, {1, -1}, {1, 1}, {-1, 1}}
	for f, fc := range faces {
		n, t, b := fc[0], fc[1], fc[2]
		for c := range 4 {
			var p [3]float32
			for i := range p {
				p[i] = 0.25 * (n[i] + corners[c][0]*t[i] + corners[c][1]*b[i])
			}
			off := (4*f + c) * stride
			put(off, p[0], p[1], p[2], n[0], n[1], n[2], uvs[c][0], uvs[c][1], t[0], t[1], t[2], 1)
		}
		base := uint16(4 * f)
		for _, i := range []uint16{0, 1, 2, 0, 2, 3} {
			m.Indices = binary.LittleEndian.AppendUint16(m.Indices, base+i)
		}
	}
	m.Submeshes = []assets.Submesh{{IndexCount: 36, Bounds: m.Bounds}}
	return m
}
