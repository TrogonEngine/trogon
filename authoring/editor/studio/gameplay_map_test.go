package studio

import (
	"image"
	"slices"
	"strings"
	"testing"

	"github.com/trogonengine/trogon/authoring/editor/internal/rulechange"
	"github.com/trogonengine/trogon/foundation/core/contracts/platform"
	"github.com/trogonengine/trogon/foundation/core/contracts/world"
	"github.com/trogonengine/trogon/foundation/core/gameplay"
)

func signalProposal(t *testing.T, e *studio) rulechange.Proposal {
	t.Helper()
	st := e.store()
	var p rulechange.Proposal
	for i, after := range [][]string{
		{"when interact then send 2"},
		{"when signal 2 then toggle", "when flag then approach y 2.4 by 0.05 else approach y 0.1 by 0.025"},
		{"when signal 2 then toggle", "when flag then light 2 else light 7"},
	} {
		id := e.nodes[i].id
		obj, _ := st.Lookup(id)
		before, err := gameplay.Rules(st.Get(obj, gameplay.GraphComponentID).(*gameplay.Graph).Nodes)
		logicCheck(t, err)
		p = append(p, rulechange.Change{Entity: id.String(), Before: before, After: after})
	}
	return p
}

func checkProposal(t *testing.T, e *studio, p rulechange.Proposal, applied bool) {
	t.Helper()
	st := e.store()
	for i, c := range p {
		obj, _ := st.Lookup(e.nodes[i].id)
		rules, err := gameplay.Rules(st.Get(obj, gameplay.GraphComponentID).(*gameplay.Graph).Nodes)
		logicCheck(t, err)
		want := c.Before
		if applied {
			want = c.After
		}
		if !slices.Equal(rules, want) {
			t.Fatalf("%s has %v, expected %v (%s)", e.nodes[i].name, rules, want, e.status)
		}
	}
}

func TestGameplayMapBatchReview(t *testing.T) {
	e := reviewExample(t)
	click := logicClick(t, e)
	p := signalProposal(t, e)
	stageReview(t, e, p...)
	click("open", 0)
	click("review", 0)
	checkMap := func(channel int) {
		t.Helper()
		e.paint(image.Pt(960, 600))
		m := &e.logic.route
		if !e.logic.mapView || m.channel != channel || len(m.sides[0]) != 1 || len(m.sides[1]) != 2 || len(m.channels) != 1 {
			t.Fatal("wrong connections", channel, m.channel, m.channels, e.status)
		}
	}
	checkMap(2)
	signalPanelSize(t, e, "map", image.Pt(1280, 800))
	click("current", 0)
	checkMap(1)
	click("proposed", 0)
	click("map/1/"+p[1].Entity, 0)
	if e.logic.mapView || e.current().name != "Lift" || e.logic.review.active != 1 {
		t.Fatal("map card did not open the reviewed graph")
	}
	click("next-change", 0)
	click("map", 0)
	checkMap(2)
	signalPanel(t, e, "map-small")
	signalPanelSize(t, e, "map-lift", image.Pt(1280, 800))
	click("next-target", 0)
	if e.current().name != "Lamp" {
		t.Fatal(e.status)
	}
	click("prev-target", 0)
	click("prev-target", 0)
	checkProposal(t, e, p, false)
	click("try", 0)
	checkProposal(t, e, p, true)
	click("pulse", 0)
	click("step", 0)
	checkMap(2)
	for _, g := range e.logic.route.sides[1] {
		if g.pending != 2 {
			t.Fatal("missing queued pulse", g.name)
		}
	}
	signalPanelSize(t, e, "map-play", image.Pt(1280, 800))
	click("step", 0)
	checkMap(2)
	for _, g := range e.logic.route.sides[1] {
		if g.pending != 0 || g.trace.Received != 2 || g.trace.Passed != 15 {
			t.Fatal("missing delivery", g)
		}
	}
	signalPanelSize(t, e, "map-received", image.Pt(1280, 800))
	click("map/1/"+p[1].Entity, 0)
	if e.nodes[2].light.Intensity != 2 || e.nodes[1].local[1] != .15 {
		t.Fatal(e.nodes[1].local, e.nodes[2].light)
	}
	e.execute(platform.KeyEscape, false)
	checkMap(2)
	checkProposal(t, e, p, false)
	if e.scene.Document.Dirty() {
		t.Fatal("trial modified scene")
	}
	click("apply", 0)
	checkProposal(t, e, p, true)
	e.execute(platform.KeyZ, true)
	checkProposal(t, e, p, false)
	e.execute(platform.KeyY, true)
	checkProposal(t, e, p, true)
}

func TestGameplayMapBatchRejectsPartialEdits(t *testing.T) {
	e := reviewExample(t)
	click := logicClick(t, e)
	p := signalProposal(t, e)
	stageReview(t, e, p...)
	click("open", 0)
	click("review", 0)
	st := e.store()
	obj, _ := st.Lookup(e.nodes[2].id)
	info, err := st.Add(obj, world.EditorInfoComponentID)
	logicCheck(t, err)
	info.(*world.EditorInfo).Locked = true
	click("apply", 0)
	if !strings.Contains(e.status, "unlock Lamp") {
		t.Fatal(e.status)
	}
	checkProposal(t, e, p, false)
	info.(*world.EditorInfo).Locked = false
	p[2].After[1] = "when flag then light 3 else light 7"
	stageReview(t, e, p...)
	click("apply", 0)
	if !strings.Contains(e.status, "proposal changed") {
		t.Fatal(e.status)
	}
	checkProposal(t, e, p, false)
	p[2].Before[0] = "toggle"
	stageReview(t, e, p...)
	click("try", 0)
	if e.play != nil || !strings.Contains(e.status, "rules changed") {
		t.Fatal(e.status)
	}
	if err := p.Preview(st); err == nil {
		t.Fatal("stale last target was accepted")
	}
	p[2].Before[0] = "when signal 1 then toggle"
	checkProposal(t, e, p, false)
}

func TestGameplayMapChannelAndPageNavigation(t *testing.T) {
	e := reviewExample(t)
	click := logicClick(t, e)
	click("open", 0)
	click("map", 0)
	e.paint(image.Pt(960, 600))
	if e.logic.route.channel != 1 {
		t.Fatal(e.logic.route)
	}
	click("close", 0)
	e.execute(platform.KeyN, true)
	click("open", 0)
	click("receiver", 0)
	click("map", 0)
	click("map-next", 0)
	if m := &e.logic.route; m.channel != 1 || m.page != 1 {
		t.Fatal("receiver page", m.channel, m.page)
	}
	click("map-prev", 0)
	click("map", 0)
	click("mode", 0)
	click("channel", 1)
	click("map", 0)
	e.paint(image.Pt(960, 600))
	m := &e.logic.route
	if m.channel != 2 || len(m.sides[0]) != 0 || len(m.sides[1]) != 1 {
		t.Fatal("wrong unmatched channel", m.channel)
	}
	click("map-prev", 0)
	e.paint(image.Pt(960, 600))
	if m.channel != 1 || len(m.sides[0]) != 1 || len(m.sides[1]) != 2 {
		t.Fatal("missing original channel", m.channel)
	}
	e.selectLogicStep(1)
	e.paint(image.Pt(960, 600))
	if m.channel != 2 {
		t.Fatal("keyboard navigation", m.channel)
	}
}
