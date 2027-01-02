package studio

import (
	"bytes"
	"math"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/trogonengine/trogon/foundation/core/contracts/platform"
)

func TestEntityScriptInspector(t *testing.T) {
	e, _, reopen := logicStudio(t, false)
	before := docBytes(t, e)
	id := e.current().id
	pressPart(t, e, "part/add")
	typeText(e, "tmod")
	e.paint(testSize)
	e.execute(platform.KeyEnter, false)
	e.runRow(toolRow(t, e, "Create and attach"))
	logicCheck(t, e.sheet.enter("lift"))
	const file = "scripts/lift.tmod"
	if e.sheet != nil || e.linkedScript(id) != file {
		t.Fatal("missing script", e.status)
	}
	e.execute(platform.KeyZ, true)
	if !bytes.Equal(before, docBytes(t, e)) {
		t.Fatal("undo did not detach")
	}
	if _, err := os.Stat(filepath.Join(e.root, file)); err != nil {
		t.Fatal("undo lost project file", err)
	}
	e.execute(platform.KeyY, true)
	reopen()
	if e.linkedScript(id) != file {
		t.Fatal("lost script on disk")
	}
	e.paint(testSize)
	found := false
	for _, b := range e.buttons {
		if b.field == "part/gameplay.script/open" {
			e.hit(center(b.bounds), testSize, false)
			found = true
			break
		}
	}
	if !found || e.sheet == nil || e.sheet.name != "entity-script" {
		t.Fatal("inspector cannot manage the attached script")
	}
	e.runRow(toolRow(t, e, "Detach script"))
	if e.linkedScript(id) != "" {
		t.Fatal("still attached")
	}
	e.openCommands()
	for _, r := range e.sheet.rows("Entity script") {
		if r.id == "script.entity" {
			e.runRow(r)
			break
		}
	}
	e.runRow(toolRow(t, e, file))
	reopen()
	e.execute(keyPlay, false)
	if e.play == nil || e.play.Scripts == nil || e.whyStill() != "" {
		t.Fatal(e.status)
	}
	e.advance(30)
	if math.Abs(float64(e.current().local[1])-.5) > 1e-6 {
		t.Fatal("preview did not move", e.current().local)
	}
	e.execute(keyPlay, false)
	if e.current().local[1] != 0 || e.scene.Document.Dirty() {
		t.Fatal("Play changed authoring state")
	}
}

func TestEntityScriptReload(t *testing.T) {
	e, _, _ := logicStudio(t, false)
	id := e.current().id
	logicCheck(t, os.Mkdir(filepath.Join(e.root, "scripts"), 0755))
	const file = "scripts/move.tmod"
	write := func(source string) {
		t.Helper()
		logicCheck(t, os.WriteFile(filepath.Join(e.root, file), []byte(source), 0600))
	}
	write("func update(){ dt = 0 }")
	e.entityScripts()
	e.runRow(toolRow(t, e, file))
	if e.sheet == nil || e.sheet.problem == "" || e.linkedScript(id) != "" {
		t.Fatal("accepted an invalid script")
	}
	write("var speed=1;func update(){x+=speed;speed+=1}")
	e.runRow(toolRow(t, e, file))
	attached := docBytes(t, e)
	e.execute(keyPlay, false)
	if e.play == nil {
		t.Fatal(e.status)
	}
	e.advance(1)
	write("func reload(){x=9;y=1/0};func update(){}")
	e.entityScripts()
	e.runRow(toolRow(t, e, "Reload this instance"))
	if e.sheet == nil || e.sheet.problem == "" {
		t.Fatal("failed reload accepted")
	}
	e.closeSheet()
	e.advance(1)
	if e.current().local[0] != 4 {
		t.Fatal("failed reload lost state", e.current().local)
	}
	write("var speed=100;func update(){x=42;y=1/0}")
	e.entityScripts()
	e.runRow(toolRow(t, e, "Reload this instance"))
	e.advance(1)
	if e.play == nil || e.play.Scripts.Fault(id) == nil || e.current().local[0] != 4 || !strings.Contains(e.status, "Script paused") {
		t.Fatal("script fault", e.status)
	}
	faultKey := "script/" + id.String()
	p := findScriptProblem(e, faultKey)
	if p == nil || p.where != "Marker" || p.source == nil || !strings.Contains(p.text, file) || !strings.Contains(p.text, "line 1, column") {
		t.Fatalf("missing fault details: %+v", p)
	}
	write("var speed=100;func update(){x+=speed}")
	e.entityScripts()
	e.runRow(toolRow(t, e, "Reload this instance"))
	e.advance(1)
	if e.current().local[0] != 7 || e.play.Scripts.Fault(id) != nil {
		t.Fatal("failed to resume", e.current().local, e.status)
	}
	e.pollProblems(time.Now())
	if findScriptProblem(e, faultKey) != nil {
		t.Fatal("repaired instance still shows a fault")
	}
	e.execute(keyPlay, false)
	if !bytes.Equal(attached, docBytes(t, e)) {
		t.Fatal("live editing changed the scene")
	}
	write("func init(){x=2/0};func update(){}")
	e.execute(keyPlay, false)
	if e.play != nil || !bytes.Equal(attached, docBytes(t, e)) {
		t.Fatal("failed initialization leaked")
	}
	if p := findScriptProblem(e, "play"); p == nil || p.source == nil || p.where != "Marker" || !strings.Contains(p.text, "init: line 1") {
		t.Fatalf("missing initialization problem: %+v", p)
	}
	write("func update(){}")
	e.execute(keyPlay, false)
	if e.play == nil || findScriptProblem(e, "play") != nil {
		t.Fatal("could not restart after repairing file", e.status)
	}
}

func findScriptProblem(e *studio, key string) *problem {
	for _, p := range e.problems() {
		if p.key == key {
			return &p
		}
	}
	return nil
}

func TestEntityScriptProblemsFollowExternalEdits(t *testing.T) {
	e, _, _ := logicStudio(t, false)
	id := e.current().id
	e.entityScripts()
	e.runRow(toolRow(t, e, "Create and attach"))
	logicCheck(t, e.sheet.enter("lift"))
	before, rev := docBytes(t, e), e.scene.Document.Revision()
	file := filepath.Join(e.root, "scripts", "lift.tmod")
	stamp := time.Unix(1000000000, 0)
	write := func(src string) {
		t.Helper()
		logicCheck(t, os.WriteFile(file, []byte(src), 0600))
		logicCheck(t, os.Chtimes(file, stamp, stamp))
	}
	now := time.Now()
	key := id.String() + "/script"
	poll := func() *problem {
		now = now.Add(2 * time.Second)
		e.pollProblems(now)
		return findScriptProblem(e, key)
	}
	const valid = "func update(){\n x = 1\n}"
	write(valid)
	if p := poll(); p != nil {
		t.Fatal(p.text)
	}
	// Same length, same modification time. Only the bytes changed.
	write("func update(){\n x = q\n}")
	p := poll()
	if p == nil || p.where != "Marker" || p.source == nil || p.open == nil || !strings.Contains(p.text, "scripts/lift.tmod: update: line 2, column 6") {
		t.Fatalf("broken script: %+v", p)
	}
	e.openOutput(problemsTab)
	e.paint(testSize)
	saveLayer(t, e, "tmod-problems.png")
	var opened string
	var line int
	e.out.openFile = func(path string, n int) error { opened, line = path, n; return nil }
	clickField(t, e, "output/problem/"+key+"/source")
	if opened != file || line != 2 {
		t.Fatalf("opened %s line %d", opened, line)
	}
	e.selectNone()
	p.open()
	if e.current().id != id {
		t.Fatal("did not find the object")
	}
	e.entityScripts()
	if !strings.Contains(e.sheet.problem, "line 2") {
		t.Fatal("missing inspector diagnostic", e.sheet.problem)
	}
	e.closeSheet()
	e.execute(keyPlay, false)
	if e.play != nil || len(e.out.events) > 0 || findScriptProblem(e, key) == nil {
		t.Fatal("failed Play should leave a single live diagnostic", e.status, e.problems())
	}
	write(valid)
	e.execute(keyPlay, false)
	if e.play == nil || findScriptProblem(e, key) != nil {
		t.Fatal("successful Play kept an obsolete error", e.status)
	}
	e.execute(keyPlay, false)
	logicCheck(t, os.Rename(file, file+".old"))
	opened = ""
	p.source()
	if opened != "" {
		t.Fatal("stale action opened a missing file")
	}
	p = poll()
	if p == nil || p.source != nil || !strings.Contains(p.text, "lift.tmod") {
		t.Fatalf("missing file: %+v", p)
	}
	write(valid)
	if p := poll(); p != nil || len(e.out.events) > 0 {
		t.Fatal("stale problem", e.problems())
	}
	if rev != e.scene.Document.Revision() || !bytes.Equal(before, docBytes(t, e)) {
		t.Fatal("diagnostics edited the scene")
	}
	e.entityScripts()
	e.runRow(toolRow(t, e, "Detach script"))
	write("broken")
	if poll() != nil || len(e.out.controllers) != 0 {
		t.Fatal("detached file still watched")
	}
}
