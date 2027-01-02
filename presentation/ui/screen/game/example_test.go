package game_test

import (
	"fmt"
	"strings"
	"testing/fstest"

	"github.com/trogonengine/trogon/presentation/ui/core/button"
	"github.com/trogonengine/trogon/presentation/ui/drawing/glass"
	"github.com/trogonengine/trogon/presentation/ui/geometry"
	"github.com/trogonengine/trogon/presentation/ui/screen"
	"github.com/trogonengine/trogon/presentation/ui/screen/game"
	"github.com/trogonengine/trogon/presentation/ui/widget"
)

// visor is a style made in code: colors and glass first, and then what they
// cannot say.
func visor() game.Style {
	s := game.Prism()
	s.Title, s.Corner = "Visor", 2
	s.Ground, s.Ink, s.Focus = glass.Hex(0x04161C), glass.Hex(0xD8FBFF), glass.Hex(0xFFB000)
	s.Glass.Blur, s.Glass.Tint = 1.5, glass.Hex(0x00414D).Alpha(.5)
	s.Custom = func(l *screen.Look, p game.Skin) {
		l.Button = visorButton{game.ButtonPainter{Skin: p}}
		for _, name := range []string{"panel", "plate"} {
			b := l.Box[name]
			b.Paint = brackets(p.Ink)
			l.Box[name] = b
		}
		// A box style of its own, for "style: alarm" in screen files.
		l.Box["alarm"] = screen.BoxStyle{Background: p.Low, Padding: 12}
	}
	return s
}

// visorButton draws like the others, but in capitals and with a bar.
type visorButton struct{ game.ButtonPainter }

func (v visorButton) PaintButton(c widget.Canvas, s button.PaintState) {
	s.Text = strings.ToUpper(s.Text)
	v.ButtonPainter.PaintButton(c, s)
	if s.Focused {
		c.DrawRect(geometry.NewRect(s.Bounds.Min.X, s.Bounds.Min.Y, 5, s.Bounds.Height()), v.Ink)
	}
}

// brackets draws the four corners of a plate.
func brackets(color widget.Color) func(widget.Canvas, geometry.Rect) {
	return func(c widget.Canvas, b geometry.Rect) {
		const long, wide = 14, 2
		for _, x := range []float32{b.Min.X, b.Max.X - long} {
			for _, y := range []float32{b.Min.Y, b.Max.Y - wide} {
				c.DrawRect(geometry.NewRect(x, y, long, wide), color)
			}
		}
		for _, x := range []float32{b.Min.X, b.Max.X - wide} {
			for _, y := range []float32{b.Min.Y, b.Max.Y - long} {
				c.DrawRect(geometry.NewRect(x, y, wide, long), color)
			}
		}
	}
}

func ExampleStyle() {
	ui := game.New(game.Options{
		Options: screen.Options{Files: game.Files(fstest.MapFS{"pause.screen": {Data: []byte(`Stack {
    Column { style: panel; anchor: center; Button { id: go; text: "Resume" } }
}`)}})},
		Style:  "visor",
		Styles: map[string]game.Style{"visor": visor()},
	})
	if err := ui.Open("pause"); err != nil {
		fmt.Println(err)
	}

	// Change it while the game runs.
	s, _ := ui.StyleOf("visor")
	s.Focus = glass.Hex(0xFF3B30)
	if err := ui.AddStyle("visor", s); err != nil {
		fmt.Println(err)
	}
	fmt.Println(ui.Style(), ui.Err())
	// Output: visor <nil>
}
