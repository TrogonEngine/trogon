package studio

import (
	"crypto/sha256"
	"math"
	"testing"

	"github.com/trogonengine/trogon/foundation/core/contracts/platform"
)

func TestRigBodyProportions(t *testing.T) {
	a := openCharacterForTest(t, "mesh.character")
	c := &a.s.char
	a.key(platform.KeyR, false, 1)
	a.nudge("rig/X", 1, 1)
	a.nudge("rig/Yaw", 1, 1)
	pixels := func() [32]byte { return sha256.Sum256(c.mesh.img.Pix) }
	before, base, n := c.ed.Preset().Offsets["head"], pixels(), c.ed.Records()
	a.nudge("rig/length", 1, 1)
	after, changed := c.ed.Preset().Offsets["head"], pixels()
	if got, ok := c.ed.Assembly().BoneLength("head"); !ok || math.Abs(got-105) > 1e-5 || c.ed.Records() != n+1 {
		t.Fatal(got, ok, a.s.status)
	}
	if changed == base || after.Yaw != before.Yaw || after.Translation[0] != before.Translation[0] || math.Abs(float64(after.Translation[1])-.03) > 1e-6 {
		t.Fatal("bone extension", before, after)
	}
	a.key(platform.KeyZ, true, 1)
	if pixels() != base || c.ed.Preset().Offsets["head"] != before {
		t.Fatal("undo")
	}
	a.key(platform.KeyY, true, 1)
	if pixels() != changed {
		t.Fatal("redo")
	}
	a.key(platform.Key0, false, 1)
	if pixels() != base || c.ed.Preset().Offsets["head"] != before {
		t.Fatal("reset", c.ed.Preset().Offsets["head"], before)
	}
	a.key(platform.KeyEqual, false, 1)
	a.key(platform.KeyS, true, 1)
	if pixels() != changed || c.ed.Dirty() {
		t.Fatal("save", a.s.status)
	}
	n = c.ed.Records()
	for _, val := range []float64{0, -1, math.NaN(), math.Inf(1)} {
		if c.ed.SetBoneLength("head", val) == nil {
			t.Fatal("accepted invalid length", val)
		}
	}
	if c.ed.SetBoneLength("hips", 110) == nil || c.ed.Records() != n {
		t.Fatal("moved root or recorded a rejected edit")
	}
}
