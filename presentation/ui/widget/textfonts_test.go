package widget_test

import (
	"testing"

	"github.com/trogonengine/trogon/presentation/ui/geometry"
	"github.com/trogonengine/trogon/presentation/ui/input/event"
	"github.com/trogonengine/trogon/presentation/ui/uitest"
	"github.com/trogonengine/trogon/presentation/ui/widget"
)

type plainTheme struct{}

func (plainTheme) IsDark() bool            { return false }
func (plainTheme) OnSurface() widget.Color { return widget.ColorBlack }

type fontTheme struct {
	plainTheme
	fonts widget.TextFonts
}

func (t fontTheme) TextFonts() widget.TextFonts { return t.fonts }

type fontContext struct {
	widget.Context
	fonts widget.TextFonts
}

func (c fontContext) TextFonts() widget.TextFonts { return c.fonts }

type fontCanvas struct {
	uitest.MockCanvas
	fonts widget.TextFonts
}

func (c *fontCanvas) SetTextFonts(f widget.TextFonts) { c.fonts = f }
func (c *fontCanvas) TextFonts() widget.TextFonts     { return c.fonts }

var (
	fontsA = widget.TextFonts{Family: "A", Fallback: []string{"X", "Y"}}
	fontsB = widget.TextFonts{Family: "B"}
)

func TestTextFontsEqual(t *testing.T) {
	for _, tt := range []struct {
		a, b widget.TextFonts
		want bool
	}{
		{widget.TextFonts{}, widget.TextFonts{}, true},
		{fontsA, widget.TextFonts{Family: "A", Fallback: []string{"X", "Y"}}, true},
		{fontsA, widget.TextFonts{Family: "A", Fallback: []string{"Y", "X"}}, false},
		{fontsA, widget.TextFonts{Family: "B", Fallback: []string{"X", "Y"}}, false},
	} {
		if got := tt.a.Equal(tt.b); got != tt.want {
			t.Errorf("%v.Equal(%v) = %v", tt.a, tt.b, got)
		}
	}
}

func TestTextFontsOf(t *testing.T) {
	themed := func(tp widget.ThemeProvider) widget.Context {
		ctx := widget.NewContext()
		ctx.SetThemeProvider(tp)
		return ctx
	}
	for _, tt := range []struct {
		name string
		ctx  widget.Context
		want widget.TextFonts
	}{
		{"no context", nil, widget.TextFonts{}},
		{"no theme", widget.NewContext(), widget.TextFonts{}},
		{"theme without fonts", themed(plainTheme{}), widget.TextFonts{}},
		{"theme with fonts", themed(fontTheme{fonts: fontsA}), fontsA},
		{"context overrides theme", fontContext{themed(fontTheme{fonts: fontsA}), fontsB}, fontsB},
	} {
		if got := widget.TextFontsOf(tt.ctx); !got.Equal(tt.want) {
			t.Errorf("%s: %v, want %v", tt.name, got, tt.want)
		}
	}
}

// fontProbe records the fonts of the canvas it is drawn on.
type fontProbe struct {
	widget.WidgetBase
	drawn []widget.TextFonts
}

func (p *fontProbe) Layout(_ widget.Context, c geometry.Constraints) geometry.Size {
	return c.Constrain(geometry.Sz(10, 10))
}

func (p *fontProbe) Draw(_ widget.Context, canvas widget.Canvas) {
	if c, ok := canvas.(widget.TextFontSetter); ok {
		p.drawn = append(p.drawn, c.TextFonts())
	}
}
func (p *fontProbe) Event(widget.Context, event.Event) bool { return false }
func (p *fontProbe) Children() []widget.Widget              { return nil }

func TestDrawTreeUsesTheFontsOfItsContext(t *testing.T) {
	ctx := widget.NewContext()
	ctx.SetThemeProvider(fontTheme{fonts: fontsA})
	canvas := &fontCanvas{fonts: fontsB}
	probe := &fontProbe{}
	widget.DrawTree(probe, ctx, canvas)
	if len(probe.drawn) != 1 || !probe.drawn[0].Equal(fontsA) {
		t.Errorf("drawn with %v, want %v", probe.drawn, fontsA)
	}
	if !canvas.fonts.Equal(fontsB) {
		t.Errorf("canvas left with %v, want its own %v", canvas.fonts, fontsB)
	}

	// Neither a canvas without fonts nor a missing context is a problem.
	widget.UseTextFonts(ctx, &uitest.MockCanvas{})()
	widget.UseTextFonts(nil, canvas)()
	if !canvas.fonts.Equal(fontsB) {
		t.Errorf("a nil context changed the fonts to %v", canvas.fonts)
	}
}
