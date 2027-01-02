package bake_test

import (
	"bytes"
	"context"
	"encoding/binary"
	"encoding/json"
	"errors"
	"image"
	"image/png"
	"log/slog"
	"math"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/trogonengine/trogon/content/assets/bake"
	"github.com/trogonengine/trogon/content/assets/bake/bc"
	"github.com/trogonengine/trogon/content/assets/bake/glbtest"
	"github.com/trogonengine/trogon/foundation/core/contracts/assets"
)

var testGUID = assets.MustParseGUID("0b5c3f6e-8a7d-4c1b-9e2f-3a4b5c6d7e8f")

func importBytes(t testing.TB, path string, src []byte, files map[string][]byte) (*bake.ImportContext, error) {
	t.Helper()
	read := func(p string) ([]byte, error) {
		if b, ok := files[p]; ok {
			return b, nil
		}
		return nil, os.ErrNotExist
	}
	in := bake.NewImportContext(path, testGUID, src, nil, assets.Limits{}, read)
	err := bake.GLTFImporter{}.Import(context.Background(), in)
	if err == nil {
		bake.CheckListing(t, bake.GLTFImporter{}, in)
	}
	return in, err
}

// decoded returns the import's outputs decoded, by sub-asset name.
func decoded(t testing.TB, in *bake.ImportContext) map[string]assets.Asset {
	t.Helper()
	out := map[string]assets.Asset{}
	for _, o := range in.Outputs() {
		g, a, err := assets.Decode(o.Data, assets.DefaultLimits())
		if err != nil {
			t.Fatalf("output %q does not decode: %v", o.Name, err)
		}
		if g != o.GUID || g != in.GUIDOf(o.Kind, o.Name) {
			t.Fatalf("output %q has GUID %s, want %s", o.Name, g, in.GUIDOf(o.Kind, o.Name))
		}
		out[o.Name] = a
	}
	return out
}

func TestCommittedCubeMatchesGenerator(t *testing.T) {
	b, err := os.ReadFile("testdata/cube.glb")
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(b, glbtest.Cube()) {
		t.Error("testdata/cube.glb differs from glbtest.Cube(); run go generate ./plugins/assets/bake/glbtest")
	}
}

func TestImportCube(t *testing.T) {
	in, err := importBytes(t, "models/cube.glb", glbtest.Cube(), nil)
	if err != nil {
		t.Fatal(err)
	}
	if w := in.Warnings(); len(w) != 0 {
		t.Errorf("warnings: %q", w)
	}
	got := decoded(t, in)
	var names []string
	for _, o := range in.Outputs() {
		names = append(names, o.Name)
	}
	if want := []string{"mesh/0", "material/0", "image/0/srgb", ""}; !slices.Equal(names, want) {
		t.Fatalf("outputs %q, want %q", names, want)
	}
	matGUID := in.GUIDOf(assets.KindMaterial, "material/0")
	texGUID := in.GUIDOf(assets.KindTexture, "image/0/srgb")
	meshGUID := in.GUIDOf(assets.KindMesh, "mesh/0")

	mesh := got["mesh/0"].(*assets.Mesh)
	if mesh.Layout != assets.StandardLayout || mesh.VertexCount != glbtest.CubeVertices || mesh.IndexCount() != glbtest.CubeIndices || mesh.IndexFormat != assets.Index16 {
		t.Errorf("mesh layout %#x, %d vertices, %d indices, format %d", mesh.Layout, mesh.VertexCount, mesh.IndexCount(), mesh.IndexFormat)
	}
	h := float32(glbtest.CubeHalf)
	if want := (assets.AABB{Min: [3]float32{-h, -h, -h}, Max: [3]float32{h, h, h}}); mesh.Bounds != want {
		t.Errorf("bounds %v", mesh.Bounds)
	}
	if len(mesh.Submeshes) != 1 || len(mesh.Materials) != 1 || mesh.Materials[0] != matGUID {
		t.Errorf("submeshes %+v materials %v", mesh.Submeshes, mesh.Materials)
	}
	checkTangentFrames(t, mesh)

	mat := got["material/0"].(*assets.Material)
	if mat.Name != glbtest.CubeMaterial || mat.BaseColor != glbtest.CubeBaseColor() || mat.Metallic != glbtest.CubeMetallic || mat.Roughness != glbtest.CubeRoughness {
		t.Errorf("material %+v", mat)
	}
	ref := mat.Textures[assets.SlotBaseColor]
	wantSampler := assets.Sampler{Mag: assets.FilterNearest, Min: assets.FilterLinear, Mip: assets.FilterLinear, WrapU: assets.WrapRepeat, WrapV: assets.WrapClamp}
	if ref.Texture != texGUID || ref.Sampler != wantSampler {
		t.Errorf("base colour texture %+v", ref)
	}
	if !slices.Equal(mat.Features, []string{"BASE_COLOR_MAP"}) {
		t.Errorf("features %q", mat.Features)
	}

	tex := got["image/0/srgb"].(*assets.Texture)
	if tex.Format != assets.TexBC7SRGB || tex.Width != glbtest.CubeTexSize || tex.Height != glbtest.CubeTexSize || len(tex.Mips) != 4 {
		t.Errorf("texture %s %dx%d with %d mips", tex.Format, tex.Width, tex.Height, len(tex.Mips))
	}
	rgba, err := bc.Decode(tex.Format, tex.Mips[0], int(tex.Width), int(tex.Height))
	if err != nil {
		t.Fatal(err)
	}
	near := func(x, y int, want [3]byte) {
		p := rgba[4*(y*int(tex.Width)+x):]
		for k := range 3 {
			if d := int(p[k]) - int(want[k]); d < -8 || d > 8 {
				t.Errorf("texel %d,%d = %v, want about %v", x, y, p[:3], want)
				return
			}
		}
	}
	near(0, 0, [3]byte{255, 255, 255})
	near(2, 0, [3]byte{255, 0, 0})
	near(3, 3, [3]byte{255, 255, 255})

	model := got[""].(*assets.Model)
	if len(model.Nodes) != 2 {
		t.Fatalf("model nodes %+v", model.Nodes)
	}
	root, cube := model.Nodes[0], model.Nodes[1]
	s := float32(math.Sqrt2 / 2)
	if root.Name != "Root" || root.Parent != -1 || root.Translation != glbtest.CubeRootTranslation() || root.Scale != [3]float32{1, 1, 1} || !root.Mesh.IsZero() {
		t.Errorf("root node %+v", root)
	}
	if cube.Name != "Cube" || cube.Parent != 0 || cube.Mesh != meshGUID || !nearQuat(cube.Rotation, [4]float32{0, s, 0, s}) {
		t.Errorf("cube node %+v", cube)
	}
	if model.Name != "Scene" {
		t.Errorf("model name %q", model.Name)
	}
	if deps := model.Dependencies(); !slices.Equal(deps, []assets.GUID{meshGUID}) {
		t.Errorf("model dependencies %v", deps)
	}
}

func nearQuat(a, b [4]float32) bool {
	for k := range 4 {
		if math.Abs(float64(a[k]-b[k])) > 1e-6 {
			return false
		}
	}
	return true
}

func vertexFloats(m *assets.Mesh, v int) []float32 {
	stride := int(m.Layout.Stride())
	out := make([]float32, stride/4)
	for k := range out {
		out[k] = math.Float32frombits(binary.LittleEndian.Uint32(m.Vertices[v*stride+4*k:]))
	}
	return out
}

// checkTangentFrames checks every vertex has a unit normal, a unit tangent
// perpendicular to it with w = ±1, and that the frame follows the UVs: the
// tangent points along +U and cross(n, t)*w against +V, up the image, on every
// triangle.
func checkTangentFrames(t *testing.T, m *assets.Mesh) {
	t.Helper()
	type v3 = [3]float64
	dot := func(a, b v3) float64 { return a[0]*b[0] + a[1]*b[1] + a[2]*b[2] }
	cross := func(a, b v3) v3 { return v3{a[1]*b[2] - a[2]*b[1], a[2]*b[0] - a[0]*b[2], a[0]*b[1] - a[1]*b[0]} }
	sub := func(a, b v3) v3 { return v3{a[0] - b[0], a[1] - b[1], a[2] - b[2]} }
	type vert struct {
		p, n, t v3
		w       float64
		uv      [2]float64
	}
	get := func(i int) vert {
		f := vertexFloats(m, i)
		g := func(k int) float64 { return float64(f[k]) }
		return vert{p: v3{g(0), g(1), g(2)}, n: v3{g(3), g(4), g(5)}, uv: [2]float64{g(6), g(7)}, t: v3{g(8), g(9), g(10)}, w: g(11)}
	}
	for i := range int(m.VertexCount) {
		v := get(i)
		if math.Abs(dot(v.n, v.n)-1) > 1e-5 || math.Abs(dot(v.t, v.t)-1) > 1e-5 || math.Abs(dot(v.n, v.t)) > 1e-5 || math.Abs(v.w) != 1 {
			t.Fatalf("vertex %d frame n=%v t=%v w=%v", i, v.n, v.t, v.w)
		}
	}
	for k := 0; k+2 < m.IndexCount(); k += 3 {
		a, b, c := get(int(m.Index(k))), get(int(m.Index(k+1))), get(int(m.Index(k+2)))
		e1, e2 := sub(b.p, a.p), sub(c.p, a.p)
		du1, dv1, du2, dv2 := b.uv[0]-a.uv[0], b.uv[1]-a.uv[1], c.uv[0]-a.uv[0], c.uv[1]-a.uv[1]
		r := 1 / (du1*dv2 - du2*dv1)
		var dpdu, dpdv v3
		for j := range 3 {
			dpdu[j] = (e1[j]*dv2 - e2[j]*dv1) * r
			dpdv[j] = (e2[j]*du1 - e1[j]*du2) * r
		}
		bit := cross(a.n, a.t)
		for j := range bit {
			bit[j] *= a.w
		}
		if dot(a.t, dpdu) <= 0 || dot(bit, dpdv) >= 0 {
			t.Fatalf("triangle %d: tangent %v w %v against dP/du %v dP/dv %v", k/3, a.t, a.w, dpdu, dpdv)
		}
		// Counter-clockwise front faces: the face normal agrees with the
		// vertex normal.
		if dot(cross(e1, e2), a.n) <= 0 {
			t.Fatalf("triangle %d winds clockwise", k/3)
		}
	}
}

func TestImportIsDeterministic(t *testing.T) {
	a, err := importBytes(t, "cube.glb", glbtest.Cube(), nil)
	if err != nil {
		t.Fatal(err)
	}
	b, _ := importBytes(t, "cube.glb", glbtest.Cube(), nil)
	if !slices.EqualFunc(a.Outputs(), b.Outputs(), func(x, y bake.Output) bool {
		return x.GUID == y.GUID && x.Name == y.Name && bytes.Equal(x.Data, y.Data)
	}) {
		t.Error("two imports of the same file differ")
	}
}

// splitGLB returns a GLB's JSON document and BIN chunk.
func splitGLB(t testing.TB, glb []byte) (map[string]any, []byte) {
	t.Helper()
	le := binary.LittleEndian
	jl := le.Uint32(glb[12:])
	var doc map[string]any
	if err := json.Unmarshal(glb[20:20+jl], &doc); err != nil {
		t.Fatal(err)
	}
	return doc, glb[28+jl:]
}

func mustJSON(t testing.TB, v any) []byte {
	t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

// TestImportGLTFWithExternalFiles imports the cube as a .gltf whose buffer
// and image are files beside it, through a Baker, and checks that editing
// the image re-bakes the texture: the dependency is tracked for hot reload.
func TestImportGLTFWithExternalFiles(t *testing.T) {
	doc, bin := splitGLB(t, glbtest.Cube())
	views := doc["bufferViews"].([]any)
	img := views[2].(map[string]any)
	off, n := int(img["byteOffset"].(float64)), int(img["byteLength"].(float64))
	png := bin[off : off+n]
	doc["buffers"] = []any{map[string]any{"uri": "cube.bin", "byteLength": len(bin)}}
	doc["images"] = []any{map[string]any{"uri": "tex/checker.png"}}

	root := t.TempDir()
	write := func(p string, b []byte) {
		full := filepath.Join(root, filepath.FromSlash(p))
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, b, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("models/cube.gltf", mustJSON(t, doc))
	write("models/cube.bin", bin)
	write("models/tex/checker.png", png)
	b, err := bake.Open(bake.Config{Root: root, Importers: bake.DefaultImporters(), Log: slog.New(slog.DiscardHandler)})
	if err != nil {
		t.Fatal(err)
	}
	defer b.Close()
	ctx := context.Background()
	res, err := b.Bake(ctx, "models/cube.gltf")
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Outputs) != 4 {
		t.Fatalf("outputs %+v", res.Outputs)
	}
	src, _ := b.GUIDOf("models/cube.gltf")
	texGUID := assets.DeriveGUID(src, assets.KindTexture, "image/0/srgb")
	if _, err := b.Open(ctx, texGUID); err != nil {
		t.Fatal(err)
	}

	// The image is also a texture source of its own (the texture importer
	// claims .png); the glTF's use of it is separate.
	write("models/tex/checker.png", flipPNG(t, png))
	changed, err := b.Changed(ctx, []string{"models/tex/checker.png"})
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Contains(changed, texGUID) {
		t.Errorf("changing the image did not re-bake the glTF texture; changed %v", changed)
	}
	meshGUID := assets.DeriveGUID(src, assets.KindMesh, "mesh/0")
	if slices.Contains(changed, meshGUID) {
		t.Error("the mesh is reported changed though its bytes are the same")
	}
}

// flipPNG returns another valid PNG of the same size.
func flipPNG(t testing.TB, png []byte) []byte {
	t.Helper()
	rgba, w, h, err := bake.DecodeImage(png, assets.DefaultLimits())
	if err != nil {
		t.Fatal(err)
	}
	for i := 0; i < len(rgba); i += 4 {
		rgba[i+1] = 255 - rgba[i+1]
	}
	return encodePNG(t, rgba, w, h)
}

// quad returns a GLB holding one primitive of four vertices in mode with
// the given extra JSON, positions only: no normals, so they are flat.
func quad(t testing.TB, mode int, edit func(doc map[string]any)) []byte {
	var bin []byte
	pos := []float32{0, 0, 0, 1, 0, 0, 1, 1, 0, 0, 1, 0} // a fan or list order
	if mode == 5 {
		pos = []float32{0, 0, 0, 1, 0, 0, 0, 1, 0, 1, 1, 0} // a strip's zigzag
	}
	for _, f := range pos {
		bin = binary.LittleEndian.AppendUint32(bin, math.Float32bits(f))
	}
	doc := map[string]any{
		"asset":  map[string]any{"version": "2.0"},
		"nodes":  []any{map[string]any{"mesh": 0}},
		"meshes": []any{map[string]any{"primitives": []any{map[string]any{"attributes": map[string]int{"POSITION": 0}, "mode": mode}}}},
		"accessors": []any{map[string]any{"bufferView": 0, "componentType": 5126, "count": 4, "type": "VEC3",
			"min": []float32{0, 0, 0}, "max": []float32{1, 1, 0}}},
		"bufferViews": []any{map[string]any{"buffer": 0, "byteLength": len(bin)}},
		"buffers":     []any{map[string]any{"byteLength": len(bin)}},
	}
	if edit != nil {
		edit(doc)
	}
	return glbtest.GLB(mustJSON(t, doc), bin)
}

func TestImportConvertsFansAndFlatNormals(t *testing.T) {
	for _, mode := range []int{5, 6} { // TRIANGLE_STRIP, TRIANGLE_FAN
		in, err := importBytes(t, "quad.glb", quad(t, mode, nil), nil)
		if err != nil {
			t.Fatalf("mode %d: %v", mode, err)
		}
		got := decoded(t, in)
		m := got["mesh/0"].(*assets.Mesh)
		// Flat normals give every corner its own vertex.
		if m.IndexCount() != 6 || m.VertexCount != 6 {
			t.Errorf("mode %d: %d indices %d vertices", mode, m.IndexCount(), m.VertexCount)
		}
		for v := range int(m.VertexCount) {
			if f := vertexFloats(m, v); f[3] != 0 || f[4] != 0 || f[5] != 1 {
				t.Errorf("mode %d vertex %d normal %v", mode, v, f[3:6])
			}
		}
		// No material: the default one is emitted and used.
		if def, ok := got["material/default"].(*assets.Material); !ok || def.Metallic != 1 || m.Materials[0] != in.GUIDOf(assets.KindMaterial, "material/default") {
			t.Errorf("mode %d: default material %+v", mode, def)
		}
	}
	in, err := importBytes(t, "points.glb", quad(t, 0, nil), nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(in.Warnings()) == 0 || !strings.Contains(in.Warnings()[0], "POINTS") {
		t.Errorf("points not warned about: %q", in.Warnings())
	}
	if _, ok := decoded(t, in)["mesh/0"]; ok {
		t.Error("a points-only mesh was baked")
	}
}

func TestImportDecomposesMatrices(t *testing.T) {
	// Translation (1, 2, 3), 90 degrees about +Y, scale 2; column-major.
	m := []float64{0, 0, -2, 0, 0, 2, 0, 0, 2, 0, 0, 0, 1, 2, 3, 1}
	glb := quad(t, 4, func(doc map[string]any) {
		doc["nodes"] = []any{map[string]any{"mesh": 0, "matrix": m}}
	})
	in, err := importBytes(t, "m.glb", glb, nil)
	if err != nil {
		t.Fatal(err)
	}
	n := decoded(t, in)[""].(*assets.Model).Nodes[0]
	s := float32(math.Sqrt2 / 2)
	if n.Translation != [3]float32{1, 2, 3} || !nearQuat(n.Rotation, [4]float32{0, s, 0, s}) || !nearQuat([4]float32{n.Scale[0], n.Scale[1], n.Scale[2], 0}, [4]float32{2, 2, 2, 0}) {
		t.Errorf("node %+v", n)
	}
}

func TestImportScaleSetting(t *testing.T) {
	in := bake.NewImportContext("cube.glb", testGUID, glbtest.Cube(), []byte(`{"scale": 0.01}`), assets.Limits{}, nil)
	if err := (bake.GLTFImporter{}).Import(context.Background(), in); err != nil {
		t.Fatal(err)
	}
	got := decoded(t, in)
	if b := got["mesh/0"].(*assets.Mesh).Bounds; b.Max[0] != float32(0.005) {
		t.Errorf("scaled bounds %v", b)
	}
	if tr := got[""].(*assets.Model).Nodes[0].Translation; tr != [3]float32{0, 0.01, 0} {
		t.Errorf("scaled translation %v", tr)
	}
	bad := bake.NewImportContext("cube.glb", testGUID, glbtest.Cube(), []byte(`{"scael": 2}`), assets.Limits{}, nil)
	if err := (bake.GLTFImporter{}).Import(context.Background(), bad); !errors.Is(err, assets.ErrUnsupported) {
		t.Errorf("misspelt setting: %v", err)
	}
}

// TestImportRejectsHostileFiles checks malformed files fail with a typed
// error before anything sized by the file is allocated (§15.15).
func TestImportRejectsHostileFiles(t *testing.T) {
	cases := []struct {
		name string
		glb  []byte
		want error
		msg  string
	}{
		{"node cycle", quad(t, 4, func(d map[string]any) {
			d["nodes"] = []any{map[string]any{"mesh": 0, "children": []int{1}}, map[string]any{"children": []int{0}}}
		}), assets.ErrCorrupt, "cycle"},
		{"own child", quad(t, 4, func(d map[string]any) {
			d["nodes"] = []any{map[string]any{"children": []int{0}}}
		}), assets.ErrCorrupt, "own child"},
		{"two parents", quad(t, 4, func(d map[string]any) {
			d["nodes"] = []any{map[string]any{"children": []int{2}}, map[string]any{"children": []int{2}}, map[string]any{}}
		}), assets.ErrCorrupt, "two parents"},
		{"huge count", quad(t, 4, func(d map[string]any) {
			d["accessors"].([]any)[0].(map[string]any)["count"] = 1 << 30
		}), assets.ErrLimit, "accessor 0"},
		{"short view", quad(t, 4, func(d map[string]any) {
			d["accessors"].([]any)[0].(map[string]any)["count"] = 400
		}), assets.ErrCorrupt, "too short"},
		{"required extension", quad(t, 4, func(d map[string]any) {
			d["extensionsRequired"] = []string{"EXT_unknown_compression"}
		}), assets.ErrUnsupported, "EXT_unknown_compression"},
		{"bad mesh index", quad(t, 4, func(d map[string]any) {
			d["nodes"] = []any{map[string]any{"mesh": 7}}
		}), assets.ErrCorrupt, "mesh 7"},
		{"index past vertices", func() []byte {
			doc, bin := splitGLB(t, quad(t, 4, nil))
			for _, x := range []uint16{0, 1, 9, 0} {
				bin = binary.LittleEndian.AppendUint16(bin, x)
			}
			doc["bufferViews"] = append(doc["bufferViews"].([]any), map[string]any{"buffer": 0, "byteOffset": 48, "byteLength": 6})
			doc["accessors"] = append(doc["accessors"].([]any), map[string]any{"bufferView": 1, "componentType": 5123, "count": 3, "type": "SCALAR"})
			doc["buffers"] = []any{map[string]any{"byteLength": len(bin)}}
			doc["meshes"].([]any)[0].(map[string]any)["primitives"].([]any)[0].(map[string]any)["indices"] = 1
			return glbtest.GLB(mustJSON(t, doc), bin)
		}(), assets.ErrCorrupt, "past 4 vertices"},
		{"buffer outside root", quad(t, 4, func(d map[string]any) {
			d["buffers"] = []any{map[string]any{"uri": "../../secret.bin", "byteLength": 48}}
		}), nil, ""},
		{"remote buffer", quad(t, 4, func(d map[string]any) {
			d["buffers"] = []any{map[string]any{"uri": "https://example.com/x.bin", "byteLength": 48}}
		}), assets.ErrUnsupported, "external URI"},
		{"truncated", glbtest.Cube()[:100], assets.ErrCorrupt, ""},
		{"LFS pointer", []byte("version https://git-lfs.github.com/spec/v1\noid sha256:abc\nsize 12\n"), assets.ErrUnsupported, "git lfs pull"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			_, err := importBytes(t, "models/x.glb", c.glb, nil)
			if err == nil {
				t.Fatal("imported")
			}
			if c.want != nil && !errors.Is(err, c.want) {
				t.Errorf("error %v, want %v", err, c.want)
			}
			if !strings.Contains(err.Error(), c.msg) {
				t.Errorf("error %q lacks %q", err, c.msg)
			}
		})
	}
}

func FuzzGLTFImport(f *testing.F) {
	f.Add(glbtest.Cube())
	f.Add([]byte(pointLightGLTF))
	f.Add(quad(f, 4, nil))
	f.Add(quad(f, 6, nil))
	f.Add(face(f, animate("CUBICSPLINE", scalars(0, 2), scalars(0, 0, 0, 1, 4, 0, -2, 0, 1, 1, 0, 0))))
	doc, _ := splitGLB(f, glbtest.Cube())
	f.Add(mustJSON(f, doc))
	f.Fuzz(func(t *testing.T, b []byte) {
		lim := assets.DefaultLimits()
		lim.MaxTextureSize = 256
		lim.MaxVertices = 1 << 16
		lim.MaxIndices = 3 << 16
		in := bake.NewImportContext("f.glb", testGUID, b, nil, lim, nil)
		if err := (bake.GLTFImporter{}).Import(context.Background(), in); err != nil {
			return
		}
		for _, o := range in.Outputs() {
			if _, _, err := assets.Decode(o.Data, lim); err != nil {
				t.Fatalf("output %q does not decode: %v", o.Name, err)
			}
		}
	})
}

func encodePNG(t testing.TB, rgba []byte, w, h int) []byte {
	t.Helper()
	img := &image.NRGBA{Pix: rgba, Stride: 4 * w, Rect: image.Rect(0, 0, w, h)}
	var b bytes.Buffer
	if err := png.Encode(&b, img); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

// TestImportBlenderCrate imports a real Blender export (testdata/
// blender-crate.py makes it): a crate with two materials, one mesh with a
// submesh per material, and a pillar parented to it, converted from
// Blender's Z up to Y up.
func TestImportBlenderCrate(t *testing.T) {
	b, err := os.ReadFile("testdata/blender-crate.glb")
	if err != nil {
		t.Fatal(err)
	}
	in, err := importBytes(t, "models/blender-crate.glb", b, nil)
	if err != nil {
		t.Fatal(err)
	}
	if w := in.Warnings(); len(w) != 0 {
		t.Errorf("warnings: %q", w)
	}
	got := decoded(t, in)
	model, ok := got[""].(*assets.Model)
	if !ok || len(model.Nodes) != 2 {
		t.Fatalf("model %+v", got[""])
	}
	crate, pillar := model.Nodes[0], model.Nodes[1]
	if crate.Name != "Crate" || crate.Parent != -1 || crate.Translation != [3]float32{0, 0.5, 0} {
		t.Errorf("crate node %+v", crate)
	}
	if pillar.Name != "Pillar" || pillar.Parent != 0 || pillar.Translation != [3]float32{0.3, 1, -0.3} {
		t.Errorf("pillar node %+v (Blender's +Y is glTF's -Z)", pillar)
	}
	mats := map[assets.GUID]string{}
	for name, a := range got {
		if m, ok := a.(*assets.Material); ok {
			mats[in.GUIDOf(assets.KindMaterial, name)] = m.Name
		}
	}
	var mesh *assets.Mesh
	for name, a := range got {
		if m, ok := a.(*assets.Mesh); ok && in.GUIDOf(assets.KindMesh, name) == crate.Mesh {
			mesh = m
		}
	}
	if mesh == nil || len(mesh.Submeshes) != 2 {
		t.Fatalf("crate mesh %+v", mesh)
	}
	sides, top := mesh.Submeshes[0], mesh.Submeshes[1]
	if mats[mesh.Materials[sides.Material]] != "Wood" || sides.IndexCount != 30 {
		t.Errorf("sides submesh %+v uses %q", sides, mats[mesh.Materials[sides.Material]])
	}
	if mats[mesh.Materials[top.Material]] != "RedPaint" || top.IndexCount != 6 || top.Bounds.Min[1] != 0.5 {
		t.Errorf("top submesh %+v uses %q", top, mats[mesh.Materials[top.Material]])
	}
}
