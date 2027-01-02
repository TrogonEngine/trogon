package main

import (
	"math"

	"github.com/trogonengine/trogon/audio/mixer"
	"github.com/trogonengine/trogon/examples/lantern/rules"
	"github.com/trogonengine/trogon/foundation/core"
	"github.com/trogonengine/trogon/foundation/core/contracts/audio"
)

const rate = 48000

// sounds plays the events of the game. All clips are made here, so that the
// example needs no files.
type sounds struct {
	core.BasePlugin
	game   *game
	device audio.Device // nil plays to nobody
	out    *mixer.Output
	clips  map[rules.Event]*audio.Clip
	click  *audio.Clip
	music  *audio.Clip
	id     uint32
	drone  uint32 // the music that plays, 0 for none
}

func (*sounds) ID() string { return "example.lantern.sound" }

func (s *sounds) Build(app *core.App) error {
	s.out = &mixer.Output{Mixer: mixer.New(audio.Format{Rate: rate, Channels: 2}, 16), Device: s.device}
	s.click = tune("click", .06, 660)
	s.clips = map[rules.Event]*audio.Clip{
		rules.Firefly: tune("firefly", .12, 880, 1174.7, 1568),
		rules.Oil:     tune("oil", .1, 293.7, 392, 523.3),
		rules.Open:    tune("gate", .2, 392, 523.3, 659.3, 784),
		rules.Won:     tune("won", .18, 523.3, 659.3, 784, 1046.5, 784, 1046.5),
		rules.Seen:    tune("seen", .09, 233.1, 220, 155.6),
		rules.Caught:  tune("caught", .22, 196, 155.6, 110),
		rules.Dark:    tune("dark", .25, 220, 164.8),
	}
	s.music = drone()
	return app.AddSystem(core.FixedUpdate, core.System{
		Name: "lantern.sound", After: []string{"lantern.play"}, Run: func(*core.SystemCtx) { s.step() },
	})
}

// Init starts the output.
func (s *sounds) Init(app *core.App) error {
	g, err := app.NewTaskGroup(s.ID(), nil)
	if err != nil {
		return err
	}
	return g.Go("output", s.out.Run)
}

func (s *sounds) step() {
	if s.game.quiet {
		if s.drone != 0 && s.out.Mixer.Submit(audio.Command{Kind: audio.Stop, ID: s.drone, Sound: audio.Sound{FadeOut: .2}}) {
			s.drone = 0
		}
		return
	}
	if s.drone == 0 && s.start(s.music, audio.Music, .35, 2) {
		s.drone = s.id
	}
	if s.game.clicked {
		s.start(s.click, audio.SFX, .3, 0)
	}
	for _, e := range s.game.events {
		s.start(s.clips[e], audio.SFX, .5, 0)
	}
}

func (s *sounds) start(c *audio.Clip, bus audio.Bus, gain, fade float32) bool {
	s.id++
	return s.out.Mixer.Submit(audio.Command{Kind: audio.Play, ID: s.id, Sound: audio.Sound{Clip: c, Gain: gain, Bus: bus, FadeIn: fade}})
}

// tune plays notes one after another, each ringing into the next.
func tune(name string, step float64, notes ...float64) *audio.Clip {
	const ring = .5
	c := &audio.Clip{Name: name, Format: audio.Format{Rate: rate, Channels: 1}, PCM: make([]float32, int((step*float64(len(notes))+ring)*rate))}
	for n, hz := range notes {
		first := int(step * float64(n) * rate)
		for i := range int(ring * rate) {
			t := float64(i) / rate
			v := math.Sin(2*math.Pi*hz*t) + .3*math.Sin(4*math.Pi*hz*t)*math.Exp(-8*t)
			c.PCM[first+i] += float32(.4 * v * min(1, t*400) * math.Exp(-9*t) * min(1, (ring-t)*20))
		}
	}
	return c
}

// drone is a quiet chord that swells and fades. Each part has a whole number
// of waves in the loop, so that the loop has no seam.
func drone() *audio.Clip {
	const length = 16
	c := &audio.Clip{Name: "night", Format: audio.Format{Rate: rate, Channels: 1}, PCM: make([]float32, length*rate), LoopEnd: length * rate}
	for i := range c.PCM {
		t, v := float64(i)/rate, 0.
		for n, hz := range [...]float64{55, 82.5, 110, 130.8125, 164.8125} {
			swell := .5 + .5*math.Sin(2*math.Pi*float64(n+1)*t/length+float64(n))
			v += swell * math.Sin(2*math.Pi*hz*t) / float64(n+2)
		}
		c.PCM[i] = float32(.35 * v)
	}
	return c
}
