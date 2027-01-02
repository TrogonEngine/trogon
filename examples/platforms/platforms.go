package main

import (
	"uuid"

	"github.com/go-gl/mathgl/mgl32"

	"github.com/trogonengine/trogon/foundation/core"
	"github.com/trogonengine/trogon/foundation/core/contracts/world"
)

// CapPlatforms is what other plugins require to run after this one.
const CapPlatforms core.Capability = "game.platforms"

// Track moves one entity between two points, Ticks ticks each way.
type Track struct {
	Entity   uuid.UUID
	From, To mgl32.Vec3
	Ticks    uint64
}

// Arrived is emitted on the tick a platform reaches either end.
type Arrived struct {
	Entity uuid.UUID
	Tick   uint64
}

// Platforms is a gameplay plugin: one fixed-tick system that writes
// transforms. It runs on every play world and never on an edit world.
type Platforms struct {
	core.BasePlugin
	Tracks []Track
}

func (*Platforms) ID() string                  { return "game.platforms" }
func (*Platforms) Provides() []core.Capability { return []core.Capability{CapPlatforms} }
func (*Platforms) Requires() []core.Capability { return []core.Capability{world.Capability} }

// Build declares what the system touches. The scheduler rejects a start-up
// where another system writes transforms with nothing ordering the two.
func (p *Platforms) Build(app *core.App) error {
	systems, ok := app.Resource[world.Systems]()
	if !ok {
		return core.Codef(core.CodeInternal, "platforms: no world.Systems resource")
	}
	return systems.AddSystem(core.FixedUpdate, world.System{
		Decl: core.System{
			Name:   "game.platforms.move",
			Before: []string{"world.propagate"}, // children follow in the same tick
			Writes: core.Types(core.T[world.Transform]()),
			Emits:  core.Types(core.T[Arrived]()),
		},
		Run: p.move,
	})
}

// move places each platform from the tick number alone, so a replay or a
// restored snapshot lands on the same position without stored state.
func (p *Platforms) move(ctx *core.SystemCtx, _ *core.World, s world.Store) {
	transforms := world.Write[world.Transform](ctx, s)
	tick := ctx.Time().Tick
	for _, track := range p.Tracks {
		e, ok := s.Lookup(track.Entity)
		if !ok || !transforms.Has(e) || track.Ticks == 0 {
			continue
		}
		step := tick % (2 * track.Ticks)
		if step > track.Ticks {
			step = 2*track.Ticks - step
		}
		along := float32(step) / float32(track.Ticks)
		transforms.Get(e).Position = track.From.Add(track.To.Sub(track.From).Mul(along))
		if step == 0 || step == track.Ticks {
			ctx.Emit(Arrived{Entity: track.Entity, Tick: tick})
		}
	}
}

// Stops counts arrivals. It stands in for whatever reacts to a platform in
// a game: a sound, a door, a score. It only knows the event type.
type Stops struct {
	core.BasePlugin
	Count map[uuid.UUID]int
}

func (*Stops) ID() string                  { return "game.stops" }
func (*Stops) Requires() []core.Capability { return []core.Capability{CapPlatforms} }

// Total is the number of arrivals counted so far, over every platform.
func (p *Stops) Total() int {
	total := 0
	for _, n := range p.Count {
		total += n
	}
	return total
}

func (p *Stops) Build(app *core.App) error {
	p.Count = map[uuid.UUID]int{}
	return app.AddSystem(core.FixedUpdate, core.System{
		Name:     "game.stops.count",
		Consumes: core.Types(core.T[Arrived]()),
		Run: func(ctx *core.SystemCtx) {
			// Events arrive one tick after they were emitted.
			for _, ev := range ctx.Events[Arrived]() {
				p.Count[ev.Entity]++
			}
		},
	})
}
