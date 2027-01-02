//go:build agentapi

package agentapi_test

import (
	"encoding/json"
	"errors"
	"fmt"
	"testing"

	"github.com/trogonengine/trogon/authoring/agents/agentapi"
	"github.com/trogonengine/trogon/authoring/agents/plays"
	"github.com/trogonengine/trogon/foundation/core"
	"github.com/trogonengine/trogon/foundation/core/contracts/agent"
)

// bow is drawn while fire is held and shoots when it is let go. It remembers
// where the pointer was at the last click.
type bow struct {
	core.BasePlugin
	controls *core.ActionMap
	bowState
}

type bowState struct {
	Drawn         bool
	Shots, Clicks int
	Aim           float32
	ClickX        float32
}

func (*bow) ID() string { return "test.bow" }

func (g *bow) Build(app *core.App) (err error) {
	g.controls, err = core.ParseActionMap([]byte(`{"look_axes": [2, 3], "contexts": [{"name": "play", "enabled": true, "bindings": [
		{"action": "fire", "device": "keyboard", "code": 7}, {"action": "click", "device": "mouse", "code": 0}]}]}`))
	if err != nil {
		return err
	}
	app.SetResource(&agent.Playable{About: "Shoot.", Controls: g.controls, See: func() any { return g.bowState },
		Mark: func() (func() error, error) {
			was := g.bowState
			return func() error { g.bowState = was; return nil }, nil
		}})
	return app.AddSystem(core.FixedUpdate, core.System{Name: "test.bow", ReadsRes: core.Types(core.T[*core.InputSnapshot]()),
		Run: func(ctx *core.SystemCtx) {
			in := ctx.MustResource[*core.InputSnapshot]()
			a := g.controls.Step(in, core.InputCapture{})
			g.Aim = a.TurnX
			fire := g.controls.Action("fire")
			switch {
			case a.Pressed&fire != 0:
				g.Drawn = true
			case a.Released&fire != 0 && g.Drawn:
				g.Drawn, g.Shots = false, g.Shots+1
			}
			if a.Pressed&g.controls.Action("click") != 0 {
				g.Clicks++
				g.ClickX, _ = in.Pointer()
			}
		}})
}

// saveBow saves the run and plays it again in a new game.
func saveBow(t *testing.T, c *client, live bowState) {
	t.Helper()
	expect := []agent.PlayTest{*until("/Shots", "eq", fmt.Sprint(live.Shots)), *until("/Drawn", "eq", fmt.Sprint(live.Drawn)), *until("/ClickX", "eq", fmt.Sprint(live.ClickX))}
	var saved agent.PlaySaveResult
	c.ok(agent.MethodPlaySave, agent.PlaySaveParams{Name: "bow", Replace: true, Expect: expect}, &saved)
	rec, err := plays.Load(saved.Path)
	if err != nil {
		t.Fatal(err)
	}
	app := core.NewApp(&bow{})
	if err := errors.Join(app.Start(), rec.Play(app), app.Shutdown()); err != nil {
		t.Errorf("the saved run: %v", err)
	}
}

// A game goes back with the buttons that were held at the mark, and they are
// let go in the same way each time and in the saved run.
func TestPlayBackLetsGoOfWhatWasHeld(t *testing.T) {
	c := newHarness(t, agentapi.Config{PlaysDir: t.TempDir()}, &bow{}, rendererPlugin{r: &fakeRenderer{}}, screenPlugin{w: 64, h: 36}).session("a", tokenA)
	play := func(method string, params any) (s bowState) {
		t.Helper()
		var r agent.PlayResult
		c.ok(method, params, &r)
		if err := json.Unmarshal(r.State, &s); err != nil {
			t.Fatal(err)
		}
		return s
	}
	look := func() bowState { return play(agent.MethodPlayLook, map[string]any{}) }

	play(agent.MethodPlayDo, steps(agent.PlayStep{Point: &[2]float32{.5, .5}, Hold: []string{"fire"}, Look: &[2]float32{1, 0}, Ticks: 5}))
	var m agent.PlayResult
	c.ok(agent.MethodPlayMark, map[string]any{}, &m)
	var r agent.PlayTryResult
	wait := agent.PlayPlan{Steps: []agent.PlayStep{{Ticks: 3}}}
	away := agent.PlayPlan{Steps: []agent.PlayStep{{Point: &[2]float32{1, 1}, Ticks: 3}}}
	c.ok(agent.MethodPlayTry, agent.PlayTryParams{Plans: []agent.PlayPlan{wait, away, wait}}, &r)
	for i, x := range r.Tried {
		var s bowState
		if err := json.Unmarshal(x.State, &s); err != nil {
			t.Fatal(err)
		}
		if s != (bowState{Shots: 1}) {
			t.Errorf("plan %d: %+v, want one shot", i, s)
		}
	}
	if s := look(); s != (bowState{Shots: 1}) {
		t.Errorf("after the try: %+v, want one shot", s)
	}
	saveBow(t, c, look())

	// The same from a mark, after more was done.
	play(agent.MethodPlayDo, steps(agent.PlayStep{Point: &[2]float32{1, 1}, Tap: []string{"click"}}))
	if s := play(agent.MethodPlayBack, agent.PlayBackParams{Mark: m.Mark}); s != (bowState{Shots: 1}) {
		t.Errorf("back: %+v, want one shot", s)
	}
	if s := play(agent.MethodPlayDo, steps(agent.PlayStep{Tap: []string{"click"}})); s.ClickX != 32 {
		t.Errorf("the pointer is at %g after the return, want 32", s.ClickX)
	}
	saveBow(t, c, look())
}
