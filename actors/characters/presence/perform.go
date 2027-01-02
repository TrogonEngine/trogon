package presence

import (
	"errors"
	"math"
	"time"
	"uuid"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/trogonengine/trogon/actors/characters"
	"github.com/trogonengine/trogon/foundation/core"
	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
	"github.com/trogonengine/trogon/foundation/core/contracts/world"
)

// performer is the simulation half. What it holds is scratch, so that a tick
// allocates nothing; the store, the views and the buffer are borrowed for
// the length of one.
type performer struct {
	p    *Plugin
	jobs []job
	face characters.Frame

	store     world.Store                                     //god3:borrowed
	buf       *world.CommandBuffer                            //god3:borrowed
	chars     world.View[Character, *Character]               //god3:borrowed
	pieces    world.View[Piece, *Piece]                       //god3:borrowed
	weights   world.View[gfx.MorphWeights, *gfx.MorphWeights] //god3:borrowed
	drawn     bool                                            // the world has gfx.mesh_instance
	morphs    bool                                            // the world has gfx.morph_weights
	written   bool                                            // weights is a view to write
	owner     uuid.UUID
	ownerPre  *preset
	withChar  []core.ComponentID
	withPiece []core.ComponentID
	visitChar func(world.Entity) bool
	visitPart func(world.Entity) bool
}

type job struct {
	e  world.Entity
	id uuid.UUID
	ch Character
}

func (t *performer) init(p *Plugin) {
	t.p = p
	t.withChar = []core.ComponentID{CharacterComponentID}
	t.withPiece = []core.ComponentID{PieceComponentID}
	t.visitChar = func(e world.Entity) bool {
		t.jobs = append(t.jobs, job{e, t.store.ID(e), *t.chars.Get(e)})
		return true
	}
	t.visitPart = t.sweep
}

// run is the FixedUpdate system.
func (t *performer) run(ctx *core.SystemCtx, w *core.World, s world.Store) {
	t.tick(ctx, w, s, ctx.Time().TickRate)
}

// tick is run at a tick rate; ctx is nil outside systems.
func (t *performer) tick(ctx *core.SystemCtx, w *core.World, s world.Store, rate int) {
	c, ok := Of(w)
	if !ok {
		return
	}
	t.store, t.buf, t.jobs = s, world.Commands(ctx, w), t.jobs[:0]
	t.chars, t.pieces = world.Read[Character](ctx, s), world.Read[Piece](ctx, s)
	_, t.drawn = s.Types().ByID(gfx.MeshInstanceComponentID)
	_, t.morphs = s.Types().ByID(gfx.MorphWeightsComponentID)
	t.written = false
	if t.morphs {
		t.weights = world.Read[gfx.MorphWeights](ctx, s)
	}
	s.Each(t.withChar, t.visitChar)

	writing, sweep := false, c.changed(t.jobs)
	for i := range t.jobs {
		j := &t.jobs[i]
		was := j.ch
		pre := t.step(c, j, rate)
		key := uint64(0)
		if pre != nil {
			key = pre.key
		}
		if j.ch.Built != key {
			sweep, j.ch.Built = true, key
			if pre != nil {
				t.build(pre, j.id)
			}
		}
		if pre != nil {
			t.write(ctx, pre, j.id)
		}
		if j.ch != was {
			if !writing {
				writing, t.chars = true, world.Write[Character](ctx, s)
			}
			*t.chars.Get(j.e) = j.ch
		}
	}
	if sweep {
		t.owner, t.ownerPre = uuid.UUID{}, nil
		s.Each(t.withPiece, t.visitPart)
	}
	t.store, t.buf, t.ownerPre = nil, nil, nil
	t.chars, t.pieces = world.View[Character, *Character]{}, world.View[Piece, *Piece]{}
	t.weights = world.View[gfx.MorphWeights, *gfx.MorphWeights]{}
}

type rosterEntry struct {
	id     uuid.UUID
	preset core.Text
}

// changed reports whether there are other characters than in the last tick,
// or this is the first since the world was made or restored.
func (c *Cast) changed(jobs []job) bool {
	same := c.swept && c.epoch == c.w.Epoch() && len(jobs) == len(c.roster)
	c.swept, c.epoch = true, c.w.Epoch()
	for i := 0; same && i < len(jobs); i++ {
		same = rosterEntry{jobs[i].id, jobs[i].ch.Preset} == c.roster[i]
	}
	if same {
		return false
	}
	c.roster = c.roster[:0]
	for i := range jobs {
		c.roster = append(c.roster, rosterEntry{jobs[i].id, jobs[i].ch.Preset})
	}
	return true
}

// step moves a character on by one tick and leaves its face in t.face. It
// returns the preset, nil without one.
func (t *performer) step(c *Cast, j *job, rate int) *preset {
	ch := &j.ch
	pre, err := t.p.cat.preset(ch.Preset)
	wrong := refusal{entity: j.id, preset: ch.Preset, script: ch.Script}
	if pre == nil {
		ch.Eyes, ch.Head = mgl32.Vec2{}, mgl32.Vec2{}
	} else {
		f := t.p.cat.performance(pre, ch.Preset, ch.Script)
		err = f.err
		f.advance(ch, rate)
		f.Sample(f.at(ch.Cursor, rate), &t.face)
		ch.Eyes = mgl32.Vec2{float32(t.face.Eyes.Yaw), float32(t.face.Eyes.Pitch)}
		ch.Head = mgl32.Vec2{float32(t.face.Head.Yaw), float32(t.face.Head.Pitch)}
		if m := pre.rig.motion; m != nil && !t.p.cfg.Still {
			m.advance(ch, rate)
			wrong.motion = m.unknown(ch)
		}
	}
	if (err != nil || wrong.motion != 0) && !c.logged[wrong] {
		if c.logged == nil {
			c.logged = map[refusal]bool{}
		}
		c.logged[wrong] = true
		if wrong.motion != 0 {
			err = errors.Join(err, pre.rig.motion.err(ch))
		}
		t.p.cfg.Log.Error("character refused", "err", c.refuse(j.id, err))
	}
	return pre
}

// advance moves the cursor on by a tick, or to where it was set.
func (f *performance) advance(ch *Character, rate int) {
	end := ticks(f.end, rate)
	switch {
	case ch.Current != ch.Script:
		if ch.Current != 0 {
			ch.Cursor = 0
		}
		ch.Current = ch.Script
	case ch.Playing && ch.Cursor < end:
		if ch.Cursor++; ch.Loop && ch.Cursor == end {
			ch.Cursor = 0
		}
	case ch.Playing && ch.Loop:
		ch.Cursor = 0
	}
	ch.Cursor = min(ch.Cursor, end)
}

// at is the time of a cursor, the end itself for the last one.
func (f *performance) at(cursor uint64, rate int) time.Duration {
	r := uint64(rate)
	if cursor/r > math.MaxInt64/uint64(time.Second)-1 {
		return f.end
	}
	return min(f.end, time.Duration(cursor/r*uint64(time.Second)+cursor%r*uint64(time.Second)/r))
}

// ticks is a time in ticks, rounded up.
func ticks(d time.Duration, rate int) uint64 {
	r, second := uint64(rate), uint64(time.Second)
	return uint64(d)/second*r + (uint64(d)%second*r+second-1)/second
}

// values are the weights of a part's targets in t.face.
func (t *performer) values(m *member) gfx.MorphWeights {
	mw := gfx.MorphWeights{Targets: m.targets}
	for i, k := range m.controls {
		mw.SetAt(i, float32(t.face.Weights[k].Value))
	}
	return mw
}

// write brings the weights of the parts in line with t.face.
func (t *performer) write(ctx *core.SystemCtx, pre *preset, id uuid.UUID) {
	if !t.morphs {
		return
	}
	for i := range pre.parts {
		m := &pre.parts[i]
		if len(m.controls) == 0 {
			continue
		}
		e, ok := t.store.Lookup(pieceID(PartPiece, id, m.seed))
		if !ok {
			continue // gameplay took it off
		}
		have := t.weights.Get(e)
		if have == nil {
			continue
		}
		if want := t.values(m); *have != want {
			if !t.written {
				t.written, t.weights = true, world.Write[gfx.MorphWeights](ctx, t.store)
				have = t.weights.Get(e)
			}
			*have = want
		}
	}
}

// build queues the pieces of a preset that are not there. Those that are,
// shared with the last preset, stay as they are.
func (t *performer) build(pre *preset, id uuid.UUID) {
	for i := range pre.rig.joints {
		j := &pre.rig.joints[i]
		parent := id
		if j.parent >= 0 {
			parent = pieceID(JointPiece, id, pre.rig.joints[j.parent].seed)
		}
		t.spawn(id, parent, j.seed, JointPiece, j.name, j.rest)
	}
	for i := range pre.parts {
		m := &pre.parts[i]
		parent := id
		if m.attach >= 0 {
			parent = pieceID(JointPiece, id, pre.rig.joints[m.attach].seed)
		}
		r, ok := t.spawn(id, parent, m.seed, PartPiece, m.name, m.place)
		if !ok {
			continue
		}
		if t.drawn {
			t.add(r, m.look)
		}
		if t.morphs && len(m.controls) > 0 {
			mw := t.values(m)
			t.add(r, writes(&mw))
		}
	}
}

// spawn queues a piece, unless it is there.
func (t *performer) spawn(id, parent, seed uuid.UUID, kind uint8, name core.Text, at []write) (world.Ref, bool) {
	piece := pieceID(kind, id, seed)
	if _, ok := t.store.Lookup(piece); ok {
		return world.Ref{}, false
	}
	r := t.buf.SpawnID(piece)
	t.add(r, at)
	t.buf.Add(r, world.ParentComponentID)
	t.buf.Set(r, world.ParentComponentID, 1, core.UUIDValue(parent))
	t.buf.Add(r, PieceComponentID)
	t.buf.Set(r, PieceComponentID, 1, core.UUIDValue(id))
	t.buf.Set(r, PieceComponentID, 2, core.UintValue(uint64(kind)))
	t.buf.Set(r, PieceComponentID, 3, core.TextValue(name))
	return r, true
}

// add queues a component with its fields.
func (t *performer) add(r world.Ref, fields []write) {
	t.buf.Add(r, fields[0].component)
	for _, f := range fields {
		t.buf.Set(r, f.component, f.field, f.value)
	}
}

// sweep queues the end of a piece that its character does not have, or that
// has no character.
func (t *performer) sweep(e world.Entity) bool {
	pc := t.pieces.Get(e)
	if pc.Character != t.owner {
		t.owner, t.ownerPre = pc.Character, nil
		if o, ok := t.store.Lookup(pc.Character); ok {
			if ch := t.chars.Get(o); ch != nil {
				t.ownerPre, _ = t.p.cat.preset(ch.Preset)
			}
		}
	}
	id := t.store.ID(e)
	if t.ownerPre != nil {
		if seed, ok := t.ownerPre.seeds[pieceKey{pc.Kind, pc.Name}]; ok && pieceID(pc.Kind, pc.Character, seed) == id {
			return true
		}
	}
	t.buf.Destroy(world.RefID(id))
	return true
}
