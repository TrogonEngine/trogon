package studio

import (
	"crypto/sha256"
	"math"
	"os"
	"path/filepath"
	"reflect"
	"testing"
	"time"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/trogonengine/trogon/authoring/editor/panels/character"
	"github.com/trogonengine/trogon/foundation/core/contracts/platform"
)

func hopTimeline(t *testing.T) author {
	t.Helper()
	a := openCharacterForTest(t, "mesh.character")
	a.key(platform.KeyI, false, 1)
	a.key(platform.KeyDown, false, 1)
	a.key(platform.KeyEnter, false, 1)
	a.key(platform.KeyK, false, 1)
	if a.s.char.pose == nil || a.s.char.pose.sample.Line().Clip.Name != "Little hop" {
		t.Fatal(a.s.status)
	}
	return a
}

func TestPoseClipKeys(t *testing.T) {
	a := hopTimeline(t)
	s, c := a.s, &a.s.char
	original := c.ed.Preset().Clone()
	before := c.ed.Records()
	a.key(platform.KeyI, false, 1)
	if c.pose.title() != "Translation keys" || c.pose.name() != "hips" || len(c.pose.keys()) != 8 {
		t.Fatal("translation track missing", c.pose.tracks)
	}
	a.key(platform.KeyPageDown, false, 2)
	if c.pose.sample.Cursor() != 375*time.Millisecond || c.pose.clipKey().Tick != 22.5 {
		t.Fatal("fractional key lost", c.pose.clipKey())
	}
	key := c.pose.clipKey()
	pixels := func() [32]byte { return sha256.Sum256(c.mesh.img.Pix) }
	start := pixels()
	a.nudge("pose/translation/y", 1, 1)
	key.Value[1] += .01
	if c.pose.clipKey() != key || c.ed.Records() != before+1 || len(c.pose.keys()) != 8 || pixels() == start {
		t.Fatal("replace translation", c.pose.clipKey(), s.status)
	}
	a.key(platform.KeyZ, true, 1)
	if pixels() != start || !reflect.DeepEqual(original, c.ed.Preset()) || c.pose.clipKey() == key {
		t.Fatal("undo translation")
	}
	a.key(platform.KeyY, true, 1)
	a.nudge("pose/move", 1, 1)
	if c.pose.sample.Cursor() != 400*time.Millisecond || c.pose.clipKey().Value != key.Value {
		t.Fatal("retime", c.pose.clipKey())
	}
	a.key(platform.KeyDelete, false, 1)
	if len(c.pose.keys()) != 7 {
		t.Fatal("delete")
	}
	interpolated := c.pose.clipKey()
	a.key(platform.KeyEnter, false, 1)
	if len(c.pose.keys()) != 8 || c.pose.clipKey() != interpolated {
		t.Fatal("did not insert interpolated value")
	}
	a.nudge("pose/translation/x", -1, 1)
	a.nudge("pose/translation/z", 1, 1)
	if v := c.pose.clipKey().Value; v[0] != -.01 || v[2] != .01 {
		t.Fatal(v)
	}
	a.key(platform.KeyI, false, 1)
	if c.pose.title() != "Scale keys" || c.pose.sample.Cursor() != 400*time.Millisecond {
		t.Fatal("lost track or cursor")
	}
	scale := c.pose.clipKey()
	a.nudge("pose/scale/y", 1, 1)
	scale.Value[1] += .05
	if c.pose.clipKey() != scale || len(c.pose.keys()) != 9 {
		t.Fatal("scale insertion", c.pose.clipKey(), s.status)
	}
	current := c.ed.Preset()
	if !reflect.DeepEqual(current.Lines[0].Body, original.Lines[0].Body) || !reflect.DeepEqual(current.Lines[0].Clip.Channels[2], original.Lines[0].Clip.Channels[2]) {
		t.Fatal("edited unrelated rotations")
	}
	preview := c.pose.sample.ClipTransform("hips", mgl32.Ident4())
	a.key(keyPlay, false, 1)
	if c.aud == nil {
		t.Fatal(s.status)
	}
	s.advance(24)
	if got := c.aud.ClipTransform("hips", mgl32.Ident4()); !got.ApproxEqualThreshold(preview, 1e-6) {
		t.Fatal("audition diverged", got, preview)
	}
	a.key(keyPlay, false, 1)
	a.key(platform.KeyS, true, 1)
	data, err := os.ReadFile(filepath.Join(s.root, "mesh.character"))
	if err != nil {
		t.Fatal(err)
	}
	saved, err := character.Parse(data)
	if err != nil || !reflect.DeepEqual(saved, current) || c.ed.Dirty() {
		t.Fatal("save", err, s.status)
	}
}

func TestPoseClipActions(t *testing.T) {
	a := hopTimeline(t)
	e := a.s
	e.access.actions = new(AccessibilityActions)
	s := accessSnapshot(t, e)
	if !requestAction(t, e, s, "row/pose/scale/hips") {
		t.Fatal("select scale")
	}
	s = accessSnapshot(t, e)
	if s.Title != "Scale keys / greet / hips" || !requestAction(t, e, s, "pose/scale/x/1") {
		t.Fatal("increase scale", s.Title)
	}
	if math.Abs(float64(e.char.pose.clipKey().Value[0])-1.05) > .0001 || requestAction(t, e, s, "pose/scale/x/1") {
		t.Fatal("stale action")
	}
	s = accessSnapshot(t, e)
	if !requestAction(t, e, s, "row/pose/translation/hips") {
		t.Fatal("select translation")
	}
	s = accessSnapshot(t, e)
	if !requestAction(t, e, s, "pose/translation/z/-1") || e.char.pose.clipKey().Value[2] != -.01 {
		t.Fatal("decrease translation")
	}
}

func TestPoseClipTiming(t *testing.T) {
	a := hopTimeline(t)
	c := &a.s.char
	// The first key cannot round-trip through integer nanoseconds.
	if err := c.ed.Edit("Test fractional steps", func(p *character.Preset) error {
		ch := &p.Lines[0].Clip.Channels[0]
		ch.Step = true
		ch.Keys = []character.ClipKey{{Tick: .01}, {Tick: 2, Value: [4]float32{1, 2, 3}}}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	a.key(platform.KeyK, false, 2)
	a.key(platform.KeyI, false, 1)
	a.key(platform.KeyPageDown, false, 1)
	if c.pose.clipInterpolation() != "Step" || c.pose.clipKey().Tick != .01 || character.ClipTick(c.pose.sample.Cursor()) == .01 {
		t.Fatal("expected an off-grid stepped key")
	}
	a.nudge("pose/translation/x", 1, 1)
	if c.pose.clipKey().Tick != .01 || len(c.pose.keys()) != 2 {
		t.Fatal("fractional tick changed")
	}
	at := c.pose.sample.Cursor()
	before := c.ed.Records()
	a.nudge("pose/move", 1, 1)
	if a.s.failed == "" || c.ed.Records() != before || c.pose.sample.Cursor() != at {
		t.Fatal("overwrote occupied frame")
	}
	a.key(platform.KeyDelete, false, 1)
	a.key(platform.KeyPageDown, false, 1)
	a.key(platform.KeyDelete, false, 1)
	if len(c.pose.keys()) != 1 || c.ed.Records() != before+1 || !c.pose.lastClipKey() {
		t.Fatal("removed the last clip key")
	}
	end := time.Second - 2*time.Nanosecond
	if k := (character.ClipKey{Tick: clipTickAt(end, end)}); k.Time() > end || end-k.Time() > time.Microsecond {
		t.Fatal("line endpoint no longer editable", k.Time())
	}
}
