package designer

import (
	"image"
	"image/color"
	"math"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/trogonengine/trogon/presentation/ui/drawing/primitives"
	"github.com/trogonengine/trogon/presentation/ui/drawing/textfx"
	"github.com/trogonengine/trogon/presentation/ui/geometry"
	"github.com/trogonengine/trogon/presentation/ui/screen"
	"github.com/trogonengine/trogon/presentation/ui/widget"
)

// previews draws a word in many looks. It makes each when it comes into view
// and keeps it, and only the one that the user is on moves.
type previews struct {
	ed   *Editor
	kept map[string]*preview
	of   string // what the kept ones are made for

	frame time.Time
	spent time.Duration // on new pictures in this frame
}

type preview struct {
	text  *primitives.TextWidget // nil if the look has a mistake
	size  geometry.Size          // of its place
	back  backdrop
	drawn bool
	clock time.Time // of the animation, which rests between its turns
	last  time.Time // when it moved last
}

// picture is where and how a look is drawn.
type picture struct {
	bounds geometry.Rect
	// key names the look and its settings: one of the same key must be the same.
	key   string
	look  func() *screen.Node // nil is the text without one
	short bool                // whether the first letter is enough
	moves bool                // whether an animated look moves
}

const (
	previewFont   = 22 // until the place is known
	previewMargin = 10
	previewRadius = 6
	// previewTime is how long new pictures may take in a frame. The others come
	// with the next ones.
	previewTime = 8 * time.Millisecond
	// previewPose is when letters that move are far from where they begin.
	previewPose = 500 * time.Millisecond
)

// word returns a short text to show looks on: the first word of the text that
// gets them.
func (p *previews) word(text *screen.Node) string {
	if text != nil {
		if v := text.Get("text"); v.Kind == screen.String {
			if all := strings.Fields(v.Text); len(all) > 0 {
				r := []rune(all[0])
				return string(r[:min(len(r), 10)])
			}
		}
	}
	return "Text" //nolint:goconst // the name of a type
}

// begin takes note of what the looks are for, and the word to show them on.
func (p *previews) begin(text *screen.Node, word string) {
	like := &screen.Node{Type: "Text", OneLine: true}
	if text != nil && text.Type == "Text" {
		for _, name := range []string{"style", "font", "bold", "italic", "color"} {
			like.Set(name, text.Get(name))
		}
	}
	if like.Get("bold").Kind == screen.NoValue && like.Get("style").Kind == screen.NoValue {
		like.Set("bold", screen.NameValue("true"))
	}
	like.Set("text", screen.StringValue(word))
	like.Set("size", screen.NumberValue(previewFont))
	// What the file declares can have a name in the look.
	if f := p.ed.file; f != nil {
		for _, it := range f.Root.Items {
			if it.Property {
				like.Items = append([]*screen.Item{{Name: it.Name, Property: true, Value: it.Value}}, like.Items...)
			}
		}
	}
	if of := like.String(); p.kept == nil || of != p.of {
		p.of, p.kept = of, map[string]*preview{}
	}
}

// make builds the text with a look, or without if it is nil.
func (p *previews) make(look *screen.Node, short bool) *preview {
	pre := &preview{}
	f, err := screen.Parse("", p.of)
	if err != nil {
		return pre
	}
	if short {
		for _, r := range f.Root.Get("text").Text {
			f.Root.Set("text", screen.StringValue(string(r)))
			break
		}
	}
	if look != nil {
		f.Root.Insert(0, look.Clone())
	}
	v, err := screen.Build(p.ed.name, f, p.ed.options)
	if err != nil {
		return pre
	}
	for w := v.Root; w != nil; { // the text may stand in a box of its own
		if text, ok := w.(*primitives.TextWidget); ok {
			pre.text, pre.back = text, backdropOf(text.CurrentEffects(), text.Style().Color)
			break
		}
		all := w.Children()
		if len(all) == 0 {
			break
		}
		w = all[0]
	}
	return pre
}

// draw draws a look. It returns whether it needs another frame, and whether the
// look is an animated one, as far as that is known.
func (p *previews) draw(ctx widget.Context, canvas widget.Canvas, pic picture) (again, animated bool) {
	b := pic.bounds
	now := ctx.Now()
	if now != p.frame {
		p.frame, p.spent = now, 0
	}
	e := p.kept[pic.key]
	if e == nil || !e.drawn {
		if p.spent > previewTime {
			canvas.DrawRoundRect(b, p.dark(), previewRadius)
			return true, false
		}
		start := time.Now()
		defer func() { p.spent += time.Since(start) }()
	}
	if e == nil {
		var look *screen.Node
		if pic.look != nil {
			look = pic.look()
		}
		e = p.make(look, pic.short)
		e.clock = now
		p.kept[pic.key] = e
	}
	if e.text != nil && !e.drawn && slices.ContainsFunc(e.text.CurrentEffects(), moves) {
		// Letters that move look like any others at the start. A tiny text below the
		// backdrop starts the clock, so that the first picture is a later one.
		e.text.FontSize(2)
		at := stillContext{Context: ctx, now: e.clock}
		e.text.SetBounds(geometry.FromPointSize(b.Center(), e.text.Layout(at, geometry.Expand())))
		e.text.Draw(at, canvas)
		e.clock = e.clock.Add(previewPose)
	}
	p.drawBack(canvas, b, e.back)
	canvas.PushClip(b) // glows reach far
	defer canvas.PopClip()
	if e.text == nil {
		canvas.DrawText("?", b, rowFont, warn, false, widget.TextAlignCenter)
		return false, false
	}
	still := stillContext{Context: ctx, now: e.clock}
	if e.size != b.Size() {
		e.size = b.Size()
		font, margin := round(b.Height()*.5), float32(previewMargin)
		if pic.short {
			font, margin = round(b.Height()*.62), 2
		}
		e.text.FontSize(font)
		size := e.text.Layout(still, geometry.Expand())
		if room := b.Width() - 2*margin; size.Width > room && room > 0 {
			e.text.FontSize(max(8, font*room/size.Width))
			e.text.Layout(still, geometry.Expand())
		}
	}
	animated = textfx.Animated(e.text.CurrentEffects())
	if pic.moves && animated {
		// It goes on from where it was, also after a rest.
		e.clock = e.clock.Add(max(0, min(now.Sub(e.last), time.Second/10)))
		e.last, still.now = now, e.clock
	}
	size := e.text.Layout(still, geometry.Expand())
	e.text.SetBounds(geometry.NewRect(round(b.Center().X-size.Width/2), round(b.Center().Y-size.Height/2), size.Width, size.Height))
	e.text.Draw(still, canvas)
	e.drawn = true
	return pic.moves && animated, animated
}

func moves(e textfx.Effect) bool {
	_, ok := e.(textfx.Move)
	return ok
}

// backdrop is what a look is drawn on, so that it can be read.
type backdrop uint8

const (
	onDark  backdrop = iota // the color of the screen
	onLight                 // for dark letters and for what is pressed in
	onScene                 // a soft picture, for glass and for shadows
)

// backdropOf chooses what shows the effects best on a text of a color.
func backdropOf(effects []textfx.Effect, text widget.Color) backdrop {
	var shines, casts, solid bool
	var fill []widget.Color // the last one paints over the others
	for _, e := range effects {
		switch e := e.(type) {
		case textfx.Glow:
			shines = shines || !e.Inner
		case textfx.Flame, textfx.Lightning:
			shines = true
		case textfx.Shadow:
			casts = casts || !e.Inner
		case textfx.Bevel, textfx.Extrude, textfx.Outline:
			solid = true
		case textfx.Fill:
			fill = e.Paint.Colors
		}
	}
	if shines {
		return onDark
	}
	if len(fill) > 0 {
		light, alpha := float32(0), float32(0)
		for _, c := range fill {
			light, alpha = light+brightness(c)/float32(len(fill)), max(alpha, c.A)
		}
		switch {
		case alpha > 0 && light < .25:
			return onLight
		case alpha <= .6:
			return onScene
		}
		return onDark
	}
	switch {
	case solid:
		return onDark
	case casts:
		return onScene
	case text.A > 0 && brightness(text) < .3:
		return onLight
	}
	return onDark
}

func brightness(c widget.Color) float32 { return .3*c.R + .59*c.G + .11*c.B }

func (p *previews) dark() widget.Color {
	if c, ok := p.ed.options.Look.Colors["background"]; ok && brightness(c) < .3 {
		return c
	}
	return widget.Hex(0x1B1D22)
}

func (p *previews) drawBack(canvas widget.Canvas, b geometry.Rect, back backdrop) {
	switch back {
	case onDark:
		canvas.DrawRoundRect(b, p.dark(), previewRadius)
	case onLight:
		canvas.DrawRoundRect(b, widget.Hex(0xD9D6CF), previewRadius)
	case onScene:
		if x, ok := canvas.(widget.ScaledImageDrawer); ok {
			x.DrawScaledImage(scene(b.Size()), b.Min, sceneScale)
		} else {
			canvas.DrawRoundRect(b, widget.Hex(0x5E7FA8), previewRadius)
		}
	}
}

const sceneScale = 2 // pixels per point

var scenes sync.Map // of geometry.Size to *image.RGBA

// scene returns a soft picture with round corners: sky, sea and a low sun. The
// places for it have few sizes, so that all are kept.
func scene(size geometry.Size) *image.RGBA {
	if img, ok := scenes.Load(size); ok {
		return img.(*image.RGBA)
	}
	w, h := int(size.Width*sceneScale+.5), int(size.Height*sceneScale+.5)
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	blob := func(x, y, cx, cy, r float64) float32 {
		d := math.Hypot(x-cx, y-cy) / r
		return float32(math.Exp(-d * d))
	}
	const radius = previewRadius * sceneScale
	for y := range h {
		for x := range w {
			fx, fy := float64(x)/float64(w)*2, float64(y)/float64(h)
			c := widget.Hex(0x3E5C9A).Lerp(widget.Hex(0xC77F9B), float32(fy))
			c = c.Lerp(widget.Hex(0xF2B278), blob(fx, fy, 1.55, .35, .5))
			c = c.Lerp(widget.Hex(0x2F8F8B), .9*blob(fx, fy, .35, .95, .55))
			c = c.Lerp(widget.Hex(0x5A3F8C), .7*blob(fx, fy, 1.15, 1.05, .4))
			// How far the pixel is outside the corner.
			px, py := float64(x)+.5, float64(y)+.5
			dx, dy := max(radius-px, px-float64(w)+radius, 0), max(radius-py, py-float64(h)+radius, 0)
			a := min(1, max(0, radius+.5-math.Hypot(dx, dy)))
			r, g, b, _ := c.RGBA8()
			img.Set(x, y, color.NRGBA{R: r, G: g, B: b, A: uint8(a*255 + .5)})
		}
	}
	scenes.Store(size, img)
	return img
}

func round(v float32) float32 { return float32(int(v + .5)) }

// stillContext is a context at a time of its own, in which nothing asks for
// another frame.
type stillContext struct {
	widget.Context
	now time.Time
}

func (c stillContext) Now() time.Time { return c.now }

func (stillContext) InvalidateRect(geometry.Rect) {}

// Value passes on settings such as those of texts.
func (c stillContext) Value(key any) any {
	if v, ok := c.Context.(widget.ValueProvider); ok {
		return v.Value(key)
	}
	return nil
}

// TextFonts passes on the fonts of the window.
func (c stillContext) TextFonts() widget.TextFonts { return widget.TextFontsOf(c.Context) }

var (
	_ widget.ValueProvider    = stillContext{}
	_ widget.TextFontProvider = stillContext{}
)
