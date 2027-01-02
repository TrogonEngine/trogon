package studio

import (
	"crypto/sha256"
	"math"
	"os"
	"path/filepath"
	"reflect"
	"testing"
	"time"

	"github.com/trogonengine/trogon/authoring/editor/panels/character"
	"github.com/trogonengine/trogon/foundation/core/contracts/platform"
)

func TestFaceSpeech(t *testing.T) {
	a := openCharacterForTest(t, "mesh.character")
	c := &a.s.char
	a.key(platform.KeyI, false, 1)
	a.key(platform.KeyEnter, false, 1)
	original := c.ed.Preset().Clone()
	a.key(platform.KeyF, false, 1)
	if c.pose == nil || c.pose.name() != "Speech" {
		t.Fatal(a.s.status)
	}
	a.key(platform.KeyPageDown, false, 2)
	if c.pose.cue().Viseme != "viseme.mm" || c.pose.sample.Cursor() != 250*time.Millisecond {
		t.Fatal(c.pose.cue())
	}
	a.nudge("pose/viseme", 1, 1)
	a.nudge("pose/weight", -1, 1)
	a.nudge("pose/blend", 1, 1)
	if k := c.pose.cue(); k.Viseme != "viseme.oh" || math.Abs(k.Weight-.85) > 1e-9 || c.pose.sample.Line().Script.Speech.Blend != 50*time.Millisecond {
		t.Fatal(k)
	}
	a.nudge("pose/move", 1, 1)
	if c.pose.sample.Cursor() != 266666667 || c.pose.cue().Viseme != "viseme.oh" || len(c.pose.keys()) != 8 {
		t.Fatal(c.pose.keys())
	}
	a.key(platform.KeyRight, false, 1)
	n := c.ed.Records()
	a.key(platform.KeyEnter, false, 1)
	if n != c.ed.Records() || len(c.pose.keys()) != 8 || a.s.failed == "" {
		t.Fatal("accepted overlapping cue", a.s.status)
	}
	a.key(platform.KeyPageUp, false, 1)
	a.key(platform.KeyDelete, false, 1)
	if len(c.pose.keys()) != 7 {
		t.Fatal(c.pose.keys())
	}
	a.key(platform.KeyZ, true, 5)
	if !reflect.DeepEqual(c.ed.Preset(), original) {
		t.Fatal("undo altered clip or dialogue")
	}
	a.key(platform.KeyY, true, 5)
	a.key(platform.KeyHome, false, 1)
	a.nudge("pose/viseme", 1, 1)
	if k := c.pose.cue(); k.Viseme != "viseme.aa" || k.Weight != 1 {
		t.Fatal(k)
	}
	a.nudge("pose/viseme", -1, 1)
	if k := c.pose.cue(); k.Viseme != "" || k.Weight != 0 {
		t.Fatal(k)
	}
	a.key(platform.KeyS, true, 1)
	data, err := os.ReadFile(filepath.Join(a.s.root, c.ed.Path()))
	if err != nil {
		t.Fatal(err)
	}
	saved, err := character.Parse(data)
	if err != nil || !reflect.DeepEqual(saved, c.ed.Preset()) {
		t.Fatal("save", err)
	}
	saved.Lines[0].Script.Speech = original.Lines[0].Script.Speech
	if !reflect.DeepEqual(saved, original) {
		t.Fatal("speech changed other tracks")
	}
	a.key(platform.KeyEscape, false, 1)
	if c.pose != nil || !c.on {
		t.Fatal("exit")
	}
}

func TestFaceExpression(t *testing.T) {
	a := openCharacterForTest(t, "mesh.character")
	c := &a.s.char
	original := c.ed.Preset().Clone()
	a.key(platform.KeyF, false, 1)
	a.nudge("pose/expression/smile", 0, 1)
	a.key(platform.KeyRight, false, 9)
	v := c.pose
	if math.Abs(v.expressionValue()-.35) > 1e-9 {
		t.Fatal(v.expressionValue())
	}
	for _, w := range v.sample.Face.Weights {
		if w.Morph == "smile" && w.Value != 0 {
			t.Fatal("speech should suppress the smile", w)
		}
	}
	a.nudge("pose/weight", 1, 1)
	if math.Abs(c.pose.expressionValue()-.4) > 1e-9 || len(c.pose.keys()) != 3 {
		t.Fatal("expression inherited final face", c.pose.keys())
	}
	a.key(platform.KeyDelete, false, 1)
	if !reflect.DeepEqual(original, c.ed.Preset()) {
		t.Fatal("unrelated edit")
	}
	a.nudge("pose/expression/brow_up", 0, 1)
	a.key(platform.KeyPageDown, false, 1)
	before := sha256.Sum256(c.mesh.img.Pix)
	a.nudge("pose/weight", 1, 3)
	if before == sha256.Sum256(c.mesh.img.Pix) {
		t.Fatal("missing deformation")
	}
	edited := sha256.Sum256(c.mesh.img.Pix)
	a.key(keyPlay, false, 1)
	a.s.advance(24)
	a.s.paint(a.size)
	if !reflect.DeepEqual(c.aud.Face, c.pose.sample.Face) || edited != sha256.Sum256(c.mesh.img.Pix) {
		t.Fatal("preview and audition differ")
	}
	a.key(keyPlay, false, 1)
	a.nudge("pose/expression/blink", 0, 1)
	a.nudge("pose/weight", 1, 1)
	if c.pose.expressionValue() != .05 {
		t.Fatal("added track used sampled blink")
	}
	a.key(platform.KeyDelete, false, 1)
	if len(c.ed.Preset().Lines[0].Script.Expression) != 2 {
		t.Fatal("empty track")
	}
}

func TestFaceGazeBlink(t *testing.T) {
	a := openCharacterForTest(t, "mesh.character")
	c := &a.s.char
	a.key(platform.KeyF, false, 1)
	a.key(platform.KeyDown, false, 1)
	a.key(platform.KeyRight, false, 9)
	if k := c.pose.look(); k.Target != [3]float64{.75, .1, 1} {
		t.Fatal(k)
	}
	a.nudge("pose/x", 1, 1)
	if k := c.pose.look(); k.Target != [3]float64{.85, .1, 1} || len(c.pose.keys()) != 4 {
		t.Fatal(k)
	}
	a.key(platform.KeyDown, false, 1)
	if c.pose.name() != "Blinks" {
		t.Fatal(c.pose.name())
	}
	a.nudge("pose/close", 1, 1)
	a.nudge("pose/open", -1, 1)
	b := c.pose.blink()
	if b.Close != 70*time.Millisecond || b.Open != 90*time.Millisecond {
		t.Fatal(b)
	}
	a.key(platform.KeyRight, false, 1)
	n := c.ed.Records()
	a.key(platform.KeyEnter, false, 1)
	if len(c.pose.keys()) != 2 || c.ed.Records() != n {
		t.Fatal("overlapping blink")
	}
	a.key(platform.KeyRight, false, 6)
	a.key(platform.KeyEnter, false, 1)
	if len(c.pose.keys()) != 3 {
		t.Fatal("missing blink", a.s.status)
	}
	a.key(platform.KeyF, false, 1)
	a.key(platform.KeyL, false, 1)
	a.key(platform.KeyF, false, 1)
	a.nudge("pose/blink/Blinks", 0, 1)
	a.key(platform.KeyEnter, false, 1)
	if len(c.pose.keys()) != 1 || c.pose.blink().Morph != "blink" {
		t.Fatal("new blink", a.s.status)
	}
	a.key(platform.KeyRight, false, 1)
	found := false
	for _, w := range c.pose.sample.Face.Weights {
		if w.Morph == "blink" && w.Value > 0 {
			found = true
		}
	}
	if !found {
		t.Fatal("blink not applied")
	}
}
