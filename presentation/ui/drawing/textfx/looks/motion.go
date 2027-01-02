package looks

import (
	"math"

	"github.com/trogonengine/trogon/presentation/ui/drawing/textfx"
	"github.com/trogonengine/trogon/presentation/ui/widget"
)

var karaoke = Look{
	Name: "Karaoke", Group: "Motion", Tags: []string{"lyrics", "song", "sing", "music", "progress", "fill"}, //nolint:goconst // a table
	Doc: "The words of a song that fill with color as they are sung.",
	Options: []Option{
		part("progress", "How much has been sung, from 0 to 1.", 0.5),
		hue("color", "The color of what has been sung.", 0xffffff), hue("color2", "The color of what comes.", 0x6c7280),
		part("soft", "How soft the place between them is.", 0.5), toggle("byLine", "One line after the other, or all at once.", true),
		number("outline", "How wide a dark edge is.", 0, 2, 0), number("glow", "How bright the light around them is.", 0, 2, 0),
	},
	Presets: []Preset{
		classic("White on gray, as in a player."),
		preset("stage", "Yellow on white with a dark edge, as in a bar.", "color", 0xffd21f, "color2", 0xffffff, "outline", 1.0, "soft", 0.0),
		preset("duet", "Pink on pale blue, with a dark edge.", "color", 0xff4a9a, "color2", 0xbfe4ff, "outline", 1.0, "soft", 0.15),
		preset("club", "Light that fills the words.", "color", 0x4ae8ff, "color2", 0x3a4468, "glow", 1.2),
		preset("paper", "Black on pale gray, for bright places.", "color", 0x14161c, "color2", 0xb4b8c0),
	},
	Make: func(size float32, o Settings) []textfx.Effect {
		s, line := size/100, o.num("outline")
		return some(
			when(line, textfx.Outline{Width: 3.5 * s * line, Paint: solid(0x10121c, 1)}),
			when(o.num("glow"), textfx.Glow{Size: 22 * s, Strength: 0.5 * o.num("glow"), Paint: o.own()}),
			textfx.Fill{Paint: textfx.Solid(o.color("color2"))},
			textfx.Wipe{Amount: o.num("progress"), Soft: 44 * s * o.num("soft"), ByLine: o.on("byLine"), Paint: textfx.Solid(o.color("color"))},
		)
	},
}

// Karaoke is the words of a song that fill with color as they are sung.
func Karaoke(size float32) []textfx.Effect { return karaoke.Effects(size, "", nil) }

var speed = Look{
	Name: "Speed", Group: "Motion", Tags: []string{"fast", "race", "trail", "echo", "run", "ghost"},
	Doc: "Copies that stream away behind the text, as if it were fast. It is animated.",
	Options: []Option{
		number("length", "How long the trail is.", 0.3, 2.5, 1), number("angle", "The direction in which it goes, in degrees.", 0, 360, 180),
		ownHue("color", "The color at its start."), hue("color2", "The color at its end, if its start has one.", 0x7a3dff),
		part("fade", "How fast it fades.", 0.45), speedBy("How fast the copies move.", 1),
	},
	Presets: []Preset{
		classic("In the color of the text."),
		preset("racer", "Red into violet.", "color", 0xff3a4a, "length", 1.6),
		preset("future", "Blue and long.", "color", 0x2ae0ff, "color2", 0x2a3aff, "length", 2.2, "fade", 0.25),
		preset("falling", "The trail goes up.", "angle", 270.0, "length", 0.7, "color", 0xffc84a, "color2", 0xff4a2a),
		preset("ghost", "It stands still, and is faint.", "speed", 0.0, "fade", 0.6, "length", 0.6),
	},
	Make: func(size float32, o Settings) []textfx.Effect {
		const copies = 12
		step := 5.5 * size / 100 * o.num("length")
		a := textfx.Echo{Count: copies, Fade: max(o.num("fade"), 0.04) * 0.8, Speed: 8 * o.num("speed")}
		a.X, a.Y = along(o.num("angle"), step)
		if c := o.color("color"); c.A > 0 {
			a.Paint = textfx.Paint{Colors: []widget.Color{c, o.color("color2")}}
		}
		return []textfx.Effect{a}
	},
}

// Speed has copies that stream away behind the text.
func Speed(size float32) []textfx.Effect { return speed.Effects(size, "", nil) }

// along returns the way of a length in a direction in degrees.
func along(degrees, length float32) (x, y float32) {
	sin, cos := math.Sincos(float64(degrees) * math.Pi / 180)
	return float32(cos) * length, float32(sin) * length
}

// play describes a look that only moves the text.
type play struct {
	name, doc string
	tags      []string
	motion    textfx.Motion
	size      float32 // in the unit of the motion
	percent   bool    // or degrees: it does not grow with the text
	speed     float32 // plays per second
	delay     float32
	every     float32 // seconds
	more      []Preset
}

// look returns the look. It keeps the color of the text, and all else.
func (p play) look() Look {
	l := Look{
		Name: p.name, Group: "Motion", Doc: p.doc, Tags: append(p.tags, "message", "bubble", "attention"),
		Options: []Option{
			number("size", "How far it goes.", 0.3, 2, 1), number("every", "The seconds from one time to the next.", 1.5, 10, p.every),
			speedBy("How fast it is.", 1), toggle("back", "The last letter begins, or the motion runs backwards.", false),
		},
		Presets: append([]Preset{
			classic("Now and then."),
			preset("gentle", "Small and slow.", "size", 0.5, "speed", 0.7),
			preset("wild", "Large and fast.", "size", 1.8, "speed", 1.4),
			preset("rare", "Only every eight seconds.", "every", 8.0),
		}, p.more...),
		Make: func(size float32, o Settings) []textfx.Effect {
			if o.num("speed") <= 0 {
				return nil
			}
			m := textfx.Move{Motion: p.motion, Size: p.size * o.num("size"), Speed: p.speed * o.num("speed"), Delay: p.delay, Every: every(o.num("every"), 1)}
			if !p.percent {
				m.Size *= size / 100
			}
			if o.on("back") {
				if m.Delay *= -1; p.motion == textfx.Nod || p.motion == textfx.Grow || p.motion == textfx.Shrink {
					m.Speed *= -1
				}
			}
			return []textfx.Effect{m}
		},
	}
	if p.every == 0 {
		// It never rests, and has no first letter.
		l.Options[1].Min, l.Options[1].Doc = 0, "The seconds from one time to the next. With 0 it never rests."
		l.Options, l.Presets[0].Doc = l.Options[:3], "All the time."
	}
	return l
}

var plays = []Look{
	play{name: "Big", doc: "The text swells, trembles, and goes back. It is animated.", tags: []string{"loud", "grow", "shout"},
		motion: textfx.Grow, size: 34, percent: true, speed: 0.6, every: 3}.look(),
	play{name: "Small", doc: "The text shrinks, as if it were shy, and comes back. It is animated.", tags: []string{"shy", "shrink", "whisper"},
		motion: textfx.Shrink, size: 46, percent: true, speed: 0.6, every: 3}.look(),
	play{name: "Shake", doc: "The letters shake, each on its own. It is animated.", tags: []string{"no", "wrong", "angry", "error"},
		motion: textfx.Jitter, size: 5, speed: 1.1, delay: 0.001, every: 2.4}.look(),
	play{name: "Nod", doc: "The text tips forward twice, as a head that says yes. It is animated.", tags: []string{"yes", "agree", "bow"},
		motion: textfx.Nod, size: 46, percent: true, speed: 0.65, every: 2.8}.look(),
	play{name: "Explode", doc: "The letters fly apart and snap back together. It is animated.", tags: []string{"burst", "bang", "apart"},
		motion: textfx.Explode, size: 44, speed: 0.6, delay: 0.012, every: 3}.look(),
	play{name: "Ripple", doc: "A wave runs through the text, and each letter grows as it passes. It is animated.", tags: []string{"wave", "flow", "swell"},
		motion: textfx.Ripple, size: 38, percent: true, speed: 1.1, delay: 0.12, every: 2.6}.look(),
	play{name: "Bloom", doc: "The letters open one after the other, from small and bright. It is animated.", tags: []string{"open", "flower", "light", "appear"},
		motion: textfx.Bloom, size: 75, percent: true, speed: 0.75, delay: 0.09, every: 3.2}.look(),
	play{name: "Jitter", doc: "The letters tremble all the time, as if they were cold. It is animated.", tags: []string{"cold", "nervous", "afraid"}, //nolint:goconst // words to search for
		motion: textfx.Jitter, size: 1.6, speed: 1, every: 0}.look(),
}

// moves returns the effects of one of the looks that only move the text.
func moves(name string, size float32) []textfx.Effect {
	for i := range plays {
		l := &plays[i]
		if l.Name == name {
			return l.Effects(size, "", nil)
		}
	}
	return nil
}

// Big lets the text swell, tremble, and go back.
func Big(size float32) []textfx.Effect { return moves("Big", size) }

// Small lets the text shrink and come back.
func Small(size float32) []textfx.Effect { return moves("Small", size) }

// Shake shakes the letters, each on its own.
func Shake(size float32) []textfx.Effect { return moves("Shake", size) }

// Nod tips the text forward twice, as a head that says yes.
func Nod(size float32) []textfx.Effect { return moves("Nod", size) }

// Explode lets the letters fly apart and snap back together.
func Explode(size float32) []textfx.Effect { return moves("Explode", size) }

// Ripple sends a wave through the text.
func Ripple(size float32) []textfx.Effect { return moves("Ripple", size) }

// Bloom opens the letters one after the other, from small and bright.
func Bloom(size float32) []textfx.Effect { return moves("Bloom", size) }

// Jitter lets the letters tremble all the time.
func Jitter(size float32) []textfx.Effect { return moves("Jitter", size) }
