package presence

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"math"
	"slices"
	"testing"
	"time"
	"uuid"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/trogonengine/trogon/actors/characters"
	"github.com/trogonengine/trogon/foundation/core"
	"github.com/trogonengine/trogon/foundation/core/contracts/assets"
	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
	"github.com/trogonengine/trogon/foundation/core/contracts/world"
	"github.com/trogonengine/trogon/foundation/core/store"
)

// The test catalog: a rig of four joints, two heads whose meshes order their
// morph targets differently, a rigid hat and eyes on the head.
var (
	bodyMesh, plainMesh, frillMesh = uuid.UUID{0xa0, 1}, uuid.UUID{0xa0, 2}, uuid.UUID{0xa0, 3}
	hatMesh, eyesMesh              = uuid.UUID{0xa0, 4}, uuid.UUID{0xa0, 5}
	heroModel                      = uuid.UUID{0xb0, 1}
	felt                           = uuid.UUID{0xc0, 1}
)

const second = time.Second

func text(s string) core.Text { return core.MustText(s) }

// hero is the model of the skinned parts: an armature above the skeleton,
// then the meshes.
func hero() *assets.Model {
	node := func(name string, parent int32, x, y, z float32) assets.ModelNode {
		return assets.ModelNode{Name: name, Parent: parent, Translation: [3]float32{x, y, z}, Rotation: [4]float32{0, 0, 0, 1}, Scale: [3]float32{1, 1, 1}}
	}
	m := &assets.Model{Name: "hero", Nodes: []assets.ModelNode{
		node("armature", -1, 0, 0, 0), node("hips", 0, 0, 1, 0), node("spine", 1, 0, 0.25, 0), node("head", 2, 0, 0.5, 0),
		node("body", -1, 0, 0, 0), node("plain", -1, 0, 0, 0), node("frill", -1, 0, 0, 0),
	}}
	// Where each joint is at rest, from the ground up.
	height := map[uint32]float32{1: 1, 2: 1.25, 3: 1.75}
	bind := func(n uint32, mesh uuid.UUID, joints ...uint32) {
		m.Nodes[n].Mesh = assets.GUID(mesh)
		b := assets.Binding{Node: n, Joints: joints}
		for _, j := range joints {
			b.InverseBind = append(b.InverseBind, mgl32.Translate3D(0, -height[j], 0))
		}
		for v := range 4 {
			b.Vertices = append(b.Vertices, assets.Influence{Joints: [4]uint16{uint16(v % len(joints))}, Weights: [4]float32{1}})
		}
		m.Bindings = append(m.Bindings, b)
	}
	bind(4, bodyMesh, 3, 1, 2) // the palette is not in the order of the nodes
	bind(5, plainMesh, 3)
	bind(6, frillMesh, 3, 2)
	return m
}

// quad is a mesh of four vertices with the named morph targets.
func quad(name string, targets ...string) *assets.Mesh {
	m := &assets.Mesh{Name: name, Layout: assets.AttrPosition | assets.AttrNormal, VertexCount: 4, Vertices: make([]byte, 4*24), IndexFormat: assets.Index16, Indices: []byte{0, 0, 1, 0, 2, 0, 0, 0, 2, 0, 3, 0}}
	m.Submeshes = []assets.Submesh{{IndexCount: 3}, {FirstIndex: 3, IndexCount: 3}}
	m.Materials = []assets.GUID{{}}
	for _, t := range targets {
		m.Morphs = append(m.Morphs, assets.MorphTarget{Name: t})
	}
	return m
}

func library() map[assets.GUID]assets.Asset {
	return map[assets.GUID]assets.Asset{
		assets.GUID(heroModel): hero(),
		assets.GUID(bodyMesh):  quad("body"),
		assets.GUID(plainMesh): quad("plain", "blink", "smile", "aa"),
		assets.GUID(frillMesh): quad("frill", "freckles", "aa", "smile", "extra", "blink"),
		assets.GUID(hatMesh):   quad("hat"), assets.GUID(eyesMesh): quad("eyes"),
	}
}

func testConfig(t testing.TB) Config {
	t.Helper()
	cfg := DefaultConfig()
	joints, err := Joints(hero())
	if err != nil {
		t.Fatal(err)
	}
	cfg.Rigs = []Rig{{Rig: characters.Rig{ID: "human", BindPose: "a-pose", Slots: []characters.Slot{
		{ID: "body"}, {ID: "head"}, {ID: "eyes", Attach: "head", Optional: true}, {ID: "hat", Attach: "head", Optional: true}}}, Joints: joints}}
	part := func(id, slot string, mesh, skin uuid.UUID, morphs ...string) Part {
		return Part{Part: characters.Part{ID: id, Slot: slot, Rig: "human", BindPose: "a-pose", Source: "test", Rights: "none", Morphs: morphs}, Mesh: mesh, Skin: skin}
	}
	hat := part("hat", "hat", hatMesh, uuid.UUID{})
	hat.Material, hat.At = felt, world.IdentityTransform()
	hat.At.Position = mgl32.Vec3{0, 0.125, 0}
	cfg.Parts = []Part{
		part("body", "body", bodyMesh, heroModel),
		part("plain", "head", plainMesh, heroModel, "blink", "smile", "aa"),
		part("frill", "head", frillMesh, heroModel, "aa", "blink", "freckles", "smile"),
		part("eyes", "eyes", eyesMesh, uuid.UUID{}),
		hat,
	}
	preset := func(id string, parts ...string) Preset {
		return Preset{Rig: "human", Preset: characters.Preset{ID: id, Parts: parts}}
	}
	guide := preset("guide", "body", "plain", "eyes", "hat")
	guide.Weights = map[string]float64{"smile": 0.25}
	cfg.Presets = []Preset{guide, preset("guard", "body", "frill", "eyes"), preset("broken", "body", "plain", "cape")}
	// blink rises from 0 to 1 in a second, and the gaze goes 1 m to the
	// side of a target 1 m ahead.
	cfg.Scripts = map[string]characters.Script{
		"rise": {Expression: []characters.Track{{Morph: "blink", Keys: []characters.Key{{At: 0, Value: 0}, {At: second, Value: 1}}}},
			Gaze: characters.Gaze{Eyes: characters.Angles{Yaw: 0.25, Pitch: 0.25}, Head: characters.Angles{Yaw: 1, Pitch: 1},
				Looks: []characters.Look{{At: 0, Target: [3]float64{0, 0, 1}}, {At: second, Target: [3]float64{1, 0, 1}}}}},
		"talk": {Speech: characters.Speech{Blend: second / 20, Mouth: []string{"smile"}, Cues: []characters.Cue{
			{At: second / 10, Viseme: "aa", Weight: 1}, {At: second / 2}}},
			Blink: characters.Blink{Morph: "blink", Starts: []time.Duration{second / 4}, Close: second / 20, Open: second / 10}},
		"spots": {Expression: []characters.Track{{Morph: "freckles", Keys: []characters.Key{{At: 0, Value: 1}}}}},
	}
	return cfg
}

// fakeAssets is a registry whose assets arrive when a test says so.
type fakeAssets struct {
	assets.Registry
	have     map[assets.GUID]assets.Asset
	asked    []assets.GUID
	state    assets.State
	revision uint32
	released bool
}

func (*fakeAssets) NewScope(string) (assets.ScopeID, error) { return 7, nil }
func (a *fakeAssets) ReleaseScope(assets.ScopeID) error     { a.released = true; return nil }
func (*fakeAssets) Subscribe(func(assets.Event)) func()     { return func() {} }
func (a *fakeAssets) Request(s assets.ScopeID, g assets.GUID, _ assets.Kind) (assets.Handle, error) {
	if s != 7 {
		return 0, errors.New("wrong scope")
	}
	a.asked = append(a.asked, g)
	return assets.Handle(len(a.asked)), nil
}
func (a *fakeAssets) Status(h assets.Handle) assets.Status {
	st := assets.Status{State: a.state, Revision: a.revision, GUID: a.asked[h-1]}
	if a.have[st.GUID] == nil {
		st.State, st.Revision, st.Err = assets.StateFailed, 0, errors.New("no such file")
	}
	return st
}
func (a *fakeAssets) Mesh(h assets.Handle) (*assets.Mesh, bool) {
	m, ok := a.have[a.asked[h-1]].(*assets.Mesh)
	return m, ok
}
func (a *fakeAssets) Model(h assets.Handle) (*assets.Model, bool) {
	m, ok := a.have[a.asked[h-1]].(*assets.Model)
	return m, ok
}

type assetPlugin struct {
	core.BasePlugin
	a *fakeAssets
}

func (assetPlugin) ID() string                  { return "assets" }
func (assetPlugin) Provides() []core.Capability { return []core.Capability{assets.CapAssets} }
func (p assetPlugin) Build(app *core.App) error {
	app.SetResource[assets.Registry](p.a)
	return nil
}

// fakeRenderer holds the skinned meshes.
type fakeRenderer struct {
	gfx.Renderer
	last   gfx.MeshID
	meshes map[gfx.MeshID]gfx.MeshData
	fail   error
	errs   []error
}

func newRenderer() *fakeRenderer {
	return &fakeRenderer{last: 1000, meshes: map[gfx.MeshID]gfx.MeshData{}}
}

func (r *fakeRenderer) CreateMesh(m *gfx.MeshData) (gfx.MeshID, error) {
	if r.fail != nil {
		return 0, r.fail
	}
	if len(m.Skin)*m.Format.Floats() != len(m.Vertices) || len(m.Meshlets) > 0 {
		r.errs = append(r.errs, fmt.Errorf("mesh %q has %d influences", m.Label, len(m.Skin)))
	}
	r.last++
	r.meshes[r.last] = *m
	return r.last, nil
}

func (r *fakeRenderer) DestroyMesh(id gfx.MeshID) error {
	if _, ok := r.meshes[id]; !ok {
		r.errs = append(r.errs, fmt.Errorf("no mesh %d to destroy", id))
	}
	delete(r.meshes, id)
	return nil
}

type renderPlugin struct {
	core.BasePlugin
	r *fakeRenderer
}

func (renderPlugin) ID() string                  { return "render" }
func (renderPlugin) Provides() []core.Capability { return []core.Capability{gfx.CapRenderer} }
func (p renderPlugin) Build(app *core.App) error {
	app.SetResource[*gfx.Packets](&gfx.Packets{})
	return app.AddSystem(core.PostUpdate, core.System{Name: systemPublish, WritesRes: core.Types(core.T[*gfx.Packets]()),
		Run: func(ctx *core.SystemCtx) { ctx.MustResource[*gfx.Packets]().Publish() }})
}
func (p renderPlugin) Init(app *core.App) error { app.SetResource[gfx.Renderer](p.r); return nil }

// scenePlugin puts every mesh instance in the packet as scenerender does, with
// the weights by target of its mesh. Alone, without a renderer, it only
// registers the components.
type scenePlugin struct {
	core.BasePlugin
	have  map[assets.GUID]assets.Asset
	draws bool
	eye   mgl32.Vec3
}

func (*scenePlugin) ID() string                       { return "scenerender" }
func (*scenePlugin) Requires() []core.Capability      { return []core.Capability{world.Capability} }
func (*scenePlugin) OptionalAfter() []core.Capability { return []core.Capability{gfx.CapRenderer} }
func (p *scenePlugin) Build(app *core.App) error {
	if err := world.Register(app, world.Define[gfx.MeshInstance](gfx.DefaultMeshInstance()), world.Define[gfx.MorphWeights](gfx.DefaultMorphWeights())); err != nil || !p.draws {
		return err
	}
	return app.MustResource[world.Systems]().AddSystem(core.PostUpdate, world.System{Derived: true, Decl: core.System{Name: systemExtract, After: []string{"world.propagate_edit"}, Before: []string{systemPublish},
		Reads: core.Types(core.T[gfx.MeshInstance](), core.T[gfx.MorphWeights](), core.T[world.GlobalTransform]()), WritesRes: core.Types(core.T[*gfx.Packets]())},
		Run: func(ctx *core.SystemCtx, _ *core.World, s world.Store) {
			pk := ctx.MustResource[*gfx.Packets]()
			if pk.Extract(ctx.Time()) {
				pk.Back().Views = append(pk.Back().Views, gfx.View{Height: 1080, View: mgl32.Translate3D(-p.eye[0], -p.eye[1], -p.eye[2]), Proj: gfx.PerspectiveReverseZ(1, 16./9, .1)})
				p.extract(ctx, s, pk.Back())
			}
		}})
}

func (p *scenePlugin) extract(ctx *core.SystemCtx, s world.Store, pk *gfx.FramePacket) {
	meshes, weights, global := world.Read[gfx.MeshInstance](ctx, s), world.Read[gfx.MorphWeights](ctx, s), world.Read[world.GlobalTransform](ctx, s)
	s.Each([]core.ComponentID{gfx.MeshInstanceComponentID, world.GlobalTransformComponentID}, func(e world.Entity) bool {
		if _, ok := s.Previous(e); !ok {
			return true
		}
		mi := meshes.Get(e)
		mesh := p.have[assets.GUID(mi.Mesh)].(*assets.Mesh)
		byTarget := make([]float32, len(mesh.Morphs))
		if w := weights.Get(e); w != nil {
			for i := range w.Len() {
				if t := mesh.MorphIndex(w.Targets.At(i).Text().String()); t >= 0 {
					byTarget[t] = w.At(i)
				}
			}
		}
		in := gfx.Instance{Entity: s.ID(e), Mesh: rigid(mi.Mesh), Transform: matrix(global.Get(e)), Morphs: pk.AddMorphs(byTarget)}
		for i := range mesh.Submeshes {
			in.Submesh = uint32(i)
			pk.Instances = append(pk.Instances, in)
		}
		return true
	})
}

// rigid is the mesh that the fake scene uploaded for an asset.
func rigid(mesh uuid.UUID) gfx.MeshID { return gfx.MeshID(mesh[1]) }

// testRig is a running app with one play world.
type testRig struct {
	t     testing.TB
	app   *core.App
	p     *Plugin
	w     *core.World
	s     world.Store
	a     *fakeAssets
	r     *fakeRenderer
	scene *scenePlugin
	log   *bytes.Buffer
}

type plugins uint8

const (
	headless plugins = iota // the world alone
	scene                   // and the components of scenerender
	screen                  // and assets, a renderer and scenerender
)

func newTestRig(t testing.TB, cfg Config, w plugins) *testRig {
	t.Helper()
	g := &testRig{t: t, log: &bytes.Buffer{}, a: &fakeAssets{have: library(), state: assets.StateReady, revision: 1}, r: newRenderer()}
	g.scene = &scenePlugin{have: library(), draws: w == screen}
	cfg.Log = slog.New(slog.NewTextHandler(io.MultiWriter(g.log), nil))
	g.p = NewPlugin(cfg)
	list := []core.Plugin{store.NewPlugin(), g.p}
	if w >= scene {
		list = append(list, g.scene)
	}
	if w == screen {
		list = append(list, assetPlugin{a: g.a}, renderPlugin{r: g.r})
	}
	g.app = core.NewApp(list...)
	if err := g.app.Start(); err != nil {
		t.Fatal(err)
	}
	g.app.Clock().SetPaused(true)
	var err error
	if g.w, err = g.app.CreateWorld(core.WorldConfig{Name: "play", Mode: core.WorldPlay, Seed: 9}); err != nil {
		t.Fatal(err)
	}
	g.s, _ = world.StoreOf(g.w)
	t.Cleanup(func() {
		if err := g.app.Shutdown(); err != nil {
			t.Error(err)
		}
		if len(g.r.meshes) != 0 || len(g.r.errs) != 0 {
			t.Errorf("after Shutdown %d meshes are left; errors %v", len(g.r.meshes), g.r.errs)
		}
		if w == screen && !g.a.released {
			t.Error("the asset scope was not released")
		}
	})
	return g
}

func charID(n int) uuid.UUID { return uuid.UUID{0x10, byte(n >> 8), byte(n)} }

// add spawns character n at x metres.
func (g *testRig) add(n int, preset, script string) {
	g.t.Helper()
	e, err := g.s.Spawn(charID(n))
	if err != nil {
		g.t.Fatal(err)
	}
	if _, err := g.s.Add(e, world.TransformComponentID); err != nil {
		g.t.Fatal(err)
	}
	if _, err := g.s.Add(e, CharacterComponentID); err != nil {
		g.t.Fatal(err)
	}
	g.s.Get(e, world.TransformComponentID).(*world.Transform).Position = mgl32.Vec3{float32(n)}
	ch := g.char(n)
	ch.Preset, ch.Script = text(preset), text(script)
}

// char returns character n to change.
func (g *testRig) char(n int) *Character {
	g.t.Helper()
	ch := getAs[*Character](g, charID(n), CharacterComponentID)
	g.s.Touch()
	return ch
}

func getAs[P any](g *testRig, id uuid.UUID, c core.ComponentID) P {
	g.t.Helper()
	e, _ := g.s.Lookup(id)
	p, ok := g.s.Get(e, c).(P)
	if !ok {
		g.t.Fatalf("entity %s has no component %d", id, c)
	}
	return p
}

func (g *testRig) destroy(id uuid.UUID) {
	g.t.Helper()
	e, _ := g.s.Lookup(id)
	if err := g.s.Destroy(e); err != nil {
		g.t.Fatal(err)
	}
}

func (g *testRig) tick(n int) {
	g.t.Helper()
	for range n {
		g.app.Clock().RequestTicks(1)
		g.frame()
	}
}

func (g *testRig) frame() {
	g.t.Helper()
	if err := g.app.Frame(time.Millisecond); err != nil {
		g.t.Fatal(err)
	}
}

func (g *testRig) cast() *Cast {
	c, ok := Of(g.w)
	if !ok {
		g.t.Fatal("the world has no Cast")
	}
	return c
}

// weight is that of a morph on a part of character n.
func (g *testRig) weight(n int, part, morph string) float32 {
	g.t.Helper()
	mw := getAs[*gfx.MorphWeights](g, PartID(charID(n), "human", part), gfx.MorphWeightsComponentID)
	i := mw.Index(morph)
	if i < 0 {
		g.t.Fatalf("part %s has no morph %s", part, morph)
	}
	return mw.At(i)
}

// pieces lists the parts and joints of character n by name, sorted.
func (g *testRig) pieces(n int) (out []string) {
	g.s.Each([]core.ComponentID{PieceComponentID}, func(e world.Entity) bool {
		if pc := g.s.Get(e, PieceComponentID).(*Piece); pc.Character == charID(n) {
			out = append(out, [...]string{"part ", "joint "}[pc.Kind]+pc.Name.String())
		}
		return true
	})
	slices.Sort(out)
	return out
}

var skeleton = []string{"joint armature", "joint head", "joint hips", "joint spine"}

func withParts(parts ...string) []string {
	out := slices.Clone(skeleton)
	for _, p := range parts {
		out = append(out, "part "+p)
	}
	slices.Sort(out)
	return out
}

func (g *testRig) packet() *gfx.FramePacket {
	g.t.Helper()
	p, ok := g.app.MustResource[*gfx.Packets]().Front()
	if !ok {
		g.t.Fatal("no packet")
	}
	return p
}

// instances are those of a part of character n in the packet.
func (g *testRig) instances(n int, part string) (out []gfx.Instance) {
	for _, in := range g.packet().Instances {
		if in.Entity == PartID(charID(n), "human", part) {
			out = append(out, in)
		}
	}
	return out
}

func same(a, b float32) bool { return math.Abs(float64(a-b)) < 1e-5 }

func closeTo(a, b mgl32.Vec3) bool { return a.Sub(b).Len() < 1e-5 }
