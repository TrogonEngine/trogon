package presence

import (
	"bytes"
	"cmp"
	"errors"
	"fmt"
	"math"
	"slices"
	"uuid"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/trogonengine/core"
	"github.com/trogonengine/core/contracts/assets"
	"github.com/trogonengine/core/contracts/gfx"
	"github.com/trogonengine/core/contracts/world"
)

// drawer is the drawing half. Scenerender has put the parts in the packet as
// rigid meshes, with their materials and morph weights; those with a skin
// get the mesh that has it and the palette of their character.
type drawer struct {
	p     *Plugin
	on    bool
	app   *core.App
	reg   assets.Registry // nil without assets
	scope assets.ScopeID

	r       gfx.Renderer // what the uploads are on
	skins   map[core.Text]*skin
	w       *core.World // the world drawn in the last frame extracted
	frame   uint64      // that frame
	epoch   uint64
	changes uint64
	alpha   float32
	moving  bool // a joint drawn is between two poses
	tick    uint64
	cast    map[uuid.UUID]*posed
	reach   map[*rig][]float32 // of each joint, see measure

	// Scratch of a frame. The store and the views are borrowed for it.
	store     world.Store                                               //god3:borrowed
	chars     world.View[Character, *Character]                         //god3:borrowed
	pieces    world.View[Piece, *Piece]                                 //god3:borrowed
	global    world.View[world.GlobalTransform, *world.GlobalTransform] //god3:borrowed
	actors    []actor
	index     map[uuid.UUID]int // into actors
	parts     []drawn
	shared    map[poseKey]int32 // first matching actor index plus one
	order     []int32           // actors, the nearest first
	withChar  []core.ComponentID
	visitChar func(world.Entity) bool
}

// skin is the upload of a part with one.
type skin struct {
	part              *part
	mesh, model       assets.Handle
	meshRev, modelRev uint32
	id                gfx.MeshID // 0 until it is made
	err               error      // the last one
}

// actor is a character with skinned parts in the packet.
type actor struct {
	id      uuid.UUID
	rig     *rig
	at      world.GlobalTransform // of its skinned parts
	size    float32               // pixels that a metre of it takes up, at most
	next    int32                 // next actor with this pose key, plus one
	palette uint32                // in the packet, from 1; 0 is none left
}

// posed is what is kept of a character from frame to frame.
type posed struct {
	rig    *rig
	joints []world.Entity // as they were found
	skin   []mgl32.Mat4   // relative to its parts
	tick   uint64         // that skin is of
	key    poseKey
	seen   uint64 // the last frame with it
}

// drawn is an instance of a skinned part.
type drawn struct {
	instance, actor int
	mesh            gfx.MeshID
}

func (d *drawer) init(p *Plugin) {
	d.p, d.skins, d.index = p, map[core.Text]*skin{}, map[uuid.UUID]int{}
	d.cast, d.reach = map[uuid.UUID]*posed{}, map[*rig][]float32{}
	if p.cfg.Crowd.ShareBelow > 0 {
		d.shared = make(map[poseKey]int32)
	}
	d.withChar = []core.ComponentID{CharacterComponentID}
	d.visitChar = d.request
}

// run is the PostUpdate system.
func (d *drawer) run(ctx *core.SystemCtx, w *core.World, s world.Store) {
	pk, ok := ctx.Resource[*gfx.Packets]()
	if !ok || !pk.Extract(ctx.Time()) || d.reg == nil {
		return
	}
	frame := ctx.Time().Frame
	if d.p.cfg.World != "" && w.Name() != d.p.cfg.World || d.p.cfg.World == "" && d.w != nil && d.frame == frame {
		return
	}
	r, ok := ctx.Resource[gfx.Renderer]()
	if !ok || r == nil {
		return // being rebuilt after a lost device
	}
	if r != d.r {
		d.renderer(r)
	}
	if w != d.w || w.Epoch() != d.epoch {
		clear(d.cast)
	}
	d.w, d.frame, d.epoch, d.changes = w, frame, w.Epoch(), s.Changes()
	d.alpha, d.moving, d.tick = ctx.Time().Alpha, false, ctx.Time().Tick
	if w.Mode() != core.WorldPlay {
		return
	}
	d.draw(ctx, s, pk.Back())
}

// draw puts the skins of s on the parts in the packet; ctx is nil outside
// systems.
func (d *drawer) draw(ctx *core.SystemCtx, s world.Store, p *gfx.FramePacket) {
	d.store, d.chars, d.pieces = s, world.Read[Character](ctx, s), world.Read[Piece](ctx, s)
	d.global = world.Read[world.GlobalTransform](ctx, s)
	s.Each(d.withChar, d.visitChar)
	d.upload()
	d.find(p)
	d.pose(p)
	d.store, d.chars, d.pieces = nil, world.View[Character, *Character]{}, world.View[Piece, *Piece]{}
	d.global = world.View[world.GlobalTransform, *world.GlobalTransform]{}
}

// changed is the change source (see gfx.Packets.Extract).
func (d *drawer) changed(t core.FrameTime) bool {
	if d.reg == nil {
		return false
	}
	if d.w == nil || !d.w.Alive() || d.w.Epoch() != d.epoch {
		return true
	}
	if s, ok := world.StoreOf(d.w); !ok || s.Changes() != d.changes {
		return true
	}
	if r, _ := d.app.Resource[gfx.Renderer](); r != d.r {
		return true
	}
	for _, k := range d.skins {
		if d.stale(k) {
			return true
		}
	}
	return d.moving && t.Alpha != d.alpha
}

// renderer goes on with r. It frees the uploads, unless their renderer was
// replaced: then it was closed with them.
func (d *drawer) renderer(r gfx.Renderer) {
	now, _ := d.app.Resource[gfx.Renderer]()
	for _, k := range d.skins {
		if k.id != 0 && d.r != nil && now == d.r {
			_ = d.r.DestroyMesh(k.id)
		}
		k.id, k.meshRev, k.modelRev = 0, 0, 0
	}
	d.r = r
}

// request asks for the assets of a character's skins the first time.
func (d *drawer) request(e world.Entity) bool {
	pre, _ := d.p.cat.preset(d.chars.Get(e).Preset)
	if pre == nil {
		return true
	}
	for i := range pre.parts {
		p := pre.parts[i].part
		if p.skin == (uuid.UUID{}) || d.skins[p.name] != nil {
			continue
		}
		k := &skin{part: p}
		d.skins[p.name] = k
		var err error
		if k.mesh, err = d.reg.Request(d.scope, assets.GUID(p.mesh), assets.KindMesh); err == nil {
			k.model, err = d.reg.Request(d.scope, assets.GUID(p.skin), assets.KindModel)
		}
		d.fail(k, err)
	}
	return true
}

// fail keeps what is wrong with a skin and logs it when it is new.
func (d *drawer) fail(k *skin, err error) {
	if err != nil {
		err = fmt.Errorf("skin of part %q: %w", k.part.name, err)
		if k.err == nil || k.err.Error() != err.Error() {
			d.p.cfg.Log.Error("character skin", "err", fmt.Errorf("%s: %w", ID, err))
		}
	}
	k.err = err
}

// err returns what is wrong with the skins of a preset.
func (d *drawer) err(p *preset) error {
	var errs []error
	for i := range p.parts {
		if k := d.skins[p.parts[i].name]; k != nil {
			errs = append(errs, k.err)
		}
	}
	return errors.Join(errs...)
}

// stale reports whether a skin has something to do: it is loading, or its
// assets have other contents than its upload.
func (d *drawer) stale(k *skin) bool {
	if k.mesh == 0 || k.model == 0 {
		return false
	}
	a, b := d.reg.Status(k.mesh), d.reg.Status(k.model)
	return a.State == assets.StatePending || b.State == assets.StatePending || d.news(k, a, b)
}

func (d *drawer) news(k *skin, mesh, model assets.Status) bool {
	if mesh.State == assets.StateFailed || model.State == assets.StateFailed {
		return k.err == nil
	}
	return mesh.State == assets.StateReady && model.State == assets.StateReady &&
		(mesh.Revision != k.meshRev || model.Revision != k.modelRev)
}

// upload makes the skins whose assets came in or changed. When that fails
// the last good one stays.
func (d *drawer) upload() {
	for _, k := range d.skins {
		if k.mesh == 0 || k.model == 0 {
			continue
		}
		a, b := d.reg.Status(k.mesh), d.reg.Status(k.model)
		if !d.news(k, a, b) {
			continue
		}
		if a.State == assets.StateFailed || b.State == assets.StateFailed {
			d.fail(k, cmp.Or(a.Err, b.Err, errors.New("loading failed")))
			continue
		}
		k.meshRev, k.modelRev = a.Revision, b.Revision
		mesh, _ := d.reg.Mesh(k.mesh)
		model, _ := d.reg.Model(k.model)
		data, warning, err := k.part.skinned(mesh, model)
		if err == nil {
			var id gfx.MeshID
			if id, err = d.r.CreateMesh(&data); err == nil {
				if k.id != 0 {
					_ = d.r.DestroyMesh(k.id)
				}
				k.id, err = id, warning
				d.measure(k.part.rig, &data)
			}
		}
		d.fail(k, err)
	}
}

// find lists the instances of skinned parts in the packet with their
// characters.
func (d *drawer) find(p *gfx.FramePacket) {
	d.actors, d.parts = d.actors[:0], d.parts[:0]
	clear(d.index)
	for i := range p.Instances {
		id := p.Instances[i].Entity
		if [6]byte(id[:6]) != tags[PartPiece] {
			continue
		}
		if i > 0 && len(d.parts) > 0 && d.parts[len(d.parts)-1].instance == i-1 && p.Instances[i-1].Entity == id {
			d.parts = append(d.parts, drawn{i, d.parts[len(d.parts)-1].actor, d.parts[len(d.parts)-1].mesh})
			continue // the next submesh
		}
		e, ok := d.store.Lookup(id)
		if !ok {
			continue
		}
		pc := d.pieces.Get(e)
		if pc == nil {
			continue
		}
		k := d.skins[pc.Name]
		if k == nil || k.id == 0 || pieceID(PartPiece, pc.Character, k.part.seed) != id {
			continue
		}
		a, ok := d.index[pc.Character]
		if !ok {
			at, ok := d.placed(e)
			if !ok || at.Scale[0] == 0 || at.Scale[1] == 0 || at.Scale[2] == 0 {
				continue
			}
			a = len(d.actors)
			d.index[pc.Character] = a
			d.actors = append(d.actors, actor{id: pc.Character, rig: k.part.rig, at: at})
		}
		d.parts = append(d.parts, drawn{i, a, k.id})
	}
}

// pose adds the palettes, for the nearest characters when there are too
// many, and puts them on the instances.
func (d *drawer) pose(p *gfx.FramePacket) {
	d.order = d.order[:0]
	clear(d.shared)
	limit := gfx.MaxFrameJoints
	if n := d.p.cfg.Crowd.JointBudget; n > 0 {
		limit = min(limit, len(p.Joints)+n)
	}
	joints := len(p.Joints)
	for i := range d.actors {
		a := &d.actors[i]
		d.order = append(d.order, int32(i))
		a.size = size(p.Views, a.at.Position)
		joints += len(a.rig.joints)
	}
	if joints > limit {
		slices.SortFunc(d.order, func(i, j int32) int {
			a, b := &d.actors[i], &d.actors[j]
			return cmp.Or(cmp.Compare(b.size, a.size), bytes.Compare(a.id[:], b.id[:]))
		})
	}
	for _, i := range d.order {
		a := &d.actors[i]
		scale := max(mgl32.Abs(a.at.Scale[0]), mgl32.Abs(a.at.Scale[1]), mgl32.Abs(a.at.Scale[2]))
		pixels := a.size * scale
		share := d.shared != nil && pixels < d.p.cfg.Crowd.ShareBelow
		room := len(p.Joints)+len(a.rig.joints) <= limit
		if !room && (!share || len(d.shared) == 0) {
			continue
		}
		c := d.sample(a, pixels)
		if share && d.reuse(p, c, a) {
			continue
		}
		if room {
			var joints []mgl32.Mat4
			a.palette, joints = p.AddPalette(len(c.skin))
			copy(joints, c.skin)
			if share {
				a.next, d.shared[c.key] = d.shared[c.key], i+1
			}
		}
	}
	for _, in := range d.parts {
		if n := d.actors[in.actor].palette; n != 0 {
			part := &p.Instances[in.instance]
			part.Mesh, part.Palette = in.mesh, n
			part.TrackEntityMotion()
		}
	}
	if len(d.cast) > 2*len(d.actors) {
		for id, c := range d.cast {
			if c.seen != d.frame {
				delete(d.cast, id)
			}
		}
	}
}

// size is how many pixels a metre at a point takes up in the view where
// that is most. A view that does not say how high it is counts as 1080.
func size(views []gfx.View, at mgl32.Vec3) float32 {
	if len(views) == 0 {
		return math.MaxFloat32
	}
	var most float32
	for i := range views {
		// The view matrix is a rotation and a translation.
		v := &views[i]
		pixels := mgl32.Abs(v.Proj[5]) * float32(cmp.Or(v.Height, 1080)) / 2
		if v.Proj[15] == 0 { // Only perspective views shrink with distance.
			to := v.View.Mul4x1(at.Vec4(1)).Vec3()
			pixels /= max(to.Len(), .01)
		}
		most = max(most, pixels)
	}
	return most
}

// measure notes how far from each joint of a rig a mesh reaches that is
// bound to it or to those below it.
func (d *drawer) measure(r *rig, m *gfx.MeshData) {
	reach := d.reach[r]
	if reach == nil {
		reach = make([]float32, len(r.joints))
		d.reach[r] = reach
	}
	pivot := make([]mgl32.Vec3, len(r.joints))
	for i := range r.joints {
		pivot[i] = r.joints[i].inverse.Inv().Col(3).Vec3()
	}
	n := m.Format.Floats()
	for v, in := range m.Skin {
		at := mgl32.Vec3(m.Vertices[v*n:][:3])
		for k, j := range in.Joints {
			if in.Weights[k] == 0 {
				continue
			}
			for i := int(j); i >= 0; i = r.joints[i].parent {
				reach[i] = max(reach[i], at.Sub(pivot[i]).Len())
			}
		}
	}
}

// still is how many pixels a character may move against its place between
// two poses, and quick how many metres it does in a second.
const (
	still    = 1
	quick    = 3
	maxTicks = 4
)

// sample computes the skin matrices relative to a character’s parts. One
// far away has a new pose only every few ticks, and its small joints follow
// the larger ones.
func (d *drawer) sample(a *actor, pixels float32) *posed {
	c := d.cast[a.id]
	if c == nil {
		c = &posed{}
		d.cast[a.id] = c
	}
	rate := d.w.App().Clock().TickRate()
	capTicks := cmp.Or(d.p.cfg.Crowd.MaxPoseTicks, maxTicks)
	every := uint64(min(max(still*float32(rate)/(quick*pixels), 1), float32(capTicks)))
	fresh := c.rig == a.rig && c.tick <= d.tick && d.tick-c.tick < every
	if every == 1 || !fresh {
		d.skin(c, a, d.p.cfg.Detail/pixels)
		c.key = poseKey{}
		// Characters take turns: the first pose says when the next ones are.
		turn := d.tick
		for _, b := range a.id {
			turn += uint64(b)
		}
		c.tick = d.tick - min(turn%every, d.tick)
	}
	c.seen = d.frame
	return c
}

// A key narrows the search. Always compare every matrix with the actual
// packet before reusing a palette, including after a rig or pose change.
type poseKey struct {
	rig  *rig
	hash uint64
}

func keyOf(c *posed) poseKey {
	var h uint64
	for i := range c.skin {
		for _, v := range c.skin[i] {
			// Positive and negative zero compare equal.
			if v != 0 {
				h ^= uint64(math.Float32bits(v))
			}
			h *= 1099511628211
		}
	}
	return poseKey{c.rig, h}
}

func (d *drawer) reuse(p *gfx.FramePacket, c *posed, a *actor) bool {
	if c.key.rig == nil {
		c.key = keyOf(c)
	}
	for i := d.shared[c.key]; i != 0; {
		other := &d.actors[i-1]
		pal := p.Palettes[other.palette-1]
		if slices.Equal(c.skin, p.Joints[pal.First:pal.First+pal.Count]) {
			a.palette = other.palette
			return true
		}
		i = other.next
	}
	return false
}

// skin poses a character. Joints that reach no further than small metres
// stay as they are bound to the one above.
func (d *drawer) skin(c *posed, a *actor, small float32) {
	n := len(a.rig.joints)
	if c.rig != a.rig {
		*c = posed{rig: a.rig, joints: make([]world.Entity, n), skin: make([]mgl32.Mat4, n)}
	}
	inv, reach := inverse(&a.at), d.reach[a.rig]
	for i := range a.rig.joints {
		j := &a.rig.joints[i]
		if j.parent >= 0 && reach[i] <= small {
			c.skin[i] = c.skin[j.parent]
			continue
		}
		c.skin[i] = mgl32.Ident4() // at rest, for a joint that is gone
		if !d.store.Alive(c.joints[i]) {
			var ok bool
			if c.joints[i], ok = d.store.Lookup(pieceID(JointPiece, a.id, j.seed)); !ok {
				continue
			}
		}
		if at, ok := d.placed(c.joints[i]); ok {
			c.skin[i] = mulAffine(mulAffine(inv, matrix(&at)), j.inverse)
		}
	}
}

// placed returns where an entity is drawn this frame: between its last pose
// and its current one, as scenerender does. It reports false for one that
// no tick has placed, or that is nowhere.
func (d *drawer) placed(e world.Entity) (world.GlobalTransform, bool) {
	g := d.global.Get(e)
	if g == nil || !finite(g.Position[:]...) || !finite(g.Scale[:]...) || !(g.Rotation.Len() > 0) || !finite(g.Rotation.Len()) {
		return world.GlobalTransform{}, false
	}
	was, ok := d.store.Previous(e)
	if !ok {
		return was, false
	}
	if was == *g {
		return was, true
	}
	d.moving = true
	t := min(max(d.alpha, 0), 1)
	if t == 1 {
		return *g, true
	}
	q := g.Rotation
	if was.Rotation.Dot(q) < 0 {
		q = q.Scale(-1)
	}
	out := world.GlobalTransform{
		Position: was.Position.Add(g.Position.Sub(was.Position).Mul(t)),
		Rotation: was.Rotation.Add(q.Sub(was.Rotation).Scale(t)),
		Scale:    was.Scale.Add(g.Scale.Sub(was.Scale).Mul(t)),
	}
	return out, out.Rotation.Len() > 0
}

// matrix is the model-to-world matrix of a placement.
func matrix(g *world.GlobalTransform) mgl32.Mat4 {
	m := g.Rotation.Normalize().Mat4()
	for c := range 3 {
		for r := range 3 {
			m[4*c+r] *= g.Scale[c]
		}
	}
	m[12], m[13], m[14] = g.Position[0], g.Position[1], g.Position[2]
	return m
}

// inverse is the inverse of matrix, for a scale without a 0.
func inverse(g *world.GlobalTransform) mgl32.Mat4 {
	m := g.Rotation.Normalize().Conjugate().Mat4()
	for c := range 3 {
		for r := range 3 {
			m[4*c+r] /= g.Scale[r]
		}
	}
	for r := range 3 {
		m[12+r] = -(m[r]*g.Position[0] + m[4+r]*g.Position[1] + m[8+r]*g.Position[2])
	}
	return m
}

// mulAffine is a·b for matrices with the last row 0, 0, 0, 1.
func mulAffine(a, b mgl32.Mat4) mgl32.Mat4 {
	var m mgl32.Mat4
	for c := range 4 {
		for r := range 3 {
			m[4*c+r] = a[r]*b[4*c] + a[4+r]*b[4*c+1] + a[8+r]*b[4*c+2]
		}
	}
	m[12], m[13], m[14], m[15] = m[12]+a[12], m[13]+a[13], m[14]+a[14], 1
	return m
}
