package studio

import (
	"bytes"
	"image"
	"image/color"
	"slices"
	"testing"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/qmuntal/gltf"
	"github.com/qmuntal/gltf/modeler"
)

func blendQuad(t *testing.T, mode gltf.AlphaMode, factor [4]float64, z0, z1 float32, pixels []byte) meshPart {
	t.Helper()
	doc := gltf.NewDocument()
	mat := &gltf.PBRMetallicRoughness{BaseColorFactor: &factor}
	doc.Materials = []*gltf.Material{{AlphaMode: mode, PBRMetallicRoughness: mat}}
	prim := &gltf.Primitive{Material: gltf.Index(0), Attributes: gltf.PrimitiveAttributes{
		gltf.POSITION: modeler.WritePosition(doc, [][3]float32{{-1, 1, z0}, {1, 1, z1}, {-1, -1, z0}, {1, -1, z1}}),
	}, Indices: gltf.Index(modeler.WriteIndices(doc, []uint16{0, 1, 2, 1, 2, 3}))} // opposite winding
	if pixels != nil {
		mat.BaseColorTexture = &gltf.TextureInfo{}
		prim.Attributes[gltf.TEXCOORD_0] = modeler.WriteTextureCoord(doc, [][2]float32{{0, 0}, {1, 0}, {0, 1}, {1, 1}})
		doc.Textures = []*gltf.Texture{{Source: gltf.Index(0), Sampler: gltf.Index(0)}}
		doc.Samplers = []*gltf.Sampler{{MagFilter: gltf.MagNearest}}
		img := image.NewNRGBA(image.Rect(0, 0, 2, 1))
		copy(img.Pix, pixels)
		if _, err := modeler.WriteImage(doc, "layer", "image/png", bytes.NewReader(meshTestImage(t, img))); err != nil {
			t.Fatal(err)
		}
	}
	var p meshPart
	var budget meshBudget
	if err := budget.primitive(doc, prim, nil, &p); err != nil {
		t.Fatal(err)
	}
	return p
}

func blendPreview(parts ...meshPart) *characterMesh {
	src := &meshSource{parts: parts, order: []int{0}, nodes: []meshNode{{parent: -1, bind: mgl32.Ident4()}}}
	return &characterMesh{sources: []*meshSource{src}, img: image.NewRGBA(image.Rect(0, 0, 100, 100)), depth: make([]float32, 10000)}
}

func TestMeshBlend(t *testing.T) {
	red := blendQuad(t, gltf.AlphaBlend, [4]float64{1, 0, 0, .5}, 3, 3, []byte{255, 255, 255, 128, 255, 255, 255, 0})
	blue := blendQuad(t, gltf.AlphaBlend, [4]float64{0, 0, 1, .5}, 2, 2, nil)
	mask := blendQuad(t, gltf.AlphaMask, [4]float64{1, 1, 1, 1}, 2.5, 2.5, []byte{255, 255, 255, 0, 255, 255, 255, 255})
	green := blendQuad(t, gltf.AlphaOpaque, [4]float64{0, 1, 0, 0}, 0, 0, nil)
	behind := blendQuad(t, gltf.AlphaBlend, [4]float64{1, 0, 0, 1}, -1, -1, nil)
	m := blendPreview(red, blue, mask, green, behind)
	var prev []byte
	for range 2 {
		if !m.pose(nil, nil, true) || !m.draw() {
			t.Fatal("failed to render layers")
		}
		// The left half combines red (0.5 * 128/255) over half blue over
		// opaque green. Test the shared edge and both triangle interiors.
		for _, y := range []int{25, 74, 80} {
			c := m.img.RGBAAt(25, y)
			within := func(got uint8, weight float32) bool {
				diff := meshLinear[got] - meshLinear[215]*weight
				return diff > -.005 && diff < .005
			}
			if !within(c.R, .25) || !within(c.G, .375) || !within(c.B, .375) || c.A != 255 || m.depth[y*100+25] != -42 {
				t.Fatalf("blend over mask hole at y=%d: %v", y, c)
			}
		}
		// On the right, the front texel is transparent and the mask
		// blocks every other layer. The depth stays at the mask.
		if c := m.img.RGBAAt(75, 50); c != (color.RGBA{215, 215, 215, 255}) || m.depth[5075] != 63 {
			t.Fatal("mask occlusion", c, m.depth[5075])
		}
		if prev != nil && !bytes.Equal(prev, m.img.Pix) {
			t.Fatal("part order changed distinct-depth compositing")
		}
		prev = bytes.Clone(m.img.Pix)
		slices.Reverse(m.sources[0].parts)
	}
}

func TestMeshBlendCrossing(t *testing.T) {
	red := blendQuad(t, gltf.AlphaBlend, [4]float64{1, 0, 0, .5}, -.05, .05, nil)
	blue := blendQuad(t, gltf.AlphaBlend, [4]float64{0, 0, 1, .5}, .05, -.05, nil)
	m := blendPreview(red, blue)
	if !m.pose(nil, nil, true) || !m.draw() {
		t.Fatal("failed to render crossing layers")
	}
	left, right := m.img.RGBAAt(25, 50), m.img.RGBAAt(75, 50)
	if left.B <= left.R || right.R <= right.B {
		t.Fatal("wrong per-pixel order", left, right)
	}
}

func TestMeshBlendLimit(t *testing.T) {
	p := blendQuad(t, gltf.AlphaBlend, [4]float64{1, 1, 1, .2}, 0, 0, nil)
	p.indices = slices.Repeat(p.indices, maxBlendLayers)
	m := blendPreview(p)
	if !m.pose(nil, nil, true) || !m.draw() {
		t.Fatal("rejected supported layer count")
	}
	m.sources[0].parts[0].indices = append(p.indices, p.indices[:6]...)
	if !m.pose(nil, nil, true) || m.draw() {
		t.Fatal("did not reject excessive transparent layers")
	}
}
