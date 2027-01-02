package scene3d

import (
	"bytes"
	"image"
	"image/color"
	"reflect"
	"testing"

	"github.com/qmuntal/gltf"
)

func solidPixel(r, g, b, a uint8) *image.NRGBA {
	img := image.NewNRGBA(image.Rect(0, 0, 1, 1))
	img.SetNRGBA(0, 0, color.NRGBA{r, g, b, a})
	return img
}

func TestAllMaterialMaps(t *testing.T) {
	m := Paint(0x223355)
	spec, zero, ao := float32(.23), float32(0), float32(.4)
	tint := Vec3{.3, .1, .5}
	m.Surface = Surface{SpecularColor: &tint, SpecularStrength: &spec, Clearcoat: .5, CoatRoughness: .1, Anisotropy: .7,
		Transmission: .8, Thickness: .3, Iridescence: .9, FilmIOR: 1.4, FilmThicknessMin: 160, FilmThickness: 400, SheenTint: tint, SheenRoughness: .6}
	for i, slot := range m.mapSlots() {
		*slot = solidPixel(uint8(2*i+1), uint8(5*i+1), uint8(9*i+1), uint8(7*i+1))
		m.Transforms[i] = &TextureTransform{Offset: Vec2{float32(i) / 21, -.1}, Scale: Vec2{1, 2}, Rotation: float32(i) / 9}
		m.Samplers[i] = Sampler{Mag: gltf.MagNearest, Min: gltf.MinLinearMipMapLinear, S: gltf.WrapClampToEdge, T: gltf.WrapMirroredRepeat}
	}
	m.NormalScale, m.OcclusionStrength, m.CoatNormalScale = &zero, &ao, &spec
	m.OcclusionMap = m.MetalRoughMap
	m.Samplers[MapOcclusion] = Sampler{}
	mesh := Mesh(Box(1, 1, 1), m)
	mesh.Geometry.uv1 = make([]Vec2, len(mesh.Geometry.vertices)/stride)
	for _, slot := range []int{MapSheenColor, MapOcclusion, MapCoatNormal} {
		if err := m.SetUVSet(slot, 1); err != nil {
			t.Fatal(err)
		}
	}
	if m.SetUVSet(-1, 0) == nil || m.SetUVSet(MapBase, 2) == nil || m.SetUVSet(MapCount, 0) == nil {
		t.Fatal("invalid UV set accepted")
	}
	for round := range 2 {
		var dst bytes.Buffer
		if err := mesh.WriteSceneGLB(&dst); err != nil {
			t.Fatal(err)
		}
		d := new(gltf.Document)
		if err := gltf.NewDecoder(bytes.NewReader(dst.Bytes())).Decode(d); err != nil {
			t.Fatal(err)
		}
		if len(d.Images) != MapCount-1 || len(d.Textures) != MapCount || len(d.Samplers) != 1 {
			t.Fatal("image and sampler deduplication", len(d.Images), len(d.Textures), len(d.Samplers))
		}
		root, err := DecodeGLB(dst.Bytes())
		if err != nil {
			t.Fatal(err)
		}
		root.Visit(func(o *Object) {
			if o.Geometry != nil {
				mesh = o
			}
		})
		got := mesh.Material
		if !reflect.DeepEqual(got.Transforms, m.Transforms) || got.secondary != m.secondary || got.Samplers != m.Samplers || got.OcclusionMap != got.MetalRoughMap || !reflect.DeepEqual(got.Surface, m.Surface) {
			t.Fatalf("map bindings changed on round %d: %+v", round, got)
		}
		if factor(got.NormalScale) != 0 || factor(got.OcclusionStrength) != ao || factor(got.CoatNormalScale) != spec {
			t.Fatal("map strengths")
		}
		for i, k := range got.maps() {
			if k.pixels == nil || !bytes.Equal(k.bytes(), m.maps()[i].bytes()) {
				t.Fatalf("changed slot %d", i)
			}
		}
	}
}

func TestUnlitAndInvalidSampler(t *testing.T) {
	m := Paint(0x00ffbb)
	m.Unlit = true
	m.BaseMap = solidPixel(13, 4, 8, 255)
	var dst bytes.Buffer
	if err := Mesh(Box(1, 1, 1), m).WriteSceneGLB(&dst); err != nil {
		t.Fatal(err)
	}
	model, err := DecodeGLB(dst.Bytes())
	if err != nil {
		t.Fatal(err)
	}
	if !model.children[0].children[0].Material.Unlit {
		t.Fatal("unlit lost")
	}
	d := new(gltf.Document)
	if err := gltf.NewDecoder(&dst).Decode(d); err != nil {
		t.Fatal(err)
	}
	d.Textures[0].Sampler = gltf.Index(13)
	dst.Reset()
	if err := gltf.NewEncoder(&dst).Encode(d); err != nil {
		t.Fatal(err)
	}
	if _, err := DecodeGLB(dst.Bytes()); err == nil {
		t.Fatal("accepted invalid sampler reference")
	}
}
