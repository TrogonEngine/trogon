package studio

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"math"
	"reflect"
	"strings"

	"github.com/trogonengine/trogon/core/contracts/physics"
	"github.com/trogonengine/trogon/core/contracts/world"
	"github.com/trogonengine/trogon/editor/map2d"
	"github.com/trogonengine/trogon/playtest"
)

// AgentStep is one input in a private simulation, with an optional check.
type AgentStep struct {
	Action string `json:"action"`
	Ticks  int    `json:"ticks"`
	Expect string `json:"expect,omitempty"`
}

type AgentTest struct {
	Steps []AgentStep `json:"steps"`
}

func (t *AgentTest) key() string {
	b, _ := json.Marshal(t.Steps)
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
	// Check the entire trace before the first tick, including on a local rerun.
	if err := testCatalog(g.play.Store(), g.flat).check(r.Test.Steps); err != nil {
		return err
	}
	if err := g.playSteps(r, bottom); err != nil {
		return err
	}
	r.Goal = g.goal
	if len(r.Findings) == 0 {
		return nil
	}
	if err := g.start(); err != nil {
		return err
	}
	again := AgentReport{Test: r.Test, Player: r.Player}
	if err := g.playSteps(&again, bottom); err != nil {
		return err
	}
	for i := range r.Findings {
		f := &r.Findings[i]
		f.Unstable = i >= len(again.Findings) || !reflect.DeepEqual(*f, again.Findings[i])
	}
	return nil
}

func (g *agentGame) playSteps(r *AgentReport, bottom float64) error {
	var inputs []playtest.Hold
	fell := false
	for i, s := range r.Test.Steps {
		start := g.Position()
		inputs = append(inputs, playtest.Hold{Input: s.Action})
		for range s.Ticks {
			before := g.Position()
			r.Ticks++
			inputs[i].Ticks++
			if err := g.Step(s.Action); err != nil {
				if g.ctx.Err() != nil {
					return g.ctx.Err()
				}
				r.add(playtest.Finding{Kind: playtest.Crash, Detail: err.Error(), Place: before, Inputs: inputs, Count: 1}, g.sources[err.Error()])
				return nil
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
				return fmt.Errorf("unsupported test check %q", o.Expect)
			}
		}
		r.Observations = append(r.Observations, o)
		if !o.Passed {
			r.add(playtest.Finding{Kind: agentExpectation, Detail: fmt.Sprintf("Step %d expected %s after %s for %d ticks.", i+1, o.Expect, s.Action, s.Ticks), Place: pos, Inputs: inputs, Count: 1}, nil)
			return nil
		}
	}
	return nil
}
