package character

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/qmuntal/gltf"
	"github.com/qmuntal/gltf/modeler"
)

// An export keeps the texture transforms of its materials, which packed UVs
// need to have their size, and declares the vertices it copies packed.
func TestExportKeepsTextureTransform(t *testing.T) {
	root, _ := sampleCast(t)
	const transform = `{"offset":[0.25,0.5],"rotation":0.5,"scale":[2,4],"texCoord":0}`
	c, err := LoadCast(root, "characters/ana.character")
	if err != nil {
		t.Fatal(err)
	}
	file, _, err := SplitPart(c.Preset.Parts[0])
	if err != nil {
		t.Fatal(err)
	}
	name := filepath.Join(root, filepath.FromSlash(file))
	data, err := os.ReadFile(name)
	if err != nil {
		t.Fatal(err)
	}
	doc, err := decodePart(data)
	if err != nil {
		t.Fatal(err)
	}
	image, err := modeler.WriteImage(doc, "dot", "image/png", bytes.NewReader([]byte("\x89PNG\r\n\x1a\n")))
	if err != nil {
		t.Fatal(err)
	}
	doc.Textures = append(doc.Textures, &gltf.Texture{Source: &image})
	index := len(doc.Textures) - 1
	ext := func() gltf.Extensions {
		return gltf.Extensions{"KHR_texture_transform": json.RawMessage(transform), "EXT_other": json.RawMessage(`{"index":0}`)}
	}
	doc.Materials = append(doc.Materials, &gltf.Material{
		Name: "Packed",
		PBRMetallicRoughness: &gltf.PBRMetallicRoughness{
			BaseColorTexture:         &gltf.TextureInfo{Index: index, Extensions: ext()},
			MetallicRoughnessTexture: &gltf.TextureInfo{Index: index, Extensions: ext()},
		},
		EmissiveTexture:  &gltf.TextureInfo{Index: index},
		NormalTexture:    &gltf.NormalTexture{Index: &index, Extensions: ext()},
		OcclusionTexture: &gltf.OcclusionTexture{Index: &index, Extensions: ext()},
	})
	doc.ExtensionsUsed = append(doc.ExtensionsUsed, "KHR_texture_transform", "KHR_mesh_quantization")
	doc.ExtensionsRequired = append(doc.ExtensionsRequired, "KHR_texture_transform", "KHR_mesh_quantization")
	material := len(doc.Materials) - 1
	for _, m := range doc.Meshes {
		for _, p := range m.Primitives {
			p.Material = &material
			n := doc.Accessors[p.Attributes[gltf.POSITION]].Count
			p.Attributes[gltf.TEXCOORD_0] = modeler.WriteAccessor(doc, gltf.TargetArrayBuffer, make([][2]uint16, n))
		}
	}
	var b bytes.Buffer
	enc := gltf.NewEncoder(&b)
	enc.AsBinary = filepath.Ext(name) == ".glb"
	if err := enc.Encode(doc); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(name, b.Bytes(), 0o644); err != nil {
		t.Fatal(err)
	}

	if c, err = LoadCast(root, "characters/ana.character"); err != nil {
		t.Fatal(err)
	}
	b.Reset()
	if _, err := c.Export(&b, ExportOptions{}); err != nil {
		t.Fatal(err)
	}
	out, err := decodePart(b.Bytes())
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"KHR_texture_transform", "KHR_mesh_quantization"} {
		if !slices.Contains(out.ExtensionsUsed, name) || !slices.Contains(out.ExtensionsRequired, name) {
			t.Errorf("%s is not declared: used %v, required %v", name, out.ExtensionsUsed, out.ExtensionsRequired)
		}
	}
	i := slices.IndexFunc(out.Materials, func(m *gltf.Material) bool { return m.Name == "Packed" })
	if i < 0 {
		t.Fatal("the material is not in the export")
	}
	m := out.Materials[i]
	for slot, ext := range map[string]gltf.Extensions{
		"base colour":        m.PBRMetallicRoughness.BaseColorTexture.Extensions,
		"metallic-roughness": m.PBRMetallicRoughness.MetallicRoughnessTexture.Extensions,
		"normal":             m.NormalTexture.Extensions,
		"occlusion":          m.OcclusionTexture.Extensions,
	} {
		if got, err := json.Marshal(ext); err != nil || string(got) != `{"KHR_texture_transform":`+transform+`}` {
			t.Errorf("%s: %s %v", slot, got, err)
		}
	}
	if len(m.EmissiveTexture.Extensions) != 0 {
		t.Errorf("emissive: %v", m.EmissiveTexture.Extensions)
	}
}

// A file of plain floats needs no extension.
func TestExportDeclaresNoExtension(t *testing.T) {
	_, c := sampleCast(t)
	var b bytes.Buffer
	if _, err := c.Export(&b, ExportOptions{}); err != nil {
		t.Fatal(err)
	}
	out, err := decodePart(b.Bytes())
	if err != nil {
		t.Fatal(err)
	}
	if len(out.ExtensionsRequired) != 0 {
		t.Errorf("required %v", out.ExtensionsRequired)
	}
}
