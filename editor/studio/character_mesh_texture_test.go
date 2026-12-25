package studio

import (
	"bytes"
	"encoding/base64"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"os"
	"path/filepath"
	"testing"

	"github.com/qmuntal/gltf"
	"github.com/qmuntal/gltf/modeler"
	"github.com/trogonengine/trogon/characters"
	"github.com/trogonengine/trogon/editor/character"
)

func meshTestImage(t *testing.T, img image.Image) []byte {
	t.Helper()
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func TestMeshTexture(t *testing.T) {
	for _, name := range []string{"patch.gltf", "patch.glb"} {
		t.Run(name, func(t *testing.T) {
			d := gltf.NewDocument()
			d.Asset.Copyright = "Trogon Studio test"
			d.Nodes = []*gltf.Node{{Name: "hips"}, {Name: "patch", Mesh: gltf.Index(0), Skin: gltf.Index(0), Extras: map[string]any{"slot": "body"}}}
			d.Skins = []*gltf.Skin{{Joints: []int{0}}}
			d.Scenes[0].Nodes = []int{0, 1}
			attrs := gltf.PrimitiveAttributes{
				gltf.POSITION:   modeler.WritePosition(d, [][3]float32{{-1, 1, 0}, {1, 1, 0}, {-1, -1, 0}, {1, -1, 0}}),
				gltf.JOINTS_0:   modeler.WriteJoints(d, make([][4]uint8, 4)),
				gltf.WEIGHTS_0:  modeler.WriteWeights(d, [][4]float32{{1}, {1}, {1}, {1}}),
				gltf.TEXCOORD_0: modeler.WriteTextureCoord(d, make([][2]float32, 4)),
				"TEXCOORD_1":    modeler.WriteTextureCoord(d, [][2]uint16{{0, 0}, {65535, 0}, {0, 65535}, {65535, 65535}}),
			}
			prim := &gltf.Primitive{Attributes: attrs, Material: gltf.Index(0), Indices: gltf.Index(modeler.WriteIndices(d, []uint16{0, 1, 2, 1, 3, 2}))}
			d.Meshes = []*gltf.Mesh{{Primitives: []*gltf.Primitive{prim}}}
			d.Materials = []*gltf.Material{{AlphaMode: gltf.AlphaMask, PBRMetallicRoughness: &gltf.PBRMetallicRoughness{
				BaseColorFactor: &[4]float64{.25, 1, 1, .5}, BaseColorTexture: &gltf.TextureInfo{TexCoord: 1},
			}}}
			d.Textures = []*gltf.Texture{{Sampler: gltf.Index(0), Source: gltf.Index(0)}}
			d.Samplers = []*gltf.Sampler{{MagFilter: gltf.MagNearest}}
			img := image.NewNRGBA(image.Rect(0, 0, 2, 2))
			copy(img.Pix, []byte{255, 0, 0, 255, 0, 255, 0, 255, 0, 0, 255, 255, 255, 255, 255, 254})
			data := meshTestImage(t, img)
			var buf bytes.Buffer
			enc := gltf.NewEncoder(&buf)
			enc.AsBinary = filepath.Ext(name) == ".glb"
			if enc.AsBinary {
				if _, err := modeler.WriteImage(d, "patch", "image/png", bytes.NewReader(data)); err != nil {
					t.Fatal(err)
				}
			} else {
				d.Images = []*gltf.Image{{URI: "data:image/png;base64," + base64.StdEncoding.EncodeToString(data)}}
				d.Buffers[0].EmbeddedResource()
			}
			if err := enc.Encode(d); err != nil {
				t.Fatal(err)
			}
			root := t.TempDir()
			if err := os.WriteFile(filepath.Join(root, name), buf.Bytes(), 0600); err != nil {
				t.Fatal(err)
			}
			asm, err := character.Assemble(os.DirFS(root), &character.Preset{ID: "test", Rig: characters.Rig{ID: "rig", Slots: []characters.Slot{{ID: "body"}}}, Parts: []string{name + "#patch"}})
			if err != nil {
				t.Fatal(err)
			}
			src, err := readCharacterMesh(root, asm)
			if err != nil {
				t.Fatal(err)
			}
			m := characterMesh{sources: src, img: image.NewRGBA(image.Rect(0, 0, 100, 100)), depth: make([]float32, 10000)}
			if !m.pose(nil, nil, true) || !m.draw() {
				t.Fatal("could not draw patch")
			}
			// A second triangle behind the patch must be visible only
			// through the bottom-right texel (alpha 254/255 times .5).
			m.triangle(vec{0, 0, -1}, vec{210, 0, -1}, vec{0, 210, -1}, &meshPart{color: 0xffff00}, nil, defaultMeshLighting().light())
			for pt, rgb := range map[image.Point]uint32{
				{25, 25}: 0x890000, {75, 25}: 0x00ff00, {25, 75}: 0x0000ff, {75, 75}: 0xffff00,
			} {
				got := m.img.RGBAAt(pt.X, pt.Y)
				want := shade(rgb, float64(float32(.45)+float32(.66)*float32(.60)))
				if got != (color.RGBA{R: want.R, G: want.G, B: want.B, A: 255}) {
					t.Errorf("at %v got %v want %v", pt, got, want)
				}
			}
		})
	}
}

func TestMeshTextureSampler(t *testing.T) {
	img := image.NewNRGBA(image.Rect(0, 0, 2, 2))
	copy(img.Pix, []byte{255, 0, 0, 0, 0, 255, 0, 255, 0, 0, 255, 255, 255, 255, 255, 255})
	tex := meshTexture{img: img, factor: [4]float32{1, 1, 1, 1}, coords: [][2]float32{{0, 0}, {2, 0}, {0, 2}}}
	tex.sampler.MinFilter = gltf.MinNearestMipMapNearest
	uv := tex.project([]uint32{0, 1, 2}, vec{1, 0, 0}, vec{0, 1, 0}, 1)
	if !uv.nearest {
		t.Fatal("expected nearest minification")
	}
	// Opaque materials ignore image alpha, even if zero.
	if rgb, _, ok := tex.sample(uv, .25, .25); rgb != 0xff0000 || !ok {
		t.Fatal(rgb, ok)
	}
	if rgb, _, _ := tex.sample(uv, -.25, 1.25); rgb != 0x00ff00 {
		t.Fatal("repeat", rgb)
	}
	tex.sampler.WrapS, tex.sampler.WrapT = gltf.WrapClampToEdge, gltf.WrapMirroredRepeat
	if rgb, _, _ := tex.sample(uv, -.25, 1.25); rgb != 0x0000ff {
		t.Fatal("clamp and mirror", rgb)
	}
	if rgb, _, _ := tex.sample(uv, 1.25, -.25); rgb != 0x00ff00 {
		t.Fatal("negative mirror", rgb)
	}
	tex.sampler.WrapS = gltf.WrapRepeat
	uv = tex.project([]uint32{0, 1, 2}, vec{10, 0, 0}, vec{0, 10, 0}, .01)
	if rgb, _, _ := tex.sample(uv, 0, .25); rgb != 0xbcbc00 {
		t.Fatalf("linear seam: %06x", rgb)
	}
}

func TestMeshTextureLimits(t *testing.T) {
	d := gltf.NewDocument()
	var b meshBudget
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, image.NewGray(image.Rect(0, 0, 4, 2)), nil); err != nil {
		t.Fatal(err)
	}
	im := &gltf.Image{URI: "data:image/jpeg;base64," + base64.StdEncoding.EncodeToString(buf.Bytes())}
	img, err := b.textureImage(d, im)
	if err != nil {
		t.Fatal(err)
	}
	if next, err := b.textureImage(d, im); err != nil || next != img || b.pixels != 8 {
		t.Fatal("shared texture decoded again")
	}
	oversized := meshTestImage(t, image.NewGray(image.Rect(0, 0, 4097, 1)))
	for _, im := range []*gltf.Image{
		{URI: "external.png"}, {URI: "data:image/png;base64,AAAA"}, {BufferView: gltf.Index(0)},
		{URI: "data:image/png;base64," + base64.StdEncoding.EncodeToString(oversized)},
	} {
		if _, err := b.textureImage(d, im); err == nil {
			t.Fatal("invalid preview image accepted")
		}
	}
	b.pixels = 4096*4096 - 1
	if _, err := b.textureImage(d, &gltf.Image{URI: im.URI}); err == nil {
		t.Fatal("total pixel budget exceeded")
	}
}

func TestMeshTextureMissingData(t *testing.T) {
	d := gltf.NewDocument()
	m := &gltf.Material{PBRMetallicRoughness: &gltf.PBRMetallicRoughness{BaseColorTexture: &gltf.TextureInfo{}}}
	var b meshBudget
	p := meshPart{base: make([][3]float32, 3)}
	pr := &gltf.Primitive{Attributes: gltf.PrimitiveAttributes{}}
	fail := func(what string) {
		t.Helper()
		if err := b.material(d, pr, m, &p); err == nil {
			t.Errorf("accepted %s", what)
		}
	}
	fail("missing texture")
	d.Textures = []*gltf.Texture{{Source: gltf.Index(0)}}
	fail("missing image")
	d.Images = []*gltf.Image{{URI: "data:image/png;base64," + base64.StdEncoding.EncodeToString(meshTestImage(t, image.NewGray(image.Rect(0, 0, 1, 1))))}}
	d.Textures[0].Sampler = gltf.Index(-1)
	fail("invalid sampler")
	d.Textures[0].Sampler = nil
	fail("missing texture coordinates")
	pr.Attributes[gltf.TEXCOORD_0] = modeler.WriteTextureCoord(d, make([][2]float32, 2))
	fail("missing vertex UV")
	pr.Attributes[gltf.TEXCOORD_0] = modeler.WriteTextureCoord(d, [][2]float32{{1e28, 0}, {1, 0}, {0, 1}})
	fail("out-of-range UV")
	m.PBRMetallicRoughness = &gltf.PBRMetallicRoughness{BaseColorFactor: &[4]float64{1, 1, 1, .1}}
	m.AlphaMode = gltf.AlphaMask
	if err := b.material(d, pr, m, &p); err != nil || !p.hidden {
		t.Fatal("untextured material failed alpha test", err)
	}
}
