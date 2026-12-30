package studio

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestAgentPlaytestPanel(t *testing.T) {
	e, _, reopen := logicStudio(t, false)
	defer func() { logicCheck(t, e.tester.close()) }()
	e.entityScripts()
	e.runRow(toolRow(t, e, "Create and attach"))
	logicCheck(t, e.sheet.enter("lift"))
	open := func() { e.runCommand(findCommand(e.commandList(), "play.agent")) }
	open()
	if toolRow(t, e, "Run 3D playtest").off == "" {
		t.Fatal("must explain how to test unsaved changes")
	}
	e.closeSheet()
	reopen()
	file := filepath.Join(e.root, "scripts/lift.tmod")
	logicCheck(t, os.WriteFile(file, []byte("var count=0\nfunc update(){count+=1\nif count==73 { y=1/0 }}"), 0600))
	open()
	e.runRow(toolRow(t, e, "Run 3D playtest"))
	wait := func() {
		until(t, e, e.view.w.App(), "agent result", func() bool { return e.sheet != nil && e.sheet.name == "agent-report" })
	}
	wait()
	key := "playtest/" + e.scene.Path
	prob := findScriptProblem(e, key)
	got := e.tester.last
	if got == nil || got.Failures != 1 || got.Findings[0].Tick != 73 || prob == nil || prob.open == nil || !strings.Contains(prob.text, "scripts/lift.tmod") {
		t.Fatal(got, prob)
	}
	e.closeSheet()
	prob.open()
	e.paint(testSize)
	saveLayer(t, e, "agent-report.png")
	clickField(t, e, "sheet/agent-report/finding-0")
	if e.sheet.name != "agent-finding" || toolRow(t, e, "idle").note != "73 ticks" {
		t.Fatal(e.sheet)
	}
	e.paint(testSize)
	saveLayer(t, e, "agent-finding.png")
	opened := false
	e.out.openFile = func(path string, line int) error {
		opened = path == file && line == 3
		return nil
	}
	clickField(t, e, "sheet/foot/Open script")
	if !opened {
		t.Fatal("could not open the faulty controller at its source line")
	}
	e.sheet.back()
	logicCheck(t, os.WriteFile(file, []byte("func update(){x+=1}"), 0600))
	clickField(t, e, "sheet/foot/Run again")
	wait()
	last := e.tester.last
	if last == got || last.Error != "" || last.Failures != 0 || findScriptProblem(e, key) != nil || e.scene.Document.Dirty() || e.running() {
		t.Fatal(last, e.status)
	}
	clickField(t, e, "sheet/foot/Run again")
	e.sheet.back()
	until(t, e, e.view.w.App(), "playtest cancellation", func() bool { return e.tester.cancel == nil })
	if e.tester.last != last || e.sheet != nil {
		t.Fatal("cancel discarded the report or reopened the sheet")
	}
	open()
	e.runRow(toolRow(t, e, "Last report"))
	if e.sheet.name != "agent-report" {
		t.Fatal(e.sheet.name)
	}
}
