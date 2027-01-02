package presence

import (
	"testing"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
	"github.com/trogonengine/trogon/foundation/core/contracts/world"
)

func TestCrowdReusesOnlyMatchingPoses(t *testing.T) {
	cfg := testConfig(t)
	cfg.Detail = 0
	cfg.Crowd = CrowdLOD{ShareBelow: 4, JointBudget: 8, MaxPoseTicks: 1}
	g := newTestRig(t, cfg, screen)
	for i := range 40 {
		g.add(i, "guide", "rise")
	}
	g.scene.eye = mgl32.Vec3{0, 1, 400}
	g.tick(4)
	p := g.packet()
	if len(p.Palettes) != 1 || len(p.Joints) != 4 {
		t.Fatal("idle crowd", len(p.Palettes), len(p.Joints))
	}
	first := g.instances(0, "body")[0]
	ids := make(map[uint64]bool)
	for i := range 40 {
		body := g.instances(i, "body")[0]
		if body.Palette == 0 || body.Palette != first.Palette || body.MotionID == 0 || ids[body.MotionID] || body.Transform[12] != float32(i) {
			t.Fatalf("wrong shared pose or motion history on character %d: %+v", i, body)
		}
		ids[body.MotionID] = true
	}
	// Give two actors a different pose on the next tick. The rest can
	// still share their original palette even though the budget is full.
	for _, n := range []int{1, 39} {
		e := g.cast().Joints(charID(n), nil)[1]
		g.s.Get(e, world.TransformComponentID).(*world.Transform).Position[0] = .5
	}
	g.tick(1)
	last := g.instances(39, "body")[0]
	if len(g.packet().Palettes) != 2 || last.Palette == 0 || last.Palette != g.instances(1, "body")[0].Palette || last.Palette == g.instances(38, "body")[0].Palette {
		t.Fatal("distinct poses did not split", last)
	}
	if got := skinPoint(g.packet(), last, 1, mgl32.Vec3{}); !closeTo(got, mgl32.Vec3{39.5, 0, 0}) {
		t.Fatalf("wrong world position %v", got)
	}
	// The closest two are now above the sharing threshold. Neither
	// borrows the other's joints and the rest keep their rigid meshes.
	g.scene.eye = mgl32.Vec3{39, 1, 1}
	g.s.Touch()
	g.tick(1)
	if a, b := g.instances(39, "body")[0], g.instances(38, "body")[0]; a.Palette == 0 || b.Palette == 0 || a.Palette == b.Palette {
		t.Fatal("nearest actors lost unique palettes", a, b)
	}
	if in := g.instances(37, "body")[0]; in.Palette != 0 || in.Mesh != rigid(bodyMesh) {
		t.Fatal("over-budget character did not fall back", in)
	}
}

func TestCrowdFrameBudgetAndReuse(t *testing.T) {
	cfg := testConfig(t)
	cfg.Crowd = CrowdLOD{ShareBelow: 4, JointBudget: 4}
	g := newTestRig(t, cfg, screen)
	g.scene.eye = mgl32.Vec3{0, 1, 400}
	for i := range 16 {
		g.add(i, "guide", "")
	}
	g.tick(5)
	p := g.packet()
	step := func() {
		p.Palettes, p.Joints = p.Palettes[:0], p.Joints[:0]
		_, other := p.AddPalette(1)
		other[0] = mgl32.Ident4()
		g.p.draw.tick++
		g.p.draw.draw(nil, g.s, p)
	}
	step()
	if n := testing.AllocsPerRun(50, step); n != 0 {
		t.Fatalf("crowd allocated %v times", n)
	}
	if len(p.Palettes) != 2 || len(p.Joints) != 5 || p.Joints[0] != mgl32.Ident4() || g.instances(15, "body")[0].Palette != 2 {
		t.Fatal("did not preserve earlier packet joints or palette numbering")
	}
}

func TestCrowdUsesLargestView(t *testing.T) {
	views := []gfx.View{
		{Height: 1080, View: mgl32.Ident4(), Proj: gfx.PerspectiveReverseZ(1, 1, .1)},
		{Height: 200, View: mgl32.Ident4(), Proj: mgl32.Ident4()},
	}
	if got := size(views, mgl32.Vec3{0, 0, -400}); got != 100 {
		t.Fatal("orthographic view shrank with distance", got)
	}
	if got := size(views, mgl32.Vec3{0, 0, -1}); got <= 100 {
		t.Fatal("missed near perspective view", got)
	}
}
