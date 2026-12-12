package core

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"math"
	"math/bits"
)

// Action is a single button bit local to a compiled ActionMap.
type Action uint64

// ActionSnapshot is the value gameplay sees after UI capture. Both edges
// can be set for a tap. Positive movement is right and forward.
type ActionSnapshot struct {
	Tick                    uint64
	Down, Pressed, Released Action
	MoveX, MoveY            float32
	LookX, LookY            float32
}

// InputCapture is rebuilt by the UI before each action tick. A modal may
// own a whole device, while shortcuts consume individual buttons.
type InputCapture struct {
	Keyboard, Mouse, Gamepad bool
	buttons                  [inputDeviceCount]inputBits
}

// Consume reserves a single physical button for the UI this tick.
func (c *InputCapture) Consume(d InputDevice, code uint16) {
	if d < inputDeviceCount && code < InputCodes {
		c.buttons[d].set(code)
	}
}

type physicalButton struct {
	device InputDevice
	code   uint16
}

type actionContext struct {
	name    string
	enabled bool
	modal   bool
	buttons map[physicalButton]Action
	order   []physicalButton // configuration order, independent of map iteration
}

// ActionMap belongs to one simulation. Its context order is highest
// priority first. Physical buttons retain their owner until release.
type ActionMap struct {
	contexts []actionContext
	actions  map[string]Action
	held     [inputDeviceCount]inputBits
	owners   [inputDeviceCount][InputCodes]Action
	counts   [64]uint16
	down     Action
	blurred  bool
	axes     [GamepadAxes]float32
	blocked  [GamepadAxes]bool
	moveAxes [2]int
}

// ParseActionMap compiles a JSON configuration (see game/input/actions.json).
// Button codes are physical. The four move.* buttons contribute to MoveX/Y.
// Optional gamepad axes are right-positive and down-positive.
func ParseActionMap(data []byte) (*ActionMap, error) {
	var cfg struct {
		Contexts []struct {
			Name     string `json:"name"`
			Enabled  bool   `json:"enabled"`
			Modal    bool   `json:"modal"`
			Bindings []struct {
				Device string  `json:"device"`
				Code   *uint16 `json:"code"`
				Action string  `json:"action"`
			} `json:"bindings"`
		} `json:"contexts"`
		MoveAxes []int `json:"move_axes"`
	}
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&cfg); err != nil {
		return nil, fmt.Errorf("action map: %w", err)
	}
	if dec.Decode(new(any)) != io.EOF || len(cfg.Contexts) == 0 {
		return nil, fmt.Errorf("action map: expected one configuration with contexts")
	}
	m := &ActionMap{actions: make(map[string]Action), moveAxes: [2]int{-1, -1}}
	if a := cfg.MoveAxes; a != nil {
		if len(a) != 2 || a[0] == a[1] || min(a[0], a[1]) < 0 || max(a[0], a[1]) >= GamepadAxes {
			return nil, fmt.Errorf("action map: move_axes needs two distinct gamepad axes")
		}
		copy(m.moveAxes[:], a)
	}
	names := make(map[string]bool)
	for _, ctx := range cfg.Contexts {
		if ctx.Name == "" || names[ctx.Name] {
			return nil, fmt.Errorf("action map: missing or duplicate context %q", ctx.Name)
		}
		names[ctx.Name] = true
		c := actionContext{name: ctx.Name, enabled: ctx.Enabled, modal: ctx.Modal, buttons: make(map[physicalButton]Action)}
		for _, b := range ctx.Bindings {
			var d InputDevice
			switch b.Device {
			case "keyboard":
				d = DeviceKeyboard
			case "mouse":
				d = DeviceMouse
			case "gamepad":
				d = DeviceGamepad
			default:
				return nil, fmt.Errorf("action map: unknown device %q", b.Device)
			}
			if b.Code == nil || *b.Code >= InputCodes || b.Action == "" {
				return nil, fmt.Errorf("action map: invalid binding in %q", ctx.Name)
			}
			key := physicalButton{d, *b.Code}
			if c.buttons[key] != 0 {
				return nil, fmt.Errorf("action map: duplicate %s button %d in %q", d, *b.Code, ctx.Name)
			}
			if m.actions[b.Action] == 0 {
				if len(m.actions) == 64 {
					return nil, fmt.Errorf("action map: more than 64 actions")
				}
				m.actions[b.Action] = 1 << len(m.actions)
			}
			c.buttons[key] = m.actions[b.Action]
			c.order = append(c.order, key)
		}
		m.contexts = append(m.contexts, c)
	}
	return m, nil
}

// Action returns the mask for a binding name, or zero for an unknown name.
func (m *ActionMap) Action(name string) Action { return m.actions[name] }

// FirstBinding returns the first configured button for an action and device.
// A named context is queried even while disabled (e.g. preparing the game
// HUD from the menu). An empty context follows normal routing, including
// higher-priority bindings and modals, without transient UI capture.
// The query neither consumes input nor changes ownership of held buttons.
func (m *ActionMap) FirstBinding(context, action string, device InputDevice) (uint16, bool) {
	a := m.Action(action)
	if a == 0 || device >= inputDeviceCount {
		return 0, false
	}
	for _, c := range m.contexts {
		if context != "" && c.name != context || context == "" && !c.enabled {
			continue
		}
		for _, key := range c.order {
			if key.device == device && c.buttons[key] == a && (context != "" || m.route(device, key.code, &InputCapture{}) == a) {
				return key.code, true
			}
		}
		if context != "" || c.modal {
			break
		}
	}
	return 0, false
}

// SetContext enables or disables a context before the next tick. It
// returns false if the context does not exist.
func (m *ActionMap) SetContext(name string, enabled bool) bool {
	for i := range m.contexts {
		if m.contexts[i].name == name {
			m.contexts[i].enabled = enabled
			return true
		}
	}
	return false
}

func (m *ActionMap) route(d InputDevice, code uint16, capture *InputCapture) Action {
	devices := [inputDeviceCount]bool{DeviceKeyboard: capture.Keyboard, DeviceMouse: capture.Mouse, DeviceGamepad: capture.Gamepad}
	if devices[d] || capture.buttons[d].has(code) {
		return 0
	}
	for _, c := range m.contexts {
		if c.enabled {
			if a := c.buttons[physicalButton{d, code}]; a != 0 || c.modal {
				return a
			}
		}
	}
	return 0
}

func (m *ActionMap) release(d InputDevice, code uint16, s *ActionSnapshot) {
	a := m.owners[d][code]
	if a == 0 {
		return
	}
	m.owners[d][code] = 0
	i := bits.TrailingZeros64(uint64(a))
	m.counts[i]--
	if m.counts[i] == 0 {
		m.down &^= a
		s.Released |= a
	}
}

// Step consumes exactly one successive InputSnapshot, starting with the
// first tick. Call once per FixedUpdate, before gameplay. Only the returned
// value needs to be copied into a recording.
func (m *ActionMap) Step(in *InputSnapshot, capture InputCapture) ActionSnapshot {
	s := ActionSnapshot{Tick: in.Tick()}
	// A new menu may interrupt a hold. Never transfer a held button to
	// another context: even an OS repeat must wait for a physical release.
	for d, buttons := range m.held {
		for word, w := range buttons {
			for ; w != 0; w &= w - 1 {
				code := uint16(word*64 + bits.TrailingZeros64(w))
				if a := m.owners[d][code]; a != 0 && m.route(InputDevice(d), code, &capture) != a {
					m.release(InputDevice(d), code, &s)
				}
			}
		}
	}
	// Modal contexts still accept their own shortcuts but suppress
	// continuous gameplay input and all lower-priority bindings.
	modal := false
	for _, ctx := range m.contexts {
		if ctx.enabled && ctx.modal {
			modal = true
			break
		}
	}
	if capture.Gamepad || modal {
		for i, v := range m.axes {
			if v != 0 {
				m.blocked[i] = true
			}
		}
	}
	for _, ev := range in.Events() {
		d, code := ev.Device, ev.Code
		switch ev.Kind {
		case InputFocus:
			m.blurred = ev.X == 0
			if !m.blurred {
				continue
			}
			fallthrough
		case InputReset:
			s.Released |= m.down
			s.LookX, s.LookY = 0, 0
			m.down = 0
			// A polled gamepad can still report the same button on
			// refocus. Require neutral before accepting it again.
			pad := m.held[DeviceGamepad]
			m.held = [inputDeviceCount]inputBits{}
			if ev.Kind == InputFocus {
				m.held[DeviceGamepad] = pad
			}
			m.owners = [inputDeviceCount][InputCodes]Action{}
			m.counts = [64]uint16{}
			for i := range m.blocked {
				m.blocked[i] = m.blurred && (m.blocked[i] || m.axes[i] != 0)
			}
			m.axes = [GamepadAxes]float32{}
		case InputPress:
			if m.held[d].has(code) {
				continue
			}
			m.held[d].set(code)
			if m.blurred {
				continue
			}
			a := m.route(d, code, &capture)
			if a == 0 {
				continue
			}
			m.owners[d][code] = a
			m.counts[bits.TrailingZeros64(uint64(a))]++
			s.Pressed |= a &^ m.down
			m.down |= a
		case InputRelease:
			m.held[d].clear(code)
			m.release(d, code, &s)
		case InputAxis:
			if math.IsNaN(float64(ev.X)) {
				continue
			}
			m.axes[code] = min(max(ev.X, -1), 1)
			if ev.X == 0 {
				m.blocked[code] = false
			} else if m.blurred || capture.Gamepad || modal {
				m.blocked[code] = true
			}
		case InputMotion:
			if !m.blurred && !capture.Mouse && !modal {
				s.LookX += ev.X
				s.LookY += ev.Y
			}
		}
	}
	s.Down = m.down
	if m.down&m.Action("move.right") != 0 {
		s.MoveX++
	}
	if m.down&m.Action("move.left") != 0 {
		s.MoveX--
	}
	if m.down&m.Action("move.forward") != 0 {
		s.MoveY++
	}
	if m.down&m.Action("move.back") != 0 {
		s.MoveY--
	}
	x, y := m.moveAxes[0], m.moveAxes[1]
	if x >= 0 && !m.blurred && !capture.Gamepad && !modal {
		if !m.blocked[x] {
			s.MoveX += m.axes[x]
		}
		if !m.blocked[y] {
			s.MoveY -= m.axes[y]
		}
	}
	if length := math.Hypot(float64(s.MoveX), float64(s.MoveY)); length > 1 {
		s.MoveX = float32(float64(s.MoveX) / length)
		s.MoveY = float32(float64(s.MoveY) / length)
	}
	return s
}
