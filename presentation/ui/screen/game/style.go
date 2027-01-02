package game

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"reflect"
	"slices"
	"strings"

	"github.com/trogonengine/trogon/presentation/ui/drawing/glass"
	"github.com/trogonengine/trogon/presentation/ui/screen"
	"github.com/trogonengine/trogon/presentation/ui/state"
	"github.com/trogonengine/trogon/presentation/ui/theme/material3"
	"github.com/trogonengine/trogon/presentation/ui/widget"
)

// StyleExt is the end of the names of style files.
const StyleExt = ".style"

// Style is how all screens of a game look, in a few colors. Start from one of
// this package, change it, and give it to [Options.Styles] or [UI.AddStyle]:
//
//	s := game.Prism()
//	s.Title, s.Focus, s.Corner = "Sunset", glass.Hex(0xFF8FB8), 12
//	s.Glass.Blur = 2
//	s.Custom = func(l *screen.Look, p game.Skin) { l.Button = shout{game.ButtonPainter{Skin: p}} }
//
// Every call returns a new one, so changes stay in it. Players and mods can
// write what is different into a file "name.style" in the folder of the
// screens instead:
//
//	{
//	  "base": "glass",
//	  "focus": "#7cf5d0",
//	  "corner": 14,
//	  "glass": { "blur": 2, "dispersion": 0.8 }
//	}
//
// [Style.Look] makes the colors, box styles and painters of it.
type Style struct {
	// Title is the name that the player sees.
	Title string `json:"title"`
	// Ground is the color of plates and panels, or what shows of them where
	// their glass does not. Raised stands on it.
	Ground glass.Color `json:"ground"`
	Raised glass.Color `json:"raised"`
	// Ink is the color of texts, and of what is full.
	Ink glass.Color `json:"ink"`
	// Focus shows where the focus is. Nothing else should have this color.
	Focus glass.Color `json:"focus"`
	// Low is for what runs out, and Good for what went well.
	Low  glass.Color `json:"low"`
	Good glass.Color `json:"good"`
	// Plate is how opaque small parts are that stand over the game, from 0 to
	// 1, unless they are glass.
	Plate float32 `json:"plate"`
	// Corner is the radius of the corners in points. Buttons are round at
	// both ends if it is large.
	Corner float32 `json:"corner"`
	// Edge is the color of the line around plates and panels, and EdgeWidth
	// its width in points. 0 is no line.
	Edge      glass.Color `json:"edge"`
	EdgeWidth float32     `json:"edgeWidth"`
	// Font is the family of all texts. "" is the default.
	Font string `json:"font,omitempty"`
	// Glass is what plates and panels are made of. nil is a plain color.
	Glass *glass.Material `json:"glass,omitempty"`
	// Custom changes what the fields above cannot, after they have made the
	// look: painters of controls, box styles, also new ones, and the
	// materials of single ones.
	Custom func(l *screen.Look, p Skin) `json:"-"`
}

const trogon = "trogon"

// Validate returns what is wrong with the style, such as in a file.
func (s Style) Validate() error {
	var errs []error
	if !(s.Plate >= 0 && s.Plate <= 1) {
		errs = append(errs, fmt.Errorf("plate is from 0 to 1, not %v", s.Plate))
	}
	if !(s.Corner >= 0 && s.Corner <= 100) {
		errs = append(errs, fmt.Errorf("corner is from 0 to 100, not %v", s.Corner))
	}
	if !(s.EdgeWidth >= 0 && s.EdgeWidth <= 10) {
		errs = append(errs, fmt.Errorf("edgeWidth is from 0 to 10, not %v", s.EdgeWidth))
	}
	if s.Glass != nil {
		errs = append(errs, s.Glass.Validate())
	}
	return errors.Join(errs...)
}

// clone returns a style that shares no glass with s.
func (s Style) clone() Style {
	if s.Glass != nil {
		m := *s.Glass
		s.Glass = &m
	}
	return s
}

// LoadStyles returns the [Styles] and those of the files in a folder. A file
// has what is different from its "base", which is another style and "trogon"
// by default. One with the name of a style of this package replaces it. Files
// with mistakes are left out, and the error has them all.
func LoadStyles(files fs.FS) (map[string]Style, error) {
	return loadStyles(files, nil)
}

// loadStyles has more styles that files can have as their base.
func loadStyles(files fs.FS, more map[string]Style) (map[string]Style, error) {
	l := styleLoader{files: files, done: Styles(), own: Styles(), busy: map[string]bool{}}
	maps.Copy(l.done, more)
	maps.Copy(l.own, more)
	if files == nil {
		return l.done, nil
	}
	names, err := fs.Glob(files, "*"+StyleExt)
	errs := []error{err}
	for _, name := range names {
		_, err := l.load(strings.TrimSuffix(name, StyleExt))
		errs = append(errs, err)
	}
	return l.done, errors.Join(errs...)
}

type styleLoader struct {
	files     fs.FS
	own, done map[string]Style
	busy      map[string]bool // true while it is read, and false afterwards
}

func (l *styleLoader) load(name string) (Style, error) {
	file := name + StyleExt
	reading, seen := l.busy[name]
	data, err := fs.ReadFile(l.files, file)
	s, known := l.done[name]
	switch {
	case reading:
		// It may change the style of this package that it replaces.
		if s, ok := l.own[name]; ok {
			return s, nil
		}
		return s, fmt.Errorf("%s: it is its own base", file)
	case seen || errors.Is(err, fs.ErrNotExist):
		if !known {
			return s, fmt.Errorf("there is no style %q, or it has mistakes", name)
		}
		return s, nil
	case err != nil:
		return s, err
	}
	l.busy[name] = true
	defer func() { l.busy[name] = false }()
	s, err = l.parse(name, data)
	if err != nil {
		return s, fmt.Errorf("%s: %w", file, err)
	}
	l.done[name] = s
	return s, nil
}

func (l *styleLoader) parse(name string, data []byte) (Style, error) {
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(data, &fields); err != nil {
		return Style{}, err
	}
	base := trogon
	if raw, ok := fields["base"]; ok {
		if err := json.Unmarshal(raw, &base); err != nil {
			return Style{}, err
		}
		delete(fields, "base")
	}
	s, err := l.load(base)
	if err != nil {
		return s, err
	}
	s = s.clone()
	s.Title = strings.ToUpper(name[:1]) + name[1:]
	if raw, ok := fields["glass"]; ok && s.Glass == nil && string(raw) != "null" {
		m := glass.Regular()
		s.Glass = &m
	}
	rest, err := json.Marshal(fields)
	if err != nil {
		return s, err
	}
	d := json.NewDecoder(bytes.NewReader(rest))
	d.DisallowUnknownFields() // a typo
	if err := d.Decode(&s); err != nil {
		return s, err
	}
	return s, s.Validate()
}

// Skin is a [Style] as painters use it. Those of this package have one, so a
// painter that has one of them in it changes only what it wants to:
//
//	type shout struct{ game.ButtonPainter }
//
//	func (p shout) PaintButton(c widget.Canvas, s button.PaintState) {
//		s.Text = strings.ToUpper(s.Text)
//		p.ButtonPainter.PaintButton(c, s)
//	}
type Skin struct {
	Ground, Raised, Ink, Focus, Low, Good, Edge widget.Color

	Plate, Corner, EdgeWidth float32
	// Glassy is whether plates and panels are glass.
	Glassy bool
}

// Skin returns the style for painters.
func (s Style) Skin() Skin {
	return Skin{
		Ground: rgba(s.Ground), Raised: rgba(s.Raised), Ink: rgba(s.Ink), Focus: rgba(s.Focus), Low: rgba(s.Low), Good: rgba(s.Good),
		Edge: rgba(s.Edge), EdgeWidth: s.EdgeWidth, Plate: s.Plate, Corner: s.Corner, Glassy: s.Glass != nil,
	}
}

// small is the radius of the corners of small parts.
func (p Skin) small() float32 { return min(p.Corner/2, 6) }

func rgba(c glass.Color) widget.Color { return widget.RGBA8(c.R, c.G, c.B, c.A) }

// On returns the color of a text on c: the ground or the ink.
func (p Skin) On(c widget.Color) widget.Color {
	l := brightness(c)
	if abs(brightness(p.Ground)-l) >= abs(brightness(p.Ink)-l) {
		return p.Ground
	}
	return p.Ink
}

func abs(v float32) float32 { return max(v, -v) }

func brightness(c widget.Color) float32 { return .3*c.R + .59*c.G + .11*c.B }

// Look returns the colors, styles and painters for screen files. Change what
// the style has no field for, and give it to [Options.Look].
func (s Style) Look() *screen.Look {
	p := s.Skin()
	ground, raised, ink, focus, low, good := p.Ground, p.Raised, p.Ink, p.Focus, p.Low, p.Good
	t := material3.NewDark(focus)
	c := &t.Colors
	c.Primary, c.OnPrimary, c.PrimaryContainer, c.OnPrimaryContainer = focus, p.On(focus), raised, ink
	c.Secondary, c.OnSecondary, c.SecondaryContainer, c.OnSecondaryContainer = ink, p.On(ink), raised, ink
	c.Tertiary, c.OnTertiary = good, p.On(good)
	c.Error, c.OnError = low, p.On(low)
	c.Background, c.OnBackground, c.Surface, c.OnSurface = ground, ink, ground, ink
	c.SurfaceVariant, c.OnSurfaceVariant = raised, ink.WithAlpha(.75)
	c.SurfaceContainerLowest, c.SurfaceContainerLow, c.SurfaceContainer = ground, ground, ground
	c.SurfaceContainerHigh, c.SurfaceContainerHighest = raised, raised
	c.Outline, c.OutlineVariant = ink.WithAlpha(.4), ink.WithAlpha(.16)

	l := screen.MaterialLook(t)
	l.Colors["success"] = good
	l.Colors["halo"] = ground.WithAlpha(.63)
	text := func(size float32, bold bool) screen.TextStyle {
		return screen.TextStyle{Size: size, Bold: bold, Color: ink, Font: s.Font}
	}
	l.Text = map[string]screen.TextStyle{
		"display": text(44, true), "heading": text(30, true), "title": text(24, true),
		"body": text(16, false), "label": text(15, true), "small": text(12, false),
	}
	l.Box["panel"] = screen.BoxStyle{Background: ground.WithAlpha(.98), Radius: s.Corner, Padding: 24, Gap: 12, Glass: s.Glass}
	l.Box["card"] = screen.BoxStyle{Background: ink.WithAlpha(.07), Radius: s.Corner, Padding: 12, Gap: 8}
	l.Box["plate"] = screen.BoxStyle{Background: ground.WithAlpha(s.Plate), Radius: s.Corner, Glass: s.Glass}
	l.Box["scrim"] = screen.BoxStyle{Background: ground.WithAlpha(.6)}
	l.Box["side"] = screen.BoxStyle{Background: ground.WithAlpha(.92)}
	l.Box["aside"] = screen.BoxStyle{}
	l.Box["key"] = screen.BoxStyle{Background: ink, Radius: max(0, s.Corner-1)}
	if p.Glassy { // it floats, and the game shows through
		l.Box["scrim"] = screen.BoxStyle{Background: ground.WithAlpha(.2)}
		l.Box["side"] = screen.BoxStyle{Background: ground.WithAlpha(.92), Radius: s.Corner + 10, Padding: 14, Glass: s.Glass}
		l.Box["aside"] = screen.BoxStyle{Padding: 20}
		l.Box["card"] = screen.BoxStyle{Background: ground.WithAlpha(.24), Radius: s.Corner, Padding: 12, Gap: 8}
	}
	if s.EdgeWidth > 0 {
		for _, name := range []string{"panel", "plate", "side"} {
			b := l.Box[name]
			b.BorderWidth, b.BorderColor = p.EdgeWidth, p.Edge
			l.Box[name] = b
		}
	}
	l.Button, l.Checkbox, l.Gauge, l.Radio, l.Slider = ButtonPainter{Skin: p}, CheckboxPainter{Skin: p}, GaugePainter{Skin: p}, RadioPainter{Skin: p}, SliderPainter{Skin: p}
	l.ListView, l.GridView = listPainter{choicePainter{p}}, gridPainter{choicePainter{p}}
	l.TextField, l.Dropdown = TextFieldPainter{Skin: p}, DropdownPainter{Skin: p}
	plain := *t // what shows a value has no focus
	plain.Colors.Primary = ink
	if p.Glassy {
		plain.Colors.SurfaceVariant = ink.WithAlpha(.22)
	}
	l.ProgressBar = material3.ProgressBarPainter{Theme: &plain}
	if s.Custom != nil {
		s.Custom(l, p)
	}
	return l
}

// Look is how screens look in a game that chooses nothing: the style
// "trogon", with cream on dark plates that can be read over any scene, and
// amber for what has the focus, which is easy to find from a sofa.
func Look() *screen.Look { return Trogon().Look() }

// complete returns a look that has all styles and colors of the forms.
func complete(l *screen.Look) *screen.Look {
	if l == nil {
		return nil
	}
	c, d := *l, screen.DefaultLook()
	c.Box, c.Colors, c.Text = d.Box, d.Colors, d.Text
	maps.Copy(c.Box, l.Box)
	maps.Copy(c.Colors, l.Colors)
	maps.Copy(c.Text, l.Text)
	return &c
}

// Styles returns the names for [UI.SetStyle], "trogon" first: those of this
// package, those of the files "*.style" of the game, and those of
// [Options.Styles] and [UI.AddStyle].
func (u *UI) Styles() []string {
	names := slices.DeleteFunc(slices.Sorted(maps.Keys(u.styles)), func(s string) bool { return s == trogon })
	return append([]string{trogon}, names...)
}

// Style returns the name of the style, to save it with the other settings of
// the player. It is "" in a game with [Options.Look].
func (u *UI) Style() string { return u.style }

// StyleOf returns a style by its name.
func (u *UI) StyleOf(name string) (Style, bool) {
	s, ok := u.styles[name]
	return s.clone(), ok
}

// SetStyle changes how all screens look, also those that are open. The action
// "style.glass" does the same, and so on.
func (u *UI) SetStyle(name string) error {
	s, ok := u.styles[name]
	if !ok {
		return fmt.Errorf("game: there is no style %q", name)
	}
	if name != u.style {
		u.useStyle(name, &s)
	}
	return nil
}

func (u *UI) useStyle(name string, s *Style) {
	u.style, u.styleNow, u.o.Look, u.restyle, u.stale = name, *s, s.Look(), true, true
	u.glassy.Set(s.Glass != nil)
	if u.styleTitle.Get() != s.Title {
		u.styleTitle.Set(s.Title)
	}
}

// AddStyle adds a style, or replaces the one with this name, such as from an
// editor for players or a mod. If it is the style of the screens, they change.
func (u *UI) AddStyle(name string, s Style) error {
	if err := s.Validate(); err != nil {
		return fmt.Errorf("game: style %q: %w", name, err)
	}
	if s.Title == "" {
		s.Title = name
	}
	u.added[name] = s.clone()
	if name == u.style && s.Custom != nil {
		u.styleNow = Style{} // it may have the same code, but other values
	}
	u.setStyles()
	return nil
}

// setStyles reads the files of styles, and shows what is new.
func (u *UI) setStyles() {
	u.styles, u.styleErr = loadStyles(u.o.Files, u.added)
	maps.Copy(u.styles, u.added)
	titles := make([]string, 0, len(u.styles))
	for _, name := range u.Styles() {
		titles = append(titles, u.styles[name].Title)
	}
	if !slices.Equal(titles, u.styleTitles.Get()) {
		u.styleTitles.Set(titles)
	}
	if s, ok := u.styles[u.style]; ok && !s.equal(&u.styleNow) {
		u.useStyle(u.style, &s)
	}
}

// equal reports whether two styles are the same. For Custom this is the same
// code, as Go cannot compare more.
func (s *Style) equal(o *Style) bool {
	a, b := *s, *o
	if reflect.ValueOf(a.Custom).Pointer() != reflect.ValueOf(b.Custom).Pointer() {
		return false
	}
	a.Custom, b.Custom = nil, nil
	return reflect.DeepEqual(a, b)
}

// Glass returns what the player has changed about all glass.
func (u *UI) Glass() glass.Adjust { return u.adjust }

// SetGlass changes all glass, such as from a save or an options menu. The
// values "glass.blur", "glass.refraction", "glass.dispersion", "glass.tint"
// and "glass.solid" do it too. It makes no screen anew.
func (u *UI) SetGlass(a glass.Adjust) error {
	if err := a.Validate(); err != nil {
		return err
	}
	if a == u.adjust {
		return nil
	}
	u.adjust, u.stale = a, true
	for i, v := range u.glassParts(&a) {
		if s := u.glassValues[i]; float32(s.Get()) != *v {
			s.Set(float64(*v))
		}
	}
	if u.glassSolid.Get() != a.Solid {
		u.glassSolid.Set(a.Solid)
	}
	return nil
}

func (*UI) glassParts(a *glass.Adjust) [4]*float32 {
	return [4]*float32{&a.Blur, &a.Refraction, &a.Dispersion, &a.Tint}
}

// startStyles prepares the styles of a new UI.
func (u *UI) startStyles() {
	u.added, u.adjust = map[string]Style{}, glass.AsDesigned()
	u.styleTitle, u.styleTitles, u.glassy = state.NewSignal(""), state.NewSignal[[]string](nil), state.NewSignal(false)
	u.glassSolid = state.NewSignal(false)
	for i := range u.glassValues {
		s := state.NewSignal(1.0)
		s.SubscribeForever(func(v float64) {
			a := u.adjust
			*u.glassParts(&a)[i] = float32(min(max(v, 0), 2))
			_ = u.SetGlass(a) // one that is no number changes nothing
		})
		u.glassValues[i] = s
	}
	u.glassSolid.SubscribeForever(func(on bool) {
		a := u.adjust
		a.Solid = on
		_ = u.SetGlass(a)
	})
	u.styleTitle.SubscribeForever(func(title string) {
		for name, s := range u.styles {
			if s.Title == title && u.styleNow.Title != title {
				_ = u.SetStyle(name)
			}
		}
	})
	var errs []error
	for name, s := range u.o.Styles {
		if err := s.Validate(); err != nil {
			errs = append(errs, fmt.Errorf("game: style %q: %w", name, err))
			continue
		}
		if s.Title == "" {
			s.Title = name
		}
		u.added[name] = s.clone()
	}
	u.setStyles()
	if u.o.Style != "" {
		if err := u.SetStyle(u.o.Style); err != nil {
			errs = append(errs, err)
			_ = u.SetStyle(trogon)
		}
	}
	u.restyle = false // there are no screens yet
	u.optionErr = errors.Join(errs...)
}
