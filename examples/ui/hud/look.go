package main

import (
	"github.com/trogonengine/trogon/presentation/ui/drawing/glass"
	"github.com/trogonengine/trogon/presentation/ui/drawing/primitives"
	"github.com/trogonengine/trogon/presentation/ui/geometry"
	"github.com/trogonengine/trogon/presentation/ui/screen"
	"github.com/trogonengine/trogon/presentation/ui/screen/game"
	"github.com/trogonengine/trogon/presentation/ui/widget"
)

// visor is the style of this game. The file ui/night.style starts from it and
// changes only colors, and shows a saved change at once. What is here needs
// "uiscreen run" for that.
func visor() game.Style {
	s := game.Glass()
	s.Title, s.Corner = "Visor", 3
	s.Ground, s.Raised = glass.Hex(0x02181D), glass.Hex(0x0B3A42)
	s.Ink, s.Focus, s.Low = glass.Hex(0xDDFBFF), glass.Hex(0x5CF2E0), glass.Hex(0xFF7A45)
	s.Glass = nil
	s.Plate = .7
	s.Custom = func(l *screen.Look, p game.Skin) {
		for _, name := range []string{"plate", "panel"} {
			box := l.Box[name]
			box.Paint = corners(p.Focus)
			l.Box[name] = box
		}
	}
	return s
}

// corners draws two brackets over a plate. The path is for a ViewBox as large
// as the plate, so that the lines are as wide on all of them.
func corners(color widget.Color) func(widget.Canvas, geometry.Rect) {
	return func(c widget.Canvas, b geometry.Rect) {
		square := func(x, y, turn float32) {
			_ = primitives.DrawShape(c, geometry.NewRect(x, y, 16, 16), primitives.Shape{
				Path: "M1 15 V1 H15", ViewBox: geometry.Sz(16, 16), Line: 2, Flat: true, Color: color, Turn: turn,
			})
		}
		square(b.Min.X, b.Min.Y, 0)
		square(b.Max.X-16, b.Max.Y-16, 180)
	}
}
