// Package gamepreview supervises the trusted local game chosen at launch.
// Studio never waits on the toolchain or exchanges frames on its UI thread.
package gamepreview

import (
	"cmp"
	"context"
	"fmt"
	"image"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/trogonengine/trogon/authoring/editor/internal/framepipe"
	"github.com/trogonengine/trogon/authoring/editor/preview/control"
	"github.com/trogonengine/trogon/authoring/editor/preview/gotool"
	"github.com/trogonengine/trogon/content/assets"
	"github.com/trogonengine/trogon/foundation/core"
)

type Status struct {
	PID            int
	Building       bool
	Build, Startup time.Duration
	Problem        string
	Ended          bool             // the game quit by itself, and nothing went wrong
	Busy           bool             // the game works on one frame for long; the last picture stays
	Workers        []control.Status // immutable frame snapshot
}

func (s Status) String() string {
	switch {
	case s.Problem != "":
		if s.PID != 0 {
			return fmt.Sprintf("Keeping PID %d · %s", s.PID, s.Problem)
		}
		return "Go preview · " + s.Problem
	case s.Ended:
		return "The game has ended"
	case s.Building:
		if s.PID != 0 {
			return fmt.Sprintf("Rebuilding · PID %d running", s.PID)
		}
		return "Building Go preview…"
	case s.Busy:
		return fmt.Sprintf("PID %d · The game is busy", s.PID)
	default:
		return fmt.Sprintf("PID %d · build %s · first frame %s", s.PID, s.Build.Round(time.Millisecond), s.Startup.Round(time.Millisecond))
	}
}

type Config struct {
	Snapshot            []byte // optional project data passed to the preview process
	TrainPGO, PGO       string // directory for CPU profiles and input profile for go build
	LiveFunctions       string // trusted source tree owned by livego
	WatchDir            string // optional source tree to monitor instead of just the main package
	Dir, Project, Scene string
	MaxMemoryBytes      uint64
	// BuildLog and GameLog optionally make the writer that receives all that
	// one run of the Go tool or of the game writes to stderr, from other
	// goroutines. A rebuilt game gets a new one.
	BuildLog, GameLog func() io.Writer
	watchPackages     func(context.Context, gotool.EmbedIndex, *dependencies)
	capture           func(context.Context) ([]byte, error)
	watched           *dependencies // installed by the last successful build
}

// busyAfter is how long a frame may take before Studio says so.
const busyAfter = 3 * time.Second

type Host struct {
	cfg           Config
	tasks         *core.TaskGroup
	cancel        context.CancelFunc
	changed       chan struct{}
	subscriptions chan subscription

	mu      sync.Mutex
	status  Status
	size    image.Point
	pending []core.InputEvent
	held    []core.InputEvent
	pointer *core.InputEvent
	pads    [core.MaxPads]core.InputEvent // how each gamepad was connected
	axes    []core.InputEvent             // the sticks and triggers that are not at rest
	active  *game
	embeds  gotool.EmbedIndex
	command framepipe.Command
	sending bool
	latest  *image.RGBA
	paused  bool
	steps   int // frames to run although paused
	slow    int // the game's time is this many times slower; 0 and 1 are full speed
}

// Start watches a trusted Go main package tree. The project is the game's
// working directory. Neither the package nor a command comes from scene data.
func Start(parent context.Context, cfg Config, size image.Point) (*Host, error) {
	if cfg.MaxMemoryBytes != 0 && (runtime.GOOS != "linux" || cfg.MaxMemoryBytes >= 1<<63) {
		return nil, fmt.Errorf("preview memory limit requires Linux and a finite signed byte count")
	}
	abs, err := filepath.Abs(cfg.Dir)
	if err != nil {
		return nil, err
	}
	info, err := os.Stat(abs)
	if err != nil {
		return nil, err
	}
	if cfg.Dir == "" || !info.IsDir() || !framepipe.Valid(size) {
		return nil, fmt.Errorf("invalid preview directory or viewport %v", size)
	}
	if cfg.LiveFunctions != "" {
		cfg.LiveFunctions, err = filepath.Abs(cfg.LiveFunctions)
		if err != nil {
			return nil, err
		}
		if info, err := os.Stat(cfg.LiveFunctions); err != nil || !info.IsDir() {
			return nil, fmt.Errorf("invalid live function directory %q", cfg.LiveFunctions)
		}
		if rel, err := filepath.Rel(cfg.LiveFunctions, abs); err == nil && filepath.IsLocal(rel) {
			return nil, fmt.Errorf("keep the Go preview main package outside the live function directory")
		}
	}
	if cfg.TrainPGO != "" {
		cfg.TrainPGO, err = filepath.Abs(cfg.TrainPGO)
		if err != nil {
			return nil, err
		}
		if err := os.MkdirAll(cfg.TrainPGO, 0700); err != nil {
			return nil, err
		}
	}
	ctx, cancel := context.WithCancel(parent)
	cfg.Dir = abs
	h := &Host{cfg: cfg, size: size, cancel: cancel, changed: make(chan struct{}, 1), status: Status{Building: true}}
	h.tasks = core.NewTaskGroup(ctx, "studio.preview", nil)
	watchDir, err := filepath.Abs(cmp.Or(cfg.WatchDir, abs))
	if err != nil {
		cancel()
		return nil, err
	}
	watcher := assets.NewWatcher(watchDir, assets.WatchConfig{Quiet: 80 * time.Millisecond}, func(_ context.Context, paths []string) {
		h.mu.Lock()
		files := h.embeds
		h.mu.Unlock()
		for _, path := range paths {
			abs := filepath.Join(watchDir, path)
			if files.Matches(abs) || filepath.Base(abs) == "go.work" {
				h.Rebuild()
				return
			}
			switch filepath.Ext(path) {
			case ".go", ".mod", ".sum", ".s", ".c", ".h", ".cpp", ".syso":
				if !strings.HasSuffix(path, "_test.go") && h.hostSource(abs) {
					h.Rebuild()
					return
				}
			}
		}
	})
	watchDone := make(chan struct{})
	h.cfg.WatchDir = watchDir
	h.subscriptions = make(chan subscription)
	h.tasks.Go("dependencies", h.observe)
	h.cfg.watchPackages = func(build context.Context, files gotool.EmbedIndex, candidate *dependencies) {
		h.mu.Lock()
		previous := h.embeds
		if files == nil {
			files = previous
		}
		h.embeds = files
		var accepted *dependencies
		if h.active != nil {
			accepted = h.active.dependencies
		}
		h.mu.Unlock()
		if !files.Equal(previous) {
			applied := watcher.SetIncludeIgnored(files.IncludeIgnored(watchDir))
			select {
			case <-applied:
			case <-watchDone:
			case <-build.Done():
				return
			}
		}
		h.subscribe(build, accepted, candidate)
	}
	h.tasks.Go("watch", func(ctx context.Context) error {
		defer close(watchDone)
		if err := watcher.Run(ctx); err != nil {
			h.failed(fmt.Errorf("watch: %w", err))
		}
		return nil
	})
	h.tasks.Go("build", func(ctx context.Context) error {
		select {
		case <-ctx.Done():
			return nil
		case <-watcher.Ready():
		}
		for {
			h.build(ctx)
			select {
			case <-ctx.Done():
				return nil
			case <-h.changed:
			}
		}
	})
	return h, nil
}

func (h *Host) Rebuild() {
	select {
	case h.changed <- struct{}{}:
	default:
	}
}

// Pause holds the game still. It gets no time, because it only moves on when
// a frame is asked for; preview.Run leaves the wait out of the game's clock.
func (h *Host) Pause(on bool) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.paused, h.steps = on, 0
}

// Step lets a paused game run for one frame.
func (h *Host) Step() {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.paused {
		h.steps++
	}
}

// Slow makes the game's clock run at one part of full speed.
func (h *Host) Slow(part int) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.slow = part
}

func (h *Host) Stop()        { h.cancel() }
func (h *Host) Close() error { h.Stop(); return h.tasks.Shutdown(6 * time.Second) }
func (h *Host) Done() bool   { return len(h.tasks.Running()) == 0 }

// Poll transfers ownership of the last complete frame to the UI. The
// caller's previous buffer is recycled only after its replacement arrives.
func (h *Host) Poll(size image.Point, previous *image.RGBA) (Status, *image.RGBA) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if framepipe.Valid(size) {
		h.size = size
	}
	img := h.latest
	h.latest = nil
	if img != nil && h.active != nil && previous != nil {
		select {
		case h.active.recycle <- previous:
		default:
		}
	}
	return h.status, img
}

// Control queues at most one worker action until a fresh frame arrives.
// Bind it to the process, slot and ID that were actually painted.
func (h *Host) Control(pid int, id string, cmd framepipe.Command) bool {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.active == nil || pid != h.status.PID || h.sending || !cmd.Matches(h.status.Workers) || h.status.Workers[cmd.Slot-1].ID != id {
		return false
	}
	h.command = cmd
	h.sending = true
	return true
}

func (h *Host) Input(ev core.InputEvent) {
	h.mu.Lock()
	defer h.mu.Unlock()
	switch ev.Kind {
	case core.InputPointer:
		h.pointer = &ev
	case core.InputReset, core.InputFocus:
		if ev.Kind == core.InputReset || ev.X == 0 {
			h.held, h.axes = nil, nil
		}
	case core.InputPress, core.InputRelease, core.InputTouchCancel:
		for i, p := range h.held {
			if p.Device == ev.Device && p.Pad == ev.Pad && p.Code == ev.Code {
				h.held = append(h.held[:i], h.held[i+1:]...)
				break
			}
		}
		if ev.Kind == core.InputPress && len(h.held) < framepipe.MaxEvents-2-core.MaxPads*(1+core.GamepadAxes) {
			h.held = append(h.held, ev)
		}
	case core.InputConnect:
		h.pads[max(ev.Pad, 1)-1] = ev
	case core.InputDisconnect:
		h.pads[max(ev.Pad, 1)-1] = core.InputEvent{}
		same := func(p core.InputEvent) bool { return p.Device == ev.Device && p.Pad == ev.Pad }
		h.held, h.axes = slices.DeleteFunc(h.held, same), slices.DeleteFunc(h.axes, same)
	case core.InputAxis:
		h.axes = slices.DeleteFunc(h.axes, func(p core.InputEvent) bool { return p.Pad == ev.Pad && p.Code == ev.Code })
		if ev.X != 0 && ev.Code < core.GamepadAxes {
			h.axes = append(h.axes, ev)
		}
		// The sticks report by turns, also while the game is paused.
		for i := len(h.pending) - 1; i >= 0 && h.pending[i].Kind == ev.Kind; i-- {
			if p := &h.pending[i]; p.Pad == ev.Pad && p.Code == ev.Code {
				*p = ev
				return
			}
		}
	}
	if len(h.pending) == framepipe.MaxEvents {
		h.resync()
		return
	}
	if n := len(h.pending); n > 0 && ev.Kind == core.InputPointer && h.pending[n-1].Kind == ev.Kind {
		h.pending[n-1] = ev
		return
	}
	h.pending = append(h.pending, ev)
}

func (h *Host) resync() {
	h.pending = append(h.pending[:0], core.InputEvent{Kind: core.InputReset})
	for _, ev := range h.pads {
		if ev.Kind != 0 {
			h.pending = append(h.pending, ev)
		}
	}
	if h.pointer != nil {
		h.pending = append(h.pending, *h.pointer)
	}
	h.pending = append(append(h.pending, h.axes...), h.held...)
}

func (h *Host) failed(err error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.status.Building = false
	h.status.Problem = err.Error()
}

func (h *Host) build(ctx context.Context) {
	h.mu.Lock()
	cfg := h.cfg
	// A failed or superseded attempt may have replaced individual filters.
	// Only overlap discovery when the accepted graph is still installed.
	if h.active != nil && !h.status.Building && h.status.Problem == "" {
		cfg.watched = h.active.dependencies
	}
	h.status.Building = true
	h.status.Problem, h.status.Ended = "", false
	size := h.size
	previous := h.active
	h.mu.Unlock()
	if previous != nil && previous.checkpoints != nil {
		resume := make(chan struct{})
		defer close(resume)
		cfg.capture = func(ctx context.Context) ([]byte, error) {
			return previous.checkpoint(ctx, resume)
		}
	}
	var (
		g      *game
		first  *image.RGBA
		status Status
		err    error
	)
	try, cancel := context.WithCancel(ctx)
	defer cancel()
	done := make(chan struct{})
	go func() {
		defer close(done)
		g, first, status, err = launch(try, cfg, size)
	}()
	select {
	case <-done:
	case <-h.changed: // this program is old already, and may take long to start
		cancel()
		<-done
		h.Rebuild()
	}
	if err != nil {
		if len(h.changed) == 0 {
			h.failed(err)
		}
		return
	}
	h.mu.Lock()
	if ctx.Err() != nil || len(h.changed) > 0 {
		h.mu.Unlock()
		g.close()
		return
	}
	run, stop := context.WithCancel(h.tasks.Context())
	g.stop = stop
	if err := h.tasks.Go("frames", func(context.Context) error { defer stop(); return h.frames(run, g) }); err != nil {
		h.mu.Unlock()
		stop()
		g.close()
		return
	}
	if h.active != nil {
		h.active.stop()
	}
	h.active = g
	h.command = framepipe.Command{}
	h.sending = false
	h.status = status
	h.latest = first
	h.resync()
	h.mu.Unlock()
	// Retire stale dependency watches only after the new first frame passed.
	if g.dependencies != cfg.watched {
		h.subscribe(ctx, g.dependencies, nil)
	}
}

func (h *Host) frames(ctx context.Context, g *game) error {
	defer g.close()
	ticker := time.NewTicker(time.Second / 60)
	defer ticker.Stop()
	var buf *image.RGBA
	var events []core.InputEvent
	var drawn image.Point
	for {
		select {
		case <-ctx.Done():
			return nil
		case req := <-g.checkpoints:
			// This goroutine is the sole owner of the active game's pipes.
			// Hold at this boundary until the new first frame passes or the
			// attempt is abandoned. Input stays queued during the handoff.
			g.capture(ctx, req)
			continue
		case <-ticker.C:
		}
		h.mu.Lock()
		if g != h.active {
			h.mu.Unlock()
			return nil
		}
		size := h.size
		// Only a frame can give the picture a new size or reach a worker.
		if h.paused && h.steps == 0 && size == drawn && h.command.Slot == 0 {
			h.mu.Unlock()
			continue
		}
		h.steps, drawn = max(0, h.steps-1), size
		events, h.pending = h.pending, events[:0]
		command := h.command
		h.command = framepipe.Command{}
		if slow := max(1, h.slow); command.Slot == 0 && slow != max(1, g.slow) {
			g.slow, command = slow, framepipe.Command{Action: framepipe.SetSpeed, Resident: uint64(slow)}
		}
		h.mu.Unlock()
		if buf == nil {
			select {
			case buf = <-g.recycle:
			default:
			}
		}
		waiting := true // guarded by h.mu
		busy := time.AfterFunc(busyAfter, func() {
			h.mu.Lock()
			defer h.mu.Unlock()
			if waiting && h.active == g {
				h.status.Busy = true
			}
		})
		img, workers, err := g.frame(ctx, size, events, buf, command)
		busy.Stop()
		if err != nil {
			g.close()
			h.mu.Lock()
			waiting = false
			if h.active == g && ctx.Err() == nil {
				h.active = nil
				h.status.PID, h.status.Busy = 0, false
				h.status.Workers = nil
				h.command = framepipe.Command{}
				h.sending = false
				if h.status.Ended = g.ended(err); !h.status.Ended {
					h.status.Problem = g.diagnostic("game stopped", err).Error()
				}
			}
			h.mu.Unlock()
			return nil
		}
		h.mu.Lock()
		waiting = false
		if h.active == g {
			h.status.Busy = false
			buf, h.latest = h.latest, img
			h.status.Workers = workers
			if command.Slot != 0 {
				h.sending = false
			}
		}
		h.mu.Unlock()
	}
}
