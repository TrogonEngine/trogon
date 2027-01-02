package surfaces

import (
	"github.com/go-gl/mathgl/mgl32"
	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
	"testing"
)

func TestBranchTree(t *testing.T) {
	limb := func(id int, parent int) Branch {
		return Branch{Parent: parent, Rest: gfx.Instance{MotionID: uint64(id), Mesh: gfx.MeshID(id), Transform: mgl32.Translate3D(0, 1, 0)}, FarMesh: gfx.MeshID(id + 10), Tip: mgl32.Vec3{0, 1, 0}, Stiffness: 10}
	}
	tree := BranchTree{Branches: []Branch{limb(1, 0), limb(2, 1), limb(3, 2)}}
	base, b, child := &tree.Branches[0], &tree.Branches[1], &tree.Branches[2]
	b.Yield, b.Strength = 1, 6
	forces := []mgl32.Vec3{{}, {}, {2, 0, 0}}
	step := func(f []mgl32.Vec3) {
		if err := tree.Step(1./60, f, nil); err != nil {
			t.Fatal(err)
		}
	}
	for range 32 {
		step(forces)
	}
	if b.Broken || b.Damage == 0 || base.Bend[2] >= 0 || b.Set[2] >= 0 {
		t.Fatal("no directional load", b)
	}
	for range 120 {
		step(nil)
	}
	if b.Bend.Sub(b.Set).Len() > .001 || b.Set.Len() < .01 || base.Bend.Len() > .001 {
		t.Fatal("lost permanent set")
	}
	force := make([]mgl32.Vec3, 3)
	for i := 0; i < 1000 && !b.Broken; i++ {
		// Keep a subcritical 4 Nm torque perpendicular to the changing limb.
		axis := b.World.Col(1).Vec3().Normalize()
		force[1] = mgl32.Vec3{4 * axis[1], -4 * axis[0], 0}
		before, tip := b.World, child.World
		step(force)
		if b.Broken && (b.World != before || child.World != tip) {
			t.Fatal("fracture changed pose")
		}
	}
	if !b.Broken {
		t.Fatal("no fatigue failure")
	}
	for range 120 {
		step(nil)
	}
	if !b.Settled || b.World[13] >= base.World[13] || child.World != b.World.Mul4(child.Rest.Transform) {
		t.Fatal("debris lost descendant", b.World, child.World)
	}
	for _, far := range []bool{false, true, false} {
		var p gfx.FramePacket
		tree.Append(&p, far)
		inst := p.Instances[1]
		if len(p.Instances) != 3 || inst.MotionID != 2 || inst.Transform != b.World || far != (inst.Mesh == 12) {
			t.Fatal("detail switch restored branch")
		}
	}
	t.Logf("permanent rotation %.4f, damage %.2f, debris pivot y %.4f", b.Set[2], b.Damage, b.World[13])
}
