package main

import (
	"testing"

	"github.com/trogonengine/trogon/foundation/core/contracts/assets"
)

// The document takes each of the three ways: factors, textures and a graph
// in the shader.
func TestStudio(t *testing.T) {
	in, err := read("studio.mtlx", studio, 1)
	if err != nil {
		t.Fatal(err)
	}
	if n := len(in.Warnings()); n != 2 {
		t.Errorf("%d warnings: %q", n, in.Warnings())
	}
	found := map[string]*assets.Material{}
	for _, o := range in.Outputs() {
		if o.Kind != assets.KindMaterial {
			continue
		}
		_, m, err := assets.DecodeMaterial(o.Data, in.Limits)
		if err != nil {
			t.Fatal(err)
		}
		found[m.Name] = m
	}
	textured := func(name string) bool {
		m := found[name]
		return m != nil && !m.Textures[assets.SlotBaseColor].Texture.IsZero()
	}
	graph := func(name, output string) bool {
		m := found[name]
		return m != nil && m.Surface != nil && m.Surface.Outputs[output] != 0
	}
	if len(found) != 6 || textured("Lacquer") || !textured("Inlay") || !graph("Snow", "red") || !graph("HeatedSteel", "film_thickness") {
		t.Errorf("found %v", found)
	}
}
