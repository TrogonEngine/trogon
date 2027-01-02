// Package presence puts characters in a running game: their parts, their
// joints and their faces.
//
// An entity asks for one with a characters.character component that names a
// preset of [Config]. The plugin has two halves that share no state but the
// immutable catalog:
//
//   - the simulation half, [SystemPerform] in FixedUpdate, before
//     world.propagate. It makes an entity of each part of the preset and each
//     joint of its rig, moves the script's cursor on by a tick, and writes
//     the weights at that cursor to the gfx.morph_weights of every part, by
//     name. It needs no renderer and waits for no asset, so it does the same
//     with them and without;
//   - the drawing half, [SystemDraw] in PostUpdate, after
//     scenerender.extract. Parts are ordinary gfx.mesh_instance entities,
//     which scenerender draws; this half gives those with a skin the skinned
//     mesh and the palette of their character's joints. It is there only
//     with a renderer.
//
// Joints are entities with a world.transform relative to their parent joint,
// at rest. A rig with clips ([Rig.Motion]) plays them through package anim:
// its gait by Character.Speed, idle when standing, and Character.Motion over
// it. That is [SystemAnimate], which writes where the joints are in the world
// after world.propagate and before physics.step. Without clips, or with Config.Still, animation or
// gameplay moves the joints instead, between SystemPerform and
// world.propagate, finding them with [Cast.Joints] or [JointID]. Either adds
// the gaze (Character.Eyes and Head) as it likes.
//
// Parts and joints are part of the simulation state. Their IDs follow from
// the character's and their names. Another preset replaces only what
// differs, and what is left of a character that is gone goes in the next
// tick.
package presence

import (
	"fmt"
	"log/slog"

	"github.com/trogonengine/trogon/actors/characters"
	"github.com/trogonengine/trogon/foundation/core"
	"github.com/trogonengine/trogon/foundation/core/contracts/assets"
	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
	"github.com/trogonengine/trogon/foundation/core/contracts/physics"
	"github.com/trogonengine/trogon/foundation/core/contracts/world"
	"github.com/trogonengine/trogon/simulation/physics/ragdoll"
)

// ID is the plugin's ID.
const ID = "characters.presence"

// The plugin's systems, and SystemAnimate. A system in FixedUpdate that
// writes a characters.character or gfx.morph_weights, or queues commands,
// runs before or after SystemPerform, and one after world.propagate that
// writes a characters.character, world.transform or world.global_transform
// before or after SystemAnimate, which physics.step follows, see
// [Config.AnimateAfter]; one in PostUpdate that writes
// *gfx.Packets, before or after SystemDraw, see [Config.DrawAfter].
const (
	SystemPerform = "characters.perform"
	SystemDraw    = "characters.draw"
)

const (
	systemExtract = "scenerender.extract"
	systemPublish = "render.publish"
)

// Config is the catalog that the characters of an App come from. Start from
// [DefaultConfig].
type Config struct {
	Rigs    []Rig
	Parts   []Part
	Presets []Preset
	// Scripts are the performances, by name. Any preset that has the morphs
	// of one can play it.
	Scripts map[string]characters.Script

	// World names the world to draw, as scenerender's Config.World. Empty
	// draws the first live world.
	World string
	// DrawAfter names the PostUpdate systems that fill the frame packet
	// before SystemDraw puts the skins on: scenerender.extract, and others
	// that have no order with it yet, such as terrain.draw. Without any,
	// skinned parts are drawn rigid, at rest.
	DrawAfter []string
	// AnimateAfter names the FixedUpdate systems between world.propagate
	// and physics.step that use a world.global_transform before
	// SystemAnimate writes those of the joints and have no order with it
	// yet, such as terrain.ground.
	AnimateAfter []string
	// Detail is how small a part of a character gets on the screen, in
	// pixels, before its joints stop moving on their own: fingers and toes
	// first. 0 poses every joint at any distance.
	Detail float32
	// Crowd controls palette use and pose sampling on the drawing side.
	Crowd CrowdLOD
	// Log receives each refused character and broken skin once; nil is
	// slog.Default().
	Log *slog.Logger
	// Still leaves the joints of every character at rest, also those of
	// rigs with clips, for an animator of the game's own.
	Still bool
}

// CrowdLOD controls the cost of drawing a crowd. Its zero value keeps the
// usual four-tick limit, one palette per actor and the full packet budget.
// None of these options affects the simulation, scripts or joint entities.
type CrowdLOD struct {
	// ShareBelow lets actors below this many projected pixels per model
	// metre share identical poses of the same rig. Zero disables sharing.
	ShareBelow float32
	// JointBudget caps the joints added by presence in one frame, subject
	// to the space left in the packet. Zero uses all available space.
	JointBudget int
	// MaxPoseTicks caps the distance-based interval between poses. One
	// updates every frame, zero selects the default of four ticks.
	MaxPoseTicks uint8
}

// DefaultConfig has an empty catalog and draws after scenerender.
func DefaultConfig() Config { return Config{DrawAfter: []string{systemExtract}, Detail: 4} }

// Plugin is the characters plugin. It requires the world store; the renderer
// and the assets are optional.
type Plugin struct {
	core.BasePlugin
	cfg  Config
	cat  *catalog
	tick performer
	pose animator
	draw drawer
}

// NewPlugin returns the plugin. Build reports what is wrong with cfg.
func NewPlugin(cfg Config) *Plugin {
	if cfg.Log == nil {
		cfg.Log = slog.Default()
	}
	p := &Plugin{cfg: cfg}
	p.tick.init(p)
	p.pose.init(p)
	p.draw.init(p)
	return p
}

// ID implements [core.Plugin].
func (*Plugin) ID() string { return ID }

// Requires implements [core.Plugin].
func (*Plugin) Requires() []core.Capability { return []core.Capability{world.Capability} }

// OptionalAfter implements [core.Plugin].
func (*Plugin) OptionalAfter() []core.Capability {
	return []core.Capability{gfx.CapRenderer, assets.CapAssets, physics.Capability}
}

// Build registers the components, a Cast on every world and the systems.
func (p *Plugin) Build(app *core.App) error {
	if !(p.cfg.Detail >= 0) || !finite(p.cfg.Detail) {
		return fmt.Errorf("%s: Detail is %v pixels", ID, p.cfg.Detail)
	}
	if c := p.cfg.Crowd; !finite(c.ShareBelow) || c.ShareBelow < 0 {
		return fmt.Errorf("%s: invalid Crowd.ShareBelow %v", ID, c.ShareBelow)
	} else if c.JointBudget < 0 || c.JointBudget > gfx.MaxFrameJoints {
		return fmt.Errorf("%s: invalid Crowd.JointBudget %d", ID, c.JointBudget)
	}
	var err error
	if p.cat, err = newCatalog(&p.cfg); err != nil {
		return fmt.Errorf("%s: %w", ID, err)
	}
	if err := world.Register(app, world.Define[Character](DefaultCharacter()), world.Define[Piece](Piece{})); err != nil {
		return err
	}
	if err := app.AddWorldHooks(core.WorldHooks{Owner: ID, Create: p.create, Destroy: p.destroy}); err != nil {
		return err
	}
	systems, ok := app.Resource[world.Systems]()
	if !ok {
		return core.Codef(core.CodeInternal, "%s: no world.Systems resource", ID)
	}
	if err := systems.AddSystem(core.FixedUpdate, world.System{Run: p.tick.run, Decl: core.System{
		Name:      SystemPerform,
		Before:    []string{"world.propagate"},
		Reads:     core.Types(core.T[Piece]()),
		Writes:    core.Types(core.T[Character](), core.T[gfx.MorphWeights]()),
		WritesRes: core.Types(core.T[*world.CommandBuffer]()),
	}}); err != nil {
		return err
	}
	if p.cat.moves && !p.cfg.Still {
		animate := core.System{
			Name:   SystemAnimate,
			After:  append([]string{"world.propagate", SystemPerform}, p.cfg.AnimateAfter...),
			Before: []string{"world.flush"},
			Reads:  core.Types(core.T[Character](), core.T[world.Transform](), core.T[ragdoll.Ragdoll](), core.T[ragdoll.Link]()),
			Writes: core.Types(core.T[world.GlobalTransform]()),
		}
		if app.HasCapability(physics.Capability) {
			// ragdoll.follow takes joints over after that step.
			animate.Before = append(animate.Before, physics.SystemStep)
		}
		// It writes no world state.
		if err := systems.AddSystem(core.FixedUpdate, world.System{Derived: true, Run: p.pose.run, Decl: animate}); err != nil {
			return err
		}
	}
	if !app.HasCapability(gfx.CapRenderer) || len(p.cfg.DrawAfter) == 0 {
		return nil
	}
	p.draw.on = true
	// It writes no world state. An edit world has no parts, but it can be
	// the one that is drawn.
	return systems.AddSystem(core.PostUpdate, world.System{Derived: true, Run: p.draw.run, Decl: core.System{
		Name:      SystemDraw,
		After:     append([]string{"world.propagate_edit"}, p.cfg.DrawAfter...),
		Before:    []string{systemPublish},
		Reads:     core.Types(core.T[Character](), core.T[Piece](), core.T[world.GlobalTransform]()),
		WritesRes: core.Types(core.T[*gfx.Packets](), core.T[gfx.Renderer](), core.T[assets.Registry]()),
	}})
}

// Init opens the asset scope of the drawing half.
func (p *Plugin) Init(app *core.App) error {
	if !p.draw.on {
		return nil
	}
	p.draw.app = app
	if reg, ok := app.Resource[assets.Registry](); ok {
		scope, err := reg.NewScope(ID)
		if err != nil {
			return err
		}
		p.draw.reg, p.draw.scope = reg, scope
	}
	if pk, ok := app.Resource[*gfx.Packets](); ok {
		pk.AddChangeSource(p.draw.changed)
	}
	return nil
}

// Shutdown frees every upload, before the renderer closes.
func (p *Plugin) Shutdown(*core.App) error {
	if !p.draw.on {
		return nil
	}
	p.draw.renderer(nil)
	if reg := p.draw.reg; reg != nil {
		p.draw.reg = nil
		return reg.ReleaseScope(p.draw.scope)
	}
	return nil
}

// SetWorld draws another world from the next frame, as scenerender's.
func (p *Plugin) SetWorld(name string) {
	if p.cfg.World != name {
		p.cfg.World = name
		p.draw.w = nil
	}
}

func (p *Plugin) create(w *core.World) error {
	// All that a Cast remembers follows from the components.
	w.SetDerivedResource[*Cast](&Cast{p: p, w: w})
	return nil
}

func (p *Plugin) destroy(w *core.World) error {
	if p.draw.w == w {
		p.draw.w = nil
	}
	w.RemoveResource[*Cast]()
	return nil
}
