package presence

import (
	"errors"
	"fmt"
	"slices"
	"uuid"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/trogonengine/trogon/actors/characters"
	"github.com/trogonengine/trogon/foundation/core"
	"github.com/trogonengine/trogon/foundation/core/contracts/world"
	"github.com/trogonengine/trogon/foundation/core/exact"
)

// Cast answers questions about the characters of one world: the resource
// [Of] returns. It reads the components as they are now. Use it on the
// goroutine that drives the App.
//
//god3:world
type Cast struct {
	p *Plugin
	w *core.World

	// What the simulation half saw in its last tick, to know when a piece
	// may have lost its character. A restored world has another epoch.
	roster []rosterEntry
	epoch  uint64
	swept  bool
	logged map[refusal]bool
}

// refusal is something wrong that was logged.
type refusal struct {
	entity         uuid.UUID
	preset, script core.Text
	motion         core.Text // only one that is unknown
}

// Of returns the Cast of a world, which every world has once the plugin
// runs.
func Of(w *core.World) (*Cast, bool) { return w.Resource[*Cast]() }

func (c *Cast) character(id uuid.UUID) (*Character, bool) {
	s, ok := world.StoreOf(c.w)
	if !ok {
		return nil, false
	}
	e, ok := s.Lookup(id)
	if !ok {
		return nil, false
	}
	ch := world.Read[Character](nil, s).Get(e)
	return ch, ch != nil
}

// Err returns why a character is not what its component asks for: the
// preset, part, morph, script or motion that is unknown, or a skin that
// cannot be drawn. It names the entity, and is nil for one without a
// character.
func (c *Cast) Err(id uuid.UUID) error {
	ch, ok := c.character(id)
	if !ok {
		return nil
	}
	p, err := c.p.cat.preset(ch.Preset)
	if p != nil {
		err = errors.Join(c.p.cat.performance(p, ch.Preset, ch.Script).err, c.p.draw.err(p))
		if m := p.rig.motion; m != nil {
			err = errors.Join(err, m.err(ch))
		}
	}
	if err != nil {
		return c.refuse(id, err)
	}
	return nil
}

func (c *Cast) refuse(id uuid.UUID, err error) error {
	return fmt.Errorf("%s: entity %s of world %q: %w", ID, id, c.w.Name(), err)
}

// Frame writes the face that a character has at its cursor to dst, reusing
// its weights. It reports false without a character or with a refused
// preset.
func (c *Cast) Frame(id uuid.UUID, dst *characters.Frame) bool {
	ch, ok := c.character(id)
	if !ok {
		return false
	}
	p, _ := c.p.cat.preset(ch.Preset)
	if p == nil {
		return false
	}
	f := c.p.cat.performance(p, ch.Preset, ch.Script)
	f.Sample(f.at(ch.Cursor, c.rate()), dst)
	return true
}

// Done reports whether a character's script has come to its end, or there
// is none. A script that loops never does.
func (c *Cast) Done(id uuid.UUID) bool {
	ch, ok := c.character(id)
	if !ok {
		return true
	}
	p, _ := c.p.cat.preset(ch.Preset)
	if p == nil {
		return true
	}
	f := c.p.cat.performance(p, ch.Preset, ch.Script)
	return f.end == 0 || !ch.Loop && ch.Current == ch.Script && ch.Cursor >= ticks(f.end, c.rate())
}

// MotionDone reports whether a character's Motion has played to its end,
// or it has none that plays. One that loops never ends.
func (c *Cast) MotionDone(id uuid.UUID) bool {
	ch, ok := c.character(id)
	if !ok {
		return true
	}
	p, _ := c.p.cat.preset(ch.Preset)
	return p == nil || p.rig.motion == nil || c.p.cfg.Still || p.rig.motion.done(ch)
}

func (c *Cast) rate() int { return c.w.App().Clock().TickRate() }

// Joints appends the entities of a character's joints to dst, in the order
// of [Rig.Joints], with the zero Entity for one that is not there. Handles
// stay good until the character's preset changes or a checkpoint is
// restored.
func (c *Cast) Joints(id uuid.UUID, dst []world.Entity) []world.Entity {
	ch, ok := c.character(id)
	if !ok {
		return dst
	}
	p, _ := c.p.cat.preset(ch.Preset)
	if p == nil {
		return dst
	}
	s, _ := world.StoreOf(c.w)
	dst = slices.Grow(dst, len(p.rig.joints))
	for i := range p.rig.joints {
		e, _ := s.Lookup(pieceID(JointPiece, id, p.rig.joints[i].seed))
		dst = append(dst, e)
	}
	return dst
}

// Turn is the rotation of a gaze, Character.Eyes or Head, in the character's
// glTF frame: +Y up, +Z forward and +X to the character's left. For a joint
// whose rest rotation in that frame is r, and t the turn, the local rotation
// at rest times r⁻¹·t·r looks there.
func Turn(gaze mgl32.Vec2) mgl32.Quat {
	half := func(a float32) (sin, cos float32) {
		s, c := exact.Sincos(float64(a) / 2)
		return float32(s), float32(c)
	}
	ys, yc := half(gaze[0])
	ps, pc := half(-gaze[1])
	return mgl32.Quat{W: yc * pc, V: mgl32.Vec3{yc * ps, ys * pc, -ys * ps}}
}
