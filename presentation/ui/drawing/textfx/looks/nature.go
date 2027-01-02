package looks

import (
	"github.com/trogonengine/trogon/presentation/ui/drawing/textfx"
	"github.com/trogonengine/trogon/presentation/ui/widget"
)

var burning = Look{
	Name: "Burning", Group: "Nature", Tags: []string{"fire", "paper", "ash", "ember", "old", "horror"}, //nolint:goconst // a table
	Doc: "Old paper that burns away at glowing edges. It is animated.",
	Options: []Option{
		number("burned", "How much of it is gone.", 0, 0.7, 0.17),
		hue("color", "The color of the paper.", 0xe3bd80), hue("light", "The color of the fire.", 0xffa01e),
		number("width", "How wide the glowing edge is.", 0.3, 2, 1),
		glowBy(1), speedBy("How fast the light flickers.", 1),
	},
	Presets: []Preset{
		classic("Yellow paper in a red fire."),
		preset("cinders", "Not much is left.", "burned", 0.48, "color", 0x8a7a6a, "width", 1.5),
		preset("spirit", "Blue fire that a ghost has lit.", "light", 0x3ab0ff, "color", 0xc8d4e0),
		preset("witch", "Green fire on dark paper.", "light", 0x8aff2a, "color", 0x7a6a50, "glow", 1.4),
		preset("map", "The edges of an old map.", "burned", 0.08, "width", 0.6, "glow", 0.4),
	},
	Make: func(size float32, o Settings) []textfx.Effect {
		s, glow := size/100, o.num("glow")
		sheet, fire := dye{rgb(0xe3bd80), o.color("color")}, dye{rgb(0xffa01e), o.color("light")}
		return some(
			textfx.Fill{Paint: sheet.paint(down(0xffefcc, 0xe3bd80, 0x8a4a1c))},
			textfx.Pattern{Figure: textfx.Noise, Size: 24 * s, Amount: 0.45, Soft: 9 * s, Angle: 90, Paint: sheet.paint(solid(0x4a1e08, 0.55))},
			textfx.Bevel{Depth: 3 * s, Round: 0.6, Soft: 1 * s, Light: -120, Shine: 0.2, Shade: rgba(0x2a0d02, 0.8)},
			textfx.Dissolve{Amount: o.num("burned"), Size: 42 * s, Edge: 5 * s * o.num("width"), Seed: 11, Paint: fire.paint(deep(0xfff6c0, 0xffa01e, 0xd92a00, 0x2a0800))},
			when(glow, textfx.Glow{Size: 34 * s, Strength: 0.7 * glow, Flicker: 0.35, Speed: still(1.5 * o.num("speed")), Paint: fire.paint(deep(0xff9a2a, 0xe03a00, 0x6a0c00))}),
		)
	},
}

// Burning is old paper that burns away.
func Burning(size float32) []textfx.Effect { return burning.Effects(size, "", nil) }

var fire = Look{
	Name: "Fire", Group: "Nature", Tags: []string{"flame", "hot", "burn", "hell", "torch", "dragon"},
	Doc: "Glowing letters with flames that burn up from them. It is animated.",
	Options: []Option{
		hue("color", "The color of the flames.", 0xff6a10),
		number("height", "How high they burn.", 0.2, 2, 1), part("sparks", "How many sparks fly up.", 0.5),
		part("heat", "How white the hottest places are.", 0.35), glowBy(1),
		speedBy("How fast they burn.", 1),
	},
	Presets: []Preset{
		classic("A good fire of wood."),
		preset("inferno", "High and hot.", "height", 1.9, "heat", 0.8, "sparks", 1.0, "speed", 1.3),
		preset("gas", "The blue flames of a stove.", "color", 0x2a7cff, "height", 0.7, "sparks", 0.0, "heat", 0.6),
		preset("poison", "Green, as of a witch.", "color", 0x5ae01a),
		preset("magic", "Violet.", "color", 0xb040ff, "heat", 0.6),
		preset("embers", "Almost out.", "height", 0.3, "sparks", 0.9, "heat", 0.0, "glow", 0.6, "speed", 0.6),
	},
	Make: func(size float32, o Settings) []textfx.Effect {
		s, speed, glow := size/100, o.num("speed"), o.num("glow")
		hot := dye{rgb(0xff6a10), o.color("color")}
		flame := hot.paint(stops(stop{0, 0xffe27a}, stop{25, 0xffae2b}, stop{50, 0xff6a10}, stop{76, 0xe02c08}, stop{100, 0x8a1004}))
		return some(
			when(glow, textfx.Glow{Size: 46 * s, Strength: 0.5 * glow, Flicker: 0.4, Speed: still(1.6 * speed), Paint: hot.paint(solid(0xff5a0a, 1))}),
			textfx.Flame{Height: 42 * s * o.num("height"), Heat: o.num("heat"), Speed: still(speed), Seed: 2, Paint: flame},
			textfx.Fill{Paint: hot.paint(down(0x5a1404, 0xb83206, 0xff8a1e, 0xffd860))},
			textfx.Pattern{Figure: textfx.Noise, Size: 26 * s, Amount: 0.45, Soft: 9 * s, Angle: -90, Speed: 0.9 * speed, Paint: hot.paint(solid(0xfff0a0, 0.6))},
			textfx.Outline{Width: 1.5 * s, Offset: -1.5 * s, Soft: 0.6 * s, Paint: hot.paint(solid(0xffc85a, 0.9))},
			when(o.num("sparks"), textfx.Particles{Grain: textfx.Sparks, Amount: 0.7 * o.num("sparks"), Size: 4 * s, Reach: 60 * s, Speed: still(speed), Paint: hot.paint(textfx.Paint{Colors: []widget.Color{rgba(0xffd060, 1), rgba(0xff7a1a, 1), rgba(0xff4a10, 1)}})}),
		)
	},
}

// Fire is glowing letters with flames that burn up from them.
func Fire(size float32) []textfx.Effect { return fire.Effects(size, "", nil) }

var frozen = Look{
	Name: "Frozen", Group: "Nature", Tags: []string{"snow", "winter", "christmas", "cold", "ice", "holiday"}, //nolint:goconst // a table
	Doc: "Letters of ice with snow on them, while more of it falls. It is animated.",
	Options: []Option{
		hue("color", "The color of the letters.", 0x3f9ae0),
		part("amount", "How much snow falls and lies on them.", 0.5), number("size", "How large the flakes are.", 0.5, 2, 1),
		shineBy(0.7), glowBy(0.6), speedBy("How fast it falls.", 1),
	},
	Presets: []Preset{
		classic("Blue ice on a quiet day."),
		preset("christmas", "Red letters in the snow.", "color", 0xd8283a, "size", 1.4),
		preset("pine", "Green letters in the snow.", "color", 0x1f8a50, "size", 1.4),
		preset("blizzard", "A lot of snow, and fast.", "amount", 1.0, "size", 0.8, "speed", 2.2),
		preset("night", "Dark ice and a few large flakes.", "color", 0x2a4a90, "amount", 0.25, "size", 2.0, "glow", 1.2, "speed", 0.6),
	},
	Make: func(size float32, o Settings) []textfx.Effect {
		s, snow := size/100, o.num("amount")
		cold := dye{rgb(0x3f9ae0), o.color("color")}
		return some(
			when(o.num("glow"), textfx.Glow{Size: 30 * s, Strength: 0.6 * o.num("glow"), Paint: cold.paint(solid(0x8fd4ff, 1))}),
			textfx.Outline{Width: 1.8 * s, Paint: cold.paint(down(0x2f78b8, 0x123a70))},
			textfx.Fill{Paint: cold.paint(down(0xc8ecff, 0x6cbcf0, 0x2a74c0))},
			textfx.Pattern{Figure: textfx.Noise, Size: 30 * s, Amount: 0.42, Soft: 5 * s, Paint: solid(0xffffff, 0.28)},
			textfx.Bevel{Depth: 7 * s, Round: 0.6, Soft: 1.4 * s, Light: -110, Elevation: 50, Shine: o.num("shine"), Shade: cold.color(rgba(0x0a2c60, 0.6))},
			when(snow, textfx.Particles{Grain: textfx.Snow, Amount: snow, Size: 6.5 * s * o.num("size"), Reach: 44 * s, Speed: still(o.num("speed")), Seed: 3}),
		)
	},
}

// Frozen is letters of ice with snow on them, while more of it falls.
func Frozen(size float32) []textfx.Effect { return frozen.Effects(size, "", nil) }

var ice = Look{
	Name: "Ice", Group: "Nature", Tags: []string{"cold", "frost", "crystal", "gem", "winter", "cut"},
	Doc: "A cut block of ice with a cold glow.",
	Options: []Option{
		hue("color", "The color deep in it.", 0x2f86c8), part("frost", "How white its clouds are.", 0.3),
		number("depth", "How deep it is cut.", 0.1, 1, 1), part("line", "How bright the line along the edge is.", 1), glowBy(1), outlineBy("How wide the dark rim is."),
	},
	Presets: []Preset{
		classic("Blue ice."),
		preset("glacier", "Old and green.", "color", 0x1f9a90, "frost", 0.55),
		preset("clear", "Without clouds, and cut flat.", "color", 0x7ab8d8, "frost", 0.0, "depth", 0.5, "glow", 0.5),
		preset("amethyst", "A violet gem.", "color", 0x8a4ad0, "frost", 0.1, "depth", 0.7),
		preset("ruby", "A red gem.", "color", 0xd02848, "frost", 0.05, "depth", 0.7),
		preset("emerald", "A green gem.", "color", 0x1f9a4a, "frost", 0.05, "depth", 0.7),
	},
	Make: func(size float32, o Settings) []textfx.Effect {
		s, outline := size/100, o.num("outline")
		cold := dye{rgb(0x2f86c8), o.color("color")}
		return some(
			when(o.num("glow"), textfx.Glow{Size: 26 * s, Strength: 0.55 * o.num("glow"), Paint: cold.paint(solid(0x7fd8ff, 1))}),
			when(outline, textfx.Outline{Width: 2 * s * outline, Paint: cold.paint(down(0x3f9fd8, 0x124a80))}),
			textfx.Fill{Paint: cold.paint(down(0xe8fbff, 0x8fdcfa, 0x2f86c8))},
			textfx.Bevel{Depth: 11 * s * o.num("depth"), Light: -125, Elevation: 45, Shine: 0.8, Shade: cold.color(rgba(0x063a70, 0.55)),
				Mirror: cold.paint(textfx.Paint{
					Colors: []widget.Color{rgba(0xffffff, 1), rgba(0xd8f6ff, 0.9), rgba(0x8fdcfa, 0.35), rgba(0x2f86c8, 0.45), rgba(0x6cc4f0, 0.6), rgba(0x0f4f90, 0.9)},
					Stops:  []float32{0, 0.25, 0.48, 0.54, 0.75, 1},
				})},
			when(o.num("frost"), textfx.Pattern{Figure: textfx.Noise, Size: 34 * s, Amount: 0.4, Soft: 3 * s, Paint: solid(0xffffff, o.num("frost"))}),
			textfx.Outline{Width: 0.9 * s, Offset: -0.9 * s, Paint: fade(cold.paint(textfx.Paint{Angle: 90, Colors: []widget.Color{rgba(0xffffff, 1), rgba(0xbfeeff, 0.5)}}), o.num("line"))},
		)
	},
}

// Ice is a cut block of ice with a cold glow.
func Ice(size float32) []textfx.Effect { return ice.Effects(size, "", nil) }

var lava = Look{
	Name: "Lava", Group: "Nature", Tags: []string{"hot", "volcano", "magma", "rock", "crack", "boss"},
	Doc: "A dark crust with cracks of hot lava that flow. It is animated.",
	Options: []Option{
		hue("color", "The color of the lava.", 0xff6a00), hue("color2", "The color of the crust.", 0x3c120a),
		number("cracks", "How wide the cracks are.", 0.3, 2, 1), glowBy(1), depthBy("How round the letters are."),
		speedBy("How fast it flows.", 1),
	},
	Presets: []Preset{
		classic("Red and yellow, under a brown crust."),
		preset("cooled", "Only thin cracks are left.", "cracks", 0.4, "color2", 0x241f1e, "glow", 0.4, "speed", 0.4),
		preset("molten", "Hardly any crust.", "cracks", 1.9, "glow", 1.6),
		preset("crystal", "Blue light in black rock.", "color", 0x1a8cff, "color2", 0x10141f),
		preset("acid", "Green light in dark rock.", "color", 0x6ae000, "color2", 0x18200f),
		preset("void", "Violet light in black rock.", "color", 0xa030ff, "color2", 0x160c20, "glow", 1.3),
	},
	Make: func(size float32, o Settings) []textfx.Effect {
		s, speed, cracks := size/100, o.num("speed"), o.num("cracks")
		hot, crust := dye{rgb(0xff6a00), o.color("color")}, dye{rgb(0x3c120a), o.color("color2")}
		face := crust.paint(deep(0x8a2a0c, 0x3c120a, 0x2a0e0a))
		// All of them have the same clouds, so that each color is a line around
		// the next one: cracks with a hot middle.
		rock := func(away float32, p textfx.Paint) textfx.Effect {
			return textfx.Pattern{Figure: textfx.Noise, Size: 26 * s, Amount: 0.5 + away*cracks, Soft: 2 * s, Angle: -90, Speed: 0.12 * speed, Paint: p}
		}
		dark, warm, white := hot.paint(down(0xb82000, 0xe03a00)), hot.paint(down(0xff6a00, 0xff9a1a)), hot.paint(down(0xffc93a, 0xfff3a0))
		return some(
			when(o.num("glow"), textfx.Glow{Size: 40 * s, Strength: 0.8 * o.num("glow"), Pulse: 0.25, Speed: still(0.4 * speed), Paint: hot.paint(deep(0xff7a1a, 0xff2a00, 0x8a0a00))}),
			textfx.Outline{Width: 2 * s, Paint: crust.paint(solid(0x1a0502, 1))},
			textfx.Fill{Paint: face},
			rock(0.12, dark), rock(0.07, warm), rock(0.03, white),
			rock(-0.03, warm), rock(-0.07, dark), rock(-0.12, face),
			when(o.num("depth"), textfx.Bevel{Depth: 7 * s * o.num("depth"), Round: 1, Soft: 2 * s, Light: -90, Elevation: 50, Shine: 0.6, Highlight: hot.color(rgb(0xffd08a)), Shade: rgba(0x100200, 0.7)}),
			textfx.Outline{Width: 1 * s, Offset: -1 * s, Paint: hot.paint(solid(0xff7a1a, 0.75))},
		)
	},
}

// Lava is a dark crust over hot lava that flows.
func Lava(size float32) []textfx.Effect { return lava.Effects(size, "", nil) }

var stone = Look{
	Name: "Stone", Group: "Nature", Tags: []string{"rock", "ruin", "temple", "ancient", "moss", "carved"},
	Doc: "Old stone with moss on it.",
	Options: []Option{
		hue("color", "The color of the stone.", 0xa49b8a),
		part("moss", "How much of it moss has covered.", 0.3), hue("color2", "The color of the moss.", 0x5f7a2c),
		part("rough", "How rough its surface is.", 0.5), depthBy("How thick the letters are."), shadowBy(),
	},
	Presets: []Preset{
		classic("The wall of a ruin."),
		preset("granite", "Gray and clean.", "color", 0x8a8e94, "moss", 0.0, "rough", 1.0),
		preset("sandstone", "Warm, from the desert.", "color", 0xd8a468, "moss", 0.0, "rough", 0.35),
		preset("marble", "White, with a trace of gray.", "color", 0xe4e2de, "moss", 0.0, "rough", 0.15, "depth", 0.6),
		preset("jungle", "The forest has taken it back.", "moss", 0.6, "color2", 0x3f7a1c),
		preset("basalt", "Black rock with red lichen.", "color", 0x4a4a50, "color2", 0xb05a28, "moss", 0.2),
	},
	Make: func(size float32, o Settings) []textfx.Effect {
		s, depth, grain := size/100, o.num("depth"), o.num("rough")*2
		rock, moss := dye{rgb(0xa49b8a), o.color("color")}, o.num("moss")
		return some(
			when(o.num("shadow"), textfx.Shadow{X: 3 * s, Y: 6 * s, Blur: 10 * s, Paint: solid(0x000000, min(0.55*o.num("shadow"), 1))}),
			when(depth, textfx.Extrude{Depth: 8 * s * depth, Angle: 70, Shade: 0.5, Paint: rock.paint(solid(0x5d564c, 1))}),
			textfx.Fill{Paint: rock.paint(down(0xe0d8c8, 0xa49b8a))},
			when(grain, textfx.Pattern{Figure: textfx.Noise, Size: 5 * s, Amount: 0.45, Soft: 2 * s, Paint: rock.paint(solid(0x3a342a, 0.35*grain))}),
			when(grain, textfx.Pattern{Figure: textfx.Noise, Size: 30 * s, Amount: 0.45, Soft: 10 * s, Paint: rock.paint(solid(0x4a4234, 0.4*grain))}),
			when(moss, textfx.Pattern{Figure: textfx.Noise, Size: 44 * s, Amount: moss, Soft: 3 * s, Paint: textfx.Solid(faint(o.color("color2"), 0.6))}),
			textfx.Bevel{Depth: 6 * s, Round: 0.4, Soft: 1.5 * s, Light: -120, Elevation: 40, Highlight: rgb(0xfff6e0), Shade: rgba(0x14100a, 0.85)},
		)
	},
}

// Stone is old stone with moss on it.
func Stone(size float32) []textfx.Effect { return stone.Effects(size, "", nil) }

var sunset = Look{
	Name: "Sunset", Group: "Nature", Tags: []string{"eighties", "retro", "synthwave", "beach", "evening", "stripes"},
	Doc: "The warm stripes of an evening sky that the sea mirrors.",
	Options: []Option{
		hue("color", "The color of the sky.", 0xff4d6d), hue("color2", "The color of the stripes.", 0x2b1055),
		number("stripes", "How wide the stripes are.", 0, 0.7, 0.38),
		number("mirror", "How much the sea mirrors.", 0, 0.8, 0.45), glowBy(1),
	},
	Presets: []Preset{
		classic("Yellow, red and violet."),
		preset("dusk", "Blue and violet, after the sun.", "color", 0x7a5cf0, "color2", 0x0c0c38),
		preset("lagoon", "Green and blue water.", "color", 0x1fb8b0, "color2", 0x04304a),
		preset("noon", "Without stripes or sea.", "stripes", 0.0, "mirror", 0.0),
		preset("noir", "Black and white.", "color", 0x8c8c8c, "color2", 0x101010, "glow", 0.4),
	},
	Make: func(size float32, o Settings) []textfx.Effect {
		s, stripes, mirror := size/100, o.num("stripes"), o.num("mirror")
		sky, line := dye{rgb(0xff4d6d), o.color("color")}, o.color("color2")
		return some(
			textfx.Fill{Paint: sky.paint(down(0xfff3a8, 0xffb13d, 0xff4d6d, 0xc81f8f))},
			when(stripes, textfx.Pattern{Figure: textfx.Stripes, Size: 8 * s, Angle: 90, Amount: stripes, Paint: textfx.Paint{
				Angle: 90, Colors: []widget.Color{faint(line, 0), faint(line, 0), line}, Stops: []float32{0, 0.42, 0.6}}}),
			when(mirror, textfx.Reflection{Height: 0.5, Gap: 8 * s, Opacity: mirror}),
			when(o.num("glow"), textfx.Glow{Size: 46 * s, Strength: 0.6 * o.num("glow"), Paint: sky.paint(down(0xffa04a, 0xff3d7a))}),
		)
	},
}

// Sunset has the warm stripes of an evening sky.
func Sunset(size float32) []textfx.Effect { return sunset.Effects(size, "", nil) }

var water = Look{
	Name: "Water", Group: "Nature", Tags: []string{"liquid", "fill", "sea", "drink", "loading", "progress", "waves"}, //nolint:goconst // a table
	Doc: "Glass letters with water in them that makes waves. It is animated.",
	Options: []Option{
		part("level", "How full they are, from 0 to 1.", 0.6), hue("color", "The color of the water.", 0x1f8cf0),
		number("waves", "How high the waves are.", 0, 2, 1), part("bubbles", "How many bubbles rise in it.", 0.4),
		number("foam", "How wide the foam on it is.", 0, 2, 0.5), outlineBy("How thick the glass is."),
		speedBy("How fast it moves.", 1),
	},
	Presets: []Preset{
		classic("Clear blue water."),
		preset("beer", "With a lot of foam.", "color", 0xe89a1a, "level", 0.78, "foam", 2.0, "waves", 0.5, "bubbles", 0.8),
		preset("wine", "Red and calm.", "color", 0x8a1030, "level", 0.5, "foam", 0.0, "bubbles", 0.0, "waves", 0.6, "speed", 0.6),
		preset("slime", "Thick and green.", "color", 0x6ad01a, "waves", 1.6, "speed", 0.4, "bubbles", 1.0),
		preset("storm", "High waves.", "color", 0x1a5a8a, "waves", 2.0, "foam", 1.6, "speed", 2.0),
	},
	Make: func(size float32, o Settings) []textfx.Effect {
		s, speed, outline := size/100, o.num("speed"), o.num("outline")
		water := dye{rgb(0x1f8cf0), o.color("color")}
		wave := 4.5 * s * o.num("waves")
		if wave == 0 {
			wave = -1
		}
		return some(
			textfx.Shadow{Y: 3 * s, Blur: 9 * s, Paint: solid(0x000000, 0.35)},
			when(outline, textfx.Outline{Width: 1.5 * s * outline, Paint: water.paint(solid(0xe4f4ff, 0.9))}),
			textfx.Fill{Paint: water.paint(solid(0x0c2a4c, 0.55))},
			textfx.Liquid{Level: o.num("level"), Wave: wave, Speed: still(speed), Foam: 2.6 * s * o.num("foam"), Paint: water.paint(down(0x5fd0ff, 0x1f8cf0, 0x0b3fa8))},
			when(o.num("bubbles"), textfx.Particles{Grain: textfx.Bubbles, Inner: true, Amount: 0.6 * o.num("bubbles"), Size: 5 * s, Speed: still(speed), Seed: 4}),
			textfx.Bevel{Depth: 6 * s, Round: 1, Soft: 2 * s, Light: -115, Elevation: 50, Shine: 0.9, Shade: water.color(rgba(0x031c40, 0.5))},
		)
	},
}

// Water is glass letters with water in them that makes waves.
func Water(size float32) []textfx.Effect { return water.Effects(size, "", nil) }
