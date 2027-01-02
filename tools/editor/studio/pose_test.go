package studio

import (
	"crypto/sha256"
	"image"
	"math"
	"reflect"
	"testing"
	"time"

	"github.com/trogonengine/trogon/foundation/core/contracts/platform"
)

func TestPoseEditor(t *testing.T) {
	a := openCharacterForTest(t, "mesh.character")
	s, c := a.s, &a.s.char
	a.key(platform.KeyI, false, 1)
	a.key(platform.KeyEnter, false, 1)
	before := c.ed.Preset().Clone()
	n := c.ed.Records()
	a.key(platform.KeyK, false, 1)
	if c.pose == nil || c.pose.name() != "head" {
		t.Fatal(s.status)
	}
	a.key(platform.KeyRight, false, 15)
	if c.pose.sample.Cursor() != 500*time.Millisecond {
		t.Fatal("drift", c.pose.sample.Cursor())
	}
	a.key(platform.KeyLeft, false, 6)
	at := 300 * time.Millisecond
	prev := c.pose.rotation()
	if prev.At != at || math.Abs(prev.Yaw-.06) > 1e-8 || c.ed.Records() != n {
		t.Fatal(prev)
	}
	pixels := func() [32]byte { return sha256.Sum256(c.mesh.img.Pix) }
	old := pixels()
	a.nudge("pose/yaw", 1, 1)
	k := c.pose.rotation()
	if k.At != at || k.Pitch != prev.Pitch || math.Abs(k.Yaw-prev.Yaw-math.Pi/36) > 1e-8 || pixels() == old || c.ed.Records() != n+1 {
		t.Fatal("insert", k, s.status)
	}
	if len(c.pose.keys()) != 4 {
		t.Fatal("missing key")
	}
	a.key(platform.KeyZ, true, 1)
	if pixels() != old || !reflect.DeepEqual(before, c.ed.Preset()) {
		t.Fatal("undo")
	}
	a.key(platform.KeyY, true, 1)
	a.nudge("pose/roll", -1, 1)
	a.nudge("pose/pitch", 1, 1)
	if len(c.pose.keys()) != 4 || c.pose.rotation().Roll >= 0 || c.pose.rotation().Pitch <= prev.Pitch {
		t.Fatal("replace", c.pose.keys())
	}
	a.nudge("pose/move", 1, 1)
	if c.pose.sample.Cursor() != 333333333 || len(c.pose.keys()) != 4 {
		t.Fatal("move", c.pose.keys())
	}
	a.key(platform.KeyPageDown, false, 1)
	if c.pose.sample.Cursor() != 500*time.Millisecond {
		t.Fatal("next key")
	}
	a.key(platform.KeyPageUp, false, 1)
	if c.pose.sample.Cursor() != 333333333 {
		t.Fatal("previous key")
	}
	edit := pixels()
	a.key(keyPlay, false, 1)
	if c.aud == nil || c.aud == c.pose.sample {
		t.Fatal("play", s.status)
	}
	s.advance(20)
	if c.aud.Cursor() != 333333333 || !reflect.DeepEqual(c.pose.sample.Body, c.aud.Body) {
		t.Fatal("audition diverged")
	}
	a.key(keyPlay, false, 1)
	if pixels() != edit || c.pose.sample.Cursor() != 333333333 {
		t.Fatal("lost cursor")
	}
	a.key(platform.KeyDelete, false, 1)
	if !reflect.DeepEqual(before, c.ed.Preset()) {
		t.Fatal("delete changed unrelated data")
	}
	a.key(platform.KeyDown, false, 1)
	a.key(platform.KeyEnter, false, 1)
	if c.pose.name() != "hips" || len(c.pose.keys()) != 3 {
		t.Fatal("add on second joint")
	}
	a.key(platform.KeyS, true, 1)
	a.key(platform.KeyEscape, false, 1)
	if c.ed.Dirty() || c.pose != nil || !c.on {
		t.Fatal(s.status)
	}
}

func TestPoseTimeline(t *testing.T) {
	a := openCharacterForTest(t, "mesh.character")
	a.key(platform.KeyL, false, 1)
	a.key(platform.KeyK, false, 1)
	v := a.s.char.pose
	if v == nil || v.sample.Line().FPS != 24 {
		t.Fatal(a.s.status)
	}
	a.s.hit(center(v.bar), a.size, false)
	if !v.scrubbing || v.sample.Cursor() != 450*time.Millisecond {
		t.Fatal("off-grid key", v.sample.Cursor())
	}
	v.scrub(v.bar.Max.X)
	a.s.release()
	if v.scrubbing || !v.sample.Done() {
		t.Fatal("end")
	}
	a.key(platform.KeyLeft, false, 1)
	if v.sample.Cursor() != 875*time.Millisecond {
		t.Fatal("last frame", v.sample.Cursor())
	}
	a.key(platform.KeyPageUp, false, 1)
	a.key(platform.KeyLeft, false, 1)
	if v.sample.Cursor() != 416666667 {
		t.Fatal("previous frame", v.sample.Cursor())
	}
	a.key(platform.KeyPageDown, false, 1)
	a.key(platform.KeyRight, false, 1)
	if v.sample.Cursor() != 458333333 {
		t.Fatal("next frame", v.sample.Cursor())
	}
	a.s.hit(image.Pt(v.bar.Min.X, v.bar.Min.Y), a.size, false)
	a.s.lostFocus()
	if v.scrubbing || v.sample.Cursor() != 0 || a.s.char.ed.Dirty() {
		t.Fatal("scrub changed preset")
	}
}

func TestPoseActions(t *testing.T) {
	a := openCharacterForTest(t, "mesh.character")
	a.key(platform.KeyK, false, 1)
	e := a.s
	e.access.actions = new(AccessibilityActions)
	s := accessSnapshot(t, e)
	v := e.char.pose
	if s.Title != "Body keys / greet / head" {
		t.Fatal(s.Title)
	}
	e.hit(center(v.bar), s.Size, false)
	s = accessSnapshot(t, e)
	if requestAction(t, e, s, "pose/yaw/1") || e.char.ed.Dirty() {
		t.Fatal("activation during scrub")
	}
	e.release()
	s = accessSnapshot(t, e)
	if !requestAction(t, e, s, "pose/yaw/1") || !e.char.ed.Dirty() {
		t.Fatal("did not activate yaw control")
	}
	if requestAction(t, e, s, "pose/yaw/1") {
		t.Fatal("stale activation after edit")
	}
}
