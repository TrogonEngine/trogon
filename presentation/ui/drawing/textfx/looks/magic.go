package looks

import (
	"github.com/trogonengine/trogon/presentation/ui/drawing/textfx"
	"github.com/trogonengine/trogon/presentation/ui/widget"
)

var ink = Look{
	Name: "Ink", Group: "Magic", Tags: []string{"secret", "hidden", "invisible", "spoiler", "reveal", "dust"}, //nolint:goconst // a table
	Doc: "Invisible ink: shimmering dust hides the text until it goes away. It is animated.",
	Options: []Option{
		part("hidden", "How much of the text is hidden, from 0 to 1.", 0.55),
		ownHue("color", "The color of the dust."), number("size", "How large the grains are.", 0.5, 2, 1),
		speedBy("How fast the dust moves.", 1),
	},
	Presets: []Preset{
		classic("Half of it shows already."),
		preset("secret", "All of it is hidden.", "hidden", 1.0),
		preset("gold", "Gold dust.", "color", 0xffd050, "size", 1.3),
		preset("fine", "Very fine dust that hardly moves.", "size", 0.6, "speed", 0.4),
		preset("coarse", "Large grains, as sand.", "size", 1.9, "color", 0xd8b078),
	},
	Make: func(size float32, o Settings) []textfx.Effect {
		s := size / 100
		return []textfx.Effect{textfx.Veil{Amount: o.num("hidden"), Size: 2.6 * s * o.num("size"), Speed: still(o.num("speed")), Paint: o.own()}}
	},
}

// Ink is shimmering dust that hides the text until it goes away.
func Ink(size float32) []textfx.Effect { return ink.Effects(size, "", nil) }

var magic = Look{
	Name: "Magic", Group: "Magic", Tags: []string{"sparkle", "fairy", "wizard", "star", "glitter", "spell", "princess"},
	Doc: "Violet letters with stars that light up around them. It is animated.",
	Options: []Option{
		hue("color", "The color of the letters.", 0x9a5cff), hue("light", "The color of the stars.", 0xfff0c0),
		part("amount", "How many stars there are.", 0.6), number("size", "How large the stars are.", 0.5, 2, 1),
		glowBy(1), speedBy("How fast they come and go.", 1),
	},
	Presets: []Preset{
		classic("The spell of a wizard."),
		preset("fairy", "Pink, with pink stars.", "color", 0xff6ab8, "light", 0xffd8f0),
		preset("treasure", "Gold that glitters.", "color", 0xe0a020, "light", 0xfff0a0, "amount", 0.9, "glow", 0.5),
		preset("frost", "Pale blue, with white stars.", "color", 0x5ab8f0, "light", 0xffffff),
		preset("night", "A few large stars on a dark sky.", "color", 0x2a3478, "light", 0xe8f0ff, "amount", 0.25, "size", 1.9, "glow", 0.6),
	},
	Make: func(size float32, o Settings) []textfx.Effect {
		s, speed, glow := size/100, o.num("speed"), o.num("glow")
		spell, star := dye{rgb(0x9a5cff), o.color("color")}, o.color("light")
		return some(
			when(glow, textfx.Glow{Size: 40 * s, Strength: 0.6 * glow, Pulse: 0.3, Speed: still(0.3 * speed), Paint: textfx.Solid(spell.to)}),
			textfx.Outline{Width: 1.8 * s, Paint: spell.paint(down(0x4a1fa0, 0x240a58))},
			textfx.Fill{Paint: spell.paint(down(0xf0dcff, 0xb488ff, 0x7a3cf0))},
			textfx.Pattern{Figure: textfx.Noise, Size: 40 * s, Amount: 0.45, Soft: 14 * s, Angle: -60, Speed: 0.15 * speed, Paint: spell.paint(solid(0xffc8f8, 0.5))},
			textfx.Bevel{Depth: 6 * s, Round: 1, Soft: 2 * s, Light: -110, Elevation: 50, Shine: 0.8, Shade: spell.color(rgba(0x200850, 0.55))},
			when(o.num("amount"), textfx.Particles{Grain: textfx.Sparkles, Amount: o.num("amount"), Size: 8 * s * o.num("size"), Reach: 26 * s, Speed: still(speed), Seed: 7, Paint: textfx.Solid(star)}),
		)
	},
}

// Magic is violet letters with stars that light up around them.
func Magic(size float32) []textfx.Effect { return magic.Effects(size, "", nil) }

var written = Look{
	Name: "Written", Group: "Magic", Tags: []string{"pen", "hello", "draw", "signature", "handwriting", "progress", "intro"}, //nolint:goconst // a table
	Doc: "A pen draws the edge of the letters, and then they fill.",
	Options: []Option{
		part("progress", "How much is written, from 0 to 1.", 1), ownHue("color", "The color of the line."),
		number("width", "How thick the line is.", 0.3, 2, 1), number("glow", "How much the line shines.", 0, 2, 0),
	},
	Presets: []Preset{
		classic("In the color of the text."),
		preset("ink", "With a blue pen.", "color", 0x2a5cff, "width", 0.7),
		preset("gold", "With a gold pen.", "color", 0xffc84a, "glow", 0.5),
		preset("light", "With a lamp, in the dark.", "color", 0x5ae0ff, "width", 0.6, "glow", 2.0),
		preset("marker", "With a thick red marker.", "color", 0xff3a3a, "width", 2.0),
	},
	Make: func(size float32, o Settings) []textfx.Effect {
		s, glow := size/100, o.num("glow")
		line := o.own()
		if glow > 0 && o.num("progress") < 1 && len(line.Colors) > 0 {
			// The pen is white hot, and the line cools down behind it.
			line = textfx.Paint{Kind: textfx.Contour, Colors: []widget.Color{widget.ColorWhite, mix(line.Colors[0], widget.ColorWhite, 0.4), line.Colors[0]}, Stops: []float32{0, 0.25, 1}}
		}
		return some(
			when(glow, textfx.Glow{Size: 16 * s, Strength: 0.35 * glow, Paint: o.own()}),
			textfx.Trace{Amount: o.num("progress"), Width: 2.6 * s * o.num("width"), Paint: line},
		)
	},
}

// Written is drawn by a pen. Without settings it is done, and shows the plain
// text.
func Written(size float32) []textfx.Effect { return written.Effects(size, "", nil) }
