package character

import (
	"bytes"
	"encoding/binary"
	"math"
	"os"
	"path/filepath"
	"reflect"
	"testing"
	"time"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/qmuntal/gltf"
)

func TestImportClip(t *testing.T) {
	root := project(t)
	source := filepath.Join(root, "animations", "gestures.gltf")
	var saved []byte
	t.Run("author", func(t *testing.T) {
		e := open(t, root)
		before := snapshot(t, e)
		choices, err := e.Clips()
		must(t, err)
		if len(choices) != 3 || choices[1].Name != "Little hop" {
			t.Fatal(choices)
		}
		preview, err := e.PreviewClip("greet", choices[0])
		must(t, err)
		preview.Seek(150 * time.Millisecond)
		bind := mgl32.Translate3D(0, .6, 0).Mul4(mgl32.Scale3D(2, 1, 1))
		want := mgl32.Translate3D(0, .6, 0).Mul4(mgl32.HomogRotate3DY(-23 * math.Pi / 180)).Mul4(mgl32.Scale3D(2, 1, 1))
		if got := preview.ClipTransform("head", bind); !got.ApproxEqualThreshold(want, 1e-5) {
			t.Fatal("wrong turn", got, want)
		}
		if !bytes.Equal(before, snapshot(t, e)) || e.Dirty() {
			t.Fatal("preview edited preset")
		}
		face := e.Preset().Lines[0]
		must(t, e.SetClip("greet", &choices[1]))
		if c := e.Preset().Lines[0].Clip; c == nil || c.Duration() != 1500*time.Millisecond {
			t.Fatal("bad duration")
		}
		line := e.Preset().Lines[0]
		line.Clip = nil
		if !reflect.DeepEqual(face, line) {
			t.Fatal("import changed dialogue tracks")
		}
		saved = snapshot(t, e)
		must(t, e.Undo())
		if !bytes.Equal(snapshot(t, e), before) {
			t.Fatal("undo")
		}
		must(t, e.Redo())
		must(t, e.Save())
		must(t, os.WriteFile(source, []byte("{}"), 0600))
		if err := e.SetClip("greet", &choices[0]); err == nil || !bytes.Equal(saved, snapshot(t, e)) {
			t.Fatal("stale source accepted")
		}
	})
	t.Run("reopen", func(t *testing.T) {
		e := open(t, root)
		if !bytes.Equal(saved, snapshot(t, e)) {
			t.Fatal("saved preset changed")
		}
		a, err := e.Audition("greet")
		must(t, err)
		a.Seek(250 * time.Millisecond)
		got := a.ClipTransform("hips", mgl32.Translate3D(0, 1, 0))
		if math.Abs(float64(got[13])-.94) > .00001 || math.Abs(float64(got[5])-.94) > .00001 {
			t.Fatal("wrong bind delta", got)
		}
		if n := testing.AllocsPerRun(100, func() { a.Seek(250 * time.Millisecond); a.ClipTransform("hips", mgl32.Ident4()) }); n != 0 {
			t.Fatalf("%g allocations per seek", n)
		}
		must(t, e.SetClip("greet", nil))
		if e.Preset().Lines[0].Clip != nil {
			t.Fatal("remove")
		}
	})
}

func TestClipStepAndGLB(t *testing.T) {
	root := project(t)
	in, err := gltf.Open(filepath.Join(root, "animations", "gestures.gltf"))
	must(t, err)
	in.Buffers[0].URI = ""
	must(t, gltf.SaveBinary(in, filepath.Join(root, "animations", "alternate.glb")))
	e := open(t, root)
	choices, err := e.Clips()
	must(t, err)
	if len(choices) != 6 || choices[2].Source != "animations/alternate.glb" {
		t.Fatal(choices)
	}
	a, err := e.PreviewClip("greet", choices[2])
	must(t, err)
	a.Seek(249 * time.Millisecond)
	if !a.ClipTransform("head", mgl32.Ident4()).ApproxEqual(mgl32.Ident4()) {
		t.Fatal("step interpolated early")
	}
	a.Seek(250 * time.Millisecond)
	if !a.ClipTransform("head", mgl32.Ident4()).ApproxEqual(mgl32.HomogRotate3DZ(18 * math.Pi / 180)) {
		t.Fatal("missed step")
	}
}

func TestClipRefused(t *testing.T) {
	root := project(t)
	e := open(t, root)
	before := snapshot(t, e)
	source := filepath.Join(root, "animations", "gestures.gltf")
	data, err := os.ReadFile(source)
	must(t, err)
	for _, change := range [][2]string{{"head", "absent"}, {"LINEAR", "CUBICSPLINE"}, {`"node": 1`, `"node": 999`}, {`"count": 5`, `"count": 99999999`}, {`"output": 1`, `"output": 0`}} {
		b := bytes.Replace(data, []byte(change[0]), []byte(change[1]), 1)
		must(t, os.WriteFile(source, b, 0600))
		items, err := e.Clips()
		must(t, err)
		if _, err := e.PreviewClip("greet", items[0]); err == nil {
			t.Fatal("previewed invalid clip", change)
		}
		if err := e.SetClip("greet", &items[0]); err == nil || !bytes.Equal(before, snapshot(t, e)) {
			t.Fatal("committed invalid clip", change)
		}
	}
	must(t, os.WriteFile(source, data, 0600))
	doc, err := gltf.Open(source)
	must(t, err)
	doc.Buffers[0].URI = ""
	binary.LittleEndian.PutUint32(doc.Buffers[0].Data, math.Float32bits(float32(math.NaN())))
	must(t, gltf.SaveBinary(doc, filepath.Join(root, "animations", "bad.glb")))
	items, err := e.Clips()
	must(t, err)
	if _, err := e.PreviewClip("greet", items[0]); err == nil || !bytes.Equal(before, snapshot(t, e)) {
		t.Fatal("preview accepted a non-finite time")
	}
}
