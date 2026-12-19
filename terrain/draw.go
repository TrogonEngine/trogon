package terrain

import (
	"cmp"
	"context"
	"math"
	"math/bits"
	"slices"
	"uuid"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/trogonengine/core"
	"github.com/trogonengine/core/contracts/gfx"
	"github.com/trogonengine/core/contracts/world"
	"github.com/trogonengine/procedural"
	"github.com/trogonengine/worlds"
	"github.com/trogonengine/worlds/terrain/internal/land"
)

// drawer is the drawing half. It draws one world: the patches of shown,
// each with a mesh of one shape.
//
// Two patches side by side fit when both cut their shared edge at the same
// level. When the camera comes into another patch, aim works out the shape
// every patch around it should have; those shapes fit each other. Their
// meshes are uploaded a few a frame while the old ones stay drawn, and once
// all are there swap replaces the old with the new in one frame. A patch
// not drawn yet need not wait for that if it fits the drawn patches around
// it. So what is drawn always fits, and ground once drawn within the view
// distance is never missing.
type drawer struct {
	cfg  *Config
	app  *core.App
	pool *core.Pool

	r       gfx.Renderer // what the uploads are on
	w       *core.World  // the world drawn in the last frame extracted
	frame   uint64       // that frame
	epoch   uint64
	changes uint64

	land   *land.Land
	entity uuid.UUID
	aimed  bool
	view   float32 // the view distance aimed for
	window *worlds.Window
	tiles  map[procedural.Cell]*tile
	centre procedural.Cell
	aim    []*tile // the patches to draw, nearest first
	next   int     // aim[:next] have the mesh they should
	stuck  bool    // an upload failed: wait for the next aim
	shown  []*tile // the patches drawn

	water         gfx.MaterialID
	waterMesh     gfx.MeshID
	batch         []*tile
	made          []upload
	cells         []procedural.Cell
	focus         world.Entity // the first by storage order, when no view says where to look
	withFocus     []core.ComponentID
	visitFocus    func(world.Entity) bool
	uploads       uint64 // meshes made
	lastUploadErr string
}

// shape is the detail level of a mesh and of its edges, as [worlds.Seams],
// each at least the mesh's own.
type shape struct {
	lod   int
	edges worlds.Seams
}

type surface struct {
	mesh gfx.MeshID // 0 is none
	shape
}

type tile struct {
	cell     procedural.Cell
	wanted   bool  // in aim
	want     shape // when wanted
	now, new surface
	tex      gfx.TextureID
	mat      gfx.MaterialID
	painted  bool // tex and mat are made
	water    bool
}

// ready reports whether the mesh t should have is uploaded.
func (t *tile) ready() bool {
	return t.new.mesh != 0 || t.now.mesh != 0 && t.now.shape == t.want
}

// upload is what the workers make of a patch.
type upload struct {
	mesh  gfx.MeshData
	tex   *gfx.TextureData // nil if the tile is painted
	water bool
	err   error
}

// sides are the neighbours in the order of worlds.Seams. The opposite of
// side i is i^1.
var sides = [4]procedural.Cell{{X: -1}, {X: 1}, {Z: -1}, {Z: 1}}

// run is the PostUpdate system.
func (d *drawer) run(ctx *core.SystemCtx, w *core.World, s world.Store) {
	pk, ok := ctx.Resource[*gfx.Packets]()
	if !ok || !pk.Extract(ctx.Time()) {
		return
	}
	frame := ctx.Time().Frame
	if d.cfg.World != "" && w.Name() != d.cfg.World || d.cfg.World == "" && d.w != nil && d.frame == frame {
		return
	}
	r, ok := ctx.Resource[gfx.Renderer]()
	if !ok || r == nil {
		return // being rebuilt after a lost device
	}
	m, ok := Of(w)
	if !ok {
		return
	}
	l := m.resolve(ctx)
	if r != d.r || w != d.w || l != d.land || m.id != d.entity {
		d.reset(r)
		d.land, d.entity = l, m.id
	}
	d.w, d.frame, d.epoch, d.changes = w, frame, w.Epoch(), s.Changes()
	if l == nil {
		return
	}
	eye, ok := d.eye(ctx, s, pk.Back())
	if !ok {
		return
	}
	d.follow(eye, m.from.ViewDistance)
	if err := d.upload(m.stream.window); err != nil {
		d.stuck = true
		if err.Error() != d.lastUploadErr {
			d.lastUploadErr = err.Error()
			d.cfg.Log.Error("terrain upload", "entity", m.id, "world", w.Name(), "err", err)
		}
	}
	d.emit(pk.Back())
}

// changed is the change source (see gfx.Packets.Extract).
func (d *drawer) changed(core.FrameTime) bool {
	if d.w == nil || !d.w.Alive() || d.w.Epoch() != d.epoch || d.busy() {
		return true
	}
	if s, ok := world.StoreOf(d.w); !ok || s.Changes() != d.changes {
		return true
	}
	r, _ := d.app.Resource[gfx.Renderer]()
	return r != d.r
}

// busy reports whether there is more to upload.
func (d *drawer) busy() bool { return d.next < len(d.aim) && !d.stuck }

// eye is where the packet's first view looks from, or without a view where
// a focus is.
func (d *drawer) eye(ctx *core.SystemCtx, s world.Store, p *gfx.FramePacket) (mgl32.Vec3, bool) {
	var at mgl32.Vec3
	if len(p.Views) > 0 {
		// The view matrix is a rotation and a translation.
		v := &p.Views[0].View
		for i := range 3 {
			at[i] = -(v[4*i]*v[12] + v[4*i+1]*v[13] + v[4*i+2]*v[14])
		}
	} else {
		if d.withFocus == nil {
			d.withFocus = []core.ComponentID{FocusComponentID, world.GlobalTransformComponentID}
			d.visitFocus = func(e world.Entity) bool {
				d.focus = e
				return false
			}
		}
		d.focus = world.Entity{}
		s.Each(d.withFocus, d.visitFocus)
		if d.focus.IsZero() {
			return at, false
		}
		at = world.Read[world.GlobalTransform](ctx, s).Get(d.focus).Position
	}
	_, ok := d.land.Cell(at[0], at[2])
	return at, ok
}

// follow aims again when the eye has left the centre patch by a quarter of
// a patch: a camera on an edge does not swap the ground to and fro. It lets
// the uploads of the last aim finish first, unless the eye is far from it.
func (d *drawer) follow(eye mgl32.Vec3, view float32) {
	size := float32(d.land.Spec.Size)
	x, z := eye[0]/size-float32(d.centre.X)-0.5, eye[2]/size-float32(d.centre.Z)-0.5
	out := max(abs(x), abs(z))
	if d.aimed && view == d.view && (out <= 0.75 || d.busy() && out <= 2.5) {
		return
	}
	d.centre, _ = d.land.Cell(eye[0], eye[2])
	d.aimed, d.view = true, view
	d.retarget()
}

func abs(x float32) float32 { return max(x, -x) }

// lod is the detail level of a patch: full from the centre patch out to
// DetailDistance, then one coarser at each doubling. Both it and the patches
// drawn are by the shortest way from anywhere in the centre patch.
func (d *drawer) lod(c procedural.Cell) int {
	if d.land.FullDetail(c) {
		return 0
	}
	far := d.away(c) / float64(d.cfg.DetailDistance)
	if far < 1 {
		return 0
	}
	return min(math.Ilogb(far)+1, bits.TrailingZeros32(uint32(d.land.Spec.Size)))
}

func (d *drawer) away(c procedural.Cell) float64 {
	gap := func(a, b int32) float64 { return float64(max(a-b, b-a, 1)-1) * float64(d.land.Spec.Size) }
	return math.Hypot(gap(c.X, d.centre.X), gap(c.Z, d.centre.Z))
}

// retarget fills aim for the centre and drops the uploads only the last aim
// needed.
func (d *drawer) retarget() {
	for _, t := range d.tiles {
		t.wanted = false
	}
	d.aim, d.next, d.stuck = d.aim[:0], 0, false
	n := radius(d.view, d.land.Spec.Size)
	if n == 0 {
		n = -1 // no distance, no ground
	}
	for z := d.centre.Z - n; z <= d.centre.Z+n; z++ {
		for x := d.centre.X - n; x <= d.centre.X+n; x++ {
			c := procedural.Cell{X: x, Z: z}
			if c != d.centre && d.away(c) >= float64(d.view) {
				continue
			}
			t := d.tiles[c]
			if t == nil {
				t = &tile{cell: c}
				d.tiles[c] = t
			}
			t.wanted = true
			t.want.lod = d.lod(c)
			d.aim = append(d.aim, t)
		}
	}
	dist := func(c procedural.Cell) int64 {
		x, z := int64(c.X-d.centre.X), int64(c.Z-d.centre.Z)
		return x*x + z*z
	}
	slices.SortFunc(d.aim, func(a, b *tile) int {
		return cmp.Or(cmp.Compare(dist(a.cell), dist(b.cell)), cmp.Compare(a.cell.Z, b.cell.Z), cmp.Compare(a.cell.X, b.cell.X))
	})
	for _, t := range d.aim {
		for i, side := range sides {
			t.want.edges[i] = t.want.lod
			if n := d.tiles[procedural.Cell{X: t.cell.X + side.X, Z: t.cell.Z + side.Z}]; n != nil && n.wanted {
				t.want.edges[i] = max(t.want.lod, n.want.lod)
			}
		}
	}
	for c, t := range d.tiles {
		if t.new.mesh != 0 && (!t.wanted || t.new.shape != t.want) {
			_ = d.r.DestroyMesh(t.new.mesh)
			t.new = surface{}
		}
		if !t.wanted && t.now.mesh == 0 {
			d.free(t)
			delete(d.tiles, c)
		}
	}
	d.advance()
}

// advance moves next over the patches that are ready, and swaps once all
// are.
func (d *drawer) advance() {
	for d.next < len(d.aim) && d.aim[d.next].ready() {
		d.next++
	}
	if d.next == len(d.aim) {
		d.swap()
	}
}

// upload makes the meshes of the nearest patches that lack theirs.
func (d *drawer) upload(shared *worlds.Window) error {
	if !d.busy() {
		return nil
	}
	d.batch = d.batch[:0]
	for i := d.next; i < len(d.aim) && len(d.batch) < d.cfg.Uploads; i++ {
		if !d.aim[i].ready() {
			d.batch = append(d.batch, d.aim[i])
		}
	}
	// Keep the samples of what is drawn: its shape changes again.
	d.cells = d.cells[:0]
	for _, t := range d.tiles {
		if t.painted {
			d.cells = append(d.cells, t.cell)
		}
	}
	for _, t := range d.batch {
		d.cells = append(d.cells, t.cell)
	}
	if d.window == nil {
		w, err := d.land.Window()
		if err != nil {
			return err
		}
		d.window = w
	}
	if _, _, err := d.window.MoveSharing(context.Background(), d.cells, d.cfg.Workers, shared); err != nil {
		return err
	}
	d.made = slices.Grow(d.made[:0], len(d.batch))[:len(d.batch)]
	d.pool.For(len(d.batch), 1, func(_, lo, hi int) {
		for i := lo; i < hi; i++ {
			d.made[i] = d.make(d.batch[i])
		}
	})
	defer clear(d.made)
	for i, t := range d.batch {
		if err := d.send(t, &d.made[i]); err != nil {
			return err
		}
		if t.now.mesh == 0 && d.fits(t) {
			t.now, t.new = t.new, surface{}
			d.shown = append(d.shown, t)
		}
	}
	d.advance()
	return nil
}

// fits reports whether the new mesh of t meets every drawn patch beside it.
func (d *drawer) fits(t *tile) bool {
	for i, side := range sides {
		n := d.tiles[procedural.Cell{X: t.cell.X + side.X, Z: t.cell.Z + side.Z}]
		if n != nil && n.now.mesh != 0 && n.now.edges[i^1] != t.new.edges[i] {
			return false
		}
	}
	return true
}

// swap draws what aim says and frees everything else.
func (d *drawer) swap() {
	for _, t := range d.shown {
		if !t.wanted {
			d.free(t)
			delete(d.tiles, t.cell)
		}
	}
	d.shown = append(d.shown[:0], d.aim...)
	for _, t := range d.aim {
		if t.new.mesh != 0 {
			if t.now.mesh != 0 {
				_ = d.r.DestroyMesh(t.now.mesh)
			}
			t.now, t.new = t.new, surface{}
		}
	}
}

// make builds the mesh of a patch, in metres from its lowest corner, and
// its texture the first time. It runs on the workers and changes nothing.
func (d *drawer) make(t *tile) (u upload) {
	size := d.land.Spec.Size
	m, err := d.window.Mesh(t.cell, t.want.lod, t.want.edges)
	if err != nil {
		return upload{err: err}
	}
	x0, z0 := float32(t.cell.X*size), float32(t.cell.Z*size)
	u.mesh = gfx.MeshData{Label: "terrain", Format: gfx.MeshPosNormalUVTangent,
		Vertices: make([]float32, 0, len(m.Vertices)*gfx.MeshFullVertexFloats), Indices: make([]uint32, len(m.Indices))}
	for _, v := range m.Vertices {
		x, z, n := v.Position[0]-x0, v.Position[2]-z0, v.Normal
		// The tangent follows X, as the texture's U does.
		tan := mgl32.Vec3{1 - n[0]*n[0], -n[0] * n[1], -n[0] * n[2]}.Normalize()
		u.mesh.Vertices = append(u.mesh.Vertices, x, v.Position[1], z, n[0], n[1], n[2],
			texcoord(x, size), texcoord(z, size), tan[0], tan[1], tan[2], 1)
	}
	for i, k := range m.Indices {
		u.mesh.Indices[i] = uint32(k)
	}
	for _, deck := range d.land.Geometry(t.cell) {
		d.deck(&u.mesh, deck.Center.Sub(mgl32.Vec3{x0, 0, z0}), deck.HalfExtents)
	}
	if t.painted {
		return u
	}
	p, _ := d.window.Patch(t.cell)
	u.tex = d.cfg.groundTexture(p, t.cell, size, d.land.Spec.Seed)
	for z := range size + 1 {
		for x := range size + 1 {
			_, b := p.At(t.cell.X*size+x, t.cell.Z*size+z)
			u.water = u.water || b == worlds.Water
		}
	}
	return u
}

// send uploads what make made.
func (d *drawer) send(t *tile, u *upload) (err error) {
	if u.err != nil {
		return u.err
	}
	if u.water && d.waterMesh == 0 {
		if err := d.sendWater(); err != nil {
			return err
		}
	}
	if u.tex != nil {
		if t.tex == 0 {
			if t.tex, err = d.r.UploadTexture(u.tex); err != nil {
				return err
			}
		}
		if t.mat, err = d.r.CreateMaterial(&gfx.MaterialDesc{Label: "terrain",
			Params:   gfx.MaterialParams{BaseColor: mgl32.Vec4{1, 1, 1, 1}, Roughness: d.cfg.Roughness},
			Textures: gfx.MaterialTextures{BaseColor: t.tex}}); err != nil {
			return err
		}
		t.painted, t.water = true, u.water
	}
	id, err := d.r.CreateMesh(&u.mesh)
	if err != nil {
		return err
	}
	d.uploads++
	t.new = surface{id, t.want}
	return nil
}

// sendWater uploads the flat square and the material of all water.
func (d *drawer) sendWater() (err error) {
	if d.water == 0 {
		if d.water, err = d.r.CreateMaterial(&gfx.MaterialDesc{Label: "terrain water", NoCastShadows: true,
			Params: gfx.MaterialParams{BaseColor: d.cfg.WaterColor.Vec4(1), Roughness: d.cfg.WaterRoughness}}); err != nil {
			return err
		}
	}
	s := float32(d.land.Spec.Size)
	m := gfx.MeshData{Label: "terrain water", Format: gfx.MeshPosNormalUVTangent, Indices: []uint32{0, 2, 3, 0, 3, 1}}
	for i := range 4 {
		x, z := float32(i&1), float32(i>>1)
		m.Vertices = append(m.Vertices, x*s, 0, z*s, 0, 1, 0, x, z, 1, 0, 0, 1)
	}
	d.waterMesh, err = d.r.CreateMesh(&m)
	return err
}

// emit appends the drawn patches. The renderer leaves out those outside
// each view's frustum, so they are not culled here.
func (d *drawer) emit(p *gfx.FramePacket) {
	size := d.land.Spec.Size
	for _, t := range d.shown {
		in := gfx.Instance{Entity: d.entity, Mesh: t.now.mesh, Material: t.mat, Color: mgl32.Vec4{1, 1, 1, 1},
			Transform: mgl32.Translate3D(float32(t.cell.X*size), 0, float32(t.cell.Z*size))}
		p.Instances = append(p.Instances, in)
		if t.water {
			in.Mesh, in.Material = d.waterMesh, d.water
			p.Instances = append(p.Instances, in)
		}
	}
}

// free destroys the uploads of a patch.
func (d *drawer) free(t *tile) {
	for _, m := range []gfx.MeshID{t.now.mesh, t.new.mesh} {
		if m != 0 {
			_ = d.r.DestroyMesh(m)
		}
	}
	if t.mat != 0 {
		_ = d.r.DestroyMaterial(t.mat)
	}
	if t.tex != 0 {
		_ = d.r.DestroyTexture(t.tex)
	}
	t.now, t.new, t.mat, t.tex, t.painted = surface{}, surface{}, 0, 0, false
}

// reset forgets everything drawn and goes on with r. It frees the uploads,
// unless their renderer was replaced: then it was closed with them.
func (d *drawer) reset(r gfx.Renderer) {
	if d.r != nil {
		if now, ok := d.app.Resource[gfx.Renderer](); ok && now == d.r {
			for _, t := range d.tiles {
				d.free(t)
			}
			if d.waterMesh != 0 {
				_ = d.r.DestroyMesh(d.waterMesh)
			}
			if d.water != 0 {
				_ = d.r.DestroyMaterial(d.water)
			}
		}
	}
	d.r, d.w, d.land, d.entity, d.window = r, nil, nil, uuid.UUID{}, nil
	d.water, d.waterMesh = 0, 0
	d.tiles = map[procedural.Cell]*tile{}
	d.aim, d.shown, d.batch, d.cells, d.next, d.stuck, d.aimed = nil, nil, nil, nil, 0, false, false
}

// deck appends all six faces to the owning upload. Both the underside
// and top are visible, and a failed upload never shows a half-built tile.
func (d *drawer) deck(mesh *gfx.MeshData, center, half mgl32.Vec3) {
	for axis := range 3 {
		a, b := (axis+1)%3, (axis+2)%3
		for _, side := range []float32{-1, 1} {
			var n, t mgl32.Vec3
			n[axis], t[a] = side, side
			base := uint32(len(mesh.Vertices) / gfx.MeshFullVertexFloats)
			for i := range 4 {
				point := center
				point[axis] += side * half[axis]
				point[a] += side * float32(2*(i&1)-1) * half[a]
				point[b] += float32(2*(i>>1)-1) * half[b]
				mesh.Vertices = append(mesh.Vertices, point[0], point[1], point[2], n[0], n[1], n[2],
					texcoord(point[0], d.land.Spec.Size), texcoord(point[2], d.land.Spec.Size), t[0], t[1], t[2], 1)
			}
			mesh.Indices = append(mesh.Indices, base, base+1, base+2, base+1, base+3, base+2)
		}
	}
}
