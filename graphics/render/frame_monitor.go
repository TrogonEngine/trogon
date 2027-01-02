package render

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
)

// SurfaceFrameComplete reports whether the last render acquired the window
// surface and submitted without omissions. Like Settled.Incomplete this says
// nothing about GPU completion. It does not poll the queue or the build cache.
func (r *Renderer) SurfaceFrameComplete() bool {
	return r.drawn && r.frameSurf.acquired && r.frameSurf.ok && !r.lastIncomp
}

// MonitorConfig enables delayed pass timings. A zero History disables the
// monitor. Interval is the sample spacing in submitted frames (default 1).
// FrameBudget optionally controls main-view quality. Views holds independent
// policies keyed by packet index. Leave entry zero empty for the main view.
type MonitorConfig struct {
	History, Interval int
	FrameBudget       time.Duration
	Views             []ViewBudget
}

type TimedFrame struct {
	Frame       uint64
	Samples     []PassSample
	GPU         time.Duration
	Dominant    string
	Incomplete  bool
	TimingError error
}

type passTimingDevice interface {
	SubmitPassTimes(*gfx.CommandList) (gfx.SubmissionIndex, func([]time.Duration) (bool, error), error)
}
type monitoredFrame struct {
	frameProfile
	result    TimedFrame
	startsGPU []int
	times     []time.Duration
	poll      func([]time.Duration) (bool, error)
	size      [2]uint32
	scale     float32
}
type frameMonitor struct {
	cfg      MonitorConfig
	history  []TimedFrame
	next     int
	waiting  []*monitoredFrame
	slots    [3]monitoredFrame
	cursor   int
	quality  passQuality
	views    []viewPolicy
	streamed []PassSample
}

// SetFrameMonitor replaces the policy between frames. Explicit captures
// retain priority. Up to three query batches can be outstanding.
func (r *Renderer) SetFrameMonitor(c MonitorConfig) error {
	if err := r.optionAllowed("frame monitor"); err != nil {
		return err
	}
	if c.History < 0 || c.History > 4096 || c.Interval < 0 || c.FrameBudget < 0 {
		return fmt.Errorf("render: invalid frame monitor")
	}
	var m *frameMonitor
	if c.History != 0 {
		c.Interval = max(c.Interval, 1)
		m = &frameMonitor{cfg: c, history: make([]TimedFrame, 0, c.History)}
		if err := m.configure(r, c); err != nil {
			return err
		}
	}
	if r.monitor != nil {
		if err := r.monitor.release(r); err != nil {
			return err
		}
	}
	if m != nil && m.quality.controller != nil {
		m.quality.controller.reset(r.scaleOption(), 0)
	}
	r.monitor = m
	r.viewCache.valid = false
	return nil
}

// FrameTimings returns owned samples in oldest-first order without waiting.
func (r *Renderer) FrameTimings() []TimedFrame {
	m := r.monitor
	if m == nil {
		return nil
	}
	out := make([]TimedFrame, len(m.history))
	for i := range out {
		out[i] = m.history[(i+m.next)%len(out)]
		out[i].Samples = slices.Clone(out[i].Samples)
	}
	return out
}

func (m *frameMonitor) release(r *Renderer) error {
	var err error
	for _, f := range m.waiting {
		if f.poll != nil {
			_, e := f.poll(nil)
			err = errors.Join(err, e)
		}
	}
	m.waiting = nil
	if m.quality.controller != nil && !r.closed {
		err = errors.Join(err, m.quality.controller.Restore())
	}
	return err
}

func (m *frameMonitor) begin(r *Renderer, p *gfx.FramePacket) *monitoredFrame {
	for len(m.waiting) > 0 {
		f := m.waiting[0]
		if f.poll != nil {
			done, err := f.poll(f.times)
			if !done && err == nil {
				break
			}
			f.result.TimingError = err
			if err == nil {
				f.assign(f.startsGPU, f.times)
				for _, d := range f.times {
					f.result.GPU += d
				}
			}
		}
		f.result.Samples = f.samples
		f.result.Dominant = dominantWork(f.samples)
		// Only recycle storage from an evicted sample. The pending
		// submission and every retained frame have separate backing arrays.
		var evicted []PassSample
		if len(m.history) < cap(m.history) {
			m.history = append(m.history, f.result)
		} else {
			evicted = m.history[m.next].Samples
			m.history[m.next] = f.result
			m.next = (m.next + 1) % len(m.history)
		}
		m.waiting = slices.Delete(m.waiting, 0, 1)
		if !f.result.Incomplete && f.result.TimingError == nil && f.result.GPU > 0 && r.captureProfile == nil {
			m.update(r, p, f)
		}
		clear(evicted)
		f.samples = evicted[:0]
		f.result = TimedFrame{}
		f.poll = nil
	}
	if len(m.waiting) >= len(m.slots) || r.captureProfile != nil || r.stats.Frames%uint64(m.cfg.Interval) != 0 {
		m.streamed = m.streamed[:0]
		return nil
	}
	f := &m.slots[m.cursor]
	*f = monitoredFrame{
		scale:        r.sceneScale(),
		frameProfile: frameProfile{live: f, samples: append(f.samples[:0], m.streamed...), starts: f.starts[:0]},
		startsGPU:    f.startsGPU[:0], times: f.times[:0],
	}
	f.result.Frame = p.Frame
	if len(p.Views) > 0 {
		v := &p.Views[0]
		f.size = [2]uint32{v.Width, v.Height}
	}
	m.streamed = m.streamed[:0]
	f.starts = slices.Grow(f.starts, len(f.samples))[:len(f.samples)]
	for i := range f.starts {
		f.starts[i] = -1
	}
	return f
}

func dominantWork(samples []PassSample) string {
	var largest time.Duration
	var name string
	for _, s := range samples {
		cost := max(s.Encode, s.GPU)
		if cost <= largest {
			continue
		}
		largest = cost
		switch {
		case s.Compilations != 0:
			name = "compilation"
		case s.Wait > cost/2:
			name = "queue wait"
		case s.UploadBytes > 0 && s.Encode > s.GPU:
			name = "upload"
		case strings.Contains(s.Name, "simulation") || s.Name == "effects" || s.Name == "cloth":
			name = "simulation"
		default:
			name = "rendering"
		}
		name += " (" + s.Name + ")"
	}
	return name
}

func (f *monitoredFrame) submit(r *Renderer) (gfx.SubmissionIndex, error) {
	var idx gfx.SubmissionIndex
	var err error
	d, ok := r.dev.(passTimingDevice)
	if ok && r.dev.Caps().Features.Has(gfx.FeatureTimestampQuery) {
		for i, c := range r.cmds.Cmds {
			if c.Op == gfx.OpBeginPass || c.Op == gfx.OpBeginCompute {
				f.startsGPU = append(f.startsGPU, i)
			}
		}
	}
	if len(f.startsGPU) > 0 && len(f.startsGPU) <= 1024 {
		f.times = slices.Grow(f.times, len(f.startsGPU))[:len(f.startsGPU)]
		idx, f.poll, err = d.SubmitPassTimes(&r.cmds)
	} else {
		idx, err = r.dev.Submit(&r.cmds)
	}
	if idx == 0 {
		return idx, err
	}
	f.result.TimingError = err
	f.result.Incomplete = r.incomplete
	m := r.monitor
	m.waiting = append(m.waiting, f)
	m.cursor = (m.cursor + 1) % len(m.slots)
	return idx, nil
}
