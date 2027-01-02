package anim_test

import (
	"testing"

	"github.com/trogonengine/trogon/foundation/core/exact/exacttest"
)

// The chain solvers, clocks and graphs give the same bits on every
// processor. The functions excepted here are not exact yet: they use mathgl
// or the math package, whose results differ in the last bits.
func TestSameOnEveryProcessor(t *testing.T) {
	const a = "github.com/trogonengine/trogon/actors/animation."
	exacttest.Check(t, []string{"."},
		a+"add", a+"arc", a+"blend", a+"carry", a+"difference", a+"limit", a+"perpendicular", a+"power", a+"rise", a+"side",
		a+"(*Footing).", a+"FootPlacement.", a+"Limb.reach", a+"LookAt.", a+"Motion.", a+"(*rootTrack).", a+"(*Step).height",
		a+"(*Graph).Socket", a+"(*Local).accumulate", a+"Local.",
		a+"(*Rig).finite", a+"(*Rig).local", a+"(*Rig).Matrices", a+"(*Rig).Pose", a+"(*Rig).Socket")
}
