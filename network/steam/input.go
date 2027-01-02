package steam

import (
	"cmp"
	"encoding/binary"
	"errors"
	"maps"
	"math"
	"path/filepath"
	"slices"
	"sync"
)

// InputConfig names the actions of a game's Steam Input settings.
type InputConfig struct {
	// Manifest is the path of the game's action manifest, a file in the
	// game's folder. Empty means the settings in the app's pages.
	Manifest string
	Buttons  []string // digital actions
	Sticks   []string // analog actions
}

// Input reads controllers through Steam Input, where players choose what each
// button does. Use it or the engine's own gamepads, not both (NoGamepads in the
// window's Config turns those off): Steam Input can hide the real gamepad.
type Input struct {
	client *Client
	cfg    InputConfig

	// Only the thread uses these.
	handles map[string]uint64 // by "s" for sets, "b" for buttons, "a" for sticks and the name

	mu    sync.Mutex
	pads  []Controller
	setOf map[uint64]string // by controller; 0 is for all
}

// ControllerKind is an ESteamInputType.
type ControllerKind int32

// Kinds of controllers that a game may want to tell apart.
const (
	KindUnknown     ControllerKind = 0
	KindSteam       ControllerKind = 1
	KindXbox360     ControllerKind = 2
	KindXboxOne     ControllerKind = 3
	KindGamepad     ControllerKind = 4
	KindPlayStation ControllerKind = 5 // 4
	KindSwitchPro   ControllerKind = 10
	KindDualSense   ControllerKind = 13
)

// Controller is the state of a controller in a frame.
type Controller struct {
	Handle  uint64 // stays the same while it is connected
	Kind    ControllerKind
	buttons map[string]bool
	sticks  map[string][2]float32
}

// Pressed reports whether a button action is held.
func (c Controller) Pressed(action string) bool { return c.buttons[action] }

// Stick returns an analog action, x to the right and y up.
func (c Controller) Stick(action string) (x, y float32) {
	v := c.sticks[action]
	return v[0], v[1]
}

// OpenInput starts Steam Input. Its state is read with each frame's callbacks.
func (c *Client) OpenInput(cfg InputConfig) (*Input, error) {
	in := &Input{client: c, cfg: cfg, handles: map[string]uint64{}, setOf: map[uint64]string{}}
	var err error
	if cfg.Manifest != "" {
		if cfg.Manifest, err = filepath.Abs(cfg.Manifest); err != nil {
			return nil, err
		}
	}
	if e := c.do(func() {
		if c.input != nil {
			err = errors.New("steam: input is already open")
			return
		}
		// The manifest has to be known before the start.
		if cfg.Manifest != "" && !c.lib.Call("Input.SetInputActionManifestFilePath", cfg.Manifest).Bool() {
			err = errors.New("steam: the action manifest was refused")
			return
		}
		if !c.lib.Call("Input.Init", true).Bool() {
			err = ErrRefused
			return
		}
		c.input = in
		c.polls = append(c.polls, in.poll)
		in.poll()
	}); e != nil {
		return nil, e
	}
	if err != nil {
		return nil, err
	}
	return in, nil
}

// poll reads all controllers. It runs on the thread with the callbacks.
func (in *Input) poll() {
	lib := in.client.lib
	lib.Call("Input.RunFrame", false)
	connected := make([]uint64, 16)
	n := lib.Call("Input.GetConnectedControllers", connected).Int()
	in.mu.Lock()
	sets := maps.Clone(in.setOf)
	in.mu.Unlock()
	var pads []Controller
	for _, h := range connected[:min(max(n, 0), len(connected))] {
		if set := cmp.Or(sets[h], sets[0]); set != "" {
			lib.Call("Input.ActivateActionSet", h, in.handle("s", set))
		}
		pad := Controller{
			Handle: h, Kind: ControllerKind(lib.Call("Input.GetInputTypeForHandle", h).Int()),
			buttons: map[string]bool{}, sticks: map[string][2]float32{},
		}
		for _, name := range in.cfg.Buttons {
			// Two bools: whether it is pressed, and whether the set has it.
			b := lib.Call("Input.GetDigitalActionData", h, in.handle("b", name)).Bytes()
			pad.buttons[name] = b[0] != 0 && b[1] != 0
		}
		for _, name := range in.cfg.Sticks {
			// The mode, x, y and whether the set has it.
			b := lib.Call("Input.GetAnalogActionData", h, in.handle("a", name)).Bytes()
			if b[12] != 0 {
				at := func(i int) float32 { return math.Float32frombits(binary.LittleEndian.Uint32(b[i:])) }
				pad.sticks[name] = [2]float32{at(4), at(8)}
			}
		}
		pads = append(pads, pad)
	}
	in.mu.Lock()
	in.pads = pads
	in.mu.Unlock()
}

// handle finds an action or set. Steam knows them only some time after the
// start, so 0 is asked for again.
func (in *Input) handle(kind, name string) uint64 {
	if h := in.handles[kind+name]; h != 0 {
		return h
	}
	call := map[string]string{"s": "Input.GetActionSetHandle", "b": "Input.GetDigitalActionHandle", "a": "Input.GetAnalogActionHandle"}[kind]
	h := in.client.lib.Call(call, name).Uint64()
	in.handles[kind+name] = h
	return h
}

// Controllers returns the connected controllers as of this frame.
func (in *Input) Controllers() []Controller {
	in.mu.Lock()
	defer in.mu.Unlock()
	return slices.Clone(in.pads)
}

// UseSet switches a controller to an action set, such as "menu". Zero means
// all controllers.
func (in *Input) UseSet(controller uint64, set string) {
	in.mu.Lock()
	defer in.mu.Unlock()
	if controller == 0 {
		clear(in.setOf)
	}
	in.setOf[controller] = set
}

// Vibrate sets the strength of a controller's two motors, from 0 to 1. It goes
// on until the next call.
func (in *Input) Vibrate(controller uint64, left, right float32) error {
	strength := func(f float32) uint16 { return uint16(min(max(f, 0), 1) * 65535) }
	return in.client.tell("Input.TriggerVibration", controller, strength(left), strength(right))
}

// ShowBindings opens Steam's page where the player changes the buttons.
func (in *Input) ShowBindings(controller uint64) error {
	return in.client.ask("Input.ShowBindingPanel", controller)
}

// Prompt is how to show the player which button an action has.
type Prompt struct {
	Name  string // in the player's language
	Image string // the path of a PNG file
}

// Prompts returns the buttons of an action in an action set.
func (in *Input) Prompts(controller uint64, set, action string) []Prompt {
	c := in.client
	return get(c.Session, func() []Prompt {
		origins := make([]int32, 8)
		kind, name := "b", "Input.GetDigitalActionOrigins"
		if slices.Contains(in.cfg.Sticks, action) {
			kind, name = "a", "Input.GetAnalogActionOrigins"
		}
		n := c.lib.Call(name, controller, in.handle("s", set), in.handle(kind, action), origins).Int()
		var list []Prompt
		for _, o := range origins[:min(max(n, 0), len(origins))] {
			list = append(list, Prompt{
				Name:  c.lib.Call("Input.GetStringForActionOrigin", o).Text(),
				Image: c.lib.Call("Input.GetGlyphPNGForActionOrigin", o, 1, uint32(0)).Text(),
			})
		}
		return list
	})
}
