package terrain

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"maps"
	"slices"
	"testing"
	"time"
	"uuid"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/trogonengine/trogon/environment/procedural"
	"github.com/trogonengine/trogon/foundation/core"
	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
	"github.com/trogonengine/trogon/foundation/core/contracts/physics"
	"github.com/trogonengine/trogon/foundation/core/contracts/world"
	"github.com/trogonengine/trogon/foundation/core/store"
)

// fakeSpace is the grounds of a physics.Space; its other methods are nil.
type fakeSpace struct {
	physics.Space
	grounds      map[uuid.UUID]physics.Ground
	set, removed int
	stepped      int // grounds the last step saw
	refuseAfter  int // accepted calls before an injected failure
	refuse       error
}

func (s *fakeSpace) SetGround(id uuid.UUID, g physics.Ground) error {
	if s.refuse != nil && s.set >= s.refuseAfter {
		return s.refuse
	}
	if err := g.Check(); err != nil {
		return err
	}
	s.grounds[id] = g
	s.set++
	return nil
}

func (s *fakeSpace) RemoveGround(id uuid.UUID) bool {
	_, ok := s.grounds[id]
	delete(s.grounds, id)
	s.removed++
	return ok
}

func (s *fakeSpace) Ground(id uuid.UUID) (physics.Ground, bool) {
	g, ok := s.grounds[id]
	return g, ok
}

func (s *fakeSpace) GroundIDs(dst []uuid.UUID) []uuid.UUID {
	for id := range s.grounds {
		dst = append(dst, id)
	}
	slices.SortFunc(dst, compareIDs)
	return dst
}

func compareIDs(a, b uuid.UUID) int { return bytes.Compare(a[:], b[:]) }

func (s *fakeSpace) hash(h *core.StateHasher) {
	for _, id := range s.GroundIDs(nil) {
		g := s.grounds[id]
		h.UUID(id)
		h.Uint32(g.Layer)
		for _, v := range append(g.Origin[:], g.Heights...) {
			h.Float32(v)
		}
	}
}

// fakePhysics installs a fakeSpace on every world and looks at it in
// physics.step.
type fakePhysics struct{ core.BasePlugin }

func (fakePhysics) ID() string                  { return "physics" }
func (fakePhysics) Provides() []core.Capability { return []core.Capability{physics.Capability} }
func (fakePhysics) Requires() []core.Capability { return []core.Capability{world.Capability} }
func (fakePhysics) Build(app *core.App) error {
	return errors.Join(world.Register(app, world.Define[physics.Collider](physics.DefaultCollider())),
		app.AddWorldHooks(core.WorldHooks{Owner: "physics", Create: func(w *core.World) error {
			s := &fakeSpace{grounds: map[uuid.UUID]physics.Ground{}}
			w.SetCheckpointResource[physics.Space](s, func() (func() error, error) {
				was := maps.Clone(s.grounds)
				return func() error { s.grounds = maps.Clone(was); return nil }, nil
			})
			return w.AddStateHashSource("physics.grounds", s.hash)
		}}),
		app.MustResource[world.Systems]().AddSystem(core.FixedUpdate, world.System{
			Decl: core.System{Name: physics.SystemStep, After: []string{"world.propagate"}, Before: []string{"world.flush"},
				Writes: core.Types(core.T[world.GlobalTransform]())},
			Run: func(_ *core.SystemCtx, w *core.World, _ world.Store) { s := spaceOf(w); s.stepped = len(s.grounds) },
		}))
}

func spaceOf(w *core.World) *fakeSpace {
	s, _ := physics.SpaceOf(w)
	f, _ := s.(*fakeSpace)
	return f
}

// fakeRenderer records uploads; its other methods are nil.
type fakeRenderer struct {
	gfx.Renderer
	last      uint64
	meshes    map[gfx.MeshID]gfx.MeshData
	textures  map[gfx.TextureID]gfx.TextureData
	materials map[gfx.MaterialID]gfx.MaterialDesc
	made      int   // meshes created
	fail      error // of the next CreateMesh, and those after it
	errs      []error
}

func newRenderer() *fakeRenderer {
	return &fakeRenderer{meshes: map[gfx.MeshID]gfx.MeshData{}, textures: map[gfx.TextureID]gfx.TextureData{}, materials: map[gfx.MaterialID]gfx.MaterialDesc{}}
}

func (r *fakeRenderer) wrong(format string, args ...any) error {
	err := fmt.Errorf(format, args...)
	r.errs = append(r.errs, err)
	return err
}

func (r *fakeRenderer) CreateMesh(m *gfx.MeshData) (gfx.MeshID, error) {
	if r.fail != nil {
		return 0, r.fail
	}
	n := uint32(len(m.Vertices) / m.Format.Floats())
	for _, i := range m.Indices {
		if i >= n {
			return 0, r.wrong("index %d of %d vertices", i, n)
		}
	}
	if len(m.Indices) == 0 || len(m.Indices)%3 != 0 {
		return 0, r.wrong("%d indices", len(m.Indices))
	}
	r.last++
	r.made++
	// The drawer reuses its buffers once the call returns, as the
	// renderer allows.
	c := *m
	c.Vertices, c.Indices = slices.Clone(m.Vertices), slices.Clone(m.Indices)
	r.meshes[gfx.MeshID(r.last)] = c
	return gfx.MeshID(r.last), nil
}

func (r *fakeRenderer) UploadTexture(t *gfx.TextureData) (gfx.TextureID, error) {
	for i, m := range t.Mips {
		if want := gfx.LevelBytes(t.Format, t.Width, t.Height, uint32(i)); uint64(len(m)) != want {
			return 0, r.wrong("level %d has %d bytes, want %d", i, len(m), want)
		}
	}
	if len(t.Mips) > int(gfx.MipCount(t.Width, t.Height)) {
		return 0, r.wrong("%d levels for %d texels", len(t.Mips), t.Width)
	}
	r.last++
	r.textures[gfx.TextureID(r.last)] = *t
	return gfx.TextureID(r.last), nil
}

func (r *fakeRenderer) CreateMaterial(m *gfx.MaterialDesc) (gfx.MaterialID, error) {
	if t := m.Textures.BaseColor; t != 0 {
		if _, ok := r.textures[t]; !ok {
			return 0, r.wrong("material of texture %d, which is not there", t)
		}
	}
	r.last++
	r.materials[gfx.MaterialID(r.last)] = *m
	return gfx.MaterialID(r.last), nil
}

func (r *fakeRenderer) DestroyMesh(id gfx.MeshID) error {
	if _, ok := r.meshes[id]; !ok {
		return r.wrong("no mesh %d to destroy", id)
	}
	delete(r.meshes, id)
	return nil
}

func (r *fakeRenderer) DestroyTexture(id gfx.TextureID) error {
	if _, ok := r.textures[id]; !ok {
		return r.wrong("no texture %d to destroy", id)
	}
	for _, m := range r.materials {
		if m.Textures.BaseColor == id {
			return r.wrong("texture %d destroyed before its material", id)
		}
	}
	delete(r.textures, id)
	return nil
}

func (r *fakeRenderer) DestroyMaterial(id gfx.MaterialID) error {
	if _, ok := r.materials[id]; !ok {
		return r.wrong("no material %d to destroy", id)
	}
	delete(r.materials, id)
	return nil
}

func (r *fakeRenderer) live() int { return len(r.meshes) + len(r.textures) + len(r.materials) }

// fakeRender publishes the packets, as the render plugin does.
type fakeRender struct {
	core.BasePlugin
	r *fakeRenderer
}

func (fakeRender) ID() string                  { return "render" }
func (fakeRender) Provides() []core.Capability { return []core.Capability{gfx.CapRenderer} }
func (p fakeRender) Build(app *core.App) error {
	app.SetResource[*gfx.Packets](&gfx.Packets{})
	return app.AddSystem(core.PostUpdate, core.System{Name: systemPublish, WritesRes: core.Types(core.T[*gfx.Packets]()),
		Run: func(ctx *core.SystemCtx) { ctx.MustResource[*gfx.Packets]().Publish() }})
}
func (p fakeRender) Init(app *core.App) error {
	app.SetResource[gfx.Renderer](p.r)
	return nil
}

// fakeScene adds the view of a camera at eye, as scenerender does.
type fakeScene struct {
	core.BasePlugin
	gfx.SceneExtractor
	eye   mgl32.Vec3
	blind bool // no camera
}

func (*fakeScene) ID() string { return "scenerender" }
func (*fakeScene) Requires() []core.Capability {
	return []core.Capability{world.Capability, gfx.CapRenderer}
}
func (p *fakeScene) Build(app *core.App) error {
	app.SetResource[gfx.SceneExtractor](p)
	return errors.Join(world.Register(app, world.Define[gfx.MeshInstance](gfx.DefaultMeshInstance())),
		app.AddSystem(core.PostUpdate, core.System{Name: systemExtract, Before: []string{systemPublish}, WritesRes: core.Types(core.T[*gfx.Packets]()),
			Run: func(ctx *core.SystemCtx) {
				pk := ctx.MustResource[*gfx.Packets]()
				if pk.Extract(ctx.Time()) && !p.blind {
					turn := mgl32.HomogRotate3D(0.7, mgl32.Vec3{1, 2, 3}.Normalize())
					pk.Back().Views = append(pk.Back().Views, gfx.View{View: turn.Mul4(mgl32.Translate3D(-p.eye[0], -p.eye[1], -p.eye[2]))})
				}
			}}))
}

// rig is a running app with one play world.
type rig struct {
	t     testing.TB
	app   *core.App
	p     *Plugin
	w     *core.World
	store world.Store
	space *fakeSpace // nil without physics
	r     *fakeRenderer
	scene *fakeScene
	log   *bytes.Buffer
}

type parts struct{ physics, render bool }

var (
	terrainID = uuid.UUID{0x40, 1}
	focusID   = uuid.UUID{0x50, 1}
)

func newRig(t testing.TB, cfg Config, with parts) *rig {
	t.Helper()
	g := &rig{t: t, log: &bytes.Buffer{}, r: newRenderer(), scene: &fakeScene{}}
	if cfg.Log == nil {
		cfg.Log = slog.New(slog.NewTextHandler(io.MultiWriter(g.log), nil))
	}
	g.p = NewPlugin(cfg)
	plugins := []core.Plugin{store.NewPlugin(), g.p}
	if with.physics {
		plugins = append(plugins, fakePhysics{})
	}
	if with.render {
		plugins = append(plugins, fakeRender{r: g.r}, g.scene)
	}
	g.app = core.NewApp(plugins...)
	if err := g.app.Start(); err != nil {
		t.Fatal(err)
	}
	g.app.Clock().SetPaused(true)
	t.Cleanup(func() {
		if err := g.app.Shutdown(); err != nil {
			t.Error(err)
		}
		if n := g.r.live(); n != 0 || len(g.r.errs) != 0 {
			t.Errorf("after Shutdown %d uploads are left; errors %v", n, g.r.errs)
		}
	})
	g.use("play", core.WorldPlay)
	return g
}

func (g *rig) use(name string, mode core.WorldMode) {
	g.t.Helper()
	w, err := g.app.CreateWorld(core.WorldConfig{Name: name, Mode: mode, Seed: 9})
	if err != nil {
		g.t.Fatal(err)
	}
	g.w, g.space = w, spaceOf(w)
	g.store, _ = world.StoreOf(w)
}

// small is a terrain that is quick to make: 16 m patches.
func small() Terrain {
	t := DefaultTerrain()
	t.PatchSize, t.ViewDistance, t.PhysicsDistance, t.Roads = 16, 80, 16, false
	return t
}

func (g *rig) add(id uuid.UUID, c core.ComponentID) any {
	g.t.Helper()
	e, ok := g.store.Lookup(id)
	if !ok {
		var err error
		if e, err = g.store.Spawn(id); err != nil {
			g.t.Fatal(err)
		}
	}
	v, err := g.store.Add(e, c)
	if err != nil {
		g.t.Fatal(err)
	}
	return v
}

func (g *rig) terrain(id uuid.UUID, t Terrain) { *g.add(id, TerrainComponentID).(*Terrain) = t }

// edit returns the terrain component to change.
func (g *rig) edit() *Terrain {
	e, _ := g.store.Lookup(terrainID)
	g.store.Touch()
	return g.store.Get(e, TerrainComponentID).(*Terrain)
}

func (g *rig) focus(id uuid.UUID, x, z float32) {
	g.add(id, FocusComponentID)
	g.add(id, world.TransformComponentID)
	g.walk(id, x, z)
}

func (g *rig) walk(id uuid.UUID, x, z float32) {
	e, _ := g.store.Lookup(id)
	g.store.Get(e, world.TransformComponentID).(*world.Transform).Position = mgl32.Vec3{x, 0, z}
	g.store.Touch()
}

func (g *rig) destroy(id uuid.UUID) {
	g.t.Helper()
	e, _ := g.store.Lookup(id)
	if err := g.store.Destroy(e); err != nil {
		g.t.Fatal(err)
	}
}

func (g *rig) tick() {
	g.t.Helper()
	g.app.Clock().RequestTicks(1)
	g.frame()
}

// frame runs a frame and waits for the uploads it started to be made, so
// that the next frame uploads them; the drawer itself never waits.
func (g *rig) frame() {
	g.t.Helper()
	g.frameOnly()
	if g.p != nil {
		g.p.draw.wait()
	}
}

// frameOnly runs a frame without waiting for the uploads to be made.
func (g *rig) frameOnly() {
	g.t.Helper()
	if err := g.app.Frame(time.Millisecond); err != nil {
		g.t.Fatal(err)
	}
}

func (g *rig) mapOf() *Map {
	m, ok := Of(g.w)
	if !ok {
		g.t.Fatal("the world has no Map")
	}
	return m
}

// cellsOf lists the patches of the world's grounds, sorted.
func (g *rig) cellsOf(size int32) []procedural.Cell {
	var out []procedural.Cell
	for _, gr := range g.space.grounds {
		out = append(out, procedural.Cell{X: int32(gr.Origin[0]) / size, Z: int32(gr.Origin[2]) / size})
	}
	return sortCells(out)
}

func sortCells(c []procedural.Cell) []procedural.Cell {
	slices.SortFunc(c, func(a, b procedural.Cell) int {
		if a.Z != b.Z {
			return int(a.Z - b.Z)
		}
		return int(a.X - b.X)
	})
	return slices.Compact(c)
}

func square(x, z, r int32) (out []procedural.Cell) {
	for j := z - r; j <= z+r; j++ {
		for i := x - r; i <= x+r; i++ {
			out = append(out, procedural.Cell{X: i, Z: j})
		}
	}
	return out
}
