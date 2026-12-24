package character

import (
	"bytes"
	"math"
	"testing"
	"time"
)

func TestJointKeys(t *testing.T) {
	root := project(t)
	var saved []byte
	t.Run("edit", func(t *testing.T) {
		e := open(t, root)
		before := snapshot(t, e)
		key := JointKey{At: 250 * time.Millisecond, Yaw: .3, Pitch: -.1, Roll: .4}
		must(t, e.SetJointKey("greet", "head", key))
		line, _ := e.Preset().Line("greet")
		if keys := line.JointKeys("head"); len(keys) != 4 || keys[1] != key {
			t.Fatal(keys)
		}
		must(t, e.Undo())
		if !bytes.Equal(before, snapshot(t, e)) || e.Dirty() {
			t.Fatal("not restored")
		}
		must(t, e.Redo())
		key.Roll = .25
		must(t, e.SetJointKey("greet", "head", key))
		must(t, e.MoveJointKey("greet", "head", key.At, 800*time.Millisecond))
		key.At = 800 * time.Millisecond
		line, _ = e.Preset().Line("greet")
		if keys := line.JointKeys("head"); len(keys) != 4 || keys[2] != key {
			t.Fatal(keys)
		}
		saved = snapshot(t, e)
		n := e.Records()
		for _, err := range []error{
			e.MoveJointKey("greet", "head", key.At, 0),
			e.MoveJointKey("greet", "head", key.At, 2*time.Second),
			e.DeleteJointKey("greet", "head", 1),
			e.SetJointKey("greet", "head", JointKey{At: -1}),
			e.SetJointKey("missing", "head", key),
			e.SetJointKey("greet", "missing", key),
			e.SetJointKey("greet", "head", JointKey{Roll: math.NaN()}),
		} {
			if err == nil {
				t.Fatal("accepted invalid edit")
			}
		}
		if !bytes.Equal(saved, snapshot(t, e)) || n != e.Records() {
			t.Fatal("failed edits changed journal")
		}
		must(t, e.SetJointKey("farewell", "hips", key))
		must(t, e.DeleteJointKey("farewell", "hips", key.At))
		if !bytes.Equal(saved, snapshot(t, e)) {
			t.Fatal("empty track remained")
		}
		must(t, e.Save())
	})
	t.Run("reopen", func(t *testing.T) {
		e := open(t, root)
		if !bytes.Equal(saved, snapshot(t, e)) {
			t.Fatal("changed on reopen")
		}
		a, err := e.Audition("greet")
		must(t, err)
		a.Seek(800 * time.Millisecond)
		if math.Abs(a.Body[0].Yaw-.3) > 1e-8 {
			t.Fatal(a.Body)
		}
	})
}
