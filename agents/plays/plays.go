// Package plays plays a game that offers an [agent.Playable], from steps such
// as "hold right until the player's x is 3". An agent plays a running game
// this way and saves a good run as a [Recording]; a test of the game plays the
// recording again, without a window and without the agent.
package plays

import (
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"math"
	"reflect"
	"slices"
	"strconv"
	"strings"

	"github.com/trogonengine/trogon/core"
	"github.com/trogonengine/trogon/core/contracts/agent"
	"github.com/trogonengine/trogon/core/contracts/platform"
)

// maxText is how much one step types.
const maxText = 256

// Actions lists what a player can do, each action once.
func Actions(m *core.ActionMap) []agent.PlayAction {
	var out []agent.PlayAction
	for _, b := range m.Bindings("") {
		name := b.ID.Action
		if slices.ContainsFunc(out, func(a agent.PlayAction) bool { return a.Name == name }) {
			continue
		}
		_, on := button(m, name)
		out = append(out, agent.PlayAction{Name: name, Off: !on})
	}
	return out
}

// button finds what to press for an action: a key, a button of a controller
// or one of the mouse. The mouse's own buttons go by mouse.left and so on,
// for menus that no action covers.
func button(m *core.ActionMap, action string) (core.InputButton, bool) {
	for _, d := range []core.InputDevice{core.DeviceKeyboard, core.DeviceGamepad, core.DeviceMouse} {
		if code, ok := m.FirstBinding("", action, d); ok {
			return core.InputButton{Device: d, Code: code}, true
		}
	}
	if m.Action(action) == 0 {
		switch action {
		case "mouse.left":
			return core.InputButton{Device: core.DeviceMouse, Code: platform.MouseLeft}, true
		case "mouse.right":
			return core.InputButton{Device: core.DeviceMouse, Code: platform.MouseRight}, true
		case "mouse.middle":
			return core.InputButton{Device: core.DeviceMouse, Code: platform.MouseMiddle}, true
		}
	}
	return core.InputButton{}, false
}

// Check fills in the length of a step and says what is wrong with it.
func Check(g *agent.Playable, st *agent.PlayStep) error {
	m := g.Controls
	if st.Ticks == 0 {
		st.Ticks = 1
		if len(st.Tap) > 0 {
			st.Ticks = 2
		}
	}
	if st.Ticks < 0 {
		return errors.New("ticks must not be negative")
	}
	for _, name := range slices.Concat(st.Hold, st.Tap) {
		if _, on := button(m, name); m.Action(name) == 0 && !on {
			return fmt.Errorf("no action %q", name)
		}
	}
	move, look := m.StickAxes()
	for _, s := range []struct {
		name string
		v    *[2]float32
		most float64
		ok   bool
	}{{"move", st.Move, 1, move[0] >= 0}, {"look", st.Look, 1, look[0] >= 0}, {"turn", st.Turn, 1e5, true}, {"scroll", st.Scroll, 1e3, true}} {
		if s.v == nil {
			continue
		}
		if !s.ok {
			return fmt.Errorf("this game has no stick for %s", s.name)
		}
		for _, x := range s.v {
			if !(math.Abs(float64(x)) <= s.most) { // also when it is no number
				return fmt.Errorf("%s goes from %g to %g", s.name, -s.most, s.most)
			}
		}
	}
	if p := st.Point; p != nil && !(p[0] >= 0 && p[0] <= 1 && p[1] >= 0 && p[1] <= 1) {
		return errors.New("point is a part of the picture, from 0 to 1")
	}
	if len(st.Text) > maxText {
		return fmt.Errorf("text has more than %d bytes", maxText)
	}
	for _, name := range slices.Sorted(maps.Keys(st.Tune)) {
		i := slices.IndexFunc(g.Knobs, func(k agent.PlayKnob) bool { return k.Name == name })
		if i < 0 {
			return fmt.Errorf("no knob %q", name)
		}
		if k, v := g.Knobs[i], st.Tune[name]; !(v >= k.Min && v <= k.Max) {
			return fmt.Errorf("knob %s goes from %g to %g", name, k.Min, k.Max)
		}
	}
	return nil
}

// Tune sets the knobs that a checked step names. Do it before [Hands.Press]
// on the first tick.
func Tune(g *agent.Playable, set map[string]float64) {
	for _, k := range g.Knobs {
		if v, ok := set[k.Name]; ok {
			k.Set(v)
		}
	}
}

// Knobs returns the values of all knobs.
func Knobs(g *agent.Playable) map[string]float64 {
	set := map[string]float64{}
	for _, k := range g.Knobs {
		set[k.Name] = k.Get()
	}
	return set
}

// Skips reports whether a step does nothing if its test holds already.
func Skips(st *agent.PlayStep) bool {
	return st.Until != nil && len(st.Tap) == 0 && len(st.Tune) == 0
}

// Hands hold the controls of a game from one step to the next. The zero value
// holds nothing.
type Hands struct {
	away   bool
	held   []heldAction
	sticks [core.GamepadAxes]float32
}

type heldAction struct {
	name   string
	button core.InputButton
}

// Held names the actions held now.
func (h *Hands) Held() []string {
	var out []string
	for _, a := range h.held {
		out = append(out, a.name)
	}
	return out
}

// Drop forgets what is held, after something else let go of it.
func (h *Hands) Drop() { *h = Hands{} }

// Press puts the hands where st wants them for the next tick. first is set on
// the first tick of the step, which is when it taps, points, scrolls and
// types. A tapped action is pressed anew even if its button was held, and so
// is a button held for another action until now: the game does not hand a held
// button from one action to the next. view is the size of the picture in
// pixels, for a step that points.
func (h *Hands) Press(in *core.Input, m *core.ActionMap, from core.InputSource, view [2]int, st *agent.PlayStep, first bool) error {
	var err error
	send := func(ev core.InputEvent) {
		if ev.Source = from; err == nil && !in.Push(ev) {
			err = errors.New("the game's input queue is full")
		}
	}
	if st.Away != h.away {
		// All is let go, as when an agent leaves the game to a window behind
		// another one, or takes it from there.
		*h = Hands{away: st.Away}
		focus := core.InputEvent{Kind: core.InputFocus, X: 1}
		if st.Away {
			focus.X = 0
		}
		send(core.InputEvent{Kind: core.InputReset})
		send(focus)
	}
	want := st.Hold
	if first {
		want = slices.Concat(st.Hold, st.Tap)
	}
	var next []heldAction
	var tapped []core.InputButton
	for i, name := range want {
		b, ok := button(m, name)
		if !ok {
			return fmt.Errorf("action %q does nothing now", name)
		}
		if i >= len(st.Hold) {
			tapped = append(tapped, b)
		}
		if !slices.ContainsFunc(next, func(a heldAction) bool { return a.button == b }) {
			next = append(next, heldAction{name, b})
		}
	}
	if first && st.Point != nil {
		if view[0] <= 0 || view[1] <= 0 {
			return errors.New("there is no picture to point at")
		}
		send(core.InputEvent{Kind: core.InputPointer, X: st.Point[0] * float32(view[0]), Y: st.Point[1] * float32(view[1])})
	}
	again := func(a heldAction) bool { return slices.Contains(tapped, a.button) }
	among := func(list []heldAction, a heldAction) bool {
		return slices.Contains(list, a)
	}
	for _, a := range h.held {
		if again(a) || !among(next, a) {
			send(core.InputEvent{Kind: core.InputRelease, Device: a.button.Device, Code: a.button.Code})
		}
	}
	for _, a := range next {
		if again(a) || !among(h.held, a) {
			send(core.InputEvent{Kind: core.InputPress, Device: a.button.Device, Code: a.button.Code})
		}
	}
	h.held = next

	var sticks [core.GamepadAxes]float32
	move, look := m.StickAxes()
	if st.Move != nil {
		sticks[move[0]], sticks[move[1]] = st.Move[0], -st.Move[1]
	}
	if st.Look != nil {
		sticks[look[0]], sticks[look[1]] = st.Look[0], st.Look[1]
	}
	for i, x := range sticks {
		if x != h.sticks[i] {
			send(core.InputEvent{Kind: core.InputAxis, Device: core.DeviceGamepad, Code: uint16(i), X: x})
		}
	}
	h.sticks = sticks
	if t := st.Turn; t != nil {
		send(core.InputEvent{Kind: core.InputMotion, X: t[0], Y: t[1]})
	}
	if first {
		if s := st.Scroll; s != nil {
			send(core.InputEvent{Kind: core.InputScroll, X: s[0], Y: s[1]})
		}
		for _, r := range st.Text {
			send(core.InputEvent{Kind: core.InputText, X: float32(r)})
		}
	}
	return err
}

// See returns the state of a game as JSON.
func See(g *agent.Playable) (json.RawMessage, error) {
	raw, err := json.Marshal(g.See())
	if err != nil {
		return nil, fmt.Errorf("the game's state: %w", err)
	}
	return raw, nil
}

// Find returns the part of a decoded state that a JSON pointer names.
func Find(state any, at string) (any, bool) {
	path, err := pointer(at)
	if err != nil {
		return nil, false
	}
	return find(state, path)
}

func pointer(at string) ([]string, error) {
	if !strings.HasPrefix(at, "/") {
		return nil, fmt.Errorf("at %q: want a JSON pointer such as /player/x", at)
	}
	path := strings.Split(at[1:], "/")
	unescape := strings.NewReplacer("~1", "/", "~0", "~")
	for i := range path {
		path[i] = unescape.Replace(path[i])
	}
	return path, nil
}

func find(state any, path []string) (any, bool) {
	for _, part := range path {
		switch v := state.(type) {
		case map[string]any:
			next, ok := v[part]
			if !ok {
				return nil, false
			}
			state = next
		case []any:
			i, err := strconv.Atoi(part)
			if err != nil || i < 0 || i >= len(v) {
				return nil, false
			}
			state = v[i]
		default:
			return nil, false
		}
	}
	return state, true
}

// Test is a compiled [agent.PlayTest].
type Test struct {
	src   agent.PlayTest
	path  []string
	want  any
	num   float64
	found bool // the state had the place at least once
	last  any
}

// Compile checks a test. Nil is no test.
func Compile(t *agent.PlayTest) (*Test, error) {
	if t == nil {
		return nil, nil
	}
	c := &Test{src: *t}
	var err error
	if c.path, err = pointer(t.At); err != nil {
		return nil, err
	}
	if err := json.Unmarshal(t.Value, &c.want); err != nil {
		return nil, fmt.Errorf("value: %w", err)
	}
	switch t.Op {
	case "eq", "ne":
	case "lt", "le", "gt", "ge":
		var ok bool
		if c.num, ok = c.want.(float64); !ok {
			return nil, fmt.Errorf("%s compares numbers", t.Op)
		}
	default:
		return nil, fmt.Errorf("unknown op %q: use eq, ne, lt, le, gt or ge", t.Op)
	}
	return c, nil
}

// Met looks at the game and reports whether the test holds.
func (t *Test) Met(g *agent.Playable) (bool, error) {
	raw, err := See(g)
	if err != nil {
		return false, err
	}
	var state any
	if err := json.Unmarshal(raw, &state); err != nil {
		return false, fmt.Errorf("the game's state: %w", err)
	}
	return t.holds(state), nil
}

func (t *Test) holds(state any) bool {
	state, ok := find(state, t.path)
	if !ok {
		return false
	}
	t.found, t.last = true, state
	switch t.src.Op {
	case "eq":
		return reflect.DeepEqual(state, t.want)
	case "ne":
		return !reflect.DeepEqual(state, t.want)
	}
	x, ok := state.(float64)
	switch {
	case !ok:
		return false
	case t.src.Op == "lt":
		return x < t.num
	case t.src.Op == "le":
		return x <= t.num
	case t.src.Op == "gt":
		return x > t.num
	}
	return x >= t.num
}

// Unmet says how far the state was from the test.
func (t *Test) Unmet() string {
	if !t.found {
		return "the state never had " + t.src.At
	}
	last, _ := json.Marshal(t.last)
	if len(last) > 200 {
		last = []byte("...")
	}
	return fmt.Sprintf("%s is %s", t.src.At, last)
}
