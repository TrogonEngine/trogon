//god3:sim

// Package ragdoll lets characters fall like a person: one hands its pose to
// jointed bodies, and takes it back when it gets up.
//
// It knows nothing of animation or of characters. It works on a root entity
// with a physics.ragdoll and on the entities of its joints, which anything may
// move, with bodies that are ordinary physics.body, physics.collider and
// physics.joint entities. [Doll] says which joints have a body.
//
//	dolls, _ := ragdoll.Of(w)
//	err := dolls.Fall(guard, ragdoll.Blow{Impulse: push, Point: hit})
//	...
//	lie, err := dolls.Rise(guard, time.Second) // ErrNoRoom: it stays down
//
// The plugin has two systems in FixedUpdate. [SystemPose] runs after what
// moves the joints ([Config.After]) and before world.propagate: it keeps the
// pose of those that are down, and blends that of those that get up.
// [SystemFollow] runs after physics.step: the joints and the root follow the
// bodies, falls begin and end. What else hangs from a joint follows in the
// next tick, as what hangs from any body does.
//
// What a tick leaves for the next is in the components [Ragdoll], [Link] and
// [Part], in the bodies, and in the physics.Space, so checkpoints, the state
// hash and saved worlds have it.
package ragdoll

import (
	"errors"
	"fmt"
	"log/slog"
	"maps"
	"slices"
	"uuid"

	"github.com/trogonengine/trogon/foundation/core"
	"github.com/trogonengine/trogon/foundation/core/contracts/physics"
	"github.com/trogonengine/trogon/foundation/core/contracts/world"
)

// ID is the plugin's ID.
const ID = "physics.ragdoll"

// The plugin's systems, both in FixedUpdate.
const (
	SystemPose   = "ragdoll.pose"
	SystemFollow = "ragdoll.follow"
)

// Config says who can fall and how.
type Config struct {
	// Dolls are the descriptions that a [Ragdoll] names.
	Dolls map[string]Doll
	// Joints appends the entities of the joints below a root to dst, in the
	// order of its Doll.Joints, the zero Entity for one that is not there
	// yet, which is no error while the character stands. It is asked until
	// all are there, and again after a restore or when one is gone.
	Joints func(w *core.World, root uuid.UUID, dst []world.Entity) []world.Entity
	// After names the systems in FixedUpdate that write the transforms of
	// joints.
	After []string
	// Log receives what cannot fall and why, once each; nil is
	// slog.Default().
	Log *slog.Logger
}

// Plugin is the ragdoll plugin. It requires the world store and physics.
type Plugin struct {
	core.BasePlugin
	cfg   Config
	specs map[core.Text]*spec
	run   runner //god3:borrowed
}

// NewPlugin returns the plugin. Build reports what is wrong with cfg.
func NewPlugin(cfg Config) *Plugin {
	if cfg.Log == nil {
		cfg.Log = slog.Default()
	}
	p := &Plugin{cfg: cfg, specs: map[core.Text]*spec{}}
	p.run.init(p)
	return p
}

// ID implements [core.Plugin].
func (*Plugin) ID() string { return ID }

// Requires implements [core.Plugin].
func (*Plugin) Requires() []core.Capability {
	return []core.Capability{world.Capability, physics.Capability}
}

// Build registers the components, a Dolls on every world and the systems.
func (p *Plugin) Build(app *core.App) error {
	if p.cfg.Joints == nil {
		return fmt.Errorf("%s: no Config.Joints", ID)
	}
	var errs []error
	for _, name := range slices.Sorted(maps.Keys(p.cfg.Dolls)) {
		d := p.cfg.Dolls[name]
		t, err := label(name)
		if err == nil {
			p.specs[t], err = compile(&d)
		}
		if err != nil {
			errs = append(errs, fmt.Errorf("%s: doll %q: %w", ID, name, err))
		}
	}
	if err := errors.Join(errs...); err != nil {
		return err
	}
	if err := world.Register(app, world.Define[Ragdoll](Ragdoll{Heading: identity()}), world.Define[Link](Link{}), world.Define[Part](Part{})); err != nil {
		return err
	}
	if err := app.AddWorldHooks(core.WorldHooks{Owner: ID, Create: p.create, Destroy: destroy}); err != nil {
		return err
	}
	systems, ok := app.Resource[world.Systems]()
	if !ok {
		return core.Codef(core.CodeInternal, "%s: no world.Systems resource", ID)
	}
	if err := systems.AddSystem(core.FixedUpdate, world.System{Run: p.run.pose, Decl: core.System{
		Name:   SystemPose,
		After:  slices.Clone(p.cfg.After),
		Before: []string{"world.propagate"},
		Writes: core.Types(core.T[Ragdoll](), core.T[Link](), core.T[world.Transform]()),
	}}); err != nil {
		return err
	}
	return systems.AddSystem(core.FixedUpdate, world.System{Run: p.run.follow, Decl: core.System{
		Name:   SystemFollow,
		After:  []string{physics.SystemStep},
		Before: []string{"world.flush"},
		Reads:  core.Types(core.T[world.Parent](), core.T[Part]()),
		Writes: core.Types(core.T[Ragdoll](), core.T[Link](), core.T[world.Transform](), core.T[world.GlobalTransform](),
			core.T[physics.CharacterBody](), core.T[physics.RigidBody]()),
		WritesRes: core.Types(core.T[*world.CommandBuffer]()),
		// A blow pushes a body of the world's physics.Space, which no
		// system declares.
		Alone: true,
	}})
}

func (p *Plugin) create(w *core.World) error {
	// All that a Dolls remembers follows from the components.
	w.SetDerivedResource[*Dolls](&Dolls{p: p, w: w})
	return nil
}

func destroy(w *core.World) error {
	w.RemoveResource[*Dolls]()
	return nil
}
