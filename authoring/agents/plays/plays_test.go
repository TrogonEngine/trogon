package plays_test

import (
	"testing"
	"time"

	"github.com/trogonengine/trogon/authoring/agents/plays"
	"github.com/trogonengine/trogon/foundation/core"
	"github.com/trogonengine/trogon/foundation/core/contracts/agent"
)

// Two actions can share a button: in contexts that take turns, or when one is
// the plain mouse.left. The second one needs a press of its own.
func TestSharedButton(t *testing.T) {
	hold := func(names ...string) agent.PlayStep { return agent.PlayStep{Hold: names} }
	tap := func(names ...string) agent.PlayStep { return agent.PlayStep{Tap: names} }
	for _, tt := range []struct {
		name          string
		before, after agent.PlayStep
		ladder        bool // a context that opens between the steps
		fires, climbs int
	}{
		{"tap after a hold", hold("mouse.left"), tap("fire"), false, 2, 0},
		{"tap after a tap", tap("mouse.left"), tap("fire"), false, 2, 0},
		{"tap beside a hold", hold("mouse.left"), agent.PlayStep{Hold: []string{"mouse.left"}, Tap: []string{"fire"}}, false, 2, 0},
		{"tap of the same", hold("fire"), tap("fire"), false, 2, 0},
		{"the hold goes on", hold("fire"), hold("fire"), false, 1, 0},
		{"tap of another button", hold("fire"), agent.PlayStep{Hold: []string{"fire"}, Tap: []string{"jump"}}, false, 1, 0},
		{"tap in another context", tap("fire"), tap("climb"), true, 1, 1},
		{"hold in another context", hold("fire"), hold("climb"), true, 1, 1},
	} {
		t.Run(tt.name, func(t *testing.T) {
			controls, err := core.ParseActionMap([]byte(`{"contexts": [
				{"name": "ladder", "enabled": false, "bindings": [{"action": "climb", "device": "mouse", "code": 0}]},
				{"name": "play", "enabled": true, "bindings": [
					{"action": "fire", "device": "mouse", "code": 0},
					{"action": "jump", "device": "keyboard", "code": 44}]}]}`))
			if err != nil {
				t.Fatal(err)
			}
			app := core.NewApp()
			if err := app.Start(); err != nil {
				t.Fatal(err)
			}
			defer func() { _ = app.Shutdown() }()
			var hands plays.Hands
			fires, climbs := 0, 0
			tick := func(st *agent.PlayStep, first bool) {
				t.Helper()
				if err := hands.Press(app.Input(), controls, core.SourceAgent, [2]int{}, st, first); err != nil {
					t.Fatal(err)
				}
				if err := app.FrameUpdate(20 * time.Millisecond); err != nil {
					t.Fatal(err)
				}
				a := controls.Step(app.Input().Snapshot(), core.InputCapture{})
				if a.Pressed&controls.Action("fire") != 0 {
					fires++
				}
				if a.Pressed&controls.Action("climb") != 0 {
					climbs++
				}
			}
			tick(&tt.before, true)
			controls.SetContext("ladder", tt.ladder)
			tick(&tt.after, true)
			tick(&tt.after, false)
			if fires != tt.fires || climbs != tt.climbs {
				t.Errorf("%d times fire and %d times climb, want %d and %d", fires, climbs, tt.fires, tt.climbs)
			}
			if down := app.Input().Snapshot().Down(core.DeviceMouse, 0); down != (len(tt.after.Hold) > 0) {
				t.Errorf("the button is down: %v", down)
			}
		})
	}
}
