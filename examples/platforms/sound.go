package main

import (
	"math"
	"uuid"

	"github.com/trogonengine/trogon/foundation/core"
	"github.com/trogonengine/trogon/foundation/core/contracts/audio"
	"github.com/trogonengine/trogon/foundation/core/contracts/world"
)

// Sounds is a gameplay plugin that plays a sound where a platform arrives. It
// knows the event type and an [audio.Output], which can be the mixer of a real
// device or the recorder of a test.
type Sounds struct {
	core.BasePlugin
	Out audio.Output
	// Clips has the sound of each platform. One that is missing is silent.
	Clips map[uuid.UUID]*audio.Clip
	next  uint32
}

func (*Sounds) ID() string { return "game.sounds" }
func (*Sounds) Requires() []core.Capability {
	return []core.Capability{world.Capability, CapPlatforms}
}

func (p *Sounds) Build(app *core.App) error {
	systems, ok := app.Resource[world.Systems]()
	if !ok {
		return core.Codef(core.CodeInternal, "sounds: no world.Systems resource")
	}
	return systems.AddSystem(core.FixedUpdate, world.System{
		Decl: core.System{
			Name:     "game.sounds.play",
			After:    []string{"game.platforms.move"},
			Reads:    core.Types(core.T[world.Transform]()),
			Consumes: core.Types(core.T[Arrived]()),
		},
		Run: p.play,
	})
}

func (p *Sounds) play(ctx *core.SystemCtx, _ *core.World, s world.Store) {
	transforms := world.Read[world.Transform](ctx, s)
	for _, ev := range ctx.Events[Arrived]() {
		e, ok := s.Lookup(ev.Entity)
		clip := p.Clips[ev.Entity]
		if !ok || clip == nil || !transforms.Has(e) {
			continue
		}
		p.next++
		p.Out.Submit(audio.Command{Kind: audio.Play, ID: p.next, Tick: ctx.Time().Tick, Sound: audio.Sound{
			Clip: clip, Entity: ev.Entity, Gain: 1, Bus: audio.SFX, Spatial: true, Near: 2, Far: 30,
			Pose: audio.Pose{Position: transforms.Get(e).Position},
		}})
	}
}

const clipRate = 48000

// strike synthesizes a decaying tone, so the example needs no sound files.
func strike(name string, hz, seconds float64) *audio.Clip {
	c := &audio.Clip{Name: name, Format: audio.Format{Rate: clipRate, Channels: 1}, PCM: make([]float32, int(seconds*clipRate))}
	for i := range c.PCM {
		t := float64(i) / clipRate
		c.PCM[i] = float32(.6 * math.Exp(-6*t/seconds) * math.Sin(2*math.Pi*hz*t))
	}
	return c
}

// hum is a loop for the background.
func hum() *audio.Clip {
	c := &audio.Clip{Name: "hum", Format: audio.Format{Rate: clipRate, Channels: 1}, PCM: make([]float32, clipRate), LoopEnd: clipRate}
	for i := range c.PCM {
		c.PCM[i] = float32(.5 * math.Sin(2*math.Pi*110*float64(i)/clipRate))
	}
	return c
}
