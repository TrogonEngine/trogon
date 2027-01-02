//go:build agentapi

package studio

import (
	"encoding/json"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/trogonengine/trogon/authoring/editor/panels/clipreview"
)

func TestEntityClipReview(t *testing.T) {
	e := partStudio(t)
	selectObjects(t, e, 3)
	d, err := e.newEntityClip()
	logicCheck(t, err)
	logicCheck(t, d.newTarget("Left"))
	d.seek(7)
	logicCheck(t, d.setKey([]byte("[5,1,0]"), false))
	share := func() string {
		t.Helper()
		clipChoice(t, e, "Share animation")
		if e.sheet == d.s {
			t.Fatal(d.s.problem)
		}
		for _, r := range e.sheet.rows("") {
			if _, dir, ok := strings.Cut(r.label, " -animation "); ok {
				return dir
			}
		}
		t.Fatal("missing setup")
		return ""
	}
	dir := share()
	e.leaveSheet()
	if _, err := os.Stat(dir); !os.IsNotExist(err) {
		t.Fatal("still sharing after cancel")
	}
	dir = share()
	data, err := clipreview.Call(dir, map[string]json.RawMessage{"op": json.RawMessage(`"inspect"`)})
	logicCheck(t, err)
	var draft clipreview.Draft
	logicCheck(t, json.Unmarshal(data, &draft))
	if draft.Target != "Left" || len(draft.Clip.Tracks[0].Keys) != 2 || len(draft.Clip.Targets) != 0 {
		t.Fatal("missing unsaved animation", draft)
	}
	rev, _ := json.Marshal(draft.Revision)
	_, err = clipreview.Call(dir, map[string]json.RawMessage{"op": json.RawMessage(`"propose"`), "revision": rev, "name": json.RawMessage(`"Lower"`), "keys": json.RawMessage(`[{"track":0,"frame":7,"value":[3,0,0]}]`)})
	logicCheck(t, err)
	until(t, e, e.view.w.App(), "proposal", func() bool { return e.sheet.animate == nil || e.sheet.animate(time.Now()) })
	e.paint(testSize)
	clipChoice(t, e, "Compare with current animation")
	if d.comparing == nil || d.transform(7).Position[0] != 5 || d.comparing.bound.TransformAt(d.edit.roots[0].from, 7).Position[0] != 3 {
		t.Fatal("lost original or variation", e.sheet.problem)
	}
	clipChoice(t, e, "Restore entire variation")
	if d.transform(7).Position[0] != 3 || len(d.clip.Tracks[0].Keys) != 1 || d.file.Name() != "" {
		t.Fatal("wrong target or unexpected save")
	}
	d.restore(false)
	if d.transform(7).Position[0] != 5 {
		t.Fatal("undo lost unsaved edits")
	}
	draft.Clip.Tracks[0].Keys[0].Value = json.RawMessage(`"invalid position"`)
	if err := d.reviewVariation(clipreview.Proposal{Name: "Rejected", Clip: draft.Clip}); err == nil || len(d.variations) != 1 {
		t.Fatal("accepted invalid component data")
	}
}
