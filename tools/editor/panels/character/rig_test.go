package character

import (
	"bytes"
	"maps"
	"math"
	"path/filepath"
	"slices"
	"testing"

	"github.com/go-gl/mathgl/mgl32"
)

func TestRigSlots(t *testing.T) {
	root := project(t)
	e := open(t, root)
	sources := Hashes(t, filepath.Join(root, "parts"))
	before, n := snapshot(t, e), e.Records()
	for _, err := range []error{
		e.RemoveSlot("hair"), e.MoveSlot("helmet", 0), e.AddSlot("head"),
		e.SetSlot("glasses", false, "head"),
		e.SetSlot("glasses", true, "unknown"), e.MoveSlot("head", 5),
	} {
		if err == nil {
			t.Fatal("accepted invalid slot edit")
		}
	}
	if !bytes.Equal(before, snapshot(t, e)) || e.Records() != n {
		t.Fatal("failed edit changed journal")
	}
	must(t, e.RemoveSlot("glasses"))
	ids, err := e.LibrarySlots()
	must(t, err)
	if !slices.Equal(ids, []string{"glasses"}) {
		t.Fatal(ids)
	}
	must(t, e.AddSlot(ids[0]))
	must(t, e.SetSlot("glasses", true, "head"))
	_, err = e.Swap("glasses", "parts/glasses.gltf#Glasses")
	must(t, err)
	if e.SetSlot("glasses", true, "") == nil {
		t.Fatal("rigid glasses require a joint")
	}
	must(t, e.SetSlot("glasses", false, "head"))
	old := snapshot(t, e)
	must(t, e.MoveSlot("glasses", 0))
	if p := e.Preset(); p.Rig.Slots[0].ID != "glasses" || p.Rig.Slots[0].Optional || p.Parts[0] != "parts/glasses.gltf#Glasses" {
		t.Fatal(p.Rig, p.Parts)
	}
	saved := snapshot(t, e)
	must(t, e.Undo())
	if !bytes.Equal(old, snapshot(t, e)) {
		t.Fatal("undo did not restore slot and part order")
	}
	must(t, e.Redo())
	must(t, e.Save())
	must(t, e.Close())
	e = open(t, root)
	if !bytes.Equal(saved, snapshot(t, e)) || !maps.Equal(sources, Hashes(t, filepath.Join(root, "parts"))) {
		t.Fatal("changed sources or lost slot settings")
	}
}

func TestRigJointOffset(t *testing.T) {
	root := project(t)
	e := open(t, root)
	initial, n := snapshot(t, e), e.Records()
	o := JointOffset{Yaw: math.Pi / 2, Translation: [3]float32{.1, .2, .3}}
	if e.SetJointOffset("missing", o) == nil || e.SetJointOffset("head", JointOffset{Yaw: float32(math.NaN())}) == nil || e.Records() != n {
		t.Fatal("invalid base pose accepted")
	}
	must(t, e.SetJointOffset("head", o))
	bind := mgl32.Translate3D(0, 1, 0)
	got := e.Assembly().Offsets["head"].Apply(bind).Mul4x1(mgl32.Vec4{0, 0, 1, 1})
	if !got.ApproxEqualThreshold(mgl32.Vec4{1.1, 1.2, .3, 1}, 1e-6) {
		t.Fatal(got)
	}
	must(t, e.SetJointOffset("head", JointOffset{}))
	if !bytes.Equal(initial, snapshot(t, e)) {
		t.Fatal("reset left offsets behind")
	}
	must(t, e.Undo())
	must(t, e.Save())
	must(t, e.Close())
	e = open(t, root)
	if e.Assembly().Offsets["head"] != o || e.Dirty() {
		t.Fatal("missing base pose on reopen")
	}
}

func TestRigAudition(t *testing.T) {
	e := open(t, project(t))
	o := JointOffset{Roll: math.Pi / 2}
	must(t, e.SetJointOffset("head", o))
	bind := mgl32.Scale3D(-2, 3, 4)
	want := mgl32.HomogRotate3DZ(math.Pi / 2).Mul4(bind)
	if !o.Apply(bind).ApproxEqualThreshold(want, 1e-5) {
		t.Fatal("sheared base pose", o.Apply(bind))
	}
	a, err := e.Audition(e.Preset().Lines[0].ID)
	must(t, err)
	pose := a.JointTransform("head", bind)
	must(t, e.Undo())
	if a.JointTransform("head", bind) != pose {
		t.Fatal("open audition changed when preset changed")
	}
	b, err := e.Audition(e.Preset().Lines[0].ID)
	must(t, err)
	if b.JointTransform("head", bind) == pose {
		t.Fatal("new audition ignored undo")
	}
	if testing.AllocsPerRun(100, func() { a.JointTransform("head", bind) }) != 0 {
		t.Fatal("per-joint allocation")
	}
}
