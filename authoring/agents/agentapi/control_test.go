//go:build agentapi

package agentapi_test

// Agent controls and reconnect (blueprint §10; M5.8), under
// testing/synctest so the 60 s grace period and the 10 min lease expiry
// cost nothing.

import (
	"encoding/json"
	"slices"
	"testing"
	"testing/synctest"
	"time"

	"github.com/trogonengine/trogon/authoring/agents/agentapi"
	"github.com/trogonengine/trogon/foundation/core"
	"github.com/trogonengine/trogon/foundation/core/contracts/agent"
	"github.com/trogonengine/trogon/foundation/core/store"
)

// openFull opens a session and returns its result, with the resume token.
func openFull(h *harness, agentID, token string) (*client, agent.OpenResult) {
	c := h.connect()
	var res agent.OpenResult
	c.ok(agent.MethodSessionOpen, agent.OpenParams{AgentID: agentID, Token: token, APIVersion: agent.APIVersion}, &res)
	return c, res
}

func sessionOf(h *harness, id uint32) (agent.SessionInfo, bool) {
	for _, s := range h.p.Sessions() {
		if s.Session == id {
			return s, true
		}
	}
	return agent.SessionInfo{}, false
}

// TestResumeOnceWithinGrace: a lost connection keeps the session, its
// lease and its workspace for 60 s; session.resume reattaches it once per
// token; after the grace period a resume gets restarting with what was
// lost.
func TestResumeOnceWithinGrace(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		h := newHarness(t, agentapi.Config{})
		a, open := openFull(h, "a", tokenA)
		if open.Resume == "" {
			t.Fatal("session.open returned no resume token")
		}
		a.ok(agent.MethodWorldCreate, agent.CreateWorldParams{World: "edit:room7"}, nil)
		a.ok(agent.MethodCmdBatch, agent.BatchParams{World: "edit:room7", Commands: room()[:1]}, nil)
		a.ok(agent.MethodWorldCreate, agent.CreateWorldParams{World: "ws:a"}, nil)
		a.close()
		time.Sleep(30 * time.Second)
		if s, ok := sessionOf(h, open.Session); !ok || !s.Detached || len(s.Leases) != 1 || len(s.Worlds) != 1 {
			t.Fatalf("a detached session in its grace period: %+v (%v)", s, ok)
		}
		b := h.session("b", tokenB)
		b.fail(agent.MethodCmdBatch, agent.BatchParams{World: "edit:room7", Commands: room()[1:2]}, core.CodeBusy)

		r := h.connect()
		r.fail(agent.MethodSessionResume, agent.ResumeParams{AgentID: "a", Token: tokenB, Resume: open.Resume}, core.CodeDenied)
		var back agent.OpenResult
		r.ok(agent.MethodSessionResume, agent.ResumeParams{AgentID: "a", Token: tokenA, Resume: open.Resume}, &back)
		if back.Session != open.Session || back.Resume == "" || back.Resume == open.Resume {
			t.Fatalf("resume: %+v", back)
		}
		r.ok(agent.MethodCmdBatch, agent.BatchParams{World: "edit:room7", Commands: room()[1:2]}, nil) // the lease came back
		r.ok(agent.MethodSimStep, agent.StepParams{World: "ws:a", Ticks: 1}, nil)                      // and the workspace
		// The first token resumes once.
		h.connect().fail(agent.MethodSessionResume, agent.ResumeParams{AgentID: "a", Token: tokenA, Resume: open.Resume}, core.CodeDenied)

		// Past the grace period the session is gone, with what it held.
		r.close()
		time.Sleep(agent.ResumeGraceSeconds*time.Second + time.Second)
		if _, ok := sessionOf(h, open.Session); ok {
			t.Fatal("the session outlived its grace period")
		}
		e := h.connect().fail(agent.MethodSessionResume, agent.ResumeParams{AgentID: "a", Token: tokenA, Resume: back.Resume}, core.CodeRestarting)
		if !slices.Contains(e.Data.Details, "lease edit:room7") || !slices.Contains(e.Data.Details, "workspace ws:a") {
			t.Errorf("lost: %v", e.Data.Details)
		}
		b.ok(agent.MethodCmdBatch, agent.BatchParams{World: "edit:room7", Commands: room()[2:3]}, nil)
	})
}

// TestLeaseIdleExpiry: a lease with no call from its session for 10 min
// passes to the next writer.
func TestLeaseIdleExpiry(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		h := newHarness(t, agentapi.Config{Limits: agent.Limits{RequestTimeoutMS: 3600_000}})
		a, b := h.session("a", tokenA), h.session("b", tokenB)
		a.ok(agent.MethodWorldCreate, agent.CreateWorldParams{World: "edit:room7"}, nil)
		time.Sleep(agent.LeaseIdleSeconds*time.Second - time.Second)
		b.fail(agent.MethodCmdBatch, agent.BatchParams{World: "edit:room7", Commands: room()[:1]}, core.CodeBusy)
		time.Sleep(time.Second)
		b.ok(agent.MethodCmdBatch, agent.BatchParams{World: "edit:room7", Commands: room()[:1]}, nil)
		a.fail(agent.MethodCmdBatch, agent.BatchParams{World: "edit:room7", Commands: room()[1:2]}, core.CodeBusy)
	})
}

// TestHumanControls: take over, break a lease, pause, kick and revoke.
func TestHumanControls(t *testing.T) {
	h := newHarness(t, agentapi.Config{})
	a, open := openFull(h, "a", tokenA)
	b := h.session("b", tokenB)
	a.ok(agent.MethodWorldCreate, agent.CreateWorldParams{World: "edit:room7"}, nil)

	// The human takes room 7 over: no agent writes it until handed back.
	h.p.TakeOver("edit:room7")
	a.fail(agent.MethodCmdBatch, agent.BatchParams{World: "edit:room7", Commands: room()[:1]}, core.CodeBusy)
	b.fail(agent.MethodCmdBatch, agent.BatchParams{World: "edit:room7", Commands: room()[:1]}, core.CodeBusy)
	h.p.HandBack("edit:room7")
	a.ok(agent.MethodCmdBatch, agent.BatchParams{World: "edit:room7", Commands: room()[:1]}, nil)
	h.p.BreakLease("edit:room7")
	b.ok(agent.MethodCmdBatch, agent.BatchParams{World: "edit:room7", Commands: room()[1:2]}, nil)
	a.fail(agent.MethodCmdBatch, agent.BatchParams{World: "edit:room7", Commands: room()[2:3]}, core.CodeBusy)

	// Pause: every call is busy, reads too, until resumed.
	if err := h.p.Pause(open.Session, true); err != nil {
		t.Fatal(err)
	}
	if e := a.fail(agent.MethodWorldList, struct{}{}, core.CodeBusy); e.Data.RetryAfterMS <= 0 {
		t.Errorf("pause without retry_after_ms: %+v", e.Data)
	}
	if s, _ := sessionOf(h, open.Session); !s.Paused {
		t.Errorf("session.list does not show the pause: %+v", s)
	}
	_ = h.p.Pause(open.Session, false)
	a.ok(agent.MethodWorldList, struct{}{}, nil)

	// Kick: the session closes, its workspace goes, its next call is
	// denied and it cannot resume.
	a.ok(agent.MethodWorldCreate, agent.CreateWorldParams{World: "ws:a"}, nil)
	if err := h.p.Kick(open.Session); err != nil {
		t.Fatal(err)
	}
	a.fail(agent.MethodWorldList, struct{}{}, core.CodeDenied)
	h.connect().fail(agent.MethodSessionResume, agent.ResumeParams{AgentID: "a", Token: tokenA, Resume: open.Resume}, core.CodeDenied)
	waitGone(t, b, "ws:a")

	// Revoke: b's sessions end at their next call and its token no
	// longer opens one; a can still.
	b2 := h.session("b", tokenB)
	h.p.Revoke("b")
	b.fail(agent.MethodWorldList, struct{}{}, core.CodeDenied)
	b2.fail(agent.MethodWorldList, struct{}{}, core.CodeDenied)
	h.connect().fail(agent.MethodSessionOpen, agent.OpenParams{AgentID: "b", Token: tokenB}, core.CodeDenied)
	h.session("a", tokenA).ok(agent.MethodCmdBatch, agent.BatchParams{World: "edit:room7", Commands: room()[2:3]}, nil) // b's lease went too
}

// TestOpenAgainAfterAKick: a kicked session does as its denial says on the
// connection it has, which on stdio is the only one.
func TestOpenAgainAfterAKick(t *testing.T) {
	h := newHarness(t, agentapi.Config{})
	c, first := openFull(h, "a", tokenA)
	c.fail(agent.MethodSessionOpen, agent.OpenParams{AgentID: "a", Token: tokenA}, core.CodeInvalid)
	if err := h.p.Kick(first.Session); err != nil {
		t.Fatal(err)
	}
	c.fail(agent.MethodWorldList, struct{}{}, core.CodeDenied)
	var second agent.OpenResult
	c.ok(agent.MethodSessionOpen, agent.OpenParams{AgentID: "a", Token: tokenA}, &second)
	if second.Session == first.Session {
		t.Errorf("session %d again", second.Session)
	}
	c.ok(agent.MethodWorldList, struct{}{}, nil)

	// It can take up a session that lost its connection as well.
	lost, open := openFull(h, "a", tokenA)
	lost.close()
	for s, _ := sessionOf(h, open.Session); !s.Detached; s, _ = sessionOf(h, open.Session) {
		time.Sleep(time.Millisecond)
	}
	resume := agent.ResumeParams{AgentID: "a", Token: tokenA, Resume: open.Resume}
	c.fail(agent.MethodSessionResume, resume, core.CodeInvalid)
	if err := h.p.Kick(second.Session); err != nil {
		t.Fatal(err)
	}
	c.ok(agent.MethodSessionResume, resume, nil)
	c.ok(agent.MethodWorldList, struct{}{}, nil)

	// A revoked agent stays out.
	h.p.Revoke("a")
	c.fail(agent.MethodSessionOpen, agent.OpenParams{AgentID: "a", Token: tokenA}, core.CodeDenied)
}

// waitGone waits until world is no longer listed.
func waitGone(t *testing.T, c *client, world string) {
	t.Helper()
	for range 1000 {
		var list agent.WorldListResult
		c.ok(agent.MethodWorldList, struct{}{}, &list)
		if !slices.ContainsFunc(list.Worlds, func(w agent.WorldInfo) bool { return w.World == world }) {
			return
		}
		time.Sleep(time.Millisecond)
	}
	t.Fatalf("%s was not destroyed", world)
}

// TestReadOnlyDeniesQueuedWrites: a write accepted before the read-only
// switch but still waiting in the App's queue is denied when it would
// commit, and changes nothing.
func TestReadOnlyDeniesQueuedWrites(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		h, stop := undriven(t, agentapi.Config{})
		defer stop()
		c := h.session("a", tokenA)
		pump := func(method string, params any) agent.Response {
			got := make(chan agent.Response, 1)
			go func() { got <- c.call(method, params) }()
			synctest.Wait() // the call waits in app.Do
			if err := h.app.Frame(time.Millisecond); err != nil {
				t.Fatal(err)
			}
			return <-got
		}
		if r := pump(agent.MethodWorldCreate, agent.CreateWorldParams{World: "edit:doc"}); r.Error != nil {
			t.Fatal(r.Error)
		}
		got := make(chan agent.Response, 1)
		go func() { got <- c.call(agent.MethodCmdBatch, agent.BatchParams{World: "edit:doc", Commands: room()}) }()
		synctest.Wait() // queued, past the access check
		h.p.SetReadOnly(true)
		if err := h.app.Frame(time.Millisecond); err != nil {
			t.Fatal(err)
		}
		if r := <-got; r.Error == nil || r.Error.Data.Code != core.CodeDenied {
			t.Fatalf("a queued write after read-only: %+v", r)
		}
		var tree agent.TreeResult
		r := pump(agent.MethodWorldTree, agent.TreeParams{World: "edit:doc"})
		if r.Error != nil {
			t.Fatal(r.Error)
		}
		if err := json.Unmarshal(r.Result, &tree); err != nil || tree.Total != 0 {
			t.Errorf("the denied batch changed the world: %+v (%v)", tree, err)
		}
	})
}

// TestHumanStopsQueuedWrites: a write that waits for the App when the human
// takes the world over, or gives it to another agent, changes nothing.
func TestHumanStopsQueuedWrites(t *testing.T) {
	tokens := []agentapi.Token{
		{AgentID: "a", Token: tokenA, Scopes: append(allScopes(), agent.ScopeFiles)},
		{AgentID: "b", Token: tokenB, Scopes: allScopes()},
	}
	h := newHarness(t, agentapi.Config{Tokens: tokens}, store.NewPlugin())
	d := openDoc(t, h)
	a, open := openFull(h, "a", tokenA)
	b, openB := openFull(h, "b", tokenB)
	const doc = "edit:room.scene"
	var moved agent.BatchResult
	a.ok(agent.MethodCmdBatch, agent.BatchParams{World: doc, Commands: []agent.BatchCommand{setDoor(3)}}, &moved)
	undo := agent.HistoryUndoParams{World: doc, Revision: moved.Undo}

	// queue sends a call while the App is held, and lets go of it once the
	// call has the lease and after ran.
	queue := func(c *client, session uint32, method string, params any, after func()) agent.Response {
		t.Helper()
		h.p.BreakLease(doc)
		held, let := make(chan struct{}), make(chan struct{})
		if err := h.app.Post(func() { close(held); <-let }); err != nil {
			t.Fatal(err)
		}
		<-held
		got := make(chan agent.Response, 1)
		go func() { got <- c.call(method, params) }()
		for {
			if s, ok := sessionOf(h, session); ok && slices.Contains(s.Leases, doc) {
				break
			}
			time.Sleep(time.Millisecond)
		}
		after()
		close(let)
		return <-got
	}
	for method, params := range map[string]any{
		agent.MethodCmdBatch:             agent.BatchParams{World: doc, Commands: []agent.BatchCommand{setDoor(4)}},
		agent.MethodHistoryUndo:          undo,
		agent.MethodHistoryRevertSession: agent.RevertSessionParams{World: doc},
	} {
		r := queue(a, open.Session, method, params, func() { h.p.TakeOver(doc) })
		if r.Error == nil || r.Error.Data.Code != core.CodeBusy {
			t.Errorf("%s queued before the take-over: %+v", method, r)
		}
		if x := doorX(t, h, d); x != 3 {
			t.Fatalf("%s moved the door to %g", method, x)
		}
		h.p.HandBack(doc)
	}

	// The human saves what they work on.
	h.p.TakeOver(doc)
	a.fail(agent.MethodDocSave, agent.DocSaveParams{World: doc}, core.CodeBusy)
	h.p.HandBack(doc)

	// A broken lease that another agent took.
	other := make(chan agent.Response, 1)
	r := queue(a, open.Session, agent.MethodHistoryUndo, undo, func() {
		h.p.BreakLease(doc)
		go func() {
			other <- b.call(agent.MethodCmdBatch, agent.BatchParams{World: doc, Commands: []agent.BatchCommand{setDoor(5)}})
		}()
		for {
			if s, ok := sessionOf(h, openB.Session); ok && slices.Contains(s.Leases, doc) {
				return
			}
			time.Sleep(time.Millisecond)
		}
	})
	if r.Error == nil || r.Error.Data.Code != core.CodeBusy {
		t.Errorf("a queued write of the agent that lost the lease: %+v", r)
	}
	if r := <-other; r.Error != nil {
		t.Errorf("the write of the agent that took it: %+v", r.Error)
	}

	// Nor does an agent destroy a world that the human took over.
	a.ok(agent.MethodWorldCreate, agent.CreateWorldParams{World: "edit:room7"}, nil)
	h.p.TakeOver("edit:room7")
	a.fail(agent.MethodWorldDestroy, agent.WorldParams{World: "edit:room7"}, core.CodeBusy)
	h.p.HandBack("edit:room7")
	a.ok(agent.MethodWorldDestroy, agent.WorldParams{World: "edit:room7"}, nil)
}
