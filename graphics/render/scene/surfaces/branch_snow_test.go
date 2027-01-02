package surfaces

import (
	"github.com/go-gl/mathgl/mgl32"
	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
	"testing"
)

func TestSnowBranches(t *testing.T) {
	run := func(stiff, up float32) (float32, float32) {
		p := Plant{Evergreen: true, Rest: gfx.Instance{Transform: mgl32.Ident4(), Color: mgl32.Vec4{.1, .2, .1, 1}}, Snow: BranchSnow{Normal: mgl32.Vec3{0, up, 0}, Tip: mgl32.Vec3{1.5, 0, 0}, Area: .5, Stiffness: stiff}}
		first := float32(-1)
		var atOne, total, received, minimum float32
		for i := range 400 {
			rate, temp := float32(1), float32(-3)
			if i >= 100 {
				rate, temp = 0, 10
			}
			received += rate * .025 * max(0, p.Snow.rotation().Mul4x1(p.Snow.Normal.Vec4(0))[1])
			release, err := p.StepSnow(.05, rate, temp)
			if err != nil {
				t.Fatal(err)
			}
			if i == 19 {
				atOne = p.Snow.Angle
			}
			if first < 0 && release.Clump > 0 {
				first = float32(i+1) * .05
			}
			total += release.Clump + release.Water
			var packet gfx.FramePacket
			p.Append(&packet, .3, 1)
			pose := packet.Instances[0].Transform
			if pose.Col(3) != p.Rest.Transform.Col(3) {
				t.Fatal("root moved")
			}
			minimum = min(minimum, pose.Mul4x1(p.Snow.Tip.Vec4(1))[1])
		}
		t.Logf("stiffness %.1f up %.0f angle at 1s %.3f, first shed %.2f s, lowest tip %.3f, balance %.6f kg", stiff, up, atOne, first, minimum, received-total-p.Snow.Load)
		if mgl32.Abs(received-total-p.Snow.Load) > .0001 || p.Snow.Load > .0001 || (up > 0 && minimum >= 0) {
			t.Fatal("branch snow balance")
		}
		return first, atOne
	}
	sap, sag := run(8, 1)
	heavy, flex := run(65, 1)
	if sap <= 0 || heavy <= sap || sag <= flex {
		t.Fatal("incorrect branch response")
	}
	if release, angle := run(8, -1); release >= 0 || angle != 0 {
		t.Fatal("downward surface accumulated snow")
	}
}
