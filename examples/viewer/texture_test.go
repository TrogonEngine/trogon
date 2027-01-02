package main

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"image"
	"image/jpeg"
	"image/png"
	"testing"

	"github.com/trogonengine/trogon/graphics/scene3d"
)

func TestStudyTextures(t *testing.T) {
	texture := image.NewNRGBA(image.Rect(0, 0, 2, 1))
	copy(texture.Pix, []byte{25, 16, 15, 0, 200, 35, 40, 123})
	check := func(kind string, encoded []byte) {
		t.Helper()
		s := textureSpec{Src: "data:image/" + kind + ";base64," + base64.StdEncoding.EncodeToString(encoded)}
		if _, err := s.decode(1); err == nil {
			t.Fatal("oversized image accepted")
		}
		slot, err := s.decode(2)
		if err != nil || slot.Pixels.Rect != texture.Rect || !slot.SRGB {
			t.Fatalf("%s: %v", kind, err)
		}
		if kind == "png" && !bytes.Equal(slot.Pixels.Pix, texture.Pix) {
			t.Fatal("transparent PNG lost color")
		}
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, texture); err != nil {
		t.Fatal(err)
	}
	check("png", buf.Bytes())
	buf.Reset()
	if err := jpeg.Encode(&buf, texture, nil); err != nil {
		t.Fatal(err)
	}
	check("jpeg", buf.Bytes())
	spec := textureSpec{Width: 2, Height: 1, RGBA: texture.Pix, Space: "linear", Filter: "nearest", WrapS: "mirror", WrapT: "clamp", Offset: scene3d.Vec2{1, 2}}
	data, err := json.Marshal(spec)
	if err != nil {
		t.Fatal(err)
	}
	src := "{\"textures\":[" + string(data) + `],"meshes":[{"kind":"box","maps":{"base":0},"graph":{"nodes":[{"op":"uv"},{"op":"sample","value":17,"inputs":[1]},{"op":"xyz","inputs":[2]}],"outputs":{"color":3}}}]}`
	root, state, err := parseRecipe(src)
	if err != nil {
		t.Fatal(err)
	}
	save, err := saveStudy(src, root, state.shaders)
	if err != nil {
		t.Fatal(err)
	}
	restored, _, err := parseRecipe(string(save))
	if err != nil {
		t.Fatal(err)
	}
	var glb bytes.Buffer
	if err := restored.WriteSceneGLB(&glb); err != nil {
		t.Fatal(err)
	}
	model, err := scene3d.DecodeGLB(glb.Bytes())
	if err != nil {
		t.Fatal(err)
	}
	var found bool
	model.Visit(func(o *object) {
		if o.Geometry == nil {
			return
		}
		m := o.Material
		found = m != nil && m.BaseMap != nil && bytes.Equal(m.BaseMap.Pix, texture.Pix) &&
			m.Graph != nil && m.Textures != nil && m.Textures[0].Pixels == m.BaseMap &&
			m.Textures[0].Sampler == m.Samplers[0] && !m.Textures[0].SRGB &&
			m.Textures[0].Transform != nil && m.Textures[0].Transform.Offset == spec.Offset &&
			m.Transforms[scene3d.MapBase] != nil &&
			m.Transforms[scene3d.MapBase].Offset == spec.Offset
	})
	if !found {
		t.Fatal("GLB fallback did not preserve the standard base image and transform")
	}
	t.Log("GLB preserved the standard image and transform")
	restored.Visit(func(o *object) {
		if o.Geometry == nil {
			return
		}
		m := o.Material
		slot := m.Textures[0]
		if m.BaseMap != slot.Pixels || !bytes.Equal(slot.Pixels.Pix, texture.Pix) || slot.SRGB || slot.Transform.Scale != (scene3d.Vec2{1, 1}) || slot.Transform.Offset != spec.Offset || slot.Sampler != m.Samplers[0] {
			t.Fatal("lost sampler, image or transform")
		}
	})
	for _, s := range []textureSpec{
		{Src: "https://example.com/x.png"},
		{Src: "data:image/png;base64,cG5n"},
		{Width: 1, Height: 1, RGBA: []byte{1, 2, 3}},
		{Width: 1, Height: 1, RGBA: make([]byte, 4), Filter: "odd"},
		{Width: 1, Height: 1, RGBA: make([]byte, 4), WrapS: "odd"},
		{Width: 1, Height: 1, RGBA: make([]byte, 4), Space: "odd"},
	} {
		if _, err := s.decode(100); err == nil {
			t.Errorf("accepted invalid input %+v", s)
		}
	}
}
