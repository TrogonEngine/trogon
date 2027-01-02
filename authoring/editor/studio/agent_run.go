package studio

import (
	"context"
	"errors"
	"fmt"
	"math"
	"slices"
	"uuid"

	"github.com/trogonengine/trogon/authoring/editor/design/map2d"
	"github.com/trogonengine/trogon/authoring/editor/workspace/project"
	"github.com/trogonengine/trogon/content/mods/scripting"
	"github.com/trogonengine/trogon/foundation/core"
	"github.com/trogonengine/trogon/foundation/core/contracts/physics"
	"github.com/trogonengine/trogon/foundation/core/contracts/world"
	"github.com/trogonengine/trogon/foundation/core/gameplay"
	"github.com/trogonengine/trogon/foundation/core/store"
	"github.com/trogonengine/trogon/graphics/render/scene/scenerender"
	"github.com/trogonengine/trogon/testing/playtest"
	"github.com/trogonengine/trogon/testing/playtest/scenario"
)

// AgentTicks is the default exploration budget for each seed.
const AgentTicks = 7200

// AgentSource points to a controller in the saved project.
type AgentSource struct {
	File   string `json:"file"`
	Line   int    `json:"line,omitempty"`
	Column int    `json:"column,omitempty"`
}

func agentSource(file string, err error) *AgentSource {
	if file == "" {
		return nil
	}
	s := &AgentSource{File: file}
	if loc, ok := errors.AsType[*scripting.SourceError](err); ok {
		s.Line, s.Column = loc.Line, loc.Column
	}
	return s
}

// AgentGoal holds the shortest route the agent found to a 2D goal.
type AgentGoal struct {
	Tick   int             `json:"tick"`
	Inputs []playtest.Hold `json:"inputs"`
}

// AgentFinding distinguishes simulation failures from routes to inspect.
// Tick is the replay length for saved runs or the preview tick for live runs.
type AgentFinding struct {
	playtest.Finding
	Source      *AgentSource `json:"source,omitempty"`
	Severity    string       `json:"severity"`
	Tick        int          `json:"tick,omitempty"`
	Step        int          `json:"step,omitempty"`
	Preexisting bool         `json:"preexisting,omitempty"`
}

// AgentReport describes a saved or live playtest. Saved inputs replay from
// spawn. A live report instead references the actual ticks of the preview.
type AgentReport struct {
	trace        []byte
	Cost         *scenario.Cost     `json:"cost,omitempty"`
	SavedTest    string             `json:"saved_test,omitempty"`
	Scene        string             `json:"scene"`
	Mode         string             `json:"mode"`
	Player       string             `json:"player,omitempty"`
	Ticks        int                `json:"ticks"`
	Cells        int                `json:"cells"`
	Seeds        []uint64           `json:"seeds,omitempty"`
	Budget       int                `json:"ticks_per_seed,omitempty"`
	Goal         *AgentGoal         `json:"goal,omitempty"`
	Source       *AgentSource       `json:"source,omitempty"`
	Error        string             `json:"error,omitempty"`
	Failures     int                `json:"failures"`
	Live         *LiveTrace         `json:"live,omitempty"`
	Test         *AgentTest         `json:"test,omitempty"`
	Observations []AgentObservation `json:"observations,omitempty"`
	Findings     []AgentFinding     `json:"findings"`
}

func (r *AgentReport) add(f playtest.Finding, source *AgentSource) {
	a := AgentFinding{Finding: f, Source: source, Severity: "review"}
	if r.Test != nil {
		// playSteps records one hold per step, even when adjacent
		// steps use the same action or a fault cuts the last hold short.
		a.Step = len(f.Inputs)
	}
	for _, h := range f.Inputs {
		a.Tick += h.Ticks
	}
	if f.Kind == playtest.Crash || f.Kind == agentExpectation || (f.Kind == playtest.Stuck && !f.Unstable) {
		a.Severity = "failure"
		r.Failures++
	}
	r.Findings = append(r.Findings, a)
}

// PlaytestScene runs the Studio simulation without a window, a provider
// account, or access to the editor's live document. The exploration budget
// is per seed. Scenes without a character get a continuous idle run.
func PlaytestScene(ctx context.Context, root, scene, mode string, budget int) (AgentReport, error) {
	return playtestScene(ctx, root, scene, mode, budget, nil)
}

func playtestScene(ctx context.Context, root, scene, mode string, budget int, test *AgentTest) (AgentReport, error) {
	s := NewPlaySession(root, scene, mode)
	return s.run(ctx, budget, test, false)
}

func (s *PlaySession) run(ctx context.Context, budget int, test *AgentTest, inspect bool) (rep AgentReport, err error) {
	root, scene, mode := s.root, s.scene, s.mode
	rep = AgentReport{Scene: scene, Test: test, Mode: mode, Budget: budget, Findings: []AgentFinding{}}
	defer func() {
		if err != nil {
			rep.Error = err.Error()
			if load, ok := errors.AsType[*project.ScriptLoadError](err); ok {
				rep.Source = agentSource(load.File, load)
			}
		}
	}()
	if mode != "2d" && mode != "3d" {
		return rep, errors.New("choose 2d or 3d")
	}
	if budget < 1 || budget > 36000 {
		return rep, errors.New("choose 1 to 36000 ticks per seed")
	}
	if err = ctx.Err(); err != nil {
		return rep, err
	}
	g := &agentGame{ctx: ctx, recordTrace: s.recordTrace, flat: mode == "2d", sources: make(map[string]*AgentSource)}
	g.app = newAgentApp()
	if err = g.app.Start(); err != nil {
		return rep, err
	}
	defer func() { err = errors.Join(err, g.stop(), g.app.Shutdown()) }()
	if s.saved == nil {
		s.saved, err = project.ReadSaved(g.app, root, scene)
		if err != nil {
			return rep, err
		}
	}
	g.saved = s.saved
	if err = g.start(); err != nil {
		return rep, err
	}
	// One worker owns the private app. Explorer resets it between attempts
	// and replays each finding against the exact same loaded scene.
	x := playtest.Explorer{New: func() playtest.Game { return g }, Workers: 1, Steps: budget, Seeds: []uint64{1, 7, 42}, Hold: 35, Still: 60, Trap: 1200}
	st := g.play.Store()
	if g.player != (uuid.UUID{}) {
		rep.Player = nameOf(st, g.player)
		x.Bottom = g.Position()[1] - 8
		if g.flat {
			m, readErr := map2d.Read(st)
			if readErr != nil {
				return rep, readErr
			}
			x.Bottom = float64(m.Floor() - map2d.FallDepth)
			if len(m.Goals) > 0 {
				b := m.Goals[0]
				x.Areas = []playtest.Area{{Name: "Goal", Exit: true, Min: playtest.Vec{float64(b.MinX), float64(b.MinY), 0}, Max: playtest.Vec{float64(b.MaxX), float64(b.MaxY), 0}}}
			}
			x.Inputs = []string{"left", "right", "jump", "left+jump", "right+jump", "drop", "idle"}
		} else {
			x.Inputs = []string{"forward", "back", "left", "right", "jump", "forward+jump", "left+jump", "right+jump", "idle"}
		}
	}
	if inspect {
		s.state = inspectAgent(g, scene, mode, rep.Player)
		return rep, nil
	}
	if test != nil {
		rep.Budget = 0
		err = g.runTest(&rep, x.Bottom)
		return rep, err
	}
	// A continuous run also catches delayed script faults that short
	// exploratory bursts can miss. Stop on a fault common to every restart.
	idle := budget
	if g.player != (uuid.UUID{}) {
		idle = min(180, budget)
	}
	for i := 1; i <= idle; i++ {
		if err = ctx.Err(); err != nil {
			return rep, err
		}
		before := g.Position()
		rep.Ticks++
		if fault := g.Step("idle"); fault != nil {
			if err = ctx.Err(); err != nil {
				return rep, err
			}
			f := playtest.Finding{Kind: playtest.Crash, Detail: fault.Error(), Place: before, Count: 1, Inputs: []playtest.Hold{{Input: "idle", Ticks: i}}}
			if err = g.start(); err != nil {
				return rep, err
			}
			f.Unstable = true
			for j := 1; j <= i; j++ {
				if err = ctx.Err(); err != nil {
					return rep, err
				}
				if again := g.Step("idle"); again != nil {
					f.Unstable = j != i || again.Error() != f.Detail
					break
				}
			}
			rep.add(f, g.sources[f.Detail])
			return rep, nil
		}
		if g.ReachedArea("Goal") {
			break
		}
	}
	if g.player == (uuid.UUID{}) {
		return rep, nil
	}
	rep.Seeds = x.Seeds
	out, err := x.Explore(ctx)
	if err != nil {
		return rep, err
	}
	rep.Ticks += out.Steps
	rep.Cells = out.Cells
	rep.Goal = g.goal
	for _, f := range out.Findings {
		if f.Kind == playtest.Unreached && rep.Goal != nil {
			continue
		}
		rep.add(f, g.sources[f.Detail])
	}
	return rep, nil
}

func newAgentApp() *core.App {
	return core.NewApp(store.NewPlugin(), map2d.Plugin{}, agentTypes{}, scripting.NewPlugin())
}

type agentTypes struct{ core.BasePlugin }

func (agentTypes) ID() string                  { return "studio.playtest" }
func (agentTypes) Requires() []core.Capability { return []core.Capability{world.Capability} }
func (agentTypes) Build(a *core.App) error {
	if err := registerParts(a); err != nil {
		return err
	}
	if err := gameplay.Register(a); err != nil {
		return err
	}
	return scenerender.RegisterComponents(a)
}

type agentGame struct {
	recordTrace bool
	ctx         context.Context
	app         *core.App
	saved       *project.Saved
	flat        bool
	player      uuid.UUID
	play        *project.Preview
	run         *map2d.Run
	sim         *sim3D
	yaw         float32
	sources     map[string]*AgentSource
	inputs      []playtest.Hold
	goal        *AgentGoal
}

func (g *agentGame) stop() error {
	var err error
	if g.play != nil {
		err = g.play.Stop()
		g.play = nil
	}
	if g.sim != nil {
		err = errors.Join(err, g.sim.app.Shutdown())
		g.sim = nil
	}
	return err
}

func (g *agentGame) start() error {
	if err := g.stop(); err != nil {
		return err
	}
	if err := g.ctx.Err(); err != nil {
		return err
	}
	w, err := g.saved.Play(g.app)
	if err != nil {
		return err
	}
	g.play = &project.Preview{World: w, Graphs: new(gameplay.Runner), Scripts: w.MustResource[*scripting.Bindings]()}
	st := g.play.Store()
	st.Propagate()
	g.inputs = g.inputs[:0]
	g.player, g.run, g.yaw = uuid.UUID{}, nil, 0
	bodies := false
	for i := range st.Len() {
		h := st.At(i)
		if g.player == (uuid.UUID{}) && st.Has(h, physics.CharacterBodyComponentID) {
			g.player = st.ID(h)
			pose, ok := world.WorldTransform(st, h)
			if !ok {
				return errors.New("player needs a transform")
			}
			f := pose.Rotation.Rotate(vec{0, 0, -1})
			if f[0] != 0 || f[2] != 0 {
				g.yaw = float32(math.Atan2(float64(-f[0]), float64(-f[2])))
			}
		}
		bodies = bodies || st.Has(h, physics.RigidBodyComponentID)
	}
	if g.flat {
		if g.player != (uuid.UUID{}) {
			g.run = map2d.NewRun(nil)
		}
	} else if bodies || g.player != (uuid.UUID{}) {
		g.sim, err = newSim3D(nil, nil)
		if err != nil {
			return err
		}
		g.sim.player = g.player
	}
	return nil
}

// Explorer guards Reset and returns a failed restart as a setup error.
func (g *agentGame) Reset() {
	if err := g.start(); err != nil {
		panic(err)
	}
}
func (g *agentGame) ReachedArea(name string) bool {
	return name == "Goal" && g.run != nil && g.run.Done() && g.run.Result().Reached
}
func (g *agentGame) Position() playtest.Vec {
	pos, _ := playerPosition(g.play.Store(), g.player)
	return pos
}

func playerPosition(st world.Store, player uuid.UUID) (playtest.Vec, bool) {
	obj, ok := st.Lookup(player)
	if !ok {
		return playtest.Vec{}, false
	}
	pose, ok := world.WorldTransform(st, obj)
	return playtest.Vec{float64(pose.Position[0]), float64(pose.Position[1]), float64(pose.Position[2])}, ok
}
func (g *agentGame) OnGround() bool {
	st := g.play.Store()
	obj, ok := st.Lookup(g.player)
	if !ok {
		return false
	}
	b, ok := st.Get(obj, physics.CharacterBodyComponentID).(*physics.CharacterBody)
	return ok && b.OnFloor
}
func (g *agentGame) Key() string {
	p := g.Position()
	return fmt.Sprintf("%.0f/%.0f/%.0f/%t/%t", math.Floor(p[0]), math.Floor(p[1]), math.Floor(p[2]), g.OnGround(), g.ReachedArea("Goal"))
}
func (g *agentGame) Hash() uint64 { return g.play.World.StateHash() }

var agent2DKeys = map[string]map2d.Input{
	"left":       map2d.Left,
	"right":      map2d.Right,
	"jump":       map2d.Jump,
	"left+jump":  map2d.Left | map2d.Jump,
	"right+jump": map2d.Right | map2d.Jump,
	"drop":       map2d.Drop,
}

var agent3DKeys = map[string]uint8{
	"forward":      walkAhead,
	"back":         walkBack,
	"left":         walkLeft,
	"right":        walkRight,
	"jump":         walkJump,
	"forward+jump": walkAhead | walkJump,
	"left+jump":    walkLeft | walkJump,
	"right+jump":   walkRight | walkJump,
}

func (g *agentGame) Step(input string) error {
	return g.stepWith(input, agent2DKeys[input], agent3DKeys[input])
}

func (g *agentGame) stepWith(input string, buttons map2d.Input, keys uint8) (err error) {
	defer func() {
		if v := recover(); v != nil {
			err = fmt.Errorf("simulation panic: %v", v)
		}
	}()
	if err = g.ctx.Err(); err != nil {
		return err
	}
	st := g.play.Store()
	if g.run != nil {
		if err = g.run.StepInput(st, g.play.Tick+1, buttons); err != nil {
			return err
		}
	} else if g.sim != nil {
		g.sim.keys = keys
		if err = g.sim.step(st, g.yaw, false); err != nil {
			return err
		}
		if g.sim.why != "" {
			return errors.New(g.sim.why)
		}
	}
	if err = g.play.Step(); err != nil {
		return err
	}
	if g.play.ScriptFault != nil {
		for id, fault := range g.play.Scripts.NewFaults {
			file := ""
			if h, ok := st.Lookup(id); ok {
				if link, ok := st.Get(h, gameplay.ScriptComponentID).(*gameplay.Script); ok {
					file = link.File.String()
				}
			}
			err := fmt.Errorf("%s: %s: %w", nameOf(st, id), file, fault)
			g.sources[err.Error()] = agentSource(file, fault)
			return err
		}
		return g.play.ScriptFault
	}
	if g.run != nil && (g.goal == nil || int(g.play.Tick) < g.goal.Tick) {
		if n := len(g.inputs); n > 0 && g.inputs[n-1].Input == input {
			g.inputs[n-1].Ticks++
		} else {
			g.inputs = append(g.inputs, playtest.Hold{Input: input, Ticks: 1})
		}
		if g.ReachedArea("Goal") {
			g.goal = &AgentGoal{Tick: int(g.play.Tick), Inputs: slices.Clone(g.inputs)}
		}
	}
	return nil
}
