//go:build agentapi

package agentapi

import (
	"errors"
	"testing"
	"time"

	"github.com/trogonengine/trogon/foundation/core"
)

// TestForkQuotaBeforeAllocating: a fork whose copy would pass the 512 MiB
// workspace quota is refused from its size estimate alone, before any
// world is created or copied.
func TestForkQuotaBeforeAllocating(t *testing.T) {
	if err := (&Plugin{}).forkQuota(100<<20, 400<<20); err != nil {
		t.Errorf("a 500 MiB total was refused: %v", err)
	}
	err := (&Plugin{}).forkQuota(200<<20, 400<<20)
	if core.CodeOf(err) != core.CodeQuota {
		t.Fatalf("a 600 MiB total: %v", err)
	}
}

// TestDeficitRoundRobin drives the scheduler directly: a session whose
// calls cost 3 ms and one whose calls cost 0.5 ms, both always waiting.
// No frame admits more than 4 ms unless it ran a single call, and each
// session gets about half of the agent time.
func TestDeficitRoundRobin(t *testing.T) {
	p := &Plugin{}
	cost := map[uint32]time.Duration{1: 3 * time.Millisecond, 2: 500 * time.Microsecond}
	used := map[uint32]time.Duration{}
	queue := []uint32{1, 2}
	for range 1000 {
		p.newFrame()
		var spent time.Duration
		calls := 0
		var next []uint32
		// Each session keeps one call queued, FIFO, as connections do; a
		// call that ran queues the session's next one behind the others.
		for len(queue) > 0 {
			sid := queue[0]
			queue = queue[1:]
			if !p.admit(sid) {
				next = append(next, sid)
				continue
			}
			p.charge(sid, cost[sid])
			used[sid] += cost[sid]
			spent += cost[sid]
			calls++
			if spent < 8*time.Millisecond { // one more call of this session this frame at most
				queue = append(queue, sid)
			} else {
				next = append(next, sid)
			}
		}
		if calls > 1 && spent > agentBudget {
			t.Fatalf("a frame admitted %v in %d calls", spent, calls)
		}
		queue = next
	}
	ratio := float64(used[1]) / float64(used[2])
	if ratio < 0.6 || ratio > 1.7 {
		t.Errorf("agent time %v vs %v: unfair", used[1], used[2])
	}
}

// A sweep can retire adjacent entries in the same tick. A newly created
// workspace must keep its own idle clock even if other entries were removed.
func TestExpireAdjacentWorkspaces(t *testing.T) {
	now := time.Now()
	s := &session{id: 1}
	p := &Plugin{sessions: map[uint32]*session{1: s}, now: func() time.Time { return now }}
	p.limits.MaxWorkspaces = 3
	for _, name := range []string{"ws:a", "ws:b", "ws:c"} {
		if err := p.trackWorkspace(s, name); err != nil {
			t.Fatal(err)
		}
	}
	p.expireWorkspaces()
	now = now.Add(workspaceTTL)
	if err := p.touchWorld(s, "ws:c"); err != nil {
		t.Fatal(err)
	}
	p.expireWorkspaces()
	if len(s.workspaces) != 1 || s.workspaces[0] != "ws:c" {
		t.Fatalf("expected only the active workspace, got %v", s.workspaces)
	}
	for _, name := range []string{"ws:a", "ws:b"} {
		if err := p.touchWorld(s, name); core.CodeOf(err) != core.CodeNotFound {
			t.Fatalf("missing expiry notice for %s: %v", name, err)
		}
	}
}

func TestSchedulerForgetsClosedSessions(t *testing.T) {
	live := &session{id: 1}
	p := &Plugin{sessions: map[uint32]*session{1: live}}
	p.newFrame()
	p.charge(1, time.Millisecond)
	for id := uint32(2); id < 1002; id++ {
		s := &session{id: id}
		p.sessions[id] = s
		p.charge(id, time.Millisecond)
		p.sched.waiting[id] = true
		p.close(s)
	}
	p.newFrame()
	sc := &p.sched
	if len(sc.est) != 1 || len(sc.deficit) != 1 || len(sc.last) != 0 || sc.est[1] != time.Millisecond {
		t.Fatalf("estimates %d, deficits %d, previous waiters %d, live cost %v", len(sc.est), len(sc.deficit), len(sc.last), sc.est[1])
	}
}

func TestRetireUnderQueuePressure(t *testing.T) {
	p := NewPlugin(Config{StepOnly: true})
	app := core.NewApp(p)
	if err := app.Start(); err != nil {
		t.Fatal(err)
	}
	defer app.Shutdown()
	for _, name := range []string{"ws:gone", "ws:reused"} {
		w, err := app.CreateWorld(core.WorldConfig{Name: name, Mode: core.WorldPlay, StepOnly: true})
		if err != nil {
			t.Fatal(err)
		}
		w.MustResource[*worldState]().owner = 1
	}
	for {
		err := app.Post(func() {})
		if errors.Is(err, core.ErrDoQueueFull) {
			break
		}
		if err != nil {
			t.Fatal(err)
		}
	}
	p.retireWorkspaces([]retiredWorkspace{{"ws:gone", 1}, {"ws:reused", 1}})
	w, _ := app.World("ws:reused")
	w.MustResource[*worldState]().owner = 2
	for deadline := time.Now().Add(time.Second); time.Now().Before(deadline); {
		if err := app.Frame(0); err != nil {
			t.Fatal(err)
		}
		if _, ok := app.World("ws:gone"); !ok {
			if _, ok := app.World("ws:reused"); !ok {
				t.Fatal("destroyed another session's world")
			}
			return
		}
		time.Sleep(time.Millisecond)
	}
	t.Fatal("cleanup lost when the safe point queue was full")
}

func TestIdleNoticesBoundedAndReleased(t *testing.T) {
	now := time.Now()
	s := &session{id: 1}
	p := NewPlugin(Config{Now: func() time.Time { return now }})
	p.sessions[s.id] = s
	for _, name := range []string{"ws:first", "ws:next", "ws:last"} {
		if err := p.trackWorkspace(s, name); err != nil {
			t.Fatal(err)
		}
		now = now.Add(workspaceTTL)
		p.expireWorkspaces()
	}
	if len(s.used) != 0 || len(s.expired) != 1 || s.expired[0] != "ws:last" {
		t.Fatalf("unexpected tracking: %v, %v", s.used, s.expired)
	}
	p.close(s)
	if err := p.trackWorkspace(s, "ws:late"); core.CodeOf(err) != core.CodeDenied || s.used != nil || s.expired != nil {
		t.Fatalf("closed session acquired workspace or retained tracking: %v", err)
	}
}
