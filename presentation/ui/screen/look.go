package screen

import (
	"github.com/trogonengine/trogon/presentation/ui/core/button"
	"github.com/trogonengine/trogon/presentation/ui/core/checkbox"
	"github.com/trogonengine/trogon/presentation/ui/core/crosshair"
	"github.com/trogonengine/trogon/presentation/ui/core/dropdown"
	"github.com/trogonengine/trogon/presentation/ui/core/gauge"
	"github.com/trogonengine/trogon/presentation/ui/core/gridview"
	"github.com/trogonengine/trogon/presentation/ui/core/listview"
	"github.com/trogonengine/trogon/presentation/ui/core/progressbar"
	"github.com/trogonengine/trogon/presentation/ui/core/radio"
	"github.com/trogonengine/trogon/presentation/ui/core/scrollview"
	"github.com/trogonengine/trogon/presentation/ui/core/slider"
	"github.com/trogonengine/trogon/presentation/ui/core/textfield"
	"github.com/trogonengine/trogon/presentation/ui/drawing/glass"
	"github.com/trogonengine/trogon/presentation/ui/geometry"
	"github.com/trogonengine/trogon/presentation/ui/theme"
	"github.com/trogonengine/trogon/presentation/ui/theme/material3"
	"github.com/trogonengine/trogon/presentation/ui/widget"
)

// Look is how the widgets of a screen are drawn. Screen files name colors
// and styles, and the look says what they are, so that the same file fits
// another theme.
type Look struct {
	Colors map[string]widget.Color
	Text   map[string]TextStyle // "style" of a Text; one without has "body"
	Box    map[string]BoxStyle  // "style" of a Column, Row, Stack or Grid

	// Painters of the controls. Nil uses the widget's own.
	Button      button.Painter
	Checkbox    checkbox.Painter
	Crosshair   crosshair.Painter
	Dropdown    dropdown.Painter
	Gauge       gauge.Painter
	GridView    gridview.Painter
	ListView    listview.Painter
	ProgressBar progressbar.Painter
	Radio       radio.Painter
	ScrollView  scrollview.Painter
	Slider      slider.Painter
	TextField   textfield.Painter
}

// TextStyle is a named text style. Zero fields leave the widget's default.
type TextStyle struct {
	Size       float32
	Bold       bool
	Italic     bool
	Font       string
	LineHeight float32
	Color      widget.Color // transparent is the theme's text color
}

// BoxStyle is a named container style. The file's own padding, gap and
// colors win over it.
type BoxStyle struct {
	Background  widget.Color
	Radius      float32
	BorderWidth float32
	BorderColor widget.Color
	Shadow      int // 0 to 5
	Padding     float32
	Gap         float32
	// Glass makes a pane of glass of the container. Background is what shows
	// where there is nothing behind it. A file that sets a background has that
	// instead of the glass.
	Glass *glass.Material
	// Paint draws on top of Background or Glass, below what is in the
	// container. A file that sets a background has that instead.
	Paint func(canvas widget.Canvas, bounds geometry.Rect)
}

// Color returns the color that a value stands for: a "#rrggbb" or the name
// of a color.
func (l *Look) Color(v Value) (widget.Color, bool) {
	if v.Kind == String {
		return parseColor(v.Text)
	}
	c, ok := l.Colors[v.Text]
	return c, ok
}

// ThemeLook takes the colors, text styles and panel styles of a theme.
// Set the painters of the same theme to match them, for example
// look.Button = material3.ButtonPainter{Theme: m3}.
func ThemeLook(t *theme.Theme) *Look {
	c, y := &t.Colors, &t.Typography
	text := func(s theme.TextStyle) TextStyle {
		return TextStyle{Color: c.OnSurface, Size: s.Size, Bold: s.Weight >= theme.FontWeightSemiBold, Italic: s.Style == theme.FontStyleItalic}
	}
	return &Look{
		Colors: map[string]widget.Color{
			"primary": c.Primary, "secondary": c.Secondary, "background": c.Background, "surface": c.Surface,
			"surfaceVariant": c.SurfaceVariant, "error": c.Error, "warning": c.Warning, "success": c.Success,
			"info": c.Info, "onPrimary": c.OnPrimary, "onSecondary": c.OnSecondary, "onSurface": c.OnSurface,
			"onError": c.OnError, "divider": c.Divider, "outline": c.Outline, //nolint:goconst // names of colors
			"halo": c.Background.WithAlpha(.63), // around a text that stands on a picture
		},
		Text: map[string]TextStyle{
			"display": text(y.DisplaySmall), "heading": text(y.HeadlineSmall), "title": text(y.TitleLarge),
			bodyStyle: text(y.BodyMedium), "label": text(y.LabelLarge), "small": text(y.BodySmall), //nolint:goconst // a table
		},
		Box: map[string]BoxStyle{
			"panel": {Background: c.Surface, Radius: t.Radii.L, Padding: 16, Gap: 12, Shadow: 2},
			"card":  {Background: c.SurfaceVariant, Radius: t.Radii.M, Padding: 12, Gap: 8},
			"frame": {BorderWidth: 1, BorderColor: c.Outline, Radius: t.Radii.M, Padding: 12, Gap: 8},

			// What stands over a game: a small part, what darkens it, a panel at
			// the side with the space around that, and the key in a prompt.
			"plate": {Background: c.Surface.WithAlpha(.78), Radius: t.Radii.M},
			"scrim": {Background: c.Background.WithAlpha(.6)},
			"side":  {Background: c.Surface.WithAlpha(.92)},
			"aside": {},
			"key":   {Background: c.OnSurface, Radius: t.Radii.S},
		},
	}
}

// MaterialLook is the look of a Material 3 theme, with its painters.
func MaterialLook(t *material3.Theme) *Look {
	l := ThemeLook(t.AsTheme())
	l.Button = material3.ButtonPainter{Theme: t}
	l.Checkbox = material3.CheckboxPainter{Theme: t}
	l.Dropdown = material3.DropdownPainter{Theme: t}
	l.ListView = material3.ListViewPainter{Theme: t}
	l.GridView = material3.GridViewPainter{Theme: t}
	l.ProgressBar = material3.ProgressBarPainter{Theme: t}
	l.Radio = material3.RadioPainter{Theme: t}
	l.ScrollView = material3.ScrollbarPainter{Theme: t}
	l.Slider = material3.SliderPainter{Theme: t}
	l.TextField = material3.TextFieldPainter{Theme: t}
	return l
}

// DefaultLook is what screens without a look have: dark Material 3.
func DefaultLook() *Look { return MaterialLook(material3.NewDark(widget.Hex(0x6750A4))) }
