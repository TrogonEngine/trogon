package app

import (
	"testing"

	gg "github.com/trogonengine/canvas"
	"github.com/trogonengine/trogon/presentation/text/fonts"
	"github.com/trogonengine/trogon/presentation/ui/core/button"
	"github.com/trogonengine/trogon/presentation/ui/drawing/primitives"
	publicrender "github.com/trogonengine/trogon/presentation/ui/drawing/render"
	"github.com/trogonengine/trogon/presentation/ui/geometry"
	"github.com/trogonengine/trogon/presentation/ui/input/event"
	"github.com/trogonengine/trogon/presentation/ui/internal/render"
	"github.com/trogonengine/trogon/presentation/ui/theme"
	"github.com/trogonengine/trogon/presentation/ui/theme/font"
	"github.com/trogonengine/trogon/presentation/ui/widget"
)

// registerWide registers a family whose glyphs are wider than the default's.
func registerWide(t *testing.T) {
	t.Helper()
	err := publicrender.RegisterFontFamily(font.Family{Name: "AppWide", Faces: []font.Face{
		{Weight: font.Regular, Style: font.Normal, Data: fonts.InterBold},
	}})
	if err != nil {
		t.Fatal(err)
	}
}

func themeWithFonts(family string, fallback ...string) *theme.Theme {
	th := theme.DefaultLight()
	typography := th.Typography.WithFontFamily(family)
	th.Typography = typography.WithFontFallback(fallback...)
	return th
}

// fontProbe records the fonts text in it is measured and painted with.
type fontProbe struct {
	widget.WidgetBase
	measured, painted widget.TextFonts
	draws             int
	animates          bool
}

func newFontProbe(boundary bool) *fontProbe {
	p := &fontProbe{}
	p.SetVisible(true)
	p.SetEnabled(true)
	p.SetRepaintBoundary(boundary)
	return p
}

func (p *fontProbe) Layout(ctx widget.Context, c geometry.Constraints) geometry.Size {
	if !widget.IsLayoutVerifying() {
		p.measured = widget.TextFontsOf(ctx)
	}
	return c.Constrain(geometry.Sz(40, 20))
}

func (p *fontProbe) Draw(ctx widget.Context, canvas widget.Canvas) {
	p.painted = canvas.(widget.TextFontSetter).TextFonts()
	p.draws++
	_, p.animates = ctx.(widget.AnimationScheduler)
}
func (p *fontProbe) Event(widget.Context, event.Event) bool { return false }
func (p *fontProbe) Children() []widget.Widget              { return nil }

func (p *fontProbe) check(t *testing.T, name string, want widget.TextFonts) {
	t.Helper()
	if p.draws == 0 {
		t.Errorf("%s was not drawn", name)
	}
	if !p.measured.Equal(want) || !p.painted.Equal(want) {
		t.Errorf("%s measured with %+v and painted with %+v, want %+v", name, p.measured, p.painted, want)
	}
}

func TestEveryPathPaintsWithTheFontsItMeasuredWith(t *testing.T) {
	appFonts := widget.TextFonts{Family: "Editor", Fallback: []string{"EditorFallback"}}
	for _, tt := range []struct {
		name string
		draw func(w *Window)
	}{
		{"canvas", func(w *Window) {
			// The root records without its nested boundaries. They are
			// reached on their own when the root is replayed.
			canvas := render.NewCanvas(gg.NewContext(200, 200), 200, 200)
			w.DrawTo(canvas)
			w.DrawTo(canvas)
		}},
		{"compositor", func(w *Window) {
			PaintBoundaryLayersWithContext(w.Root(), nil, w.Context())
		}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			plain, boundary := newFontProbe(false), newFontProbe(true)
			family, fallback, inherited := newFontProbe(true), newFontProbe(false), newFontProbe(true)
			legacy := newFontProbe(false)
			a := New(WithTheme(themeWithFonts("Editor", "EditorFallback")))
			a.SetRoot(primitives.Box(
				plain, boundary, primitives.NewRepaintBoundary(legacy),
				primitives.ThemeScope(themeWithFonts("Scoped"), primitives.Box(
					family,
					primitives.ThemeScope(themeWithFonts("System", "Other"), fallback),
				)),
				primitives.ThemeScope(theme.DefaultDark(), inherited),
			))
			a.Frame()
			tt.draw(a.Window())

			plain.check(t, "plain widget", appFonts)
			boundary.check(t, "boundary", appFonts)
			legacy.check(t, "child of RepaintBoundary", appFonts)
			family.check(t, "boundary in a scope", widget.TextFonts{Family: "Scoped", Fallback: []string{"EditorFallback"}})
			fallback.check(t, "nested scope", widget.TextFonts{Family: "Scoped", Fallback: []string{"Other"}})
			inherited.check(t, "scope without fonts", appFonts)
			if !family.animates {
				t.Error("a scope hides the AnimationScheduler of the window's context")
			}
		})
	}
}

// Two apps in one process, such as an editor and the game it runs, keep their
// own fonts.
func TestAppsHaveTheirOwnFonts(t *testing.T) {
	registerWide(t)
	width := func(th *theme.Theme) float32 {
		label := primitives.Text("Wave")
		a := New(WithTheme(th))
		a.SetRoot(primitives.Box(primitives.HBox(label)))
		a.Frame()
		return label.Bounds().Width()
	}
	editor := width(themeWithFonts("AppWide"))
	game := width(themeWithFonts("System"))
	if want := render.TextWidth(nil, "Wave", 14, true); editor != want {
		t.Errorf("editor label is %v wide, want its family's %v", editor, want)
	}
	if want := render.TextWidth(nil, "Wave", 14, false); game != want {
		t.Errorf("game label is %v wide, want the default font's %v", game, want)
	}
}

func TestSetThemeLaysTextOutInTheNewFonts(t *testing.T) {
	registerWide(t)
	label := primitives.Text("Wave")
	btn := button.New(button.Text("Save all the files"), button.VariantOpt(button.Outlined))
	probe, popup := newFontProbe(true), newFontProbe(true)
	a := New(WithTheme(themeWithFonts("System")))
	a.SetRoot(primitives.Box(primitives.HBox(label, btn), probe))
	a.Frame()
	popup.SetBounds(geometry.NewRect(0, 0, 40, 20))
	a.Window().Context().OverlayManager().PushOverlay(popup, nil)
	a.Frame()
	draw := func() {
		PaintBoundaryLayersWithContext(a.Window().Root(), nil, a.Window().Context())
		PaintOverlayBoundaries(a.Window().OverlayContentWidgets(), a.Window().Context())
	}
	draw()
	labelBefore, buttonBefore := label.Bounds().Width(), btn.Bounds().Width()

	a.SetTheme(themeWithFonts("AppWide", "More"))
	a.Frame()
	draw()
	if got := label.Bounds().Width(); got <= labelBefore {
		t.Errorf("label is still %v wide", got)
	}
	if got := btn.Bounds().Width(); got <= buttonBefore {
		t.Errorf("button is still %v wide", got)
	}
	want := widget.TextFonts{Family: "AppWide", Fallback: []string{"More"}}
	probe.check(t, "boundary", want)
	popup.check(t, "overlay", want)
	popup.painted = widget.TextFonts{}
	popup.InvalidateScene()
	a.Window().DrawOverlays(render.NewCanvas(gg.NewContext(200, 200), 200, 200))
	popup.check(t, "overlay on a canvas", want)

	// The same fonts again leave the layout alone, and so does having no root.
	probe.measured = widget.TextFonts{}
	dark := theme.DefaultDark()
	dark.Typography = themeWithFonts("AppWide", "More").Typography
	a.SetTheme(dark)
	a.Frame()
	if probe.measured.Family != "" {
		t.Error("a theme with the same fonts laid the tree out again")
	}
	empty := New(WithTheme(theme.DefaultLight()))
	empty.SetTheme(themeWithFonts("AppWide"))
}
