//go:build agentapi

package agentapi

// Jobs (blueprint §10: "Long operations return a job ID; job.status polls
// it and job.cancel stops it"; M5.1). A method that can run long starts a
// job with startJob when its caller asks for one; sim.farm is the one that
// does today.
//
// Each session has a table of its own, so another session's job ID is
// unknown to it. The table holds at most Limits.MaxJobs running jobs and
// the results of the last maxKeptJobs that ended, for jobKeep. Closing the
// session, however it closes (session.close, a kick, a revoked token, the
// end of the resume grace period), cancels its jobs and forgets them; a
// session waiting for session.resume keeps them. A job's context ends with
// the plugin's task group, so Shutdown stops the workers too.

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"strconv"
	"sync"
	"time"

	"github.com/trogonengine/trogon/foundation/core"
	"github.com/trogonengine/trogon/foundation/core/contracts/agent"
)

const (
	jobKeep     = agent.JobKeepSeconds * time.Second
	maxKeptJobs = 8
	// cancelWait is how long job.cancel waits for the workers to stop
	// before it answers "cancelling".
	cancelWait = 2 * time.Second
)

// job is one long operation. Its fields other than done are guarded by its
// table's mutex.
type job struct {
	id, method string
	cancel     context.CancelFunc
	started    time.Time
	ended      time.Time // zero while it runs
	cancelled  bool      // job.cancel was called while it ran
	state      string    // once ended
	result     json.RawMessage
	err        *agent.JobError
	done       chan struct{} // closed when it has ended
}

// jobTable is one session's jobs, oldest first.
type jobTable struct {
	mu     sync.Mutex
	closed bool
	jobs   []*job
	expiry *time.Timer
}

// expireLocked forgets the jobs that ended jobKeep ago.
func (t *jobTable) expireLocked(now time.Time) {
	t.jobs = slices.DeleteFunc(t.jobs, func(j *job) bool { return !j.ended.IsZero() && now.Sub(j.ended) >= jobKeep })
}

// Keep one timer for the earliest retained result. The timer points back to
// the session through t, so closing the table must stop it synchronously.
func (t *jobTable) scheduleLocked(now time.Time, clock func() time.Time) {
	if t.closed || t.expiry != nil {
		return
	}
	var oldest time.Time
	for _, j := range t.jobs {
		if !j.ended.IsZero() && (oldest.IsZero() || j.ended.Before(oldest)) {
			oldest = j.ended
		}
	}
	if oldest.IsZero() {
		return
	}
	t.expiry = time.AfterFunc(jobKeep-now.Sub(oldest), func() {
		now := clock()
		t.mu.Lock()
		defer t.mu.Unlock()
		t.expiry = nil
		t.expireLocked(now)
		t.scheduleLocked(now, clock)
	})
}

// room refuses another job while limit are running, naming them.
func (t *jobTable) room(limit int, now time.Time) error {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.expireLocked(now)
	return t.roomLocked(limit)
}

func (t *jobTable) roomLocked(limit int) error {
	if t.closed {
		return errorf(core.CodeDenied, "the session is closed; open a new session")
	}
	var running []string
	for _, j := range t.jobs {
		if j.ended.IsZero() {
			running = append(running, j.id)
		}
	}
	if len(running) >= limit {
		return &apiError{code: core.CodeQuota, retry: time.Second, details: running,
			msg: "the session has " + strconv.Itoa(len(running)) + " jobs running, its limit (max_jobs): wait for one or cancel it"}
	}
	return nil
}

// find returns the job id.
func (t *jobTable) find(id string, now time.Time) (*job, error) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.expireLocked(now)
	for _, j := range t.jobs {
		if j.id == id {
			return j, nil
		}
	}
	return nil, errorf(core.CodeNotFound, "no such job of this session; results are kept for %v, the last %d of them", jobKeep, maxKeptJobs)
}

// answer describes j, with its result or error once it has ended.
func (t *jobTable) answer(j *job, now time.Time) *agent.JobResult {
	t.mu.Lock()
	defer t.mu.Unlock()
	info := agent.JobInfo{ID: j.id, Method: j.method, State: agent.JobRunning, ElapsedMS: now.Sub(j.started).Milliseconds()}
	switch {
	case !j.ended.IsZero():
		info.State = j.state
		info.ElapsedMS = j.ended.Sub(j.started).Milliseconds()
		info.ExpiresMS = max((jobKeep - now.Sub(j.ended)).Milliseconds(), 1)
	case j.cancelled:
		info.State = agent.JobCancelling
	}
	return &agent.JobResult{Job: info, Result: j.result, Error: j.err}
}

// close cancels every job and forgets them all.
func (t *jobTable) close() {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.closed = true
	if t.expiry != nil {
		t.expiry.Stop()
		t.expiry = nil
	}
	for _, j := range t.jobs {
		j.cancel()
	}
	t.jobs = nil
}

// names lists the jobs held, for restarting's lost list.
func (t *jobTable) names() []string {
	t.mu.Lock()
	defer t.mu.Unlock()
	out := make([]string, len(t.jobs))
	for i, j := range t.jobs {
		out[i] = j.id
	}
	return out
}

// end records how j ended and evicts the oldest result over maxKeptJobs.
func (t *jobTable) end(j *job, clock func() time.Time, result json.RawMessage, jerr *agent.JobError) (state string) {
	now := clock()
	t.mu.Lock()
	defer t.mu.Unlock()
	j.ended = now
	switch {
	case j.cancelled || t.closed:
		j.state = agent.JobCancelled
	case jerr != nil:
		j.state, j.err = agent.JobFailed, jerr
	default:
		j.state, j.result = agent.JobDone, result
	}
	close(j.done)
	t.expireLocked(now)
	kept, oldest := 0, -1
	for i, o := range t.jobs {
		if o.ended.IsZero() {
			continue
		}
		if kept++; oldest < 0 || o.ended.Before(t.jobs[oldest].ended) {
			oldest = i
		}
	}
	if kept > maxKeptJobs {
		t.jobs = slices.Delete(t.jobs, oldest, oldest+1)
	}
	t.scheduleLocked(now, clock)
	return j.state
}

// startJob runs fn as a job of s and returns at once. fn must return soon
// after its context ends, having stopped whatever it started; its result is
// encoded as the method's own answer would be.
func (p *Plugin) startJob(s *session, method string, fn func(ctx context.Context) (any, error)) (*agent.JobResult, error) {
	ctx, cancel := context.WithTimeout(p.group.Context(), time.Duration(p.limits.JobTimeoutMS)*time.Millisecond)
	j := &job{id: "job-" + strconv.FormatUint(p.nextJob.Add(1), 10), method: method, cancel: cancel, started: p.now(), done: make(chan struct{})}
	t := &s.jobs
	t.mu.Lock()
	t.expireLocked(j.started)
	err := t.roomLocked(p.limits.MaxJobs)
	if err == nil {
		t.jobs = append(t.jobs, j)
	}
	t.mu.Unlock()
	if err != nil {
		cancel()
		return nil, err
	}
	err = p.group.Go("job", func(context.Context) error {
		defer cancel()
		// A panic in fn is the group's to report; the job still ends.
		var result json.RawMessage
		jerr := &agent.JobError{Code: core.CodeInternal, Message: "the job crashed; see the engine's log"}
		defer func() {
			state := t.end(j, p.now, result, jerr)
			p.log.Info("agentapi: job ended", "job", j.id, "method", method, "state", state, "session", s.id, "agent", s.agentID)
		}()
		res, err := fn(ctx)
		if err == nil {
			result, err = p.encodeJob(res)
		}
		jerr = jobError(err)
		return nil
	})
	if err != nil { // shutting down
		t.mu.Lock()
		t.jobs = slices.DeleteFunc(t.jobs, func(o *job) bool { return o == j })
		t.mu.Unlock()
		cancel()
		return nil, &apiError{code: core.CodeRestarting, msg: "the server is shutting down"}
	}
	return t.answer(j, p.now()), nil
}

// encodeJob encodes a job's result, refusing one that would not fit in
// job.status's answer.
func (p *Plugin) encodeJob(res any) (json.RawMessage, error) {
	raw, err := p.encodeResult(res)
	if err != nil {
		return nil, err
	}
	if room := p.limits.MaxResponseBytes - 4096; len(raw) > room {
		return nil, errorf(core.CodeQuota, "the job's result is %d bytes; the cap is %d: split the job", len(raw), room)
	}
	return raw, nil
}

// jobError turns a job's error into its wire form; nil stays nil.
func jobError(err error) *agent.JobError {
	switch {
	case err == nil:
		return nil
	case errors.Is(err, context.DeadlineExceeded):
		return &agent.JobError{Code: core.CodeQuota, Message: "the job passed its time limit (job_timeout_ms); ask for less"}
	case errors.Is(err, context.Canceled):
		return &agent.JobError{Code: core.CodeRestarting, Message: "the server shut down while the job ran"}
	}
	if ae, ok := errors.AsType[*apiError](err); ok {
		return &agent.JobError{Code: ae.code, Message: ae.msg, Details: ae.details}
	}
	return &agent.JobError{Code: core.CodeOf(err), Message: err.Error()}
}

func (p *Plugin) jobStatus(_ context.Context, c *conn, params json.RawMessage) (any, error) {
	prm, err := decode[agent.JobParams](params)
	if err != nil {
		return nil, err
	}
	j, err := c.sess.jobs.find(prm.Job, p.now())
	if err != nil {
		return nil, err
	}
	return c.sess.jobs.answer(j, p.now()), nil
}

// jobCancel stops a job and waits a moment for its workers to stop.
func (p *Plugin) jobCancel(ctx context.Context, c *conn, params json.RawMessage) (any, error) {
	prm, err := decode[agent.JobParams](params)
	if err != nil {
		return nil, err
	}
	t := &c.sess.jobs
	j, err := t.find(prm.Job, p.now())
	if err != nil {
		return nil, err
	}
	t.mu.Lock()
	j.cancelled = j.cancelled || j.ended.IsZero()
	t.mu.Unlock()
	j.cancel()
	wait := time.NewTimer(cancelWait)
	defer wait.Stop()
	select {
	case <-j.done:
	case <-wait.C:
	case <-ctx.Done():
	}
	return t.answer(j, p.now()), nil
}
