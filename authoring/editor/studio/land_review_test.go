//go:build agentapi

package studio

import (
	"bytes"
	"encoding/json"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/trogonengine/trogon/authoring/editor/panels/landreview"
	"github.com/trogonengine/trogon/foundation/core/contracts/platform"
)

func TestLandscapeReview(t *testing.T) {
	e, a := terrainStudio(t)
	addObject(t, e, "Terrain")
	e.view.focus = vec{0, 2, 0}
	e.editLandscape()
	before := docBytes(t, e)
	s := e.sheet
	choose := func(label string) { t.Helper(); e.runRow(toolRow(t, e, label)) }
	choose("Draw road")
	choose("Control points")
	logicCheck(t, e.sheet.enter("-5 0 350, 5 0 350"))
	choose("Back to layers")
	m, _ := e.view.terrain()
	check := func(want float32) {
		t.Helper()
		if y, _ := m.Height(0, 0); y != want || !bytes.Equal(before, docBytes(t, e)) {
			t.Fatalf("changed scene or incorrect preview, got %.2f want %.2f", y, want)
		}
	}
	share := func() string {
		t.Helper()
		choose("Share terrain")
		for _, r := range e.sheet.rows("") {
			if _, dir, ok := strings.Cut(r.label, " -terrain "); ok {
				return dir
			}
		}
		t.Fatal("missing setup", e.sheet.problem)
		return ""
	}
	check(3.5)
	dir := share()
	e.leaveSheet()
	if _, err := os.Stat(dir); !os.IsNotExist(err) {
		t.Fatal("left session after cancel")
	}
	check(3.5)
	propose := func() {
		t.Helper()
		dir := share()
		data, err := landreview.Call(dir, map[string]json.RawMessage{"op": json.RawMessage(`"inspect"`)})
		logicCheck(t, err)
		var d landreview.Draft
		logicCheck(t, json.Unmarshal(data, &d))
		if len(d.Layers) != 1 || len(d.Samples) != 81 || d.Samples[40].HeightCM != 350 || d.Samples[40].Biome != "path" {
			t.Fatal("missing unsaved surface", string(data))
		}
		revision, _ := json.Marshal(d.Revision)
		args := map[string]json.RawMessage{"op": json.RawMessage(`"propose"`), "revision": revision, "name": json.RawMessage(`"Stream"`), "layers": json.RawMessage(`[{"mode":"river","radius":2,"points":[{"x":0,"z":-3,"height_cm":-150},{"x":0,"z":3,"height_cm":-150}]}]`)}
		_, err = landreview.Call(dir, args)
		logicCheck(t, err)
		until(t, e, a, "terrain proposal", func() bool { return e.sheet.animate == nil || e.sheet.animate(time.Now()) })
		seenRadius := false
		e.access.publish = func(snapshot AccessibilitySnapshot) {
			for _, c := range snapshot.Controls {
				if c.Name == "Brush radius" && c.Value == "2 m" && c.Disabled {
					seenRadius = true
				}
			}
		}
		e.paint(testSize)
		e.access.publish = nil
		if !seenRadius {
			t.Fatal("missing visible brush radius in review")
		}
		check(3.5)
		choose("Preview proposal")
		check(-1.5)
	}
	propose()
	choose("Discard and return")
	check(3.5)
	propose()
	choose("Show original")
	check(3.5)
	choose("Preview proposal")
	choose("Keep in draft")
	if e.sheet != s {
		t.Fatal(e.sheet.problem)
	}
	check(-1.5)
	e.sheetKey(platform.KeyZ, true)
	check(3.5)
	e.sheetKey(platform.KeyY, true)
	check(-1.5)
	// A single proposal can change order, remove a layer and replace another.
	dir = share()
	data, err := landreview.Call(dir, map[string]json.RawMessage{"op": json.RawMessage(`"inspect"`)})
	logicCheck(t, err)
	var draft landreview.Draft
	logicCheck(t, json.Unmarshal(data, &draft))
	revision, _ := json.Marshal(draft.Revision)
	_, err = landreview.Call(dir, map[string]json.RawMessage{
		"op": json.RawMessage(`"propose"`), "revision": revision, "name": json.RawMessage(`"Higher bridge"`),
		"edits": json.RawMessage(`[
			{"action":"move","index":2,"to":1},
			{"action":"delete","index":1},
			{"action":"replace","index":1,"layer":{"mode":"road","radius":4,"mask":"water","exclude":true,"points":[{"x":0,"z":0,"height_cm":450}]}}
		]`),
	})
	logicCheck(t, err)
	until(t, e, a, "terrain revisions", func() bool { return e.sheet.animate == nil || e.sheet.animate(time.Now()) })
	for _, label := range []string{"Move layer 2 to 1 · river", "Delete layer 1 · river", "Replace layer 1 · road", "With · road"} {
		toolRow(t, e, label)
	}
	if row := toolRow(t, e, "Biome mask"); row.heading || row.note != "Except water" {
		t.Fatal("hidden mask", row.note)
	}
	e.paint(testSize)
	check(-1.5)
	choose("Preview proposal")
	check(4.5)
	choose("Show original")
	check(-1.5)
	choose("Preview proposal")
	choose("Keep in draft")
	check(4.5)
	e.sheetKey(platform.KeyZ, true)
	check(-1.5)
	e.sheetKey(platform.KeyY, true)
	check(4.5)
	s.foot[0].do()
	if e.sheet != nil || bytes.Equal(before, docBytes(t, e)) {
		t.Fatal("did not apply", s.problem)
	}
	e.execute(platform.KeyZ, true)
	if !bytes.Equal(before, docBytes(t, e)) {
		t.Fatal("one undo should restore the scene")
	}
}
