//go:build agentapi

package agentapi_test

// The agent API's timeouts under testing/synctest (conventions Q4; the
// ci-gates.md synctest gate): the request deadline, the capture's settle
// limit, the circuit breaker's cooldown, a quota's retry_after_ms, a
// lease's busy, and restarting for a call cut off by shutdown. Time in a
// bubble is fake, so each wait is exact and costs nothing.

import (
	"testing"
	"testing/synctest"
	"time"

	"github.com/trogonengine/trogon/authoring/agents/agentapi"
	"github.com/trogonengine/trogon/foundation/core"
	"github.com/trogonengine/trogon/foundation/core/contracts/agent"
	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
)

// undriven starts an App with the agent API but no frame driver: a call
// that needs the App goroutine waits in app.Do until its deadline or
// shutdown. stop shuts the App down.
func undriven(t *testing.T, cfg agentapi.Config) (h *harness, stop func()) {
	t.Helper()
	cfg.Tokens = testTokens()
	cfg.StepOnly = true
	p := agentapi.NewPlugin(cfg)
	app := core.NewApp(gamePlugin{}, p)
	if err := app.Start(); err != nil {
		t.Fatal(err)
	}
	h = &harness{t: t, app: app, p: p}
	return h, func() {
		if err := app.Shutdown(); err != nil {
			t.Errorf("shutdown: %v", err)
		}
		h.mu.Lock()
		for _, c := range h.clients {
			c.close()
		}
		h.mu.Unlock()
	}
}

// TestSynctestRequestDeadline: a call that cannot reach the App goroutine
// fails with quota at exactly Limits.RequestTimeoutMS.
func TestSynctestRequestDeadline(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		h, stop := undriven(t, agentapi.Config{Limits: agent.Limits{RequestTimeoutMS: 250}})
		defer stop()
		c := h.session("a", tokenA)
		start := time.Now()
		e := c.fail(agent.MethodWorldList, struct{}{}, core.CodeQuota)
		if d := time.Since(start); d != 250*time.Millisecond {
			t.Errorf("the call failed after %v, want the 250 ms deadline", d)
		}
		if e.Data.RetryAfterMS != 0 {
			t.Errorf("a deadline is not a rate: retry_after_ms %d", e.Data.RetryAfterMS)
		}
	})
}

// TestSynctestRestartingOnShutdown: a call waiting for the App when it
// shuts down is answered restarting before the connection closes.
func TestSynctestRestartingOnShutdown(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		h, stop := undriven(t, agentapi.Config{})
		c := h.session("a", tokenA)
		got := make(chan agent.Response, 1)
		go func() { got <- c.call(agent.MethodWorldList, struct{}{}) }()
		synctest.Wait() // the call waits in app.Do
		stop()
		resp := <-got
		if resp.Error == nil || resp.Error.Data == nil || resp.Error.Data.Code != core.CodeRestarting {
			t.Fatalf("a call cut off by shutdown: %+v", resp)
		}
	})
}

// unsettled is a renderer that never settles, with a pipeline always
// building.
type unsettled struct{ fakeRenderer }

func (*unsettled) Settled(rev uint64) gfx.Settle {
	return gfx.Settle{Revision: rev, PendingPipelines: 1}
}

type unsettledPlugin struct {
	core.BasePlugin
	r *unsettled
}

func (unsettledPlugin) ID() string                  { return "test.unsettled" }
func (unsettledPlugin) Provides() []core.Capability { return []core.Capability{gfx.CapRenderer} }
func (p unsettledPlugin) Init(app *core.App) error {
	app.SetResource[gfx.Renderer](p.r)
	return nil
}

// TestSynctestCaptureSettleLimit: a capture whose renderer never settles
// returns after the 2 s settle limit with settled false.
func TestSynctestCaptureSettleLimit(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		h := newHarness(t, agentapi.Config{}, unsettledPlugin{r: &unsettled{}})
		c := h.session("a", tokenA)
		c.ok(agent.MethodWorldCreate, agent.CreateWorldParams{World: "ws:cap"}, nil)
		start := time.Now()
		var res agent.CaptureResult
		c.ok(agent.MethodViewportCapture, agent.ViewportParams{World: "ws:cap", Width: 8, Height: 8}, &res)
		d := time.Since(start)
		if res.Settled || len(res.PNG) == 0 {
			t.Errorf("capture: settled %v, %d PNG bytes", res.Settled, len(res.PNG))
		}
		if d < 2*time.Second || d > 2*time.Second+50*time.Millisecond {
			t.Errorf("the capture took %v, want the 2 s settle limit", d)
		}
	})
}

// TestSynctestBreakerAndRates: the circuit breaker refuses the same
// failing call for its 2 s cooldown and then lets it through; a call
// bucket's quota names the wait, after which the call succeeds; a second
// writer gets busy with a wait, and the lease is free once its holder
// closes.
func TestSynctestBreakerAndRates(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		h := newHarness(t, agentapi.Config{})
		c := h.session("a", tokenA)
		bad := agent.WorldParams{World: "ws:nowhere"}
		for range 5 {
			c.fail(agent.MethodWorldRevision, bad, core.CodeNotFound)
		}
		e := c.fail(agent.MethodWorldRevision, bad, core.CodeQuota)
		if e.Data.RetryAfterMS != 2000 {
			t.Errorf("breaker retry_after_ms %d, want 2000", e.Data.RetryAfterMS)
		}
		time.Sleep(time.Duration(e.Data.RetryAfterMS-1) * time.Millisecond)
		c.fail(agent.MethodWorldRevision, bad, core.CodeQuota)
		time.Sleep(time.Millisecond)
		c.fail(agent.MethodWorldRevision, bad, core.CodeNotFound)

		h2 := newHarness(t, agentapi.Config{Limits: agent.Limits{Calls: agent.Rate{PerSecond: 4, Burst: 2}}})
		r := h2.session("a", tokenA) // session.open is not a counted call
		r.ok(agent.MethodWorldList, struct{}{}, nil)
		r.ok(agent.MethodWorldList, struct{}{}, nil)
		e = r.fail(agent.MethodWorldList, struct{}{}, core.CodeQuota)
		// One call at 4 per second is 250 ms; the driver's idle wakeups may
		// have let a millisecond or two of the bubble's clock pass since
		// the bucket emptied.
		if e.Data.RetryAfterMS < 245 || e.Data.RetryAfterMS > 250 {
			t.Errorf("call bucket retry_after_ms %d, want 250 (one call at 4 per second)", e.Data.RetryAfterMS)
		}
		time.Sleep(time.Duration(e.Data.RetryAfterMS) * time.Millisecond)
		r.ok(agent.MethodWorldList, struct{}{}, nil)

		a, b := h.session("a", tokenA), h.session("b", tokenB)
		a.ok(agent.MethodWorldCreate, agent.CreateWorldParams{World: "edit:doc"}, nil)
		e = b.fail(agent.MethodCmdBatch, agent.BatchParams{World: "edit:doc", Commands: room()}, core.CodeBusy)
		if e.Data.RetryAfterMS <= 0 {
			t.Errorf("busy without retry_after_ms: %+v", e.Data)
		}
		// A lost connection keeps the lease for the resume grace period.
		a.close()
		time.Sleep(time.Duration(e.Data.RetryAfterMS) * time.Millisecond)
		b.fail(agent.MethodCmdBatch, agent.BatchParams{World: "edit:doc", Commands: room()}, core.CodeBusy)
		time.Sleep(agent.ResumeGraceSeconds * time.Second)
		b.ok(agent.MethodCmdBatch, agent.BatchParams{World: "edit:doc", Commands: room()}, nil)
	})
}
