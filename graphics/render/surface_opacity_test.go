package render

import (
	"bytes"
	"testing"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
)

func TestSurfaceOpacity(t *testing.T) {
	s := pictured(t)
	// Ignore an unrelated shading branch when generating the shadow caster.
	g := &gfx.SurfaceGraph{Nodes: []gfx.PixelNode{{Op: "u"}, {Op: "parameter", Value: .5}, {Op: "step", Inputs: []int{2, 1}}, {Op: "facing"}}, Outputs: map[string]int{"opacity": 3, "roughness": 4}}
	desc := &gfx.MaterialDesc{Surface: g, Alpha: gfx.AlphaMask, Params: gfx.MaterialParams{BaseColor: mgl32.Vec4{1, .04, .04, 1}, Roughness: .8}}
	id, err := s.r.CreateMaterial(desc)
	if err != nil {
		t.Fatal(err)
	}
	s.p.Sun = gfx.DirectionalLight{Direction: mgl32.Vec3{-2, -1, 0}.Normalize(), Color: mgl32.Vec3{3, 3, 3}, Shadows: true, ShadowDistance: 15}
	floor := s.add(0, 0, 0, 10, 10)
	floor.Entity[0] = 1
	leaf := s.add(0, 1, 0, 4, 4)
	leaf.Material = id
	leaf.Entity[0] = 2
	if err := s.r.PrewarmMaterials(); err != nil {
		t.Fatal(err)
	}
	at := s.draw(t)
	ids, err := s.r.ReadIDs(s.p)
	if err != nil {
		t.Fatal(err)
	}
	left, right := at(24, 32), at(40, 32)
	t.Logf("through %v solid %v shadow control %v, IDs %d and %d", left, right, at(9, 32), ids.At(24, 32)[0], ids.At(40, 32)[0])
	if ids.At(24, 32)[0] != 1 || ids.At(40, 32)[0] != 2 || int(right[0]) < int(right[1])+30 || int(at(9, 32)[0]) < int(left[0])+30 {
		t.Fatal("color, picking or cast shadow missed the mask")
	}
	s.p.Sun.Shadows = false
	through := s.draw(t)(24, 32)
	if int(through[1]) < int(left[1])+30 || through[0] != through[1] {
		t.Fatalf("floor failed the depth prepass: %v", through)
	}
}

// One node drives opacity and a colour. Both must repeat alike, in the
// picture and in the passes that only test for coverage.
func TestSurfaceOpacityScale(t *testing.T) {
	s := pictured(t)
	material := func(g *gfx.SurfaceGraph) (gfx.MaterialID, error) {
		return s.r.CreateMaterial(&gfx.MaterialDesc{Surface: g, Alpha: gfx.AlphaBlend, Params: gfx.MaterialParams{BaseColor: mgl32.Vec4{0, 0, 0, 1}, Roughness: 1}})
	}
	nodes := []gfx.PixelNode{{Op: "u"}, {Op: "fract", Inputs: []int{1}}, {Op: "parameter", Value: .5}, {Op: "step", Inputs: []int{3, 2}}, {Op: "parameter", Value: 1}}
	id, err := material(&gfx.SurfaceGraph{UVScale: 2, Nodes: nodes, Outputs: map[string]int{"opacity": 4, "glow.red": 4, "glow.green": 5}})
	if err != nil {
		t.Fatal(err)
	}
	leaf := s.add(0, 1, 0, 6, 6)
	leaf.Material, leaf.Entity[0] = id, 2
	if err := s.r.PrewarmMaterials(); err != nil {
		t.Fatal(err)
	}
	at := s.draw(t)
	ids, err := s.r.ReadIDs(s.p)
	if err != nil {
		t.Fatal(err)
	}
	// Each change between hidden and shown along the row is a stripe's edge.
	edges, was := 0, false
	for x := range 64 {
		c := at(x, 32)
		shown := c[1] > 100
		if shown != (c[0] > 100) {
			t.Errorf("pixel %d is %v: opaque where the colour's pattern is off", x, c)
		}
		if picked := ids.At(x, 32)[0] == 2; picked != shown {
			t.Errorf("pixel %d: shown %v, picked %v", x, shown, picked)
		}
		if shown != was {
			edges++
		}
		was = shown
	}
	if edges != 4 {
		t.Errorf("%d edges of stripes, want 4", edges)
	}
	// The same stripes from the alpha of the base map, without a graph.
	raw := bytes.Repeat([]byte{255}, 32*4)
	for i := range 16 {
		raw[i*4+3] = 0
	}
	stripes, err := s.r.UploadTexture(&gfx.TextureData{Label: "stripes", Width: 32, Height: 1, Format: gfx.FormatRGBA8UnormSRGB, Mips: [][]byte{raw}})
	if err != nil {
		t.Fatal(err)
	}
	leaf.Material, err = s.r.CreateMaterial(&gfx.MaterialDesc{Surface: &gfx.SurfaceGraph{UVScale: 2}, Alpha: gfx.AlphaBlend, Textures: gfx.MaterialTextures{BaseColor: stripes}, Params: gfx.MaterialParams{BaseColor: mgl32.Vec4{1, 1, 1, 1}, Roughness: 1}})
	if err != nil {
		t.Fatal(err)
	}
	if err := s.r.PrewarmMaterials(); err != nil {
		t.Fatal(err)
	}
	s.draw(t)
	if ids, err = s.r.ReadIDs(s.p); err != nil {
		t.Fatal(err)
	}
	// The middles of the four stripes of the leaf, from pixel 4 to 60.
	for i, x := range []int{11, 25, 39, 53} {
		if picked := ids.At(x, 32)[0] == 2; picked != (i%2 == 1) {
			t.Errorf("stripe %d of the base map: picked %v", i, picked)
		}
	}
	// The passes that test coverage know plain coordinates only.
	mapped := []gfx.PixelNode{{Op: "mask_a"}}
	for name, g := range map[string]gfx.SurfaceGraph{"triplanar": {Triplanar: true}, "stochastic": {Stochastic: true}, "parallax": {Parallax: .05}} {
		g.Nodes, g.Outputs = mapped, map[string]int{"opacity": 1}
		if _, err := material(&g); err == nil {
			t.Errorf("%s: accepted opacity from a map that is projected differently", name)
		}
		g.Nodes, g.Outputs = nodes, map[string]int{"opacity": 4}
		if _, err := material(&g); err != nil {
			t.Errorf("%s: refused opacity from UVs: %v", name, err)
		}
	}
}
