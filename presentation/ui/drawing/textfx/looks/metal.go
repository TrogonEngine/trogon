package looks

import (
	"github.com/trogonengine/trogon/presentation/ui/drawing/textfx"
	"github.com/trogonengine/trogon/presentation/ui/widget"
)

// passing is a band of light that crosses polished metal, or nil if it stands
// still.
func passing(s, speed float32) textfx.Effect {
	if speed <= 0 {
		return nil
	}
	return textfx.Shine{Width: 60 * s, Angle: 22, Every: every(4, speed), Paint: solid(0xffffff, 0.7)}
}

const passes = "How often a band of light passes."

var chrome = Look{
	Name: "Chrome", Group: "Metal", Tags: []string{"steel", "car", "mirror", "polished", "eighties"}, //nolint:goconst // a table
	Doc: "Polished metal that mirrors a blue sky and a dark desert.",
	Options: []Option{
		hue("color", "The color of the sky in it.", 0x5fb0f0),
		hue("color2", "The color of the ground in it.", 0xc89a80),
		shineBy(0.9), depthBy("How wide its slanted edge is."), outlineBy("How wide the two rims are."), shadowBy(),
		speedBy("How fast the reflection runs down.", 0),
	},
	Presets: []Preset{
		classic("Blue sky over a desert."),
		preset("sunset", "A red sky over violet hills.", "color", 0xff7a4a, "color2", 0x9a5ac0),
		preset("dark", "Black metal at night.", "color", 0x3c4658, "color2", 0x4a4e58, "shine", 1.0),
		preset("jungle", "A green sky over moss.", "color", 0x3fd0a0, "color2", 0xb8c060),
		preset("mono", "Without any color.", "color", 0xa4a8ae, "color2", 0xa09c98),
		preset("liquid", "The reflection flows through it.", "color", 0x7a9cff, "color2", 0xd890c8, "speed", 1.0, "depth", 1.6),
	},
	Make: func(size float32, o Settings) []textfx.Effect {
		s, outline, depth := size/100, o.num("outline"), o.num("depth")
		sky, ground := dye{rgb(0x5fb0f0), o.color("color")}, dye{rgb(0xc89a80), o.color("color2")}
		mirror := stops(stop{0, 0x1c56b8}, stop{25, 0x5fb0f0}, stop{42, 0xd4f0ff}, stop{50, 0xffffff}, stop{52, 0x1a0f1c},
			stop{62, 0x5a3440}, stop{80, 0xc89a80}, stop{100, 0xfff0dc})
		for i, c := range mirror.Colors {
			if i < 4 {
				mirror.Colors[i] = sky.color(c)
			} else {
				mirror.Colors[i] = ground.color(c)
			}
		}
		mirror.Speed = o.num("speed") * 0.25
		return some(
			when(o.num("shadow"), textfx.Shadow{Y: 6 * s, Blur: 12 * s, Paint: solid(0x000000, min(0.6*o.num("shadow"), 1))}),
			when(outline, textfx.Outline{Width: 1.5 * s * outline, Offset: 2.5 * s * outline, Paint: sky.paint(down(0xffffff, 0x8fa6c8))}),
			when(outline, textfx.Outline{Width: 2.5 * s * outline, Paint: sky.paint(solid(0x0b1024, 1))}),
			textfx.Bevel{Depth: 5 * s * max(depth, 0.1), Round: 0.6, Soft: 0.8 * s, Light: -100, Elevation: 45, Shine: o.num("shine"),
				Highlight: rgb(0xffffff), Shade: rgba(0x05081a, 0.4), Mirror: mirror},
		)
	},
}

// Chrome is polished metal that mirrors a blue sky and a dark desert.
func Chrome(size float32) []textfx.Effect { return chrome.Effects(size, "", nil) }

var gold = Look{
	Name: "Gold", Group: "Metal", Tags: []string{"rich", "royal", "luxury", "award", "winner", "jewel"},
	Doc: "Polished gold on a dark rim.",
	Options: []Option{
		hue("color", "The color of the metal.", 0xf3b52b),
		shineBy(0.7), depthBy("How thick the letters are."), outlineBy("How wide the dark rim is."), shadowBy(),
		speedBy(passes, 0),
	},
	Presets: []Preset{
		classic("Yellow gold."),
		preset("rose", "Pink gold, as of a ring.", "color", 0xe89a80),
		preset("white", "White gold, almost silver.", "color", 0xd8d0c0, "shine", 0.9),
		preset("antique", "Old and dull, from a treasure.", "color", 0xb08a3c, "shine", 0.25, "depth", 1.5),
		preset("black", "Dark bronze with bright edges.", "color", 0x6a4a1c, "shine", 1.0),
		preset("champagne", "Pale gold with a light that passes.", "color", 0xecd08c, "depth", 0.5, "speed", 1.0),
	},
	Make: func(size float32, o Settings) []textfx.Effect {
		s, outline, depth := size/100, o.num("outline"), o.num("depth")
		metal := dye{rgb(0xf3b52b), o.color("color")}
		return some(
			when(o.num("shadow"), textfx.Shadow{Y: 7 * s, Blur: 14 * s, Paint: solid(0x000000, min(0.6*o.num("shadow"), 1))}),
			when(depth, textfx.Extrude{Depth: 6 * s * depth, Angle: 90, Spread: 2 * s * outline, Shade: 0.4, Paint: metal.paint(down(0x7a4508, 0x2e1503))}),
			when(outline, textfx.Outline{Width: 2 * s * outline, Paint: metal.paint(solid(0x4a2605, 1))}),
			textfx.Bevel{Depth: 6 * s * (0.5 + 0.5*depth), Round: 0.5, Soft: 1 * s, Light: -115, Elevation: 45, Shine: o.num("shine"),
				Highlight: metal.color(rgb(0xfffbe0)), Shade: metal.color(rgba(0x5a2a00, 0.5)),
				Mirror: metal.paint(stops(stop{0, 0xfffdf0}, stop{22, 0xffe68c}, stop{44, 0xf3b52b}, stop{50, 0xfff3bd}, stop{53, 0xa05c0a},
					stop{70, 0xe8a526}, stop{85, 0xffe890}, stop{100, 0x6e3a04}))},
			passing(s, o.num("speed")),
		)
	},
}

// Gold is polished gold on a dark rim.
func Gold(size float32) []textfx.Effect { return gold.Effects(size, "", nil) }

var silver = Look{
	Name: "Silver", Group: "Metal", Tags: []string{"steel", "knight", "coin", "polished", "award"},
	Doc: "Soft polished silver.",
	Options: []Option{
		hue("color", "The color of the metal.", 0xb9bfc9),
		shineBy(0.4), depthBy("How wide its round edge is."), outlineBy("How wide the dark rim is."), shadowBy(),
		speedBy(passes, 0),
	},
	Presets: []Preset{
		classic("Cool and soft."),
		preset("steel", "Blue steel of a blade.", "color", 0x8fa8c8, "shine", 0.8),
		preset("iron", "Dark and heavy.", "color", 0x6a6e76, "shine", 0.6, "depth", 1.6),
		preset("pearl", "Warm and pale, without a rim.", "color", 0xd8ccc4, "outline", 0.0, "depth", 2.0),
		preset("copper", "Red and warm.", "color", 0xc07850, "shine", 0.6),
		preset("passing", "A light passes now and then.", "speed", 1.0, "shine", 0.6),
	},
	Make: func(size float32, o Settings) []textfx.Effect {
		s, outline := size/100, o.num("outline")
		metal := dye{rgb(0xb9bfc9), o.color("color")}
		return some(
			when(o.num("shadow"), textfx.Shadow{Y: 5 * s, Blur: 10 * s, Paint: solid(0x000000, min(0.5*o.num("shadow"), 1))}),
			when(outline, textfx.Outline{Width: 1.6 * s * outline, Paint: metal.paint(solid(0x2c3038, 1))}),
			textfx.Bevel{Depth: 5 * s * max(o.num("depth"), 0.1), Round: 0.8, Soft: 1.5 * s, Light: -115, Elevation: 50, Shine: o.num("shine"), Shade: rgba(0x1a1e28, 0.5),
				Mirror: metal.paint(stops(stop{0, 0xffffff}, stop{30, 0xe8ebf0}, stop{47, 0xb9bfc9}, stop{54, 0x8d949f}, stop{70, 0xc3c8d0},
					stop{85, 0xf2f4f7}, stop{100, 0x596070}))},
			passing(s, o.num("speed")),
		)
	},
}

// Silver is brushed silver with a soft edge.
func Silver(size float32) []textfx.Effect { return silver.Effects(size, "", nil) }

var titanium = Look{
	Name: "Titanium", Group: "Metal", Tags: []string{"brushed", "phone", "steel", "modern", "machine", "matte"},
	Doc: "Light metal that a fine brush has gone over, with a thin bright edge.",
	Options: []Option{
		hue("color", "The color of the metal.", 0xb4ada3),
		part("brushed", "How strong the fine lines are.", 0.5),
		shineBy(0.5), depthBy("How wide its bright edge is."), shadowBy(),
		speedBy(passes, 0),
	},
	Presets: []Preset{
		classic("As it comes out of the earth."),
		preset("black", "Almost black.", "color", 0x50504f, "shine", 0.8),
		preset("white", "Bright and clean.", "color", 0xdcdcd8, "brushed", 0.35),
		preset("blue", "The blue of heated metal.", "color", 0x5a7090),
		preset("desert", "Warm as sand.", "color", 0xc8a888),
		preset("polished", "Without lines, and a light that passes.", "brushed", 0.0, "shine", 1.0, "speed", 1.0),
	},
	Make: func(size float32, o Settings) []textfx.Effect {
		s, brushed := size/100, o.num("brushed")
		metal := dye{rgb(0xb4ada3), o.color("color")}
		line := func(size, amount, alpha float32, hex uint32) textfx.Effect {
			return when(brushed, textfx.Pattern{Figure: textfx.Stripes, Size: size * s, Angle: 90, Amount: amount, Soft: 0.4 * s, Paint: solid(hex, alpha*brushed)})
		}
		return some(
			when(o.num("shadow"), textfx.Shadow{Y: 4 * s, Blur: 10 * s, Paint: solid(0x000000, min(0.45*o.num("shadow"), 1))}),
			// Wide soft bands, as light lies on a brushed plate.
			textfx.Fill{Paint: metal.paint(textfx.Paint{Angle: 18,
				Colors: []widget.Color{rgb(0x8c857b), rgb(0xc6bfb5), rgb(0xa39c92), rgb(0xd9d3ca), rgb(0xa8a197), rgb(0x8a8379)},
				Stops:  []float32{0, 0.22, 0.4, 0.58, 0.8, 1}})},
			line(1.7, 0.45, 0.16, 0x000000),
			line(2.9, 0.35, 0.22, 0xffffff),
			line(7.3, 0.4, 0.1, 0x000000),
			textfx.Bevel{Depth: 2.4 * s * max(o.num("depth"), 0.1), Round: 0.3, Soft: 0.5 * s, Light: -110, Elevation: 50, Shine: o.num("shine"), Shade: rgba(0x14120f, 0.6)},
			textfx.Outline{Width: 0.7 * s, Offset: -0.7 * s, Paint: fade(metal.paint(down(0xffffff, 0xc8c2b8, 0x6a645c)), 0.9)},
			passing(s, o.num("speed")),
		)
	},
}

// Titanium is light metal that a fine brush has gone over.
func Titanium(size float32) []textfx.Effect { return titanium.Effects(size, "", nil) }
