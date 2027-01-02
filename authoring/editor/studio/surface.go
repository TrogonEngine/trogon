package studio

import (
	"image"
	"image/draw"
	"math"
	"slices"

	"github.com/trogonengine/trogon/authoring/editor/ui"
	"github.com/trogonengine/trogon/presentation/ui/geometry"
	"github.com/trogonengine/trogon/presentation/ui/input/event"
	"github.com/trogonengine/trogon/presentation/ui/style"
	"github.com/trogonengine/trogon/presentation/ui/widget"
)

// target is what the painter draws on, in pixels: the CPU layer (raster), or
// the operations that the window's canvas replays (recorder).
type target interface {
	fill(r image.Rectangle, c uint32)
	// box draws a box in a style given in pixels.
	box(r image.Rectangle, s style.Style)
	icon(name string, at image.Point, size int, c uint32)
	// text draws a line whose baseline starts at at.
	text(at image.Point, k labelKey)
	// image shows img, which no other image of the paint covers. version
	// changes with its pixels. A second call replaces the first one's.
	image(r image.Rectangle, img *image.RGBA, version int)
	// picture draws a small img at its size with its top left at at, over
	// what is under it, such as an asset preview. A paint may show many.
	picture(at image.Point, img *image.RGBA)
}

// raster paints the layer that window.Plugin.DrawOverlay uploads, with the
// CPU.
type raster struct {
	layer  *image.RGBA
	labels *labels
}

func (s raster) fill(r image.Rectangle, c uint32) {
	draw.Draw(s.layer, r, image.NewUniform(rgba(c)), image.Point{}, draw.Src)
}

func (s raster) box(r image.Rectangle, look style.Style) {
	_ = style.Draw(s.layer, r, s.layer.Rect, look, nil) // fails only for a missing material
}

func (s raster) icon(name string, at image.Point, size int, c uint32) {
	ui.DrawIcon(s.layer, name, at, size, c)
}

func (s raster) text(at image.Point, k labelKey) {
	v := s.labels.get(k)
	draw.Draw(s.layer, v.img.Rect.Add(at.Sub(image.Pt(1, int(v.ascent)))), v.img, image.Point{}, draw.Over)
}

func (s raster) image(r image.Rectangle, img *image.RGBA, _ int) {
	draw.Draw(s.layer, r, img, img.Rect.Min, draw.Src)
}

func (s raster) picture(at image.Point, img *image.RGBA) {
	draw.Draw(s.layer, image.Rectangle{Min: at, Max: at.Add(img.Rect.Size())}, img, img.Rect.Min, draw.Over)
}

// op is one recorded drawing operation.
type op struct {
	kind opKind
	r    image.Rectangle // an icon's and a text's starts at their point
	c    uint32
	look style.Style
	name string // of an icon
	text labelKey
	img  *image.RGBA
	ver  int
}

type opKind uint8

const (
	opFill opKind = iota
	opBox
	opIcon
	opText
	opImage
	opPicture
)

// recorder keeps the operations of a paint for a canvas to replay.
type recorder struct{ ops []op }

func (s *recorder) fill(r image.Rectangle, c uint32) {
	s.ops = append(s.ops, op{kind: opFill, r: r, c: c})
}

func (s *recorder) box(r image.Rectangle, look style.Style) {
	s.ops = append(s.ops, op{kind: opBox, r: r, look: look})
}

func (s *recorder) icon(name string, at image.Point, size int, c uint32) {
	s.ops = append(s.ops, op{kind: opIcon, r: image.Rectangle{Min: at, Max: at.Add(image.Pt(size, size))}, name: name, c: c})
}

func (s *recorder) text(at image.Point, k labelKey) {
	s.ops = append(s.ops, op{kind: opText, r: image.Rectangle{Min: at, Max: at}, text: k})
}

func (s *recorder) image(r image.Rectangle, img *image.RGBA, version int) {
	o := op{kind: opImage, r: r, img: img, ver: version}
	if i := slices.IndexFunc(s.ops, isImage); i >= 0 {
		s.ops[i] = o
		return
	}
	s.ops = append(s.ops, o)
}

func (s *recorder) picture(at image.Point, img *image.RGBA) {
	s.ops = append(s.ops, op{kind: opPicture, r: img.Rect.Add(at.Sub(img.Rect.Min)), img: img})
}

func isImage(o op) bool { return o.kind == opImage }

// spriteKey names a picture of a box or an icon.
type spriteKey struct {
	size image.Point
	look style.Style
	name string
	c    uint32
}

// sprites are the boxes and icons that a canvas has no operations for, such
// as gradients and soft shadows. They look as on the CPU layer. Like labels,
// they are kept while consecutive replays show them.
type sprites struct{ old, live map[spriteKey]*image.RGBA }

func (s *sprites) begin() {
	s.old, s.live = s.live, make(map[spriteKey]*image.RGBA, len(s.live))
}

func (s *sprites) get(k spriteKey, size image.Point, paint func(*image.RGBA)) *image.RGBA {
	img, ok := s.live[k]
	if !ok {
		if img, ok = s.old[k]; !ok {
			img = image.NewRGBA(image.Rectangle{Max: size})
			paint(img)
		}
		s.live[k] = img
	}
	return img
}

// reach is how far the shadows of a style go past its box.
func reach(s style.Style) int {
	n := 0.0
	for _, d := range []style.Shadow{s.Shadow, s.Ambient} {
		if d.Color.A > 0 {
			n = max(n, d.Blur*1.5+d.Spread+math.Abs(float64(d.Offset.X)), d.Blur*1.5+d.Spread+math.Abs(float64(d.Offset.Y)))
		}
	}
	return int(math.Ceil(n))
}

// plain reports whether a box is one colour without a border.
func plain(s style.Style) bool {
	return s.Fill.Top == s.Fill.Bottom && s.Fill.Top.A == 255 && s.Fill.Material == "" &&
		s.Border.Width == 0 && s.Shadow.Color.A == 0 && s.Ambient.Color.A == 0 && s.Inset.Color.A == 0
}

// replay draws ops on a canvas whose points are pixels.
func (s *sprites) replay(canvas widget.Canvas, ops []op) {
	s.begin()
	// The GPU draws the images of a scene over its shapes, whatever their
	// order. So what lies on an image has to be one too.
	var images []image.Rectangle
	draw := func(img *image.RGBA, at image.Point) {
		canvas.DrawImage(img, point(at))
		images = append(images, img.Rect.Add(at))
	}
	for _, o := range ops {
		covers := slices.ContainsFunc(images, o.r.Overlaps)
		switch o.kind {
		case opFill:
			switch {
			case o.r.Empty():
			case covers:
				size := o.r.Size()
				draw(s.get(spriteKey{size: size, c: o.c}, size, func(img *image.RGBA) {
					raster{layer: img}.fill(img.Rect, o.c)
				}), o.r.Min)
			default:
				canvas.DrawRect(rect(o.r), widget.Hex(o.c))
			}
		case opBox:
			if o.r.Empty() {
				continue
			}
			if plain(o.look) && !covers {
				c := o.look.Fill.Top
				canvas.DrawRoundRect(rect(o.r), widget.Hex(uint32(c.R)<<16|uint32(c.G)<<8|uint32(c.B)), float32(o.look.Radius))
				continue
			}
			m := reach(o.look)
			size := o.r.Size().Add(image.Pt(2*m, 2*m))
			img := s.get(spriteKey{size: size, look: o.look}, size, func(img *image.RGBA) {
				_ = style.Draw(img, img.Rect.Inset(m), img.Rect, o.look, nil)
			})
			draw(img, o.r.Min.Sub(image.Pt(m, m)))
		case opIcon:
			// An icon may be wider than high.
			n := o.r.Dy()
			size := image.Pt(2*n, 2*n)
			img := s.get(spriteKey{size: size, name: o.name, c: o.c}, size, func(img *image.RGBA) {
				ui.DrawIcon(img, o.name, image.Pt(n, n), n, o.c)
			})
			draw(img, o.r.Min.Sub(image.Pt(n, n)))
		case opPicture:
			draw(o.img, o.r.Min)
		case opText:
			// The canvas centres the line box of Inter, whose ascent and
			// descent these are, in the bounds.
			const ascent, descent = .96875, .2412
			k := o.text
			px := float32(k.size)
			b := geometry.NewRect(float32(o.r.Min.X), float32(o.r.Min.Y)-ascent*px, float32(len(k.text)+1)*2*px, (ascent+descent)*px)
			canvas.DrawText(k.text, b, px, widget.Hex(k.c), k.bold, widget.TextAlignLeft)
		}
	}
}

func rect(r image.Rectangle) geometry.Rect {
	return geometry.NewRect(float32(r.Min.X), float32(r.Min.Y), float32(r.Dx()), float32(r.Dy()))
}

func point(p image.Point) geometry.Point { return geometry.Pt(float32(p.X), float32(p.Y)) }

// chrome is the root widget of the window's ui App: Studio's whole UI,
// transparent where paint drew nothing. Its own scene has what was painted
// before the screen view's picture, its children are the picture and what
// was painted after it. Each is retained on the GPU and repainted only when
// it changes.
type chrome struct {
	layer
	shot preview
	over layer
}

// layer is a retained list of operations that covers the window.
type layer struct {
	widget.WidgetBase
	ops     []op
	sprites sprites
}

func (l *layer) Layout(_ widget.Context, c geometry.Constraints) geometry.Size {
	size := c.Biggest()
	l.SetBounds(geometry.FromPointSize(geometry.Point{}, size))
	return size
}

// Event ignores events: Studio hit tests its own buttons.
func (*layer) Event(widget.Context, event.Event) bool { return false }

func (l *layer) Draw(_ widget.Context, canvas widget.Canvas) { l.sprites.replay(canvas, l.ops) }

// set replaces the operations and reports whether they differ.
func (l *layer) set(ops []op) bool {
	if slices.Equal(l.ops, ops) {
		return false
	}
	l.ops = append(l.ops[:0], ops...)
	return true
}

func newChrome() *chrome {
	c := &chrome{}
	for _, w := range []interface {
		SetVisible(bool)
		SetEnabled(bool)
		SetRepaintBoundary(bool)
	}{&c.layer, &c.shot, &c.over} {
		w.SetVisible(true)
		w.SetEnabled(true)
		w.SetRepaintBoundary(true)
	}
	return c
}

func (c *chrome) Children() []widget.Widget { return []widget.Widget{&c.shot, &c.over} }

func (c *chrome) Layout(ctx widget.Context, cs geometry.Constraints) geometry.Size {
	c.over.Layout(ctx, cs)
	return c.layer.Layout(ctx, cs)
}

func (c *chrome) Draw(ctx widget.Context, canvas widget.Canvas) {
	c.layer.Draw(ctx, canvas)
	for _, w := range c.Children() {
		widget.DrawChild(w, ctx, canvas)
	}
}

// split returns the operations before the screen view's picture, the picture
// and the ones after it. Without a picture those from top on, if it is not 0,
// come last: a layer draws its text over all of its boxes, so what covers the
// panels needs a layer of its own.
func split(ops []op, top int) (under []op, shot op, over []op) {
	i := slices.IndexFunc(ops, isImage)
	if i < 0 {
		if top > 0 {
			return ops[:top], op{}, ops[top:]
		}
		return ops, op{}, nil
	}
	if top > i {
		// The bars stand beside the picture, and a menu covers both.
		return slices.Concat(ops[:i], ops[i+1:top]), ops[i], ops[top:]
	}
	return ops[:i], ops[i], ops[i+1:]
}
