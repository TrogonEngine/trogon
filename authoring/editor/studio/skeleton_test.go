package studio

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"image/png"
	"maps"
	"math"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/trogonengine/trogon/authoring/editor/panels/character"
	"github.com/trogonengine/trogon/foundation/core/contracts/platform"
)

func TestSkeletonInspector(t *testing.T) {
	a := openCharacterForTest(t, "mesh.character")
	s, c := a.s, &a.s.char
	capture := func(name string) {
		if dir := os.Getenv("TROGON_RIG_OUT"); dir != "" {
			f, err := os.Create(filepath.Join(dir, name+".png"))
			if err != nil {
				t.Fatal(err)
			}
			defer f.Close()
			if err := png.Encode(f, s.layer); err != nil {
				t.Fatal(err)
			}
		}
	}
	a.key(platform.KeyI, false, 1)
	a.key(platform.KeyEnter, false, 1)
	a.key(platform.KeyR, false, 1)
	capture("slots")
	a.nudge("rig/hierarchy", 0, 1)
	capture("hierarchy")
	initial, _ := c.ed.Snapshot()
	if c.rig.hierarchy == nil || c.rig.hierarchy.parent != "hips" {
		t.Fatal("missing parent", s.status)
	}
	a.nudge("rig/parent", -1, 1)
	a.nudge("rig/reparent", 0, 1)
	node := func(name string) character.RigNode {
		b, ok := c.ed.Assembly().Skeletons["mesh/guide.gltf"].Joint(name)
		if !ok {
			t.Fatal(name, s.status)
		}
		return b
	}
	if b := node("head"); b.Parent != -1 || b.Bind[13] != 1.6 {
		t.Fatal("world was not preserved", b, s.status)
	}
	a.key(platform.KeyZ, true, 1)
	if got, _ := c.ed.Snapshot(); !bytes.Equal(initial, got) {
		t.Fatal("undo parent")
	}
	a.nudge("rig/parent", -1, 1)
	a.nudge("rig/keep", 0, 1)
	a.nudge("rig/reparent", 0, 1)
	if b := node("head"); b.Parent != -1 || b.Bind[13] != .6 {
		t.Fatal("keep local", b, s.status)
	}
	a.key(platform.KeyZ, true, 1)
	a.nudge("rig/rest/X", 1, 1)
	a.nudge("rig/rest/Yaw", -1, 1)
	if b := node("head"); b.Bind[12] != .01 || b.Bind[0] == 1 || b.Rebind == mgl32.Ident4() {
		t.Fatal("rest", b)
	}
	angles, ok := restAngles(node("head"))
	if !ok || math.Abs(angles[0]+5) > 1e-4 {
		t.Fatal("rotation readout", angles)
	}
	a.nudge("rig/rename", 0, 1)
	for _, r := range "hips" {
		s.dialogueText(r)
	}
	a.key(platform.KeyEnter, false, 1)
	if c.draft == nil || c.draft.problem == "" {
		t.Fatal("duplicate accepted")
	}
	a.key(platform.KeyA, true, 1)
	for _, r := range "Coroa" {
		s.dialogueText(r)
	}
	a.key(platform.KeyEnter, false, 1)
	if c.draft != nil || c.rig.joint != "Coroa" || node("Coroa").Bind[12] != .01 {
		t.Fatal(s.status)
	}
	capture("renamed")
	a.key(keyPlay, false, 1)
	if c.aud == nil {
		t.Fatal(s.status)
	}
	c.aud.Seek(150 * time.Millisecond)
	a.s.paint(a.size)
	if c.mesh.img == nil || c.aud.Line().Clip.Channels[0].Joint != "Coroa" {
		t.Fatal("renamed clip")
	}
	a.key(platform.KeyEscape, false, 1)
	a.nudge("rig/back", 0, 1)
	if c.rig == nil || c.rig.hierarchy != nil {
		t.Fatal("back")
	}
}

// Wear a rigid helmet on the existing shaded fixture. A rotated third
// joint in a second skin is a nontrivial new parent for the head.
func TestSkeletonRestVertices(t *testing.T) {
	a := openCharacterForTest(t, "mesh.character")
	s := a.s
	ed := s.char.ed
	file := filepath.Join(s.root, "mesh/guide.gltf")
	check := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	data, err := os.ReadFile(file)
	check(err)
	var doc map[string]any
	check(json.Unmarshal(data, &doc))
	nodes := doc["nodes"].([]any)
	helmet := nodes[3].(map[string]any)
	delete(helmet, "skin")
	helmet["translation"] = []float64{0, -1.6, 0}
	nodes[1].(map[string]any)["children"] = []int{3}
	nodes[0].(map[string]any)["children"] = []int{1, 5}
	doc["nodes"] = append(nodes, map[string]any{"name": "support", "translation": []float64{.4, .1, .2}, "rotation": []float64{0, .6, 0, .8}})
	doc["skins"] = append(doc["skins"].([]any), map[string]any{"joints": []int{5}})
	for _, scene := range doc["scenes"].([]any) {
		scene.(map[string]any)["nodes"] = []int{0, 2, 4}
	}
	data, err = json.Marshal(doc)
	check(err)
	check(os.WriteFile(file, data, 0600))
	check(ed.Edit("Adopt fixture", func(p *character.Preset) error { p.Rig.BindPose = ""; return nil }))
	choices, err := ed.Clips()
	check(err)
	check(ed.SetClip("greet", &choices[0]))
	assets := digests(t, filepath.Join(s.root, "mesh"))
	type positions struct{ skin, rigid []vec }
	pose := func(animate bool) positions {
		src, err := readCharacterMesh(s.root, ed.Assembly())
		check(err)
		m := characterMesh{sources: src, assembly: ed.Assembly()}
		var aud *character.Audition
		if animate {
			aud, err = ed.Audition("greet")
			check(err)
			aud.Seek(150 * time.Millisecond)
		}
		if !m.pose(aud, ed.Preset().Weights, false) {
			t.Fatal("failed to pose mesh")
		}
		var out positions
		for _, source := range src {
			for _, part := range source.parts {
				if len(part.skin) == 0 {
					out.rigid = append(out.rigid, part.posed...)
				} else {
					out.skin = append(out.skin, part.posed...)
				}
			}
		}
		if len(out.skin) == 0 || len(out.rigid) == 0 {
			t.Fatal("missing geometry")
		}
		return out
	}
	delta := func(a, b []vec) float32 {
		if len(a) != len(b) {
			t.Fatal("vertex count changed")
		}
		var worst float32
		for i, v := range a {
			worst = max(worst, v.Sub(b[i]).Len())
		}
		if math.IsNaN(float64(worst)) {
			t.Fatal("nonfinite vertex")
		}
		return worst
	}
	const tolerance = 1e-5
	rest := pose(false)
	before, _ := ed.Snapshot()
	check(ed.ReparentJoint("head", "support", true))
	after := pose(false)
	drift, rigid := delta(rest.skin, after.skin), delta(rest.rigid, after.rigid)
	t.Logf("keep world, %d skin vertices max drift %.8g, %d helmet vertices max drift %.8g, tolerance %g", len(rest.skin), drift, len(rest.rigid), rigid, tolerance)
	if drift > tolerance || rigid > tolerance {
		t.Fatal("rest pose drift")
	}
	playing := pose(true)
	if delta(playing.skin, after.skin) < .001 || delta(playing.rigid, after.rigid) < .001 {
		t.Fatal("motion lost")
	}
	n := ed.Records()
	if ed.ReparentJoint("support", "head", true) == nil || ed.Records() != n {
		t.Fatal("cycle accepted")
	}
	check(ed.AdjustRest("support", character.JointOffset{Translation: [3]float32{.2, 0, 0}, Yaw: .2}))
	moved := pose(false)
	t.Logf("new rest, skin drift %.8g, rigid displacement %.8g", delta(rest.skin, moved.skin), delta(rest.rigid, moved.rigid))
	if delta(rest.skin, moved.skin) > tolerance || delta(rest.rigid, moved.rigid) < .01 {
		t.Fatal("incorrect inverse binds or detached helmet")
	}
	check(ed.Undo())
	check(ed.Undo())
	got, _ := ed.Snapshot()
	if !bytes.Equal(before, got) || !maps.Equal(assets, digests(t, filepath.Join(s.root, "mesh"))) {
		t.Fatal("source or hierarchy changed")
	}
	t.Logf("source SHA-256 unchanged %x", sha256.Sum256(data))
}
