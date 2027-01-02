// Package scenario runs scripted inputs and checks against gameplay graphs.
// The caller supplies a disposable simulation store. A run can advance one
// tick at a time in an editor or run to completion in a test command.
package scenario

import (
	"encoding/json/v2"
	"fmt"
	"io"
	"slices"
	"strings"
	"uuid"

	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
	"github.com/trogonengine/trogon/foundation/core/contracts/world"
	"github.com/trogonengine/trogon/foundation/core/gameplay"
)

const (
	MaxTicks = 100000
	MaxBytes = 128 << 10
	Suffix   = ".test.json"
)

type Scenario struct {
	Name   string  `json:"name"`
	Inputs []Input `json:"inputs"`
	Checks []Check `json:"checks"`
}

// Input runs before the named tick. A direct signal affects only its target.
type Input struct {
	Tick    int    `json:"tick"`
	Entity  string `json:"entity"`
	Action  string `json:"action"`
	Channel int    `json:"channel,omitzero"`
}

// Check runs after the named tick. Each populated field is a separate
// assertion. Signal lists match sets exactly, including an explicit [].
type Check struct {
	Tick      int      `json:"tick"`
	Entity    string   `json:"entity"`
	X         *float32 `json:"x,omitzero"`
	Y         *float32 `json:"y,omitzero"`
	Z         *float32 `json:"z,omitzero"`
	Intensity *float32 `json:"intensity,omitzero"`
	Flag      *bool    `json:"flag,omitzero"`
	Sent      []int    `json:"sent,omitzero"`
	Pending   []int    `json:"pending,omitzero"`
	Received  []int    `json:"received,omitzero"`
}

func Read(in io.Reader) (Scenario, error) {
	var s Scenario
	data, err := io.ReadAll(io.LimitReader(in, MaxBytes+1))
	if err != nil {
		return s, err
	}
	if len(data) > MaxBytes {
		return s, fmt.Errorf("scenario exceeds %d bytes", MaxBytes)
	}
	if err := json.Unmarshal(data, &s, json.RejectUnknownMembers(true)); err != nil {
		return s, fmt.Errorf("scenario: %w", err)
	}
	return s, nil
}

type graph struct {
	id      uuid.UUID
	name    string
	nodes   []gameplay.Node
	lines   []string
	mapping []int
}

type event struct {
	tick, channel int
	id            uuid.UUID
}

type assertion struct {
	tick  int
	g     *graph
	field string
	want  any
}

// Run owns its execution cache. Keep the same disposable store throughout
// the run and do not change its graphs between calls to Step.
type Run struct {
	inputs []event
	checks []assertion
	runner gameplay.Runner
	End    int
	Report Report
}

// Start resolves all names, programs, inputs and expectations before
// allowing the first tick. UUIDs take precedence over display names.
func (s Scenario) Start(st world.Store) (*Run, error) {
	if strings.TrimSpace(s.Name) == "" || len(s.Checks) == 0 {
		return nil, fmt.Errorf("provide a scenario name and at least one check")
	}
	return s.start(st, 0)
}

// StartReplay schedules inputs without evaluating assertions. Use a fresh
// simulation store. Later inputs are validated but stay queued if the caller
// stops before the end of a case.
func StartReplay(st world.Store, inputs []Input, ticks int) (*Run, error) {
	if ticks < 1 || ticks > MaxTicks {
		return nil, fmt.Errorf("ticks must be in 1..%d", MaxTicks)
	}
	return Scenario{Inputs: inputs}.start(st, ticks)
}

func (s Scenario) start(st world.Store, ticks int) (*Run, error) {
	ids, names := map[string]*graph{}, map[string]*graph{}
	for i := range st.Len() {
		obj := st.At(i)
		c, ok := st.Get(obj, gameplay.GraphComponentID).(*gameplay.Graph)
		if !ok {
			continue
		}
		g := &graph{id: st.ID(obj)}
		g.name = g.id.String()
		if n, ok := st.Get(obj, world.NameComponentID).(*world.Name); ok && n.Text.String() != "" {
			g.name = n.Text.String()
		}
		var err error
		g.lines, err = gameplay.Rules(c.Nodes)
		if err == nil {
			g.nodes, g.mapping, err = gameplay.CompileMapped(g.lines)
		}
		if err == nil {
			err = gameplay.ValidateComponents(st, obj, g.nodes)
		}
		if err != nil {
			return nil, fmt.Errorf("%s: %w", g.name, err)
		}
		ids[g.id.String()] = g
		if _, exists := names[g.name]; exists {
			names[g.name] = nil
		} else {
			names[g.name] = g
		}
	}
	resolve := func(name string, tick int) (*graph, error) {
		if tick < 1 || tick > MaxTicks {
			return nil, fmt.Errorf("tick must be in 1..%d", MaxTicks)
		}
		if g := ids[name]; g != nil {
			return g, nil
		}
		g, ok := names[name]
		if !ok {
			return nil, fmt.Errorf("unknown graph %q", name)
		}
		if g == nil {
			return nil, fmt.Errorf("ambiguous graph %q, use its UUID", name)
		}
		return g, nil
	}
	r := &Run{End: ticks, Report: Report{Name: s.Name}}
	r.runner.Traces = make(map[uuid.UUID]gameplay.Trace, len(ids))
	for i, in := range s.Inputs {
		g, err := resolve(in.Entity, in.Tick)
		if err != nil {
			return nil, fmt.Errorf("input %d: %w", i+1, err)
		}
		switch in.Action {
		case "interact":
			if in.Channel != 0 {
				return nil, fmt.Errorf("input %d: interact takes no channel", i+1)
			}
		case "signal":
			if gameplay.Signal(in.Channel) == 0 {
				return nil, fmt.Errorf("input %d: invalid signal channel", i+1)
			}
		default:
			return nil, fmt.Errorf("input %d: expected interact or signal", i+1)
		}
		r.inputs = append(r.inputs, event{in.Tick, in.Channel, g.id})
	}
	for i, c := range s.Checks {
		g, err := resolve(c.Entity, c.Tick)
		if err != nil {
			return nil, fmt.Errorf("check %d: %w", i+1, err)
		}
		if err := r.add(st, g, c); err != nil {
			return nil, fmt.Errorf("check %d (%s): %w", i+1, g.name, err)
		}
		r.End = max(r.End, c.Tick)
	}
	slices.SortStableFunc(r.inputs, func(a, b event) int { return a.tick - b.tick })
	slices.SortStableFunc(r.checks, func(a, b assertion) int { return a.tick - b.tick })
	if len(s.Checks) != 0 && len(r.inputs) > 0 && r.inputs[len(r.inputs)-1].tick > r.End {
		return nil, fmt.Errorf("input after the last check at tick %d", r.End)
	}
	return r, nil
}

func (r *Run) add(st world.Store, g *graph, c Check) error {
	obj, _ := st.Lookup(g.id)
	start := len(r.checks)
	add := func(field string, value any) { r.checks = append(r.checks, assertion{c.Tick, g, field, value}) }
	for axis, v := range []*float32{c.X, c.Y, c.Z} {
		if v == nil {
			continue
		}
		if !st.Has(obj, world.TransformComponentID) {
			return fmt.Errorf("position needs world.transform")
		}
		add("xyz"[axis:axis+1], *v)
	}
	if c.Intensity != nil {
		if !st.Has(obj, gfx.SceneLightComponentID) {
			return fmt.Errorf("intensity needs gfx.light")
		}
		add("intensity", *c.Intensity)
	}
	if c.Flag != nil {
		add("flag", *c.Flag)
	}
	for i, list := range [][]int{c.Sent, c.Pending, c.Received} {
		if list == nil {
			continue
		}
		var mask uint32
		for _, ch := range list {
			bit := gameplay.Signal(ch)
			if bit == 0 || mask&bit != 0 {
				return fmt.Errorf("invalid or repeated channel %d", ch)
			}
			mask |= bit
		}
		add([]string{"sent", "pending", "received"}[i], mask)
	}
	if len(r.checks) == start {
		return fmt.Errorf("missing expected value")
	}
	return nil
}

func (r *Run) Done() bool { return r.Report.Ticks >= r.End }

// Step drives the same runner as live play. Only check ticks need traces.
// A mismatched expectation is recorded, so later checks still run.
func (r *Run) Step(st world.Store) error {
	return r.step(st, false)
}

// StepTraced advances one tick, including any checks, and returns the paths
// for every graph. The map is borrowed until the next step. Copy individual
// Trace values to keep them.
func (r *Run) StepTraced(st world.Store) (map[uuid.UUID]gameplay.Trace, error) {
	if err := r.step(st, true); err != nil {
		return nil, err
	}
	return r.runner.Traces, nil
}

func (r *Run) step(st world.Store, trace bool) error {
	if r.Done() {
		return fmt.Errorf("scenario already finished")
	}
	tick := r.Report.Ticks + 1
	for len(r.inputs) > 0 && r.inputs[0].tick == tick {
		in := r.inputs[0]
		r.inputs = r.inputs[1:]
		var err error
		if in.channel == 0 {
			err = gameplay.Trigger(st, in.id)
		} else {
			err = gameplay.TriggerSignal(st, in.id, in.channel)
		}
		if err != nil {
			return fmt.Errorf("tick %d: %w", tick, err)
		}
	}
	traces := r.runner.Traces
	if !trace && (len(r.checks) == 0 || r.checks[0].tick != tick) {
		r.runner.Traces = nil
	}
	err := r.runner.Step(st, uint64(tick))
	r.runner.Traces = traces
	if err != nil {
		return fmt.Errorf("tick %d: %w", tick, err)
	}
	st.Propagate()
	r.Report.Ticks = tick
	for len(r.checks) > 0 && r.checks[0].tick == tick {
		c := r.checks[0]
		r.checks = r.checks[1:]
		trace, ok := traces[c.g.id]
		if !ok {
			return fmt.Errorf("tick %d: graph %s disappeared", tick, c.g.name)
		}
		result := c.evaluate(st, trace)
		if result.OK {
			r.Report.Passed++
		} else {
			r.Report.Failed++
		}
		r.Report.Checks = append(r.Report.Checks, result)
	}
	return nil
}
