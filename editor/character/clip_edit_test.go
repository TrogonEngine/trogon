package character

import (
	"bytes"
	"maps"
	"math"
	"path/filepath"
	"reflect"
	"testing"
	"time"

	"github.com/go-gl/mathgl/mgl32"
)

func openHop(t *testing.T, root string) *Editor {
	t.Helper()
	e := open(t, root)
	choices, err := e.Clips()
	must(t, err)
	must(t, e.SetClip("greet", &choices[1]))
	return e
}

func TestClipKeys(t *testing.T) {
	root := project(t)
	sources := Hashes(t, filepath.Join(root, "animations"))
	var saved []byte
	t.Run("edit", func(t *testing.T) {
		e := openHop(t, root)
		before := snapshot(t, e)
		n := e.Records()
		key := ClipKey{Tick: ClipTick(125 * time.Millisecond), Value: [4]float32{.2, .1, -.1}}
		if key.Tick != 7.5 || key.Time() != 125*time.Millisecond {
			t.Fatal(key)
		}
		must(t, e.SetClipKey("greet", "hips", "translation", key))
		line, _ := e.Preset().Line("greet")
		if got := line.ClipKeys("hips", "translation"); len(got) != 9 || got[1] != key || e.Records() != n+1 {
			t.Fatal(got, e.Records())
		}
		must(t, e.Undo())
		if !bytes.Equal(snapshot(t, e), before) {
			t.Fatal("undo changed original clip")
		}
		must(t, e.Redo())
		key.Value[1] = .4
		must(t, e.SetClipKey("greet", "hips", "translation", key))
		must(t, e.MoveClipKey("greet", "hips", "translation", key.Tick, 37.5))
		key.Tick = 37.5
		line, _ = e.Preset().Line("greet")
		if got := line.ClipKeys("hips", "translation"); len(got) != 9 || got[4] != key {
			t.Fatal(got)
		}
		must(t, e.DeleteClipKey("greet", "hips", "translation", key.Tick))
		if !bytes.Equal(snapshot(t, e), before) {
			t.Fatal("other clip data changed")
		}
		must(t, e.Undo())
		scale := ClipKey{Tick: key.Tick, Value: [4]float32{1.5, .5, 1.2}}
		must(t, e.SetClipKey("greet", "hips", "scale", scale))
		saved = snapshot(t, e)
		must(t, e.Save())
		if !maps.Equal(sources, Hashes(t, filepath.Join(root, "animations"))) {
			t.Fatal("modified source assets")
		}
	})
	t.Run("reopen", func(t *testing.T) {
		e := open(t, root)
		if !bytes.Equal(saved, snapshot(t, e)) {
			t.Fatal("edited clip changed on reopen")
		}
		a, err := e.Audition("greet")
		must(t, err)
		a.Seek(625 * time.Millisecond)
		got := a.ClipTransform("hips", mgl32.Translate3D(0, 1, 0))
		want := mgl32.Translate3D(.2, 1.4, -.1).Mul4(mgl32.Scale3D(1.5, .5, 1.2))
		if !got.ApproxEqualThreshold(want, 1e-5) {
			t.Fatal(got)
		}
	})
}

func TestClipKeyInterpolation(t *testing.T) {
	e := openHop(t, project(t))
	// Give the two vector channels different interpolation modes.
	must(t, e.Edit("Step translation", func(p *Preset) error {
		p.Lines[0].Clip.Channels[0].Step = true
		return nil
	}))
	rotation := e.Preset().Lines[0].Clip.Channels[2]
	must(t, e.SetClipKey("greet", "hips", "translation", ClipKey{Tick: 15, Value: [4]float32{0, .5}}))
	must(t, e.SetClipKey("greet", "hips", "scale", ClipKey{Tick: 15, Value: [4]float32{2, .5, 1}}))
	l, _ := e.Preset().Line("greet")
	if !reflect.DeepEqual(rotation, l.Clip.Channels[2]) || !l.Clip.Channels[0].Step || l.Clip.Channels[1].Step {
		t.Fatal("changed rotation or interpolation mode")
	}
	a, err := e.Audition("greet")
	must(t, err)
	for _, sample := range []struct{ tick, y, xScale float32 }{
		{7.5, 0, 1.5}, {15, .5, 2}, {90, 0, 1},
	} {
		a.Seek(ClipKey{Tick: sample.tick}.Time())
		got := a.ClipTransform("hips", mgl32.Ident4())
		if l.ClipValue("hips", "translation", sample.tick)[1] != sample.y || got[13] != sample.y ||
			l.ClipValue("hips", "scale", sample.tick)[0] != sample.xScale || got[0] != sample.xScale {
			t.Fatalf("tick %g: %v", sample.tick, got)
		}
	}
	if l.ClipValue("hips", "scale", 120) != [4]float32{1, 1, 1} || l.ClipValue("head", "scale", 0) != [4]float32{1, 1, 1} {
		t.Fatal("held or missing scale")
	}
}

func TestClipKeyRefused(t *testing.T) {
	e := openHop(t, project(t))
	must(t, e.Edit("Single key", func(p *Preset) error {
		ch := &p.Lines[0].Clip.Channels[1]
		ch.Keys = ch.Keys[:1]
		return nil
	}))
	n, before := e.Records(), snapshot(t, e)
	nan := float32(math.NaN())
	for i, err := range []error{
		e.MoveClipKey("greet", "hips", "translation", 0, 15),
		e.MoveClipKey("greet", "hips", "translation", 0, -1),
		e.MoveClipKey("greet", "hips", "translation", 15, maxClipTicks+1),
		e.DeleteClipKey("greet", "hips", "translation", 1.5),
		e.DeleteClipKey("greet", "hips", "scale", 0),
		e.DeleteClipKey("greet", "head", "rotation", 1.75),
		e.SetClipKey("greet", "head", "rotation", ClipKey{}),
		e.SetClipKey("missing", "hips", "scale", ClipKey{}),
		e.SetClipKey("farewell", "hips", "scale", ClipKey{}),
		e.SetClipKey("greet", "head", "translation", ClipKey{}),
		e.SetClipKey("greet", "hips", "scale", ClipKey{Tick: nan}),
		e.SetClipKey("greet", "hips", "translation", ClipKey{Value: [4]float32{nan}}),
		e.SetClipKey("greet", "hips", "scale", ClipKey{Value: [4]float32{1, 1e7}}),
	} {
		if err == nil {
			t.Fatalf("accepted invalid edit %d", i)
		}
	}
	if !bytes.Equal(before, snapshot(t, e)) || n != e.Records() {
		t.Fatal("failed edits changed journal")
	}
}
