package crowd

import (
	"fmt"
	"time"

	"github.com/trogonengine/trogon/actors/characters/presence"
	"github.com/trogonengine/trogon/audio/mixer"
	"github.com/trogonengine/trogon/cmd/internal/crowd/speech"
	"github.com/trogonengine/trogon/foundation/core"
	"github.com/trogonengine/trogon/foundation/core/contracts/audio"
	"github.com/trogonengine/trogon/foundation/core/contracts/world"
)

// Sound is the plugin that lets the speaker be heard. The simulation does
// not know of it: it reads where the script is in each frame and has a
// [speech.Voice] follow that.
type Sound struct {
	core.BasePlugin
	cfg  SoundConfig
	line speech.Line
	out  *mixer.Output
	now  *speech.Voice // while the speaker speaks
	id   uint32        // of the last sound
	last time.Duration // script time on the preceding frame
}

// SoundConfig says where the sound goes.
type SoundConfig struct {
	// Device plays it. With nil, or one that does not start, nobody hears
	// anything and nothing else changes.
	Device audio.Device
	// Latency is how long the device takes from the mixer to the ear, less
	// what a frame takes to the eye. The voice is that much ahead.
	Latency time.Duration
}

// NewSound returns the plugin.
func NewSound(cfg SoundConfig) *Sound { return &Sound{cfg: cfg, line: speech.Greeting()} }

const voiceGain = .7

// ID implements [core.Plugin].
func (*Sound) ID() string { return "example.crowd.sound" }

// Requires implements [core.Plugin].
func (*Sound) Requires() []core.Capability { return []core.Capability{world.Capability} }

// Voice is the one that speaks now, nil when nobody does.
func (p *Sound) Voice() *speech.Voice { return p.now }

// Stats counts what the device got.
func (p *Sound) Stats() mixer.OutputStats { return p.out.Stats() }

// Build adds the system.
func (p *Sound) Build(app *core.App) error {
	p.out = &mixer.Output{Mixer: mixer.New(audio.Format{Rate: 48000, Channels: 2}, 8), Device: p.cfg.Device}
	systems, ok := app.Resource[world.Systems]()
	if !ok {
		return fmt.Errorf("crowd: no world.Systems resource")
	}
	return systems.AddSystem(core.PostUpdate, world.System{
		Decl: core.System{Name: "example.crowd.speak", Reads: core.Types(core.T[presence.Character]())},
		Run:  p.speak,
	})
}

// Init starts the output.
func (p *Sound) Init(app *core.App) error {
	g, err := app.NewTaskGroup(p.ID(), nil)
	if err != nil {
		return err
	}
	return g.Go("output", p.out.Run)
}

// speak runs in every frame, after its ticks.
func (p *Sound) speak(ctx *core.SystemCtx, w *core.World, s world.Store) {
	if w.Name() != WorldName {
		return
	}
	at, talks := p.script(ctx, w, s)
	switch {
	case talks && p.now == nil:
		v := speech.NewVoice(p.line)
		p.id++
		if p.out.Mixer.Submit(audio.Command{Kind: audio.Play, ID: p.id, Sound: audio.Sound{
			Clip: &audio.Clip{Stream: v, Format: audio.Format{Rate: speech.Rate, Channels: 2}}, Gain: voiceGain, Bus: audio.Voice}}) {
			p.now = v
			p.last = -1
		}
	case !talks && p.now != nil:
		if p.out.Mixer.Submit(audio.Command{Kind: audio.Stop, ID: p.id, Sound: audio.Sound{FadeOut: .05}}) {
			p.now = nil
		}
	}
	if talks && p.now != nil {
		// Frames can continue while the clock is paused. Publishing a
		// stationary target as fresh news would replay the same syllable.
		if at == p.last {
			p.now.Pause()
		} else {
			p.now.Follow(at + p.cfg.Latency)
		}
		p.last = at
	}
}

// script is where in the line the picture of this frame is. Bodies are shown
// between the last two ticks. Faces are not: the lips change with the ticks,
// and are half a tick ahead of that in the middle.
func (p *Sound) script(ctx *core.SystemCtx, w *core.World, s world.Store) (at time.Duration, talks bool) {
	scene, ok := w.Resource[*State]()
	e, alive := s.Lookup(PersonID(speaker))
	if !ok || !alive || scene.Scene.Act != ActSay {
		return 0, false
	}
	ch := world.Read[presence.Character](ctx, s).Get(e)
	if ch == nil || ch.Current != ch.Script || ch.Cursor == 0 {
		return 0, false
	}
	t := ctx.Time()
	ticks := float64(ch.Cursor)
	if ch.Playing {
		ticks += float64(t.Alpha) - .5
	}
	return time.Duration(ticks / float64(max(t.TickRate, 1)) * float64(time.Second)), true
}
