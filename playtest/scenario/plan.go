// Package scenario describes continuous, bounded gameplay tests shared by
// saved scenes, regression suites and attached games.
package scenario

import (
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"
)

const (
	MaxSteps = 256
	MaxTicks = 216000 // one simulated hour at 60 Hz
	MaxBytes = 1 << 20
)

type Step struct {
	Action string `json:"action"`
	Ticks  int    `json:"ticks"`
	Expect string `json:"expect,omitempty"`
}

type Budget struct {
	FrameMS   float64 `json:"frame_ms,omitempty"`
	HeapBytes uint64  `json:"heap_bytes,omitempty"`
}

type Plan struct {
	Scene  string               `json:"scene,omitempty"`
	Mode   string               `json:"mode,omitempty"`
	Steps  []Step               `json:"steps"`
	Repeat int                  `json:"repeat,omitempty"`
	Checks map[string]Predicate `json:"checks,omitempty"`
	Budget Budget               `json:"budget,omitzero"`
	// Trace contains a little-endian 64-bit state digest per completed tick.
	// It is only supplied by saved-scene regression recording.
	Trace []byte `json:"trace,omitempty"`
}

// Expand checks the complete request before allocation or simulation.
// Initialize Repeat to one before decoding to reject explicit zero.
func (p Plan) Expand() (Plan, error) {
	if p.Repeat < 1 || len(p.Steps) == 0 || len(p.Steps) > MaxSteps/p.Repeat {
		return Plan{}, fmt.Errorf("expected 1 to %d total steps including repeats", MaxSteps)
	}
	if p.Mode != "" && p.Mode != "2d" && p.Mode != "3d" {
		return Plan{}, errors.New("choose 2d or 3d")
	}
	if p.Budget.FrameMS < 0 {
		return Plan{}, errors.New("frame_ms must be nonnegative")
	}
	left := MaxTicks / p.Repeat
	for i, s := range p.Steps {
		if s.Action == "" || len(s.Action) > 128 || len(s.Expect) > 128 || s.Ticks < 1 || s.Ticks > left {
			return Plan{}, fmt.Errorf("step %d needs a valid action and duration within %d total ticks", i+1, MaxTicks)
		}
		left -= s.Ticks
	}
	if len(p.Trace) > 0 && len(p.Trace) != 8*(MaxTicks/p.Repeat-left)*p.Repeat {
		return Plan{}, errors.New("trace length does not match the scenario")
	}
	p.Steps = slices.Repeat(p.Steps, p.Repeat)
	p.Checks = maps.Clone(p.Checks)
	p.Repeat = 1
	return p, nil
}

// Conditions compiles named checks and prevents accidentally redefining
// a built-in check. Each step referencing a custom check evaluates it once.
func (p Plan) Conditions() (map[string]*Test, error) {
	if len(p.Checks) > 64 {
		return nil, errors.New("choose up to 64 custom checks")
	}
	out := make(map[string]*Test, len(p.Checks))
	for name, pred := range p.Checks {
		switch name {
		case "running", "grounded", "moved", "safe", "goal":
			return nil, fmt.Errorf("cannot replace built-in check %q", name)
		}
		if strings.TrimSpace(name) == "" || len(name) > 128 || len(pred.At) > 512 || len(pred.Value) > 4096 {
			return nil, errors.New("invalid custom check")
		}
		test, err := Compile(&pred)
		if err != nil {
			return nil, fmt.Errorf("check %q: %w", name, err)
		}
		out[name] = test
	}
	return out, nil
}

// Cost is the largest sampled frame and heap size for a test.
type Cost struct {
	FrameMS   float64 `json:"max_frame_ms,omitempty"`
	HeapBytes uint64  `json:"peak_heap_bytes,omitempty"`
}

func (c Cost) Exceeded(b Budget) string {
	if b.FrameMS > 0 && c.FrameMS > b.FrameMS {
		return fmt.Sprintf("frame %.6g ms exceeded %.6g ms", c.FrameMS, b.FrameMS)
	}
	if b.HeapBytes > 0 && c.HeapBytes > b.HeapBytes {
		return fmt.Sprintf("heap %d bytes exceeded %d bytes", c.HeapBytes, b.HeapBytes)
	}
	return ""
}
