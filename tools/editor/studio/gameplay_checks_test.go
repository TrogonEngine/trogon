package studio

import (
	"image"
	"os"
	"strings"
	"testing"

	"github.com/trogonengine/trogon/foundation/core/contracts/platform"
	"github.com/trogonengine/trogon/foundation/core/gameplay/scenario"
)

func finishChecks(t *testing.T, e *studio) *graphChecks {
	t.Helper()
	c := e.logic.checks
	if c == nil {
		t.Fatal(e.status)
	}
	for c.run != nil && e.logic.checks == c {
		e.pollGameplayChecks()
	}
	if e.logic.checks != c || c.st != nil || e.play != nil {
		t.Fatal("test failed to release copy", e.status)
	}
	return c
}

func TestGameplayChecksCompareAndNavigate(t *testing.T) {
	e := reviewExample(t)
	click := logicClick(t, e)
	click("open", 0)
	signalPanel(t, e, "check-launch")
	click("checks", 0)
	c := finishChecks(t, e)
	if c.report.Passed != 10 || c.report.Failed != 0 || c.report.Ticks != 128 || len(c.ticks) != 6 {
		t.Fatal(c.report)
	}
	click("tick/64", 0)
	if e.current().name != "Lift" || e.logic.selected != 3 {
		t.Fatal(e.status, e.logic.selected)
	}
	signalPanelSize(t, e, "passed", image.Pt(1280, 800))
	click("checks-back", 0)
	if e.current().name != "Switch" || e.logic.checks != nil {
		t.Fatal("did not restore author view")
	}
	p := signalProposal(t, e)
	p[1].After[0] = p[1].Before[0]
	stageReview(t, e, p[1])
	click("review", 0)
	review := e.logic.review
	click("checks", 0)
	c = finishChecks(t, e)
	r := c.report.Checks[c.at]
	if c.report.Failed != 3 || r.Tick != 2 || r.Field != "y" || r.Operation != 4 || r.Rule != 2 || r.Trace.Visited != 15 || e.logic.selected != 3 || e.logic.nodes[3].Value != 2.4 {
		t.Fatal(c.report, e.status)
	}
	signalPanelSize(t, e, "mismatch", image.Pt(1280, 800))
	signalPanel(t, e, "small")
	click("result/5", 0)
	if e.current().name != "Lamp" || c.report.Checks[c.at].Field != "intensity" {
		t.Fatal("missed same-tick result")
	}
	click("next-failure", 0)
	if c.report.Checks[c.at].Tick != 64 {
		t.Fatal("did not focus next mismatch")
	}
	click("tick/66", 0)
	click("check-next", 0)
	if c.report.Checks[c.at].Field != "flag" {
		t.Fatal("skipped same-tick assertion")
	}
	click("tick/128", 0)
	click("check-prev", 0)
	click("rerun", 0)
	c = finishChecks(t, e)
	if c.report.Failed != 3 || c.report.Checks[c.at].Tick != 2 {
		t.Fatal("rerun lost scenario")
	}
	click("case-next", 0)
	c = finishChecks(t, e)
	if c.report.Passed != 11 || c.report.Ticks != 160 || c.report.Failed != 0 {
		t.Fatal("wrong alternative test result", c.report)
	}
	click("tick/160", 0)
	signalPanelSize(t, e, "higher", image.Pt(1280, 800))
	click("case-prev", 0)
	finishChecks(t, e)
	e.execute(platform.KeyEscape, false)
	if e.logic.review != review || e.current().name != "Lift" || e.logic.selected != 3 {
		t.Fatal("did not return to changed step")
	}
	click("current", 0)
	click("checks", 0)
	c = finishChecks(t, e)
	if c.report.Passed != 10 || c.version() != "Current" {
		t.Fatal("tested wrong revision")
	}
	click("checks-back", 0)
	if !e.logic.review.current || e.scene.Document.Dirty() {
		t.Fatal("changed authoring or comparison")
	}
	checkProposal(t, e, p, false)
}

func TestGameplayChecksRejectStaleAndInvalid(t *testing.T) {
	e := reviewExample(t)
	click := logicClick(t, e)
	p := signalProposal(t, e)
	stageReview(t, e, p...)
	click("open", 0)
	click("review", 0)
	p[2].After[1] = "when flag then light 5 else light 7"
	stageReview(t, e, p...)
	click("checks", 0)
	if e.logic.checks != nil || !strings.Contains(e.status, "proposal changed") {
		t.Fatal(e.status)
	}
	click("cancel", 0)
	path := e.scene.Document.Source().Path + scenario.Suffix
	logicCheck(t, os.WriteFile(path, []byte(`{"name":"bad","checks":[{"entity":"Lift","tick":1,"unknown":5}]}`), 0600))
	click("checks", 0)
	if e.logic.checks != nil || !strings.Contains(e.status, "unknown") || e.scene.Document.Dirty() {
		t.Fatal(e.status)
	}
}

func TestGameplayChecksUseUnsavedRules(t *testing.T) {
	e, click, _ := logicStudio(t, false)
	click("open", 0)
	click("sender", 0)
	s := `{"name":"Initial signal","inputs":[{"tick":1,"entity":"ID","action":"interact"}],"checks":[{"tick":1,"entity":"ID","sent":[1]}]}`
	path := e.scene.Document.Source().Path + scenario.Suffix
	logicCheck(t, os.WriteFile(path, []byte(strings.ReplaceAll(s, "ID", e.current().id.String())), 0600))
	click("checks", 0)
	c := finishChecks(t, e)
	if c.report.Passed != 1 || !e.scene.Document.Dirty() {
		t.Fatal(c.report, e.status)
	}
	click("checks-back", 0)
	e.execute(platform.KeyZ, true)
	if _, ok := e.logicGraph(); ok {
		t.Fatal("check added an undo entry")
	}
}
