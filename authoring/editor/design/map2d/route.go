package map2d

import (
	"crypto/sha256"
	"encoding/binary"
	"fmt"
	"hash"
	"maps"
	"math"
	"slices"
	"uuid"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/trogonengine/trogon/foundation/core/contracts/physics"
	"github.com/trogonengine/trogon/foundation/core/contracts/world"
	"github.com/trogonengine/trogon/simulation/physics/flat"
)

// Input is one tick of the route's buttons.
type Input uint8

// Buttons. Jump needs a floor. Drop passes through one-way platforms.
const (
	Left Input = 1 << iota
	Right
	Jump
	Drop
)

// Hold keeps an input for a number of ticks.
type Hold struct {
	Ticks int
	Input Input
}

// Route is a scripted input sequence, one entry per run of ticks.
type Route []Hold

// DefaultRoute runs right for five seconds, jumping whenever it lands.
// Studio uses it for maps without an authored route.
var DefaultRoute = Route{{30, 0}, {300, Right | Jump}}

// Len returns the route's length in ticks.
func (r Route) Len() uint64 {
	var n uint64
	for _, h := range r {
		n += uint64(h.Ticks)
	}
	return n
}

// At returns the input of tick (from 1), or none past the end.
func (r Route) At(tick uint64) Input {
	for _, h := range r {
		if tick <= uint64(h.Ticks) {
			return h.Input
		}
		tick -= uint64(h.Ticks)
	}
	return 0
}

// The route's movement, in metres and seconds at the engine's 60 ticks a second.
const (
	TickSeconds = float32(1) / 60
	Speed       = 4  // running, m/s
	JumpSpeed   = 8  // take-off, m/s: a 1.6 m jump
	Gravity     = 20 // m/s²
	MaxFall     = 20 // m/s
	FallDepth   = 5  // metres below the lowest solid that end the route
)

// Result is what a route did: when it ended and where, whether it reached
// a goal, and a hash of the player's position and dynamic body state at every tick.
type Result struct {
	Profile  Movement // controller parameters captured on the first tick
	Ticks    uint64   // ticks run until the route ended
	Reached  bool
	GoalTick uint64 // the tick the player first touched a goal
	Fell     bool
	Done     bool    // the route ended: at a goal, by a fall or out of input
	X, Y     float32 // the player's feet at the last tick
	Hash     [32]byte
}

func (r Result) String() string {
	end := fmt.Sprintf("tick %d", r.Ticks)
	switch {
	case !r.Done:
	case r.Reached:
		end = fmt.Sprintf("goal at tick %d", r.GoalTick)
	case r.Fell:
		end = fmt.Sprintf("fell at tick %d", r.Ticks)
	default:
		end = fmt.Sprintf("ended at tick %d", r.Ticks)
	}
	summary := fmt.Sprintf("%s    /    X %.2f   Y %.2f    /    %x", end, r.X, r.Y, r.Hash[:4])
	if r.Ticks == 0 {
		return summary
	}
	return summary + "    /    " + r.Profile.String()
}

func (m Movement) String() string {
	return fmt.Sprintf("run %g m/s   jump %g m/s   gravity %g m/s²   fall %g m/s", m.Speed, m.JumpSpeed, m.Gravity, m.MaxFall)
}

// Run walks a route on a Play copy. Its Step is a project.Step: it reads
// the map from the copy every tick, so edits made during Play count, and
// moves the player's world.transform.
type Run struct {
	route    Route
	m        Map
	space    flat.Space
	player   [1]flat.Character
	tiles    []flat.Collider
	live     []uuid.UUID
	previous map[uuid.UUID]bodyInput
	bottom   float32 // the map's floor, see Map.Floor
	done     bool
	res      Result
	h        hash.Hash
	buf      []byte
}

// NewRun returns a run of route that has not started.
func NewRun(route Route) *Run { return &Run{route: route, h: sha256.New()} }

// Clone returns an independent run at the same tick, including the motion
// of platforms, dynamic contacts and the digest of all preceding ticks.
func (r *Run) Clone() (*Run, error) {
	h, ok := r.h.(hash.Cloner)
	if !ok {
		return nil, fmt.Errorf("route hash does not support checkpoints")
	}
	digest, err := h.Clone()
	if err != nil {
		return nil, err
	}
	c := *r
	c.h, c.space = digest, *r.space.Clone()
	c.route, c.live, c.previous = slices.Clone(r.route), slices.Clone(r.live), maps.Clone(r.previous)
	// The map and encoding buffers are rebuilt on every step.
	c.m, c.tiles, c.buf = Map{}, nil, nil
	return &c, nil
}

// Done reports whether the route ended: at a goal, by falling or by
// running out of input.
func (r *Run) Done() bool { return r.done }

// Result returns the route's result so far.
func (r *Run) Result() Result {
	res := r.res
	res.Done = r.done
	r.h.Sum(res.Hash[:0])
	return res
}

// Step runs one tick on the running copy st. Once the route ends it
// changes nothing.
func (r *Run) Step(st world.Store, tick uint64) error {
	return r.step(st, tick, r.route.At(tick), r.route.Len())
}

// StepInput advances a recording by one tick, up to MaxTicks. The same
// simulation and hash drive recorded input and scripted playback.
func (r *Run) StepInput(st world.Store, tick uint64, in Input) error {
	return r.step(st, tick, in, MaxTicks)
}

func (r *Run) step(st world.Store, tick uint64, in Input, limit uint64) error {
	if int(in) >= len(inputs) || inputs[in] == "" {
		return fmt.Errorf("invalid route input %d", in)
	}

	if r.done {
		return nil
	}
	r.tiles = r.tiles[:0]
	if err := r.m.read(st, SideView, &r.tiles); err != nil {
		return err
	}
	c := &r.player[0]
	if tick > 1 && r.m.Player != c.ID {
		return fmt.Errorf("player %s left the map", c.ID)
	}
	e, _ := st.Lookup(r.m.Player)
	// Pin one profile per run so the report describes every recorded tick.
	if r.res.Ticks == 0 {
		m := GetMovement(st, e)
		if err := m.Validate(); err != nil {
			return fmt.Errorf("player %s: %w", r.m.Player, err)
		}
		r.res.Profile = m
	}
	if err := r.syncTiles(st); err != nil {
		// Discard a partially applied batch if the caller repairs the map.
		r.space = flat.Space{}
		r.live = r.live[:0]
		clear(r.previous)
		return err
	}
	if y, found := r.m.floor(); tick == 1 || found {
		r.bottom = y
	}

	body := st.Get(e, physics.CharacterBodyComponentID).(*physics.CharacterBody)
	g := *st.Get(e, world.GlobalTransformComponentID).(*world.GlobalTransform)
	hw, hh := body.Radius*abs(g.Scale[0]), (body.Height+2*body.Radius)*abs(g.Scale[1])/2
	c.ID = r.m.Player
	c.Shape = flat.Box(mgl32.Vec2{hw, hh}).Offset(mgl32.Vec2{0, hh})
	c.Layer, c.Mask = body.Layer, body.Mask
	c.StepHeight, c.MaxSlope, c.SnapLength = body.StepHeight, body.MaxSlope, body.SnapLength
	// Allow for a parent transform's round trip through local space.
	if abs(c.Position[0]-r.m.Feet[0]) > 1e-4 || abs(c.Position[1]-r.m.Feet[1]) > 1e-4 {
		c.Floor, c.OnFloor = uuid.UUID{}, false
	}
	c.Position = r.m.Feet
	c.DropThrough = in&Drop != 0
	c.Push = PushForce
	c.Velocity = r.res.Profile.velocity(c, in)
	if err := r.space.Step(TickSeconds, r.player[:]); err != nil {
		return err
	}
	if err := writePlayer(st, e, g, c, body); err != nil {
		return err
	}

	x, y := c.Position[0], c.Position[1]
	r.res.Ticks, r.res.X, r.res.Y = tick, x, y
	r.buf = binary.LittleEndian.AppendUint64(r.buf[:0], tick)
	r.buf = binary.LittleEndian.AppendUint32(r.buf, math.Float32bits(x))
	r.buf = binary.LittleEndian.AppendUint32(r.buf, math.Float32bits(y))
	r.writeBodies(st)
	r.h.Write(r.buf)
	for _, event := range r.space.Events() {
		if event.Other == c.ID && event.Phase == physics.TriggerEnter {
			r.res.Reached, r.res.GoalTick, r.done = true, tick, true
		}
	}
	if y < r.bottom-FallDepth {
		r.res.Fell, r.done = true, true
	}
	if tick >= limit {
		r.done = true
	}
	return nil
}

func (m Movement) velocity(c *flat.Character, in Input) mgl32.Vec2 {
	v := c.Velocity
	v[0] = 0
	if in&Right != 0 {
		v[0] += m.Speed
	}
	if in&Left != 0 {
		v[0] -= m.Speed
	}
	if in&Jump != 0 && c.OnFloor {
		v[1] = m.JumpSpeed
	}
	v[1] = m.ApplyGravity(v[1], TickSeconds)
	return v
}

func writePlayer(st world.Store, e world.Entity, g world.GlobalTransform, c *flat.Character, body *physics.CharacterBody) error {
	tr := st.Get(e, world.TransformComponentID).(*world.Transform)
	x, y := c.Position[0], c.Position[1]
	if depth, _ := st.Depth(e); depth > 0 {
		parent, _ := st.Lookup(st.Get(e, world.ParentComponentID).(*world.Parent).Entity)
		p := st.Get(parent, world.GlobalTransformComponentID).(*world.GlobalTransform)
		g.Position[0], g.Position[1] = x, y
		local, _, err := world.KeepWorld(*p, g)
		if err != nil {
			return fmt.Errorf("player %s: %w", c.ID, err)
		}
		tr.Position = local.Position
	} else {
		tr.Position[0], tr.Position[1] = x, y
	}
	body.OnFloor = c.OnFloor
	body.FloorNormal = mgl32.Vec3{c.FloorNormal[0], c.FloorNormal[1], 0}
	body.Velocity = mgl32.Vec3{c.Velocity[0], c.Velocity[1], 0}
	st.Touch()
	return nil
}

// syncTiles keeps the same space between steps. A pose change must use
// Move so a kinematic platform carries its rider and a moving trigger
// sees everything along its path. A shape or layer edit replaces a tile.
func (r *Run) syncTiles(st world.Store) error {
	if len(r.m.Bodies) > 0 {
		if err := r.space.SetGravity(mgl32.Vec2{0, -Gravity}); err != nil {
			return err
		}
		if r.previous == nil {
			r.previous = make(map[uuid.UUID]bodyInput)
		}
	}
	j := 0
	for _, id := range r.live {
		for j < len(r.tiles) && r.tiles[j].ID.Compare(id) < 0 {
			j++
		}
		if j == len(r.tiles) || r.tiles[j].ID != id {
			r.space.Remove(id)
			delete(r.previous, id)
		}
	}
	r.live = r.live[:0]
	j = 0
	for _, f := range r.tiles {
		r.live = append(r.live, f.ID)
		if j < len(r.m.Bodies) && r.m.Bodies[j] == f.ID {
			j++
			if err := r.syncBody(st, f); err != nil {
				return err
			}
			continue
		}
		if _, wasBody := r.previous[f.ID]; wasBody {
			r.space.Remove(f.ID)
			delete(r.previous, f.ID)
		}
		if old, ok := r.space.Collider(f.ID); ok {
			if old == f {
				continue
			}
			old.Position, old.Rotation = f.Position, f.Rotation
			if old == f {
				if err := r.space.Move(f.ID, f.Position, f.Rotation); err != nil {
					return err
				}
				continue
			}
			r.space.Remove(f.ID)
		}
		if err := r.space.Add(f); err != nil {
			return err
		}
	}
	return nil
}
