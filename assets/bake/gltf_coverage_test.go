package bake_test

import (
	"encoding/binary"
	"math"
	"strings"
	"testing"

	"github.com/trogonengine/trogon/core/contracts/assets"
)

// triangle is a file with one mesh of one triangle, its node and a material
// with a base colour texture (image 0 is a 4x4 PNG). edit adds or replaces
// attributes of the primitive and anything else.
func triangle(t testing.TB, edit func(g *glb, doc, prim, mat map[string]any)) []byte {
	t.Helper()
	g := &glb{}
	png := encodePNG(t, make([]byte, 4*4*4), 4, 4)
	img := g.view(png)
	prim := map[string]any{"attributes": map[string]any{
		"POSITION": g.vec3(0, 0, 0, 1, 0, 0, 0, 1, 0),
		"NORMAL":   g.vec3(0, 0, 1, 0, 0, 1, 0, 0, 1),
	}, "material": 0}
	mat := map[string]any{"name": "M", "pbrMetallicRoughness": map[string]any{"baseColorTexture": map[string]any{"index": 0}}}
	doc := map[string]any{
		"nodes":     []any{map[string]any{"mesh": 0}},
		"meshes":    []any{map[string]any{"name": "Tri", "primitives": []any{prim}}},
		"materials": []any{mat},
		"textures":  []any{map[string]any{"source": 0}},
		"images":    []any{map[string]any{"bufferView": img, "mimeType": "image/png"}},
	}
	edit(g, doc, prim, mat)
	return g.file(t, doc)
}

// vec2s adds a float VEC2 accessor.
func (g *glb) vec2s(v ...float32) int { return g.floats("VEC2", 2, v...) }

// quantized adds an accessor of integer components, comps a vertex padded
// to a 4-byte stride as glTF asks of vertex attributes.
func (g *glb) quantized(component, comps int, normalized bool, v ...int) int {
	size := map[int]int{5120: 1, 5121: 1, 5122: 2, 5123: 2}[component]
	stride := (comps*size + 3) &^ 3
	b := make([]byte, 0, len(v)/comps*stride)
	for i := 0; i < len(v); i += comps {
		row := make([]byte, stride)
		for k := range comps {
			if size == 1 {
				row[k] = byte(v[i+k])
			} else {
				binary.LittleEndian.PutUint16(row[2*k:], uint16(v[i+k]))
			}
		}
		b = append(b, row...)
	}
	view := g.view(b)
	g.views[view].(map[string]any)["byteStride"] = stride
	typ := map[int]string{2: "VEC2", 3: "VEC3", 4: "VEC4"}[comps]
	return g.add(map[string]any{"bufferView": view, "componentType": component, "count": len(v) / comps, "type": typ, "normalized": normalized})
}

// attr returns attribute a of vertex v of a baked mesh.
func attr(t testing.TB, m *assets.Mesh, a assets.VertexLayout, v, n int) []float32 {
	t.Helper()
	off, ok := m.Layout.Offset(a)
	if !ok {
		t.Fatalf("mesh layout %#x lacks %#x", uint16(m.Layout), uint16(a))
	}
	out := make([]float32, n)
	b := m.Vertices[v*int(m.Layout.Stride())+int(off):]
	for k := range out {
		out[k] = math.Float32frombits(binary.LittleEndian.Uint32(b[4*k:]))
	}
	return out
}

func near32(a, b []float32, tol float64) bool {
	for i := range a {
		if math.Abs(float64(a[i])-float64(b[i])) > tol {
			return false
		}
	}
	return len(a) == len(b)
}

func bakeOK(t *testing.T, src []byte) (map[string]assets.Asset, string) {
	t.Helper()
	in, err := importBytes(t, "m.glb", src, nil)
	if err != nil {
		t.Fatal(err)
	}
	return decoded(t, in), strings.Join(in.Warnings(), "\n")
}

func TestImportSecondUVSetAndColours(t *testing.T) {
	out, w := bakeOK(t, triangle(t, func(g *glb, doc, prim, mat map[string]any) {
		a := prim["attributes"].(map[string]any)
		a["TEXCOORD_0"] = g.vec2s(0, 0, 1, 0, 0, 1)
		a["TEXCOORD_1"] = g.vec2s(0.5, 0.5, 0.75, 0.5, 0.5, 0.75)
		a["COLOR_0"] = g.quantized(5121, 4, true, 255, 0, 0, 255, 0, 255, 0, 51, 0, 0, 255, 0)
		mat["pbrMetallicRoughness"].(map[string]any)["baseColorTexture"].(map[string]any)["texCoord"] = 1
		// A second primitive without either attribute gets zero UVs and white.
		other := map[string]any{"attributes": map[string]any{"POSITION": g.vec3(0, 0, 1, 1, 0, 1, 0, 1, 1)}}
		at(doc, "meshes", 0)["primitives"] = []any{prim, other}
	}))
	if w != "" {
		t.Errorf("warnings: %s", w)
	}
	m := out["mesh/0"].(*assets.Mesh)
	if m.Layout != assets.StandardLayout|assets.AttrUV1|assets.AttrColor {
		t.Fatalf("layout %#x", uint16(m.Layout))
	}
	if got := attr(t, m, assets.AttrUV1, 1, 2); !near32(got, []float32{0.75, 0.5}, 0) {
		t.Errorf("UV1 of vertex 1 = %v", got)
	}
	if got := attr(t, m, assets.AttrColor, 1, 4); !near32(got, []float32{0, 1, 0, 0.2}, 1e-7) {
		t.Errorf("colour of vertex 1 = %v", got)
	}
	if got := attr(t, m, assets.AttrColor, 4, 4); !near32(got, []float32{1, 1, 1, 1}, 0) {
		t.Errorf("colour of the other primitive = %v", got)
	}
	if got := attr(t, m, assets.AttrUV0, 1, 2); !near32(got, []float32{1, 0}, 0) {
		t.Errorf("UV0 of vertex 1 = %v", got)
	}
	if mat := out["material/0"].(*assets.Material); mat.Textures[assets.SlotBaseColor].TexCoord != 1 {
		t.Errorf("base colour samples UV set %d", mat.Textures[assets.SlotBaseColor].TexCoord)
	}
	// RGB float colours get alpha 1.
	out, _ = bakeOK(t, triangle(t, func(g *glb, _, prim, _ map[string]any) {
		prim["attributes"].(map[string]any)["COLOR_0"] = g.vec3(0.5, 0.25, 0, 0, 0, 0, 1, 1, 1)
	}))
	m = out["mesh/0"].(*assets.Mesh)
	if m.Layout != assets.StandardLayout|assets.AttrColor {
		t.Fatalf("layout %#x", uint16(m.Layout))
	}
	if got := attr(t, m, assets.AttrColor, 0, 4); !near32(got, []float32{0.5, 0.25, 0, 1}, 0) {
		t.Errorf("colour = %v", got)
	}
	// Integer colours must be normalised.
	if _, err := importBytes(t, "m.glb", triangle(t, func(g *glb, _, prim, _ map[string]any) {
		prim["attributes"].(map[string]any)["COLOR_0"] = g.quantized(5121, 4, false, 1, 1, 1, 1, 1, 1, 1, 1, 1, 1, 1, 1)
	}), nil); err == nil || !strings.Contains(err.Error(), "must be normalised") {
		t.Errorf("unnormalised colours: %v", err)
	}
}

func TestImportTextureTransform(t *testing.T) {
	xf := map[string]any{"offset": []float64{0.5, 0.25}, "rotation": math.Pi / 2, "scale": []float64{2, 3}}
	out, w := bakeOK(t, triangle(t, func(g *glb, _, prim, mat map[string]any) {
		prim["attributes"].(map[string]any)["TEXCOORD_0"] = g.vec2s(0, 0, 1, 0, 0, 1)
		mat["pbrMetallicRoughness"].(map[string]any)["baseColorTexture"].(map[string]any)["extensions"] = map[string]any{"KHR_texture_transform": xf}
	}))
	if w != "" {
		t.Errorf("warnings: %s", w)
	}
	m := out["mesh/0"].(*assets.Mesh)
	// uv' = T R S uv: (1, 0) scales to (2, 0), turns counter-clockwise to
	// (0, 2) and moves to (0.5, 2.25); (0, 1) to (0, 3), (-3, 0) and
	// (-2.5, 0.25).
	for v, want := range [][]float32{{0.5, 0.25}, {0.5, 2.25}, {-2.5, 0.25}} {
		if got := attr(t, m, assets.AttrUV0, v, 2); !near32(got, want, 1e-6) {
			t.Errorf("UV of vertex %d = %v, want %v", v, got, want)
		}
	}
	// Generated tangents follow the transformed UVs: +U now points along -Y.
	if got := attr(t, m, assets.AttrTangent, 0, 3); !near32(got, []float32{0, -1, 0}, 1e-6) {
		t.Errorf("tangent = %v", got)
	}
	// texCoord in the extension moves the slot to UV set 1, whose UVs take
	// the transform.
	out, _ = bakeOK(t, triangle(t, func(g *glb, _, prim, mat map[string]any) {
		a := prim["attributes"].(map[string]any)
		a["TEXCOORD_0"] = g.vec2s(0, 0, 1, 0, 0, 1)
		a["TEXCOORD_1"] = g.vec2s(0, 0, 1, 0, 0, 1)
		mat["pbrMetallicRoughness"].(map[string]any)["baseColorTexture"].(map[string]any)["extensions"] = map[string]any{
			"KHR_texture_transform": map[string]any{"scale": []float64{4, 4}, "texCoord": 1}}
	}))
	m = out["mesh/0"].(*assets.Mesh)
	if got := attr(t, m, assets.AttrUV0, 1, 2); !near32(got, []float32{1, 0}, 0) {
		t.Errorf("UV0 = %v, want it untouched", got)
	}
	if got := attr(t, m, assets.AttrUV1, 1, 2); !near32(got, []float32{4, 0}, 0) {
		t.Errorf("UV1 = %v", got)
	}
	if mat := out["material/0"].(*assets.Material); mat.Textures[assets.SlotBaseColor].TexCoord != 1 {
		t.Errorf("base colour samples UV set %d", mat.Textures[assets.SlotBaseColor].TexCoord)
	}
}

func TestImportMeshQuantization(t *testing.T) {
	src := triangle(t, func(g *glb, doc, prim, _ map[string]any) {
		doc["extensionsUsed"] = []string{"KHR_mesh_quantization"}
		doc["extensionsRequired"] = []string{"KHR_mesh_quantization"}
		// Positions in 1/100 m steps, undone by the node's scale.
		at(doc, "nodes", 0)["scale"] = []float64{0.01, 0.01, 0.01}
		prim["attributes"] = map[string]any{
			"POSITION":   g.quantized(5122, 3, false, 0, 0, 0, 100, 0, 0, 0, -100, 0),
			"NORMAL":     g.quantized(5120, 3, true, 0, 0, 127, 0, 0, 127, 0, -128, 0),
			"TANGENT":    g.quantized(5122, 4, true, 32767, 0, 0, 32767, 32767, 0, 0, 32767, 32767, 0, 0, -32767),
			"TEXCOORD_0": g.quantized(5120, 2, false, 0, 0, 2, 0, 0, -3),
		}
	})
	out, w := bakeOK(t, src)
	if w != "" {
		t.Errorf("warnings: %s", w)
	}
	m := out["mesh/0"].(*assets.Mesh)
	if got := attr(t, m, assets.AttrPosition, 2, 3); !near32(got, []float32{0, -100, 0}, 0) {
		t.Errorf("position = %v", got)
	}
	if got := out[""].(*assets.Model).Nodes[0].Scale; got != [3]float32{0.01, 0.01, 0.01} {
		t.Errorf("node scale = %v", got)
	}
	// -128 clamps to -1; normals stay unit length.
	if got := attr(t, m, assets.AttrNormal, 2, 3); !near32(got, []float32{0, -1, 0}, 0) {
		t.Errorf("normal = %v", got)
	}
	if got := attr(t, m, assets.AttrTangent, 2, 4); !near32(got, []float32{1, 0, 0, -1}, 1e-6) {
		t.Errorf("tangent = %v", got)
	}
	if got := attr(t, m, assets.AttrUV0, 2, 2); !near32(got, []float32{0, -3}, 0) {
		t.Errorf("UV = %v", got)
	}
	// Normalised unsigned bytes.
	out, _ = bakeOK(t, triangle(t, func(g *glb, _, prim, _ map[string]any) {
		prim["attributes"].(map[string]any)["TEXCOORD_0"] = g.quantized(5121, 2, true, 0, 0, 255, 0, 0, 51)
	}))
	if got := attr(t, out["mesh/0"].(*assets.Mesh), assets.AttrUV0, 2, 2); !near32(got, []float32{0, 0.2}, 1e-7) {
		t.Errorf("UV = %v", got)
	}
	// Quantized morph target deltas.
	out, _ = bakeOK(t, triangle(t, func(g *glb, _, prim, _ map[string]any) {
		prim["targets"] = []any{map[string]any{"POSITION": g.quantized(5120, 3, true, 0, 0, 127, 0, 0, 0, 0, 0, 0)}}
	}))
	mesh := out["mesh/0"].(*assets.Mesh)
	if d := dense(mesh, 0, mesh.Morphs[0].Position); !near(d[0], [3]float32{0, 0, 1}, 1e-4) {
		t.Errorf("target delta = %v", d[0])
	}
}

// skinned is a triangle skinned to four joints by two sets of influences.
func skinned(t testing.TB, joints1, weights1 []int) []byte {
	return triangle(t, func(g *glb, doc, prim, _ map[string]any) {
		a := prim["attributes"].(map[string]any)
		a["JOINTS_0"] = g.quantized(5121, 4, false, 0, 1, 2, 3, 0, 1, 2, 3, 0, 1, 2, 3)
		a["WEIGHTS_0"] = g.quantized(5121, 4, true, 100, 50, 25, 5, 255, 0, 0, 0, 100, 50, 25, 5)
		a["JOINTS_1"] = g.quantized(5121, 4, false, joints1...)
		a["WEIGHTS_1"] = g.quantized(5121, 4, true, weights1...)
		nodes := []any{map[string]any{"mesh": 0, "skin": 0}}
		for range 5 {
			nodes = append(nodes, map[string]any{})
		}
		doc["nodes"] = nodes
		doc["scenes"] = []any{map[string]any{"nodes": []int{0, 1, 2, 3, 4, 5}}}
		doc["skins"] = []any{map[string]any{"joints": []int{1, 2, 3, 4, 5}}}
	})
}

func TestImportEightInfluences(t *testing.T) {
	// Vertex 0 has joint 3 in both sets, so its weights merge (5 + 40) and
	// of 0:100 1:50 2:25 3:45 4:30 the four largest are kept, dropping
	// joint 2. Vertices 1 and 2 have zero weights in their second set.
	src := skinned(t,
		[]int{3, 4, 0, 0, 4, 3, 2, 1, 4, 4, 4, 4},
		[]int{40, 30, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0})
	out, w := bakeOK(t, src)
	if !strings.Contains(w, `mesh "Tri" primitive 0: 1 vertices have over four skin influences; the four largest kept and renormalised`) {
		t.Errorf("warnings: %s", w)
	}
	b := out[""].(*assets.Model).Bindings
	if len(b) != 1 || len(b[0].Vertices) != 3 {
		t.Fatalf("bindings %+v", b)
	}
	v := b[0].Vertices
	if v[0].Joints != [4]uint16{0, 1, 3, 4} || !near32(v[0].Weights[:], []float32{100. / 225, 50. / 225, 45. / 225, 30. / 225}, 1e-6) {
		t.Errorf("vertex 0: %+v", v[0])
	}
	if v[1].Joints[0] != 0 || v[1].Weights != [4]float32{1, 0, 0, 0} {
		t.Errorf("vertex 1: %+v", v[1])
	}
	var sum float32
	for _, f := range v[2].Weights {
		sum += f
	}
	if math.Abs(float64(sum)-1) > 1e-6 {
		t.Errorf("vertex 2 weights %v", v[2].Weights)
	}

	// A second set of zero weights neither fails nor warns.
	zero := make([]int, 12)
	_, w = bakeOK(t, skinned(t, zero, zero))
	if w != "" {
		t.Errorf("warnings: %s", w)
	}
	// Sets come in pairs.
	if _, err := importBytes(t, "m.glb", triangle(t, func(g *glb, _, prim, _ map[string]any) {
		prim["attributes"].(map[string]any)["JOINTS_1"] = g.quantized(5121, 4, false, zero...)
	}), nil); err == nil || !strings.Contains(err.Error(), "JOINTS_0 and WEIGHTS_0 must be paired") {
		t.Errorf("unpaired: %v", err)
	}
}

func TestImportMaterialExtensions(t *testing.T) {
	ext := func(e map[string]any) []byte {
		return triangle(t, func(_ *glb, _, _, mat map[string]any) { mat["extensions"] = e })
	}
	out, w := bakeOK(t, ext(map[string]any{"KHR_materials_clearcoat": map[string]any{"clearcoatFactor": 0.75}}))
	if m := out["material/0"].(*assets.Material); m.Clearcoat != 0.75 || w != "" {
		t.Errorf("clearcoat %v, warnings %s", m.Clearcoat, w)
	}
	out, w = bakeOK(t, ext(map[string]any{
		"KHR_materials_transmission": map[string]any{"transmissionFactor": 1},
		"KHR_materials_ior":          map[string]any{"ior": 1.33},
	}))
	m := out["material/0"].(*assets.Material)
	if m.GlassIOR != 1.33 || m.AlphaMode != assets.AlphaBlend || w != "" {
		t.Errorf("glass IOR %v, alpha %s, warnings %s", m.GlassIOR, m.AlphaMode, w)
	}
	out, _ = bakeOK(t, ext(map[string]any{"KHR_materials_transmission": map[string]any{"transmissionFactor": 1}}))
	if m := out["material/0"].(*assets.Material); m.GlassIOR != 1.5 {
		t.Errorf("default glass IOR %v", m.GlassIOR)
	}
	out, w = bakeOK(t, triangle(t, func(_ *glb, _, _, mat map[string]any) {
		mat["alphaMode"] = "MASK"
		mat["extensions"] = map[string]any{"KHR_materials_transmission": map[string]any{"transmissionFactor": 1}}
	}))
	if m := out["material/0"].(*assets.Material); m.GlassIOR != 0 || m.AlphaMode != assets.AlphaMask || !strings.Contains(w, "the material is alpha-masked") {
		t.Errorf("masked glass IOR %v, alpha %s, warnings %s", m.GlassIOR, m.AlphaMode, w)
	}
}
