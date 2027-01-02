package agent

import (
	"encoding/json"

	"github.com/trogonengine/trogon/foundation/core"
)

// Jobs (blueprint §10 "Jobs", M5.1): a long operation asked to run as a
// job answers at once with its ID, and goes on while its session makes
// other calls. A job belongs to the session that started it: no other
// session sees it, and it is cancelled and forgotten when the session
// closes or its token is revoked.
const (
	// MethodJobStatus polls a job and returns its result once it is done.
	MethodJobStatus = "job.status"
	// MethodJobCancel stops a job.
	MethodJobCancel = "job.cancel"
)

// JobKeepSeconds is how long an ended job's result can be read.
const JobKeepSeconds = 600

// jobMethods are listed by [Methods].
func jobMethods() []MethodInfo {
	return []MethodInfo{
		{MethodJobStatus, AccessRead, false, "Poll a job of your session by its ID; its result, or its error, is there for 10 minutes after it ends."},
		{MethodJobCancel, AccessRead, false, "Stop a job of your session and its workers; a job that has ended is left as it is."},
	}
}

// The states of a job.
const (
	JobRunning    = "running"
	JobCancelling = "cancelling" // told to stop; its workers have not stopped yet
	JobDone       = "done"       // Result holds the method's result
	JobFailed     = "failed"     // Error says why
	JobCancelled  = "cancelled"  // stopped by job.cancel; it has no result
)

// JobParams name a job: the parameters of job.status and job.cancel.
type JobParams struct {
	Job string `json:"job"`
}

// JobInfo describes a job.
type JobInfo struct {
	ID string `json:"id"`
	// Method is the method the job runs, such as sim.farm.
	Method string `json:"method"`
	State  string `json:"state"`
	// ElapsedMS is how long it has run, or ran.
	ElapsedMS int64 `json:"elapsed_ms"`
	// ExpiresMS is how long an ended job can still be read.
	ExpiresMS int64 `json:"expires_ms,omitempty"`
}

// JobError is why a job failed: what the method's own error would hold.
type JobError struct {
	Code    core.ErrorCode `json:"code"`
	Message string         `json:"message"`
	Details []string       `json:"details,omitempty"`
}

// JobResult is the result of job.status and job.cancel, and of a call
// that started a job.
type JobResult struct {
	Job JobInfo `json:"job"`
	// Result is what the method returns without a job.
	Result json.RawMessage `json:"result,omitempty"`
	Error  *JobError       `json:"error,omitempty"`
	Meta
}
