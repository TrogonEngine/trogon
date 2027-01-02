// Package diagnostics is the engine's run-time diagnostics plugin (blueprint §4.6,
// §5.5, §13 M1): frame statistics for perf.stats, trace regions around the
// frame stages, the hitch flight recorder, the frame watchdog and crash
// reports.
//
// The plugin times the frame with ordinary systems. It registers one system
// that sorts first in PreUpdate, Update, PostUpdate, Render and PostRender,
// and one that sorts last in PreUpdate, PostUpdate and PostRender. Their
// names start with "!" and "~", which sort before and after every
// lowercase dotted name, and none of them has an order constraint, so the
// canonical order puts them at the edges of their stage. Init checks that it
// did. Nothing is registered in FixedUpdate: the time between the end of
// PreUpdate and the start of Update is the frame's ticks.
//
// What it does each frame, on the frame goroutine:
//
//   - records the stage, half and frame times, the ticks and dropped time,
//     the heap allocations and GC pauses (runtime/metrics) and the
//     renderer's counters into a ring of the last frames;
//   - opens and closes a runtime/trace region per half, per stage and per
//     system (diag's own systems excepted) while a trace or the flight
//     recorder is recording;
//   - sets profiler labels on the frame goroutine while each system runs
//     ([LabelPlugin], [LabelSystem]), so CPU profiles split the frame by
//     plugin and system;
//   - publishes a heartbeat for the watchdog;
//   - when a frame's work (update plus draw) exceeds the hitch threshold,
//     hands a copy of the ring to a writer goroutine, which saves it with
//     the flight recorder's trace.
//
// None of it allocates while no trace is recording, once each system has
// run once (its labels are built on its first run). While one is, each
// region allocates one small object (runtime/trace offers no other way to
// open a region that another function closes), and the flight recorder
// itself copies trace data into the heap.
//
// Crash reports come from [Plugin.ReportPanic], deferred by whoever calls
// the frame halves, and optionally from the runtime's crash output for
// fatal errors that recover cannot catch (see [Config.FatalOutput]).
package diagnostics

import (
	"cmp"
	"context"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime/trace"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/trogonengine/trogon/foundation/core"
	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
	"github.com/trogonengine/trogon/foundation/core/contracts/perf"
	"github.com/trogonengine/trogon/foundation/core/script"
)

// Defaults for [Config].
const (
	DefaultFrameBudget     = 16_666_667 * time.Nanosecond // 60 frames per second
	DefaultHitchCooldown   = 10 * time.Second
	DefaultMaxHitchReports = 20
	DefaultRingFrames      = 300
	DefaultHangLimit       = 5 * time.Second
	DefaultFlightTraceAge  = 5 * time.Second
)

// Config configures the plugin. The zero Config is valid: stats, hitch
// detection and the watchdog are on, reports go to [DefaultDir], and the
// flight recorder and fatal crash output are off.
type Config struct {
	// ProfileDir opts into one local CPU and heap recording during startup.
	// ProfileFor defaults to ten seconds. Empty ProfileDir disables recording.
	ProfileDir string
	ProfileFor time.Duration
	// OnFrame observes each completed frame on the frame thread.
	// The next update includes the cost of this callback.
	OnFrame func(perf.FrameStats)
	// OnInputPresent receives each timing bound on the window thread.
	OnInputPresent func(time.Duration)

	// Dir is where reports are written. Empty means [DefaultDir]. It is
	// created when the first report is written.
	Dir string
	// FrameBudget is the frame time the run aims for. Zero means
	// [DefaultFrameBudget].
	FrameBudget time.Duration
	// HeapBudget sets an optional warning threshold for the live Go heap
	// after a collection. Zero disables the threshold.
	HeapBudget uint64
	// HitchThreshold is the work time (update half plus draw halves) above
	// which a frame is a hitch. Zero means twice FrameBudget; a negative
	// value turns hitch detection off.
	HitchThreshold time.Duration
	// HitchCooldown is the least time between two hitch reports; hitches
	// in between are counted but not saved. Zero means
	// [DefaultHitchCooldown].
	HitchCooldown time.Duration
	// MaxHitchReports caps the hitch reports of one run, and how many the
	// report directory keeps: a new one takes the place of the oldest of
	// earlier runs. Zero means [DefaultMaxHitchReports].
	MaxHitchReports int
	// RingFrames is how many recent frames are kept. Zero means
	// [DefaultRingFrames].
	RingFrames int
	// HangLimit is how long one frame half may run before the watchdog
	// reports it as hung. Zero means [DefaultHangLimit]; a negative value
	// turns the watchdog off.
	HangLimit time.Duration
	// Scripts names a coroutine that runs continuously beyond HangLimit.
	// OnRunaway runs on the watchdog after the report is saved. The game
	// uses it to exit. Ordinary slow frames never invoke this callback.
	Scripts   *script.Monitor
	OnRunaway func()
	// StallLimit is how long the host may go without starting a frame
	// half, while the App is active or unfocused, before the watchdog
	// reports a stall: time spent outside the frame, such as a present
	// that never returns. Zero or negative turns the check off, the
	// default, because many hosts legitimately wait between frames (a
	// headless run stepped by an agent, a tool that redraws on demand).
	// A host that draws continuously, like a game window, turns it on.
	// It runs only with the watchdog (HangLimit) on.
	StallLimit time.Duration
	// FlightTrace runs the runtime/trace flight recorder, so hitch, hang
	// and crash reports carry the last seconds of execution trace. The
	// blueprint has it on in development builds. Only one flight recorder
	// can run in a process; if another is running, the plugin goes on
	// without one.
	FlightTrace bool
	// FlightTraceAge is how much trace the recorder keeps. Zero means
	// [DefaultFlightTraceAge].
	FlightTraceAge time.Duration
	// MeasureSystems records elapsed time by scheduled system. Retains one
	// counter per system per ring slot. Skips the diagnostics plugin itself.
	MeasureSystems bool
	// ExactAllocs counts each frame's allocations with
	// runtime.ReadMemStats, which stops the world briefly every frame.
	// Without it the counts come from runtime/metrics and are exact only
	// on average (see [perf.FrameStats]). For tests and benchmarks.
	ExactAllocs bool
	// MeasureUI enables two stop-the-world reads per UI section. For
	// allocation diagnostics only. Keep off for latency measurements.
	MeasureUI bool
	// FatalOutput sends the runtime's crash output (fatal errors such as
	// concurrent map writes, and unrecovered panics on any goroutine) to a
	// file in Dir, with every goroutine's stack (debug.SetCrashOutput and
	// debug.SetTraceback("all")). The file is opened in Init with a header
	// and removed by a clean Shutdown. Both settings are process-wide, so
	// only one App in a process should turn this on.
	FatalOutput bool
	// Stderr receives crash reports and one-line notices of hangs. Nil
	// means os.Stderr.
	Stderr io.Writer

	// Bundles writes every crash, error, hang and stall report as a folder
	// (a crash bundle) holding the report, the flight trace, the build
	// with [Config.Version], the log tail and the replay header, and keeps
	// only the [Config.KeepBundles] newest. Hitch reports stay single
	// files. A release game turns it on (blueprint §13 M6.2, §15.19).
	Bundles bool
	// KeepBundles caps the bundles kept, at each start and with each new
	// one. Zero means [DefaultKeepBundles].
	KeepBundles int
	// Version names the build in bundles, as the main menu shows it.
	Version string
	// LogTail returns the end of the game's log for a bundle. It runs on
	// whatever goroutine is reporting, during a crash: keep it simple.
	LogTail func() []byte
	// ReplayHeader returns what a bundle needs to replay the session (the
	// seed, the tick, the build), from the game.
	ReplayHeader func() []byte
	// Redact replaces the home directory with "~" and the user name with
	// "<user>" in bundle text (blueprint §15.19). The runtime's own crash
	// output is redacted at the next start, or by [Plugin.Upload].
	Redact bool
	// Upload, when set, sends a bundle folder off the machine. The game
	// asks the player first (see [Plugin.ConsentNeeded]); nothing calls it
	// on its own.
	Upload func(dir string) error
}

// DefaultDir returns the report directory used when [Config.Dir] is empty:
// "trogon-diag" in the system's temporary directory.
func DefaultDir() string { return filepath.Join(os.TempDir(), "trogon-diag") }

// withDefaults returns cfg with zero fields filled in.
func (cfg Config) withDefaults() Config {
	cfg.Dir = cmp.Or(cfg.Dir, DefaultDir())
	cfg.ProfileFor = cmp.Or(cfg.ProfileFor, 10*time.Second)
	cfg.FrameBudget = cmp.Or(cfg.FrameBudget, DefaultFrameBudget)
	cfg.HitchThreshold = cmp.Or(cfg.HitchThreshold, 2*cfg.FrameBudget)
	cfg.HitchCooldown = cmp.Or(cfg.HitchCooldown, DefaultHitchCooldown)
	cfg.MaxHitchReports = cmp.Or(cfg.MaxHitchReports, DefaultMaxHitchReports)
	cfg.RingFrames = cmp.Or(cfg.RingFrames, DefaultRingFrames)
	cfg.HangLimit = cmp.Or(cfg.HangLimit, DefaultHangLimit)
	cfg.FlightTraceAge = cmp.Or(cfg.FlightTraceAge, DefaultFlightTraceAge)
	if cfg.Stderr == nil {
		cfg.Stderr = os.Stderr
	}
	return cfg
}

// Plugin is the diagnostics plugin. It provides [perf.CapStats] and stores
// itself as the [perf.Source] resource. It is ordered after the renderer,
// if there is one, so that it can read the renderer's counters and caps.
type Plugin struct {
	core.BasePlugin
	cfg Config

	latency                   [1024]time.Duration
	latencyCount, latencyHead int

	app       *core.App
	latest    atomic.Pointer[Capture]
	recording atomic.Bool
	watch     *systemWatch // the system observer; frame goroutine only
	renderer  gfx.Renderer // nil without a renderer
	caps      string       // the renderer's caps, formatted in Init
	epoch     time.Time
	now       func() time.Duration // monotonic time since epoch; replaced in tests

	frame frameRecorder // touched only by the frame goroutine

	// mu guards the ring and the published totals, which other goroutines
	// read.
	mu          sync.Mutex
	ring        []perf.FrameStats
	work        []time.Duration // scratch for nearest ranks, under mu
	costs       []systemHistory
	head        int // next slot to write
	count       int // frames held
	scene       string
	capture     *recordWindow
	visit       uint64
	sceneFrames int // suffix of the ring belonging to this scene
	totals      totals
	runtime     runtimeSampler

	hb heartbeat

	tasks     *core.TaskGroup
	hitchCh   chan hitchJob // capacity 1; drop-newest while a report is being written
	hitchBusy atomic.Bool   // snap is being filled or written
	snap      []perf.FrameStats
	flight    *trace.FlightRecorder // nil when off or unavailable
	fatal     *os.File
	fatalPath string
}

// totals are the run's published figures; guarded by Plugin.mu.
type totals struct {
	frames          uint64
	tick            uint64
	tickRate        int
	dropped         time.Duration
	drops           uint64
	hitches         uint64
	hitchReports    uint64
	lastHitchReport string
	lastHitchTrace  string
	render          gfx.RenderStats
}

// heartbeat is what the frame goroutine publishes for the watchdog and
// crash reports.
type heartbeat struct {
	halfStart atomic.Int64  // start of the running half plus 1 ns; 0 between halves
	halfEnd   atomic.Int64  // end of the last half plus 1 ns; 0 before the first
	frame     atomic.Uint64 // number of the current frame
	stage     atomic.Int32  // stage the frame is in; -1 between halves
	state     atomic.Uint32 // core.AppState, as of the last stage edge
	hangs     atomic.Uint64
	stalls    atomic.Uint64
}

// NewPlugin returns the diagnostics plugin.
func NewPlugin(cfg Config) *Plugin {
	p := &Plugin{cfg: cfg.withDefaults(), epoch: time.Now()}
	p.now = func() time.Duration { return time.Since(p.epoch) }
	p.ring = make([]perf.FrameStats, p.cfg.RingFrames)
	p.snap = make([]perf.FrameStats, p.cfg.RingFrames)
	p.work = make([]time.Duration, p.cfg.RingFrames)
	p.hitchCh = make(chan hitchJob, 1)
	p.hb.stage.Store(-1)
	return p
}

// Config returns the plugin's configuration with the defaults filled in.
func (p *Plugin) Config() Config { return p.cfg }

// ID implements [core.Plugin].
func (*Plugin) ID() string { return "diag" }

// Provides implements [core.Plugin].
func (*Plugin) Provides() []core.Capability { return []core.Capability{perf.CapStats} }

// OptionalAfter implements [core.Plugin].
func (*Plugin) OptionalAfter() []core.Capability {
	return []core.Capability{gfx.CapRenderer}
}

// The names of the plugin's systems. The first character decides where
// each sorts in its stage; see the package documentation.
const (
	sysFrameBegin      = "!diag.frame.begin"
	sysPreUpdateEnd    = "~diag.preupdate.end"
	sysUpdateBegin     = "!diag.update.begin"
	sysPostUpdateBegin = "!diag.postupdate.begin"
	sysUpdateEnd       = "~diag.update.end"
	sysDrawBegin       = "!diag.draw.begin"
	sysPostRenderBegin = "!diag.postrender.begin"
	sysDrawEnd         = "~diag.draw.end"
)

// edge is one timing system: its stage, its name and whether it must be the
// first (or else the last) of its stage.
type edge struct {
	stage core.Stage
	name  string
	first bool
}

// edges returns the timing systems.
func edges() [8]edge {
	return [8]edge{
		{core.PreUpdate, sysFrameBegin, true},
		{core.PreUpdate, sysPreUpdateEnd, false},
		{core.Update, sysUpdateBegin, true},
		{core.PostUpdate, sysPostUpdateBegin, true},
		{core.PostUpdate, sysUpdateEnd, false},
		{core.Render, sysDrawBegin, true},
		{core.PostRender, sysPostRenderBegin, true},
		{core.PostRender, sysDrawEnd, false},
	}
}

// Build registers the timing systems and stores the [perf.Source]
// resource.
func (p *Plugin) Build(app *core.App) error {
	p.app = app
	runs := map[string]func(*core.SystemCtx){
		sysFrameBegin:      p.frameBegin,
		sysPreUpdateEnd:    p.preUpdateEnd,
		sysUpdateBegin:     p.updateBegin,
		sysPostUpdateBegin: p.postUpdateBegin,
		sysUpdateEnd:       p.updateEnd,
		sysDrawBegin:       p.drawBegin,
		sysPostRenderBegin: p.postRenderBegin,
		sysDrawEnd:         p.drawEnd,
	}
	for _, e := range edges() {
		if err := app.AddSystem(e.stage, core.System{Name: e.name, Run: runs[e.name]}); err != nil {
			return err
		}
	}
	app.SetResource[perf.Source](p)
	app.SetResource[perf.InputPresenter](p)
	p.watch = &systemWatch{self: p.ID()}
	return app.SetSystemObserver(p.watch)
}

// Init checks the timing systems' places, reads the renderer's caps, and
// starts the flight recorder, the watchdog, the hitch writer and the fatal
// crash output, as configured.
func (p *Plugin) Init(app *core.App) error {
	p.watch.size(app.SystemCount())
	if p.cfg.MeasureSystems {
		p.initSystems(app.SystemCount())
	}
	for _, e := range edges() {
		order := app.SystemOrder(e.stage)
		at := len(order) - 1
		if e.first {
			at = 0
		}
		if len(order) == 0 || order[at] != e.name {
			where := "last"
			if e.first {
				where = "first"
			}
			return fmt.Errorf("diag: system %q must run %s in %s, but the order is %s; rename the system that sorts past it",
				e.name, where, e.stage, strings.Join(order, ", "))
		}
	}
	if r, ok := app.Resource[gfx.Renderer](); ok && r != nil {
		p.renderer = r
		p.caps = fmt.Sprintf("%+v", r.Caps())
	}
	p.frame.init(p.cfg.ExactAllocs)
	p.runtime.init()

	if p.cfg.FlightTrace {
		fr := trace.NewFlightRecorder(trace.FlightRecorderConfig{MinAge: p.cfg.FlightTraceAge})
		if err := fr.Start(); err == nil {
			p.flight = fr
		} else {
			fmt.Fprintf(p.cfg.Stderr, "diag: flight recorder not started: %v\n", err)
		}
	}
	if p.cfg.FatalOutput {
		if err := p.openFatalOutput(); err != nil {
			p.stopFlight()
			return err
		}
	}
	p.tidyBundles()

	p.tasks = core.NewTaskGroup(context.Background(), "diag", func(e *core.TaskError) {
		fmt.Fprintf(p.cfg.Stderr, "diag: %v\n", e)
	})
	if err := p.tasks.Go("hitch-writer", p.hitchWriter); err != nil {
		return p.initFailed(err)
	}
	if p.cfg.HangLimit > 0 {
		if err := p.tasks.Go("watchdog", p.watchdog); err != nil {
			return p.initFailed(err)
		}
	}
	if p.cfg.ProfileDir != "" {
		if _, err := p.Record(p.cfg.ProfileDir, p.cfg.ProfileFor); err != nil {
			return p.initFailed(err)
		}
	}
	return nil
}

func (p *Plugin) initFailed(err error) error {
	_ = p.tasks.Shutdown(time.Second)
	p.closeFatalOutput()
	p.stopFlight()
	return err
}

// Shutdown stops the plugin's goroutines and the flight recorder, and
// removes the fatal crash output file.
func (p *Plugin) Shutdown(app *core.App) error {
	err := p.tasks.Shutdown(5 * time.Second)
	p.stopFlight()
	p.closeFatalOutput()
	app.RemoveResource[perf.InputPresenter]()
	app.RemoveResource[perf.Source]()
	return err
}

func (p *Plugin) stopFlight() {
	if p.flight != nil {
		p.flight.Stop()
		p.flight = nil
	}
}
