package diagnostics

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"runtime/pprof"
	"time"

	"github.com/trogonengine/trogon/foundation/core/contracts/perf"
)

// Capture describes one private local recording. Endpoints always include
// all Go goroutines. Source paths can appear inside pprof files.
type Capture struct {
	Dir    string
	done   chan struct{}
	totals ProfileTotals
	scenes []*perf.SystemProfile
	err    error
}

// Result reports completion without blocking the UI thread.
func (c *Capture) Result() (bool, error) {
	select {
	case <-c.done:
		return true, c.err
	default:
		return false, nil
	}
}

// Visits returns the per-visit profiles after a successful recording.
// The reports and their slices are read-only.
func (c *Capture) Visits() []*perf.SystemProfile {
	if done, err := c.Result(); done && err == nil {
		return c.scenes
	}
	return nil
}

// LatestCapture is local only. Do not expose the directory to MCP clients.
func (p *Plugin) LatestCapture() *Capture { return p.latest.Load() }

// Record writes a sampled CPU profile and two comparable Go heap profiles.
// It creates a new private directory, never overwrites previous captures,
// and flushes a shortened recording on a clean engine shutdown.
func (p *Plugin) Record(root string, duration time.Duration) (*Capture, error) {
	if p.tasks == nil || duration <= 0 || root == "" {
		return nil, errors.New("recording requires active diagnostics, a directory and a positive duration")
	}
	if !p.recording.CompareAndSwap(false, true) {
		return nil, errors.New("a CPU recording is already running")
	}
	started := false
	defer func() {
		if !started {
			p.recording.Store(false)
		}
	}()
	if err := os.MkdirAll(root, 0700); err != nil {
		return nil, err
	}
	dir, err := os.MkdirTemp(root, "trogon-")
	if err != nil {
		return nil, err
	}
	c := &Capture{Dir: dir, done: make(chan struct{})}
	err = p.tasks.Go("pprof", func(ctx context.Context) error {
		defer close(c.done)
		defer p.recording.Store(false)
		c.err = p.record(ctx, dir, duration, c)
		if c.err != nil {
			fmt.Fprintf(p.cfg.Stderr, "diagnostics: profile failed: %v\n", c.err)
		} else {
			fmt.Fprintf(p.cfg.Stderr, "diagnostics: profile saved in %s\n", dir)
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	started = true
	p.latest.Store(c)
	return c, nil
}

// Totals returns process-wide counters only after a successful capture.
func (c *Capture) Totals() (ProfileTotals, bool) {
	if done, err := c.Result(); done && err == nil {
		return c.totals, true
	}
	return ProfileTotals{}, false
}

// ProfileTotals covers the interval between two ReadMemStats calls.
// It includes background work and profiler overhead.
type ProfileTotals struct {
	Omitted     int           `json:"omitted_frames"`
	Duration    time.Duration `json:"measured_ns"`
	Requested   time.Duration `json:"requested_ns"`
	Shortened   bool          `json:"shortened"`
	AllocBytes  uint64        `json:"allocated_bytes"`
	Mallocs     uint64        `json:"allocations"`
	Frees       uint64        `json:"frees"`
	Collections uint32        `json:"gc_cycles"`
	Pauses      uint64        `json:"gc_pause_ns"`
	SampleRate  int           `json:"heap_sample_rate_bytes"`
}

func (p *Plugin) record(ctx context.Context, dir string, duration time.Duration, c *Capture) error {
	open := func(name string) (*os.File, error) {
		return os.OpenFile(filepath.Join(dir, name), os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	}
	heap := func(name string) error {
		f, err := open(name)
		if err != nil {
			return err
		}
		runtime.GC()
		return errors.Join(pprof.WriteHeapProfile(f), f.Close())
	}
	var window *recordWindow
	if p.cfg.MeasureSystems {
		window = newRecordWindow(len(p.costs), duration)
	}
	if err := heap("before.pprof"); err != nil {
		return err
	}
	f, err := open("cpu.pprof")
	if err != nil {
		return err
	}
	// StartCPUProfile also guards the global runtime resource when
	// another app or a go test profiler is already recording.
	writer := bufio.NewWriter(f)
	if err := pprof.StartCPUProfile(writer); err != nil {
		return errors.Join(err, f.Close())
	}
	var before, after runtime.MemStats
	runtime.ReadMemStats(&before)
	p.mu.Lock()
	start := time.Now()
	if window != nil {
		window.start = start.Sub(p.epoch)
		p.capture = window
	}
	p.mu.Unlock()
	timer := time.NewTimer(duration)
	shortened := false
	select {
	case <-ctx.Done():
		timer.Stop()
		shortened = true
	case <-timer.C:
	}
	p.mu.Lock()
	p.capture = nil
	elapsed := time.Since(start)
	p.mu.Unlock()
	runtime.ReadMemStats(&after)
	pprof.StopCPUProfile()
	if err := errors.Join(writer.Flush(), f.Close(), heap("after.pprof")); err != nil {
		return err
	}
	counts := &c.totals
	*counts = ProfileTotals{Duration: elapsed, Requested: duration, Shortened: shortened,
		AllocBytes: after.TotalAlloc - before.TotalAlloc, Mallocs: after.Mallocs - before.Mallocs, Frees: after.Frees - before.Frees,
		Collections: after.NumGC - before.NumGC, Pauses: after.PauseTotalNs - before.PauseTotalNs, SampleRate: runtime.MemProfileRate}
	writeJSON := func(name string, data any) error {
		out, err := open(name)
		if err != nil {
			return err
		}
		return errors.Join(json.NewEncoder(out).Encode(data), out.Close())
	}
	if window != nil {
		counts.Omitted = window.omitted
		report := window.report(p.cfg)
		c.scenes = report.Scenes
		if err := writeJSON("systems.json", report); err != nil {
			return err
		}
	}
	return writeJSON("process.json", counts)
}
