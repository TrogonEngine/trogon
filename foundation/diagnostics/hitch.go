package diagnostics

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
	"github.com/trogonengine/trogon/foundation/core/contracts/perf"
)

// hitchJob asks the writer for a report of the frames in Plugin.snap.
type hitchJob struct {
	scene       string
	sceneFrames int
	memory      gfx.MemoryStats
	frame       uint64 // the hitch frame
	frames      int    // frames copied into snap
	at          time.Time
}

// HitchReport is the content of a hitch report file: the frames the ring
// held when the hitch frame finished, the hitch frame last.
type HitchReport struct {
	Diagnosis perf.Diagnosis    `json:"diagnosis"`
	Frame     uint64            `json:"frame"`
	Time      time.Time         `json:"time"`
	Threshold time.Duration     `json:"threshold_ns"`
	Budget    time.Duration     `json:"budget_ns"`
	Trace     string            `json:"trace,omitempty"` // file name of the flight-recorder trace
	Build     string            `json:"build"`
	Frames    []perf.FrameStats `json:"frames"`
}

// hitch is called by commit for a hitch frame. It copies the ring for the
// writer unless a report is already being written, the cooldown has not
// passed, or the run's reports are used up. It does not allocate or block.
func (p *Plugin) hitch(t time.Duration, frame uint64) {
	f := &p.frame
	if f.hitchReport && t-f.lastHitch < p.cfg.HitchCooldown {
		return
	}
	p.mu.Lock()
	full := p.totals.hitchReports >= uint64(p.cfg.MaxHitchReports)
	p.mu.Unlock()
	if full || !p.hitchBusy.CompareAndSwap(false, true) {
		return
	}
	p.mu.Lock()
	n := p.copyRingLocked(p.snap)
	job := hitchJob{frame: frame, frames: n, scene: p.scene, sceneFrames: p.sceneFrames, memory: p.totals.render.Memory, at: time.Now()}
	p.mu.Unlock()
	select {
	case p.hitchCh <- job:
		f.hitchReport, f.lastHitch = true, t
	default:
		p.hitchBusy.Store(false)
	}
}

// hitchWriter writes hitch reports. It runs in the plugin's task group.
func (p *Plugin) hitchWriter(ctx context.Context) error {
	for {
		select {
		case <-ctx.Done():
			return nil
		case job := <-p.hitchCh:
			report, tracePath, err := p.writeHitch(job)
			p.mu.Lock()
			if err == nil {
				p.totals.hitchReports++
				p.totals.lastHitchReport, p.totals.lastHitchTrace = report, tracePath
			}
			p.mu.Unlock()
			p.hitchBusy.Store(false)
			if err != nil {
				fmt.Fprintf(p.cfg.Stderr, "diag: hitch report for frame %d: %v\n", job.frame, err)
			}
		}
	}
}

func (p *Plugin) writeHitch(job hitchJob) (report, tracePath string, err error) {
	base := reportBase("hitch", job.at, job.frame)
	tracePath, _ = p.writeFlightTrace(base)
	check := analysis{work: make([]time.Duration, 0, job.sceneFrames)}
	for i := range min(job.frames, job.sceneFrames) {
		check.add(&p.snap[job.frames-1-i], p.cfg.FrameBudget)
	}
	r := HitchReport{
		Diagnosis: check.finish(job.scene, p.cfg.FrameBudget, p.cfg.HeapBudget, job.memory),
		Frame:     job.frame,
		Time:      job.at,
		Threshold: p.cfg.HitchThreshold,
		Budget:    p.cfg.FrameBudget,
		Build:     buildSummary(),
		Frames:    p.snap[:job.frames],
	}
	if tracePath != "" {
		r.Trace = filepath.Base(tracePath)
	}
	data, err := json.MarshalIndent(r, "", "  ")
	if err != nil {
		return "", "", err
	}
	report = filepath.Join(p.cfg.Dir, base+".json")
	if err := writeFile(report, data); err != nil {
		return "", "", err
	}
	p.pruneHitches(base)
	return report, tracePath, nil
}

// pruneHitches removes the oldest hitch reports past [Config.MaxHitchReports]
// with their traces, never keep, the one just written.
func (p *Plugin) pruneHitches(keep string) {
	entries, err := os.ReadDir(p.cfg.Dir)
	if err != nil || p.cfg.MaxHitchReports < 1 {
		return
	}
	files := map[string][]string{} // by report
	for _, e := range entries {
		ext := filepath.Ext(e.Name())
		base := strings.TrimSuffix(e.Name(), ext)
		if e.Type().IsRegular() && (ext == ".json" || ext == ".trace") && strings.HasPrefix(base, "hitch-") && bundleTime(base) != "" {
			files[base] = append(files[base], e.Name())
		}
	}
	limit := p.cfg.MaxHitchReports
	if _, ok := files[keep]; ok { // also when the clock went back
		delete(files, keep)
		limit--
	}
	newest := slices.SortedFunc(maps.Keys(files), func(a, b string) int {
		return cmp.Or(cmp.Compare(bundleTime(b), bundleTime(a)), cmp.Compare(b, a))
	})
	for _, base := range newest[min(limit, len(newest)):] {
		for _, name := range files[base] {
			_ = os.Remove(filepath.Join(p.cfg.Dir, name))
		}
	}
}

// writeFlightTrace saves the flight recorder's window as base.trace in the
// report directory and returns its path, or "" when the recorder is off.
func (p *Plugin) writeFlightTrace(base string) (string, error) {
	fr := p.flight
	if fr == nil || !fr.Enabled() {
		return "", nil
	}
	var buf bytes.Buffer
	if _, err := fr.WriteTo(&buf); err != nil {
		return "", err
	}
	path := p.reportFile(base, ".trace", BundleTrace)
	if err := writeFile(path, buf.Bytes()); err != nil {
		return "", err
	}
	return path, nil
}

// reportBase returns a report's file name without extension, such as
// "hitch-20261209-101500.123-f42-p1234".
func reportBase(kind string, at time.Time, frame uint64) string {
	return fmt.Sprintf("%s-%s-f%d-p%d", kind, at.Format("20060102-150405.000"), frame, os.Getpid())
}

// writeFile writes data to path, creating the directory first.
func writeFile(path string, data []byte) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	return os.WriteFile(path, data, 0o644)
}
