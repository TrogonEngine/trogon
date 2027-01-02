package looks

import (
	"github.com/trogonengine/trogon/presentation/ui/drawing/textfx"
	"github.com/trogonengine/trogon/presentation/ui/widget"
)

var chalk = Look{
	Name: "Chalk", Group: "Quiet", Tags: []string{"school", "board", "handwritten", "drawing", "crayon", "menu"}, //nolint:goconst // a table
	Doc: "Written with chalk on a board.",
	Options: []Option{
		hue("color", "The color of the chalk.", 0xf4f2ea),
		number("rough", "How uneven the edge is.", 0, 2, 1), part("worn", "How much of it is missing.", 0.4),
		part("dust", "How much dust lies around it.", 0.5), speedBy("How often it is drawn anew, as in a cartoon.", 0),
	},
	Presets: []Preset{
		classic("White chalk."),
		preset("yellow", "Yellow chalk.", "color", 0xffe27a),
		preset("pink", "Pink chalk.", "color", 0xffa8c0),
		preset("crayon", "Thick and full of color.", "color", 0x4a9cff, "worn", 0.6, "rough", 1.6, "dust", 0.0),
		preset("cartoon", "It is drawn anew all the time.", "speed", 1.0, "worn", 0.2, "dust", 0.2),
		preset("ghost", "Half wiped away.", "worn", 0.85, "dust", 1.0),
	},
	Make: func(size float32, o Settings) []textfx.Effect {
		s, worn := size/100, o.num("worn")
		white, dust := textfx.Solid(o.color("color")), o.num("dust")
		return some(
			// What lies in the hollows of the board, the strokes, and the grain.
			textfx.Fill{Paint: textfx.Solid(faint(o.color("color"), 1-0.75*worn))},
			when(worn, textfx.Pattern{Figure: textfx.Stripes, Size: 6 * s, Angle: 64, Amount: 0.45, Soft: 2.2 * s, Paint: textfx.Solid(faint(o.color("color"), 0.55))}),
			when(worn, textfx.Pattern{Figure: textfx.Noise, Size: 1.8 * s, Amount: 0.8 - 0.3*worn, Soft: 1.1 * s, Paint: white}),
			when(worn, textfx.Dissolve{Amount: 0.3 * worn, Size: 7 * s, Edge: 2.5 * s, Paint: textfx.Solid(faint(o.color("color"), 0.45)), Seed: 5}),
			when(dust, textfx.Shadow{Blur: 12 * s, Spread: 2 * s, Paint: textfx.Solid(faint(o.color("color"), 0.28*dust))}),
			when(o.num("rough"), textfx.Rough{Size: 1.3 * s * o.num("rough"), Scale: 5 * s, Speed: 6 * o.num("speed"), Seed: 2}),
		)
	},
}

// Chalk is written with chalk on a board.
func Chalk(size float32) []textfx.Effect { return chalk.Effects(size, "", nil) }

var engraved = Look{
	Name: "Engraved", Group: "Quiet", Tags: []string{"pressed", "letterpress", "carved", "plate", "subtle", "wood"}, //nolint:goconst // a table
	Doc: "Pressed into the surface behind it.",
	Options: []Option{
		hue("color", "The color at its bottom.", 0x000000), part("dark", "How dark its bottom is.", 0.5),
		depthBy("How deep it is."), part("line", "How bright the light on its lower edge is.", 0.45),
	},
	Presets: []Preset{
		classic("Pressed into paper."),
		preset("shallow", "Hardly to feel.", "depth", 0.5, "dark", 0.25, "line", 0.3),
		preset("carved", "Cut deep into wood.", "depth", 1.9, "dark", 0.65, "color", 0x2a1405),
		preset("ink", "With blue ink in it.", "color", 0x0c2a6a, "dark", 0.9, "depth", 0.6),
		preset("gilded", "With gold in it.", "color", 0xc89022, "dark", 1.0),
	},
	Make: func(size float32, o Settings) []textfx.Effect {
		s, depth, dark := size/100, o.num("depth"), o.num("dark")
		c := o.color("color")
		return some(
			when(o.num("line"), textfx.Shadow{Y: 1.6 * s * max(depth, 0.4), Blur: 0.8 * s, Paint: solid(0xffffff, o.num("line"))}),
			textfx.Fill{Paint: textfx.Paint{Angle: 90, Colors: []widget.Color{faint(c, dark), faint(c, 0.68*dark+0.3*max(2*dark-1, 0))}}},
			when(depth, textfx.Shadow{Inner: true, Y: 2.4 * s * depth, Blur: 4 * s * depth, Paint: solid(0x000000, 0.7)}),
		)
	},
}

// Engraved is pressed into the surface behind it.
func Engraved(size float32) []textfx.Effect { return engraved.Effects(size, "", nil) }

var glass = Look{
	Name: "Glass", Group: "Quiet", Tags: []string{"clear", "transparent", "window", "crystal", "bottle"},
	Doc: "Clear glass that lets the picture behind it through.",
	Options: []Option{
		hue("color", "The color of the glass.", 0xffffff), part("tint", "How much of that color is in it.", 0),
		shineBy(1), depthBy("How round its edge is."), part("line", "How bright the line along the edge is.", 0.9), shadowBy(),
	},
	Presets: []Preset{
		classic("Window glass."),
		preset("bottle", "Green, as an old bottle.", "color", 0x2a9a5a, "tint", 0.5),
		preset("amber", "Brown, as a bottle of medicine.", "color", 0xd07a18, "tint", 0.55),
		preset("cobalt", "Deep blue.", "color", 0x1a4ae0, "tint", 0.6, "depth", 1.5),
		preset("smoke", "Gray, as a pair of sunglasses.", "color", 0x1c2028, "tint", 0.6, "line", 0.5),
		preset("thin", "Hardly there.", "depth", 0.4, "shadow", 0.3, "shine", 0.6, "line", 0.6),
	},
	Make: func(size float32, o Settings) []textfx.Effect {
		s, edge := size/100, o.num("line")
		tint := dye{rgb(0xffffff), mix(widget.ColorWhite, o.color("color"), 0.25)}
		if o.num("tint") == 0 {
			tint.to = tint.from
		}
		return some(
			when(o.num("shadow"), textfx.Shadow{Y: 4 * s, Blur: 12 * s, Paint: solid(0x000000, min(0.4*o.num("shadow"), 1))}),
			textfx.Fill{Paint: textfx.Solid(faint(o.color("color"), o.num("tint")))},
			textfx.Bevel{Depth: 6 * s * max(o.num("depth"), 0.15), Round: 1, Soft: 1.5 * s, Light: -115, Elevation: 45, Shine: o.num("shine"), Shade: rgba(0x000820, 0.25),
				Mirror: tinted(tint, textfx.Paint{
					Colors: []widget.Color{rgba(0xffffff, 0.95), rgba(0xffffff, 0.5), rgba(0xe6f4ff, 0.3), rgba(0xd0e8ff, 0.12), rgba(0xffffff, 0.22), rgba(0xffffff, 0.75)},
					Stops:  []float32{0, 0.2, 0.48, 0.52, 0.8, 1},
				})},
			when(edge, textfx.Outline{Width: 0.9 * s, Offset: -0.9 * s, Paint: textfx.Paint{Angle: 90, Colors: []widget.Color{rgba(0xffffff, edge), rgba(0xffffff, 0.39*edge)}}}),
		)
	},
}

// tinted mixes a little of a color into each one of a paint.
func tinted(d dye, p textfx.Paint) textfx.Paint {
	if d.from == d.to {
		return p
	}
	for i, c := range p.Colors {
		p.Colors[i] = mix(c.WithAlpha(1), d.to, 0.6).WithAlpha(c.A)
	}
	return p
}

// Glass is clear glass that lets the picture behind it through.
func Glass(size float32) []textfx.Effect { return glass.Effects(size, "", nil) }

var glaze = Look{
	Name: "Glaze", Group: "Quiet", Tags: []string{"glass", "liquid", "clear", "drop", "modern", "transparent"},
	Doc: "A clear drop with bright lights that run along its rim, over any picture. It is animated.",
	Options: []Option{
		hue("color", "The color in the drop.", 0xffffff), part("tint", "How much of that color is in it.", 0.08),
		depthBy("How wide the rim is."), shineBy(0.9), part("frost", "How white the rim is inside.", 0.25),
		shadowBy(), speedBy("How fast the lights run.", 1),
	},
	Presets: []Preset{
		classic("Clear."),
		preset("milk", "White glass.", "tint", 0.45, "frost", 0.8),
		preset("dark", "For bright pictures.", "color", 0x10141c, "tint", 0.5, "frost", 0.25),
		preset("sky", "With a trace of blue.", "color", 0x3a9cff, "tint", 0.4),
		preset("thick", "A large drop.", "depth", 2.0, "shine", 1.0, "shadow", 1.4),
		preset("rest", "The lights stand still.", "speed", 0.0),
	},
	Make: func(size float32, o Settings) []textfx.Effect {
		s, speed, rim := size/100, o.num("speed"), max(o.num("depth"), 0.2)
		// Two lights that are opposite to each other, as on a ring.
		lights := func(speed float32, bright float32) textfx.Paint {
			return textfx.Paint{Kind: textfx.Sweep, Angle: -120, Speed: speed,
				Colors: []widget.Color{rgba(0xffffff, bright), rgba(0xffffff, 0.1*bright), rgba(0xffffff, 0.22*bright), rgba(0xffffff, 0.75*bright), rgba(0xffffff, 0.12*bright), rgba(0xffffff, 0.2*bright)},
				Stops:  []float32{0, 0.14, 0.4, 0.5, 0.64, 0.86}}
		}
		return some(
			when(o.num("shadow"), textfx.Shadow{Y: 5 * s, Blur: 16 * s, Paint: solid(0x000000, min(0.28*o.num("shadow"), 1))}),
			textfx.Fill{Paint: textfx.Solid(faint(o.color("color"), o.num("tint")))},
			textfx.Bevel{Depth: 7 * s * rim, Round: 1, Soft: 3.5 * s, Light: -115, Elevation: 40, Shine: o.num("shine"), Shade: rgba(0x000a20, 0.1),
				Highlight: rgb(0xffffff), Mirror: textfx.Paint{Speed: 0.12 * speed,
					Colors: []widget.Color{rgba(0xffffff, 0.7), rgba(0xffffff, 0), rgba(0xffffff, 0), rgba(0xffffff, 0.16), rgba(0xffffff, 0), rgba(0xffffff, 0)},
					Stops:  []float32{0, 0.1, 0.44, 0.5, 0.56, 0.9}}},
			when(o.num("frost"), textfx.Glow{Size: 11 * s * rim, Strength: 0.55 * o.num("frost"), Inner: true, Paint: solid(0xffffff, 1)}),
			textfx.Outline{Width: 1.5 * s * (0.6 + 0.4*rim), Offset: -1.5 * s * (0.6 + 0.4*rim), Soft: 0.3 * s, Paint: lights(0.16*speed, 1)},
		)
	},
}

// Glaze is a clear drop with bright lights that run along its rim.
func Glaze(size float32) []textfx.Effect { return glaze.Effects(size, "", nil) }

var lifted = Look{
	Name: "Lifted", Group: "Quiet", Tags: []string{"shadow", "float", "soft", "card", "subtle", "plain"},
	Doc: "Floats a little above what is behind it, with a soft shadow.",
	Options: []Option{
		number("height", "How far it floats above.", 0.2, 2.5, 1),
		number("shadow", "How strong its shadow is.", 0, 2, 1), hue("color", "The color of the shadow.", 0x000000),
	},
	Presets: []Preset{
		classic("A little above."),
		preset("close", "It almost lies there.", "height", 0.35),
		preset("high", "Far above.", "height", 2.2, "shadow", 1.2),
		preset("dream", "With a violet shadow.", "color", 0x4a1aa0, "height", 1.5, "shadow", 1.6),
	},
	Make: func(size float32, o Settings) []textfx.Effect {
		s, high, dark := size/100, o.num("height"), o.num("shadow")
		c := o.color("color")
		return some(
			when(dark, textfx.Shadow{Y: 8 * s * high, Blur: 18 * s * high, Paint: textfx.Solid(faint(c, min(0.3*dark, 1)))}),
			when(dark, textfx.Shadow{Y: 2 * s * high, Blur: 4 * s * high, Paint: textfx.Solid(faint(c, min(0.35*dark, 1)))}),
		)
	},
}

// Lifted floats a little above what is behind it. It keeps the text's color.
func Lifted(size float32) []textfx.Effect { return lifted.Effects(size, "", nil) }

var outlined = Look{
	Name: "Outlined", Group: "Quiet", Tags: []string{"subtitle", "readable", "caption", "border", "stroke", "plain"},
	Doc: "White with a dark edge, readable on any picture.",
	Options: []Option{
		hue("color", "The color of the letters.", 0xffffff), hue("edge", "The color of the edge.", 0x14161c),
		number("outline", "How wide the edge is.", 0.3, 2.5, 1), shadowBy(),
	},
	Presets: []Preset{
		classic("White on black."),
		preset("subtitle", "The yellow of a film.", "color", 0xffe04a, "outline", 0.7),
		preset("inverted", "Black on white.", "color", 0x14161c, "edge", 0xffffff),
		preset("sticker", "A wide white edge.", "color", 0xff3d6a, "edge", 0xffffff, "outline", 2.2),
		preset("thin", "A thin line, and no shadow.", "outline", 0.35, "shadow", 0.0),
	},
	Make: func(size float32, o Settings) []textfx.Effect {
		s, line := size/100, o.num("outline")
		return some(
			when(o.num("shadow"), textfx.Shadow{Y: 2 * s, Blur: 8 * s, Spread: 3 * s * line, Paint: solid(0x000000, min(0.45*o.num("shadow"), 1))}),
			textfx.Outline{Width: 4 * s * line, Paint: textfx.Solid(o.color("edge"))},
			textfx.Fill{Paint: textfx.Solid(o.color("color"))},
		)
	},
}

// Outlined is white with a dark edge, readable on any picture.
func Outlined(size float32) []textfx.Effect { return outlined.Effects(size, "", nil) }

var shimmer = Look{
	Name: "Shimmer", Group: "Quiet", Tags: []string{"loading", "wait", "thinking", "unlock", "subtle", "skeleton"},
	Doc: "Quiet text that a band of light passes, good for loading. It is animated.",
	Options: []Option{
		hue("color", "The color of the text.", 0x868c98), hue("light", "The color of the band, which makes the text brighter.", 0xffffff),
		number("width", "How wide the band is.", 0.3, 2.5, 1), part("shine", "How bright the band is.", 1),
		speedBy("How often it passes. 1 is every two seconds.", 1),
	},
	Presets: []Preset{
		classic("White light on gray text."),
		preset("dark", "Dark text, for bright places.", "color", 0x343a46, "light", 0xb4bccb),
		preset("gold", "Gold light on brown text.", "color", 0x8a6a3a, "light", 0xffe29a),
		preset("blue", "Blue light on gray text.", "color", 0x6a7488, "light", 0x4ab0ff, "width", 1.6),
		preset("calm", "Wide and slow.", "width", 2.4, "speed", 0.5, "shine", 0.7, "color", 0x9aa0ac),
	},
	Make: func(size float32, o Settings) []textfx.Effect {
		s, speed := size/100, o.num("speed")
		return some(
			textfx.Fill{Paint: textfx.Solid(o.color("color"))},
			when(min(speed, o.num("shine")), textfx.Shine{Width: 110 * s * o.num("width"), Angle: 14, Every: every(2, speed),
				Paint: textfx.Solid(faint(o.color("light"), o.num("shine")))}),
		)
	},
}

// Shimmer is quiet text that a band of light passes.
func Shimmer(size float32) []textfx.Effect { return shimmer.Effects(size, "", nil) }
