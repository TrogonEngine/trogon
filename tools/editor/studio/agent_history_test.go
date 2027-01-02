package studio

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/trogonengine/trogon/foundation/core/contracts/agent"
)

func TestAgentHistoryArchive(t *testing.T) {
	a := &historyArchive{path: filepath.Join(t.TempDir(), "history.json")}
	const scene = "scenes/main.scene"
	for i := range historySessions + 2 {
		h := &agentHistory{Scene: scene, Mode: "2d"}
		for j := range historyEntries + 4 {
			h.append(&historyEntry{Method: agent.MethodPlayLook, Client: uint32(i + 1), From: uint64(j), To: uint64(j)})
		}
		l := runtimeLink{archive: a, history: h}
		l.finishHistory()
		logicCheck(t, a.problem)
	}
	var restored = historyArchive{path: a.path}
	logicCheck(t, restored.load(scene))
	if len(restored.sessions) != historySessions || restored.sessions[historySessions-1].Entries[0].Client != 3 {
		t.Fatal("wrong session eviction")
	}
	h := restored.sessions[0]
	if len(h.Entries) != historyEntries || h.Dropped != 4 || h.Entries[0].Number != 5 || h.Entries[0].Client != historySessions+2 {
		t.Fatal("wrong entry eviction")
	}
	if err := restored.load("different.scene"); err == nil {
		t.Fatal("accepted the wrong scene")
	}
	for _, bad := range []string{"[null]", `[{"scene":"scenes/main.scene","entries":[null]}]`, `[{"scene":"scenes/main.scene","entries":[{"number":1,"from":10,"to":1}]}]`} {
		logicCheck(t, os.WriteFile(a.path, []byte(bad), 0600))
		if err := restored.load(scene); err == nil {
			t.Fatal("invalid history accepted", bad)
		}
	}
}

func TestAgentHistoryInterruptedStep(t *testing.T) {
	cur := &historyEntry{Method: agent.MethodPlayDo, From: 30, To: 33, Requested: 15}
	h := &agentHistory{Scene: "main.scene", Steps: 1}
	h.append(cur)
	a := &historyArchive{path: filepath.Join(t.TempDir(), "history.json")}
	l := runtimeLink{archive: a, current: cur, history: h, report: &AgentReport{Live: &LiveTrace{FailedTick: 34}}}
	l.finishHistory()
	logicCheck(t, a.problem)
	if cur.Ended != "interrupted" || cur.Event != "failure" || cur.EventTick != 34 || cur.To != 33 {
		t.Fatal("failed tick counted as played", cur)
	}
}
