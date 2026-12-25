//go:build agentapi

package agentapi_test

import (
	"encoding/json"
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/trogonengine/trogon/agents/agentapi"
	"github.com/trogonengine/trogon/core"
	"github.com/trogonengine/trogon/core/contracts/agent"
)

// corridor is a game on a line: a wall at 10 hurts, and a menu opened with
// "menu" stops the walker. It pauses when its window loses the focus.
type corridor struct {
	core.BasePlugin
	controls *core.ActionMap
	log      agent.PlayLog
	corridorState
}

type corridorState struct {
	X, Taps, Ticks int
	Menu           bool
	Places         []map[string]int
}

func (*corridor) ID() string { return "test.corridor" }

func (g *corridor) Build(app *core.App) (err error) {
	g.controls, err = core.ParseActionMap([]byte(`{"contexts": [
		{"name": "play", "enabled": true, "bindings": [
			{"action": "right", "device": "keyboard", "code": 7},
			{"action": "left", "device": "gamepad", "code": 14},
			{"action": "menu", "device": "keyboard", "code": 41}]},
		{"name": "later", "enabled": false, "bindings": [{"action": "fly", "device": "keyboard", "code": 9}]}]}`))
	if err != nil {
		return err
	}
	g.Places = []map[string]int{{"at/end": 10}}
	app.SetResource(&agent.Playable{About: "Walk.", Controls: g.controls, See: func() any { return g.corridorState }, Events: &g.log,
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
			if a.Pressed&g.controls.Action("menu") != 0 {
				g.Menu, g.Taps = !g.Menu, g.Taps+1
			}
			if g.Menu || !in.Focused() {
				return
			}
			if a.Down&g.controls.Action("right") != 0 {
				g.X++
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
	c.fail(agent.MethodPlayDo, steps(agent.PlayStep{Ticks: 30_000}, agent.PlayStep{Ticks: 30_000}), core.CodeQuota)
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

func TestPlayPace(t *testing.T) {
	h := newHarness(t, agentapi.Config{PlayPace: true}, &corridor{})
	start := time.Now()
	h.session("a", tokenA).play(agent.MethodPlayDo, steps(agent.PlayStep{Ticks: 31}))
	if d := time.Since(start); d < 480*time.Millisecond {
		t.Errorf("31 ticks took %v: nobody can follow that", d)
	}
}

func TestNothingToPlay(t *testing.T) {
	c := newHarness(t, agentapi.Config{}).session("a", tokenA)
	c.fail(agent.MethodPlayLook, map[string]any{}, core.CodeNotFound)
	c.fail(agent.MethodPlayDo, steps(agent.PlayStep{Ticks: 1}), core.CodeNotFound)
	c.fail(agent.MethodPlayRelease, map[string]any{}, core.CodeNotFound)
}
