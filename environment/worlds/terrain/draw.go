package terrain

import (
	"cmp"
	"context"
	"errors"
	"math"
	"math/bits"
	"slices"
	"sync"
	"uuid"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/trogonengine/trogon/environment/procedural"
	"github.com/trogonengine/trogon/environment/worlds"
	"github.com/trogonengine/trogon/environment/worlds/terrain/internal/land"
	"github.com/trogonengine/trogon/foundation/core"
	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
	"github.com/trogonengine/trogon/foundation/core/contracts/world"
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
// distance is never missing. A patch with new tracks on it stays drawn as
// it is and is painted again once there is no other ground to upload.
//
// The uploads of a frame are made away from it: a job generates the
// patches they lack and builds their meshes and textures on other
// goroutines, and a later frame uploads what it made, if the patches still
// want it. A frame never waits for a job.
type drawer struct {
	paintMu sync.Mutex
	tracks  []Paint
	applied int
	cfg     *Config
	app     *core.App
	pool    *core.Pool
	tasks   *core.TaskGroup // runs the jobs; nil runs them in the frame

	r       gfx.Renderer // what the uploads are on
	w       *core.World  // the world drawn in the last frame extracted
	frame   uint64       // that frame
	epoch   uint64
	changes uint64

	land   *land.Land
	entity uuid.UUID
	aimed  bool
	view   float32        // the view distance aimed for
	window *worlds.Window // the samples of what is painted
	job    *job           // making uploads, or made them
	spare  *job           // the last job, whose buffers the next reuses
	ix     *indexCache
	tiles  map[procedural.Cell]*tile
	centre procedural.Cell
	aim    []*tile // the patches to draw, nearest first
	next   int     // aim[:next] have the mesh they should
	stale  []*tile // drawn without the last tracks, the longest first
	stuck  bool    // an upload failed: wait for the next aim
	shown  []*tile // the patches drawn

	water         gfx.MaterialID
	waterMesh     gfx.MeshID
	cells         []procedural.Cell
	focus         world.Entity // the first by storage order, when no view says where to look
	withFocus     []core.ComponentID
	visitFocus    func(world.Entity) bool
	uploads       uint64 // meshes made and patches painted again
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
	detail   [2]gfx.TextureID
	cell     procedural.Cell
	wanted   bool  // in aim
	want     shape // when wanted
	now, new surface
	tex      gfx.TextureID
	mat      gfx.MaterialID
	painted  bool // tex and mat are made, maybe without the last tracks
	water    bool
}

// ready reports whether the mesh t should have is uploaded.
func (t *tile) ready() bool {
	return t.painted && (t.new.mesh != 0 || t.now.mesh != 0 && t.now.shape == t.want)
}

// upload is what the workers make of a patch.
type upload struct {
	detail [2]*gfx.TextureData
	mesh   gfx.MeshData     // none if the tile has it
	tex    *gfx.TextureData // nil if the tile is painted
	water  bool
	err    error

	// Buffers kept from job to job. The renderer copies the mesh.
	verts []worlds.Vertex
	vbuf  []float32
	ibuf  []uint32 // the shape's indices and a deck's
}

// job makes the uploads of a few patches: it generates the patches that
// neither the drawer's window nor the stream's holds into a fork of the
// window, and builds their meshes and textures. Until done is closed only
// the job uses it, then only the drawer.
type job struct {
	tracks []Paint
	done   chan struct{}
	cancel context.CancelFunc
	land   *land.Land
	ix     *indexCache
	window *worlds.Window // a fork with the patches of cells
	tiles  []*tile
	cells  []procedural.Cell
	want   []shape // of each tile when the job started
	mesh   []bool  // whether to make the tile's mesh
	paint  []bool  // whether to make the tile's texture
	made   []upload
	err    error
	each   func(worker, lo, hi int)
}

// indexCache holds the indices of the meshes of one land by shape. Patches
// share them; never modify them.
type indexCache struct {
	mu  sync.Mutex
	buf map[shape][]uint32
}

func (c *indexCache) get(s shape, ix []uint16) []uint32 {
	c.mu.Lock()
	defer c.mu.Unlock()
	out, ok := c.buf[s]
	if !ok {
		if c.buf == nil {
			c.buf = map[shape][]uint32{}
		}
		out = make([]uint32, len(ix))
		for i, k := range ix {
			out[i] = uint32(k)
		}
		c.buf[s] = out
	}
	return out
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
	// Upload what the job made first: when that completes the aim, the
	// camera can be followed in the same frame.
	err := d.collect(m.stream.window)
	if err != nil {
		d.stuck = true
	}
	d.paintTiles()
	d.follow(eye, m.from.ViewDistance)
	if err == nil {
		if err = d.upload(m.stream.window); err != nil {
			d.stuck = true
		}
	}
	if err != nil {
		if err.Error() != d.lastUploadErr {
			d.lastUploadErr = err.Error()
			d.cfg.Log.Error("terrain upload", "entity", m.id, "world", w.Name(), "err", err)
		}
	}
	d.emit(pk.Back())
}

// changed is the change source (see gfx.Packets.Extract).
func (d *drawer) changed(core.FrameTime) bool {
	if d.pendingPaint() || d.w == nil || !d.w.Alive() || d.w.Epoch() != d.epoch || d.busy() {
		return true
	}
	if s, ok := world.StoreOf(d.w); !ok || s.Changes() != d.changes {
		return true
	}
	r, _ := d.app.Resource[gfx.Renderer]()
	return r != d.r
}

// busy reports whether there is more to upload.
func (d *drawer) busy() bool { return d.job != nil || d.aiming() || len(d.stale) > 0 && !d.stuck }

// aiming reports whether patches still lack the mesh they should have.
func (d *drawer) aiming() bool { return d.next < len(d.aim) && !d.stuck }

// stop cancels the job and waits for it.
func (d *drawer) stop() {
	if j := d.job; j != nil {
		j.cancel()
		<-j.done
	}
}

// wait waits for the job, if one runs: what it made is uploaded in the next
// frame. For tests.
func (d *drawer) wait() {
	if d.job != nil {
		<-d.job.done
	}
}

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
	if d.aimed && view == d.view && (out <= 0.75 || d.aiming() && out <= 2.5) {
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

// collect uploads what the job made, if it is done.
func (d *drawer) collect(shared *worlds.Window) error {
	if j := d.job; j != nil {
		select {
		case <-j.done:
			return d.take(j, shared)
		default:
		}
	}
	return nil
}

// upload starts a job if there is something to upload and none runs.
func (d *drawer) upload(shared *worlds.Window) error {
	if d.job == nil && d.busy() {
		return d.start(shared)
	}
	return nil
}

// ctx is the context of the jobs and of the drawer's window.
func (d *drawer) ctx() context.Context {
	if d.tasks != nil {
		return d.tasks.Context()
	}
	return context.Background()
}

// start makes a job of the nearest patches that lack their meshes, and of
// stale ones when places are left: live tracks must not hold back ground
// that is not drawn yet. The patches that the drawer's window or the stream's hold are shared with it
// here; it generates the others.
func (d *drawer) start(shared *worlds.Window) error {
	if d.window == nil {
		w, err := d.land.Window()
		if err != nil {
			return err
		}
		d.window = w
	}
	if d.ix == nil {
		d.ix = &indexCache{}
	}
	j := d.spare
	if j == nil {
		j = &job{}
		j.each = func(_, lo, hi int) {
			for i := lo; i < hi; i++ {
				d.make(j, i)
			}
		}
	}
	d.spare = nil
	d.paintMu.Lock()
	j.tracks = d.tracks[:d.applied:d.applied]
	d.paintMu.Unlock()
	j.land, j.ix, j.err = d.land, d.ix, nil
	j.tiles, j.cells, j.want, j.mesh, j.paint = j.tiles[:0], j.cells[:0], j.want[:0], j.mesh[:0], j.paint[:0]
	add := func(t *tile, mesh, paint bool) {
		j.tiles, j.cells, j.want = append(j.tiles, t), append(j.cells, t.cell), append(j.want, t.want)
		j.mesh, j.paint = append(j.mesh, mesh), append(j.paint, paint)
	}
	for i := d.next; i < len(d.aim) && len(j.tiles) < d.cfg.Uploads; i++ {
		if t := d.aim[i]; !t.ready() {
			add(t, true, !t.painted || slices.Contains(d.stale, t))
		}
	}
	for i := 0; i < len(d.stale) && len(j.tiles) < d.cfg.Uploads; i++ {
		if t := d.stale[i]; t.wanted && t.ready() {
			add(t, false, true)
		}
	}
	j.made = slices.Grow(j.made[:0], len(j.tiles))[:len(j.tiles)]
	j.window = d.window.Fork(j.cells, shared)
	ctx, cancel := context.WithCancel(d.ctx())
	j.done, j.cancel = make(chan struct{}), cancel
	d.job = j
	if d.tasks == nil || d.tasks.Go("terrain uploads", func(context.Context) error { d.work(ctx, j); return nil }) != nil {
		d.work(ctx, j)
	}
	return nil
}

// work runs a job. It reads nothing of the drawer that a frame changes.
func (d *drawer) work(ctx context.Context, j *job) {
	defer close(j.done)
	if _, j.err = j.window.Move(ctx, j.cells, d.cfg.Workers); j.err != nil {
		return
	}
	d.pool.For(len(j.tiles), 1, j.each)
	j.err = ctx.Err()
}

// take uploads what a finished job made for the patches that still want
// it, and keeps its samples.
func (d *drawer) take(j *job, shared *worlds.Window) error {
	d.job = nil
	j.cancel()
	defer d.recycle(j)
	if j.err != nil {
		if errors.Is(j.err, context.Canceled) {
			return nil // shutting down
		}
		return j.err
	}
	// Keep the samples of what is drawn: its shape changes again.
	d.cells = d.cells[:0]
	for _, t := range d.tiles {
		if t.painted {
			d.cells = append(d.cells, t.cell)
		}
	}
	d.cells = append(d.cells, j.cells...)
	if _, _, err := d.window.MoveSharing(d.ctx(), d.cells, d.cfg.Workers, j.window, shared); err != nil {
		return err
	}
	for i, t := range j.tiles {
		u := &j.made[i]
		// The camera may have moved on: then only what still fits counts.
		// New paint fits a drawn patch of any shape.
		if d.tiles[t.cell] != t || !t.wanted {
			continue
		}
		mesh := j.mesh[i] && t.want == j.want[i] && !t.ready()
		paint := j.paint[i] && (mesh || t.painted)
		if (mesh || paint) && u.err != nil {
			return u.err
		}
		if paint {
			if err := d.sendPaint(t, u); err != nil {
				return err
			}
		}
		if !mesh {
			continue
		}
		if err := d.sendMesh(t, u); err != nil {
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

// recycle keeps the buffers of a job that is done for the next.
func (d *drawer) recycle(j *job) {
	clear(j.tiles)
	for i := range j.made {
		u := &j.made[i]
		u.mesh, u.tex, u.err = gfx.MeshData{}, nil, nil
		u.detail = [2]*gfx.TextureData{}
	}
	j.window, j.land, j.ix, j.cancel = nil, nil, nil, nil
	d.spare = j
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

// make builds the mesh of a job's patch i, in metres from its lowest
// corner, and its texture, each if the job wants it. It runs on the workers
// and changes nothing but the upload.
func (d *drawer) make(j *job, i int) {
	u := &j.made[i]
	u.tex, u.water, u.err = nil, false, nil
	if j.mesh[i] {
		if u.err = d.makeMesh(j, i); u.err != nil {
			return
		}
	}
	if j.paint[i] {
		d.makePaint(j, i)
	}
}

func (d *drawer) makeMesh(j *job, i int) error {
	u, c, want := &j.made[i], j.cells[i], j.want[i]
	size := j.land.Spec.Size
	m, err := j.window.MeshInto(u.verts, c, want.lod, want.edges)
	if err != nil {
		return err
	}
	u.verts = m.Vertices
	x0, z0 := float32(c.X*size), float32(c.Z*size)
	u.mesh = gfx.MeshData{Label: "terrain", Format: gfx.MeshPosNormalUVTangent,
		Vertices: slices.Grow(u.vbuf[:0], len(m.Vertices)*gfx.MeshFullVertexFloats), Indices: j.ix.get(want, m.Indices)}
	for _, v := range m.Vertices {
		x, z, n := v.Position[0]-x0, v.Position[2]-z0, v.Normal
		// The tangent follows X, as the texture's U does.
		tan := mgl32.Vec3{1 - n[0]*n[0], -n[0] * n[1], -n[0] * n[2]}.Normalize()
		u.mesh.Vertices = append(u.mesh.Vertices, x, v.Position[1], z, n[0], n[1], n[2],
			texcoord(x, size), texcoord(z, size), tan[0], tan[1], tan[2], 1)
	}
	if decks := j.land.Geometry(c); len(decks) > 0 {
		// The decks add to the shared indices: copy them.
		u.mesh.Indices = append(u.ibuf[:0], u.mesh.Indices...)
		for _, deck := range decks {
			d.deck(&u.mesh, size, deck.Center.Sub(mgl32.Vec3{x0, 0, z0}), deck.HalfExtents)
		}
		u.ibuf = u.mesh.Indices
	}
	u.vbuf = u.mesh.Vertices
	return nil
}

func (d *drawer) makePaint(j *job, i int) {
	u, c, size := &j.made[i], j.cells[i], j.land.Spec.Size
	p, _ := j.window.Patch(c)
	if len(d.cfg.Ground.Layers) > 0 {
		g := d.cfg.Ground
		g.Strokes = nil
		for _, strokes := range [][]Paint{d.cfg.Ground.Strokes, j.tracks} {
			for _, s := range strokes {
				if s.touches(c, size) {
					g.Strokes = append(g.Strokes, s)
				}
			}
		}
		maps := g.maps(p, c, size, j.land.Spec.Seed)
		u.tex, u.detail[0], u.detail[1] = maps[0], maps[1], maps[2]
	} else {
		u.tex = d.cfg.groundTexture(p, c, size, j.land.Spec.Seed)
	}
	for z := range size + 1 {
		for x := range size + 1 {
			// Strokes can cut ground of any biome below the water. A path
			// stays dry, as in a passage.
			h, b := p.At(c.X*size+x, c.Z*size+z)
			u.water = u.water || b == worlds.Water || h < 0 && b != worlds.Path
		}
	}
}

// sendPaint uploads the textures and the material that make made. Those of
// before are drawn until all the new ones are there.
func (d *drawer) sendPaint(t *tile, u *upload) (err error) {
	if u.water && d.waterMesh == 0 {
		if err := d.sendWater(); err != nil {
			return err
		}
	}
	var fresh tile
	defer func() {
		if err != nil {
			d.free(&fresh)
		}
	}()
	if fresh.tex, err = d.r.UploadTexture(u.tex); err != nil {
		return err
	}
	rough := d.cfg.Roughness
	for i, data := range u.detail {
		if data == nil {
			continue
		}
		rough = 1
		if fresh.detail[i], err = d.r.UploadTexture(data); err != nil {
			return err
		}
	}
	if fresh.mat, err = d.r.CreateMaterial(&gfx.MaterialDesc{Label: "terrain",
		Params:   gfx.MaterialParams{BaseColor: mgl32.Vec4{1, 1, 1, 1}, Roughness: rough},
		Textures: gfx.MaterialTextures{BaseColor: fresh.tex, MetallicRoughness: fresh.detail[0], Normal: fresh.detail[1]}}); err != nil {
		return err
	}
	if t.painted {
		d.uploads++
	}
	old := tile{tex: t.tex, detail: t.detail, mat: t.mat}
	t.tex, t.detail, t.mat, t.painted, t.water = fresh.tex, fresh.detail, fresh.mat, true, u.water
	d.free(&old)
	d.fresh(t)
	return nil
}

// fresh takes t from the stale ones.
func (d *drawer) fresh(t *tile) {
	if i := slices.Index(d.stale, t); i >= 0 {
		d.stale = slices.Delete(d.stale, i, i+1)
	}
}

// sendMesh uploads the mesh that make made.
func (d *drawer) sendMesh(t *tile, u *upload) error {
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
	d.fresh(t)
	for _, m := range []gfx.MeshID{t.now.mesh, t.new.mesh} {
		if m != 0 {
			_ = d.r.DestroyMesh(m)
		}
	}
	if t.mat != 0 {
		_ = d.r.DestroyMaterial(t.mat)
	}
	for i, id := range t.detail {
		if id != 0 {
			_ = d.r.DestroyTexture(id)
			t.detail[i] = 0
		}
	}
	if t.tex != 0 {
		_ = d.r.DestroyTexture(t.tex)
	}
	t.now, t.new, t.mat, t.tex, t.painted = surface{}, surface{}, 0, 0, false
}

// reset forgets everything drawn and goes on with r. It frees the uploads,
// unless their renderer was replaced: then it was closed with them. It
// cancels the job and does not wait for it.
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
	if d.job != nil {
		// It runs on: what it made is dropped with it.
		d.job.cancel()
		d.job = nil
	}
	d.r, d.w, d.land, d.entity, d.window, d.ix = r, nil, nil, uuid.UUID{}, nil, &indexCache{}
	d.water, d.waterMesh = 0, 0
	d.tiles = map[procedural.Cell]*tile{}
	d.aim, d.shown, d.stale, d.cells, d.next, d.stuck, d.aimed = nil, nil, nil, nil, 0, false, false
}

// deck appends all six faces to the owning upload. Both the underside
// and top are visible, and a failed upload never shows a half-built tile.
func (d *drawer) deck(mesh *gfx.MeshData, size int32, center, half mgl32.Vec3) {
	for axis := range 3 {
		a, b := (axis+1)%3, (axis+2)%3
		for _, side := range []float32{-1, 1} {
			var n, t mgl32.Vec3
			w := float32(1)
			n[axis], t[a] = side, side
			if axis > 0 {
				// The tangent follows X, as the texture's U does, and w
				// keeps the bitangent on one side for both faces.
				t, w = mgl32.Vec3{1, 0, 0}, side
			}
			base := uint32(len(mesh.Vertices) / gfx.MeshFullVertexFloats)
			for i := range 4 {
				point := center
				point[axis] += side * half[axis]
				point[a] += side * float32(2*(i&1)-1) * half[a]
				point[b] += float32(2*(i>>1)-1) * half[b]
				mesh.Vertices = append(mesh.Vertices, point[0], point[1], point[2], n[0], n[1], n[2],
					texcoord(point[0], size), texcoord(point[2], size), t[0], t[1], t[2], w)
			}
			mesh.Indices = append(mesh.Indices, base, base+1, base+2, base+1, base+3, base+2)
		}
	}
}
