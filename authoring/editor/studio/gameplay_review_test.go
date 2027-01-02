package studio

import (
	"encoding/json/v2"
	"image"
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/trogonengine/trogon/authoring/editor/internal/rulechange"
	"github.com/trogonengine/trogon/foundation/core"
	"github.com/trogonengine/trogon/foundation/core/contracts/platform"
	"github.com/trogonengine/trogon/foundation/core/contracts/world"
	"github.com/trogonengine/trogon/foundation/core/gameplay"
	"github.com/trogonengine/trogon/foundation/core/store"
)

func stageReview(t *testing.T, e *studio, changes ...rulechange.Change) {
	t.Helper()
	data, err := json.Marshal(rulechange.Proposal(changes))
	logicCheck(t, err)
	logicCheck(t, os.WriteFile(e.scene.Document.Source().Path+rulechange.Suffix, data, 0600))
}

func reviewExample(t *testing.T) *studio {
	t.Helper()
	a := core.NewApp(store.NewPlugin(), previewTypes{}, logicTypes{})
	logicCheck(t, a.Start())
	t.Cleanup(func() { logicCheck(t, a.Shutdown()) })
	e := &studio{root: t.TempDir(), path: "lift.scene"}
	logicCheck(t, os.CopyFS(e.root, os.DirFS("../examples/signals")))
	logicCheck(t, e.Init(a))
	t.Cleanup(func() {
		if e.play != nil {
			logicCheck(t, e.play.Stop())
		}
		logicCheck(t, e.scene.Document.Close())
	})
	return e
}

func TestGameplayReviewExample(t *testing.T) {
	e := reviewExample(t)
	st := e.store()
	id := e.nodes[1].id
	obj, _ := st.Lookup(id)
	g := st.Get(obj, gameplay.GraphComponentID).(*gameplay.Graph)
	before, err := gameplay.Rules(g.Nodes)
	logicCheck(t, err)
	after := []string{before[0], "when flag then approach y 2.4 by 0.05 else approach y 0.1 by 0.025"}
	stageReview(t, e, rulechange.Change{Entity: id.String(), Before: before, After: after})
	// A proposal resolves to its own entity even from another graph.
	click := logicClick(t, e)
	click("open", 0)
	click("review", 0)
	signalPanelSize(t, e, "review", image.Pt(1280, 800))
	signalPanel(t, e, "review-small")
	if e.current().name != "Lift" || e.logic.selected != 3 || e.logic.nodes[3].Value != 2.4 || e.scene.Document.Dirty() {
		t.Fatal(e.current().name, e.logic.selected, e.status)
	}
	comparison := e.logic.review
	click("try", 0)
	click("follow", 0)
	if e.current().name != "Switch" {
		t.Fatal(e.status)
	}
	click("pulse", 0)
	click("step", 0)
	click("pause", 0)
	e.advance(59)
	if e.nodes[1].local[1] != 2.4 {
		t.Fatal("test copy missed the proposed target")
	}
	e.execute(platform.KeyEscape, false)
	if e.current().id != id || e.current().local[1] != .1 || e.logic.review != comparison || e.logic.selected != 3 || e.scene.Document.Dirty() {
		t.Fatal("stop did not restore the review", e.status)
	}
}

func TestGameplayReviewApply(t *testing.T) {
	e, click, reopen := logicStudio(t, false)
	click("open", 0)
	click("receiver", 0)
	g, _ := e.logicGraph()
	before, err := gameplay.Rules(g.Nodes)
	logicCheck(t, err)
	base := e.current().local[1]
	after := []string{before[0], "up:  when flag then approach y 2.4 by 0.125 else approach y 0.1 by 0.025"}
	proposed, err := gameplay.EncodeRules(after)
	logicCheck(t, err)
	p := rulechange.Change{Entity: e.current().id.String(), Before: before, After: after}
	stageReview(t, e, p)
	check := func(data core.Array) {
		t.Helper()
		actual, ok := e.logicGraph()
		if !ok || actual.Nodes != data {
			t.Fatal("wrong graph", e.status)
		}
	}
	click("review", 0)
	click("current", 0)
	if e.logic.source != g.Nodes {
		t.Fatal("wrong base")
	}
	click("proposed", 0)
	if e.logic.source != proposed {
		t.Fatal("wrong proposal")
	}
	check(g.Nodes)
	click("cancel", 0)
	check(g.Nodes)
	click("review", 0)
	click("try", 0)
	if e.play == nil || !e.held {
		t.Fatal(e.status)
	}
	check(proposed)
	click("signal", 0)
	click("step", 0)
	if e.current().local[1] != base+.125 {
		t.Fatal("wrong velocity", e.current().local[1])
	}
	e.execute(platform.KeyEscape, false)
	check(g.Nodes)
	if e.current().local[1] != base || e.logic.review == nil || !e.scene.Document.Dirty() {
		t.Fatal("play lost unsaved authoring", e.status)
	}
	click("apply", 0)
	check(proposed)
	e.execute(platform.KeyZ, true)
	check(g.Nodes)
	e.execute(platform.KeyY, true)
	check(proposed)
	reopen()
	check(proposed)
}

func TestGameplayReviewRejectsStaleEdits(t *testing.T) {
	e, click, _ := logicStudio(t, false)
	click("open", 0)
	click("sender", 0)
	g, _ := e.logicGraph()
	before, err := gameplay.Rules(g.Nodes)
	logicCheck(t, err)
	p := rulechange.Change{Entity: e.current().id.String(), Before: before, After: []string{"when interact then send 3"}}
	stageReview(t, e, p)
	click("review", 0)
	p.After[0] = "when interact then send 4"
	stageReview(t, e, p)
	for _, key := range []string{"try", "apply"} {
		click(key, 0)
		got, _ := e.logicGraph()
		if got.Nodes != g.Nodes || e.play != nil || !strings.Contains(e.status, "proposal changed") {
			t.Fatal("replaced file was accepted", e.status)
		}
	}
	click("cancel", 0)
	click("node/2", 0)
	click("mode", 0)
	click("channel", 1)
	click("review", 0)
	if e.logic.review != nil || !strings.Contains(e.status, "rules changed") {
		t.Fatal("stale edit was accepted", e.status)
	}
}

func TestGameplayRuleDiff(t *testing.T) {
	a, b := []string{"a", "b", "c", "d"}, []string{"new", "a", "changed", "c"}
	if got := ruleDiff(a, b); !slices.Equal(got, []rulePair{{-1, 0}, {1, 2}, {3, -1}}) {
		t.Fatal(got)
	}
}

func TestGameplayReviewLongProgramAndLock(t *testing.T) {
	e, click, _ := logicStudio(t, false)
	click("open", 0)
	click("sender", 0)
	g, _ := e.logicGraph()
	before, err := gameplay.Rules(g.Nodes)
	logicCheck(t, err)
	id := e.current().id
	after := []string{strings.Repeat("w", 225) + ": toggle", before[0], "send 3"}
	stageReview(t, e, rulechange.Change{Entity: id.String(), Before: before, After: after})
	click("review", 0)
	click("more-text", 0)
	click("next-change", 0)
	if r := e.logic.review; r.page != 0 || r.at != 1 || e.logic.selected != 3 {
		t.Fatal("wrong rule or page", r.page, r.at, e.logic.selected)
	}
	click("current", 0)
	click("prev-change", 0)
	click("proposed", 0)
	st := e.store()
	obj, _ := st.Lookup(id)
	info, err := st.Add(obj, world.EditorInfoComponentID)
	logicCheck(t, err)
	info.(*world.EditorInfo).Locked = true
	click("apply", 0)
	if got, _ := e.logicGraph(); got.Nodes != g.Nodes || !strings.Contains(e.status, "unlock") {
		t.Fatal("overwrote locked graph", e.status)
	}
}
