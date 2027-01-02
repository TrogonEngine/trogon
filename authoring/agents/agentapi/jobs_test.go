//go:build agentapi

package agentapi_test

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/trogonengine/trogon/authoring/agents/agentapi"
	"github.com/trogonengine/trogon/foundation/core"
	"github.com/trogonengine/trogon/foundation/core/contracts/agent"
	"github.com/trogonengine/trogon/testing/playtest"
)

// jobFarm is a farm whose runs last until they are released or stopped.
// The scenario's text picks how a run behaves.
type jobFarm struct {
	mu      sync.Mutex
	running int // runs whose workers have not stopped
	release chan struct{}
	linger  chan struct{} // closed to let a "stubborn" run stop
}

func newJobFarm() *jobFarm {
	return &jobFarm{release: make(chan struct{}), linger: make(chan struct{})}
}

func (f *jobFarm) live() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.running
}

func (f *jobFarm) farm() *agentapi.Farm {
	return &agentapi.Farm{
		Ticks: func(context.Context, string, []byte) (int64, error) { return 10, nil },
		Run: func(ctx context.Context, name string, data []byte, seeds []uint64, _ int) (playtest.FarmReport, error) {
			f.mu.Lock()
			f.running++
			f.mu.Unlock()
			defer func() {
				f.mu.Lock()
				f.running--
				f.mu.Unlock()
			}()
			rep := playtest.FarmReport{Workers: 1, Started: 1}
			switch string(data) {
			case `"error"`:
				return rep, errors.New("host refused")
			case `"panic"`:
				panic("boom")
			case `"large"`:
				rep.Results = []playtest.SeedResult{{Case: playtest.Case{Failure: strings.Repeat("x", 60_000)}}}
				return rep, nil
			case `"quick"`:
			case `"stubborn"`:
				<-ctx.Done()
				<-f.linger
				return rep, ctx.Err()
			default:
				select {
				case <-f.release:
				case <-ctx.Done():
					if errors.Is(ctx.Err(), context.DeadlineExceeded) {
						rep.Truncated = true
						return rep, nil
					}
					return rep, ctx.Err()
				}
			}
			for _, s := range seeds {
				rep.Results = append(rep.Results, playtest.SeedResult{Seed: s, Case: playtest.Case{Name: name, Seed: s}})
			}
			return rep, nil
		},
	}
}

func farmJob(kind string, seeds ...uint64) map[string]any {
	return map[string]any{"scenario": json.RawMessage(`"` + kind + `"`), "seeds": seeds, "job": true}
}

// settle polls a job until it is neither running nor being cancelled.
func settle(t *testing.T, c *client, id string) agent.JobResult {
	t.Helper()
	for range 2000 {
		var res agent.JobResult
		c.ok(agent.MethodJobStatus, agent.JobParams{Job: id}, &res)
		if res.Job.State != agent.JobRunning && res.Job.State != agent.JobCancelling {
			return res
		}
		time.Sleep(time.Millisecond)
	}
	t.Fatalf("%s did not end", id)
	return agent.JobResult{}
}

// TestFarmJob: sim.farm as a job answers at once, leaves the session free,
// and gives job.status the result of the synchronous call. Only its own
// session sees it.
func TestFarmJob(t *testing.T) {
	f := newJobFarm()
	h := newHarness(t, agentapi.Config{Farm: f.farm()})
	c := h.session("reader", tokenR) // the read scope, as sim.farm
	var started agent.JobResult
	c.ok(agent.MethodSimFarm, farmJob("wait", 4, 2), &started)
	if j := started.Job; j.ID == "" || j.Method != agent.MethodSimFarm || j.State != agent.JobRunning || started.Result != nil || started.SchemaEpoch == "" {
		t.Fatalf("started %+v", started)
	}
	c.ok(agent.MethodWorldList, nil, nil) // the session goes on
	var st agent.JobResult
	prm := agent.JobParams{Job: started.Job.ID}
	c.ok(agent.MethodJobStatus, prm, &st)
	if st.Job.State != agent.JobRunning || st.Job.ExpiresMS != 0 {
		t.Fatalf("polled %+v", st)
	}

	// Another session, of the same agent even, cannot see or stop it.
	for _, other := range []*client{h.session("b", tokenB), h.session("reader", tokenR)} {
		other.fail(agent.MethodJobStatus, prm, core.CodeNotFound)
		other.fail(agent.MethodJobCancel, prm, core.CodeNotFound)
	}

	close(f.release)
	st = settle(t, c, started.Job.ID)
	if st.Job.State != agent.JobDone || st.Error != nil || st.Job.ExpiresMS <= 0 || st.Job.ExpiresMS > agent.JobKeepSeconds*1000 {
		t.Fatalf("ended %+v", st)
	}
	var sync, job farmResult
	in := farmJob("quick", 4, 2)
	delete(in, "job")
	c.ok(agent.MethodSimFarm, in, &sync)
	if err := json.Unmarshal(st.Result, &job); err != nil || len(job.Results) != 2 || !slices.Equal(job.Results, sync.Results) || job.Results[0].Seed != 4 {
		t.Fatalf("job result %s (%v)\nsync %+v", st.Result, err, sync)
	}
	// Cancelling an ended job changes nothing.
	c.ok(agent.MethodJobCancel, prm, &st)
	if st.Job.State != agent.JobDone || st.Result == nil {
		t.Fatalf("cancelled when done %+v", st)
	}

	c.fail(agent.MethodJobStatus, agent.JobParams{}, core.CodeNotFound)
	c.fail(agent.MethodJobStatus, map[string]any{"job": 1}, core.CodeInvalid)
	c.fail(agent.MethodJobCancel, map[string]any{"id": "job-1"}, core.CodeInvalid)
	h.connect().fail(agent.MethodJobStatus, prm, core.CodeDenied) // no session
}

func TestJobScope(t *testing.T) {
	h := newHarness(t, agentapi.Config{Tokens: []agentapi.Token{{AgentID: "a", Token: tokenA, Scopes: []agent.Scope{agent.ScopeSim}}}})
	for _, m := range []string{agent.MethodJobStatus, agent.MethodJobCancel, agent.MethodEntityGet, agent.MethodEntityFind, agent.MethodPerfStats, agent.MethodPerfHitch} {
		h.session("a", tokenA).fail(m, map[string]any{}, core.CodeDenied)
	}
}

// TestJobCancel: cancelling stops the workers; one that is slow to stop
// keeps its place until it has.
func TestJobCancel(t *testing.T) {
	f := newJobFarm()
	h := newHarness(t, agentapi.Config{Farm: f.farm(), Limits: agent.Limits{MaxJobs: 2}})
	c := h.session("reader", tokenR)
	var a, b, st agent.JobResult
	c.ok(agent.MethodSimFarm, farmJob("wait", 1), &a)
	h.p.SetReadOnly(true) // a read-only server still lets a job be stopped
	c.ok(agent.MethodJobCancel, agent.JobParams{Job: a.Job.ID}, &st)
	if st.Job.State != agent.JobCancelled || st.Result != nil || st.Error != nil || f.live() != 0 {
		t.Fatalf("cancelled %+v, %d runs live", st, f.live())
	}

	c.ok(agent.MethodSimFarm, farmJob("stubborn", 1), &a)
	c.ok(agent.MethodSimFarm, farmJob("wait", 1), &b)
	c.ok(agent.MethodJobCancel, agent.JobParams{Job: a.Job.ID}, &st) // waits 2 s
	if st.Job.State != agent.JobCancelling {
		t.Fatalf("stubborn %+v", st)
	}
	e := c.fail(agent.MethodSimFarm, farmJob("wait", 1), core.CodeQuota)
	if !slices.Equal(e.Data.Details, []string{a.Job.ID, b.Job.ID}) || e.Data.RetryAfterMS == 0 {
		t.Errorf("over max_jobs: %+v", e.Data)
	}
	close(f.linger)
	if st = settle(t, c, a.Job.ID); st.Job.State != agent.JobCancelled {
		t.Errorf("stubborn ended %+v", st)
	}
	c.ok(agent.MethodSimFarm, farmJob("wait", 1), nil)
}

// TestJobQuotaBeforeTicks: a job refused for max_jobs charges no ticks.
func TestJobQuotaBeforeTicks(t *testing.T) {
	f := newJobFarm()
	h := newHarness(t, agentapi.Config{Farm: f.farm(), Limits: agent.Limits{MaxJobs: 1, Ticks: agent.Rate{PerSecond: 0.001, Burst: 20}}})
	c := h.session("reader", tokenR)
	c.ok(agent.MethodSimFarm, farmJob("wait", 1), nil)
	c.fail(agent.MethodSimFarm, farmJob("wait", 1), core.CodeQuota)
	close(f.release)
	in := farmJob("quick", 1) // the last 10 ticks
	delete(in, "job")
	c.ok(agent.MethodSimFarm, in, nil)
	if e := c.fail(agent.MethodSimFarm, in, core.CodeQuota); !strings.Contains(e.Message, "ticks") {
		t.Errorf("quota: %s", e.Message)
	}
}

func TestJobFailures(t *testing.T) {
	f := newJobFarm()
	h := newHarness(t, agentapi.Config{Farm: f.farm(), Limits: agent.Limits{MaxResponseBytes: 40 << 10, JobTimeoutMS: 50}})
	c := h.session("reader", tokenR)
	for kind, want := range map[string]agent.JobError{
		"error": {Code: core.CodeInvalid, Message: "host refused"},
		"large": {Code: core.CodeQuota, Message: "bytes"},
	} {
		var res agent.JobResult
		c.ok(agent.MethodSimFarm, farmJob(kind, 1), &res)
		res = settle(t, c, res.Job.ID)
		if res.Job.State != agent.JobFailed || res.Error == nil || res.Error.Code != want.Code || !strings.Contains(res.Error.Message, want.Message) || res.Result != nil {
			t.Errorf("%s: %+v %+v", kind, res.Job, res.Error)
		}
	}
	// Past job_timeout_ms a farm gives what it has, as within a call.
	var res agent.JobResult
	c.ok(agent.MethodSimFarm, farmJob("wait", 1), &res)
	var out farmResult
	if res = settle(t, c, res.Job.ID); json.Unmarshal(res.Result, &out) != nil || !out.Truncated {
		t.Errorf("timed out: %+v %+v", res, res.Error)
	}
	// A refused sim.farm makes no job.
	c.fail(agent.MethodSimFarm, map[string]any{"scenario": json.RawMessage(`{}`), "job": true}, core.CodeInvalid)
	newHarness(t, agentapi.Config{}).session("reader", tokenR).fail(agent.MethodSimFarm, farmJob("quick", 1), core.CodeNotFound)
}

// TestJobPanic: a host that panics fails its job, and Shutdown reports the
// panic as it does any other task's.
func TestJobPanic(t *testing.T) {
	p := agentapi.NewPlugin(agentapi.Config{Tokens: testTokens(), Farm: newJobFarm().farm()})
	app := core.NewApp(p)
	if err := app.Start(); err != nil {
		t.Fatal(err)
	}
	c := (&harness{t: t, app: app, p: p}).session("reader", tokenR)
	var res agent.JobResult
	c.ok(agent.MethodSimFarm, farmJob("panic", 1), &res)
	if res = settle(t, c, res.Job.ID); res.Job.State != agent.JobFailed || res.Error.Code != core.CodeInternal {
		t.Errorf("%+v %+v", res.Job, res.Error)
	}
	c.close()
	if err := app.Shutdown(); err == nil || !strings.Contains(err.Error(), "boom") {
		t.Errorf("shutdown: %v", err)
	}
}

// TestJobResultsBounded: the last 8 results are kept, each for 10 minutes.
func TestJobResultsBounded(t *testing.T) {
	var mu sync.Mutex
	now := time.Now()
	clock := func() time.Time { mu.Lock(); defer mu.Unlock(); return now }
	f := newJobFarm()
	h := newHarness(t, agentapi.Config{Farm: f.farm(), Now: clock})
	c := h.session("reader", tokenR)
	var ids []string
	for range 10 {
		var res agent.JobResult
		c.ok(agent.MethodSimFarm, farmJob("quick", 1), &res)
		settle(t, c, res.Job.ID)
		ids = append(ids, res.Job.ID)
	}
	for i, id := range ids {
		if i < 2 {
			c.fail(agent.MethodJobStatus, agent.JobParams{Job: id}, core.CodeNotFound)
		} else {
			c.ok(agent.MethodJobStatus, agent.JobParams{Job: id}, nil)
		}
	}
	mu.Lock()
	now = now.Add(agent.JobKeepSeconds * time.Second)
	mu.Unlock()
	c = h.session("reader", tokenR)
	c.fail(agent.MethodJobStatus, agent.JobParams{Job: ids[9]}, core.CodeNotFound)
}

// TestJobReleased: whatever ends the session stops its jobs' workers.
func TestJobReleased(t *testing.T) {
	stopped := func(t *testing.T, f *jobFarm) {
		t.Helper()
		for i := 0; f.live() != 0; i++ {
			if i > 5000 {
				t.Fatal("the workers still run")
			}
			time.Sleep(time.Millisecond)
		}
	}
	for name, end := range map[string]func(h *harness, c *client, session uint32){
		"session.close": func(_ *harness, c *client, _ uint32) { c.ok(agent.MethodSessionClose, nil, nil) },
		"revoke":        func(h *harness, _ *client, _ uint32) { h.p.Revoke("reader") },
		"kick": func(h *harness, _ *client, s uint32) {
			if err := h.p.Kick(s); err != nil {
				h.t.Error(err)
			}
		},
	} {
		t.Run(name, func(t *testing.T) {
			f := newJobFarm()
			h := newHarness(t, agentapi.Config{Farm: f.farm()})
			c, open := openFull(h, "reader", tokenR)
			c.ok(agent.MethodSimFarm, farmJob("wait", 1), nil)
			c.ok(agent.MethodSimFarm, farmJob("wait", 2), nil)
			for f.live() != 2 {
				time.Sleep(time.Millisecond)
			}
			end(h, c, open.Session)
			stopped(t, f)
		})
	}
	t.Run("shutdown", func(t *testing.T) {
		f := newJobFarm()
		h := newHarness(t, agentapi.Config{Farm: f.farm()})
		h.session("reader", tokenR).ok(agent.MethodSimFarm, farmJob("wait", 1), nil)
		t.Cleanup(func() { // runs before the harness closes: check after it
			h.close()
			if f.live() != 0 {
				t.Error("a worker outlived the plugin")
			}
		})
	})
}

// TestJobSurvivesResume: a lost connection keeps its jobs for the grace
// period; after it they are stopped and named in the lost list.
func TestJobSurvivesResume(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		f := newJobFarm()
		h := newHarness(t, agentapi.Config{Farm: f.farm()})
		c, open := openFull(h, "reader", tokenR)
		var job agent.JobResult
		c.ok(agent.MethodSimFarm, farmJob("wait", 1), &job)
		c.close()
		time.Sleep(30 * time.Second)
		r := h.connect()
		var back agent.OpenResult
		r.ok(agent.MethodSessionResume, agent.ResumeParams{AgentID: "reader", Token: tokenR, Resume: open.Resume}, &back)
		var st agent.JobResult
		r.ok(agent.MethodJobStatus, agent.JobParams{Job: job.Job.ID}, &st)
		if st.Job.State != agent.JobRunning || st.Job.ElapsedMS < 30_000 {
			t.Fatalf("resumed %+v", st)
		}
		r.close()
		time.Sleep(90 * time.Second)
		synctest.Wait()
		if f.live() != 0 {
			t.Error("the job outlived its session")
		}
		e := h.connect().fail(agent.MethodSessionResume, agent.ResumeParams{AgentID: "reader", Token: tokenR, Resume: back.Resume}, core.CodeRestarting)
		if !slices.Contains(e.Data.Details, "job "+job.Job.ID) {
			t.Errorf("lost: %v", e.Data.Details)
		}
	})
}
