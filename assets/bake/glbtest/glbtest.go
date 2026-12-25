// Package glbtest builds small glTF binaries for tests, written with the
// standard library only so they check the importer against the glTF
// specification rather than against the library it decodes with.
//
// [Cube] is also committed as testdata/cube.glb (go generate ./...), a
// file to open in other tools or hand to the renderer's examples; a test
// checks the committed copy has not drifted.
package glbtest

//go:generate go run gen.go -o ../testdata/cube.glb

import (
	"bytes"
	"encoding/binary"
	"encoding/json"
	"image"
	"image/color"
	"image/png"
	"math"
)

// Cube values the tests check against.
const (
	CubeHalf      = 0.5 // half the edge, in metres
	CubeVertices  = 24  // four per face: faces have their own normals
	CubeIndices   = 36
	CubeTexSize   = 8 // the base colour texture is 8x8, a checker
	CubeMaterial  = "Checker"
	CubeMetallic  = 0.0
	CubeRoughness = 0.5
)

// CubeBaseColor is the cube material's base colour factor.
func CubeBaseColor() [4]float32 { return [4]float32{1, 0.8, 0.6, 1} }

// CubeRootTranslation is the root node's translation; the cube is its
// child, turned 90 degrees about +Y.
func CubeRootTranslation() [3]float32 { return [3]float32{0, 1, 0} }

// Cube returns a .glb holding one node tree (Root, then Cube under it), a
// unit cube mesh with interleaved positions, normals and UVs (stride 32)
// and 16-bit indices, a metallic-roughness material and an embedded 8x8
// PNG checker texture with a sampler. It has no tangents, so the importer
// generates them.
func Cube() []byte {
	var bin bytes.Buffer
	le := binary.LittleEndian
	f32 := func(fs ...float32) {
		for _, f := range fs {
			bin.Write(le.AppendUint32(nil, math.Float32bits(f)))
		}
	}
	type face struct{ n, u, v [3]float32 }
	faces := []face{
		{n: [3]float32{1, 0, 0}, u: [3]float32{0, 0, -1}, v: [3]float32{0, 1, 0}},
		{n: [3]float32{-1, 0, 0}, u: [3]float32{0, 0, 1}, v: [3]float32{0, 1, 0}},
		{n: [3]float32{0, 1, 0}, u: [3]float32{1, 0, 0}, v: [3]float32{0, 0, -1}},
		{n: [3]float32{0, -1, 0}, u: [3]float32{1, 0, 0}, v: [3]float32{0, 0, 1}},
		{n: [3]float32{0, 0, 1}, u: [3]float32{1, 0, 0}, v: [3]float32{0, 1, 0}},
		{n: [3]float32{0, 0, -1}, u: [3]float32{-1, 0, 0}, v: [3]float32{0, 1, 0}},
	}
	corners := [4][2]float32{{-1, -1}, {1, -1}, {1, 1}, {-1, 1}}
	for _, fc := range faces {
		for _, c := range corners {
			var p [3]float32
			for k := range 3 {
				p[k] = CubeHalf * (fc.n[k] + c[0]*fc.u[k] + c[1]*fc.v[k])
			}
			// glTF UVs have their origin at the top left.
			f32(p[0], p[1], p[2], fc.n[0], fc.n[1], fc.n[2], (c[0]+1)/2, (1-c[1])/2)
		}
	}
	vtxLen := bin.Len()
	for f := range uint16(6) {
		b := 4 * f
		for _, i := range []uint16{b, b + 1, b + 2, b, b + 2, b + 3} {
			bin.Write(le.AppendUint16(nil, i))
		}
	}
	idxLen := bin.Len() - vtxLen
	for bin.Len()%4 != 0 {
		bin.WriteByte(0)
	}
	imgOff := bin.Len()
	bin.Write(checkerPNG())
	imgLen := bin.Len() - imgOff
	for bin.Len()%4 != 0 {
		bin.WriteByte(0)
	}

	s := float32(math.Sqrt2 / 2)
	bc := CubeBaseColor()
	rt := CubeRootTranslation()
	doc := map[string]any{
		"asset":  map[string]any{"version": "2.0", "generator": "god3 glbtest"},
		"scene":  0,
		"scenes": []any{map[string]any{"name": "Scene", "nodes": []int{0}}},
		"nodes": []any{
			map[string]any{"name": "Root", "translation": rt, "children": []int{1}},
			map[string]any{"name": "Cube", "mesh": 0, "rotation": []float32{0, s, 0, s}},
		},
		"meshes": []any{map[string]any{"name": "Cube", "primitives": []any{map[string]any{
			"attributes": map[string]int{"POSITION": 0, "NORMAL": 1, "TEXCOORD_0": 2},
			"indices":    3, "material": 0,
		}}}},
		"materials": []any{map[string]any{
			"name": CubeMaterial,
			"pbrMetallicRoughness": map[string]any{
				"baseColorFactor":  bc,
				"baseColorTexture": map[string]any{"index": 0},
				"metallicFactor":   CubeMetallic,
				"roughnessFactor":  CubeRoughness,
			},
		}},
		"textures": []any{map[string]any{"source": 0, "sampler": 0}},
		"samplers": []any{map[string]any{"magFilter": 9728, "minFilter": 9987, "wrapS": 10497, "wrapT": 33071}},
		"images":   []any{map[string]any{"name": "checker", "bufferView": 2, "mimeType": "image/png"}},
		"accessors": []any{
			map[string]any{"bufferView": 0, "byteOffset": 0, "componentType": 5126, "count": CubeVertices, "type": "VEC3",
				"min": []float32{-CubeHalf, -CubeHalf, -CubeHalf}, "max": []float32{CubeHalf, CubeHalf, CubeHalf}},
			map[string]any{"bufferView": 0, "byteOffset": 12, "componentType": 5126, "count": CubeVertices, "type": "VEC3"},
			map[string]any{"bufferView": 0, "byteOffset": 24, "componentType": 5126, "count": CubeVertices, "type": "VEC2"},
			map[string]any{"bufferView": 1, "componentType": 5123, "count": CubeIndices, "type": "SCALAR"},
		},
		"bufferViews": []any{
			map[string]any{"buffer": 0, "byteOffset": 0, "byteLength": vtxLen, "byteStride": 32, "target": 34962},
			map[string]any{"buffer": 0, "byteOffset": vtxLen, "byteLength": idxLen, "target": 34963},
			map[string]any{"buffer": 0, "byteOffset": imgOff, "byteLength": imgLen},
		},
		"buffers": []any{map[string]any{"byteLength": bin.Len()}},
	}
	js, err := json.Marshal(doc)
	if err != nil {
		panic(err)
	}
	return GLB(js, bin.Bytes())
}

// GLB wraps a JSON chunk and an optional BIN chunk in a GLB container,
// padding each to four bytes as the format requires.
func GLB(js, bin []byte) []byte {
	js = append([]byte(nil), js...)
	for len(js)%4 != 0 {
		js = append(js, ' ')
	}
	bin = append([]byte(nil), bin...)
	for len(bin)%4 != 0 {
		bin = append(bin, 0)
	}
	total := 12 + 8 + len(js)
	if len(bin) > 0 {
		total += 8 + len(bin)
	}
	le := binary.LittleEndian
	out := make([]byte, 0, total)
	out = append(out, "glTF"...)
	out = le.AppendUint32(out, 2)
	out = le.AppendUint32(out, uint32(total))
	out = le.AppendUint32(out, uint32(len(js)))
	out = append(out, "JSON"...)
	out = append(out, js...)
	if len(bin) > 0 {
		out = le.AppendUint32(out, uint32(len(bin)))
		out = append(out, "BIN\x00"...)
		out = append(out, bin...)
	}
	return out
}

// checkerPNG is an 8x8 red and white checker of 2x2 squares.
func checkerPNG() []byte {
	img := image.NewNRGBA(image.Rect(0, 0, CubeTexSize, CubeTexSize))
	for y := range CubeTexSize {
		for x := range CubeTexSize {
			c := color.NRGBA{255, 255, 255, 255}
			if (x/2+y/2)%2 == 1 {
				c = color.NRGBA{255, 0, 0, 255}
			}
			img.SetNRGBA(x, y, c)
		}
	}
	var b bytes.Buffer
	if err := png.Encode(&b, img); err != nil {
		panic(err)
	}
	return b.Bytes()
}

// Grid values the tests check against.
const (
	GridMaterial = "Grid"
	GridHalf     = 1.0 // the grid spans -GridHalf to GridHalf in X and Y
)

// GridBaseColor is the grid material's base colour factor.
func GridBaseColor() [4]float32 { return [4]float32{0.9, 0.9, 0.9, 1} }

// Grid returns a .glb holding one mesh of n by n separate quads that tile
// the square from -GridHalf to GridHalf in X and Y, facing +Z. Each quad
// has its own four vertices (4n² in all) and its own texture coordinates,
// so no two vertices are equal; the indices are 32-bit. Quads go row by
// row from the bottom, so the top rows use the largest indices: with n of
// 129 or more there are over 65,535 vertices, and drawing the top of the
// grid needs indices past the 16-bit range.
func Grid(n int) []byte {
	var bin bytes.Buffer
	le := binary.LittleEndian
	f32 := func(fs ...float32) {
		for _, f := range fs {
			bin.Write(le.AppendUint32(nil, math.Float32bits(f)))
		}
	}
	step := 2 * GridHalf / float32(n)
	corners := [4][2]float32{{0, 0}, {1, 0}, {1, 1}, {0, 1}} // counter-clockwise from +Z
	for row := range n {
		for col := range n {
			x0, y0 := -GridHalf+float32(col)*step, -GridHalf+float32(row)*step
			for _, c := range corners {
				f32(x0+c[0]*step, y0+c[1]*step, 0, 0, 0, 1, c[0], 1-c[1])
			}
		}
	}
	vtxLen := bin.Len()
	for q := range uint32(n * n) {
		b := 4 * q
		for _, i := range []uint32{b, b + 1, b + 2, b, b + 2, b + 3} {
			bin.Write(le.AppendUint32(nil, i))
		}
	}
	idxLen := bin.Len() - vtxLen
	verts, indices := 4*n*n, 6*n*n
	bc := GridBaseColor()
	doc := map[string]any{
		"asset":  map[string]any{"version": "2.0", "generator": "god3 glbtest"},
		"scene":  0,
		"scenes": []any{map[string]any{"name": "Scene", "nodes": []int{0}}},
		"nodes":  []any{map[string]any{"name": "Grid", "mesh": 0}},
		"meshes": []any{map[string]any{"name": "Grid", "primitives": []any{map[string]any{
			"attributes": map[string]int{"POSITION": 0, "NORMAL": 1, "TEXCOORD_0": 2},
			"indices":    3, "material": 0,
		}}}},
		"materials": []any{map[string]any{
			"name":                 GridMaterial,
			"pbrMetallicRoughness": map[string]any{"baseColorFactor": bc, "metallicFactor": 0, "roughnessFactor": 1},
		}},
		"accessors": []any{
			map[string]any{"bufferView": 0, "byteOffset": 0, "componentType": 5126, "count": verts, "type": "VEC3",
				"min": []float32{-GridHalf, -GridHalf, 0}, "max": []float32{GridHalf, GridHalf, 0}},
			map[string]any{"bufferView": 0, "byteOffset": 12, "componentType": 5126, "count": verts, "type": "VEC3"},
			map[string]any{"bufferView": 0, "byteOffset": 24, "componentType": 5126, "count": verts, "type": "VEC2"},
			map[string]any{"bufferView": 1, "componentType": 5125, "count": indices, "type": "SCALAR"},
		},
		"bufferViews": []any{
			map[string]any{"buffer": 0, "byteOffset": 0, "byteLength": vtxLen, "byteStride": 32, "target": 34962},
			map[string]any{"buffer": 0, "byteOffset": vtxLen, "byteLength": idxLen, "target": 34963},
		},
		"buffers": []any{map[string]any{"byteLength": bin.Len()}},
	}
	js, err := json.Marshal(doc)
	if err != nil {
		panic(err)
	}
	return GLB(js, bin.Bytes())
}
