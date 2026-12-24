package character

import (
	"bytes"
	"maps"
	"path/filepath"
	"testing"
)

func TestFacePresets(t *testing.T) {
	root := project(t)
	sources := Hashes(t, filepath.Join(root, "parts"))
	e := open(t, root)
	before := snapshot(t, e)
	if e.StoreFace(4) == nil || e.ApplyFace(2) == nil || !bytes.Equal(before, snapshot(t, e)) {
		t.Fatal("bad index or missing face changed document")
	}
	must(t, e.StoreFace(1))
	must(t, e.SetWeight("blink", 1))
	must(t, e.SetWeight("smile", .85))
	must(t, e.SetWeight("hair_volume", .15))
	must(t, e.StoreFace(2))
	before = snapshot(t, e)
	records := e.Records()
	must(t, e.ApplyFace(1))
	if e.Records() != records+1 || !maps.Equal(e.Preset().Weights, map[string]float64{"smile": .2, "hair_volume": .15}) {
		t.Fatal("incomplete or unrelated morph changes", e.Preset().Weights)
	}
	must(t, e.Undo())
	if !bytes.Equal(snapshot(t, e), before) {
		t.Fatal("undo did not restore every control")
	}
	must(t, e.Redo())
	must(t, e.Save())
	reopened := open(t, root)
	must(t, reopened.ApplyFace(2))
	if !bytes.Equal(snapshot(t, reopened), before) || !maps.Equal(sources, Hashes(t, filepath.Join(root, "parts"))) {
		t.Fatal("saved expressions changed or wrote a source")
	}
}

func TestFaceReimport(t *testing.T) {
	root := project(t)
	e := open(t, root)
	must(t, e.StoreFace(1))
	changeSource(t, root, "parts/head.gltf", `"smile"`, `"grin"`)
	review, err := e.ReviewReimport()
	must(t, err)
	choices := map[int]string{}
	for i, item := range review.Items() {
		if item.Kind == "Morph" && item.Name == "smile" {
			choices[i] = "grin"
		}
	}
	preview, err := review.Simulate(choices)
	must(t, err)
	must(t, preview.Confirm())
	must(t, e.SetWeight("grin", .7))
	must(t, e.ApplyFace(1))
	if e.Preset().Weights["grin"] != .2 {
		t.Fatal(e.Preset().Weights)
	}
}
