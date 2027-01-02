//go:build agentapi

package agentapi_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/trogonengine/trogon/authoring/agents/agentapi"
	"github.com/trogonengine/trogon/authoring/agents/plays"
	"github.com/trogonengine/trogon/foundation/core"
	"github.com/trogonengine/trogon/foundation/core/contracts/agent"
	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
)

// corridor is a game on a line: a wall at 10 hurts, and a menu opened with
// "menu" stops the walker. It pauses when its window loses the focus.
type corridor struct {
	core.BasePlugin
	controls *core.ActionMap
	log      agent.PlayLog
	wake     int // the tick on which it starts the clock, as a loading screen does
	corridorState
}

type corridorState struct {
	X, Taps, Ticks int
	Stride         int     // how far it goes in a tick
	Move, Look     float32 // where the sticks are
	Turned         float32
	Text           string
	Menu           bool
	Places         []map[string]int
}

func (*corridor) ID() string { return "test.corridor" }

func (g *corridor) Build(app *core.App) (err error) {
	g.controls, err = core.ParseActionMap([]byte(`{"move_axes": [0, 1], "look_axes": [2, 3], "contexts": [
		{"name": "play", "enabled": true, "bindings": [
			{"action": "right", "device": "keyboard", "code": 7},
			{"action": "left", "device": "gamepad", "code": 14},
			{"action": "menu", "device": "keyboard", "code": 41}]},
		{"name": "later", "enabled": false, "bindings": [{"action": "fly", "device": "keyboard", "code": 9}]}]}`))
	if err != nil {
		return err
	}
	g.Places = []map[string]int{{"at/end": 10}}
	app.SetResource(&agent.Playable{About: "Walk.", Controls: g.controls,
		Knobs: []agent.PlayKnob{{Name: "stride", Max: 4, Get: func() float64 { return float64(g.Stride) }, Set: func(v float64) { g.Stride = int(v) }}}, See: func() any { return g.corridorState }, Events: &g.log,
		Mark: func() (func() error, error) {
			if g.Menu {
				return nil, errors.New("a menu is open")
			}
			was := g.corridorState
			return func() error { g.corridorState = was; return nil }, nil
		}})
	return app.AddSystem(core.FixedUpdate, core.System{Name: "test.corridor", ReadsRes: core.Types(core.T[*core.InputSnapshot]()),
		Run: func(ctx *core.SystemCtx) {
			in := ctx.MustResource[*core.InputSnapshot]()
			a := g.controls.Step(in, core.InputCapture{})
			g.Ticks++
			if g.Ticks == g.wake {
				app.Clock().SetPaused(false)
			}
			g.Move, g.Look = a.MoveY, a.TurnY
			g.Turned += a.LookX
			for _, ev := range in.Events() {
				if ev.Kind == core.InputText {
					g.Text += string(rune(ev.X))
				}
			}
			if a.Pressed&g.controls.Action("menu") != 0 {
				g.Menu, g.Taps = !g.Menu, g.Taps+1
			}
			if g.Menu || !in.Focused() {
				return
			}
			if a.Down&g.controls.Action("right") != 0 {
				g.X += 1 + g.Stride
			}
			if a.Down&g.controls.Action("left") != 0 {
				g.X--
			}
			if g.X > 10 {
				g.X = 10
				g.log.Add(ctx.Time().Tick, "hit", "wall")
			}
		}})
}

type played struct {
	agent.PlayResult
	Seen corridorState
}

func (c *client) play(method string, params any) played {
	c.t.Helper()
	var r played
	c.ok(method, params, &r.PlayResult)
	if err := json.Unmarshal(r.State, &r.Seen); err != nil {
		c.t.Fatal(err)
	}
	return r
}

func steps(s ...agent.PlayStep) agent.PlayDoParams { return agent.PlayDoParams{Steps: s} }

func until(at, op, value string) *agent.PlayTest {
	return &agent.PlayTest{At: at, Op: op, Value: json.RawMessage(value)}
}

func TestPlayCostPerRequest(t *testing.T) {
	h := newHarness(t, agentapi.Config{}, &corridor{})
	c := h.session("a", tokenA)
	onApp(t, h, func() {
		h.app.MustResource[*agent.Playable]().Activity = func(a agent.PlayActivity) {
			if a.Cost != nil {
				*a.Cost = agent.PlayCost{FrameMS: float64(3 - a.Index), HeapBytes: uint64(a.Index)}
			}
		}
	})
	step := agent.PlayStep{Ticks: 1}
	r := c.play(agent.MethodPlayDo, steps(step, step))
	if r.Cost != (agent.PlayCost{FrameMS: 2, HeapBytes: 2}) {
		t.Fatal(r.Cost)
	}
	r = c.play(agent.MethodPlayDo, steps(step))
	if r.Cost != (agent.PlayCost{FrameMS: 2, HeapBytes: 1}) {
		t.Fatal(r.Cost)
	}
}

func TestPlay(t *testing.T) {
	h := newHarness(t, agentapi.Config{}, &corridor{})
	c := h.session("a", tokenA)

	r := c.play(agent.MethodPlayLook, map[string]any{})
	if r.About != "Walk." || r.TickRate != 60 || r.Tick != 0 || len(r.Actions) != 4 ||
		!slices.Contains(r.Actions, agent.PlayAction{Name: "left"}) || !slices.Contains(r.Actions, agent.PlayAction{Name: "fly", Off: true}) {
		t.Fatalf("look: %+v", r)
	}
	// Exact ticks, a test that ends a step, one that holds already, and a
	// button that stays down from one call to the next.
	r = c.play(agent.MethodPlayDo, steps(
		agent.PlayStep{Hold: []string{"right"}, Ticks: 3},
		agent.PlayStep{Hold: []string{"right"}, Ticks: 50, Until: until("/X", "ge", "7")},
		agent.PlayStep{Hold: []string{"left"}, Ticks: 50, Until: until("/Places/0/at~1end", "eq", "10")},
		agent.PlayStep{Hold: []string{"left"}, Ticks: 2}))
	if r.Ended != agent.PlayDone || r.Steps != 4 || r.Ran != 9 || r.Tick != 9 || r.Seen.X != 5 || !slices.Equal(r.Held, []string{"left"}) {
		t.Fatalf("do: %+v", r)
	}
	// Taps count one by one, even of a button that is held.
	r = c.play(agent.MethodPlayDo, steps(agent.PlayStep{Tap: []string{"menu"}}, agent.PlayStep{Tap: []string{"menu"}},
		agent.PlayStep{Hold: []string{"menu"}, Tap: []string{"menu"}}, agent.PlayStep{Hold: []string{"menu"}, Tap: []string{"menu"}}))
	if r.Seen.Taps != 4 || r.Ran != 8 || r.Seen.Menu {
		t.Fatalf("taps: %+v", r)
	}
	mark := c.play(agent.MethodPlayMark, map[string]any{}).Mark

	// An event stops the call, and is told once.
	p := steps(agent.PlayStep{Hold: []string{"right"}, Ticks: 100})
	p.Stop = []string{"hit"}
	r = c.play(agent.MethodPlayDo, p)
	if r.Ended != agent.PlayEnded || r.Note != "hit" || r.Ran != 6 || r.Steps != 0 || len(r.Events) != 1 || r.Events[0].Detail != "wall" || r.Events[0].Tick != r.Tick {
		t.Fatalf("stop: %+v", r)
	}
	if r = c.play(agent.MethodPlayLook, map[string]any{}); r.Events != nil {
		t.Errorf("told twice: %+v", r.Events)
	}
	// What never happens is said, and nothing after it is played.
	r = c.play(agent.MethodPlayDo, steps(agent.PlayStep{Ticks: 4, Until: until("/X", "lt", "0")}, agent.PlayStep{Tap: []string{"menu"}}))
	if r.Ended != agent.PlayUnmet || r.Note != "/X is 10" || r.Ran != 4 || r.Seen.Menu {
		t.Errorf("unmet: %+v", r)
	}
	if r = c.play(agent.MethodPlayDo, steps(agent.PlayStep{Until: until("/Y", "eq", "0")})); r.Note != "the state never had /Y" {
		t.Errorf("unmet: %+v", r)
	}
	if r = c.play(agent.MethodPlayBack, agent.PlayBackParams{Mark: mark}); r.Seen.X != 5 {
		t.Errorf("back: %+v", r)
	}

	c.fail(agent.MethodPlayBack, agent.PlayBackParams{Mark: "m9"}, core.CodeNotFound)
	c.fail(agent.MethodPlayDo, steps(), core.CodeInvalid)
	c.fail(agent.MethodPlayDo, steps(agent.PlayStep{Hold: []string{"jump"}}), core.CodeInvalid)
	c.fail(agent.MethodPlayDo, steps(agent.PlayStep{Hold: []string{"fly"}}), core.CodeInvalid)
	c.fail(agent.MethodPlayDo, steps(agent.PlayStep{Ticks: -1}), core.CodeInvalid)
	c.fail(agent.MethodPlayDo, steps(agent.PlayStep{Ticks: 40_000}), core.CodeQuota)
	for _, bad := range []*agent.PlayTest{until("X", "eq", "1"), until("/X", "is", "1"), until("/X", "lt", `"a"`)} {
		c.fail(agent.MethodPlayDo, steps(agent.PlayStep{Until: bad}), core.CodeInvalid)
	}
	c.fail(agent.MethodPlayLook, map[string]any{"picture": true}, core.CodeInvalid) // no renderer

	// One plays at a time. The other may look.
	other := h.session("b", tokenB)
	other.play(agent.MethodPlayLook, map[string]any{})
	other.fail(agent.MethodPlayDo, steps(agent.PlayStep{Ticks: 1}), core.CodeBusy)
	c.play(agent.MethodPlayRelease, map[string]any{})
	other.play(agent.MethodPlayDo, steps(agent.PlayStep{Ticks: 1}))

	reader := h.session("reader", tokenR)
	reader.play(agent.MethodPlayLook, map[string]any{})
	reader.fail(agent.MethodPlayDo, steps(agent.PlayStep{Ticks: 1}), core.CodeDenied)
	reader.fail(agent.MethodPlayLook, map[string]any{"picture": true}, core.CodeDenied)
}

// In a game that runs, time stops while the agent plays, a person's keys do
// nothing, and all comes back when it leaves without a word.
func TestPlayTakesTurnsWithThePerson(t *testing.T) {
	g := &corridor{}
	h := newFreeHarness(t, agentapi.Config{}, g)
	h.app.Input().Push(core.InputEvent{Kind: core.InputFocus, X: 0}) // the window is behind another one
	watch := h.session("b", tokenB)
	ticks := func() int { return watch.play(agent.MethodPlayLook, map[string]any{}).Seen.Ticks }
	runs := func() bool {
		for from, end := ticks(), time.Now().Add(10*time.Second); time.Now().Before(end); time.Sleep(5 * time.Millisecond) {
			if ticks() > from+2 {
				return true
			}
		}
		return false
	}
	if !runs() {
		t.Fatal("the game does not run")
	}
	c := h.session("a", tokenA)
	if r := c.play(agent.MethodPlayDo, steps(agent.PlayStep{Hold: []string{"right"}, Ticks: 3})); r.Seen.X != 3 {
		t.Fatalf("%+v", r)
	}
	from := ticks()
	h.app.Input().Push(core.InputEvent{Kind: core.InputPress, Device: core.DeviceKeyboard, Code: 41})
	time.Sleep(100 * time.Millisecond)
	if ticks() != from {
		t.Error("the game went on while the agent thought")
	}
	if r := c.play(agent.MethodPlayDo, steps(agent.PlayStep{Ticks: 3})); r.Seen.Menu || r.Seen.X != 3 {
		t.Errorf("the person's key came through: %+v", r)
	}
	c.close()
	if !runs() {
		t.Error("the game stands still after the agent left")
	}
}

// While an agent holds the game, no step of a workspace moves it, and a game
// is not taken in the middle of such a step.
func TestPlayHoldsAgainstSteps(t *testing.T) {
	h := newFreeHarness(t, agentapi.Config{Limits: agent.Limits{MaxPlayWorlds: 2}}, &corridor{})
	a, b := h.session("a", tokenA), h.session("b", tokenB)
	b.ok(agent.MethodWorldCreate, agent.CreateWorldParams{World: "ws:b"}, nil)
	a.ok(agent.MethodWorldCreate, agent.CreateWorldParams{World: "ws:a"}, nil)
	was := a.play(agent.MethodPlayDo, steps(agent.PlayStep{Hold: []string{"right"}, Ticks: 3}))
	until := agent.Predicate{Op: agent.PredExists, Entity: id(1)}
	b.fail(agent.MethodSimStep, agent.StepParams{World: "ws:b", Ticks: 5}, core.CodeBusy)
	b.fail(agent.MethodSimRunUntil, agent.RunUntilParams{World: "ws:b", MaxTicks: 5, Until: until}, core.CodeBusy)
	a.fail(agent.MethodSimStep, agent.StepParams{World: "ws:a", Ticks: 5}, core.CodeBusy)
	if now := a.play(agent.MethodPlayLook, map[string]any{}); now.Seen.X != was.Seen.X || now.Seen.Ticks != was.Seen.Ticks {
		t.Errorf("the held game went from %+v to %+v", was.Seen, now.Seen)
	}
	a.play(agent.MethodPlayRelease, map[string]any{})
	var r agent.SimResult
	b.ok(agent.MethodSimStep, agent.StepParams{World: "ws:b", Ticks: 5}, &r)
	if r.Tick != 5 {
		t.Errorf("after the release the workspace is at tick %d, want 5", r.Tick)
	}

	// A step that takes many frames goes on while another agent asks to play.
	h = newHarness(t, agentapi.Config{}, &corridor{}, slowTicks{})
	a, b = h.session("a", tokenA), h.session("b", tokenB)
	b.ok(agent.MethodWorldCreate, agent.CreateWorldParams{World: "ws:b"}, nil)
	stepped := make(chan agent.Response, 1)
	go func() { stepped <- b.call(agent.MethodSimStep, agent.StepParams{World: "ws:b", Ticks: 500}) }()
	for begun := false; !begun; {
		onApp(t, h, func() { begun = h.app.Clock().Tick() > 0 })
	}
	a.fail(agent.MethodPlayDo, steps(agent.PlayStep{Ticks: 1}), core.CodeBusy)
	if r := <-stepped; r.Error != nil {
		t.Errorf("the step: %v", r.Error)
	}
	a.play(agent.MethodPlayDo, steps(agent.PlayStep{Ticks: 1}))
}

// Nor does the input, the reset or the restore of a play world. The player may
// still do these, and a run with a jump of the clock in it cannot be saved.
func TestPlayHoldsAgainstSimCalls(t *testing.T) {
	h := newHarness(t, agentapi.Config{PlaysDir: t.TempDir(), Limits: agent.Limits{MaxPlayWorlds: 2}}, &corridor{})
	a, b := h.session("a", tokenA), h.session("b", tokenB)
	b.ok(agent.MethodWorldCreate, agent.CreateWorldParams{World: "pie"}, nil)
	b.ok(agent.MethodSimStep, agent.StepParams{World: "pie", Ticks: 2}, nil)
	var snap agent.SimResult
	b.ok(agent.MethodSimSnapshot, agent.SnapshotParams{World: "pie"}, &snap)
	was := a.play(agent.MethodPlayDo, steps(agent.PlayStep{Ticks: 3}))

	press := agent.InjectParams{World: "pie", Events: []agent.InputEvent{{Kind: "press", Device: "keyboard", Code: 41}}}
	b.fail(agent.MethodSimInjectInput, press, core.CodeBusy)
	b.fail(agent.MethodSimReset, agent.ResetParams{World: "pie"}, core.CodeBusy)
	b.fail(agent.MethodSimRestore, agent.RestoreParams{World: "pie", Snapshot: snap.Snapshot}, core.CodeBusy)
	now := a.play(agent.MethodPlayDo, steps(agent.PlayStep{Ticks: 1}))
	if now.Tick != was.Tick+1 || now.Seen.Taps != 0 {
		t.Errorf("the held game went from %+v to %+v", was, now)
	}
	expect := agent.PlaySaveParams{Name: "run", Replace: true, Expect: []agent.PlayTest{*until("/Taps", "eq", "0")}}
	a.ok(agent.MethodPlaySave, expect, nil)

	// A workspace that has its own ticks and input is nobody else's business.
	b.ok(agent.MethodWorldCreate, agent.CreateWorldParams{World: "ws:b"}, nil)
	own := press
	own.World = "ws:b"
	b.ok(agent.MethodSimInjectInput, own, nil)
	b.ok(agent.MethodSimReset, agent.ResetParams{World: "ws:b"}, nil)

	a.play(agent.MethodPlayRelease, map[string]any{})
	b.ok(agent.MethodSimReset, agent.ResetParams{World: "pie"}, nil)
	a.play(agent.MethodPlayDo, steps(agent.PlayStep{Ticks: 1}))
	a.fail(agent.MethodPlaySave, expect, core.CodeConflict)
}

// The ticks of a step before sim.reset do not keep an agent from playing.
func TestPlayAfterReset(t *testing.T) {
	h := newHarness(t, agentapi.Config{}, &corridor{}, slowTicks{})
	c := h.session("a", tokenA)
	c.ok(agent.MethodWorldCreate, agent.CreateWorldParams{World: "pie"}, nil)
	c.ok(agent.MethodSimStep, agent.StepParams{World: "pie", Ticks: 300}, nil)
	c.ok(agent.MethodSimReset, agent.ResetParams{World: "pie"}, nil)
	onApp(t, h, func() { h.app.Clock().RequestTicks(300) }) // as a host does that steps its own game
	c.play(agent.MethodPlayDo, steps(agent.PlayStep{Ticks: 1}))
}

// slowTicks makes a frame of many ticks take long.
type slowTicks struct{ core.BasePlugin }

func (slowTicks) ID() string { return "test.slow" }

func (slowTicks) Build(app *core.App) error {
	return app.AddSystem(core.FixedUpdate, core.System{Name: "test.slow", Run: func(*core.SystemCtx) { time.Sleep(time.Millisecond) }})
}

// What the person presses while the agent thinks does not act after it either.
func TestPlayIgnoresThePerson(t *testing.T) {
	g := &corridor{}
	h := newFreeHarness(t, agentapi.Config{}, g)
	c := h.session("a", tokenA)
	c.play(agent.MethodPlayDo, steps(agent.PlayStep{Ticks: 1}))
	h.app.Input().Push(core.InputEvent{Kind: core.InputPress, Code: 41})
	h.app.Input().Push(core.InputEvent{Kind: core.InputRelease, Code: 41})
	c.play(agent.MethodPlayRelease, map[string]any{})
	var from, now uint64
	onApp(t, h, func() { from = h.app.Clock().Tick() })
	for end := time.Now().Add(10 * time.Second); now < from+2; time.Sleep(5 * time.Millisecond) {
		onApp(t, h, func() { now = h.app.Clock().Tick() })
		if time.Now().After(end) {
			t.Fatal("the game stands still")
		}
	}
	onApp(t, h, func() {
		if g.Taps != 0 || g.Menu {
			t.Errorf("a key from the agent's turn acted after it: %+v", g.corridorState)
		}
	})
}

func TestPlayHoldsTheClock(t *testing.T) {
	h := newFreeHarness(t, agentapi.Config{}, &corridor{wake: 1})
	c := h.session("a", tokenA)
	c.play(agent.MethodPlayMark, map[string]any{})
	from := c.play(agent.MethodPlayDo, steps(agent.PlayStep{Ticks: 3}))
	time.Sleep(100 * time.Millisecond)
	if now := c.play(agent.MethodPlayLook, map[string]any{}); now.Tick != from.Tick {
		t.Errorf("%d ticks went by", now.Tick-from.Tick)
	}
	c.play(agent.MethodPlayRelease, map[string]any{})
	for end := time.Now().Add(10 * time.Second); c.play(agent.MethodPlayLook, map[string]any{}).Tick < from.Tick+3; time.Sleep(5 * time.Millisecond) {
		if time.Now().After(end) {
			t.Fatal("the game stands still")
		}
	}
}

// Steps may ask for more ticks than a call can run, since most of them end
// early. A call that uses up its ticks says so.
func TestPlayBudget(t *testing.T) {
	c := newHarness(t, agentapi.Config{Limits: agent.Limits{MaxStepTicks: 20}}, &corridor{}).session("a", tokenA)
	soon := agent.PlayStep{Ticks: 20, Hold: []string{"right"}, Until: until("/X", "ge", "1")}
	if r := c.play(agent.MethodPlayDo, steps(soon, soon, soon, agent.PlayStep{Ticks: 15}, agent.PlayStep{Ticks: 15})); r.Ended != agent.PlayTime || r.Ran != 20 || r.Steps != 4 {
		t.Errorf("%+v", r)
	}
	var r agent.PlayTryResult
	wait := agent.PlayPlan{Steps: []agent.PlayStep{{Ticks: 15}}}
	if c.ok(agent.MethodPlayTry, agent.PlayTryParams{Plans: []agent.PlayPlan{wait, wait, wait}}, &r); len(r.Tried) != 1 {
		t.Errorf("%d plans in the ticks of one", len(r.Tried))
	}
}

func TestPlayPace(t *testing.T) {
	h := newHarness(t, agentapi.Config{PlayPace: true}, &corridor{})
	start := time.Now()
	h.session("a", tokenA).play(agent.MethodPlayDo, steps(agent.PlayStep{Ticks: 31}))
	if d := time.Since(start); d < 480*time.Millisecond {
		t.Errorf("31 ticks took %v: nobody can follow that", d)
	}
}

func TestPlayOtherControls(t *testing.T) {
	c := newHarness(t, agentapi.Config{}, &corridor{}).session("a", tokenA)
	r := c.play(agent.MethodPlayDo, steps(agent.PlayStep{Move: &[2]float32{0, 1}, Look: &[2]float32{0, .5}, Turn: &[2]float32{2, 0}, Text: "Zoë", Ticks: 3}))
	if s := r.Seen; s.Move != 1 || s.Look != .5 || s.Turned != 6 || s.Text != "Zoë" {
		t.Errorf("%+v", s)
	}
	if r = c.play(agent.MethodPlayDo, steps(agent.PlayStep{})); r.Seen.Move != 0 || r.Seen.Look != 0 || r.Seen.Turned != 6 {
		t.Errorf("the sticks stay: %+v", r.Seen)
	}
	for _, bad := range []agent.PlayStep{{Move: &[2]float32{0, 2}}, {Point: &[2]float32{0, 2}}, {Point: &[2]float32{.5, .5}, Tap: []string{"mouse.left"}}} {
		c.fail(agent.MethodPlayDo, steps(bad), core.CodeInvalid) // the last has no picture to point at
	}
	c.fail(agent.MethodPlayDo, map[string]any{"steps": []any{map[string]any{}}, "film": 5}, core.CodeInvalid) // no renderer

	var some agent.PlayResult
	c.ok(agent.MethodPlayLook, map[string]any{"see": []string{"/Turned", "/Places/0", "/none"}}, &some)
	if string(some.State) != `{"/Places/0":{"at/end":10},"/Turned":6}` {
		t.Errorf("see: %s", some.State)
	}
	c.fail(agent.MethodPlayLook, map[string]any{"see": []string{"Turned"}}, core.CodeInvalid)
}

// A plan with another number is compared like any other, leaves nothing
// behind, and a saved run remembers what was set.
func TestPlayTune(t *testing.T) {
	dir := t.TempDir()
	c := newHarness(t, agentapi.Config{PlaysDir: dir}, &corridor{}).session("a", tokenA)
	stride := func(v float64) agent.PlayStep {
		return agent.PlayStep{Tune: map[string]float64{"stride": v}, Hold: []string{"right"}, Ticks: 3}
	}
	var r agent.PlayTryResult
	c.ok(agent.MethodPlayTry, agent.PlayTryParams{See: []string{"/X"}, Plans: []agent.PlayPlan{
		{Steps: []agent.PlayStep{stride(0)}}, {Steps: []agent.PlayStep{stride(2)}}, {Steps: []agent.PlayStep{{Hold: []string{"right"}, Ticks: 3}}}}}, &r)
	for i, want := range []string{`{"/X":3}`, `{"/X":9}`, `{"/X":3}`} {
		if string(r.Tried[i].State) != want {
			t.Errorf("plan %d: %s, want %s", i, r.Tried[i].State, want)
		}
	}
	mark := c.play(agent.MethodPlayMark, map[string]any{}).Mark
	c.play(agent.MethodPlayDo, steps(stride(1)))
	if k := c.play(agent.MethodPlayLook, map[string]any{}).Knobs; len(k) != 1 || k[0] != (agent.PlayKnobValue{Name: "stride", Value: 1, Max: 4}) {
		t.Errorf("knobs %+v", k)
	}
	c.play(agent.MethodPlayBack, agent.PlayBackParams{Mark: mark})
	if k := c.play(agent.MethodPlayLook, map[string]any{}).Knobs; k[0].Value != 0 {
		t.Errorf("after the return %+v", k)
	}
	for _, bad := range []map[string]float64{{"stride": 5}, {"speed": 1}} {
		c.fail(agent.MethodPlayDo, steps(agent.PlayStep{Tune: bad}), core.CodeInvalid)
	}

	c.play(agent.MethodPlayDo, steps(stride(2)))
	var saved agent.PlaySaveResult
	c.ok(agent.MethodPlaySave, agent.PlaySaveParams{Name: "fast", Expect: []agent.PlayTest{*until("/X", "eq", "9")}}, &saved)
	rec, err := plays.Load(saved.Path)
	if err != nil {
		t.Fatal(err)
	}
	app := core.NewApp(&corridor{})
	if err := errors.Join(app.Start(), rec.Play(app), app.Shutdown()); err != nil {
		t.Error(err)
	}
}

func TestPlayTry(t *testing.T) {
	c := newHarness(t, agentapi.Config{}, &corridor{}).session("a", tokenA)
	start := c.play(agent.MethodPlayDo, steps(agent.PlayStep{Hold: []string{"right"}, Ticks: 5}))
	right := agent.PlayStep{Hold: []string{"right"}, Ticks: 20}
	var r agent.PlayTryResult
	c.ok(agent.MethodPlayTry, agent.PlayTryParams{See: []string{"/X"}, Plans: []agent.PlayPlan{
		{Steps: []agent.PlayStep{{Hold: []string{"left"}, Ticks: 4}}},
		{Steps: []agent.PlayStep{right}, Stop: []string{"hit"}},
		{Steps: []agent.PlayStep{{Ticks: 3, Until: until("/X", "eq", "0")}}},
	}}, &r)
	if len(r.Tried) != 3 {
		t.Fatalf("%+v", r)
	}
	for i, want := range []string{`done 1 4 {"/X":1} 0`, `event 0 6 {"/X":10} 1`, `unmet 0 3 {"/X":5} 0`} {
		if v := r.Tried[i]; fmt.Sprintf("%s %d %d %s %d", v.Ended, v.Steps, v.Ran, v.State, len(v.Events)) != want {
			t.Errorf("plan %d: %+v, want %s", i, v, want)
		}
	}
	now := c.play(agent.MethodPlayLook, map[string]any{})
	if now.Seen.X != start.Seen.X || now.Seen.Ticks != start.Seen.Ticks+1 || now.Events != nil || now.Held != nil || now.Tick != r.Tick {
		t.Errorf("did not come back: %+v", now)
	}
	c.fail(agent.MethodPlayTry, agent.PlayTryParams{}, core.CodeInvalid)
	c.fail(agent.MethodPlayTry, agent.PlayTryParams{Plans: []agent.PlayPlan{{Steps: []agent.PlayStep{{Hold: []string{"jump"}}}}}}, core.CodeInvalid)
	c.play(agent.MethodPlayDo, steps(agent.PlayStep{Tap: []string{"menu"}}))
	c.fail(agent.MethodPlayTry, agent.PlayTryParams{Plans: []agent.PlayPlan{{Steps: []agent.PlayStep{{}}}}}, core.CodeConflict)
}

// What an agent did, with what it took back left out, plays again in a new
// game without the agent, and fails when the game no longer goes that way.
func TestPlaySave(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "plays")
	h := newHarness(t, agentapi.Config{PlaysDir: dir}, &corridor{})
	c := h.session("a", tokenA)
	c.play(agent.MethodPlayDo, steps(agent.PlayStep{Hold: []string{"right"}, Ticks: 9, Until: until("/X", "eq", "3")}, agent.PlayStep{Tap: []string{"menu"}}, agent.PlayStep{Tap: []string{"menu"}}))
	mark := c.play(agent.MethodPlayMark, map[string]any{}).Mark
	wrong := steps(agent.PlayStep{Hold: []string{"right"}, Ticks: 50})
	wrong.Stop = []string{"hit"}
	c.play(agent.MethodPlayDo, wrong)
	c.play(agent.MethodPlayBack, agent.PlayBackParams{Mark: mark})
	c.ok(agent.MethodPlayTry, agent.PlayTryParams{Plans: []agent.PlayPlan{{Steps: wrong.Steps}}}, &agent.PlayTryResult{})
	// This one stops in the middle of a step.
	last := steps(agent.PlayStep{Hold: []string{"right"}, Ticks: 2}, agent.PlayStep{Hold: []string{"left"}, Ticks: 4, Until: until("/X", "eq", "-9")})
	end := c.play(agent.MethodPlayDo, last).Seen

	expect := []agent.PlayTest{*until("/X", "eq", fmt.Sprint(end.X)), *until("/Taps", "eq", "2")}
	c.fail(agent.MethodPlaySave, agent.PlaySaveParams{Name: "run"}, core.CodeInvalid)
	c.fail(agent.MethodPlaySave, agent.PlaySaveParams{Name: "../run", Expect: expect}, core.CodeInvalid)
	c.fail(agent.MethodPlaySave, agent.PlaySaveParams{Name: "run", Expect: []agent.PlayTest{*until("/X", "eq", "77")}}, core.CodeInvalid)
	var saved agent.PlaySaveResult
	c.ok(agent.MethodPlaySave, agent.PlaySaveParams{Name: "run", Expect: expect}, &saved)
	c.fail(agent.MethodPlaySave, agent.PlaySaveParams{Name: "run", Expect: expect}, core.CodeConflict)
	c.ok(agent.MethodPlaySave, agent.PlaySaveParams{Name: "run", Expect: expect, Replace: true}, &saved)

	rec, err := plays.Load(saved.Path)
	if err != nil {
		t.Fatal(err)
	}
	again := func(rec plays.Recording) (*corridor, error) {
		g := &corridor{}
		app := core.NewApp(g)
		if err := app.Start(); err != nil {
			t.Fatal(err)
		}
		err := rec.Play(app)
		if err := app.Shutdown(); err != nil {
			t.Error(err)
		}
		return g, err
	}
	g, err := again(rec)
	if err != nil || g.X != end.X || g.Ticks != end.Ticks {
		t.Errorf("played again: %+v, %v; want %+v", g.corridorState, err, end)
	}
	if rec.Steps[0].Until == nil {
		t.Error("the step does not wait for its place")
	}
	rec.Steps[0].Hold = nil
	if _, err := again(rec); err == nil || !strings.Contains(err.Error(), "step 0") {
		t.Errorf("a run that waits in vain: %v", err)
	}

	// The keys of a person are not in the run.
	c.play(agent.MethodPlayRelease, map[string]any{})
	h = newFreeHarness(t, agentapi.Config{PlaysDir: dir}, &corridor{})
	h.app.Input().Push(core.InputEvent{Kind: core.InputPress, Device: core.DeviceKeyboard, Code: 7})
	c = h.session("a", tokenA)
	for c.play(agent.MethodPlayLook, map[string]any{}).Seen.X == 0 {
		time.Sleep(time.Millisecond)
	}
	c.fail(agent.MethodPlaySave, agent.PlaySaveParams{Name: "mine", Expect: []agent.PlayTest{*until("/X", "gt", "0")}}, core.CodeConflict)
	c = newHarness(t, agentapi.Config{}, &corridor{}).session("a", tokenA)
	c.fail(agent.MethodPlaySave, agent.PlaySaveParams{Name: "run", Expect: expect}, core.CodeNotFound)
}

// screenPlugin shows a picture of a size.
type screenPlugin struct {
	core.BasePlugin
	w, h uint32
}

func (screenPlugin) ID() string { return "test.screen" }

func (s screenPlugin) Init(app *core.App) error {
	p := &gfx.Packets{}
	p.Back().Views = []gfx.View{{Width: s.w, Height: s.h}}
	p.Publish()
	app.SetResource(p)
	return nil
}

// A call that cannot answer is refused before it plays, since the agent will
// send it again.
func TestPlayRefusesBeforeItPlays(t *testing.T) {
	c := newHarness(t, agentapi.Config{}, &corridor{}).session("a", tokenA)
	right := steps(agent.PlayStep{Hold: []string{"right"}, Ticks: 3})
	picture, film := right, right
	picture.Picture, film.Film = true, 1
	for _, p := range []agent.PlayDoParams{picture, film} {
		c.fail(agent.MethodPlayDo, p, core.CodeInvalid) // no renderer
		if r := c.play(agent.MethodPlayLook, map[string]any{}); r.Seen.Ticks != 0 {
			t.Errorf("the refused call played %d ticks", r.Seen.Ticks)
		}
	}

	c = newHarness(t, agentapi.Config{}, &corridor{corridorState: corridorState{Text: strings.Repeat("a", 256<<10)}}).session("a", tokenA)
	c.fail(agent.MethodPlayDo, right, core.CodeQuota) // the state is too big
	right.See = []string{"/Ticks", "/X"}
	if r := c.play(agent.MethodPlayDo, right); string(r.State) != `{"/Ticks":3,"/X":3}` {
		t.Errorf("the refused call played too: %s", r.State)
	}
}

// A host can draw a game view without giving the bridge its renderer.
type corridorView struct {
	corridor
	source   image.Point
	captures int
}

func (v *corridorView) Build(app *core.App) error {
	if err := v.corridor.Build(app); err != nil {
		return err
	}
	g, _ := app.Resource[*agent.Playable]()
	g.View = v
	return nil
}
func (v *corridorView) Size() image.Point { return v.source }
func (v *corridorView) Capture(size image.Point) (*image.RGBA, error) {
	v.captures++
	switch v.captures {
	case 1:
		return nil, nil // warming up
	case 3:
		size.X++ // incorrect response on the next call
	}
	return image.NewRGBA(image.Rectangle{Max: size}), nil
}

func TestPlayHostView(t *testing.T) {
	h := newHarness(t, agentapi.Config{Limits: agent.Limits{MaxCaptureWidth: 100, MaxCaptureHeight: 80}}, &corridorView{source: image.Pt(200, 400)})
	look := agent.PlayLookParams{Picture: true, Width: 100}
	h.session("reader", tokenR).fail(agent.MethodPlayLook, look, core.CodeDenied)
	c := h.session("a", tokenA)
	c.fail(agent.MethodPlayLook, agent.PlayLookParams{Picture: true, Width: 101}, core.CodeQuota)
	do := steps(agent.PlayStep{Hold: []string{"right"}, Ticks: 3})
	do.Picture, do.Width = true, 100
	if r := c.play(agent.MethodPlayDo, do); r.Seen.Ticks != 3 || r.Width != 40 || r.Height != 80 || len(r.PNG) == 0 || r.NoPicture != "" {
		t.Fatalf("retry should only repeat capture: %+v", r)
	}
	if r := c.play(agent.MethodPlayDo, do); r.Seen.Ticks != 6 || r.PNG != nil || !strings.Contains(r.NoPicture, "size") {
		t.Fatalf("mismatched image: %+v", r)
	}
	invalid := newHarness(t, agentapi.Config{}, &corridorView{source: image.Pt(0, 400)}).session("a", tokenA)
	if r := invalid.play(agent.MethodPlayLook, look); r.PNG != nil || !strings.Contains(r.NoPicture, "size") {
		t.Fatalf("invalid source: %+v", r)
	}
}

// Once the steps are played the answer tells of them, also without a picture.
func TestPlayPictureQuota(t *testing.T) {
	const pixels = 64 * 36
	start := func(perSecond float64, text int, w uint32) *client {
		return newHarness(t, agentapi.Config{Limits: agent.Limits{MaxResponseBytes: 9000, CapturePixels: agent.Rate{PerSecond: perSecond, Burst: pixels}}},
			&corridor{corridorState: corridorState{Text: strings.Repeat("a", text)}}, rendererPlugin{r: &fakeRenderer{}}, screenPlugin{w: w, h: 36}).session("a", tokenA)
	}
	do := steps(agent.PlayStep{Hold: []string{"right"}, Ticks: 6})
	do.Picture = true
	film := do
	film.Picture, film.Film = false, 2

	// The quota refills soon: the call waits for it.
	c := start(20*pixels, 0, 64)
	for i := range 3 {
		if r := c.play(agent.MethodPlayDo, do); r.Seen.Ticks != 6*(i+1) || len(r.PNG) == 0 || r.NoPicture != "" {
			t.Fatalf("call %d: %+v", i, r)
		}
	}
	if r := c.play(agent.MethodPlayDo, film); len(r.Film) != 3 || len(r.PNG) == 0 || r.NoPicture != "" {
		t.Errorf("film: %+v", r)
	}

	// It does not refill in time.
	c = start(1, 0, 64)
	if r := c.play(agent.MethodPlayDo, film); r.Ended != agent.PlayDone || r.Seen.Ticks != 6 || !slices.Equal(r.Film, []uint64{2}) || len(r.PNG) == 0 || !strings.Contains(r.NoPicture, "capture pixels") {
		t.Errorf("film: %+v", r)
	}
	if r := c.play(agent.MethodPlayDo, do); r.Ended != agent.PlayDone || r.Seen.X != 10 || len(r.Events) == 0 || r.PNG != nil || !strings.Contains(r.NoPicture, "capture pixels") {
		t.Errorf("picture: %+v", r)
	}
	if r := c.play(agent.MethodPlayLook, map[string]any{"picture": true}); r.PNG != nil || r.NoPicture == "" {
		t.Errorf("look: %+v", r)
	}

	// The picture is too large for the answer, or cannot be drawn.
	if r := start(20*pixels, 8000, 64).play(agent.MethodPlayDo, do); r.Seen.Ticks != 6 || r.PNG != nil || !strings.Contains(r.NoPicture, "width") {
		t.Errorf("large picture: %+v", r)
	}
	if r := start(20*pixels, 0, 0).play(agent.MethodPlayDo, do); r.Seen.Ticks != 6 || r.PNG != nil || !strings.Contains(r.NoPicture, "no size") {
		t.Errorf("no size: %+v", r)
	}
}

// The game sees the real focus of its window again once the agent has left.
func TestPlayGivesTheFocusBack(t *testing.T) {
	h := newFreeHarness(t, agentapi.Config{}, &corridor{})
	focused := func() (f bool) {
		t.Helper()
		var from uint64
		for end := time.Now().Add(10 * time.Second); time.Now().Before(end); time.Sleep(time.Millisecond) {
			var now uint64
			if err := h.app.Do(context.Background(), func() error {
				if now = h.app.Clock().Tick(); h.app.Clock().Paused() {
					now, from = 0, 0
				}
				f = h.app.Input().Snapshot().Focused()
				return nil
			}); err != nil {
				t.Fatal(err)
			}
			if from == 0 {
				from = now
			} else if now > from+2 {
				return f
			}
		}
		t.Fatal("the game does not run")
		return f
	}
	focus := func(x float32) { h.app.Input().Push(core.InputEvent{Kind: core.InputFocus, X: x}) }
	one := steps(agent.PlayStep{Hold: []string{"right"}, Ticks: 1})

	focus(0) // the person is at the agent's terminal
	c := h.session("a", tokenA)
	if r := c.play(agent.MethodPlayDo, one); r.Seen.X != 1 {
		t.Errorf("a game in the background does not play: %+v", r)
	}
	c.play(agent.MethodPlayRelease, map[string]any{})
	if focused() {
		t.Error("the window was behind all the time")
	}
	focus(1)
	c.play(agent.MethodPlayDo, one)
	focus(0) // the person leaves while the agent plays
	c.play(agent.MethodPlayDo, one)
	c.close()
	if focused() {
		t.Error("the window lost the focus meanwhile")
	}
}

// The person may turn the view before the agent comes. The run has that too.
func TestPlaySaveKeepsTheMouse(t *testing.T) {
	dir := t.TempDir()
	h := newFreeHarness(t, agentapi.Config{PlaysDir: dir}, &corridor{})
	c := h.session("a", tokenA)
	turn := func(by, to float32) {
		t.Helper()
		h.app.Input().Push(core.InputEvent{Kind: core.InputMotion, X: by})
		for end := time.Now().Add(10 * time.Second); c.play(agent.MethodPlayLook, map[string]any{}).Seen.Turned != to; time.Sleep(time.Millisecond) {
			if time.Now().After(end) {
				t.Fatal("the mouse does nothing")
			}
		}
	}
	turn(5, 5)
	turn(-1.5, 3.5)
	c.play(agent.MethodPlayDo, steps(agent.PlayStep{Hold: []string{"right"}, Ticks: 3}))
	// The game does not turn by this, so the run must not either.
	h.app.Input().Push(core.InputEvent{Kind: core.InputMotion, X: 40})
	c.play(agent.MethodPlayRelease, map[string]any{})
	turn(2, 5.5)
	end := c.play(agent.MethodPlayDo, steps(agent.PlayStep{Hold: []string{"right"}, Ticks: 2})).Seen

	var saved agent.PlaySaveResult
	c.ok(agent.MethodPlaySave, agent.PlaySaveParams{Name: "looked", Expect: []agent.PlayTest{*until("/Turned", "eq", "5.5"), *until("/X", "eq", "5"), *until("/Ticks", "eq", fmt.Sprint(end.Ticks))}}, &saved)
	rec, err := plays.Load(saved.Path)
	if err != nil {
		t.Fatal(err)
	}
	app := core.NewApp(&corridor{})
	if err := errors.Join(app.Start(), rec.Play(app), app.Shutdown()); err != nil {
		t.Error(err)
	}
}

// A game that pauses behind another window does so in the saved run too, also
// when it was there before the agent came. The sticks work again after that.
func TestPlaySaveKeepsTheFocus(t *testing.T) {
	h := newFreeHarness(t, agentapi.Config{PlaysDir: t.TempDir()}, &drifter{})
	c := h.session("a", tokenA)
	var s struct{ Awake, Asleep, Went int }
	call := func(method string, params any) {
		t.Helper()
		var r agent.PlayResult
		c.ok(method, params, &r)
		if err := json.Unmarshal(r.State, &s); err != nil {
			t.Fatal(err)
		}
	}
	sleep := func() {
		t.Helper()
		for from, end := s.Asleep, time.Now().Add(10*time.Second); s.Asleep < from+3; time.Sleep(time.Millisecond) {
			if call(agent.MethodPlayLook, map[string]any{}); time.Now().After(end) {
				t.Fatal("the game does not pause")
			}
		}
	}
	h.app.Input().Push(core.InputEvent{Kind: core.InputFocus, X: 0}) // the person is at the agent's terminal
	sleep()
	walk := steps(agent.PlayStep{Move: &[2]float32{0, 1}, Ticks: 3})
	call(agent.MethodPlayDo, walk)
	call(agent.MethodPlayRelease, map[string]any{})
	sleep()
	call(agent.MethodPlayDo, walk)
	// Behind another window for a moment, which the agent takes back.
	var m agent.PlayResult
	c.ok(agent.MethodPlayMark, map[string]any{}, &m)
	call(agent.MethodPlayDo, steps(agent.PlayStep{Away: true, Ticks: 2}))
	call(agent.MethodPlayBack, agent.PlayBackParams{Mark: m.Mark})
	call(agent.MethodPlayDo, walk)
	if s.Went != 9 {
		t.Errorf("it went %d steps, want 9", s.Went)
	}

	var saved agent.PlaySaveResult
	c.ok(agent.MethodPlaySave, agent.PlaySaveParams{Name: "away", Expect: []agent.PlayTest{*until("/Awake", "eq", fmt.Sprint(s.Awake)), *until("/Asleep", "eq", fmt.Sprint(s.Asleep)), *until("/Went", "eq", "9")}}, &saved)
	rec, err := plays.Load(saved.Path)
	if err != nil {
		t.Fatal(err)
	}
	app := core.NewApp(&drifter{})
	if err := errors.Join(app.Start(), rec.Play(app), app.Shutdown()); err != nil {
		t.Error(err)
	}
}

// drifter walks with the stick and sleeps while its window has no focus.
type drifter struct {
	core.BasePlugin
	state struct{ Awake, Asleep, Went int }
}

func (*drifter) ID() string { return "test.drifter" }

func (g *drifter) Build(app *core.App) error {
	controls, err := core.ParseActionMap([]byte(`{"move_axes": [0, 1], "contexts": [{"name": "play", "enabled": true}]}`))
	if err != nil {
		return err
	}
	app.SetResource(&agent.Playable{About: "Drift.", Controls: controls, See: func() any { return g.state },
		Mark: func() (func() error, error) {
			was := g.state
			return func() error { g.state = was; return nil }, nil
		}})
	return app.AddSystem(core.FixedUpdate, core.System{Name: "test.drifter", ReadsRes: core.Types(core.T[*core.InputSnapshot]()),
		Run: func(ctx *core.SystemCtx) {
			in := ctx.MustResource[*core.InputSnapshot]()
			a := controls.Step(in, core.InputCapture{})
			if !in.Focused() {
				g.state.Asleep++
				return
			}
			g.state.Awake++
			if a.MoveY > 0 {
				g.state.Went++
			}
		}})
}

// The game comes back from a try even if the host ends the session or takes
// its rights meanwhile.
func TestPlayTryComesBack(t *testing.T) {
	for name, stop := range map[string]func(*agentapi.Plugin) error{
		"kick":      func(p *agentapi.Plugin) error { return p.Kick(1) },
		"read only": func(p *agentapi.Plugin) error { p.SetReadOnly(true); return nil },
	} {
		t.Run(name, func(t *testing.T) {
			h := newHarness(t, agentapi.Config{}, &corridor{})
			c := h.session("a", tokenA)
			c.play(agent.MethodPlayDo, steps(agent.PlayStep{Hold: []string{"right"}, Ticks: 2}))
			watch := h.session("b", tokenB)
			done := make(chan agent.Response)
			go func() {
				done <- c.call(agent.MethodPlayTry, agent.PlayTryParams{Plans: []agent.PlayPlan{{Steps: []agent.PlayStep{{Hold: []string{"right"}, Ticks: 36_000}}}}})
			}()
			for watch.play(agent.MethodPlayLook, map[string]any{}).Seen.X < 10 {
				time.Sleep(time.Millisecond)
			}
			if err := stop(h.p); err != nil {
				t.Fatal(err)
			}
			if r := <-done; r.Error == nil {
				t.Error("the try went on")
			}
			if now := watch.play(agent.MethodPlayLook, map[string]any{}).Seen; now.X != 2 {
				t.Errorf("the game was at 2 before the try and stays at %d", now.X)
			}
			h.p.SetReadOnly(false)
			if name == "kick" { // the controls are free again
				watch.play(agent.MethodPlayDo, steps(agent.PlayStep{Ticks: 1}))
			}
		})
	}
}

func TestNothingToPlay(t *testing.T) {
	c := newHarness(t, agentapi.Config{}).session("a", tokenA)
	c.fail(agent.MethodPlayLook, map[string]any{}, core.CodeNotFound)
	c.fail(agent.MethodPlayDo, steps(agent.PlayStep{Ticks: 1}), core.CodeNotFound)
	c.fail(agent.MethodPlayRelease, map[string]any{}, core.CodeNotFound)
}

// Input that an agent injects into a play world keeps the person's keyboard
// out only while the agent and the world are there.
func TestInjectGivesTheKeyboardBack(t *testing.T) {
	h := newHarness(t, agentapi.Config{}, &corridor{})
	press := agent.InjectParams{World: "pie", Events: []agent.InputEvent{{Kind: "press", Device: "keyboard", Code: 41}}}
	check := func(when string, want core.SourceMask) {
		t.Helper()
		onApp(t, h, func() {
			if got := h.app.Input().Accepted(); got != want {
				t.Errorf("%s: the game takes input from %v, want %v", when, got, want)
			}
		})
	}
	agentOnly := core.Sources(core.SourceAgent)
	a, b := h.session("a", tokenA), h.session("b", tokenB)
	a.ok(agent.MethodWorldCreate, agent.CreateWorldParams{World: "pie"}, nil)
	a.ok(agent.MethodSimInjectInput, press, nil)
	check("after an injection", agentOnly)
	a.ok(agent.MethodWorldDestroy, agent.WorldParams{World: "pie"}, nil)
	check("without the world", core.AllSources)

	b.ok(agent.MethodWorldCreate, agent.CreateWorldParams{World: "pie"}, nil)
	a.ok(agent.MethodSimInjectInput, press, nil)
	b.ok(agent.MethodSimInjectInput, press, nil)
	a.ok(agent.MethodSessionClose, map[string]any{}, nil)
	check("while the other agent stays", agentOnly)

	// The game that another agent plays stays its own until it lets go.
	c := h.session("a", tokenA)
	c.play(agent.MethodPlayDo, steps(agent.PlayStep{Ticks: 1}))
	b.ok(agent.MethodSessionClose, map[string]any{}, nil)
	check("while an agent plays", agentOnly)
	c.play(agent.MethodPlayRelease, map[string]any{})
	check("after the last agent", core.AllSources)
}
