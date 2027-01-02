package render

import (
	"os"
	"testing"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
	"github.com/trogonengine/trogon/foundation/core/contracts/weather"
	"github.com/trogonengine/trogon/graphics/render/scene/shapes"
)

func TestImpostorRayForest(t *testing.T) {
	if testing.Short() || os.Getenv("GOD3_GFX_BACKEND") != "vulkan" {
		t.Skip("Vulkan")
	}
	const side = 192
	s := causticStage(t, side, side, Config{HardwareRayQueries: true})
	p := s.p
	p.Sun = gfx.DirectionalLight{}
	p.Views[0].View = mgl32.Ident4()
	p.Views[0].Proj = gfx.PerspectiveReverseZ(.85, 1, .1)
	white := mgl32.Vec4{1, 1, 1, 1}
	s.put(shapes.CubeMesh(), gfx.MaterialParams{BaseColor: white, Metallic: 1, Roughness: .04}, mgl32.Vec3{0, 0, -4}, mgl32.Vec3{3, 3, .1})
	leaves, err := PalmCrown(17, 22, 22)
	if err != nil {
		t.Fatal(err)
	}
	desc := gfx.MaterialDesc{DoubleSided: true, Params: gfx.MaterialParams{BaseColor: white, Roughness: 1, Emissive: mgl32.Vec3{0, 2, 0}}}
	id, err := s.r.CreateMaterial(&desc)
	if err != nil {
		t.Fatal(err)
	}
	mesh := s.mesh(leaves)
	data, err := BakeImpostor([]ImpostorPart{{Mesh: leaves, Material: desc}}, ImpostorConfig{Size: 64, Views: 5, Layers: 2})
	if err != nil {
		t.Fatal(err)
	}
	card, err := s.r.CreateImpostor(data)
	if err != nil {
		t.Fatal(err)
	}
	defer s.r.DestroyImpostor(card)
	scene := func(m gfx.MeshID, a gfx.MaterialID) []bool {
		p.Instances = p.Instances[:1]
		for i := range 9 {
			at := mgl32.Vec3{float32(i%3-1) * 2.25, float32(i/3-1) * 1.7, 2.6}
			tr := mgl32.Translate3D(at[0], at[1], at[2]).Mul4(mgl32.HomogRotate3DY(float32(i%3-1) * .18))
			p.Instances = append(p.Instances, gfx.Instance{Mesh: m, Material: a, Transform: tr, Color: white})
		}
		p.Frame++
		s.finish()
		on := make([]bool, side*side)
		for i, c := range s.hdr() {
			on[i] = c[1] > .25
		}
		return on
	}
	known := scene(mesh, id)
	proxy := scene(card.Mesh, card.Material)
	var a, b, both int
	for i, v := range known {
		if v {
			a++
		}
		if proxy[i] {
			b++
			if v {
				both++
			}
		}
	}
	first, last := s.r.rt.meshes[mesh], s.r.rt.meshes[card.Mesh]
	if first == nil || last == nil {
		t.Fatal("ray geometry missing")
	}
	overlap := float64(both) / float64(max(1, a+b-both))
	t.Logf("native %v, triangles %d/%d, triangle storage %d/%d B, projected %d/%d px, intersection over union %.4f", s.r.HardwareRayQueriesActive(), first.nTris, last.nTris, len(first.tris), len(last.tris), a, b, overlap)
	if last.nTris > 12 || len(last.tris)*50 > len(first.tris) || a < 100 || overlap < .40 || b > 2*a {
		t.Fatal("lost canopy in mirror")
	}
}

// Hardware rays bend the cutouts, as portable rays do, and not the relief
// grid that the impostor draws with.
func TestImpostorRayWind(t *testing.T) {
	if os.Getenv("GOD3_GFX_BACKEND") != "vulkan" {
		t.Skip("Vulkan")
	}
	const side = 96
	leaves, err := PalmCrown(17, 22, 22)
	if err != nil {
		t.Fatal(err)
	}
	white := mgl32.Vec4{1, 1, 1, 1}
	mirrored := func(hardware bool, sway float32) (n int) {
		s := causticStage(t, side, side, Config{HardwareRayQueries: hardware})
		p := s.p
		p.Sun = gfx.DirectionalLight{}
		p.Views[0].View = mgl32.Ident4()
		p.Views[0].Proj = gfx.PerspectiveReverseZ(.85, 1, .1)
		p.Environment.Wind = weather.Wind{Velocity: mgl32.Vec2{2, 0}, Seconds: 1}
		s.put(shapes.CubeMesh(), gfx.MaterialParams{BaseColor: white, Metallic: 1, Roughness: .04}, mgl32.Vec3{0, 0, -4}, mgl32.Vec3{3, 3, .1})
		data, err := BakeImpostor([]ImpostorPart{{Mesh: leaves, Material: gfx.MaterialDesc{DoubleSided: true, Wind: gfx.WindBend{Sway: sway},
			Params: gfx.MaterialParams{BaseColor: white, Roughness: 1, Emissive: mgl32.Vec3{0, 2, 0}}}}}, ImpostorConfig{Size: 64, Views: 5, Layers: 2})
		if err != nil {
			t.Fatal(err)
		}
		card, err := s.r.CreateImpostor(data)
		if err != nil {
			t.Fatal(err)
		}
		p.Instances = append(p.Instances, gfx.Instance{Mesh: card.Mesh, Material: card.Material, Transform: mgl32.Translate3D(0, 0, 2.6), Color: white})
		p.Frame++
		s.finish()
		for _, c := range s.hdr() {
			if c[1] > .25 {
				n++
			}
		}
		t.Logf("hardware %v, sway %v: %d pixels", s.r.HardwareRayQueriesActive(), sway, n)
		if s.r.rt.gpu.failed {
			t.Error("the graphics card could not bend the cutouts")
		}
		if err := s.r.DestroyImpostor(card); err != nil {
			t.Fatal(err)
		}
		return n
	}
	still := mirrored(true, 0)
	for _, hardware := range []bool{false, true} {
		if n := mirrored(hardware, .001); still < 100 || n*10 < still*9 || n*9 > still*10 {
			t.Errorf("a slight wind leaves %d of %d pixels in the mirror, hardware rays %v", n, still, hardware)
		}
	}
}
