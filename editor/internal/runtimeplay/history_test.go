package runtimeplay

import (
	"github.com/trogonengine/trogon/core/contracts/agent"
	"testing"
	"time"
)

func TestRuntimeActivity(t *testing.T) {
	root := t.TempDir()
	t.Setenv("XDG_CACHE_HOME", root)
	t.Setenv("LOCALAPPDATA", root)
	t.Setenv("HOME", root)
	m := NewMonitor(root)
	start := time.Now()
	for _, delta := range []time.Duration{0, 10 * time.Millisecond, 60 * time.Millisecond, 360 * time.Millisecond, time.Second} {
		m.Frame(start.Add(delta))
	}
	entry := agent.PlayActivity{Agent: "claude", Session: 3, Method: agent.MethodPlayDo, Step: &agent.PlayStep{Hold: []string{"forward"}}}
	m.Observe(entry, State{Scene: "level", Tick: 10})
	m.Observe(agent.PlayActivity{Agent: "codex", Method: agent.MethodPlayLook}, State{Scene: "level", Tick: 55})
	entry.Ended = agent.PlayDone
	m.Observe(entry, State{Scene: "level", Tick: 100, Objects: []Object{{Fault: "line 7"}}})
	clients := make([]agent.SessionInfo, 2)
	clients[0].AgentID.Text = "claude"
	clients[1].AgentID.Text = "codex"
	clients[1].Detached = true
	m.Publish(clients)
	l, err := ReadLog(root)
	if err != nil || len(l.Clients) != 1 || l.Clients[0] != "claude" || len(l.Entries) != 2 || !l.Entries[0].Stuck || l.Entries[0].Fault != "line 7" || l.Entries[0].To != 100 {
		t.Fatal(l, err)
	}
	if p := l.Performance; p.FPS != 4 || p.Longest != 640 || p.Stalls != 2 || p.SlowFrames != 3 || p.Peak == 0 {
		t.Fatal(p)
	}
	m.Publish(nil)
	if l, err := ReadLog(root); err != nil || len(l.Clients) != 0 {
		t.Fatal("stale clients", l.Clients, err)
	}
	m = NewMonitor("")
	for i := range 270 {
		m.Observe(agent.PlayActivity{Method: agent.MethodPlayLook}, State{Tick: uint64(i)})
	}
	if len(m.Entries) != 256 || m.Omitted != 14 || m.Entries[0].To != 14 {
		t.Fatal("history retention")
	}
}
