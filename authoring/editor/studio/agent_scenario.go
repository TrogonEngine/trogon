package studio

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"math"
	"reflect"
	"strings"

	"github.com/trogonengine/trogon/authoring/editor/design/map2d"
	"github.com/trogonengine/trogon/authoring/editor/internal/runtimeplay"
	"github.com/trogonengine/trogon/foundation/core"
	"github.com/trogonengine/trogon/foundation/core/contracts/physics"
	"github.com/trogonengine/trogon/foundation/core/contracts/world"
	"github.com/trogonengine/trogon/testing/playtest"
	"github.com/trogonengine/trogon/testing/playtest/scenario"
)

// AgentStep is one input in a private simulation, with an optional check.
type AgentStep = scenario.Step

type AgentTest scenario.Plan

const (
	MaxScenarioSteps = scenario.MaxSteps
	MaxScenarioTicks = scenario.MaxTicks
)

// Scenario starts from spawn and never moves the interactive player.
func (s *PlaySession) Scenario(ctx context.Context, steps []AgentStep, repeat int) (AgentReport, error) {
	return s.RunPlan(ctx, scenario.Plan{Steps: steps, Repeat: repeat}, false)
}

// RunPlan pins the selected scene, validates all repetitions before playing,
// and commits the report only on completion. A baseline is opt-in because
// hashing every tick changes CPU cost.
func (s *PlaySession) RunPlan(ctx context.Context, plan scenario.Plan, record bool) (AgentReport, error) {
	expanded, err := plan.Expand()
	if err == nil && (plan.Mode != "" && plan.Mode != s.mode || plan.Scene != "" && plan.Scene != s.scene) {
		err = fmt.Errorf("scenario does not target %s in %s", s.scene, s.mode)
	}
	if err == nil && record && (len(plan.Trace) > 0 || plan.Budget != (scenario.Budget{})) {
		err = fmt.Errorf("record a trace from a scenario without a trace or performance budget")
	}
	if err != nil {
		return AgentReport{Scene: s.scene, Mode: s.mode, Error: err.Error()}, err
	}
	expanded.Scene, expanded.Mode = s.scene, s.mode
	if record {
		// Include JSON indentation and the actual scene name. A trace adds
		// eight bytes per tick, encoded as one base64 string.
		var ticks int
		for _, step := range expanded.Steps {
			ticks += step.Ticks
		}
		probe := expanded
		probe.Trace = []byte{0}
		data, err := json.MarshalIndent(probe, "", "  ")
		if err != nil {
			return AgentReport{}, err
		}
		if len(data)-base64.StdEncoding.EncodedLen(1)+base64.StdEncoding.EncodedLen(8*ticks) > scenario.MaxBytes {
			return AgentReport{}, fmt.Errorf("recorded regression would exceed 1 MiB, shorten the scenario or omit -playtest-record")
		}
	}
	test := (*AgentTest)(&expanded)
	trial := NewPlaySession(s.root, s.scene, s.mode)
	trial.saved = s.saved
	trial.recordTrace = record
	r, err := trial.run(ctx, AgentTicks, test, false)
	if err != nil {
		return r, err
	}
	if err := ctx.Err(); err != nil {
		return r, err
	}
	if record && r.Failures == 0 {
		r.Test.Trace = r.trace
	}
	r.trace = nil
	s.saved, s.last = trial.saved, &r
	return r, nil
}

func (t *AgentTest) key() string {
	b, _ := json.Marshal(t)
	return fmt.Sprintf("%x", sha256.Sum256(b))
}

type AgentControls struct {
	Actions  map[string]string `json:"actions"`
	Checks   map[string]string `json:"checks"`
	MaxSteps int               `json:"max_steps"`
	MaxTicks int               `json:"max_ticks"`
}

func (c AgentControls) check(steps []AgentStep) error {
	if len(steps) == 0 || len(steps) > c.MaxSteps {
		return fmt.Errorf("expected 1 to %d steps per session", c.MaxSteps)
	}
	left := c.MaxTicks
	for i, s := range steps {
		if _, ok := c.Actions[s.Action]; !ok {
			return fmt.Errorf("step %d has an unknown input", i+1)
		}
		if s.Ticks < 1 || s.Ticks > left {
			return fmt.Errorf("step %d exceeds the remaining budget of %d ticks or has no duration", i+1, left)
		}
		if _, ok := c.Checks[s.Expect]; s.Expect != "" && !ok {
			return fmt.Errorf("step %d has an unsupported check", i+1)
		}
		left -= s.Ticks
	}
	return nil
}

type AgentObservation struct {
	Step     int          `json:"step"`
	Action   string       `json:"action"`
	Tick     int          `json:"tick"`
	Position playtest.Vec `json:"position"`
	Grounded bool         `json:"grounded"`
	Expect   string       `json:"expect,omitempty"`
	Passed   bool         `json:"passed"`
}

const agentExpectation playtest.Kind = "expectation"

func testCatalog(st world.Store, flat bool) AgentControls {
	view := "3D"
	if flat {
		view = "2D"
	}
	c := AgentControls{MaxSteps: 64, MaxTicks: 3600,
		Actions: map[string]string{"idle": view + " simulation at 60 ticks per second. Wait with no buttons pressed."},
		Checks:  map[string]string{"running": "Simulation and controllers ran without an error."},
	}
	for i := range st.Len() {
		h := st.At(i)
		if !st.Has(h, physics.CharacterBodyComponentID) {
			continue
		}
		m := map2d.GetMovement(st, h)
		hold := func(name string) {
			summary := "Hold " + strings.ReplaceAll(name, "+", " and ") + "."
			if name == "drop" {
				summary = "Drop through a one-way platform."
			}
			if name == "jump" {
				summary = fmt.Sprintf("Hold jump. Speed %.2f m/s, jump %.2f m/s, gravity %.2f m/s².", m.Speed, m.JumpSpeed, m.Gravity)
			}
			c.Actions[name] = summary
		}
		if flat {
			for name := range agent2DKeys {
				hold(name)
			}
			if level, err := map2d.Read(st); err == nil && len(level.Goals) > 0 {
				b := level.Goals[0]
				c.Checks["goal"] = fmt.Sprintf("Touch any goal. Start XY (%.2f, %.2f), first goal centre (%.2f, %.2f) metres.", level.Feet[0], level.Feet[1], (b.MinX+b.MaxX)/2, (b.MinY+b.MaxY)/2)
			}
		} else {
			for name := range agent3DKeys {
				hold(name)
			}
		}
		c.Checks["grounded"] = "The player is standing on the ground at the end of the step."
		c.Checks["moved"] = "The player moved horizontally at least 0.1 m from the start of this step."
		c.Checks["safe"] = "The player has never dropped below the fall threshold during this run."
		break
	}
	return c
}

func (g *agentGame) runTest(r *AgentReport, bottom float64) error {
	// Interactive requests are limited separately by Step. Check the full
	// expanded trace before tick one, including on a local rerun.
	controls := testCatalog(g.play.Store(), g.flat)
	checks, err := scenario.Plan(*r.Test).Conditions()
	if err != nil {
		return err
	}
	for name := range checks {
		controls.Checks[name] = name
	}
	if n := len(r.Test.Trace); n != 0 {
		size := 0
		for _, step := range r.Test.Steps {
			size += step.Ticks
		}
		if size > scenario.MaxTicks || size*8 != n {
			return fmt.Errorf("invalid trace size")
		}
	}
	controls.MaxSteps, controls.MaxTicks = MaxScenarioSteps, MaxScenarioTicks
	if err := controls.check(r.Test.Steps); err != nil {
		return err
	}
	if err := g.playSteps(r, bottom, checks); err != nil {
		return err
	}
	r.Goal = g.goal
	if len(r.Findings) == 0 {
		return nil
	}
	if err := g.start(); err != nil {
		return err
	}
	again := AgentReport{Test: r.Test, Player: r.Player, Scene: r.Scene, Mode: r.Mode}
	if err := g.playSteps(&again, bottom, checks); err != nil {
		return err
	}
	for i := range r.Findings {
		f := &r.Findings[i]
		f.Unstable = i >= len(again.Findings) || !reflect.DeepEqual(*f, again.Findings[i])
	}
	return nil
}

func (g *agentGame) playSteps(r *AgentReport, bottom float64, checks map[string]*scenario.Test) error {
	var inputs []playtest.Hold
	var timer scenarioTimer
	budget := r.Test.Budget
	if budget != (scenario.Budget{}) {
		r.Cost = &scenario.Cost{}
	}
	fell := false
	for i, s := range r.Test.Steps {
		start := g.Position()
		inputs = append(inputs, playtest.Hold{Input: s.Action})
		for range s.Ticks {
			before := g.Position()
			if budget.FrameMS > 0 {
				timer.start()
			}
			r.Ticks++
			inputs[i].Ticks++
			if err := g.Step(s.Action); err != nil {
				if g.ctx.Err() != nil {
					return g.ctx.Err()
				}
				r.add(playtest.Finding{Kind: playtest.Crash, Detail: err.Error(), Place: before, Inputs: inputs, Count: 1}, g.sources[err.Error()])
				return nil
			}
			if r.Cost != nil {
				if budget.FrameMS > 0 {
					ms, err := timer.elapsedMS()
					if err != nil {
						return err
					}
					r.Cost.FrameMS = max(r.Cost.FrameMS, ms)
				}
				if budget.HeapBytes > 0 && (r.Ticks%60 == 0 || inputs[i].Ticks == 1 || inputs[i].Ticks == s.Ticks) {
					r.Cost.HeapBytes = max(r.Cost.HeapBytes, runtimeplay.ReadProcessUsage().HeapBytes)
				}
				if why := r.Cost.Exceeded(budget); why != "" {
					r.add(playtest.Finding{Kind: agentExpectation, Detail: why, Place: g.Position(), Inputs: inputs, Count: 1}, nil)
					return nil
				}
			}
			if g.recordTrace || len(r.Test.Trace) != 0 {
				h := core.NewStateHasher(g.Hash())
				if g.play.Scripts != nil {
					h.Uint64(g.play.Scripts.StateDigest())
				}
				if g.run != nil {
					hash := g.run.Result().Hash
					h.String(string(hash[:]))
				}
				digest := h.Sum64()
				if g.recordTrace {
					r.trace = binary.LittleEndian.AppendUint64(r.trace, digest)
				}
				if len(r.Test.Trace) > 0 && binary.LittleEndian.Uint64(r.Test.Trace[(r.Ticks-1)*8:]) != digest {
					r.add(playtest.Finding{Kind: agentExpectation, Detail: "state diverged from the recorded trace", Place: g.Position(), Inputs: inputs, Count: 1}, nil)
					return nil
				}
			}
			if !fell && r.Player != "" && g.Position()[1] < bottom {
				fell = true
				r.add(playtest.Finding{Kind: playtest.Fell, Place: g.Position(), Inputs: append([]playtest.Hold(nil), inputs...), Count: 1}, nil)
			}
		}
		pos := g.Position()
		o := AgentObservation{Step: i + 1, Action: s.Action, Tick: r.Ticks, Position: pos, Grounded: g.OnGround(), Passed: true}
		if s.Expect != "" {
			o.Expect = s.Expect
			switch o.Expect {
			case "running": // a step fault would already have ended the test
			case "grounded":
				o.Passed = o.Grounded
			case "safe":
				o.Passed = !fell
			case "goal":
				o.Passed = g.ReachedArea("Goal")
			case "moved":
				o.Passed = math.Hypot(pos[0]-start[0], pos[2]-start[2]) >= 0.1
			default:
				state := runtimeplay.Observe(g.play.Store(), g.player, g.play.Scripts)
				state.Tick, state.Mode, state.Scene = uint64(r.Ticks), r.Mode, r.Scene
				state.Fell, state.Goal, state.Grounded = fell, g.ReachedArea("Goal"), o.Grounded
				raw, err := json.Marshal(state)
				if err != nil {
					return err
				}
				var value any
				if err = json.Unmarshal(raw, &value); err != nil {
					return err
				}
				o.Passed = checks[o.Expect].Holds(value)
			}
		}
		r.Observations = append(r.Observations, o)
		if !o.Passed {
			detail := fmt.Sprintf("Step %d expected %s after %s for %d ticks.", i+1, o.Expect, s.Action, s.Ticks)
			if test := checks[o.Expect]; test != nil {
				detail += " " + test.Unmet()
			}
			r.add(playtest.Finding{Kind: agentExpectation, Detail: detail, Place: pos, Inputs: inputs, Count: 1}, nil)
			return nil
		}
	}
	return nil
}
