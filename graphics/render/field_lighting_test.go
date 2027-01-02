package render

import (
	"testing"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
	"github.com/trogonengine/trogon/graphics/render/scene/shapes"
)

func TestSurfaceField(t *testing.T) {
	// This box exists only in the field. The raster shadow map has no
	// geometry above the floor. Green shows ambient visibility, blue
	// shows distance, and the sun contributes only to the red channel.
	s := newStage(t, 64, 64, Config{AntiAliasing: AAOff, DisableRayTracing: true})
	f, err := NewMeshDistanceField(boxMesh(), .05)
	if err != nil {
		t.Fatal(err)
	}
	tex, field, err := f.SurfaceTexture()
	if err != nil {
		t.Fatal(err)
	}
	id, err := s.r.UploadTexture(tex)
	if err != nil {
		t.Fatal(err)
	}
	field.Min[1] += .7
	field.ShadowReach, field.ShadowSlope, field.AOReach = 2, .04, 1
	graph := &gfx.SurfaceGraph{Field: field, Nodes: []gfx.PixelNode{{Op: "field_ao"}, {Op: "field_distance"}, {Op: "field_shadow"}}, Outputs: map[string]int{"glow.green": 1, "glow.blue": 2, "weather_exposure": 3}}
	desc := &gfx.MaterialDesc{Surface: graph, Params: matte(1), Textures: gfx.MaterialTextures{Occlusion: id}}
	mat, err := s.r.CreateMaterial(desc)
	if err != nil {
		t.Fatal(err)
	}
	if err = s.r.PrewarmMaterials(); err != nil {
		t.Fatal(err)
	}
	p := s.p
	p.Views[0].View = mgl32.LookAtV(mgl32.Vec3{0, 2, 0}, mgl32.Vec3{}, mgl32.Vec3{0, 0, -1})
	p.Sun = gfx.DirectionalLight{Direction: mgl32.Vec3{0, -1, 0}, Color: mgl32.Vec3{2, 0, 0}}
	p.Instances = []gfx.Instance{{Mesh: s.mesh(shapes.QuadMesh()), Transform: mgl32.Ident4(), Color: mgl32.Vec4{1, 1, 1, 1}, Material: mat}}
	img := s.draw()
	a, b := img.NRGBAAt(32, 32), img.NRGBAAt(57, 32)
	t.Logf("under blocker %v, outside %v", a, b)
	if int(b.R)-int(a.R) < 80 || int(b.G)-int(a.G) < 70 || int(b.B)-int(a.B) < 15 {
		t.Fatal("missing field shadow, ambient visibility or distance")
	}
	p.Frame++
	p.Sun.Direction = mgl32.Vec3{4, -1, 0}.Normalize()
	if c := s.draw().NRGBAAt(32, 32); int(c.R)-int(a.R) < 30 {
		t.Fatalf("field shadow failed to follow the sun: %v", c)
	}
}

func TestFieldLighting(t *testing.T) {
	f, err := NewMeshDistanceField(boxMesh(), .05)
	if err != nil {
		t.Fatal(err)
	}
	up := mgl32.Vec3{0, 1, 0}
	if f.SignedDistance(mgl32.Vec3{}) > -.45 || f.SignedDistance(up) < .39 {
		t.Fatal("wrong distance field sign or scale")
	}
	if f.SoftShadow(up, up.Mul(-1), 2, 0) != 0 || f.SoftShadow(up, up, 2, .1) != 1 || f.SoftShadow(up, up.Mul(-1), .2, 0) != 1 {
		t.Fatal("incorrect visibility")
	}
	if x := f.SoftShadow(mgl32.Vec3{.53, 1, 0}, up.Mul(-1), 2, .1); x <= 0 || x >= 1 {
		t.Fatal("expected partial shadow", x)
	}
	if f.AmbientVisibility(up.Mul(.65), up.Mul(-1), 1) > .5 || f.AmbientVisibility(up, up, 1) != 1 {
		t.Fatal("incorrect ambient visibility")
	}
	light := FieldLighting{Field: f, Light: up, Toward: up, Reach: 3}
	a, _ := light.Sample(up.Mul(-1), up)
	b, d := light.Sample(up, up)
	if a.Len() != 0 || b != up || d != up {
		t.Fatal("bad baked light", a, b, d)
	}
}
