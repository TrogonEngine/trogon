package scripting

import (
	"errors"
	"maps"
	"math"
	"slices"
	"time"

	"github.com/trogonengine/trogon/foundation/core"
)

// EntityScript is a compiled .tmod position controller. One program can
// serve many entities. The host owns file loading and update scheduling.
type EntityScript struct {
	program    *Program
	keys       []string
	sourceHash uint64
}

// CompileEntity accepts update and optional init, reload and destroy handlers.
// All can read and write local x, y and z. Only update receives dt in seconds.
func CompileEntity(source []byte) (*EntityScript, error) {
	axis := Field{Min: -math.MaxFloat32, Max: math.MaxFloat32}
	fields := map[string]Field{"x": axis, "y": axis, "z": axis}
	p, err := Compile(source, API{
		"init": fields, "destroy": fields, "reload": fields,
		"update": {"x": axis, "y": axis, "z": axis, "dt": {ReadOnly: true}},
	})
	if err != nil {
		return nil, err
	}
	if !p.Handles("update") {
		return nil, errors.New("define func update()")
	}
	h := core.NewStateHasher(0)
	h.String(string(source))
	return &EntityScript{program: p, keys: slices.Sorted(maps.Keys(p.initial)), sourceHash: h.Sum64()}, nil
}

// Entity holds a single entity's private variables. Use it on the update
// goroutine. Position pointers are only borrowed during a call.
type Entity struct {
	script *EntityScript
	state  Values
	fields Values
}

// Attach initializes a new entity. On error the position is unchanged.
func (s *EntityScript) Attach(position *[3]float32) (*Entity, error) {
	if s == nil || s.program == nil {
		return nil, errors.New("missing entity script")
	}
	e := &Entity{script: s, state: s.program.Initial(), fields: make(Values, 4)}
	if err := e.run("init", position, 0); err != nil {
		return nil, err
	}
	return e, nil
}

func (e *Entity) run(event string, pos *[3]float32, dt time.Duration) error {
	if e == nil || e.script == nil {
		return errors.New("detached entity")
	}
	if pos == nil {
		return errors.New("missing entity position")
	}
	for _, v := range pos {
		if !finite(float64(v)) {
			return errors.New("invalid entity position")
		}
	}
	if !e.script.program.Handles(event) {
		return nil
	}
	v := e.fields
	v["x"], v["y"], v["z"], v["dt"] = float64(pos[0]), float64(pos[1]), float64(pos[2]), dt.Seconds()
	if _, err := e.script.program.Run(event, v, e.state); err != nil {
		return err
	}
	*pos = [3]float32{float32(v["x"]), float32(v["y"]), float32(v["z"])}
	return nil
}

func (e *Entity) Update(pos *[3]float32, dt time.Duration) error {
	if dt < 0 {
		return errors.New("negative tick duration")
	}
	return e.run("update", pos, dt)
}

// Reload retains matching private variables and initializes new names from
// the new program. It runs reload once, leaving init for the initial attach.
// A failing reload leaves the previous program, position and state intact.
func (e *Entity) Reload(next *EntityScript, pos *[3]float32) error {
	if e == nil || e.script == nil {
		return errors.New("detached entity")
	}
	if next == nil || next.program == nil {
		return errors.New("missing entity script")
	}
	candidate := Entity{script: next, state: next.program.Initial(), fields: make(Values, 4)}
	for name := range candidate.state {
		if v, ok := e.state[name]; ok {
			candidate.state[name] = v
		}
	}
	if err := candidate.run("reload", pos, 0); err != nil {
		return err
	}
	*e = candidate
	return nil
}

// HashState contributes script identity and private variables in name order.
// The world store already hashes the local position.
func (e *Entity) HashState(h *core.StateHasher) {
	if e == nil || e.script == nil {
		h.Bool(false)
		return
	}
	h.Bool(true)
	h.Uint64(e.script.sourceHash)
	for _, key := range e.script.keys {
		h.String(key)
		h.Float64(e.state[key])
	}
}

// Detach runs destroy at most once. Even a failed destroy releases the instance.
func (e *Entity) Detach(pos *[3]float32) error {
	if e == nil || e.script == nil {
		return nil
	}
	err := e.run("destroy", pos, 0)
	*e = Entity{}
	return err
}
