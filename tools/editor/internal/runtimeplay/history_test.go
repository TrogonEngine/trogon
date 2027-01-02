package runtimeplay

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/trogonengine/trogon/foundation/core"
	"github.com/trogonengine/trogon/foundation/core/contracts/agent"
	"github.com/trogonengine/trogon/foundation/core/contracts/perf"
)

func TestStepCostsExcludeStartupAndOtherActions(t *testing.T) {
	m := NewMonitor("")
	start := time.Unix(1000, 0)
	m.Frame(start)
	m.Frame(start.Add(2 * time.Second))
	m.Performance.Peak = 1 << 60
	move := agent.PlayActivity{Method: agent.MethodPlayDo, Step: &agent.PlayStep{Ticks: 2}}
	done := move
	done.Ended, done.Cost = agent.PlayDone, new(agent.PlayCost)
	begin := start.Add(10 * time.Second)
	m.observe(move, State{}, begin)
	m.Frame(begin.Add(6 * time.Millisecond))
	m.observe(agent.PlayActivity{Method: agent.MethodPlayLook}, State{}, begin.Add(8*time.Millisecond))
	m.Frame(begin.Add(18500 * time.Microsecond))
	m.observe(done, State{Tick: 2}, begin.Add(20*time.Millisecond))
	if c := *done.Cost; c.FrameMS != 12.5 || c.HeapBytes == 0 || c.HeapBytes >= m.Performance.Peak ||
		m.Entries[0].Cost != c || m.Entries[1].Cost != (agent.PlayCost{}) {
		t.Fatal(c, m.Entries)
	}
	// Even if a second agent fills the history while a move is in flight,
	// the response must contain this move's own measurements.
	begin = begin.Add(time.Minute)
	m.observe(move, State{}, begin)
	for range 256 {
		m.observe(agent.PlayActivity{Method: agent.MethodPlayLook}, State{}, begin)
	}
	m.observe(done, State{Tick: 4}, begin.Add(time.Millisecond))
	if done.Cost.FrameMS != 1 || done.Cost.HeapBytes == 0 || m.Entries[0].Cost != (agent.PlayCost{}) {
		t.Fatal(*done.Cost, m.Entries[0])
	}
}

func TestHistoryWriterKeepsLatestWhileDiskIsBusy(t *testing.T) {
	w := &historyWriter{pending: make(chan Log, 1), failure: make(chan error, 1)}
	m := &Monitor{writer: w, path: "test"}
	m.Clients = []string{"player"}
	m.Entries = []Entry{{To: 1}}
	m.Diagnosis = &perf.Diagnosis{Last: 1}
	if err := m.Save(); err != nil {
		t.Fatal(err)
	}
	started, release := make(chan struct{}), make(chan struct{})
	group := core.NewTaskGroup(t.Context(), "test", nil)
	var writes []Log
	if err := group.Go("blocked disk", func(ctx context.Context) error {
		return w.run(ctx, func(log Log) error {
			if len(writes) == 0 {
				close(started)
				<-release
			}
			writes = append(writes, log)
			return nil
		})
	}); err != nil {
		t.Fatal(err)
	}
	<-started
	for i := uint64(2); i <= 300; i++ {
		m.Entries[0].To, m.Diagnosis.Last = i, i
		m.Clients[0] = "codex"
		if err := m.Save(); err != nil {
			t.Error(err)
		}
	}
	close(release)
	if err := group.Shutdown(5 * time.Second); err != nil {
		t.Fatal(err)
	}
	first, last := writes[0], writes[len(writes)-1]
	if len(writes) > 3 || first.Entries[0].To != 1 || first.Diagnosis.Last != 1 || first.Clients[0] != "player" {
		t.Fatal("a pending write was mutated or the queue grew", len(writes), first)
	}
	if last.Entries[0].To != 300 || last.Diagnosis.Last != 300 || len(last.Clients) != 0 {
		t.Fatal("stale history on shutdown", last)
	}
}

func TestHistoryWriterPersistsFinalActivity(t *testing.T) {
	root := t.TempDir()
	for _, env := range []string{"XDG_CACHE_HOME", "HOME", "LOCALAPPDATA"} {
		t.Setenv(env, root)
	}
	m := NewMonitor(root)
	g := core.NewTaskGroup(t.Context(), "test", nil)
	if err := m.StartWriter(g); err != nil {
		t.Fatal(err)
	}
	if err := m.StartWriter(g); err == nil {
		t.Fatal("started a second writer")
	}
	m.Clients = []string{"codex"}
	action := agent.PlayActivity{Method: agent.MethodPlayDo, Step: &agent.PlayStep{Hold: []string{"forward"}}}
	m.Observe(action, State{Tick: 2})
	action.Ended = agent.PlayDone
	m.Observe(action, State{Tick: 5})
	if err := g.Shutdown(5 * time.Second); err != nil {
		t.Fatal(err)
	}
	l, err := ReadLog(root)
	if err != nil || len(l.Clients) != 0 || len(l.Entries) != 1 || l.Entries[0].To != 5 || l.Entries[0].Ended != agent.PlayDone {
		t.Fatal("lost the last action", l, err)
	}
	if err := NewMonitor(root).StartWriter(g); !errors.Is(err, core.ErrTaskGroupClosed) {
		t.Fatal("expected a closed task group", err)
	}
}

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
