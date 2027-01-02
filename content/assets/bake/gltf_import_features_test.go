package bake_test

import (
	"context"
	"errors"
	"fmt"
	"math"
	"os"
	"strings"
	"testing"

	"github.com/trogonengine/trogon/content/assets/bake"
	"github.com/trogonengine/trogon/foundation/core/contracts/assets"
)

func TestCompressedGeometry(t *testing.T) {
	for _, tc := range []struct{ file, ext, body string }{
		{"triangle.drc", "KHR_draco_mesh_compression", `
            "buffers":[{"uri":"input.bin","byteLength":%[1]d}],
            "bufferViews":[{"buffer":0,"byteLength":%[1]d}],
            "accessors":[{"componentType":5126,"count":3,"type":"VEC3"},{"componentType":5123,"count":3,"type":"SCALAR"}],
            "meshes":[{"primitives":[{"attributes":{"POSITION":0},"indices":1,"extensions":{"KHR_draco_mesh_compression":{"bufferView":0,"attributes":{"POSITION":0}}}}]}]`},
		{"triangle.meshopt", "EXT_meshopt_compression", `
            "buffers":[{"byteLength":36,"extensions":{"EXT_meshopt_compression":{"fallback":true}}},{"uri":"input.bin","byteLength":%[1]d}],
            "bufferViews":[{"buffer":0,"byteLength":36,"byteStride":12,"extensions":{"EXT_meshopt_compression":{"buffer":1,"byteLength":%[1]d,"byteStride":12,"count":3,"mode":"ATTRIBUTES"}}}],
            "accessors":[{"bufferView":0,"componentType":5126,"count":3,"type":"VEC3"}],
            "meshes":[{"primitives":[{"attributes":{"POSITION":0}}]}]`},
	} {
		t.Run(tc.ext, func(t *testing.T) {
			data, err := os.ReadFile("testdata/" + tc.file)
			if err != nil {
				t.Fatal(err)
			}
			files := map[string][]byte{"input.bin": data}
			doc := fmt.Sprintf(`{"asset":{"version":"2.0"},"extensionsRequired":[%[1]q],"extensionsUsed":[%[1]q],"nodes":[{"mesh":0}],`, tc.ext) + fmt.Sprintf(tc.body, len(data)) + "}"
			in, err := importBytes(t, "compressed.gltf", []byte(doc), files)
			if err != nil {
				t.Fatal(err)
			}
			mesh := decoded(t, in)["mesh/0"].(*assets.Mesh)
			if mesh.VertexCount != 3 || len(mesh.Indices) != 6 {
				t.Fatal(mesh.VertexCount, len(mesh.Indices))
			}
			var sum [3]float32
			for i := range 3 {
				v := vertexFloats(mesh, i)
				for j := range sum {
					sum[j] += v[j]
				}
			}
			if sum != [3]float32{1, 1, 0} {
				t.Fatal(sum)
			}
			files["input.bin"] = make([]byte, len(data))
			if _, err = importBytes(t, "bad.gltf", []byte(doc), files); !errors.Is(err, assets.ErrCorrupt) {
				t.Fatal(err)
			}
		})
	}
}

func TestBasisUniversal(t *testing.T) {
	data, err := os.ReadFile("testdata/tile.ktx2")
	if err != nil {
		t.Fatal(err)
	}
	tex, _, err := bake.ImportKTX2("tile", data, bake.TextureSettings{Compression: "none"}, assets.DefaultLimits())
	if err != nil {
		t.Fatal(err)
	}
	if tex.Width != 8 || tex.Height != 8 || tex.Mips[0][0] < 180 || tex.Mips[0][1] > 85 || tex.Mips[0][2] > 60 {
		t.Fatal(tex.Mips[0][:4])
	}
	doc := []byte(`{"asset":{"version":"2.0"},"extensionsUsed":["KHR_texture_basisu"],"extensionsRequired":["KHR_texture_basisu"],
        "images":[{"uri":"tile.ktx2","mimeType":"image/ktx2"}],"textures":[{"extensions":{"KHR_texture_basisu":{"source":0}}}],
        "materials":[{"pbrMetallicRoughness":{"baseColorTexture":{"index":0}}}],"nodes":[{}]}`)
	in, err := importBytes(t, "tile.gltf", doc, map[string][]byte{"tile.ktx2": data})
	if err != nil {
		t.Fatal(err)
	}
	out := decoded(t, in)
	mat := out["material/0"].(*assets.Material)
	if mat.Textures[assets.SlotBaseColor].Texture.IsZero() || len(out) != 3 {
		t.Fatal(out)
	}
	lim := assets.DefaultLimits()
	lim.MaxTextureSize = 2
	if _, _, err := bake.ImportKTX2("too large", data, bake.TextureSettings{}, lim); !errors.Is(err, assets.ErrLimit) {
		t.Fatal(err)
	}
}

func TestBasisFallback(t *testing.T) {
	doc := `{"asset":{"version":"2.0"},"extensionsUsed":["KHR_texture_basisu"],
	    "images":[{"uri":"fallback.png"},{"uri":"tile.ktx2"}],
	    "textures":[{"source":0,"extensions":{"KHR_texture_basisu":{"source":1}}}],
	    "materials":[{"pbrMetallicRoughness":{"baseColorTexture":{"index":0}}}],"nodes":[{}]}`
	png := encodePNG(t, make([]byte, 4*4*4), 4, 4)
	files := map[string][]byte{"fallback.png": png, "tile.ktx2": png}
	required := strings.Replace(doc, `"extensionsUsed"`, `"extensionsRequired"`, 1)
	if _, err := importBytes(t, "invalid.gltf", []byte(required), files); !errors.Is(err, assets.ErrCorrupt) {
		t.Fatalf("accepted a PNG as Basis KTX2: %v", err)
	}
	t.Setenv("PATH", t.TempDir())
	delete(files, "tile.ktx2")
	in, err := importBytes(t, "optional.gltf", []byte(doc), files)
	if err != nil {
		t.Fatal(err)
	}
	if len(in.Warnings()) != 1 || len(decoded(t, in)) != 3 {
		t.Fatal(in.Warnings())
	}
}

func TestCameraAndLayers(t *testing.T) {
	doc := `{"asset":{"version":"2.0"},"cameras":[
      {"name":"lens","type":"perspective","perspective":{"yfov":1,"znear":0.2,"aspectRatio":2}},
      {"type":"orthographic","orthographic":{"xmag":3,"ymag":2,"znear":0,"zfar":100}}],
      "nodes":[{"camera":0,"translation":[0,0,4],"children":[1]},{"camera":1}],
      "extensionsRequired":["KHR_materials_anisotropy","KHR_materials_volume","KHR_materials_sheen","KHR_materials_dispersion"],
      "materials":[{"extensions":{
        "KHR_materials_anisotropy":{"anisotropyStrength":0.75},
        "KHR_materials_sheen":{"sheenColorFactor":[0.3,0.3,0.3]},
        "KHR_materials_transmission":{"transmissionFactor":1},
        "KHR_materials_dispersion":{"dispersion":0.5},
        "KHR_materials_volume":{"thicknessFactor":2,"attenuationColor":[0.5,1,1],"attenuationDistance":2}}}]}`
	in := bake.NewImportContext("rig.gltf", testGUID, []byte(doc), []byte(`{"scale":0.5}`), assets.Limits{}, nil)
	if err := (bake.GLTFImporter{}).Import(context.Background(), in); err != nil {
		t.Fatal(err)
	}
	bake.CheckListing(t, bake.GLTFImporter{}, in)
	out := decoded(t, in)
	nodes := out[""].(*assets.Model).Nodes
	p, o := nodes[0].Camera, nodes[1].Camera
	if p == nil || p.FovY != 1 || p.Near != .1 || p.Aspect != 2 || p.Far != 0 || p.Name != "lens" || nodes[0].Translation[2] != 2 || nodes[1].Parent != 0 {
		t.Fatal(nodes, p)
	}
	if o == nil || o.Kind != assets.ModelCameraOrthographic || o.XMag != 1.5 || o.YMag != 1 || o.Far != 50 {
		t.Fatal(o)
	}
	m := out["material/0"].(*assets.Material)
	if !m.Optics.SolidGlass || m.Optics.AbbeNumber != 40 || m.Sheen != .3 || m.Anisotropy != .75 || m.Thickness != 1 || math.Abs(float64(m.Absorption[0])-math.Ln2) > 1e-5 || len(in.Warnings()) > 0 {
		t.Fatal(m, in.Warnings())
	}
	for from, to := range map[string]string{`"camera":1`: `"camera":7`, `"zfar":100`: `"zfar":0`, `"znear":0.2`: `"znear":0`, `"attenuationDistance":2`: `"attenuationDistance":0`, `"dispersion":0.5`: `"dispersion":-1`} {
		if _, err := importBytes(t, "bad.gltf", []byte(strings.Replace(doc, from, to, 1)), nil); !errors.Is(err, assets.ErrCorrupt) {
			t.Fatal(from, err)
		}
	}
}

func TestBasisContainers(t *testing.T) {
	for _, file := range []string{"tile.basis", "tile-uastc.ktx2", "tile.ktx2"} {
		src, err := os.ReadFile("testdata/" + file)
		if err != nil {
			t.Fatal(err)
		}
		rgba, w, h, err := bake.DecodeImage(src, assets.DefaultLimits())
		if err != nil || w != 8 || h != 8 || len(rgba) != 256 || rgba[0] < 180 || rgba[1] > 90 || rgba[2] > 60 || rgba[3] != 255 {
			t.Fatal(file, w, h, err)
		}
	}
}

func TestGLTFLayerOptics(t *testing.T) {
	const doc = `{"asset":{"version":"2.0"},"nodes":[{}],
	"extensionsRequired":["KHR_materials_specular","KHR_materials_ior","KHR_materials_unlit"],
	"materials":[
		{"extensions":{
			"KHR_materials_clearcoat":{"clearcoatFactor":0.7,"clearcoatRoughnessFactor":0.6},
			"KHR_materials_sheen":{"sheenColorFactor":[0.2,0.4,0.8],"sheenRoughnessFactor":0.37},
			"KHR_materials_anisotropy":{"anisotropyStrength":0.75,"anisotropyRotation":1.57079632679},
			"KHR_materials_ior":{"ior":1.5},
			"KHR_materials_specular":{"specularFactor":0.5,"specularColorFactor":[1,0.5,0.25]},
			"KHR_materials_transmission":{"transmissionFactor":0.35}
		}},
		{"alphaMode":"MASK","doubleSided":true,"extensions":{"KHR_materials_unlit":{}},
		 "pbrMetallicRoughness":{"baseColorFactor":[1,0.5,0,1]}},
		{"extensions":{"KHR_materials_ior":{"ior":2}}}]}`
	in, err := importBytes(t, "optics.gltf", []byte(doc), nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(in.Warnings()) > 0 {
		t.Fatal(in.Warnings())
	}
	out := decoded(t, in)
	m := out["material/0"].(*assets.Material)
	d := m.MaterialDesc(nil)
	o := d.Params.Optics
	if o != m.Optics || !o.UseDielectricF0 || o.DielectricF0 != [3]float32{.02, .01, .005} ||
		o.CoatRoughness != .6 || o.SheenTint != [3]float32{.25, .5, 1} || o.SheenRoughness != .37 ||
		o.AnisotropyRotation != float32(math.Pi/2) || o.Transmission != .35 || m.GlassIOR != 1.5 ||
		m.Clearcoat != .7 || m.Sheen != .8 || m.Anisotropy != .75 {
		t.Fatal(d.Params)
	}
	unlit := out["material/1"].(*assets.Material)
	flat := unlit.MaterialDesc(nil)
	if !flat.DoubleSided || len(flat.Features) != 1 || flat.Features[0] != assets.FeatureUnlit || unlit.AlphaMode != assets.AlphaMask || flat.Params.BaseColor[1] != .5 {
		t.Fatal(flat)
	}
	opaque := out["material/2"].(*assets.Material)
	if opaque.GlassIOR != 0 || !opaque.Optics.UseDielectricF0 || opaque.Optics.DielectricF0[1] != float32(1.0/9) {
		t.Fatal(opaque)
	}
	for _, bad := range []string{"0.37", "0.35", "0.6", "0.75"} {
		if _, err := importBytes(t, "bad.gltf", []byte(strings.Replace(doc, bad, "1.2", 1)), nil); !errors.Is(err, assets.ErrCorrupt) {
			t.Fatal(bad, err)
		}
	}
}

func TestGLTFPackedLayerTextures(t *testing.T) {
	doc := `{"asset":{"version":"2.0"},"nodes":[{}],
	"images":[{"uri":"base.png"},{"uri":"layers.png"},{"uri":"glass.png"}],
	"textures":[{"source":0},{"source":1},{"source":2}],
	"materials":[{"occlusionTexture":{"index":0},
		"pbrMetallicRoughness":{"metallicRoughnessTexture":{"index":0,"texCoord":1}},
		"extensions":{
			"KHR_materials_clearcoat":{"clearcoatFactor":1,"clearcoatRoughnessFactor":0.5,"clearcoatTexture":{"index":1},"clearcoatRoughnessTexture":{"index":1}},
			"KHR_materials_specular":{"specularTexture":{"index":1}},
			"KHR_materials_transmission":{"transmissionFactor":0.8,"transmissionTexture":{"index":2,"texCoord":1}},
			"KHR_materials_volume":{"thicknessFactor":1,"thicknessTexture":{"index":2,"texCoord":1}}
		}},{"extensions":{"KHR_materials_clearcoat":{"clearcoatFactor":1,"clearcoatTexture":{"index":1,"texCoord":1}},
			"KHR_materials_transmission":{"transmissionFactor":1,"transmissionTexture":{"index":2}}}}]}`
	files := map[string][]byte{
		"base.png":   encodePNG(t, []byte{10, 20, 30, 255, 11, 21, 31, 255}, 2, 1),
		"layers.png": encodePNG(t, []byte{40, 50, 60, 70, 41, 51, 61, 71}, 2, 1),
		"glass.png":  encodePNG(t, []byte{80, 90, 100, 255}, 1, 1),
	}
	in := bake.NewImportContext("maps.gltf", testGUID, []byte(doc), []byte(`{"compression":"none"}`), assets.Limits{}, func(p string) ([]byte, error) { return files[p], nil })
	if err := (bake.GLTFImporter{}).Import(context.Background(), in); err != nil {
		t.Fatal(err)
	}
	bake.CheckListing(t, bake.GLTFImporter{}, in)
	if len(in.Warnings()) != 0 {
		t.Fatal(in.Warnings())
	}
	out := decoded(t, in)
	for _, tc := range []struct {
		index int
		slot  assets.TextureSlot
		uv    uint8
		rgba  []byte
	}{
		{0, assets.SlotOcclusion, 0, []byte{10, 40, 50, 70, 11, 41, 51, 71}},
		{0, assets.SlotMetallicRoughness, 1, []byte{80, 20, 30, 90, 80, 21, 31, 90}},
		{1, assets.SlotOcclusion, 1, []byte{255, 40, 255, 255, 255, 41, 255, 255}},
		{1, assets.SlotMetallicRoughness, 0, []byte{80, 255, 255, 255}},
	} {
		m := out[fmt.Sprintf("material/%d", tc.index)].(*assets.Material)
		key := fmt.Sprintf("layers/%d/%s", tc.index, tc.slot)
		tx := out[key].(*assets.Texture)
		ref := m.Textures[tc.slot]
		p := m.MaterialDesc(nil).Params.Optics
		if !p.PackedCoat || !p.PackedGlass || ref.Texture != in.GUIDOf(assets.KindTexture, key) || ref.TexCoord != tc.uv || tx.Format != assets.TexRGBA8 || string(tx.Mips[0]) != string(tc.rgba) {
			t.Fatalf("%s: params %+v, ref %+v, rgba %v", key, p, ref, tx.Mips[0])
		}
	}
	for _, bad := range []string{`{}`, `{"index":-1}`, `{"index":3}`} {
		invalid := strings.Replace(doc, `"clearcoatTexture":{"index":1}`, `"clearcoatTexture":`+bad, 1)
		if _, err := importBytes(t, "maps.gltf", []byte(invalid), files); !errors.Is(err, assets.ErrCorrupt) {
			t.Fatalf("%s: %v", bad, err)
		}
	}
}

func TestGLTFCoatTextureTransform(t *testing.T) {
	out, warnings := bakeOK(t, triangle(t, func(g *glb, _, prim, mat map[string]any) {
		attrs := prim["attributes"].(map[string]any)
		attrs["TEXCOORD_0"] = g.vec2s(0, 0, 1, 0, 0, 1)
		attrs["TEXCOORD_1"] = g.vec2s(0, 0, 1, 0, 0, 1)
		xf := map[string]any{"texCoord": 1, "scale": []float64{2, 3}}
		ti := map[string]any{"index": 0, "extensions": map[string]any{"KHR_texture_transform": xf}}
		mat["extensions"] = map[string]any{"KHR_materials_clearcoat": map[string]any{"clearcoatFactor": 1, "clearcoatTexture": ti}}
	}))
	if warnings != "" {
		t.Fatal(warnings)
	}
	m := out["mesh/0"].(*assets.Mesh)
	if got := attr(t, m, assets.AttrUV1, 1, 2); !near32(got, []float32{2, 0}, 0) {
		t.Fatal(got)
	}
	if got := out["material/0"].(*assets.Material).Textures[assets.SlotOcclusion].TexCoord; got != 1 {
		t.Fatal(got)
	}
}

func TestGLTFThinFilm(t *testing.T) {
	const doc = `{"asset":{"version":"2.0"},"nodes":[{}],"extensionsRequired":["KHR_materials_iridescence"],"materials":[
		{"extensions":{"KHR_materials_iridescence":{"iridescenceFactor":0.8,"iridescenceIor":1.45,"iridescenceThicknessMaximum":520}}},
		{"extensions":{"KHR_materials_iridescence":{"iridescenceFactor":1}}},
		{"extensions":{"KHR_materials_iridescence":{}}}]}`
	in, err := importBytes(t, "film.gltf", []byte(doc), nil)
	if err != nil || len(in.Warnings()) != 0 {
		t.Fatal(err, in.Warnings())
	}
	out := decoded(t, in)
	for i, want := range [][3]float32{{.8, 1.45, 520}, {1, 1.3, 400}, {}} {
		o := out[fmt.Sprintf("material/%d", i)].(*assets.Material).Optics
		if [3]float32{o.Film, o.FilmIOR, o.FilmThickness} != want {
			t.Error(i, o)
		}
	}
	for from, to := range map[string]string{"0.8": "1.8", "1.45": "0.5", "520": "-1"} {
		if _, err := importBytes(t, "bad.gltf", []byte(strings.Replace(doc, from, to, 1)), nil); !errors.Is(err, assets.ErrCorrupt) {
			t.Error(from, err)
		}
	}
}

// The film's maps lie beside the occlusion, and a surface graph reads them.
func TestGLTFFilmTextures(t *testing.T) {
	const doc = `{"asset":{"version":"2.0"},"nodes":[{}],
	"images":[{"uri":"ao.png"},{"uri":"film.png"}],"textures":[{"source":0},{"source":1}],
	"materials":[{"occlusionTexture":{"index":0},"extensions":{"KHR_materials_iridescence":{"iridescenceFactor":0.5,"iridescenceThicknessMinimum":150,"iridescenceThicknessMaximum":600,
			"iridescenceTexture":{"index":1},"iridescenceThicknessTexture":{"index":1}}}},
		{"extensions":{"KHR_materials_iridescence":{"iridescenceFactor":1,"iridescenceThicknessTexture":{"index":1}}}},
		{"extensions":{"KHR_materials_iridescence":{"iridescenceThicknessTexture":{"index":1}}}}]}`
	files := map[string][]byte{"ao.png": encodePNG(t, []byte{10, 20, 30, 255}, 1, 1), "film.png": encodePNG(t, []byte{40, 50, 60, 255}, 1, 1)}
	in, err := importBytes(t, "film.gltf", []byte(doc), files)
	if err != nil || strings.Contains(fmt.Sprint(in.Warnings()), "iridescence") {
		t.Fatal(err, in.Warnings())
	}
	out := decoded(t, in)
	m := out["material/0"].(*assets.Material)
	if m.Surface == nil || m.Optics.PackedCoat || len(m.Surface.Outputs) != 2 {
		t.Fatalf("material %+v, surface %+v", m.Optics, m.Surface)
	}
	if v := [3]float32{m.Surface.Nodes[1].Value, m.Surface.Nodes[4].Value, m.Surface.Nodes[5].Value}; v != [3]float32{.5, 150, 600} {
		t.Errorf("film factors %v", v)
	}
	if px := out["layers/0/occlusion"].(*assets.Texture); px.Width != 1 || m.Textures[assets.SlotOcclusion].Texture != in.GUIDOf(assets.KindTexture, "layers/0/occlusion") {
		t.Errorf("texture %+v", m.Textures[assets.SlotOcclusion])
	}
	if s := out["material/1"].(*assets.Material).Surface; s == nil || len(s.Outputs) != 1 || s.Outputs["film_thickness"] == 0 || s.Nodes[4].Value != 100 {
		t.Errorf("a thickness alone gives %+v", s)
	}
	if s := out["material/2"].(*assets.Material).Surface; s != nil {
		t.Errorf("a film that is off gives %+v", s)
	}
}
