package render

import (
	"github.com/go-gl/mathgl/mgl32"
	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
	"github.com/trogonengine/trogon/graphics/render/scene/surfaces"
	"os"
	"testing"
)

func TestBranchShadow(t *testing.T) {
	if testing.Short() || os.Getenv("GOD3_GFX_BACKEND") != "vulkan" {
		t.Skip("Vulkan")
	}
	s := newLightStage(t, false)
	s.add(0, 0, 0, 8, 8)
	far, err := s.r.CreateMesh(plate())
	if err != nil {
		t.Fatal(err)
	}
	defer s.r.DestroyMesh(far)
	s.p.Sun = gfx.DirectionalLight{Direction: mgl32.Vec3{1.3, -1, 0}, Color: mgl32.Vec3{1, 1, 1}, Shadows: true, Angle: -1}
	tree := surfaces.BranchTree{Branches: []surfaces.Branch{{Rest: gfx.Instance{Mesh: s.plate, Transform: mgl32.Translate3D(0, 1.5, 0), Color: mgl32.Vec4{1, 1, 1, 1}}, FarMesh: far, Tip: mgl32.Vec3{1, 0, 0}, Stiffness: 8, Strength: 1}}}
	step := func(dt float32, f []mgl32.Vec3, far bool) byte {
		if err := tree.Step(dt, f, nil); err != nil {
			t.Fatal(err)
		}
		s.p.Instances = s.p.Instances[:1]
		tree.Append(s.p, far)
		s.p.Revision++
		return s.draw(t)(48, 32)[0]
	}
	a := step(0, nil, false)
	b := step(.01, []mgl32.Vec3{{0, 0, 3}}, false)
	c := step(.75, nil, true)
	d := step(.1, nil, false)
	t.Logf("shadow before %d at fracture %d, after landing far %d near %d", a, b, c, d)
	if a > 25 || a != b || c < 100 || d != c {
		t.Fatal("stale branch shadow")
	}
}
