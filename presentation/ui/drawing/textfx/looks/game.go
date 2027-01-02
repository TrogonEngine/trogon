package looks

import (
	"github.com/trogonengine/trogon/presentation/ui/drawing/textfx"
	"github.com/trogonengine/trogon/presentation/ui/widget"
)

var arcade = Look{
	Name: "Arcade", Group: "Game", Tags: []string{"title", "retro", "player", "coin", "thick", "pinball"}, //nolint:goconst // a table
	Doc: "The title of an old arcade game, with a thick blue side and letters that move in a wave. It is animated.",
	Options: []Option{
		hue("color", "The color of the letters.", 0xffc21f), hue("color2", "The color that they run into.", 0xf01f78),
		hue("side", "The color of the side.", 0x3f8cff), depthBy("How thick the letters are."),
		number("wave", "How high the wave is.", 0, 2, 1), speedBy("How fast the wave runs.", 1),
	},
	Presets: []Preset{
		classic("Yellow and pink on blue."),
		preset("space", "Green and blue on violet.", "color", 0x8aff5a, "color2", 0x1a9ce0, "side", 0x9a4aff),
		preset("candy", "Pink and white on mint.", "color", 0xffc0e0, "color2", 0xff4a9a, "side", 0x2ad0b0),
		preset("boss", "Red on black, and heavy.", "color", 0xff9a3a, "color2", 0xc01020, "side", 0x5a5464, "depth", 1.7, "wave", 0.5, "speed", 0.6),
		preset("gold", "Gold on brown.", "color", 0xffd84a, "color2", 0xc87a10, "side", 0xb0603a),
	},
	Make: func(size float32, o Settings) []textfx.Effect {
		s, depth := size/100, o.num("depth")
		top, bottom, side := dye{rgb(0xffc21f), o.color("color")}, dye{rgb(0xf01f78), o.color("color2")}, dye{rgb(0x3f8cff), o.color("side")}
		face := stops(stop{0, 0xfff79a}, stop{48, 0xffc21f}, stop{52, 0xff7a1a}, stop{100, 0xf01f78})
		face.Colors[0], face.Colors[1], face.Colors[3] = top.color(face.Colors[0]), top.to, bottom.to
		if top.from != top.to || bottom.from != bottom.to {
			face.Colors[2] = mix(top.to, bottom.to, 0.55)
		}
		move := textfx.Effect(nil)
		if o.num("speed") > 0 {
			move = textfx.Move{Motion: textfx.Wave, Size: 5 * s * o.num("wave"), Delay: 0.1, Speed: o.num("speed")}
		}
		return some(
			when(depth, textfx.Extrude{Depth: (2 + 8*depth) * s, Angle: 90, Spread: 5 * s, Paint: side.paint(solid(0x05021c, 1))}),
			when(depth, textfx.Extrude{Depth: 8 * s * depth, Angle: 90, Spread: 3 * s, Shade: 0.5, Paint: side.paint(down(0x3f8cff, 0x1230b0))}),
			textfx.Outline{Width: 3 * s, Paint: side.paint(solid(0x0a0430, 1))},
			textfx.Fill{Paint: face},
			textfx.Bevel{Depth: 5 * s, Light: -90, Elevation: 45, Shine: 0.3, Highlight: top.color(rgb(0xffffe0)), Shade: bottom.color(rgba(0x7a0038, 0.7))},
			when(o.num("wave"), move),
		)
	},
}

// Arcade is the title of an old arcade game, with a thick blue side.
func Arcade(size float32) []textfx.Effect { return arcade.Effects(size, "", nil) }

var broken = Look{
	Name: "Broken", Group: "Game", Tags: []string{"glitch", "screen", "error", "hacker", "horror", "noise"},
	Doc: "White text on a bad screen that tears it apart, for dark places. It is animated.",
	Options: []Option{
		hue("color", "The color of the text.", 0xf2f5ff), number("tear", "How far it is torn.", 0, 2.5, 1),
		part("lines", "How dark the lines of the screen are.", 0.35), glowBy(1),
		speedBy("How often it changes.", 1),
	},
	Presets: []Preset{
		classic("White on a bad screen."),
		preset("terminal", "Green, as on an old monitor.", "color", 0x4aff8a, "lines", 0.6, "glow", 1.8, "tear", 0.5),
		preset("amber", "Orange, as on an even older one.", "color", 0xffb03a, "lines", 0.6, "glow", 1.8, "tear", 0.4),
		preset("crash", "Hardly to read.", "tear", 2.5, "speed", 2.0),
		preset("frozen", "The picture stands still.", "speed", 0.0, "tear", 1.6),
	},
	Make: func(size float32, o Settings) []textfx.Effect {
		s := size / 100
		white := dye{rgb(0xf2f5ff), o.color("color")}
		return some(
			when(o.num("glow"), textfx.Glow{Size: 18 * s, Strength: 0.35 * o.num("glow"), Paint: white.paint(solid(0x9fb8ff, 1))}),
			textfx.Fill{Paint: textfx.Solid(white.to)},
			when(o.num("lines"), textfx.Pattern{Figure: textfx.Stripes, Size: 4 * s, Angle: 90, Amount: 0.4, Soft: 1 * s, Paint: solid(0x0a1030, o.num("lines"))}),
			textfx.Glitch{Size: 14 * s * o.num("tear"), Speed: 5 * o.num("speed"), Seed: 9},
		)
	},
}

// Broken is white text on a bad screen.
func Broken(size float32) []textfx.Effect { return broken.Effects(size, "", nil) }

var candy = Look{
	Name: "Candy", Group: "Game", Tags: []string{"sweet", "sugar", "kids", "cute", "match", "glossy"},
	Doc: "Glossy sugar with stripes and a white rim.",
	Options: []Option{
		hue("color", "The color of the sugar.", 0xf0307a), hue("color2", "The color of the stripes.", 0xfff4f8),
		number("stripes", "How wide the stripes are.", 0, 0.8, 0.42),
		shineBy(1), outlineBy("How wide the white rim is."), shadowBy(),
	},
	Presets: []Preset{
		classic("Strawberry and cream."),
		preset("mint", "Green and white.", "color", 0x1fb888),
		preset("lemon", "Yellow and white.", "color", 0xf0a818, "color2", 0xfff6b0),
		preset("grape", "Violet, with violet stripes.", "color", 0x8a40e0, "color2", 0xc8a0ff),
		preset("licorice", "Black and red.", "color", 0x3a343c, "color2", 0xe02848, "stripes", 0.3),
		preset("jelly", "Without stripes.", "stripes", 0.0, "color", 0xff6a3a, "shine", 1.0),
	},
	Make: func(size float32, o Settings) []textfx.Effect {
		s, outline := size/100, o.num("outline")
		sugar := dye{rgb(0xf0307a), o.color("color")}
		return some(
			when(o.num("shadow"), textfx.Shadow{Y: 5 * s, Blur: 9 * s, Spread: 4 * s * min(outline, 1), Paint: sugar.paint(solid(0xa01048, min(0.45*o.num("shadow"), 1)))}),
			when(outline, textfx.Outline{Width: 4.5 * s * outline, Paint: sugar.paint(down(0xffffff, 0xffe3ee))}),
			textfx.Fill{Paint: sugar.paint(down(0xff6fa8, 0xf0307a))},
			when(o.num("stripes"), textfx.Pattern{Figure: textfx.Stripes, Size: 15 * s, Angle: 30, Amount: o.num("stripes"), Paint: textfx.Solid(o.color("color2"))}),
			textfx.Bevel{Depth: 9 * s, Round: 1, Soft: 2 * s, Light: -105, Elevation: 55, Shine: o.num("shine"), Shade: sugar.color(rgba(0xa8003f, 0.75))},
		)
	},
}

// Candy is glossy sugar with stripes and a white rim.
func Candy(size float32) []textfx.Effect { return candy.Effects(size, "", nil) }

var comic = Look{
	Name: "Comic", Group: "Game", Tags: []string{"cartoon", "hero", "print", "dots", "bang", "pop"},
	Doc: "A loud word from a comic, with printed dots and a red side.",
	Options: []Option{
		hue("color", "The color of the letters.", 0xffc21a), hue("color2", "The color of the dots.", 0xf2360a),
		hue("side", "The color of the side.", 0xe0182a),
		number("dots", "How large the dots are.", 0, 0.8, 0.4), depthBy("How thick the letters are."),
		outlineBy("How wide the black lines are."),
	},
	Presets: []Preset{
		classic("Yellow and red."),
		preset("hero", "Blue, with a red side.", "color", 0x3ab0ff, "color2", 0x0a3ac0),
		preset("villain", "Green and violet.", "color", 0x9ae83a, "color2", 0x1a8a3a, "side", 0x7a2ac0),
		preset("romance", "Pink and white.", "color", 0xffd0e0, "color2", 0xff5a9a, "side", 0xff8ab8, "depth", 0.6),
		preset("newspaper", "Black and white.", "color", 0xd8d8d8, "color2", 0x303030, "side", 0x8a8a8a, "dots", 0.5),
		preset("flat", "Without a side.", "depth", 0.0, "dots", 0.3),
	},
	Make: func(size float32, o Settings) []textfx.Effect {
		s, depth, line := size/100, o.num("depth"), o.num("outline")
		face, dots := dye{rgb(0xffc21a), o.color("color")}, dye{rgb(0xf2360a), o.color("color2")}
		return some(
			when(1-depth*100, textfx.Outline{Width: 7.5 * s * line, Paint: solid(0x16121f, 1)}), // the rim without a side
			when(depth, textfx.Extrude{Depth: (2 + 13*depth) * s, Angle: 55, Spread: 7.5 * s * line, Paint: solid(0x16121f, 1)}),
			when(depth, textfx.Extrude{Depth: 13 * s * depth, Angle: 55, Spread: 4 * s * line, Shade: 0.6, Paint: textfx.Solid(o.color("side"))}),
			when(line, textfx.Outline{Width: 4 * s * line, Paint: solid(0x16121f, 1)}),
			textfx.Fill{Paint: face.paint(down(0xfff45c, 0xffc21a, 0xff8a14))},
			when(o.num("dots"), textfx.Pattern{Figure: textfx.Dots, Size: 6.5 * s, Amount: o.num("dots"), Angle: 30, Paint: dots.paint(textfx.Paint{
				Angle: 90, Colors: []widget.Color{rgba(0xff5a0a, 0), rgba(0xff5a0a, 0.25), rgba(0xf2360a, 0.9)}})}),
			textfx.Outline{Width: 1.8 * s, Offset: -1.8 * s, Paint: face.paint(solid(0xfffbe0, 1))},
		)
	},
}

// Comic is a loud word from a comic.
func Comic(size float32) []textfx.Effect { return comic.Effects(size, "", nil) }

var party = Look{
	Name: "Party", Group: "Game", Tags: []string{"confetti", "birthday", "win", "celebrate", "congratulations", "level"},
	Doc: "Bright letters in a rain of colored paper. It is animated.",
	Options: []Option{
		hue("color", "The color of the letters.", 0xff4d8d), hue("color2", "The color that they run into.", 0xffb52e),
		choice("falls", "What falls.", "confetti", "petals", "gold", "bubbles"),
		part("amount", "How much of it falls.", 0.6), number("size", "How large the pieces are.", 0.5, 2, 1),
		part("hop", "How high the letters hop.", 0.4), speedBy("How fast all of it moves.", 1),
	},
	Presets: []Preset{
		classic("Colored paper."),
		preset("winner", "Gold rain on gold letters.", "color", 0xffe07a, "color2", 0xd8901a, "falls", "gold", "amount", 0.9, "hop", 0.0),
		preset("spring", "Petals of a cherry tree.", "color", 0xff9ac0, "color2", 0xfff0f4, "falls", "petals", "hop", 0.0, "speed", 0.7),
		preset("bath", "Bubbles that rise.", "color", 0x5ac8ff, "color2", 0x8a7aff, "falls", "bubbles", "size", 1.4, "hop", 0.2),
		preset("wild", "Everything at once.", "amount", 1.0, "hop", 1.0, "speed", 1.6, "color", 0x7a5cff, "color2", 0x2ad8c0),
	},
	Make: func(size float32, o Settings) []textfx.Effect {
		s, speed := size/100, o.num("speed")
		a, b := o.color("color"), o.color("color2")
		rain := textfx.Particles{Amount: o.num("amount"), Size: 8 * s * o.num("size"), Reach: 46 * s, Speed: still(speed), Seed: 2}
		switch o.pick("falls") {
		case "petals":
			rain.Grain = textfx.Petals
			rain.Size *= 1.2
		case "gold":
			rain.Grain, rain.Paint = textfx.Confetti, down(0xffe890, 0xf0b030, 0xc88018, 0xfff6d0)
		case "bubbles":
			rain.Grain = textfx.Bubbles
		default:
			rain.Grain = textfx.Confetti
		}
		hop := textfx.Effect(nil)
		if speed > 0 && o.num("hop") > 0 {
			hop = textfx.Move{Motion: textfx.Bounce, Size: 24 * s * o.num("hop"), Speed: 1.1 * speed, Delay: 0.12, Every: every(2.6, speed)}
		}
		return some(
			textfx.Extrude{Depth: 5 * s, Angle: 90, Spread: 2.5 * s, Shade: 0.3, Paint: textfx.Solid(mix(mix(a, b, 0.3), rgb(0x1a0a3a), 0.62))},
			textfx.Outline{Width: 2.5 * s, Paint: solid(0xffffff, 1)},
			textfx.Fill{Paint: textfx.Paint{Angle: 65, Colors: []widget.Color{a, b}}},
			textfx.Bevel{Depth: 6 * s, Round: 1, Soft: 2 * s, Light: -100, Elevation: 55, Shine: 0.7, Shade: faint(mix(a, rgb(0x1a0030), 0.6), 0.45)},
			when(rain.Amount, rain), hop,
		)
	},
}

// Party is bright letters in a rain of colored paper.
func Party(size float32) []textfx.Effect { return party.Effects(size, "", nil) }

var retro = Look{
	Name: "Retro", Group: "Game", Tags: []string{"pixel", "8-bit", "console", "handheld", "old", "block"},
	Doc: "Large square pixels with a dark line around them, as on an old console.",
	Options: []Option{
		hue("color", "The color of the letters.", 0xffe14a), hue("color2", "The color that they run into.", 0xff7a1a),
		hue("side", "The color of the side.", 0xb0203a), hue("edge", "The color of the line around them.", 0x1a1030),
		number("size", "How large the pixels are.", 0.5, 2, 1), depthBy("How thick the letters are."),
	},
	Presets: []Preset{
		classic("Yellow and orange."),
		preset("handheld", "The four greens of a small screen.", "color", 0x9bbc0f, "color2", 0x8bac0f, "side", 0x306230, "edge", 0x0f380f),
		preset("ocean", "White and blue.", "color", 0xf0faff, "color2", 0x3a9cff, "side", 0x1a3a9a),
		preset("night", "Pink and blue.", "color", 0xff6ac8, "color2", 0x7a5cff, "side", 0x2a2a80, "edge", 0x0a0a20),
		preset("coarse", "Very few pixels.", "size", 1.8),
		preset("mono", "White with a black line.", "color", 0xffffff, "color2", 0xd0d0d0, "side", 0x707070, "edge", 0x000000, "depth", 0.6),
	},
	Make: func(size float32, o Settings) []textfx.Effect {
		// Everything is as long as some whole squares.
		square := 3.4 * size / 100 * o.num("size")
		a, b := o.color("color"), o.color("color2")
		deep := 2.2 * square * o.num("depth")
		edge := textfx.Solid(o.color("edge"))
		return some(
			when(deep, textfx.Extrude{Depth: deep + square, Angle: 90, Spread: 1.3 * square, Paint: edge}),
			when(deep, textfx.Extrude{Depth: deep, Angle: 90, Paint: textfx.Solid(o.color("side"))}),
			textfx.Outline{Width: 1.3 * square, Paint: edge},
			textfx.Fill{Paint: textfx.Paint{Angle: 90, Colors: []widget.Color{mix(a, widget.ColorWhite, 0.55), a, a, b, b}, Stops: []float32{0.2, 0.21, 0.52, 0.53, 1}}},
			textfx.Pixelate{Size: square, Hard: true},
		)
	},
}

// Retro is large square pixels with a dark line around them.
func Retro(size float32) []textfx.Effect { return retro.Effects(size, "", nil) }

var toxic = Look{
	Name: "Toxic", Group: "Game", Tags: []string{"slime", "poison", "acid", "radioactive", "monster", "green"},
	Doc: "Slime that glows green.",
	Options: []Option{
		hue("color", "The color of the slime.", 0x7fe61f), glowBy(1), shineBy(1),
		part("bubbles", "How many bubbles rise in it.", 0), outlineBy("How wide the dark rim is."),
		speedBy("How fast the bubbles rise.", 1),
	},
	Presets: []Preset{
		classic("Green slime."),
		preset("acid", "Yellow, and it eats through metal.", "color", 0xe0e81a, "glow", 1.5),
		preset("poison", "Violet, from a small bottle.", "color", 0xa83af0),
		preset("blood", "Dark red, and it does not glow.", "color", 0xc01424, "glow", 0.25),
		preset("boiling", "Full of bubbles.", "bubbles", 0.9, "glow", 1.3),
	},
	Make: func(size float32, o Settings) []textfx.Effect {
		s, outline := size/100, o.num("outline")
		slime := dye{rgb(0x7fe61f), o.color("color")}
		return some(
			when(o.num("glow"), textfx.Glow{Size: 34 * s, Strength: 0.8 * o.num("glow"), Paint: slime.paint(solid(0x7dff1a, 1))}),
			when(outline, textfx.Outline{Width: 3 * s * outline, Paint: slime.paint(solid(0x0d1f05, 1))}),
			textfx.Fill{Paint: slime.paint(deep(0x1c7a0a, 0x7fe61f, 0xe4ff8a))},
			textfx.Pattern{Figure: textfx.Noise, Size: 14 * s, Amount: 0.35, Soft: 5 * s, Paint: slime.paint(solid(0x2f9a10, 0.4))},
			when(o.num("bubbles"), textfx.Particles{Grain: textfx.Bubbles, Inner: true, Amount: o.num("bubbles"), Size: 7 * s, Speed: still(0.7 * o.num("speed")), Seed: 6, Paint: slime.paint(solid(0xe4ff8a, 1))}),
			textfx.Bevel{Depth: 9 * s, Round: 1, Soft: 3 * s, Light: -115, Elevation: 55, Shine: o.num("shine"), Shade: slime.color(rgba(0x062a02, 0.85))},
		)
	},
}

// Toxic is slime that glows green.
func Toxic(size float32) []textfx.Effect { return toxic.Effects(size, "", nil) }
