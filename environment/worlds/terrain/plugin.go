// Package terrain puts a generated world in a running game: ground to walk
// on around every focus, ground to see around the camera, and the props
// beside the roads.
//
// A world asks for it with one worlds.terrain component; worlds.terrain_focus
// marks the entities that need solid ground. The plugin has two halves that
// can reuse immutable terrain samples:
//
//   - the simulation half, [SystemGround] in FixedUpdate, before
//     physics.step. It keeps the grounds of the world's physics.Space and
//     places the road props. The grounds of a tick are those within the
//     physics distance of where the foci are in that tick, whatever came
//     before, so restoring a checkpoint needs nothing from the plugin. It
//     runs without a renderer and can warm requested patches without physics;
//   - the drawing half, [SystemDraw] in PostUpdate, after
//     scenerender.extract. It uploads the patches around the packet's
//     first view, a few each frame and the nearest first, and appends their
//     instances. Their samples, meshes and textures are made on other
//     goroutines while frames go on; a frame only uploads what is made. It
//     is there only with a renderer.
//
// By default road props are ordinary entities and part of the simulation state: placed
// once, saved in checkpoints and saves, and left to gameplay from then on.
// Their IDs follow from the terrain's entity, its settings and their place,
// and Terrain.Props remembers that they were placed, so loading a save never
// makes them twice. Changing the terrain replaces them; removing it removes
// them.
package terrain

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"maps"
	"math"
	"slices"
	"uuid"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/trogonengine/trogon/environment/procedural"
	"github.com/trogonengine/trogon/environment/worlds"
	"github.com/trogonengine/trogon/environment/worlds/terrain/internal/land"
	"github.com/trogonengine/trogon/foundation/core"
	"github.com/trogonengine/trogon/foundation/core/contracts/assets"
	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
	"github.com/trogonengine/trogon/foundation/core/contracts/physics"
	"github.com/trogonengine/trogon/foundation/core/contracts/world"
)

// ID is the plugin's ID.
const ID = "worlds.terrain"

// The plugin's systems. A system that writes *gfx.Packets in PostUpdate
// runs before or after SystemDraw; one that spawns or destroys through the
// command buffer in FixedUpdate, before or after SystemGround.
const (
	SystemGround = "terrain.ground"
	SystemDraw   = "terrain.draw"
)

// The systems of other plugins that the halves run before or after, when
// they are there.
const (
	systemExtract = "scenerender.extract"
	systemPublish = "render.publish"
)

// Prop is what stands for a kind of prop.
type Prop struct {
	Mesh     uuid.UUID // a mesh asset
	Material uuid.UUID // a material asset, or nil for the mesh's own
	// Collider is the prop's shape, or nil for one to walk through.
	Collider *physics.Collider
}

// Config is what the terrains of an App share. Start from [DefaultConfig].
type Config struct {
	Ground Ground // optional layered PBR terrain
	// World names the world to draw, as scenerender's Config.World. Empty
	// draws the first live world.
	World string
	// Roads places the road network; the component sets its landmarks and
	// prop spacing.
	Roads worlds.RoadConfig
	// Edits is the saved placement layer for each generated network.
	// NewPlugin takes a copy. Read Network.Conflicts after generation.
	Edits worlds.Edits
	// Landscape applies ordered sculpting, road, river and planting strokes after generation.
	Landscape []worlds.Stroke
	// Crossings cut passages into the height field and add finite roofs
	// and bridges. NewPlugin copies the layer and all cover intervals.
	Crossings []worlds.Crossing
	// StreamProps projects only the props within PhysicsDistance of active
	// foci. They stay until every focus is one patch further away. An evicted
	// prop is recreated from the edited network on return.
	// Keep this off for props with mutable, unsaved gameplay state.
	StreamProps bool
	// Props maps the asset name of a road prop ("tree") to what stands for
	// it. Props without an entry are not placed.
	Props map[string]Prop

	// Colors are the ground's colours by biome, linear RGB; that of Water
	// is the bed's. Variation is how far the ground strays from them, as a
	// share from 0 to 1.
	Colors    [worlds.Path + 1]mgl32.Vec3
	Variation float32
	Roughness float32
	// WaterColor and WaterRoughness are of the opaque surface at height 0.
	WaterColor     mgl32.Vec3
	WaterRoughness float32

	// DetailDistance is how far ground is drawn in full detail, in metres.
	// Vertices are twice as far apart beyond it, and again at each doubling
	// of the distance.
	DetailDistance float32
	// Stream limits optional player, camera and mission requests per world.
	Stream StreamBudget
	// Uploads is the most patches uploaded in one frame.
	Uploads int
	// Workers is how many goroutines generate; below 1, one per CPU.
	// Nothing but speed depends on it.
	Workers int
	// Log receives each refused terrain once; nil is slog.Default().
	Log *slog.Logger
}

// DefaultConfig draws temperate ground and places no props.
func DefaultConfig() Config {
	return Config{
		Roads: worlds.DefaultRoadConfig(),
		Colors: [...]mgl32.Vec3{
			worlds.Water:  {0.16, 0.13, 0.08},
			worlds.Grass:  {0.08, 0.17, 0.035},
			worlds.Forest: {0.04, 0.09, 0.025},
			worlds.Rock:   {0.19, 0.18, 0.17},
			worlds.Path:   {0.25, 0.18, 0.1},
		},
		Variation:      0.25,
		Roughness:      0.95,
		WaterColor:     mgl32.Vec3{0.02, 0.08, 0.11},
		WaterRoughness: 0.08,
		DetailDistance: 64,
		Uploads:        4,
		Stream:         StreamBudget{LoadsPerTick: 4, MaxPatches: 128, MaxSampleBytes: 8 << 20, MaxRequests: 4096},
	}
}

func (c *Config) check() error {
	share := func(what string, v float32) error {
		if !(v >= 0 && v <= 1) {
			return fmt.Errorf("%s %v is not within 0 to 1", what, v)
		}
		return nil
	}
	errs := []error{c.Ground.check(), share("variation", c.Variation), share("roughness", c.Roughness), share("water roughness", c.WaterRoughness)}
	for i, v := range append(slices.Clone(c.Colors[:]), c.WaterColor) {
		name := "water surface"
		if i < len(c.Colors) {
			name = worlds.Biome(i).String()
		}
		for _, x := range v {
			errs = append(errs, share(name+" colour", x))
		}
	}
	if !(c.DetailDistance > 0) || math.IsInf(float64(c.DetailDistance), 0) {
		errs = append(errs, fmt.Errorf("detail distance %v m is not a positive number", c.DetailDistance))
	}
	if b := c.Stream; b.LoadsPerTick < 1 || b.MaxPatches < 1 || b.MaxSampleBytes < 1 || b.MaxRequests < 1 {
		errs = append(errs, errors.New("terrain stream budgets must be positive"))
	}
	if c.Uploads < 1 {
		errs = append(errs, fmt.Errorf("%d uploads a frame; at least 1 is needed", c.Uploads))
	}
	for _, name := range slices.Sorted(maps.Keys(c.Props)) {
		if c.Props[name].Mesh == (uuid.UUID{}) {
			errs = append(errs, fmt.Errorf("prop %q has no mesh", name))
		}
	}
	if _, err := c.Edits.Canonical(); err != nil {
		errs = append(errs, err)
	}
	errs = append(errs, worlds.CheckCrossings(c.Crossings, land.Limit))
	return errors.Join(errs...)
}

// Plugin is the terrain plugin. It requires the world store; physics and
// the renderer are optional.
type Plugin struct {
	core.BasePlugin
	cfg   Config
	props map[string]land.Prop
	draw  drawer
	tasks *core.TaskGroup // its context ends with the App

	// Tick state, kept here so a tick allocates nothing. The world's store
	// and views are borrowed: ground sets them and clears them before it
	// returns.
	focuses    world.View[Focus, *Focus]                                 //god3:borrowed
	global     world.View[world.GlobalTransform, *world.GlobalTransform] //god3:borrowed
	land       *land.Land
	foci       []procedural.Cell
	withFocus  []core.ComponentID
	visitFocus func(world.Entity) bool
}

// NewPlugin returns the plugin. Build reports what is wrong with cfg.
func NewPlugin(cfg Config) *Plugin {
	if cfg.Log == nil {
		cfg.Log = slog.Default()
	}
	cfg.Ground.Layers = slices.Clone(cfg.Ground.Layers)
	cfg.Ground.Strokes = slices.Clone(cfg.Ground.Strokes)
	cfg.Edits = slices.Clone(cfg.Edits)
	cfg.Landscape = slices.Clone(cfg.Landscape)
	for i := range cfg.Landscape {
		cfg.Landscape[i].Points = slices.Clone(cfg.Landscape[i].Points)
	}
	cfg.Crossings = slices.Clone(cfg.Crossings)
	for i := range cfg.Crossings {
		cfg.Crossings[i].Covers = slices.Clone(cfg.Crossings[i].Covers)
	}
	p := &Plugin{cfg: cfg, withFocus: []core.ComponentID{FocusComponentID, world.GlobalTransformComponentID}}
	p.visitFocus = p.focus
	p.draw.cfg = &p.cfg
	return p
}

// ID implements [core.Plugin].
func (*Plugin) ID() string { return ID }

// Requires implements [core.Plugin].
func (*Plugin) Requires() []core.Capability { return []core.Capability{world.Capability} }

// OptionalAfter implements [core.Plugin]. The asset registry is there
// because scenerender needs it: with the same needs, and an ID that sorts
// after it, the plugin is built after scenerender and can order its drawing
// after scenerender.extract.
func (*Plugin) OptionalAfter() []core.Capability {
	return []core.Capability{physics.Capability, gfx.CapRenderer, assets.CapAssets}
}

// Build registers the components, a Map on every world and the systems.
func (p *Plugin) Build(app *core.App) error {
	if err := p.cfg.check(); err != nil {
		return fmt.Errorf("%s: %w", ID, err)
	}
	p.props = make(map[string]land.Prop, len(p.cfg.Props))
	for name, c := range p.cfg.Props {
		mi := gfx.DefaultMeshInstance()
		mi.Mesh, mi.Material = c.Mesh, c.Material
		lp := land.Prop{Components: []core.ComponentID{gfx.MeshInstanceComponentID}, Writes: land.Writes(&mi)}
		if c.Collider != nil {
			lp.Components = append(lp.Components, physics.ColliderComponentID)
			lp.Writes = append(lp.Writes, land.Writes(c.Collider)...)
		}
		p.props[name] = lp
	}
	if err := world.Register(app, world.Define[Terrain](DefaultTerrain()), world.Define[Focus](DefaultFocus())); err != nil {
		return err
	}
	if err := app.AddWorldHooks(core.WorldHooks{Owner: ID, Create: p.create, Destroy: p.destroy}); err != nil {
		return err
	}
	systems, ok := app.Resource[world.Systems]()
	if !ok {
		return core.Codef(core.CodeInternal, "%s: no world.Systems resource", ID)
	}
	ground := core.System{
		Name:      SystemGround,
		After:     []string{"world.propagate"},
		Before:    []string{"world.flush"},
		Reads:     core.Types(core.T[Focus](), core.T[world.GlobalTransform]()),
		Writes:    core.Types(core.T[Terrain]()),
		WritesRes: core.Types(core.T[*world.CommandBuffer]()),
		// It adds and removes the grounds of the world's physics.Space,
		// which no system declares.
		Alone: true,
	}
	if app.HasCapability(physics.Capability) {
		ground.Before = append(ground.Before, physics.SystemStep)
	}
	if err := systems.AddSystem(core.FixedUpdate, world.System{Decl: ground, Run: p.ground}); err != nil {
		return err
	}
	if !app.HasCapability(gfx.CapRenderer) {
		return nil
	}
	draw := core.System{
		Name:      SystemDraw,
		After:     []string{"world.propagate_edit"},
		Before:    []string{systemPublish},
		Reads:     core.Types(core.T[Terrain](), core.T[Focus](), core.T[world.GlobalTransform]()),
		WritesRes: core.Types(core.T[*gfx.Packets](), core.T[gfx.Renderer]()),
	}
	if app.HasResource[gfx.SceneExtractor]() {
		draw.After = append(draw.After, systemExtract)
	}
	// It writes no world state, so edit worlds are drawn too.
	return systems.AddSystem(core.PostUpdate, world.System{Decl: draw, Derived: true, Run: p.draw.run})
}

// Init makes the task group whose context ends generation at shutdown, and
// starts the workers of the drawing half.
func (p *Plugin) Init(app *core.App) error {
	g, err := app.NewTaskGroup(ID, nil)
	if err != nil {
		return err
	}
	p.tasks = g
	if !app.HasCapability(gfx.CapRenderer) {
		return nil
	}
	p.draw.tasks = g
	if p.draw.pool, err = core.NewPool(g, p.cfg.Workers); err != nil {
		return err
	}
	p.draw.app = app
	if pk, ok := app.Resource[*gfx.Packets](); ok {
		pk.AddChangeSource(p.draw.changed)
	}
	return nil
}

// Uploads returns how many patches were uploaded so far, each counted again
// when its detail changes or new tracks are painted on it. A window that draws on demand, such as an
// editor's, draws once more whenever it moved. Use it on the goroutine that
// drives the App.
func (p *Plugin) Uploads() uint64 { return p.draw.uploads }

// Shutdown stops making uploads and frees every upload, before the
// renderer closes.
func (p *Plugin) Shutdown(*core.App) error {
	p.draw.stop()
	p.draw.reset(nil)
	return nil
}

// SetWorld draws another world from the next frame, as scenerender's.
func (p *Plugin) SetWorld(name string) {
	if p.cfg.World != name {
		p.cfg.World = name
		p.draw.reset(nil)
	}
}

func (p *Plugin) create(w *core.World) error {
	w.SetDerivedResource[*Map](newMap(&p.cfg, w))
	return nil
}

func (p *Plugin) destroy(w *core.World) error {
	if p.draw.w == w {
		p.draw.reset(nil)
	}
	w.RemoveResource[*Map]()
	return nil
}

// ground places props and collision surfaces around the same active foci.
func (p *Plugin) ground(ctx *core.SystemCtx, w *core.World, s world.Store) {
	m, ok := Of(w)
	if !ok {
		return
	}
	l := m.resolve(ctx)
	sp, hasPhysics := physics.SpaceOf(w)
	p.foci = p.foci[:0]
	if (hasPhysics || p.cfg.StreamProps) && l != nil && m.from.PhysicsDistance > 0 {
		p.focuses, p.global, p.land = world.Read[Focus](ctx, s), world.Read[world.GlobalTransform](ctx, s), l
		s.Each(p.withFocus, p.visitFocus)
		p.focuses, p.global, p.land = world.View[Focus, *Focus]{}, world.View[world.GlobalTransform, *world.GlobalTransform]{}, nil
		p.foci = land.SortCells(p.foci)
	}
	a := land.Around{Terrain: m.id, Layer: m.from.Layer, Foci: p.foci}
	if l != nil {
		a.Radius = radius(m.from.PhysicsDistance, m.from.PatchSize)
	}
	required, changed := m.grounds.Prepare(l, a)
	p.place(ctx, w, s, m, l)
	// The source holds only immutable samples. A different seed, terrain
	// or stamp set can never supply a patch. Residency is independent.
	err := m.stream.update(p.ctx(), l, required, changed, &p.cfg, p.draw.window)
	if err == nil && hasPhysics {
		err = m.grounds.Update(sp, m.stream.window)
	}
	if err != nil && err.Error() != m.groundErr {
		m.groundErr = err.Error()
		p.cfg.Log.Error("terrain ground", "entity", m.id, "world", w.Name(), "err", err)
	}
}

// ctx ends when the App shuts down.
func (p *Plugin) ctx() context.Context {
	if p.tasks != nil {
		return p.tasks.Context()
	}
	return context.Background()
}

func (p *Plugin) focus(e world.Entity) bool {
	if !p.focuses.Get(e).Active {
		return true
	}
	at := p.global.Get(e).Position
	if c, ok := p.land.Cell(at[0], at[2]); ok {
		p.foci = append(p.foci, c)
	}
	return true
}

// place brings the props in line with the terrain, once: the component
// remembers which were placed. Without a terrain there is no component to
// remember, and what one left is looked for each tick.
func (p *Plugin) place(ctx *core.SystemCtx, w *core.World, s world.Store, m *Map, l *land.Land) {
	var window *land.Grounds
	if p.cfg.StreamProps {
		window = &m.grounds
	}
	key := l.PropsKey(p.props, window)
	e, ok := s.Lookup(m.id)
	if ok {
		t := world.Read[Terrain](ctx, s).Get(e)
		if t.Props == key && (key != 0 || m.propsCleared && m.propsEpoch == w.Epoch()) {
			return
		}
		if t.Props != key {
			world.Write[Terrain](ctx, s).Get(e).Props = key
		}
	}
	land.PlaceProps(s, world.Commands(ctx, w), m.id, l, p.props, window)
	m.propsCleared, m.propsEpoch = ok && l != nil && key == 0, w.Epoch()
}
