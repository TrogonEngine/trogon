package studio

import (
	"crypto/sha256"
	"reflect"
	"testing"

	"github.com/trogonengine/trogon/foundation/core/contracts/platform"
)

func TestRigEditor(t *testing.T) {
	a := openCharacterForTest(t, "mesh.character")
	c := &a.s.char
	a.key(platform.KeyI, false, 1)
	a.key(platform.KeyEnter, false, 1)
	before := c.ed.Preset().Clone()
	pixels := func() [32]byte { return sha256.Sum256(c.mesh.img.Pix) }
	a.key(keyPlay, false, 1)
	playing := pixels()
	a.key(platform.KeyEscape, false, 1)
	base := pixels()
	a.key(platform.KeyR, false, 1)
	if c.rig == nil || c.rig.joint != "head" || pixels() != base {
		t.Fatal(a.s.status)
	}
	a.key(platform.KeyRight, false, 1)
	if c.rig.joint != "hips" {
		t.Fatal(c.rig)
	}
	a.nudge("rig/marker/head", 0, 1)
	a.nudge("rig/Yaw", 1, 1)
	changed := pixels()
	if c.ed.Preset().Offsets["head"].Yaw == 0 || base == changed {
		t.Fatal("unchanged pose", a.s.status)
	}
	a.key(platform.KeyZ, true, 1)
	if !reflect.DeepEqual(c.ed.Preset(), before) || pixels() != base {
		t.Fatal("undo", a.s.status)
	}
	a.key(platform.KeyY, true, 1)
	if pixels() != changed {
		t.Fatal("redo")
	}
	a.nudge("rig/X", 1, 1)
	if pixels() == changed || c.ed.Preset().Offsets["head"].Translation[0] != .01 {
		t.Fatal("translation")
	}
	a.key(keyPlay, false, 1)
	if c.aud == nil || pixels() == playing {
		t.Fatal("base pose missing in motion", a.s.status)
	}
	a.key(platform.KeyEscape, false, 1)
	a.nudge("rig/reset", 0, 1)
	if !reflect.DeepEqual(c.ed.Preset(), before) || pixels() != base {
		t.Fatal("reset affected clip")
	}
	a.key(platform.KeyEscape, false, 1)
	if c.rig != nil || !c.on {
		t.Fatal("did not return to character")
	}
}

func TestRigSlotControls(t *testing.T) {
	a := openCharacterForTest(t, "guide.character")
	c := &a.s.char
	a.key(platform.KeyR, false, 1)
	a.key(platform.KeyUp, false, 1)
	a.nudge("rig/remove", 0, 1)
	if len(c.ed.Preset().Rig.Slots) != 4 || len(c.rig.library) != 1 {
		t.Fatal(a.s.status)
	}
	a.nudge("rig/add", 0, 1)
	a.nudge("rig/attach", 0, 1)
	if c.slotID() != "glasses" || c.ed.Preset().Rig.Slots[c.slot].Attach != "head" {
		t.Fatal(a.s.status)
	}
	n := c.ed.Records()
	a.nudge("rig/optional", 0, 1)
	if c.ed.Records() != n {
		t.Fatal("accepted empty required slot")
	}
	a.nudge("rig/move", -1, 1)
	if c.slotID() != "glasses" || c.slot != 3 {
		t.Fatal("selection lost", a.s.status)
	}
	a.key(platform.KeyS, true, 1)
	if c.ed.Dirty() {
		t.Fatal(a.s.status)
	}
}

func TestRigActions(t *testing.T) {
	a := openCharacterForTest(t, "mesh.character")
	a.key(platform.KeyR, false, 1)
	e := a.s
	e.access.actions = new(AccessibilityActions)
	s := accessSnapshot(t, e)
	if s.Title != "Edit rig / body / head" || !requestAction(t, e, s, "rig/Pitch/1") {
		t.Fatal(s.Title)
	}
	if requestAction(t, e, s, "rig/Pitch/1") || e.char.ed.Preset().Offsets["head"].Pitch == 0 {
		t.Fatal("stale action or missing edit")
	}
	s = accessSnapshot(t, e)
	if !requestAction(t, e, s, "rig/marker/hips") || e.char.rig.joint != "hips" {
		t.Fatal("joint marker")
	}
}
