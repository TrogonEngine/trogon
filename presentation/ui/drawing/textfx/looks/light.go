package looks

import (
	"github.com/trogonengine/trogon/presentation/ui/drawing/textfx"
	"github.com/trogonengine/trogon/presentation/ui/widget"
)

// flows are the colors of looks that show many. Each runs into its start again.
var flows = map[string][]uint32{
	"dream":  {0xff5fa8, 0xff9a5a, 0xffd36a, 0x7ad8ff, 0x5a8cff, 0xb56aff},
	"north":  {0x35f0a0, 0x2fd8d0, 0x3a9cff, 0x7a5cff, 0x2fe0b8},
	"fire":   {0xffd04a, 0xff8a2a, 0xff4a3a, 0xff3a80, 0xff9a3a},
	"ocean":  {0x4ae8ff, 0x2a9cff, 0x3a5cff, 0x2ad0d8, 0x8af0ff},
	"candy":  {0xff8ac8, 0xffb8e0, 0xb8a0ff, 0x8ad8ff, 0xffd0a8},
	"full":   {0xff4d6a, 0xffa52e, 0xffe14a, 0x4be08a, 0x3cb4ff, 0xa264ff},
	"pastel": {0xffb0c0, 0xffd8a8, 0xfff0b0, 0xb8f0cc, 0xb0dcff, 0xd4c0ff},
	"warm":   {0xffe14a, 0xffa52e, 0xff6a4a, 0xff3f7a, 0xd040b0},
	"cool":   {0x5af0c0, 0x3cd0ff, 0x4a90ff, 0x7a6aff, 0xb060ff},
	"soap":   {0xffc8e8, 0xc8d8ff, 0xb0fff0, 0xf0ffc0, 0xffd8b8, 0xe0c0ff},
	"foil":   {0xff9ad8, 0x9ab8ff, 0x8affe8, 0xe8ff9a, 0xffc88a, 0xd89aff},
	"oil":    {0x3a1a5a, 0x1a4a7a, 0x0f6a6a, 0x5a6a1a, 0x7a3a2a, 0x5a1a5a},
	"pearl":  {0xfff4ec, 0xffe4ee, 0xe8ecff, 0xe4fff6, 0xfffae0, 0xf6e8ff},
}

var aurora = Look{
	Name: "Aurora", Group: "Light", Tags: []string{"assistant", "smart", "gradient", "northern", "flow", "colorful", "soft"}, //nolint:goconst // a table
	Doc: "Light of many colors that flows through the letters and around them. It is animated.",
	Options: []Option{
		choice("palette", "The colors.", "dream", "north", "fire", "ocean", "candy"),
		glowBy(1), part("soft", "How much white is in the middle of the letters.", 0.35),
		part("line", "How bright a thin line along the edge is.", 0.5),
		speedBy("How fast the colors flow.", 1),
	},
	Presets: []Preset{
		classic("Pink, orange and blue."),
		preset("north", "The green light of a polar night.", "palette", "north", "glow", 1.4),
		preset("ember", "All warm colors.", "palette", "fire", "soft", 0.2),
		preset("ocean", "All blue ones.", "palette", "ocean"),
		preset("calm", "Pale, slow and without much light around.", "palette", "candy", "glow", 0.3, "soft", 0.7, "speed", 0.4),
	},
	Make: func(size float32, o Settings) []textfx.Effect {
		s, speed := size/100, o.num("speed")
		colors := flows[o.pick("palette")]
		flow := paint(textfx.Linear, 12, colors...)
		flow.Speed = 0.16 * speed
		// Clouds of the same colors go over them at another pace.
		cloud := paint(textfx.Linear, 70, append(append([]uint32{}, colors[2:]...), colors[:2]...)...)
		cloud.Speed = -0.11 * speed
		around := flow
		around.Angle = 25
		return some(
			when(o.num("glow"), textfx.Glow{Size: 54 * s, Strength: 0.6 * o.num("glow"), Paint: around}),
			when(o.num("glow"), textfx.Glow{Size: 14 * s, Strength: 0.5 * o.num("glow"), Paint: flow}),
			textfx.Fill{Paint: flow},
			textfx.Pattern{Figure: textfx.Noise, Size: 70 * s, Amount: 0.5, Soft: 26 * s, Angle: 20, Speed: 0.14 * speed, Paint: cloud},
			when(o.num("soft"), textfx.Pattern{Figure: textfx.Noise, Size: 55 * s, Amount: 0.5, Soft: 22 * s, Angle: -35, Speed: 0.1 * speed, Paint: solid(0xffffff, 0.75*o.num("soft"))}),
			when(o.num("line"), textfx.Outline{Width: 1.6 * s, Offset: -1.6 * s, Soft: 0.8 * s, Paint: solid(0xffffff, 0.8*o.num("line"))}),
		)
	},
}

// Aurora is light of many colors that flows through the letters and around them.
func Aurora(size float32) []textfx.Effect { return aurora.Effects(size, "", nil) }

var electric = Look{
	Name: "Electric", Group: "Light", Tags: []string{"lightning", "thunder", "power", "energy", "spark", "storm"},
	Doc: "Dark letters under power, with sparks that jump along their edge. It is animated.",
	Options: []Option{
		hue("color", "The color of the light.", 0x62b4ff),
		hue("color2", "The color of the letters.", 0x1a2c58),
		part("amount", "How many sparks there are.", 0.7), number("reach", "How far they jump.", 0.3, 2, 1),
		glowBy(1), speedBy("How fast they come.", 1),
	},
	Presets: []Preset{
		classic("Cold blue."),
		preset("plasma", "Violet, with long sparks.", "color", 0xb070ff, "color2", 0x2c1458, "reach", 1.6),
		preset("golden", "The yellow of a warning.", "color", 0xffc84a, "color2", 0x4a3408),
		preset("red", "As the arm of a villain.", "color", 0xff5a5a, "color2", 0x4c0f18, "amount", 0.8),
		preset("storm", "White letters in a thunderstorm.", "color", 0x9cc8ff, "color2", 0xeaf4ff, "amount", 1.0, "reach", 2.0, "glow", 1.6),
	},
	Make: func(size float32, o Settings) []textfx.Effect {
		s, speed, glow := size/100, o.num("speed"), o.num("glow")
		light, body := o.color("color"), o.color("color2")
		return some(
			when(glow, textfx.Glow{Size: 42 * s, Strength: 0.55 * glow, Flicker: 0.35, Speed: still(speed), Paint: textfx.Solid(light)}),
			textfx.Fill{Paint: textfx.Paint{Angle: 90, Colors: []widget.Color{mix(body, light, 0.28), body, mix(body, rgb(0), 0.35)}}},
			textfx.Glow{Size: 12 * s, Strength: 0.9, Heat: 0.3, Inner: true, Flicker: 0.25, Speed: still(speed * 1.3), Paint: textfx.Solid(light)},
			textfx.Outline{Width: 1.4 * s, Offset: -1.4 * s, Paint: textfx.Solid(mix(light, widget.ColorWhite, 0.55))},
			when(o.num("amount"), textfx.Lightning{Reach: 26 * s * o.num("reach"), Width: 1.9 * s, Amount: o.num("amount"), Speed: still(speed), Seed: 5, Paint: textfx.Solid(light)}),
		)
	},
}

// Electric is dark letters under power, with sparks that jump along their edge.
func Electric(size float32) []textfx.Effect { return electric.Effects(size, "", nil) }

var hologram = Look{
	Name: "Hologram", Group: "Light", Tags: []string{"future", "space", "screen", "projection", "robot"},
	Doc: "Blue light with lines that run through it, for dark places. It is animated.",
	Options: []Option{
		hue("color", "The color of the light.", 0x18c8ff), hue("color2", "The color that it runs into.", 0x8a7bff),
		glowBy(1), part("lines", "How dark the lines are.", 0.6), number("tear", "How much the picture jumps.", 0, 4, 1),
		speedBy("How fast the lines run.", 1),
	},
	Presets: []Preset{
		classic("Blue and violet."),
		preset("alert", "Red, and hard to receive.", "color", 0xff4a4a, "color2", 0xff9a4a, "tear", 2.5),
		preset("matrix", "Green, as on an old monitor.", "color", 0x2aff8a, "color2", 0xb0ff5a, "lines", 0.9),
		preset("ghost", "Pale and still.", "color", 0xc8e8ff, "color2", 0xffffff, "tear", 0.0, "lines", 0.35, "speed", 0.4),
		preset("magenta", "Pink into blue.", "color", 0xff4ad0, "color2", 0x4a9cff, "glow", 1.5),
	},
	Make: func(size float32, o Settings) []textfx.Effect {
		s, speed, glow := size/100, o.num("speed"), o.num("glow")
		blue, violet := dye{rgb(0x18c8ff), o.color("color")}, dye{rgb(0x8a7bff), o.color("color2")}
		middle := rgba(0x3dffd8, 0.45)
		if blue.from != blue.to || violet.from != violet.to {
			middle = mix(blue.to, violet.to, 0.5).WithAlpha(0.45)
		}
		return some(
			when(glow, textfx.Glow{Size: 30 * s, Strength: 0.6 * glow, Paint: blue.paint(solid(0x21d3f3, 1))}),
			textfx.Fill{Paint: textfx.Paint{Angle: 20, Colors: []widget.Color{faint(blue.to, 0.6), middle, faint(violet.to, 0.6)}}},
			textfx.Glow{Inner: true, Size: 9 * s, Strength: 0.7, Paint: blue.paint(solid(0x8ff4ff, 1))},
			when(o.num("lines"), textfx.Pattern{Figure: textfx.Stripes, Size: 4.5 * s, Amount: 0.45, Soft: 1 * s, Angle: 90, Speed: 1.5 * speed, Paint: blue.paint(solid(0x00222e, o.num("lines")))}),
			textfx.Outline{Width: 1.3 * s, Offset: -1.3 * s, Paint: blue.paint(solid(0xd2fff8, 0.95))},
			textfx.Glitch{Size: 2.5 * s * o.num("tear"), Speed: 2 * speed, Seed: 4},
		)
	},
}

// Hologram is blue light with lines that run through it.
func Hologram(size float32) []textfx.Effect { return hologram.Effects(size, "", nil) }

var iridescent = Look{
	Name: "Iridescent", Group: "Light", Tags: []string{"soap", "bubble", "foil", "holographic", "pearl", "sticker", "oil"},
	Doc: "The thin colors of a soap film, which change as they flow. It is animated.",
	Options: []Option{
		choice("palette", "What it is made of.", "soap", "foil", "oil", "pearl"),
		shineBy(0.8), depthBy("How round the letters are."), part("film", "How strong the colors at the edge are.", 0.6),
		shadowBy(), speedBy("How fast the colors flow.", 1),
	},
	Presets: []Preset{
		classic("A soap bubble."),
		preset("foil", "The foil of a trading card.", "palette", "foil", "shine", 1.0, "depth", 0.5, "speed", 1.6),
		preset("oil", "Oil on a wet street.", "palette", "oil", "film", 1.0),
		preset("pearl", "Almost white.", "palette", "pearl", "depth", 2.0, "film", 0.5, "speed", 0.5),
	},
	Make: func(size float32, o Settings) []textfx.Effect {
		s, speed := size/100, o.num("speed")
		colors := flows[o.pick("palette")]
		film := paint(textfx.Linear, 35, colors...)
		film.Speed = 0.12 * speed
		rim := paint(textfx.Contour, 0, colors...)
		rim.Speed = 0.18 * speed
		mirror := fade(paint(textfx.Linear, 90, 0xffffff, colors[0], colors[2], 0xffffff, colors[4], colors[1], 0xffffff), 0.55)
		mirror.Speed = 0.2 * speed
		return some(
			when(o.num("shadow"), textfx.Shadow{Y: 4 * s, Blur: 12 * s, Paint: solid(0x140a28, min(0.45*o.num("shadow"), 1))}),
			textfx.Fill{Paint: film},
			when(o.num("film"), textfx.Fill{Paint: fade(rim, 0.6*o.num("film"))}),
			textfx.Bevel{Depth: 9 * s * max(o.num("depth"), 0.15), Round: 1, Soft: 2 * s, Light: -115, Elevation: 50, Shine: o.num("shine"), Shade: rgba(0x2a1a50, 0.35), Mirror: mirror},
			textfx.Outline{Width: 0.9 * s, Offset: -0.9 * s, Paint: solid(0xffffff, 0.6)},
		)
	},
}

// Iridescent has the thin colors of a soap film.
func Iridescent(size float32) []textfx.Effect { return iridescent.Effects(size, "", nil) }

// lamp makes the light of a lamp go out now and then.
func lamp(g textfx.Glow, o Settings) textfx.Glow {
	g.Flicker, g.Speed = o.num("flicker"), still(o.num("speed"))
	return g
}

func flickerBy() Option { return part("flicker", "How often it goes out, as a bad lamp.", 0) }

var neon = Look{
	Name: "Neon", Group: "Light", Tags: []string{"sign", "night", "bar", "club", "lamp", "cyber"},
	Doc: "Letters full of pink light, for dark places.",
	Options: []Option{
		hue("color", "The color of the lamp.", 0xff1f8f), hue("light", "The color of the light further away.", 0xd400ff),
		glowBy(1), part("core", "How white the middle of the letters is.", 1),
		flickerBy(), speedBy("How fast it flickers.", 1),
	},
	Presets: []Preset{
		classic("Pink, with violet light."),
		preset("blue", "The blue of a cold night.", "color", 0x1f9cff, "light", 0x3a3aff),
		preset("green", "A green that is seen from far away.", "color", 0x2aff6a, "light", 0x00b890),
		preset("amber", "The warm light of a diner.", "color", 0xff8a1f, "light", 0xff3a1a),
		preset("white", "White light with a trace of blue.", "color", 0xb8d0ff, "light", 0x6a8cff, "glow", 1.3),
		preset("broken", "A red lamp that goes out now and then.", "color", 0xff2a3a, "light", 0xff0a2a, "flicker", 0.9),
	},
	Make: func(size float32, o Settings) []textfx.Effect {
		s, glow := size/100, o.num("glow")
		pink, violet := dye{rgb(0xff1f8f), o.color("color")}, o.color("light")
		core := pink.paint(deep(0xff3f9f, 0xff9fd0, 0xffffff))
		if white := o.num("core"); white < 1 {
			for i, c := range core.Colors {
				core.Colors[i] = mix(pink.color(rgb(0xff3f9f)), c, white)
			}
		}
		return some(
			when(glow, lamp(textfx.Glow{Size: 60 * s, Strength: 0.55 * glow, Paint: textfx.Solid(violet)}, o)),
			when(glow, lamp(textfx.Glow{Size: 26 * s, Strength: 0.9 * glow, Heat: 0.15, Paint: textfx.Solid(pink.to)}, o)),
			textfx.Fill{Paint: core},
		)
	},
}

// Neon is a letter full of light.
func Neon(size float32) []textfx.Effect { return neon.Effects(size, "", nil) }

var rainbow = Look{
	Name: "Rainbow", Group: "Light", Tags: []string{"colorful", "pride", "kids", "happy", "gradient"},
	Doc: "All colors from left to right, with light of the same colors around.",
	Options: []Option{
		choice("palette", "The colors.", "full", "pastel", "warm", "cool"),
		number("angle", "The direction in which they run, in degrees.", -180, 180, 0),
		glowBy(1), shineBy(0.7), part("line", "How bright the line along the edge is.", 0.55),
		speedBy("How fast the colors run.", 0),
	},
	Presets: []Preset{
		classic("From red to violet."),
		preset("pastel", "Soft and pale.", "palette", "pastel", "glow", 0.4, "shine", 0.3),
		preset("sunrise", "Warm, from top to bottom.", "palette", "warm", "angle", 90.0),
		preset("lagoon", "Cool, at a slant.", "palette", "cool", "angle", 35.0),
		preset("running", "The colors run.", "speed", 1.0),
		preset("flat", "The plain colors, without light.", "glow", 0.0, "shine", 0.0, "line", 0.0),
	},
	Make: func(size float32, o Settings) []textfx.Effect {
		s, shine := size/100, o.num("shine")
		all := paint(textfx.Linear, o.num("angle"), flows[o.pick("palette")]...)
		all.Speed = 0.3 * o.num("speed")
		return some(
			when(o.num("glow"), textfx.Glow{Size: 34 * s, Strength: 0.65 * o.num("glow"), Paint: all}),
			textfx.Fill{Paint: all},
			when(shine, textfx.Bevel{Depth: 8 * s, Round: 1, Soft: 3 * s, Light: -100, Elevation: 50, Shine: shine, Shade: rgba(0x100030, 0.45)}),
			when(o.num("line"), textfx.Outline{Width: 1.2 * s, Offset: -1.2 * s, Paint: solid(0xffffff, o.num("line"))}),
		)
	},
}

// Rainbow has all colors from left to right, and light of the same.
func Rainbow(size float32) []textfx.Effect { return rainbow.Effects(size, "", nil) }

var tubes = Look{
	Name: "Tubes", Group: "Light", Tags: []string{"neon", "sign", "open", "lamp", "night", "outline"},
	Doc: "The blue glass tubes of an open sign, for dark places.",
	Options: []Option{
		hue("color", "The color of the light.", 0x19a8ff),
		number("width", "How thick the tubes are.", 0.4, 1.8, 1), glowBy(1),
		flickerBy(), speedBy("How fast it flickers.", 1),
	},
	Presets: []Preset{
		classic("Blue."),
		preset("red", "The sign of a bar.", "color", 0xff3040),
		preset("warm", "The wire of an old bulb.", "color", 0xffa030, "width", 0.6, "glow", 1.4),
		preset("green", "The sign of an exit.", "color", 0x30ff80),
		preset("broken", "Violet, and goes out now and then.", "color", 0xb050ff, "flicker", 0.9),
	},
	Make: func(size float32, o Settings) []textfx.Effect {
		s, glow, width := size/100, o.num("glow"), o.num("width")
		blue := dye{rgb(0x19a8ff), o.color("color")}
		return some(
			textfx.Fill{Paint: textfx.Solid(widget.ColorTransparent)},
			when(glow, lamp(textfx.Glow{Size: 36 * s, Strength: 0.7 * glow, Paint: textfx.Solid(blue.to)}, o)),
			when(glow, lamp(textfx.Glow{Size: 20 * s, Strength: 0.35 * glow, Inner: true, Paint: textfx.Solid(blue.to)}, o)),
			textfx.Outline{Width: 5 * s * width, Offset: -2.5 * s * width, Soft: 0.6 * s, Paint: blue.paint(solid(0x2cc4ff, 1))},
			textfx.Outline{Width: 2 * s * width, Offset: -1 * s * width, Soft: 0.8 * s, Paint: blue.paint(solid(0xf2fdff, 1))},
		)
	},
}

// Tubes are the glass tubes of an open sign.
func Tubes(size float32) []textfx.Effect { return tubes.Effects(size, "", nil) }
