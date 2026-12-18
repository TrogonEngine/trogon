// Package child runs agent-written gameplay builds in a limited child
// process (blueprint §10, "Agent-written code"; milestone M5.5).
//
// Go cannot kill a goroutine, so a new build never runs inside the editor
// first. Build compiles it with `go build`; Run starts the binary (normally
// cmd/headless with a scenario) as a child in its own process group, under
// a wall-clock deadline, a CPU-time limit and a memory limit, with its
// output capped. When a limit is hit or the caller cancels, the whole
// process group is killed with SIGKILL and the Result names the limit.
// Only a build whose lints and scenarios pass is promoted, and promotion is
// an editor relaunch (M4b.7); this package decides nothing about either. A
// Queue of one serializes jobs, so the build-lint-scenario loop gate
// (< 10 s) measures one build, and it reports the time spent waiting.
//
// How each limit is enforced (Linux):
//
//   - Wall: a timer in the parent; at the deadline it kills the group.
//   - CPU: RLIMIT_CPU, set with prlimit(2) on the child right after it
//     starts, soft and hard both at the limit rounded up to whole seconds,
//     so the kernel sends SIGKILL when the child's CPU time reaches it.
//     CPU time counts from process start, so setting the limit after start
//     loses nothing. The limit is per process: a process the child forks
//     inherits its own copy, and one forked in the microseconds before
//     prlimit lands inherits none; the wall clock and the group kill still
//     cover both.
//   - Memory: the child's resident set, polled from /proc/<pid>/status every
//     Limits.Poll; over the limit, the group is killed. RLIMIT_AS does not
//     work for Go: the Go 1.27 runtime reserves about 600 MB of address
//     space at start and refuses to start under a lower RLIMIT_AS, and GPU
//     drivers reserve far more, so an address-space cap either stops every
//     child from starting or bounds nothing useful. The poll can overshoot
//     by what the child allocates in one period (the kernel's OOM killer
//     stays the backstop), and it counts the leader process only, not its
//     descendants. A cgroup v2 memory.max would be exact and group-wide; it
//     needs a delegated cgroup, which a user session does not always have.
//     The same poll reads VmHWM for Result.PeakRSS; rusage's ru_maxrss is
//     no use here, because exec(2) folds the parent's resident set into it
//     when os/exec starts the child with vfork semantics.
//   - Output: stdout and stderr each keep their first Limits.Output bytes;
//     the rest is counted and dropped, never buffered.
//
// The child also runs at Limits.Nice, so it yields the CPU to the editor.
// On other platforms Run and Build return an error wrapping
// errors.ErrUnsupported.
//
// This is containment for a cooperative but fallible agent, not a security
// boundary (§10, "Threat model, stated plainly").
package child

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"time"
)

const (
	// DefaultOutput is the number of bytes kept from each output stream
	// when Limits.Output is zero.
	DefaultOutput = 64 << 10
	// DefaultPoll is the memory poll period when Limits.Poll is zero.
	DefaultPoll = 5 * time.Millisecond
)

// Limits bounds one child process. A zero field means no limit, except
// Output and Poll, which fall back to their defaults.
type Limits struct {
	Wall   time.Duration // wall-clock time from start
	CPU    time.Duration // user plus system CPU time; rounded up to whole seconds
	Memory int64         // resident bytes of the child process
	Output int           // bytes kept from each of stdout and stderr
	Poll   time.Duration // memory poll period
	Nice   int           // niceness the child runs at (1 to 19; below 0 needs privilege)
}

// ScenarioLimits are the limits for running an agent build's scenarios: the
// loop gate of 10 s, and 512 MiB per workspace (§14, "Agent limits").
var ScenarioLimits = Limits{Wall: 10 * time.Second, CPU: 10 * time.Second, Memory: 512 << 20, Nice: 10}

// BuildLimits are the limits for compiling an agent build. The compiler
// runs as several processes, so only the wall clock bounds it.
var BuildLimits = Limits{Wall: 2 * time.Minute, Nice: 10}

func (l Limits) withDefaults() Limits {
	if l.Output <= 0 {
		l.Output = DefaultOutput
	}
	if l.Poll <= 0 {
		l.Poll = DefaultPoll
	}
	return l
}

// cpuSeconds is the CPU limit as RLIMIT_CPU takes it: whole seconds,
// rounded up.
func (l Limits) cpuSeconds() uint64 {
	return uint64((l.CPU + time.Second - 1) / time.Second)
}

// Reason says how a child ended.
type Reason string

const (
	OK           Reason = "ok"           // exited with status 0
	Failed       Reason = "exited"       // exited with a non-zero status on its own
	BuildFailed  Reason = "build_failed" // go build exited with a non-zero status
	KilledTime   Reason = "time"         // killed at the wall-clock limit
	KilledCPU    Reason = "cpu"          // killed at the CPU-time limit
	KilledMemory Reason = "memory"       // killed at the memory limit
	Canceled     Reason = "canceled"     // killed because the caller canceled
	Signaled     Reason = "signaled"     // died from a signal the runner did not send
)

// Killed reports whether the runner killed the child at a limit or on
// cancel.
func (r Reason) Killed() bool {
	switch r {
	case KilledTime, KilledCPU, KilledMemory, Canceled:
		return true
	}
	return false
}

// Output is what the runner kept of one output stream.
type Output struct {
	Data    []byte // the first Limits.Output bytes
	Dropped int64  // bytes the child wrote past the cap
}

// String returns the kept text, with a note of what was dropped.
func (o Output) String() string {
	if o.Dropped == 0 {
		return string(o.Data)
	}
	return string(o.Data) + "\n[" + strconv.FormatInt(o.Dropped, 10) + " more bytes dropped]"
}

// Result is how one child process ended.
type Result struct {
	Reason   Reason
	ExitCode int           // exit status; -1 when a signal ended the child
	Signal   string        // the signal that ended the child, if any
	Wall     time.Duration // from start until the child was reaped
	CPU      time.Duration // user plus system CPU time of the child process
	PeakRSS  int64         // peak resident bytes of the child process, as last sampled; 0 if it ended unsampled
	Stdout   Output
	Stderr   Output
}

// OK reports whether the child exited with status 0.
func (r Result) OK() bool { return r.Reason == OK }

// String is a one-line summary for logs and agent replies.
func (r Result) String() string {
	return fmt.Sprintf("%s exit=%d wall=%s cpu=%s peak_rss=%dMiB", r.Reason, r.ExitCode,
		r.Wall.Round(time.Millisecond), r.CPU.Round(time.Millisecond), r.PeakRSS>>20)
}

// Command is a program to run as a child.
type Command struct {
	Path string   // the binary; a bare name is looked up in PATH
	Args []string // arguments, without the program name
	Dir  string   // working directory; empty means the caller's
	Env  []string // environment; nil means the caller's
}

// Run starts c and waits for it to end or be killed at a limit. The error
// is non-nil only when c could not be started (or ctx was done first); a
// child that ran is described by the Result, killed or not.
func Run(ctx context.Context, c Command, l Limits) (Result, error) {
	if err := ctx.Err(); err != nil {
		return Result{}, err
	}
	return run(ctx, c, l.withDefaults())
}

// BuildSpec is a `go build` of one main package.
type BuildSpec struct {
	Package string   // package path or ./dir, resolved in Dir
	Dir     string   // directory go build runs in; empty means the caller's
	Output  string   // binary to write; a relative path is resolved against the caller's directory
	Go      string   // go command; empty means "go" from PATH
	Flags   []string // extra build flags, e.g. -tags=nullbackend
	Env     []string // added to the caller's environment
}

// Build compiles b in a child process under l. A compile error yields
// Reason BuildFailed, with the compiler's output in Stderr, capped like any
// child's. VCS stamping is off: it costs a git status per build and the
// loop gate does not need it.
func Build(ctx context.Context, b BuildSpec, l Limits) (Result, error) {
	out, err := filepath.Abs(b.Output)
	if err != nil {
		return Result{}, err
	}
	gocmd := b.Go
	if gocmd == "" {
		gocmd = "go"
	}
	args := append([]string{"build", "-buildvcs=false"}, b.Flags...)
	args = append(args, "-o", out, b.Package)
	var env []string
	if len(b.Env) > 0 {
		env = append(os.Environ(), b.Env...)
	}
	r, err := Run(ctx, Command{Path: gocmd, Args: args, Dir: b.Dir, Env: env}, l)
	if err == nil && r.Reason == Failed {
		r.Reason = BuildFailed
	}
	return r, err
}

// Job is one agent build: an optional compile, then one run of the binary.
type Job struct {
	Build       *BuildSpec // nil runs Binary as it is
	BuildLimits Limits
	Binary      string // the binary to run when Build is nil
	Args        []string
	Dir         string
	Env         []string
	Limits      Limits
}

// Report is how a Job went.
type Report struct {
	Queued time.Duration // time spent waiting for the queue
	Build  *Result       // nil when the job had no compile step
	Run    *Result       // nil when the compile did not succeed
}

// Reason is the first step's reason that was not OK, or OK.
func (r Report) Reason() Reason {
	if r.Build != nil && !r.Build.OK() {
		return r.Build.Reason
	}
	if r.Run == nil {
		return Canceled
	}
	return r.Run.Reason
}

// OK reports whether the compile (if any) and the run both succeeded.
func (r Report) OK() bool { return r.Reason() == OK }

// Loop is the time the job took once it held the queue: the compile plus
// the run. This is the figure the loop gate measures; Queued is reported
// beside it.
func (r Report) Loop() time.Duration {
	var d time.Duration
	if r.Build != nil {
		d += r.Build.Wall
	}
	if r.Run != nil {
		d += r.Run.Wall
	}
	return d
}

// Queue is a queue of one: Do runs one job at a time, in arrival order as
// far as the Go scheduler keeps it. Builds from several agents go through
// one Queue so they do not share the CPU.
type Queue struct{ slot chan struct{} }

// NewQueue returns an empty queue.
func NewQueue() *Queue { return &Queue{slot: make(chan struct{}, 1)} }

// Do waits for the queue, then compiles and runs j. It returns an error
// when ctx is done while the job waits, or when a step cannot start; the
// Report holds every step that ran.
func (q *Queue) Do(ctx context.Context, j Job) (Report, error) {
	start := time.Now()
	select {
	case q.slot <- struct{}{}:
	case <-ctx.Done():
		return Report{Queued: time.Since(start)}, ctx.Err()
	}
	defer func() { <-q.slot }()
	rep := Report{Queued: time.Since(start)}
	bin := j.Binary
	if j.Build != nil {
		r, err := Build(ctx, *j.Build, j.BuildLimits)
		if err != nil {
			return rep, err
		}
		rep.Build = &r
		if !r.OK() {
			return rep, nil
		}
		if bin, err = filepath.Abs(j.Build.Output); err != nil {
			return rep, err
		}
	}
	r, err := Run(ctx, Command{Path: bin, Args: j.Args, Dir: j.Dir, Env: j.Env}, j.Limits)
	if err != nil {
		return rep, err
	}
	rep.Run = &r
	return rep, nil
}

// capture keeps the first max bytes written to it and counts the rest.
type capture struct {
	max     int
	data    []byte
	dropped int64
}

func (c *capture) Write(p []byte) (int, error) {
	n := min(len(p), c.max-len(c.data))
	c.data = append(c.data, p[:n]...)
	c.dropped += int64(len(p) - n)
	return len(p), nil
}

func (c *capture) output() Output { return Output{Data: c.data, Dropped: c.dropped} }
