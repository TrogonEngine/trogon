package studio

import (
	"errors"
	"fmt"
	"log/slog"
	"math"
	"time"
	"uuid"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/trogonengine/trogon/authoring/editor/design/map2d"
	"github.com/trogonengine/trogon/authoring/editor/workspace/project"
	"github.com/trogonengine/trogon/content/assets"
	"github.com/trogonengine/trogon/environment/worlds/terrain"
	"github.com/trogonengine/trogon/foundation/core"
	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
	"github.com/trogonengine/trogon/foundation/core/contracts/physics"
	"github.com/trogonengine/trogon/foundation/core/contracts/platform"
	"github.com/trogonengine/trogon/foundation/core/contracts/world"
	"github.com/trogonengine/trogon/foundation/core/store"
	sim "github.com/trogonengine/trogon/simulation/physics"
)

// Play without a game program still lets bodies fall and the player walk in
// 3D. The simulation runs in an app of its own, on a copy of what the running
// scene has of it: Studio's own app may hold the same plugin for the agents
// of a game, and the 2D views move their bodies by other rules.
type sim3D struct {
	app    *core.App
	st     world.Store
	w      *core.World
	ground func() (*terrain.Map, bool)
	tiles  map[[2]int]uuid.UUID
	told   bool   // what the first tick refused is known
	why    string // about what stays where it is

	// moving are the objects that the simulation changes, as of the last
	// push of the whole copy.
	moving []moving
	inputs simInputs
	seen   playMark // the running copy as the last tick left it

	player, camera uuid.UUID
	keys           uint8 // that are down
	leap           bool
	free           bool           // Tab gave the view and the keys back
	before         project.Camera // the view that Play took over
	eyes           project.Camera // of the player, while the 2D view is in front
}

// moving is an object in the running copy and in the simulation.
type moving struct{ play, sim world.Entity }

// A script can change values on every tick while leaving the same objects
// and components in both stores. Remember where to copy, never the values
// or pointers into component storage.
type simInput struct {
	moving
	component core.ComponentID
}

type simInputs struct {
	play, sim     *store.Store
	playAt, simAt uint64
	parts         []simInput
}

func (in *simInputs) valid(play, sim world.Store) bool {
	return in.play != nil && in.sim != nil && play == in.play && sim == in.sim &&
		!in.play.StructureChangedSince(in.playAt) && !in.sim.StructureChangedSince(in.simAt)
}

// playMark tells whether anything but the simulation touched the running copy.
type playMark struct {
	changes   uint64
	refreshes uint64
}

// quiet reports whether only the simulation changed the running copy since
// its last tick. Then most of the scene is as it was.
func (e *studio) quiet(play world.Store) bool {
	return e.sim != nil && e.sim.seen == playMark{play.Changes(), e.refreshes}
}

// ticked follows a tick of the running copy. Only changes of the simulation
// may be in it for the next one to be quiet.
func (e *studio) ticked() {
	if e.sim == nil {
		return
	}
	e.sim.seen = playMark{}
	if e.play.Animations == nil && e.play.Scripts == nil && (e.play.Graphs == nil || e.play.Graphs.Count == 0) {
		e.sim.seen = playMark{e.play.Store().Changes(), e.refreshes}
	}
}

var simParts = [...]core.ComponentID{world.TransformComponentID, physics.ColliderComponentID, physics.CharacterBodyComponentID, physics.RigidBodyComponentID, physics.JointComponentID}

const (
	walkAhead uint8 = 1 << iota
	walkBack
	walkLeft
	walkRight
	walkJump
)

var walkKeys = map[platform.Key]uint8{
	platform.KeyW: walkAhead, platform.KeyUp: walkAhead, platform.KeyS: walkBack, platform.KeyDown: walkBack,
	platform.KeyA: walkLeft, platform.KeyLeft: walkLeft, platform.KeyD: walkRight, platform.KeyRight: walkRight, platform.KeySpace: walkJump,
}

// simulation returns the step of Play for a 3D scene with something to
// simulate, or nil.
func (e *studio) simulation() project.Step {
	if e.flat || e.layout != nil || e.program != nil || e.char.on || e.scene == nil {
		return nil
	}
	st, moves := e.store(), false
	for i := range st.Len() {
		obj := st.At(i)
		moves = moves || st.Has(obj, physics.RigidBodyComponentID) || st.Has(obj, physics.CharacterBodyComponentID)
	}
	if !moves {
		return nil
	}
	return func(play world.Store, _ uint64) error {
		quiet := e.quiet(play)
		if err := e.prepareSimulation(); err != nil {
			return err
		}
		if e.sim.app.Clock().Tick() == 0 {
			e.beginWalk(play)
		}
		if f := e.restoring; f != nil {
			e.sim.keys, e.sim.leap, e.sim.free = f.Keys, f.Leap, f.Free
			e.view.yaw, e.view.pitch = f.Yaw, f.Pitch
			defer func() { e.sim.keys = 0 }()
		} else if l := e.runtimeMCP; l != nil && l.driving {
			free := e.sim.free
			e.sim.keys, e.sim.free, e.sim.leap = l.keys, false, false
			if x, y := l.app.Input().Snapshot().Motion(); (x != 0 || y != 0) && e.sim.player != (uuid.UUID{}) {
				e.view.turnHead(-x*.003, y*.003)
			}
			defer func() { e.sim.keys, e.sim.free = 0, free }()
		}
		e.nextInput = previewInput{Keys: e.sim.keys, Leap: e.sim.leap, Free: e.sim.free, Yaw: e.view.yaw, Pitch: e.view.pitch}
		return e.sim.step(play, e.view.yaw, quiet)
	}
}

// A checkpoint at spawn needs the empty physics world. The first actual
// tick still takes the camera and binds the player, including after rewind.
func (e *studio) prepareSimulation() error {
	if e.sim != nil {
		return nil
	}
	var src assets.Source
	if e.library != nil {
		src = e.library
	}
	s, err := newSim3D(src, e.log)
	if err != nil {
		return err
	}
	s.ground = e.view.terrain
	e.sim = s
	return nil
}

func newSim3D(src assets.Source, log *slog.Logger) (*sim3D, error) {
	plugins := []core.Plugin{store.NewSimulation(), sim.NewPlugin()}
	if src != nil {
		plugins = append(plugins, assets.NewPlugin(assets.Config{Source: src, DisableMods: true, Log: log}))
	}
	s := &sim3D{app: core.NewApp(plugins...), tiles: map[[2]int]uuid.UUID{}}
	if err := s.app.Start(); err != nil {
		return nil, err
	}
	s.app.Clock().SetPaused(true) // it ticks when Play does
	w, err := s.app.CreateWorld(core.WorldConfig{Name: "play", Mode: core.WorldPlay})
	if err != nil {
		return nil, errors.Join(err, s.app.Shutdown())
	}
	s.w = w
	s.st, _ = world.StoreOf(w)
	return s, nil
}

// step carries the running copy into the simulation, runs a tick there and
// brings back what moved. The copy stays the truth: what the user or a graph
// changed in it counts. If quiet, nobody changed anything since the last tick.
func (s *sim3D) step(play world.Store, yaw float32, quiet bool) error {
	s.drive(play, yaw)
	push := s.push
	if quiet {
		push = s.pushDriven
	}
	if err := push(play); err != nil {
		return err
	}
	s.floor(play)
	s.app.Clock().RequestTicks(1)
	if err := s.app.Frame(time.Millisecond); err != nil {
		return err
	}
	s.pull(play)
	if space, ok := physics.SpaceOf(s.w); ok && !s.told {
		if list := space.Refused(); len(list) > 0 {
			s.told, s.why = true, nameOf(play, list[0].Body)+" does not fall: "+list[0].Reason
		}
	}
	return nil
}

func nameOf(st world.Store, id uuid.UUID) string {
	if obj, ok := st.Lookup(id); ok {
		if n, ok := st.Get(obj, world.NameComponentID).(*world.Name); ok && n.Text.String() != "" {
			return n.Text.String()
		}
	}
	return id.String()[28:]
}

// carry copies a component into to, removing it if the source is nil.
// It reports whether something changed.
func carry(old any, to world.Store, b world.Entity, c core.ComponentID) (bool, error) {
	if old == nil {
		if !to.Has(b, c) {
			return false, nil
		}
		return true, to.Remove(b, c)
	}
	now, fresh := to.Get(b, c), false
	if now == nil {
		var err error
		if now, err = to.Add(b, c); err != nil {
			return false, err
		}
		fresh = true
	}
	switch v := old.(type) {
	case *world.Transform:
		return carryValue(v, now, fresh), nil
	case *world.Parent:
		return carryValue(v, now, fresh), nil
	case *physics.Collider:
		return carryValue(v, now, fresh), nil
	case *physics.CharacterBody:
		return carryValue(v, now, fresh), nil
	case *physics.RigidBody:
		return carryValue(v, now, fresh), nil
	case *physics.Joint:
		return carryValue(v, now, fresh), nil
	}
	return false, fmt.Errorf("component %d is not simulated", c)
}

func carryValue[T comparable](v *T, to any, fresh bool) bool {
	now := to.(*T)
	if *now == *v {
		return fresh
	}
	*now = *v
	return true
}

// carryParts copies everything but the parent. Only full pushes rebuild
// the list of inputs and the set of objects the simulation can move.
func (s *sim3D) carryParts(play world.Store, pair moving, full bool) (bool, error) {
	changed, moves := false, false
	for _, c := range simParts {
		part := play.Get(pair.play, c)
		did, err := carry(part, s.st, pair.sim, c)
		if err != nil {
			return false, err
		}
		changed = changed || did
		if full && part != nil {
			s.inputs.parts = append(s.inputs.parts, simInput{pair, c})
			switch c {
			case physics.RigidBodyComponentID, physics.CharacterBodyComponentID, physics.JointComponentID:
				moves = true
			}
		}
	}
	if moves {
		s.moving = append(s.moving, pair)
	}
	return changed, nil
}

// pushDriven is push when only the player and its camera can have changed.
func (s *sim3D) pushDriven(play world.Store) error {
	changed := false
	for _, id := range [...]uuid.UUID{s.player, s.camera} {
		from, ok := play.Lookup(id)
		if !ok {
			continue
		}
		to, ok := s.st.Lookup(id)
		if !ok {
			continue
		}
		did, err := s.carryParts(play, moving{from, to}, false)
		if err != nil {
			return err
		}
		changed = changed || did
	}
	if changed {
		s.st.Touch()
	}
	return nil
}

func (s *sim3D) push(play world.Store) error {
	changed, moved := false, false
	if s.inputs.valid(play, s.st) {
		for _, part := range s.inputs.parts {
			c := part.component
			did, err := carry(play.Get(part.play, c), s.st, part.sim, c)
			if err != nil {
				return err
			}
			changed = changed || did
			moved = moved || did && c == world.ParentComponentID
		}
	} else {
		var err error
		changed, moved, err = s.match(play)
		if err != nil {
			return err
		}
	}
	if moved {
		s.st.HierarchyChanged()
	}
	if changed || moved {
		s.st.Touch()
	}
	return nil
}

func (s *sim3D) match(play world.Store) (changed, moved bool, err error) {
	// Commit the two revisions only after the entire copy succeeded.
	s.inputs = simInputs{parts: s.inputs.parts[:0]}
	s.moving = s.moving[:0]
	// First what is gone, so that its ID can come back.
	for i := s.st.Len() - 1; i >= 0; i-- {
		obj := s.st.At(i)
		if _, ok := play.Lookup(s.st.ID(obj)); !ok {
			if err := s.st.Destroy(obj); err != nil {
				return false, false, err
			}
		}
	}
	for i := range play.Len() {
		from := play.At(i)
		if !play.Has(from, world.TransformComponentID) {
			continue
		}
		to, ok := s.st.Lookup(play.ID(from))
		if !ok {
			if to, err = s.st.Spawn(play.ID(from)); err != nil {
				return false, false, err
			}
		}
		pair := moving{from, to}
		parent := play.Get(from, world.ParentComponentID)
		did, err := carry(parent, s.st, to, world.ParentComponentID)
		if err != nil {
			return false, false, err
		}
		moved = moved || did
		if parent != nil {
			s.inputs.parts = append(s.inputs.parts, simInput{pair, world.ParentComponentID})
		}
		if did, err = s.carryParts(play, pair, true); err != nil {
			return false, false, err
		}
		changed = changed || did
	}
	s.inputs.play, _ = play.(*store.Store)
	s.inputs.sim, _ = s.st.(*store.Store)
	s.inputs.playAt, s.inputs.simAt = play.Changes(), s.st.Changes()
	return changed, moved, nil
}

func (s *sim3D) pull(play world.Store) {
	changed := false
	for _, m := range s.moving {
		// A joint can break.
		for _, c := range [...]core.ComponentID{world.TransformComponentID, physics.RigidBodyComponentID, physics.CharacterBodyComponentID, physics.JointComponentID} {
			// Both sides have the same components here.
			if did, err := carry(s.st.Get(m.sim, c), play, m.play, c); err == nil && did {
				changed = true
			}
		}
	}
	if changed {
		play.Touch()
	}
}

// floor puts pieces of the terrain under what moves.
func (s *sim3D) floor(play world.Store) {
	if s.ground == nil {
		return
	}
	m, ok := s.ground()
	if !ok {
		return
	}
	space, ok := physics.SpaceOf(s.w)
	if !ok {
		return
	}
	const side, samples = 32, 33
	near := map[[2]int]bool{}
	for _, m := range s.moving {
		obj := m.play
		if !play.Has(obj, physics.RigidBodyComponentID) && !play.Has(obj, physics.CharacterBodyComponentID) {
			continue // a joint
		}
		g, ok := play.Get(obj, world.GlobalTransformComponentID).(*world.GlobalTransform)
		if !ok || !(math.Abs(float64(g.Position[0])) < 1e6 && math.Abs(float64(g.Position[2])) < 1e6) {
			continue
		}
		x, z := int(math.Floor(float64(g.Position[0]/side))), int(math.Floor(float64(g.Position[2]/side)))
		for dx := -1; dx <= 1; dx++ {
			for dz := -1; dz <= 1; dz++ {
				near[[2]int{x + dx, z + dz}] = true
			}
		}
	}
	for at, id := range s.tiles {
		if !near[at] {
			space.RemoveGround(id)
			delete(s.tiles, at)
		}
	}
	for at := range near {
		if s.tiles[at] != (uuid.UUID{}) {
			continue
		}
		g := physics.Ground{Origin: vec{float32(at[0] * side), 0, float32(at[1] * side)}, Spacing: 1, Width: samples, Depth: samples, Heights: make([]float32, samples*samples), Layer: 1}
		known := true
		for j := range samples {
			for i := range samples {
				h, ok := m.Height(g.Origin[0]+float32(i), g.Origin[2]+float32(j))
				known = known && ok
				g.Heights[j*samples+i] = h
			}
		}
		if id := uuid.NewV4(); known && space.SetGround(id, g) == nil {
			s.tiles[at] = id
		}
	}
}

// drive sets the speed of the player from the keys.
func (s *sim3D) drive(play world.Store, yaw float32) {
	obj, ok := play.Lookup(s.player)
	if !ok {
		return
	}
	b, ok := play.Get(obj, physics.CharacterBodyComponentID).(*physics.CharacterBody)
	if !ok {
		return
	}
	m := map2d.GetMovement(play, obj)
	var way vec
	if !s.free {
		pull := func(plus, minus uint8) (v float32) {
			if s.keys&plus != 0 {
				v++
			}
			if s.keys&minus != 0 {
				v--
			}
			return v
		}
		way = vec{pull(walkRight, walkLeft), 0, -pull(walkAhead, walkBack)}
		if way != (vec{}) {
			way = mgl32.QuatRotate(yaw, vec{0, 1, 0}).Rotate(way.Normalize()).Mul(m.Speed)
		}
		if tr, ok := play.Get(obj, world.TransformComponentID).(*world.Transform); ok && !play.Has(obj, world.ParentComponentID) {
			tr.Rotation = mgl32.QuatRotate(yaw, vec{0, 1, 0})
		}
	}
	rise := b.Velocity[1]
	if b.OnFloor {
		rise = 0
		if (s.leap || s.keys&walkJump != 0) && !s.free {
			rise = m.JumpSpeed
		}
	}
	s.leap = false
	b.Velocity = vec{way[0], m.ApplyGravity(rise, map2d.TickSeconds), way[2]}
	play.Touch()
}

// beginWalk finds the first player of the running copy and gives it the view.
func (e *studio) beginWalk(play world.Store) {
	s := e.sim
	for i := range play.Len() {
		if obj := play.At(i); play.Has(obj, physics.CharacterBodyComponentID) {
			s.player = play.ID(obj)
			if g, ok := play.Get(obj, world.GlobalTransformComponentID).(*world.GlobalTransform); ok {
				f := g.Rotation.Rotate(vec{0, 0, -1})
				s.before = e.view.camera3D()
				if e.flat && e.remembers() { // the 2D view came before the first tick
					if was := e.cameras().Scene; was != nil {
						s.before = *was
					}
				}
				s.eyes = s.before
				s.eyes.Ortho, s.eyes.Pitch = false, 1e-4 // 0 stands for the project's default
				if f[0] != 0 || f[2] != 0 {
					s.eyes.Yaw = float32(math.Atan2(float64(-f[0]), float64(-f[2])))
				}
				if !e.flat {
					e.view.setCamera3D(s.eyes)
				}
			}
			e.status = walkHint
			break
		}
	}
	for i := range play.Len() {
		obj := play.At(i)
		if p, ok := play.Get(obj, world.ParentComponentID).(*world.Parent); ok && p.Entity == s.player && play.Has(obj, gfx.CameraComponentID) {
			s.camera = play.ID(obj)
			break
		}
	}
}

// walking reports whether the keys and the view belong to the player.
func (e *studio) walking() bool {
	return e.sim != nil && e.play != nil && e.sim.player != (uuid.UUID{}) && !e.sim.free && !e.flat && e.canLook()
}

const walkHint = "W A S D walks, Space jumps, right-drag looks, Tab lets go"

// follow puts the view at the eyes of the player after a tick.
func (e *studio) follow() {
	s := e.sim
	if s == nil {
		return
	}
	if s.why != "" {
		e.status, s.why = s.why, ""
	}
	if !e.walking() {
		return
	}
	st := e.play.Store()
	obj, ok := st.Lookup(s.camera)
	lift := float32(0)
	if !ok {
		if obj, ok = st.Lookup(s.player); !ok {
			return
		}
		if b, ok := st.Get(obj, physics.CharacterBodyComponentID).(*physics.CharacterBody); ok {
			lift = (b.Height + 2*b.Radius) * .9
		}
	}
	g, ok := st.Get(obj, world.GlobalTransformComponentID).(*world.GlobalTransform)
	if !ok {
		return
	}
	if tr, ok := st.Get(obj, world.TransformComponentID).(*world.Transform); ok && lift == 0 {
		tr.Rotation = mgl32.QuatRotate(-e.view.pitch, vec{1, 0, 0})
		st.Touch()
	}
	e.view.focus = e.view.focus.Add(g.Position.Add(vec{0, lift, 0}).Sub(e.view.farEye()))
}

// walkKey gives a key to the player. Tab frees the view and the keys, and
// takes the player again. While the game is paused, Studio has them.
func (e *studio) walkKey(key platform.Key, ctrl bool) bool {
	s := e.sim
	if s == nil || e.play == nil || e.held || s.player == (uuid.UUID{}) || ctrl || e.flat || e.menu != nil || !e.canLook() || !e.keysFree(false) {
		return false
	}
	if key == platform.KeyTab && e.drag == nil && !e.access.shift {
		s.free, s.keys = !s.free, 0
		e.status = "The view is free    /    Tab takes the player again"
		if !s.free {
			e.status = walkHint
		}
		e.redraw()
		return true
	}
	bit := walkKeys[key]
	if bit == 0 || s.free {
		return false
	}
	s.keys |= bit
	s.leap = s.leap || bit == walkJump
	return true
}

func (e *studio) walkRelease(key platform.Key) {
	if e.sim != nil {
		e.sim.keys &^= walkKeys[key]
	}
}

// endSim ends the simulation once Play is over, however it ended.
func (e *studio) endSim() {
	s := e.sim
	if s == nil || e.play != nil {
		return
	}
	e.sim = nil
	if s.player != (uuid.UUID{}) {
		back := s.before
		if e.flat { // it has a place of its own
			back.Focus, back.Distance = e.view.focus, e.view.distance
		}
		e.view.setCamera3D(back)
	}
	if err := s.app.Shutdown(); err != nil {
		e.log.Error("end the simulation", "error", err)
	}
	e.redraw()
}
