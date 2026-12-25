package character

import (
	"bytes"
	"maps"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"
)

func changeSource(t *testing.T, root, rel string, changes ...string) {
	t.Helper()
	name := filepath.Join(root, rel)
	b, err := os.ReadFile(name)
	must(t, err)
	for i := 0; i < len(changes); i += 2 {
		before := []byte(changes[i])
		if !bytes.Contains(b, before) {
			t.Fatal("expected source value", changes[i])
		}
		b = bytes.ReplaceAll(b, before, []byte(changes[i+1]))
	}
	must(t, os.WriteFile(name, b, 0600))
}

func TestCharacterReimport(t *testing.T) {
	root := project(t)
	var steps []byte
	t.Run("review", func(t *testing.T) {
		e := open(t, root)
		choices, err := e.Clips()
		must(t, err)
		must(t, e.SetClip("greet", &choices[0]))
		must(t, e.Save())
		original := snapshot(t, e)
		originalDisk, err := os.ReadFile(filepath.Join(root, "guide.character"))
		must(t, err)
		records := e.Records()
		changeSource(t, root, "parts/head.gltf", `"Head"`, `"Head2"`, `"viseme.aa"`, `"talk.open"`)
		parts := Hashes(t, filepath.Join(root, "parts"))
		review, err := e.ReviewReimport()
		must(t, err)
		items := review.Items()
		mapping := map[int]string{}
		for i, item := range items {
			if !item.Missing {
				continue
			}
			t.Log("missing", item.Kind, item.Name, item.Uses, item.Choices)
			switch item.Name {
			case "parts/head.gltf#Head":
				mapping[i] = "parts/head.gltf#Head2"
			case "viseme.aa":
				if !slices.Contains(item.Uses, "greet / speech") {
					t.Fatal(item)
				}
				mapping[i] = "talk.open"
			default:
				t.Fatal("spurious conflict", item)
			}
		}
		if len(mapping) != 2 {
			t.Fatal(items)
		}
		if _, err := review.Simulate(nil); err == nil {
			t.Fatal("accepted missing refs")
		}
		preview, err := review.Simulate(mapping)
		must(t, err)
		if _, ok := preview.Assembly().Slot("head"); !ok {
			t.Fatal("missing head")
		}
		if !bytes.Equal(original, snapshot(t, e)) || e.Records() != records || e.Dirty() {
			t.Fatal("review edited preset")
		}
		disk, err := os.ReadFile(filepath.Join(root, "guide.character"))
		must(t, err)
		if !bytes.Equal(originalDisk, disk) || !maps.Equal(parts, Hashes(t, filepath.Join(root, "parts"))) {
			t.Fatal("cancel modified files")
		}
		// Reject a changed consumer even when its JSON still decodes.
		changeSource(t, root, "parts/head.gltf", "Head2", "Head3")
		if err := preview.Confirm(); err == nil || e.Records() != records {
			t.Fatal("accepted stale plan")
		}
		changeSource(t, root, "parts/head.gltf", "Head3", "Head2")
		must(t, e.Close())
		// A fresh editor with no usable old assembly must offer the same repair.
		e = open(t, root)
		if e.Problem() == nil {
			t.Fatal("broken references went unnoticed")
		}
		review, err = e.ReviewReimport()
		must(t, err)
		mapping = map[int]string{}
		for i, item := range review.Items() {
			if item.Missing {
				switch item.Kind {
				case "Part":
					mapping[i] = "parts/head.gltf#Head2"
				case "Morph":
					mapping[i] = "talk.open"
				}
			}
		}
		preview, err = review.Simulate(mapping)
		must(t, err)
		n := e.Records()
		must(t, preview.Confirm())
		if e.Dirty() || e.Records() != n+1 || e.Problem() != nil {
			t.Fatal("not one saved edit", e.Problem(), e.Records(), n)
		}
		if err := preview.Confirm(); err == nil {
			t.Fatal("duplicate confirmation")
		}
		steps = snapshot(t, e)
		if !maps.Equal(parts, Hashes(t, filepath.Join(root, "parts"))) {
			t.Fatal("source files changed")
		}
	})
	t.Run("reopen", func(t *testing.T) {
		e := open(t, root)
		if e.Problem() != nil || !bytes.Equal(steps, snapshot(t, e)) {
			t.Fatal("reopen", e.Problem())
		}
		head, ok := e.Assembly().Slot("head")
		if !ok || head.ID != "parts/head.gltf#Head2" || e.Preset().Rig.Slots[1].Attach != "head" {
			t.Fatal(head)
		}
		a, err := e.Audition("greet")
		must(t, err)
		seen := false
		for at := time.Duration(0); at < time.Second; at += 10 * time.Millisecond {
			a.Seek(at)
			if a.Viseme() == "talk.open" {
				for _, w := range a.Face.Weights {
					if w.Morph == "talk.open" && w.Value > 0 {
						seen = true
					}
				}
			}
		}
		if !seen || a.Line().Clip == nil || a.Line().Clip.Name != "Look around" {
			t.Fatal("lost speech or clip")
		}
		must(t, e.Undo())
		if e.Problem() == nil {
			t.Fatal("undo did not restore broken references")
		}
		must(t, e.Redo())
		if !bytes.Equal(steps, snapshot(t, e)) || e.Problem() != nil {
			t.Fatal("redo", e.Problem())
		}
	})
}

func TestReimportJoint(t *testing.T) {
	root := project(t)
	e := open(t, root)
	choices, err := e.Clips()
	must(t, err)
	must(t, e.SetClip("greet", &choices[0]))
	must(t, e.RenameJoint("head", "crown"))
	must(t, e.Save())
	original := e.Preset().Clone()
	for _, file := range e.preset.sources() {
		changeSource(t, root, file, `"name":"head"`, `"name":"neck"`)
	}
	r, err := e.ReviewReimport()
	must(t, err)
	changes := map[int]string{}
	for i, item := range r.Items() {
		if item.Missing && item.Kind == "Joint" && item.Name == "head" {
			changes[i] = "neck"
			t.Log(item.Uses)
		}
	}
	if len(changes) != 1 {
		t.Fatal(r.Items())
	}
	candidate, err := r.Simulate(changes)
	must(t, err)
	must(t, candidate.Confirm())
	if !reflect.DeepEqual(original.Lines, e.Preset().Lines) || e.Preset().ProjectJoint("neck") != "crown" {
		t.Fatal("motion lost")
	}
	a, err := e.Audition("greet")
	must(t, err)
	if a.role("crown") != "head" {
		t.Fatal("lost gaze role", a.role("crown"))
	}
}

func TestReimportClip(t *testing.T) {
	root := project(t)
	e := open(t, root)
	choices, err := e.Clips()
	must(t, err)
	must(t, e.SetClip("greet", &choices[0]))
	original := snapshot(t, e)
	// A renamed source clip must not overwrite authored keys on review.
	changeSource(t, root, "animations/gestures.gltf", "Look around", "Inspect")
	r, err := e.ReviewReimport()
	must(t, err)
	var m = map[int]string{}
	for i, item := range r.Items() {
		if item.Kind == "Clip" && item.Name == "greet" && item.Missing {
			for _, v := range item.Choices {
				if strings.HasSuffix(v, " / Inspect") {
					m[i] = v
				}
			}
		}
	}
	if len(m) != 1 {
		t.Fatal(r.Items())
	}
	keep, err := r.Simulate(nil)
	must(t, err)
	if keep.Preset().Lines[0].Clip.Name != "Look around" {
		t.Fatal("unexpected implicit clip replacement")
	}
	replacement, err := r.Simulate(m)
	must(t, err)
	if replacement.Preset().Lines[0].Clip.Name != "Inspect" {
		t.Fatal("clip selection ignored")
	}
	changeSource(t, root, "animations/gestures.gltf", "Inspect", "Changed")
	if replacement.Confirm() == nil || !bytes.Equal(original, snapshot(t, e)) {
		t.Fatal("accepted a stale clip")
	}
	changeSource(t, root, "animations/gestures.gltf", "Changed", "Inspect")
	must(t, replacement.Confirm())
	if e.Preset().Lines[0].Clip.Name != "Inspect" {
		t.Fatal("missing clip")
	}
}

func TestReimportValidation(t *testing.T) {
	root := project(t)
	e := open(t, root)
	original := snapshot(t, e)
	for _, name := range e.preset.sources() {
		if name == "parts/hair_a.gltf" {
			must(t, os.WriteFile(filepath.Join(root, name), partSource(1.8, mesh{name: "HairA", slot: "hair", morphs: []string{"hair_volume"}}), 0600))
		}
		changeSource(t, root, name, `"name":"head"`, `"name":"newHead"`)
	}
	r, err := e.ReviewReimport()
	must(t, err)
	mapping := map[int]string{}
	for i, item := range r.Items() {
		if item.Kind == "Joint" && item.Name == "head" {
			mapping[i] = "newHead"
		}
	}
	if _, err = r.Simulate(mapping); err == nil || !strings.Contains(err.Error(), "bind pose") {
		t.Fatal("accepted incompatible renamed skeleton", err)
	}
	if !bytes.Equal(snapshot(t, e), original) {
		t.Fatal("changed preset")
	}
	// Malformed files must not take down the review.
	must(t, os.WriteFile(filepath.Join(root, "parts/head.gltf"), []byte(`{"asset":{"version":"2.0","copyright":"test"},"nodes":[null]}`), 0600))
	r, err = e.ReviewReimport()
	must(t, err)
	if !slices.ContainsFunc(r.Items(), func(item ReimportItem) bool { return item.Name == "parts/head.gltf#Head" && item.Missing }) {
		t.Fatal("broken part not reported")
	}
	if _, err := r.Simulate(map[int]string{0: "outside.gltf#A"}); err == nil {
		t.Fatal("unreviewed mapping accepted")
	}
}

func TestHeadDiagnostics(t *testing.T) {
	for _, tc := range []struct {
		name   string
		height float32
		skin   int
		reason string
	}{
		{"Tall", 1.8, 0, "incompatible with rig"},
		{"Loose", 1.6, 1, "missing required attachment"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			root := project(t)
			file := "parts/" + tc.name + ".gltf"
			id := file + "#" + tc.name
			must(t, os.WriteFile(filepath.Join(root, file), partSource(tc.height, mesh{name: tc.name, slot: "head", skin: tc.skin}), 0600))
			seen := Hashes(t, filepath.Join(root, "parts"))
			e := open(t, root)
			before := snapshot(t, e)
			n := e.Records()
			_, err := e.Swap("head", id)
			if err == nil || !strings.Contains(err.Error(), id) || !strings.Contains(err.Error(), `joint "head"`) || !strings.Contains(err.Error(), tc.reason) {
				t.Fatal("missing diagnostic", err)
			}
			t.Log(err)
			if n != e.Records() || !bytes.Equal(before, snapshot(t, e)) || !maps.Equal(seen, Hashes(t, filepath.Join(root, "parts"))) {
				t.Fatal("failed swap mutated project")
			}
		})
	}
}
