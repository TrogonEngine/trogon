package studio

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/trogonengine/trogon/core/contracts/agent"
	"github.com/trogonengine/trogon/editor/project"
)

func TestAgentRegression(t *testing.T) {
	root := filepath.Join(t.TempDir(), "game")
	logicCheck(t, project.CreateFrom(root, "Test", "lift"))
	script := filepath.Join(root, "scripts/lift.tmod")
	logicCheck(t, os.WriteFile(script, []byte("var n=0\nfunc update(){n+=1\nif n==15 {y=1/0}}"), 0600))
	e, app := openViews(t, root, project.FirstScene)
	defer func() { e.closeSheet(); logicCheck(t, e.tester.close()); logicCheck(t, e.scene.Document.Close()) }()
	m := &historyEntry{Number: 1, Method: agent.MethodPlayDo, Step: 1, Count: 1, Held: "idle", Requested: 20, To: 15, Event: "fault", EventTick: 15, Ended: agent.PlayEnded}
	h := &agentHistory{Scene: e.scene.Path, Mode: "3d", Steps: 1, Entries: []*historyEntry{m}}
	e.showAgentReplay(&historyArchive{}, h, m, e.openAgentPlaytest)
	clickField(t, e, "sheet/foot/Save test")
	wait := func(passed bool) {
		until(t, e, app, "regression results", func() bool {
			if s := e.sheet; s != nil && s.name == "agent-regressions" && s.animate != nil {
				s.animate(time.Now())
			}
			return e.sheet != nil && e.sheet.name == "agent-regressions" && strings.Contains(e.sheet.note, "Watching") && strings.Contains(sheetText(e), "Passed") == passed
		})
		rows, err := RunRegressions(t.Context(), root, h.Scene)
		logicCheck(t, err)
		if len(rows) != 1 || rows[0].Passed != passed || rows[0].Tick != 15 {
			t.Fatalf("results %+v", rows)
		}
		if !passed && (rows[0].Source == nil || rows[0].Source.Line != 3 || rows[0].Reason != "fault") {
			t.Fatal(rows[0])
		}
	}
	wait(false)
	e.paint(testSize)
	saveLayer(t, e, "mcp-regressions.png")
	logicCheck(t, os.WriteFile(script, []byte("func update(){y=1}"), 0600))
	wait(true)
	e.paint(testSize)
	saveLayer(t, e, "mcp-regressions-fixed.png")
	if e.scene.Document.Dirty() {
		t.Fatal("modified authored scene")
	}
	r := newAgentReplay(e, h)
	if _, err := r.saveTest(root, h.Scene); err == nil {
		t.Fatal("duplicated test")
	}
	r.liveEdit = true
	if _, err := r.saveTest(root, h.Scene); err == nil {
		t.Fatal("saved edited run")
	}
	r.liveEdit = false
	r.entries[0].From = 1
	if _, err := r.saveTest(root, h.Scene); err == nil {
		t.Fatal("saved incomplete run")
	}
}
