package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"math/rand/v2"
	"time"
	"uuid"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/trogonengine/trogon/foundation/core"
	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
	"github.com/trogonengine/trogon/foundation/core/contracts/physics"
	"github.com/trogonengine/trogon/foundation/core/contracts/world"
	"github.com/trogonengine/trogon/foundation/core/store"
	"github.com/trogonengine/trogon/graphics/render"
	"github.com/trogonengine/trogon/graphics/render/scene/shapes"
	"github.com/trogonengine/trogon/graphics/render/scene/surfaces"
	physicsplugin "github.com/trogonengine/trogon/simulation/physics"
	"github.com/trogonengine/trogon/simulation/physics/rigid"
)

type vec = mgl32.Vec3
type xz = mgl32.Vec2

const (
	side    = 81
	spacing = .125
	row     = 32
	gateZ   = (row - 40.5) * spacing
	dt      = float32(1) / core.DefaultTickRate
)

var gatePos = vec{0, 1, gateZ}
var gateHalf = vec{1.18, 1, .15}
var brazier = vec{-.96, .54, 1.14}

// The hydraulic gate lies on the faces between rows 31 and 32. Only
// the central nineteen faces open, leaving the piers impermeable.
type simulation struct {
	app        *core.App
	store      world.Store
	space      physics.Space
	water      *render.Catchment
	gate       world.Entity
	gateMesh   *gfx.MeshData
	damage     *rigid.Damage
	reeds      [100]surfaces.Plant
	tick       uint64
	fired, out bool
}

func id(x byte) uuid.UUID { return uuid.UUID{6: 0x70, 8: 0x80, 15: x} }

func (s *simulation) solid(n byte, p vec, half vec) (world.Entity, error) {
	e, err := s.store.Spawn(id(n))
	if err != nil {
		return e, err
	}
	t, err := s.store.Add(e, world.TransformComponentID)
	if err != nil {
		return e, err
	}
	*t.(*world.Transform) = world.Transform{Position: p, Rotation: mgl32.QuatIdent(), Scale: vec{1, 1, 1}}
	c, err := s.store.Add(e, physics.ColliderComponentID)
	if err != nil {
		return e, err
	}
	collider := physics.DefaultCollider()
	collider.HalfExtents = half
	*c.(*physics.Collider) = collider
	return e, nil
}

// Use one fixed-step physics world for both interactive and offline playback.
func newSimulation(saved []byte) (*simulation, error) {
	s := &simulation{app: core.NewApp(store.NewPlugin(), physicsplugin.NewPlugin())}
	if err := s.app.Start(); err != nil {
		return nil, err
	}
	if err := s.init(saved); err != nil {
		return nil, errors.Join(err, s.app.Shutdown())
	}
	return s, nil
}

func (s *simulation) init(saved []byte) error {
	s.app.Clock().SetPaused(true)
	w, err := s.app.CreateWorld(core.WorldConfig{Name: "spillway", Mode: core.WorldPlay})
	if err != nil {
		return err
	}
	s.store, _ = world.StoreOf(w)
	s.space, _ = physics.SpaceOf(w)
	if s.gate, err = s.solid(1, gatePos, gateHalf); err != nil {
		return err
	}
	s.gateMesh = shapes.CubeMesh()
	for i := 0; i < len(s.gateMesh.Vertices); i += s.gateMesh.Format.Floats() {
		for k, v := range gateHalf {
			s.gateMesh.Vertices[i+k] *= v
		}
	}
	if _, err = s.solid(2, vec{0, -.25, 0}, vec{6, .25, 6}); err != nil {
		return err
	}
	for i, sign := range []float32{-1, 1} {
		if _, err = s.solid(byte(3+i), vec{sign * 2.85, .55, 0}, vec{.35, .55, 5}); err != nil {
			return err
		}
		if _, err = s.solid(byte(5+i), vec{sign * 1.94, 1.4, gateZ}, vec{.75, 1.4, .57}); err != nil {
			return err
		}
		if _, err = s.solid(byte(7+i), vec{0, .8, sign * 5.1}, vec{3, .8, .1}); err != nil {
			return err
		}
	}
	if _, err = s.solid(9, brazier.Sub(vec{0, .29, 0}), vec{.26, .25, .26}); err != nil {
		return err
	}
	minimum := xz{-5, -5}
	rng := rand.New(rand.NewPCG(52, 523))
	for i := range s.reeds {
		x, z := 1.57+.92*rng.Float32(), .05+4.36*rng.Float32()
		if i%2 == 0 {
			x = -x
		}
		size := .65 + rng.Float32()*.77
		t := pose(vec{x, .02, z}, vec{size, size, size}).Mul4(mgl32.HomogRotate3DY(rng.Float32() * 6))
		inst := part(0, 0, t, vec{.21, .39, .083}.Mul(.55+rng.Float32()))
		inst.MotionID = uint64(i + 1)
		s.reeds[i] = surfaces.Plant{Seed: uint32(i + 1), Evergreen: i%3 == 0, Rest: inst}
	}
	if saved != nil {
		var c checkpoint
		if err := json.Unmarshal(saved, &c); err != nil {
			return err
		}
		if c.Damage == nil || c.Tick < c.Damage.Tick || c.Damage.Source != id(1) || len(c.Bends) != len(s.reeds) {
			return errors.New("invalid spillway checkpoint")
		}
		if s.water, err = render.NewCatchment(minimum, spacing, side, c.Cells); err != nil {
			return err
		}
		if err = c.Damage.Restore(s.store); err != nil {
			return err
		}
		s.damage, s.tick, s.fired, s.out = c.Damage, c.Tick, true, c.Out
		for i, b := range c.Bends {
			s.reeds[i].Bend = b
		}
		return nil
	}
	grid := make([]render.WaterCell, side*side)
	for i := range grid {
		c := &grid[i]
		c.Exposure = 1
		upstream := i/side < row
		switch {
		case i%side < 20 || i%side > 60:
			c.Bed = .95
			if upstream {
				c.Bed = 1.8
			}
		case upstream:
			c.Depth = 1.62
		default:
			c.Depth = .24
		}
	}
	if s.water, err = render.NewCatchment(minimum, spacing, side, grid); err != nil {
		return err
	}
	return s.water.SetBarrier(0, row, side, row, true)
}

type checkpoint struct {
	Tick   uint64
	Damage *rigid.Damage
	Cells  []render.WaterCell
	Out    bool
	Bends  []surfaces.StemBend
}

func (s *simulation) save() ([]byte, error) {
	if s.damage == nil {
		return nil, errors.New("break the gate before saving")
	}
	if err := s.damage.Capture(s.store); err != nil {
		return nil, err
	}
	c := checkpoint{Tick: s.tick, Damage: s.damage, Cells: s.water.Snapshot(), Out: s.out}
	for i := range s.reeds {
		c.Bends = append(c.Bends, s.reeds[i].Bend)
	}
	return json.Marshal(c)
}

func (s *simulation) storm() render.Storm {
	phase := float64(s.tick) * .012
	return render.Storm{Center: xz{3 * float32(math.Sin(phase)), -.2}, Radius: 6.8, Cover: .95, Rain: .65}
}

// Launch a ram from upstream. Only an actual solver contact opens the gate.
func (s *simulation) launch() error {
	if s.fired {
		return nil
	}
	e, err := s.solid(10, vec{0, 1.35, -4}, vec{.24, .24, .42})
	if err != nil {
		return err
	}
	body, err := s.store.Add(e, physics.RigidBodyComponentID)
	if err != nil {
		return err
	}
	b := physics.DefaultRigidBody()
	b.Mass, b.LinearVelocity = 130, vec{0, 0, 10}
	*body.(*physics.RigidBody) = b
	s.fired = true
	return nil
}

func (s *simulation) fracture() error {
	var ids []uuid.UUID
	var seeds []vec
	random := rand.New(rand.NewPCG(351, 82))
	for j := range 4 {
		for i := range 5 {
			ids = append(ids, id(byte(20+len(ids))))
			seeds = append(seeds, vec{(float32(i) - 2 + float32(.6*(random.Float32()-.5))) * .47, (float32(j) - 1.5 + float32(.6*(random.Float32()-.5))) * .5, .08 * (random.Float32() - .5)})
		}
	}
	d, err := rigid.ShatterMesh(s.store, s.gate, s.gateMesh, s.space.Contacts(), 35, 960, ids, seeds, s.tick)
	if err != nil || d == nil {
		return err
	}
	s.damage = d
	ram, _ := s.store.Lookup(id(10))
	if err = s.store.Destroy(ram); err != nil {
		return err
	}
	// Transfer part of the impact momentum and let buoyancy and current
	// determine the motion after the initial separation.
	for _, p := range d.Pieces {
		pos := p.Transform.Position
		push := vec{pos[0] * .55, .45 * pos[1], 1.8 - float32(.6*mgl32.Abs(pos[0]))}
		if err = s.space.ApplyImpulse(p.ID, push.Mul(p.Motion.Mass), pos.Add(vec{.04, .05, 0})); err != nil {
			return err
		}
	}
	return s.water.SetBarrier(31, row, 50, row, false)
}

func (s *simulation) step() error {
	var sweeps [64]surfaces.Sweep
	count := 0
	if s.damage != nil {
		surface := func(x, z float32) (float32, bool) {
			y, d, _, ok := s.water.Sample(x, z)
			return y, ok && d > .002
		}
		for i, p := range s.damage.Pieces {
			e, ok := s.store.Lookup(p.ID)
			if !ok {
				continue
			}
			body, err := rigid.Read(s.store, e)
			if err != nil {
				return err
			}
			pos := body.Transform.Position
			v := s.water.Current(pos[0], pos[2])
			height := float32(math.Cbrt(float64(p.Volume)))
			sweeps[i] = surfaces.Sweep{From: xz{pos[0], pos[2]}, Radius: .7 * height}
			point := rigid.Pontoon{Volume: p.Volume, Height: height}
			if err := body.Float(s.space, []rigid.Pontoon{point}, surface, vec{v[0], 0, v[1]}, 1000, body.Motion.Mass*2); err != nil {
				return err
			}
		}
	}
	s.app.Clock().RequestTicks(1)
	if err := s.app.Frame(time.Millisecond); err != nil {
		return err
	}
	s.tick++
	if refused := s.space.Refused(); len(refused) > 0 {
		return fmt.Errorf("physics refused body %v", refused[0])
	}
	if s.damage != nil {
		for i, p := range s.damage.Pieces {
			e, ok := s.store.Lookup(p.ID)
			if !ok || sweeps[i].Radius == 0 {
				continue
			}
			pos := s.store.Get(e, world.TransformComponentID).(*world.Transform).Position
			if pos[1] > 1.5 {
				continue
			}
			sweeps[count] = sweeps[i]
			sweeps[count].To = xz{pos[0], pos[2]}
			count++
		}
	}
	if s.fired && s.damage == nil && len(s.space.Contacts()) > 0 {
		if err := s.fracture(); err != nil {
			return err
		}
	}
	if err := s.water.Step(dt, render.Forecast{Temperature: 12}, []render.Storm{s.storm()}, .00001); err != nil {
		return err
	}
	y, _, _, _ := s.water.Sample(brazier[0], brazier[2])
	s.out = s.out || y >= brazier[1]
	for i := range s.reeds {
		plant := &s.reeds[i]
		t := plant.Rest.Transform
		_, depth, _, _ := s.water.Sample(t[12], t[14])
		plant.StepWithCurrent(dt, sweeps[:count], s.water.Current(t[12], t[14]), depth/t[5])
	}
	return nil
}
