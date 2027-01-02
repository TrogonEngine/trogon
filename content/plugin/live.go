package plugin

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"time"

	"github.com/trogonengine/trogon/authoring/editor/preview/control"
	"github.com/trogonengine/trogon/authoring/editor/preview/gotool"
	"github.com/trogonengine/trogon/content/assets"
	"github.com/trogonengine/trogon/foundation/core"
)

// LiveStatus describes the last build. Generation counts accepted replacements.
type LiveStatus struct {
	Building, Ready bool
	Generation      uint64
	Build           time.Duration
	Problem         string
	// Limits of the active generation, in bytes. Pending edits do not change them.
	MaxResidentBytes, MaxMemoryBytes uint64
}

// Live hosts an isolated Go service during development. Calls and restarts
// address the current instance. Apply and ApplyChecked commit replacements.
type Live struct {
	core.BasePlugin
	cfg         Config // desired configuration, protected by mu
	source      string
	file        string
	generate    func(context.Context) (LiveSource, error)
	force       bool
	helpers     map[string]helperWatch // owned by the builder
	helperFiles gotool.EmbedIndex      // installed by the builder, read by watchers under mu
	restore     uint32
	calls       sync.RWMutex
	active      *instance
	tasks       *core.TaskGroup
	mu          sync.Mutex
	status      LiveStatus
	revision    uint64
	changed     chan struct{}
	pending     *proposal
	stopBuild   context.CancelFunc
}

type instance struct {
	*Process
	dir         string // owned build directory, empty for the user's initial binary
	fingerprint [32]byte
}

func (i *instance) close() error {
	err := i.Shutdown(nil)
	if i.dir != "" {
		err = errors.Join(err, os.RemoveAll(i.dir))
	}
	return err
}

type proposal struct {
	next     *instance
	revision uint64
	retire   chan *instance
}

// NewLive registers cfg.Path as the initial worker. source is the absolute
// directory of a trusted Go main package outside the preview's watched tree.
// restore names the probe operation. For Apply it must echo the restored state.
// For ApplyChecked it can be any operation with a host-validated result.
// Only the build inherits the host environment. Workers use Config.Env.
func NewLive(cfg Config, source string, restore uint32) (*Live, error) {
	p, err := New(cfg)
	if err != nil {
		return nil, err
	}
	if !filepath.IsAbs(source) || restore < FirstOperation {
		return nil, errors.New("plugin: need an absolute source directory and application restore operation")
	}
	if info, err := os.Stat(source); err != nil || !info.IsDir() {
		return nil, fmt.Errorf("plugin: invalid source directory %q", source)
	}
	return &Live{
		cfg: p.cfg, source: source, restore: restore,
		active:  &instance{Process: p},
		status:  LiveStatus{MaxResidentBytes: cfg.MaxResidentBytes, MaxMemoryBytes: cfg.MaxMemoryBytes},
		changed: make(chan struct{}, 1),
	}, nil
}

// LiveSource holds one generated worker. Fingerprint identifies all of its
// inputs except diagnostic positions. Zero disables reuse on a watched save.
type LiveSource struct {
	Source      []byte
	Fingerprint [32]byte
	Packages    gotool.EmbedIndex // absolute helper directories and their embedded files
}

// NewLiveFile watches one trusted Go file. generate returns a complete main
// package for that file. Builds run in its module, with a private temporary
// source file and executable. Generation zero has no child. Keep calling the
// host implementation until the first ApplyChecked succeeds. Init queues the
// initial build without delaying startup. Config.Path must be empty.
func NewLiveFile(cfg Config, file string, restore uint32, generate func(context.Context) (LiveSource, error)) (*Live, error) {
	if cfg.Path != "" || !filepath.IsAbs(file) || filepath.Ext(file) != ".go" || generate == nil {
		return nil, errors.New("plugin: need an absolute Go file, a generator and no executable")
	}
	if info, err := os.Stat(file); err != nil || !info.Mode().IsRegular() {
		return nil, fmt.Errorf("plugin: invalid Go file %q", file)
	}
	// A never-started Process provides the stopped status until the first
	// successful replacement. build always assigns a fresh executable path.
	cfg.Path = file
	l, err := NewLive(cfg, filepath.Dir(file), restore)
	if err != nil {
		return nil, err
	}
	l.file, l.generate = filepath.Base(file), generate
	return l, nil
}

func (l *Live) ID() string { return l.cfg.ID }

func (l *Live) Provides() []core.Capability { return []core.Capability{core.Capability(l.ID())} }

func (l *Live) Init(app *core.App) error {
	l.calls.Lock()
	defer l.calls.Unlock()
	if l.tasks != nil {
		return errors.New("plugin: live service already initialized")
	}
	if l.generate == nil {
		if err := l.active.Init(app); err != nil {
			return err
		}
	}
	// Live also supports standalone workers. Own both tasks so Shutdown
	// always joins the builder and watcher before closing the active child.
	tasks := core.NewTaskGroup(context.Background(), l.ID(), func(err *core.TaskError) { l.problem(err) })
	watcher := assets.NewWatcher(l.source, assets.WatchConfig{Quiet: 80 * time.Millisecond}, func(_ context.Context, paths []string) {
		for _, path := range paths {
			if (l.generate == nil && liveSource(path)) || path == l.file {
				l.mu.Lock()
				l.queue(false)
				l.mu.Unlock()
				return
			}
		}
	})
	watchDone := make(chan struct{})
	if err := tasks.Go("watch", func(ctx context.Context) error {
		defer close(watchDone)
		return watcher.Run(ctx)
	}); err != nil {
		return errors.Join(err, tasks.Shutdown(0), l.active.close())
	}
	select {
	case <-watcher.Ready():
	case <-watchDone:
	}
	l.tasks = tasks
	if err := tasks.Go("build", func(ctx context.Context) error {
		l.buildLoop(ctx)
		return nil
	}); err != nil {
		l.tasks = nil
		return errors.Join(err, tasks.Shutdown(0), l.active.close())
	}
	if l.generate != nil {
		l.Rebuild()
	}
	return nil
}

func liveSource(path string) bool {
	switch filepath.Ext(path) {
	case ".go", ".mod", ".sum", ".s", ".c", ".cpp", ".h", ".syso":
		return !strings.HasSuffix(path, "_test.go")
	}
	return false
}

// Rebuild explicitly requests a build even when a file's own inputs are
// unchanged, for example after an edit outside the local workspace.
func (l *Live) Rebuild() {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.queue(true)
}

// SetLimits stages a new build with the given RSS budget and virtual ceiling,
// in bytes. As in Config, zero disables the corresponding limit. Apply must
// succeed before the current worker or its limits change.
func (l *Live) SetLimits(resident, virtual uint64) error {
	l.mu.Lock()
	defer l.mu.Unlock()
	if resident > virtual && virtual != 0 {
		return errors.New("plugin: resident budget exceeds virtual ceiling")
	}
	cfg := l.cfg
	cfg.MaxResidentBytes, cfg.MaxMemoryBytes = resident, virtual
	if _, err := New(cfg); err != nil {
		return err
	}
	l.cfg.MaxResidentBytes, l.cfg.MaxMemoryBytes = resident, virtual
	l.queue(true)
	return nil
}

func (l *Live) queue(force bool) {
	l.force = l.force || force
	if l.stopBuild != nil {
		l.stopBuild()
	}
	l.revision++
	l.status.Ready = false
	select {
	case l.changed <- struct{}{}:
	default:
	}
}

// PreviewStatus reports the accepted worker. The candidate stays private
// until the game validates its state with Apply or ApplyChecked.
func (l *Live) PreviewStatus() control.Status {
	l.calls.RLock()
	defer l.calls.RUnlock()
	status := l.Status()
	usage, sampled := l.active.Memory()
	return control.Status{
		ID: l.ID(), PID: l.active.pid.Load(), Generation: status.Generation,
		Resident: usage.ResidentBytes, Peak: usage.PeakResidentBytes, Sampled: sampled,
		ResidentLimit: status.MaxResidentBytes, VirtualLimit: status.MaxMemoryBytes,
		CanLimit: runtime.GOOS == "linux", Building: status.Building, Ready: status.Ready,
		Build: status.Build, Problem: status.Problem,
	}
}

func (l *Live) Status() LiveStatus {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.status
}

// Called with mu held. A rejected limit must not poison future source edits,
// so a candidate that failed while running under the staged limits takes them
// back to the accepted worker's. A failure the limits cannot have caused (the
// source does not compile, the worker rejected the request, the validator
// refused a reply, the caller gave up)
// keeps them, so the next good build still runs with what SetLimits accepted.
func (l *Live) reject(err error, ran bool) {
	if ran {
		l.cfg.MaxResidentBytes = l.status.MaxResidentBytes
		l.cfg.MaxMemoryBytes = l.status.MaxMemoryBytes
	}
	l.status.Problem = err.Error()
}

// errCompile marks a failure of go build, before any worker runs.
type errCompile struct{ err error }

func (e errCompile) Error() string { return e.err.Error() }
func (e errCompile) Unwrap() error { return e.err }

func (l *Live) problem(err error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.status.Problem = err.Error()
}

func (l *Live) Call(ctx context.Context, op uint32, data []byte) ([]byte, error) {
	l.calls.RLock()
	defer l.calls.RUnlock()
	return l.active.Call(ctx, op, data)
}

func (l *Live) Memory() (MemoryUsage, bool) {
	l.calls.RLock()
	defer l.calls.RUnlock()
	return l.active.Memory()
}

func (l *Live) Restart() error {
	l.calls.RLock()
	defer l.calls.RUnlock()
	return l.active.Restart()
}

// Apply between frames with the last committed host state. No candidate is a
// no-op. Restore runs only against the candidate, with the usual call timeout.
// The builder reaps the loser after the exchange so teardown cannot stall play.
func (l *Live) Apply(ctx context.Context, state []byte) (bool, error) {
	return l.ApplyChecked(ctx, state, func(reply []byte) error {
		if !bytes.Equal(reply, state) {
			return errors.New("plugin: replacement state mismatch")
		}
		return nil
	})
}

// ApplyChecked probes a replacement with a real request between frames. The
// validator runs under the call lock and must not call back into this Live.
// Stage any derived data locally and publish it only if ApplyChecked returns
// true. Cancellation or a newer save may supersede a successful validation.
func (l *Live) ApplyChecked(ctx context.Context, request []byte, validate func([]byte) error) (bool, error) {
	if validate == nil {
		return false, errors.New("plugin: missing replacement validator")
	}
	l.calls.Lock()
	defer l.calls.Unlock()
	l.mu.Lock()
	p := l.pending
	if p == nil || p.revision != l.revision {
		l.mu.Unlock()
		return false, nil
	}
	l.pending = nil
	l.status.Ready = false
	l.mu.Unlock()

	// Once claimed, the builder waits for exactly one retirement decision,
	// including when a host validator panics.
	retire := p.next
	defer func() { p.retire <- retire }()
	reply, err := p.next.Call(ctx, l.restore, request)
	// The worker itself failed the call. An orderly rejection is no failure.
	ran := err != nil && ctx.Err() == nil && !errors.As(err, new(*RemoteError))
	if err == nil {
		err = validate(reply)
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	if err == nil {
		err = ctx.Err()
	}
	if err != nil || p.revision != l.revision {
		if err != nil && p.revision == l.revision {
			l.reject(err, ran)
		}
		return false, err
	}
	retire = l.active
	l.active = p.next
	l.status.MaxResidentBytes = p.next.cfg.MaxResidentBytes
	l.status.MaxMemoryBytes = p.next.cfg.MaxMemoryBytes
	l.status.Generation++
	l.status.Problem = ""
	return true, nil
}

func (l *Live) Shutdown(*core.App) error {
	l.calls.Lock()
	defer l.calls.Unlock()
	if l.tasks == nil {
		return nil
	}
	return errors.Join(l.tasks.Shutdown(0), l.active.close())
}

func (l *Live) buildLoop(ctx context.Context) {
	queued := false
	for ctx.Err() == nil {
		if !queued {
			select {
			case <-ctx.Done():
				return
			case <-l.changed:
			}
		}
		queued = false
		l.mu.Lock()
		// Coalesce a save between receiving the signal and taking mu.
		select {
		case <-l.changed:
		default:
		}
		rev, cfg := l.revision, l.cfg
		// Compare to the accepted child only. A candidate may fail validation,
		// time out or lose a race with a later save.
		var accepted [32]byte
		if !l.force && l.generate != nil && l.active.pid.Load() != 0 &&
			cfg.MaxResidentBytes == l.status.MaxResidentBytes && cfg.MaxMemoryBytes == l.status.MaxMemoryBytes {
			accepted = l.active.fingerprint
		}
		l.force = false
		buildCtx, stop := context.WithCancel(ctx)
		l.stopBuild = stop
		l.status.Building = true
		l.status.Problem = ""
		l.mu.Unlock()
		start := time.Now()
		next, err := l.build(buildCtx, cfg, accepted)
		var unresolved *gotool.Unresolved
		var before map[string]inputStamp
		if buildCtx.Err() == nil && errors.As(err, &unresolved) {
			before = missingSnapshot(unresolved.Inputs)
		}
		stop()
		l.mu.Lock()
		l.stopBuild = nil
		l.status.Build = time.Since(start)
		l.status.Building = false
		if next == nil || err != nil || rev != l.revision || ctx.Err() != nil {
			if err != nil && rev == l.revision {
				l.reject(err, !errors.As(err, new(errCompile)) && ctx.Err() == nil)
			}
			l.mu.Unlock()
			if next != nil {
				next.close()
			}
			if unresolved != nil {
				queued = l.waitMissing(ctx, unresolved.Inputs, before)
			}
			continue
		}
		p := &proposal{next: next, revision: rev, retire: make(chan *instance, 1)}
		l.pending = p
		l.status.Ready = true
		l.mu.Unlock()

		select {
		case old := <-p.retire:
			old.close()
		case <-ctx.Done():
			l.discard(p)
			return
		case <-l.changed:
			l.discard(p)
			queued = true
		}
	}
}

// If Apply already owns the candidate it decides which child to retire.
func (l *Live) discard(p *proposal) {
	l.mu.Lock()
	if l.pending == p {
		l.pending = nil
		l.status.Ready = false
		l.mu.Unlock()
		p.next.close()
		return
	}
	l.mu.Unlock()
	old := <-p.retire
	old.close()
}

type buildDiagnostic []byte

func (d *buildDiagnostic) Write(b []byte) (int, error) {
	*d = append(*d, b[:min(len(b), 4096-len(*d))]...)
	return len(b), nil
}

// removeBuild deletes the directory of a build. The compilers of a build that
// was stopped may still write there for a moment.
func removeBuild(dir string) (err error) {
	for range 50 {
		if err = os.RemoveAll(dir); err == nil {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	return err
}

func (l *Live) build(ctx context.Context, cfg Config, accepted [32]byte) (*instance, error) {
	var source LiveSource
	if l.generate != nil {
		s, err := l.generate(ctx)
		if err != nil {
			return nil, errCompile{err}
		}
		if err := l.watchHelpers(ctx, s.Packages); err != nil {
			return nil, errCompile{err}
		}
		if accepted != ([32]byte{}) && s.Fingerprint == accepted {
			return nil, nil
		}
		source = s
	}
	dir, err := os.MkdirTemp("", "trogon-plugin-*")
	if err != nil {
		return nil, err
	}
	cfg.Path = filepath.Join(dir, "worker")
	if runtime.GOOS == "windows" {
		cfg.Path += ".exe"
	}
	cfg.Optional = false // a failed candidate may never displace a working service
	target := "."
	if l.generate != nil {
		target = filepath.Join(dir, "main.go")
		if err := os.WriteFile(target, source.Source, 0600); err != nil {
			removeBuild(dir)
			return nil, errCompile{err}
		}
	}
	args := []string{"build", "-buildvcs=false", "-mod=readonly"}
	// Generated rule executables are transient. Skip the debug tables on
	// each link unless the developer requested symbols or custom flags.
	flags := os.Getenv("GOFLAGS")
	if l.generate != nil && os.Getenv("TROGON_WORKER_DEBUG") == "" &&
		!strings.Contains(flags, "-ldflags") && !strings.Contains(flags, "-gcflags") {
		args = append(args, "-ldflags=-s -w")
	}
	cmd := exec.CommandContext(ctx, gotool.Path(), append(args, "-o", cfg.Path, target)...)
	cmd.Dir = l.source
	// A build that is stopped leaves its working files behind. Here they go
	// with the rest.
	cmd.Env = append(cmd.Environ(), "GOTMPDIR="+dir)
	cmd.WaitDelay = time.Second
	var log buildDiagnostic
	cmd.Stderr = &log
	if err := cmd.Run(); err != nil {
		removeBuild(dir)
		return nil, errCompile{fmt.Errorf("plugin build: %w: %s", err, strings.TrimSpace(string(log)))}
	}
	if err := ctx.Err(); err != nil {
		removeBuild(dir)
		return nil, err
	}
	p, err := New(cfg)
	if err == nil {
		err = p.Init(nil)
	}
	if err != nil {
		removeBuild(dir)
		return nil, err
	}
	return &instance{Process: p, dir: dir, fingerprint: source.Fingerprint}, nil
}
