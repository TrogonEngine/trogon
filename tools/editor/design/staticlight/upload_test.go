package staticlight

import (
	"bytes"
	"encoding/json"
	"testing"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/trogonengine/trogon/content/assets/bake/gi"
	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
	"github.com/trogonengine/trogon/graphics/render"
	"github.com/trogonengine/trogon/graphics/render/backend/null"
	"github.com/trogonengine/trogon/graphics/render/scene/shapes"
)

func TestStudioBundle(t *testing.T) {
	s := Scene{}
	o := Object{Mesh: shapes.QuadMesh(), Transform: mgl32.Ident4()}
	if err := s.Add(o); err != nil {
		t.Fatal(err)
	}
	b, err := s.Bake(o, 16, gi.Options{Samples: 1})
	if err != nil {
		t.Fatal(err)
	}
	var buf bytes.Buffer
	if err = json.NewEncoder(&buf).Encode(b); err != nil {
		t.Fatal(err)
	}
	loaded, err := Read(&buf)
	if err != nil {
		t.Fatal(err)
	}
	dev := null.New(null.Config{})
	defer dev.Close()
	r, err := render.New(dev, render.Config{})
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	base := gfx.MaterialDesc{Params: gfx.MaterialParams{Roughness: .5, BaseColor: mgl32.Vec4{1, 1, 1, 1}}}
	u, err := loaded.Upload(r, base)
	if err != nil {
		t.Fatal(err)
	}
	if err = u.Close(); err != nil {
		t.Fatal(err)
	}
	if err = u.Close(); err != nil {
		t.Fatal(err)
	}
	base.Textures.Emissive = 42
	if _, err = loaded.Upload(r, base); err == nil {
		t.Fatal("overwrote reserved texture")
	}
}
