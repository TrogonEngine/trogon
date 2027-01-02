package studio

import (
	"crypto/sha256"
	"math"
	"reflect"
	"testing"

	"github.com/trogonengine/trogon/foundation/core/contracts/platform"
)

func TestPoseRotation(t *testing.T) {
	a := hopTimeline(t)
	c := &a.s.char
	before := c.ed.Preset().Clone()
	n := c.ed.Records()
	a.key(platform.KeyR, false, 1)
	if c.pose.title() != "Rotation keys" || c.pose.name() != "head" || c.ed.Records() != n {
		t.Fatal("select existing rotation", c.pose.tracks)
	}
	a.key(platform.KeyPageDown, false, 1)
	key := c.pose.clipKey()
	yaw, pitch, roll := key.RotationDegrees()
	for _, b := range a.s.buttons {
		if b.field == "pose/rotation/yaw" {
			t.Log("yaw buttons", b.bounds)
		}
	}
	a.nudge("pose/rotation/yaw", 1, 1)
	adjusted := c.pose.clipKey()
	newYaw, _, _ := adjusted.RotationDegrees()
	if math.Abs(newYaw-yaw-1) > 1e-4 || key.Tick != adjusted.Tick || !reflect.DeepEqual(before.Lines[0].Body, c.ed.Preset().Lines[0].Body) {
		t.Fatal("wrong change", key, adjusted, yaw, newYaw, a.s.status)
	}
	a.nudge("pose/rotation/pitch", -1, 1)
	a.nudge("pose/rotation/roll", 1, 1)
	if y, p, r := c.pose.clipKey().RotationDegrees(); math.Abs(y-newYaw) > .001 || math.Abs(p-pitch+1) > .001 || math.Abs(r-roll-1) > .001 {
		t.Fatal(y, p, r)
	}
	a.key(platform.KeyZ, true, 3)
	if !reflect.DeepEqual(before, c.ed.Preset()) {
		t.Fatal("undo changed keys")
	}
	a.key(platform.KeyY, true, 3)
	a.key(platform.KeyRight, false, 1)
	sample := c.pose.sample.Cursor()
	pixels := func() [32]byte { return sha256.Sum256(c.mesh.img.Pix) }
	composite := pixels()
	edited := c.ed.Preset().Clone()
	n = c.ed.Records()
	a.key(platform.KeyB, false, 1)
	if !c.pose.sample.MuteBody || c.pose.sample.Cursor() != sample || pixels() == composite {
		t.Fatal("did not show effect of additive layer", sample)
	}
	t.Logf("with body %x, without body %x at %s", composite, pixels(), sample)
	a.key(keyPlay, false, 1)
	if c.aud == nil || !c.aud.MuteBody {
		t.Fatal("audition did not respect layer")
	}
	a.key(keyPlay, false, 1)
	a.key(platform.KeyB, false, 1)
	if pixels() != composite || !reflect.DeepEqual(edited, c.ed.Preset()) || c.ed.Records() != n {
		t.Fatal("toggle changed preset")
	}
	a.key(platform.KeyT, false, 1)
	if c.pose.name() != "head" || c.pose.title() != "Translation keys" || len(c.pose.keys()) != 1 || c.pose.keys()[0] != 0 {
		t.Fatal("missing translation")
	}
	a.key(platform.KeyS, false, 1)
	if c.pose.clipKey().Value != ([4]float32{1, 1, 1}) {
		t.Fatal("missing unit scale")
	}
	a.nudge("pose/joint/hips", 0, 1)
	a.key(platform.KeyR, false, 1)
	if c.pose.name() != "hips" || c.pose.title() != "Rotation keys" || c.pose.clipKey().Value != ([4]float32{0, 0, 0, 1}) {
		t.Fatal("missing identity", c.pose.name(), c.pose.title())
	}

	a.key(platform.KeyZ, true, 1)
	if c.pose.name() != "hips" || c.pose.title() != "Body keys" {
		t.Fatal("undo lost joint", c.pose.name(), c.pose.title())
	}
	a.key(platform.KeyY, true, 1)
	a.key(platform.KeyR, false, 1)
	if c.pose.name() != "hips" || c.pose.title() != "Rotation keys" {
		t.Fatal("redo lost track")
	}
}
