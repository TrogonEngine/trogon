package character

import (
	"bytes"
	"maps"
	"math"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/qmuntal/gltf"
)

func TestSkeletonOperations(t *testing.T) {
	root := project(t)
	sources := Hashes(t, filepath.Join(root, "parts"))
	clips := Hashes(t, filepath.Join(root, "animations"))
	var saved, old []byte
	t.Run("edit", func(t *testing.T) {
		e := open(t, root)
		_, err := e.Swap("glasses", "parts/glasses.gltf#Glasses")
		must(t, err)
		choices, err := e.Clips()
		must(t, err)
		must(t, e.SetClip("greet", &choices[0]))
		must(t, e.SetJointOffset("head", JointOffset{Pitch: .1}))
		old = snapshot(t, e)
		n := e.Records()
		for _, err := range []error{
			e.ReparentJoint("hips", "head", true), e.ReparentJoint("hips", "hips", false), e.ReparentJoint("head", "missing", false),
			e.RenameJoint("head", "hips"), e.RenameJoint("head", ""), e.RenameJoint("head", "   "), e.RenameJoint("missing", "neck"),
			e.AdjustRest("head", JointOffset{Pitch: float32(math.NaN())}),
		} {
			if err == nil {
				t.Fatal("invalid edit accepted")
			}
		}
		if e.Records() != n || !bytes.Equal(old, snapshot(t, e)) {
			t.Fatal("invalid edit affected journal")
		}
		before, err := e.Audition("greet")
		must(t, err)
		must(t, e.RenameJoint("head", "Crown"))
		if e.Records() != n+1 {
			t.Fatal("rename needs one step")
		}
		p := e.Preset()
		if p.Offsets["Crown"].Pitch != .1 || p.Rig.Slots[1].Attach != "Crown" || p.Lines[0].Clip.Channels[0].Joint != "Crown" {
			t.Fatal("references not renamed")
		}
		uses := e.Assembly().JointUses(p, "Crown")
		t.Log("affected", uses)
		for _, use := range []JointUse{{"Slot", "glasses"}, {"Body", "greet / Crown"}, {"Clip", "greet / Crown / rotation"}, {"Offset", "Crown"}} {
			if !slices.Contains(uses, use) {
				t.Fatal(use, uses)
			}
		}
		after, err := e.Audition("greet")
		must(t, err)
		for at := time.Duration(0); at <= 1500*time.Millisecond; at += time.Millisecond * 25 {
			before.Seek(at)
			after.Seek(at)
			if before.Head() != after.Head() || before.JointTransform("head", mgl32.Ident4()) != after.JointTransform("Crown", mgl32.Ident4()) {
				t.Fatal("rename changed body or gaze", at)
			}
		}
		must(t, e.Undo())
		if !bytes.Equal(old, snapshot(t, e)) {
			t.Fatal("undo rename")
		}
		must(t, e.Redo())
		must(t, e.ReparentJoint("Crown", "", true))
		saved = snapshot(t, e)
		must(t, e.Save())
	})
	t.Run("reopen", func(t *testing.T) {
		e := open(t, root)
		if e.Problem() != nil || !bytes.Equal(saved, snapshot(t, e)) {
			t.Fatal("reopen", e.Problem())
		}
		for file, s := range e.Assembly().Skeletons {
			b, ok := s.Joint("Crown")
			if !ok || b.Parent != -1 {
				t.Fatal(file, b)
			}
		}
		must(t, e.Undo())
		must(t, e.Undo())
		if !bytes.Equal(old, snapshot(t, e)) {
			t.Fatal("undo after save")
		}
		must(t, e.Redo())
		must(t, e.Redo())
		must(t, e.RenameJoint("Crown", "Head2"))
		_, err := e.Swap("hair", "parts/hair_b.gltf#HairB")
		must(t, err)
		choices, err := e.Clips()
		must(t, err)
		must(t, e.SetClip("greet", &choices[2]))
		if e.Preset().Lines[0].Clip.Channels[0].Joint != "Head2" {
			t.Fatal("clip import did not resolve rename")
		}
		if !maps.Equal(sources, Hashes(t, filepath.Join(root, "parts"))) || !maps.Equal(clips, Hashes(t, filepath.Join(root, "animations"))) {
			t.Fatal("an imported file changed")
		}
	})
}

func TestSkeletonBind(t *testing.T) {
	d := gltf.NewDocument()
	d.Nodes = []*gltf.Node{
		{Name: "helper", Children: []int{1, 3}, Translation: [3]float64{3, 5, 1}},
		{Name: "base", Children: []int{2}, Translation: [3]float64{0, 1, 0}},
		{Name: "tip", Translation: [3]float64{0, .6, 0}},
		{Name: "other", Translation: [3]float64{1, 0, 0}, Rotation: [4]float64{0, .6, 0, .8}, Scale: [3]float64{1.25, 1.25, 1.25}},
	}
	d.Skins = []*gltf.Skin{{Joints: []int{1, 2, 3}}}
	old, err := resolveSkeleton(d, nil)
	must(t, err)
	parent := "other"
	op := JointEdit{Joint: "base", Parent: &parent, KeepWorld: true}
	keep, err := resolveSkeleton(d, []JointEdit{op})
	must(t, err)
	for i, n := range keep.Nodes {
		if !matrixNear(old.Nodes[i].World, n.World, 1e-5) {
			t.Fatal("world drift", i, n)
		}
	}
	op.KeepWorld = false
	local, err := resolveSkeleton(d, []JointEdit{op})
	must(t, err)
	if old.Nodes[1].Bind != local.Nodes[1].Bind || old.Nodes[1].World == local.Nodes[1].World {
		t.Fatal("keep local")
	}
	for _, i := range []int{1, 2} {
		n := local.Nodes[i]
		if n.Rebind == mgl32.Ident4() || !matrixNear(n.World.Mul4(n.Rebind), old.Nodes[i].World, 1e-5) {
			t.Fatal("bind correction", i, n)
		}
	}
	d.Nodes[3].Scale = [3]float64{1, 0, 1}
	op.KeepWorld = true
	if _, err := resolveSkeleton(d, []JointEdit{op}); err == nil {
		t.Fatal("singular parent accepted")
	}
	d.Nodes[3].Name = "tip"
	if _, err := resolveSkeleton(d, []JointEdit{{Joint: "tip", Rename: "tail"}}); err == nil {
		t.Fatal("ambiguous name accepted")
	}
}
