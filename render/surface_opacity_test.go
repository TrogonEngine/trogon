package render

import (
	"github.com/go-gl/mathgl/mgl32"
	"github.com/trogonengine/trogon/core/contracts/gfx"
	"testing"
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
