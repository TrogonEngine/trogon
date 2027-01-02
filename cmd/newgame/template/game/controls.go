package game

import "github.com/trogonengine/trogon/foundation/core"

// controls binds the keys and the buttons of a controller. The codes of keys
// are USB HID usage IDs and those of buttons count by position; both have
// names in foundation/core/contracts/platform. A settings screen can change them: see
// "Remap controls" in the guide of core.
const controls = `{
  "move_axes": [0, 1],
  "contexts": [{"name": "play", "enabled": true, "bindings": [
    {"action": "move.forward", "device": "keyboard", "code": 26},
    {"action": "move.left",    "device": "keyboard", "code": 4},
    {"action": "move.back",    "device": "keyboard", "code": 22},
    {"action": "move.right",   "device": "keyboard", "code": 7},
    {"action": "run",          "device": "keyboard", "code": 225},
    {"action": "use",          "device": "keyboard", "code": 8},
    {"action": "search",       "device": "keyboard", "code": 9},
    {"action": "focus",        "device": "keyboard", "code": 20},

    {"action": "move.forward", "device": "gamepad", "code": 12},
    {"action": "move.back",    "device": "gamepad", "code": 13},
    {"action": "move.left",    "device": "gamepad", "code": 14},
    {"action": "move.right",   "device": "gamepad", "code": 15},
    {"action": "run",          "device": "gamepad", "code": 7},
    {"action": "use",          "device": "gamepad", "code": 0},
    {"action": "search",       "device": "gamepad", "code": 2},
    {"action": "focus",        "device": "gamepad", "code": 3}
  ]}]
}`

// input reads the controls of the tick.
func (g *Game) input(in *core.InputSnapshot) (s core.ActionSnapshot, pressed, down func(action string) bool) {
	s = g.Controls.Step(in, core.InputCapture{})
	is := func(set core.Action) func(string) bool {
		return func(action string) bool { return set&g.Controls.Action(action) != 0 }
	}
	return s, is(s.Pressed), is(s.Down)
}
