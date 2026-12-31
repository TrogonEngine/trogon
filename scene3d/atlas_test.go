package scene3d

import (
	"bytes"
	"encoding/binary"
	"image"
	"math"
	"testing"

	"github.com/qmuntal/gltf"
)

func atlasWord(atlas textureKey, role, level int) int {
	return int(binary.LittleEndian.Uint32(atlas.pixels.Pix[4*(role*atlasWords+level):]))
}

func TestAtlasLevels(t *testing.T) {
	img := image.NewNRGBA(image.Rect(0, 0, 6, 4))
	sub := img.SubImage(image.Rect(2, 1, 4, 2)).(*image.NRGBA)
	copy(sub.Pix, []byte{0, 0, 0, 0, 255, 255, 255, 255})
	keys := atlasKey{
		MapSheenColor:     {pixels: sub, srgb: true},
		MapSheenRoughness: {pixels: sub},
		MapAnisotropy:     {pixels: sub, sampler: Sampler{Min: gltf.MinNearest}},
		MapFilmThickness:  {pixels: image.NewNRGBA(image.Rect(0, 0, 1, 8192))},
	}
	a, err := keys.build()
	if err != nil {
		t.Fatal(err)
	}
	if atlasWord(a, MapSheenColor, 0) != 0x10002 || atlasWord(a, MapFilmThickness, 15) == 0 {
		t.Fatal("size or mip limit")
	}
	srgb, data := atlasWord(a, MapSheenColor, 3), atlasWord(a, MapSheenRoughness, 3)
	if srgb == data || data != atlasWord(a, MapAnisotropy, 3) || atlasWord(a, MapAnisotropy, 1) != 160 {
		t.Fatal("invalid image sharing")
	}
	if !bytes.Equal(a.pixels.Pix[4*srgb:4*srgb+4], []byte{188, 188, 188, 128}) || !bytes.Equal(a.pixels.Pix[4*data:4*data+4], []byte{128, 128, 128, 128}) {
		t.Fatal("incorrect linear filtering")
	}
	keys[MapFilmThickness].pixels = &image.NRGBA{Rect: image.Rect(0, 0, 8193, 1)}
	if _, err := keys.build(); err == nil {
		t.Fatal("oversized texture accepted")
	}
}

func TestAtlasModes(t *testing.T) {
	for min, want := range map[gltf.MinFilter]uint32{gltf.MinUndefined: 0, gltf.MinNearest: 160, gltf.MinLinear: 128, gltf.MinLinearMipMapNearest: 64, gltf.MinNearestMipMapNearest: 96, gltf.MinNearestMipMapLinear: 32, gltf.MinLinearMipMapLinear: 0} {
		s := Sampler{Min: min, S: gltf.WrapMirroredRepeat, T: gltf.WrapClampToEdge, Mag: gltf.MagNearest}
		if got := s.mode(); got != want|22 {
			t.Fatal(min, got, want|22)
		}
	}
}

func TestAtlasIndependentTransforms(t *testing.T) {
	// A single 3x1 linear mip must include the odd edge pixel. Using the
	// image twice with different transforms must not duplicate its data.
	src := image.NewNRGBA(image.Rect(0, 0, 3, 1))
	copy(src.Pix[8:], []byte{255, 102, 3, 255})
	tr := &TextureTransform{Offset: Vec2{.25, .5}, Scale: Vec2{0, 2}}
	maps := atlasKey{MapNormal: {pixels: src}, MapCoatNormal: {pixels: src, transform: tr}}
	a, err := maps.build()
	if err != nil {
		t.Fatal(err)
	}
	if atlasWord(a, MapNormal, 1) != 0 || atlasWord(a, MapCoatNormal, 1) != 512 {
		t.Fatal("transform flags")
	}
	for i, f := range tr.rows() {
		if uint32(atlasWord(a, MapCoatNormal, 16+i)) != math.Float32bits(f) {
			t.Fatal("transform row", i)
		}
	}
	last := atlasWord(a, MapCoatNormal, 3)
	if atlasWord(a, MapNormal, 3) != last || !bytes.Equal(a.pixels.Pix[4*last:4*last+4], []byte{85, 34, 1, 85}) {
		t.Fatal("shared mip lost its odd edge or duplicated pixels")
	}
	tr.Rotation = float32(math.Inf(1))
	if _, err = maps.build(); err == nil {
		t.Fatal("non-finite transform accepted")
	}
	for _, p := range []*image.NRGBA{{}, {Rect: image.Rect(0, 0, 4, 4), Stride: 16, Pix: make([]byte, 63)}, {Rect: image.Rect(0, 0, 4, 4), Stride: 15, Pix: make([]byte, 64)}} {
		if _, err = (atlasKey{MapNormal: {pixels: p}}).build(); err == nil {
			t.Fatal("invalid storage accepted")
		}
	}
}

func TestGraphDescriptors(t *testing.T) {
	// Read all 17 material roles and both ends of the private slot range.
	m := Paint(0xffffff)
	m.Graph = &ShaderGraph{Nodes: []ShaderNode{{Op: "uv"}}}
	m.Textures = &ShaderTextures{}
	pixels := image.NewNRGBA(image.Rect(0, 0, 2, 1))
	copy(pixels.Pix, []byte{0, 76, 255, 255, 255, 23, 117, 75})
	imageSlot := ShaderTexture{Pixels: pixels, SRGB: true, Transform: &TextureTransform{Scale: Vec2{2, 1}}}
	for i := range MapCount {
		if err := m.SetMap(i, imageSlot); err != nil {
			t.Fatal(err)
		}
		m.Graph.Nodes = append(m.Graph.Nodes, ShaderNode{Op: "sample", Value: float32(i), Inputs: []int{1}})
	}
	for _, i := range []int{0, ShaderTextureCount - 1} {
		m.Textures[i] = imageSlot
		m.Graph.Nodes = append(m.Graph.Nodes, ShaderNode{Op: "sample", Value: float32(i + MapCount), Inputs: []int{1}})
	}
	if err := m.Validate(); err != nil {
		t.Fatal(err)
	}
	var key atlasKey
	if err := m.graphBindings(&key); err != nil {
		t.Fatal(err)
	}
	a, err := key.build()
	if err != nil {
		t.Fatal(err)
	}
	for i, k := range key {
		if i > MapCount && i < 31 {
			if k.pixels != nil {
				t.Errorf("unused slot %d allocated", i)
			}
			continue
		}
		color := i >= MapCount || i == MapBase || i == MapEmissive || i == MapSheenColor || i == MapSpecularColor
		if k.srgb != color || k.transform == nil || atlasWord(a, i, 2) != atlasWord(a, map[bool]int{true: MapBase, false: MapNormal}[color], 2) {
			t.Errorf("wrong mapping for slot %d", i)
		}
	}
	if err := m.SetMap(MapCount, imageSlot); err == nil {
		t.Fatal("invalid role accepted")
	}
	m.Textures[0] = ShaderTexture{}
	if m.Validate() == nil {
		t.Fatal("missing texture accepted")
	}
	m.Textures[0] = imageSlot
	m.BaseMap = nil
	if _, err := m.GLSL(); err == nil {
		t.Fatal("missing map accepted")
	}
}
