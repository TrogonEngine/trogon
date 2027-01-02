package game

import "github.com/trogonengine/trogon/presentation/ui/drawing/glass"

// Styles returns the styles of this package by name, such as "glass" for
// [Glass]. Games have "trogon" unless they choose another one.
func Styles() map[string]Style {
	return map[string]Style{
		trogon: Trogon(),

		"glass": Glass(), "clear": Clear(), "frosted": Frosted(), "light": Light(), "prism": Prism(),
		"aurora": Aurora(), "ember": Ember(), "ice": Ice(), "obsidian": Obsidian(),

		"blueprint": Blueprint(), "contrast": Contrast(), "neon": Neon(), "paper": Paper(), "terminal": Terminal(),
	}
}

// Trogon has cream on dark plates, and amber for the focus.
func Trogon() Style {
	return Style{
		Title: "Trogon", Ground: glass.Hex(0x061B2A), Raised: glass.Hex(0x0B3450), Ink: glass.Hex(0xFFF3D9),
		Focus: glass.Hex(0xFFCA3A), Low: glass.Hex(0xFF5A36), Good: glass.Hex(0x3CE7BD), Plate: .78, Corner: 4,
	}
}

// GlassOf returns a style with white texts on a glass of your own. It has to
// stay dark enough for them, see [glass.Material.Lightest].
func GlassOf(title string, m glass.Material) Style {
	return Style{
		Title: title, Ground: glass.Hex(0x10141C), Raised: glass.Hex(0x2A313D), Ink: glass.Hex(0xFFFFFF),
		Focus: glass.Hex(0xFFD23F), Low: glass.Hex(0xFF6B4A), Good: glass.Hex(0x3CE7BD), Plate: .82, Corner: 26, Glass: &m,
	}
}

// Glass blurs what is behind it and bends it at the edges.
func Glass() Style { return GlassOf("Glass", glass.Regular()) }

// Clear is glass almost without blur.
func Clear() Style { return GlassOf("Clear glass", glass.Clear()) }

// Frosted is glass that only colors show through.
func Frosted() Style { return GlassOf("Frosted glass", glass.Frosted()) }

// Prism is clear and thick glass, whose edges split the light into colors.
func Prism() Style { return GlassOf("Prism", glass.Prism()) }

// Light is bright glass with dark texts.
func Light() Style {
	s := GlassOf("Light glass", glass.Light())
	s.Ground, s.Raised, s.Ink = glass.Hex(0xF6F8FB), glass.Hex(0xD9E0EA), glass.Hex(0x10141C)
	s.Focus, s.Low, s.Good = glass.Hex(0x0A58D0), glass.Hex(0xB3261E), glass.Hex(0x00573F)
	return s
}

// Ice is a thick block of bright glass, with colors in its edges.
func Ice() Style {
	s := Light()
	s.Title, s.Corner = "Ice", 30
	s.Ground, s.Raised, s.Ink, s.Focus = glass.Hex(0xEAF6FF), glass.Hex(0xC4DFF2), glass.Hex(0x06263B), glass.Hex(0x0062B8)
	m := s.Glass
	m.Blur, m.Depth, m.Thickness, m.Refraction, m.Dispersion = 2.5, 28, 46, 1.2, .8
	m.Tint, m.Shine = glass.Hex(0xDDF1FF).Alpha(.42), 1
	return s
}

// Aurora is violet glass with strong colors, and mint for the focus.
func Aurora() Style {
	s := Glass()
	s.Title = "Aurora"
	s.Ground, s.Raised, s.Ink = glass.Hex(0x120A2E), glass.Hex(0x2B1D5C), glass.Hex(0xF3EFFF)
	s.Focus, s.Low, s.Good = glass.Hex(0x5CF2C8), glass.Hex(0xFF7A9A), glass.Hex(0x8FD3FF)
	m := s.Glass
	m.Blur, m.Saturation, m.Dispersion, m.Tint = 9, 2, .8, glass.Hex(0x3A1C8C).Alpha(.62)
	return s
}

// Ember is smoked amber glass.
func Ember() Style {
	s := Glass()
	s.Title, s.Corner = "Ember", 14
	s.Ground, s.Raised, s.Ink = glass.Hex(0x1D0E06), glass.Hex(0x43210F), glass.Hex(0xFFF0E0)
	s.Focus, s.Low, s.Good = glass.Hex(0xFFB347), glass.Hex(0xFF6A5C), glass.Hex(0xB9E769)
	m := s.Glass
	m.Blur, m.Saturation, m.Tint, m.Light = 4, 1.3, glass.Hex(0x6B2A06).Alpha(.55), 30
	return s
}

// Obsidian is almost black glass with gold.
func Obsidian() Style {
	s := Glass()
	s.Title, s.Corner = "Obsidian", 10
	s.Ground, s.Raised, s.Ink, s.Focus = glass.Hex(0x08090B), glass.Hex(0x24272D), glass.Hex(0xF2F2F0), glass.Hex(0xE3B341)
	m := s.Glass
	m.Blur, m.Saturation, m.Tint, m.Lightest, m.Shine = 12, .6, glass.Hex(0x050608).Alpha(.7), .08, 1
	return s
}

// Blueprint has thin white lines and sharp corners on blue.
func Blueprint() Style {
	return Style{
		Title: "Blueprint", Ground: glass.Hex(0x0A2F63), Raised: glass.Hex(0x15468A), Ink: glass.Hex(0xEAF3FF),
		Focus: glass.Hex(0xFFE08A), Low: glass.Hex(0xFF9C8A), Good: glass.Hex(0x9BF0C3),
		Plate: .88, Edge: glass.Hex(0xEAF3FF).Alpha(.7), EdgeWidth: 1,
	}
}

// Contrast is for those who see little: no color of it is close to another.
func Contrast() Style {
	return Style{
		Title: "High contrast", Ground: glass.Hex(0x000000), Raised: glass.Hex(0x262626), Ink: glass.Hex(0xFFFFFF),
		Focus: glass.Hex(0xFFE600), Low: glass.Hex(0xFF8A7A), Good: glass.Hex(0x6BFFB0),
		Plate: 1, Corner: 4, Edge: glass.Hex(0xFFFFFF), EdgeWidth: 2,
	}
}

// Neon has cyan lines on dark violet, and pink for the focus.
func Neon() Style {
	return Style{
		Title: "Neon", Ground: glass.Hex(0x0B0618), Raised: glass.Hex(0x2A1554), Ink: glass.Hex(0xF3EAFF),
		Focus: glass.Hex(0xFF4FD0), Low: glass.Hex(0xFF8A3D), Good: glass.Hex(0x3DFFD0),
		Plate: .84, Corner: 8, Edge: glass.Hex(0x3DE8FF), EdgeWidth: 1.5,
	}
}

// Paper has dark ink on bright paper.
func Paper() Style {
	return Style{
		Title: "Paper", Ground: glass.Hex(0xF6EEDD), Raised: glass.Hex(0xE2D5BA), Ink: glass.Hex(0x2B2118),
		Focus: glass.Hex(0x1F5A96), Low: glass.Hex(0xB3261E), Good: glass.Hex(0x2C6431),
		Plate: .94, Corner: 3, Edge: glass.Hex(0x2B2118).Alpha(.35), EdgeWidth: 1,
	}
}

// Terminal is green on black.
func Terminal() Style {
	return Style{
		Title: "Terminal", Ground: glass.Hex(0x030B05), Raised: glass.Hex(0x0E2A16), Ink: glass.Hex(0x86FFA3),
		Focus: glass.Hex(0xFFB82E), Low: glass.Hex(0xFF6B5C), Good: glass.Hex(0x7DE8FF),
		Plate: .9, Edge: glass.Hex(0x86FFA3).Alpha(.55), EdgeWidth: 1,
	}
}
