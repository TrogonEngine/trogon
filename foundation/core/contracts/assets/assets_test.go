package assets_test

import (
	"encoding/binary"
	"errors"
	"math"
	"reflect"
	"strings"
	"testing"

	"github.com/trogonengine/trogon/foundation/core/contracts/assets"
	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
)

var lim = assets.DefaultLimits()

func testMesh() *assets.Mesh {
	l := assets.StandardLayout
	m := &assets.Mesh{Name: "tri", Layout: l, VertexCount: 3, IndexFormat: assets.Index16}
	m.Vertices = make([]byte, 3*l.Stride())
	for v := range 3 {
		binary.LittleEndian.PutUint32(m.Vertices[v*int(l.Stride()):], math.Float32bits(float32(v)))
	}
	m.Indices = []byte{0, 0, 1, 0, 2, 0}
	m.Submeshes = []assets.Submesh{{FirstIndex: 0, IndexCount: 3, Material: 0, Bounds: assets.AABB{Max: [3]float32{2, 0, 0}}}}
	m.Materials = []assets.GUID{assets.MustParseGUID("6f1d2a3b-0000-4000-8000-000000000001")}
	m.Bounds = m.Submeshes[0].Bounds
	return m
}

func testTexture() *assets.Texture {
	t := &assets.Texture{Name: "t", Format: assets.TexBC7SRGB, Width: 8, Height: 4}
	t.Mips = [][]byte{make([]byte, 32), make([]byte, 16), make([]byte, 16), make([]byte, 16)}
	t.Mips[0][3] = 7
	return t
}

func testMaterial() *assets.Material {
	m := assets.DefaultMaterial()
	m.Name = "m"
	m.Textures[assets.SlotBaseColor].Texture = assets.NewGUID()
	m.Textures[assets.SlotNormal] = assets.TextureRef{Texture: assets.NewGUID(), TexCoord: 1, Sampler: assets.Sampler{WrapU: assets.WrapClamp}}
	m.AlphaMode = assets.AlphaMask
	m.Features = m.DerivedFeatures()
	return &m
}

func testShader() *assets.Shader {
	return &assets.Shader{
		Name:   "s",
		Source: "a\nb\nc",
		Files:  []string{"s.wgsl", "inc.wgsl"},
		Lines:  []assets.LineOrigin{{0, 1}, {1, 1}, {0, 3}},
	}
}

func testModel() *assets.Model {
	return &assets.Model{Name: "mdl", Nodes: []assets.ModelNode{
		{Name: "root", Parent: -1, Rotation: [4]float32{0, 0, 0, 1}, Scale: [3]float32{1, 1, 1}},
		{Name: "child", Parent: 0, Translation: [3]float32{1, 2, 3}, Rotation: [4]float32{0, 0, 0, 1}, Scale: [3]float32{1, 1, 1},
			Mesh: assets.NewGUID(), Materials: []assets.GUID{assets.NewGUID()}},
	}}
}

// TestFormatsRoundTrip encodes every asset kind and decodes it back equal,
// and re-encoding gives the same bytes (bake determinism).
func TestFormatsRoundTrip(t *testing.T) {
	scene := &assets.Container{Kind: assets.KindScene, FormatVersion: 3}
	scene.Add(assets.TagOf("ENTS"), []byte("entities"))
	scene.Add(assets.TagOf("ENTS"), []byte("more"))
	for _, a := range []assets.Asset{testMesh(), testTexture(), testMaterial(), testShader(), testModel(),
		&assets.Blob{Data: []byte("hello")}, &assets.Scene{Container: scene}} {
		t.Run(a.Kind().String(), func(t *testing.T) {
			g := assets.NewGUID()
			b, err := assets.Encode(g, a)
			if err != nil {
				t.Fatal(err)
			}
			if len(b)%assets.ContainerAlign != 0 {
				t.Errorf("container size %d is not aligned", len(b))
			}
			gotG, got, err := assets.Decode(b, lim)
			if err != nil {
				t.Fatal(err)
			}
			if gotG != g {
				t.Errorf("GUID %v, want %v", gotG, g)
			}
			want := a
			if s, ok := a.(*assets.Scene); ok {
				c := *s.Container
				c.GUID = g
				want = &assets.Scene{Container: &c}
			}
			if !reflect.DeepEqual(got, want) {
				t.Errorf("round trip:\n got %+v\nwant %+v", got, want)
			}
			b2, _ := assets.Encode(g, got)
			if string(b2) != string(b) {
				t.Error("re-encoding changed the bytes")
			}
		})
	}
}

// TestContainerRejectsCorruption flips every byte of a container in turn:
// each flip must be caught by a check, never by a panic.
func TestContainerRejectsCorruption(t *testing.T) {
	b := assets.EncodeMesh(assets.NewGUID(), testMesh())
	for i := range b {
		c := append([]byte(nil), b...)
		c[i] ^= 0x41
		if _, _, err := assets.Decode(c, lim); err == nil {
			// Padding bytes between chunks are not covered by a checksum.
			if isPadding(b, i) {
				continue
			}
			t.Fatalf("flipping byte %d went unnoticed", i)
		}
	}
	if _, _, err := assets.Decode(b[:len(b)-64], lim); !errors.Is(err, assets.ErrCorrupt) {
		t.Errorf("truncated: %v", err)
	}
	if _, _, err := assets.DecodeTexture(b, lim); !errors.Is(err, assets.ErrKind) {
		t.Errorf("wrong kind: %v", err)
	}
}

func isPadding(b []byte, i int) bool {
	c, err := assets.DecodeContainer(b, lim)
	if err != nil || i < 64+32*len(c.Chunks) {
		return false
	}
	for k := range c.Chunks {
		e := b[64+32*k:]
		o := int(binary.LittleEndian.Uint64(e[8:]))
		if s := int(binary.LittleEndian.Uint64(e[16:])); i >= o && i < o+s {
			return false
		}
	}
	return true
}

func TestContainerLimits(t *testing.T) {
	small := lim
	small.MaxChunks = 2
	if _, err := assets.DecodeContainer(assets.EncodeMesh(assets.NewGUID(), testMesh()), small); !errors.Is(err, assets.ErrLimit) {
		t.Errorf("chunk limit: %v", err)
	}
	huge := assets.EncodeMesh(assets.NewGUID(), testMesh())
	binary.LittleEndian.PutUint32(huge[12:], math.MaxUint32) // negative in a 32-bit int
	if _, err := assets.DecodeContainer(huge, lim); !errors.Is(err, assets.ErrLimit) {
		t.Errorf("four billion chunks: %v", err)
	}
	small = lim
	small.MaxVertices = 2
	if _, _, err := assets.DecodeMesh(assets.EncodeMesh(assets.NewGUID(), testMesh()), small); !errors.Is(err, assets.ErrLimit) {
		t.Errorf("vertex limit: %v", err)
	}
	m := testMesh()
	m.Indices[4] = 9 // index 9 of 3 vertices
	if _, _, err := assets.DecodeMesh(assets.EncodeMesh(assets.NewGUID(), m), lim); !errors.Is(err, assets.ErrCorrupt) {
		t.Errorf("out-of-range index: %v", err)
	}
	c, _ := assets.DecodeContainer(assets.EncodeMesh(assets.NewGUID(), testMesh()), lim)
	c.FormatVersion = 99 // a mesh from a newer engine
	if _, _, err := assets.Decode(c.Encode(), lim); !errors.Is(err, assets.ErrVersion) {
		t.Errorf("future version: %v", err)
	}
}

func TestDeriveGUID(t *testing.T) {
	p := assets.MustParseGUID("0b5c3f6e-8a7d-4c1b-9e2f-3a4b5c6d7e8f")
	a := assets.DeriveGUID(p, assets.KindMesh, "mesh/0")
	if a != assets.DeriveGUID(p, assets.KindMesh, "mesh/0") {
		t.Fatal("not deterministic")
	}
	// Pin the derivation: changing it would orphan every reference to a
	// sub-asset in every scene.
	if got, want := a.String(), "925867b4-9d1f-8f6d-861e-10e0a5413bc9"; got != want {
		t.Errorf("DeriveGUID = %s, want %s", got, want)
	}
	for _, o := range []assets.GUID{
		assets.DeriveGUID(p, assets.KindMesh, "mesh/1"),
		assets.DeriveGUID(p, assets.KindMaterial, "mesh/0"),
		assets.DeriveGUID(assets.NewGUID(), assets.KindMesh, "mesh/0"),
	} {
		if o == a {
			t.Error("collision")
		}
	}
	if a[6]>>4 != 8 || a[8]>>6 != 2 {
		t.Errorf("not a version 8 UUID: %s", a)
	}
}

func TestVertexLayout(t *testing.T) {
	l := assets.StandardLayout
	if l.Stride() != 48 {
		t.Errorf("stride %d", l.Stride())
	}
	g := l.GFX()
	want := []gfx.VertexAttribute{
		{Format: gfx.VertexFloat32x3, Offset: 0, Location: 0},
		{Format: gfx.VertexFloat32x3, Offset: 12, Location: 1},
		{Format: gfx.VertexFloat32x2, Offset: 24, Location: 2},
		{Format: gfx.VertexFloat32x4, Offset: 32, Location: 3},
	}
	if g.Stride != 48 || !reflect.DeepEqual(g.Attributes, want) {
		t.Errorf("GFX() = %+v", g)
	}
	if off, ok := (assets.AttrPosition | assets.AttrUV1).Offset(assets.AttrUV1); !ok || off != 12 {
		t.Errorf("UV1 offset %d %v", off, ok)
	}
	if got := assets.Location(assets.AttrColor); got != 5 {
		t.Errorf("color location %d", got)
	}
}

func TestTextureMips(t *testing.T) {
	tx := testTexture()
	if got := tx.GPUBytes(); got != 32+16*3 {
		t.Errorf("GPUBytes %d", got)
	}
	d := tx.DropMips(1)
	if d.Width != 4 || d.Height != 2 || len(d.Mips) != 3 || tx.Width != 8 {
		t.Errorf("DropMips(1) = %dx%d with %d mips", d.Width, d.Height, len(d.Mips))
	}
	if d := tx.DropMips(10); len(d.Mips) != 1 || d.Width != 1 {
		t.Errorf("DropMips(10) keeps %d mips at %d", len(d.Mips), d.Width)
	}
	if assets.MaxMips(8, 4) != 4 || assets.MaxMips(1, 1) != 1 {
		t.Error("MaxMips")
	}
	if assets.TexBC1.MipBytes(5, 5) != 32 || assets.TexRGBA8.MipBytes(3, 2) != 24 {
		t.Error("MipBytes")
	}
	for _, c := range []struct {
		f          assets.TextureFormat
		w, h       uint32
		bytes      int64
		row, block int
	}{
		{assets.TexETC2RGB8, 5, 5, 32, 16, 8},
		{assets.TexETC2RGBA8SRGB, 8, 4, 32, 32, 16},
		{assets.TexEACR11, 4, 4, 8, 8, 8},
		{assets.TexEACRG11, 4, 8, 32, 16, 16},
		{assets.TexASTC4x4, 9, 4, 48, 48, 16},
		{assets.TexASTC6x6SRGB, 12, 7, 64, 32, 16},
		{assets.TexASTC8x8, 1, 1, 16, 16, 16},
		{assets.TexASTC8x8SRGB, 17, 8, 48, 48, 16},
	} {
		if got := c.f.MipBytes(c.w, c.h); got != c.bytes {
			t.Errorf("%s.MipBytes(%d, %d) = %d, want %d", c.f, c.w, c.h, got, c.bytes)
		}
		if got := c.f.RowBytes(c.w); got != c.row {
			t.Errorf("%s.RowBytes(%d) = %d, want %d", c.f, c.w, got, c.row)
		}
		if c.f.BlockBytes() != c.block || !c.f.Compressed() {
			t.Errorf("%s: block %d bytes, compressed %v", c.f, c.f.BlockBytes(), c.f.Compressed())
		}
	}
}

func TestMaterialFeatures(t *testing.T) {
	m := testMaterial()
	want := []string{"ALPHA_MASK", "BASE_COLOR_MAP", "NORMAL_MAP"}
	if !reflect.DeepEqual(m.Features, want) {
		t.Errorf("features %v, want %v", m.Features, want)
	}
	m.Features = []string{"b", "a"}
	if m.Validate() == nil {
		t.Error("unsorted lower-case features accepted")
	}
	if len(testModel().Dependencies()) != 2 || len(testMaterial().Dependencies()) != 2 {
		t.Error("dependencies")
	}
}

func TestShaderOrigin(t *testing.T) {
	s := testShader()
	if f, l, ok := s.Origin(2); !ok || f != "inc.wgsl" || l != 1 {
		t.Errorf("Origin(2) = %s:%d %v", f, l, ok)
	}
	if _, _, ok := s.Origin(4); ok {
		t.Error("Origin past the end")
	}
	s.Lines = s.Lines[:2]
	if _, _, err := assets.Decode(assets.EncodeShader(assets.NewGUID(), s), lim); !errors.Is(err, assets.ErrCorrupt) {
		t.Errorf("short line map: %v", err)
	}
}

// FuzzDecode feeds arbitrary bytes, and mutations of valid containers, to
// the decoder: it must return an error or a valid asset, never panic.
func FuzzDecode(f *testing.F) {
	for _, a := range []assets.Asset{testMesh(), testTexture(), testMaterial(), testShader(), testModel()} {
		b, _ := assets.Encode(assets.NewGUID(), a)
		f.Add(b)
	}
	f.Add([]byte("G3BK"))
	f.Fuzz(func(t *testing.T, b []byte) {
		_, a, err := assets.Decode(b, lim)
		if err == nil && a == nil {
			t.Fatal("nil asset without error")
		}
	})
}

// TestGFXConversions checks the baked formats hand over to the renderer's
// types without reordering: a StandardLayout vertex is the 12 floats of
// gfx.MeshPosNormalUVTangent.
func TestGFXConversions(t *testing.T) {
	m := testMesh()
	d, err := m.MeshData()
	if err != nil {
		t.Fatal(err)
	}
	if d.Format != gfx.MeshPosNormalUVTangent || len(d.Vertices) != 3*gfx.MeshFullVertexFloats || !reflect.DeepEqual(d.Indices, []uint32{0, 1, 2}) {
		t.Fatalf("mesh data %+v", d)
	}
	for v := range 3 {
		if d.Vertices[v*gfx.MeshFullVertexFloats] != float32(v) {
			t.Errorf("vertex %d starts with %v", v, d.Vertices[v*gfx.MeshFullVertexFloats])
		}
	}
	// UV1 and colour pass through; a missing one gets its default.
	for _, c := range []struct {
		extra    assets.VertexLayout
		uv1, col []float32 // of vertex 1
	}{
		{assets.AttrUV1 | assets.AttrColor, []float32{112, 113}, []float32{114, 115, 116, 117}},
		{assets.AttrUV1, []float32{112, 113}, []float32{1, 1, 1, 1}},
		{assets.AttrColor, []float32{106, 107}, []float32{112, 113, 114, 115}},
	} {
		wide := *m
		wide.Layout = assets.StandardLayout | c.extra
		stride := int(wide.Layout.Stride() / 4)
		wide.Vertices = nil
		for v := range 3 {
			for k := range stride {
				wide.Vertices = binary.LittleEndian.AppendUint32(wide.Vertices, math.Float32bits(float32(100*v+k)))
			}
		}
		if err := wide.Validate(assets.DefaultLimits()); err != nil {
			t.Fatal(err)
		}
		wd, err := wide.MeshData()
		if err != nil || wd.Format != gfx.MeshPosNormalUVTangentUV1Color || len(wd.Vertices) != 3*gfx.MeshExtraVertexFloats {
			t.Fatalf("layout %b: %v %+v", wide.Layout, err, wd)
		}
		v1 := wd.Vertices[gfx.MeshExtraVertexFloats:][:gfx.MeshExtraVertexFloats]
		for k := range gfx.MeshFullVertexFloats {
			if v1[k] != float32(100+k) {
				t.Errorf("layout %b: standard float %d is %v", wide.Layout, k, v1[k])
			}
		}
		if !reflect.DeepEqual(v1[12:14], c.uv1) || !reflect.DeepEqual(v1[14:], c.col) {
			t.Errorf("layout %b: UV1 %v colour %v", wide.Layout, v1[12:14], v1[14:])
		}
	}
	odd := *m
	odd.Layout = assets.AttrPosition | assets.AttrColor
	if _, err := odd.MeshData(); !errors.Is(err, assets.ErrUnsupported) {
		t.Errorf("unconvertible layout: %v", err)
	}

	tx := testTexture()
	if td := tx.TextureData(); td.Format != gfx.FormatBC7RGBAUnormSRGB || td.Width != 8 || len(td.Mips) != 4 {
		t.Errorf("texture data %+v", td)
	}
	families := 0
	for f := assets.TexRGBA8; f.Valid(); f++ {
		g := f.GFX()
		if g == gfx.FormatUndefined || g.IsSRGB() != f.SRGB() || g.IsCompressed() != f.Compressed() ||
			g.BlockSize() != f.BlockSize() || g.BlockBytes() != f.BlockBytes() ||
			g.IsBC() != f.BC() || g.IsETC2() != f.ETC2() || g.IsASTC() != f.ASTC() || f.Uncompressed().GFX() != g.Decompressed() {
			t.Errorf("%s maps to %s", f, g)
		}
		if strings.HasPrefix(f.String(), "TextureFormat(") {
			t.Errorf("format %d has no name", f)
		}
		if f.BC() {
			families |= 1
		} else if f.ETC2() {
			families |= 2
		} else if f.ASTC() {
			families |= 4
		}
	}
	if families != 7 {
		t.Errorf("format families %b, want all three", families)
	}

	mat := testMaterial()
	ids := map[assets.GUID]gfx.TextureID{mat.Textures[assets.SlotBaseColor].Texture: 7, mat.Textures[assets.SlotNormal].Texture: 9}
	md := mat.MaterialDesc(func(g assets.GUID) gfx.TextureID { return ids[g] })
	if md.Shader != "" || md.Features != nil || md.Alpha != gfx.AlphaMask || md.Textures.BaseColor != 7 || md.Textures.Normal != 9 || md.Textures.Emissive != 0 ||
		md.Params.Metallic != 1 || md.Params.BaseColor != [4]float32{1, 1, 1, 1} {
		t.Errorf("material desc %+v", md)
	}
	// texCoord 1 (the normal map's) selects the second UV set per texture;
	// unbound slots stay out of the set.
	mat.Textures[assets.SlotEmissive].TexCoord = 1
	if md.Textures.UV1 != gfx.TexNormal {
		t.Errorf("UV1 textures %b", md.Textures.UV1)
	}
}

// TestTextureLimitIsBaselineTier: the bake clamps textures to the baseline
// tier's 2D texture size (§6, §15.12 "bake clamps per tier"), so a baked
// texture fits every device at or above the baseline.
func TestTextureLimitIsBaselineTier(t *testing.T) {
	if got, want := uint64(assets.DefaultLimits().MaxTextureSize), gfx.BaselineLimits().MaxTextureDimension2D; got != want || got == 0 {
		t.Fatalf("MaxTextureSize %d, want the baseline MaxTextureDimension2D %d", got, want)
	}
}
