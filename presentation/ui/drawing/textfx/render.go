package textfx

import (
	"image"
	"math"
	"slices"
	"time"

	"github.com/trogonengine/trogon/presentation/ui/geometry"
)

// Renderer paints effects on a text. It keeps what it has worked out about
// the letters, so that an animation only pays for the paint. The zero value
// is ready to use, by one goroutine at a time.
type Renderer struct {
	letters *letters
	field   *field
	key     fieldKey
	poses   []pose
	rough   []ragged
	layers  map[layerKey]*layer
	spare   [][]float32
	spareI  [][]int32
	spareP  [][]pixel
	spareS  [][]sprite
	taken   bool // some of the spare memory was of use
	rows    []*canvas
	mixes   mixes
}

// fieldKey says what a field was made for.
type fieldKey struct {
	text   uint64
	rect   image.Rectangle
	smooth Antialias
}

// Draw returns a picture with premultiplied alpha, and where its top left
// corner stands, in pixels from that of the text. now is the time since the
// text first showed. The picture is never changed afterwards, and is nowhere
// outside of the [Reach] of the effects. It is nil if there is nothing to
// paint. A picture that is too large is cut around the middle of the letters.
// See [Text].
func (r *Renderer) Draw(t *Text, effects []Effect, now time.Duration) (*image.RGBA, image.Point) {
	if t == nil || len(t.Letters) == 0 {
		return nil, image.Point{}
	}
	scale := min(or(num(t.Scale, 0, math.MaxFloat32, 1), 1), maxScale)
	size := cleanSize(t.Size)
	fine := 1
	if t.Antialias == High {
		fine = 2
	}
	area := areaOf(effects, size, scale)
	area = image.Rectangle{Min: area.Min.Mul(fine), Max: area.Max.Mul(fine)}
	return r.draw(t, clean(effects), size, scale*float32(fine), fine, now, area)
}

// areaOf returns the pixels that a text and its effects may paint on.
func areaOf(effects []Effect, size geometry.Size, scale float32) image.Rectangle {
	reach := Reach(effects, size)
	return image.Rect(
		int(math.Floor(float64(-reach.Left*scale))), int(math.Floor(float64(-reach.Top*scale))),
		int(math.Ceil(float64((size.Width+reach.Right)*scale))), int(math.Ceil(float64((size.Height+reach.Bottom)*scale))),
	)
}

// draw paints clean effects within an area, in pixels of the masks. fine is how
// many of them there are for one of the display, each way.
func (r *Renderer) draw(t *Text, effects []Effect, size geometry.Size, scale float32, fine int, now time.Duration, area image.Rectangle) (*image.RGBA, image.Point) {
	if h := hashText(t); r.letters == nil || r.letters.hash != h {
		r.letters = newLetters(t, h)
	}
	l := r.letters
	l.hold(t)
	if l.ink.Empty() {
		return nil, image.Point{}
	}
	poses := l.poses(effects, seconds(now), size.Height/float32(l.lines), scale)
	if t.Antialias == Off {
		effects = wholeLengths(effects, scale)
		wholePixels(poses)
	}

	reach := reachOf(effects, size)
	picture := coarse(limit(outset(l.ink, reach, scale).Intersect(area), l.ink, fine), fine)
	if picture.Empty() {
		return nil, image.Point{}
	}
	// The field needs letters that are outside of the picture, if their
	// shadow is in it, and an empty border.
	const border = 4
	far := int(sourceReach(effects)*scale) + border
	rect := outset(l.ink, moveReach(effects, size), scale).Inset(-far)
	if rect = rect.Union(picture.Inset(-border)); rect.Dx()*rect.Dy() > 2*maxArea*fine*fine || rect.Dx() > 2*maxSide*fine {
		rect = picture.Inset(-border)
	} else {
		rect = roomy(l.ink, rect)
	}

	key := fieldKey{l.hash, rect, t.Antialias}
	rough := roughOf(effects, seconds(now), scale)
	if r.field == nil || r.key != key || !slices.Equal(r.poses, poses) || !slices.Equal(r.rough, rough) {
		r.reset()
		r.field, r.key, r.poses, r.rough = r.newField(l, poses, rough, rect, t.Antialias == Off), key, poses, rough
	}
	p := r.plan(&layout{
		letters: l, poses: poses, field: r.field, now: seconds(now), color: cleanColor(t.Color), size: size, fine: fine, mixes: &r.mixes,
	}, effects, scale)
	p.picture, p.at = picture.Sub(rect.Min), picture.Min.Div(fine)
	img := p.paint(r)
	r.mixes.sweep()
	for k, l := range r.layers {
		if !l.used {
			r.free(l.data)
			delete(r.layers, k)
		}
		l.used = false
	}
	r.trim()
	if img == nil {
		return nil, image.Point{}
	}
	return img, picture.Min.Div(fine)
}

// coarse returns r with corners that are also corners of pixels of the display.
func coarse(r image.Rectangle, fine int) image.Rectangle {
	if fine == 1 {
		return r
	}
	return image.Rect(r.Min.X&^1, r.Min.Y&^1, (r.Max.X+1)&^1, (r.Max.Y+1)&^1)
}

// outset returns r grown by insets in points.
func outset(r image.Rectangle, by geometry.Insets, scale float32) image.Rectangle {
	up := func(v float32) int { return int(math.Ceil(float64(v * scale))) }
	return image.Rect(r.Min.X-up(by.Left), r.Min.Y-up(by.Top), r.Max.X+up(by.Right), r.Max.Y+up(by.Bottom))
}

// roomy makes r, which is around ink, a little larger. So it mostly stays the
// same while the reach of the effects changes.
func roomy(ink, r image.Rectangle) image.Rectangle {
	up := func(n int) int {
		step := 16
		for step < 64 && step*6 < n {
			step *= 2
		}
		return (n + step - 1) / step * step
	}
	return image.Rect(
		ink.Min.X-up(ink.Min.X-r.Min.X), ink.Min.Y-up(ink.Min.Y-r.Min.Y),
		ink.Max.X+up(r.Max.X-ink.Max.X), ink.Max.Y+up(r.Max.Y-ink.Max.Y),
	)
}

// limit cuts a picture that is too large, around the middle of the letters.
func limit(r, ink image.Rectangle, fine int) image.Rectangle {
	cut := func(from, to *int, middle, most int) {
		if *to-*from > most {
			*from = min(max(middle-most/2, *from), *to-most)
			*to = *from + most
		}
	}
	// There is always room for the pixels that [coarse] adds.
	side, area := maxSide*fine-2*(fine-1), maxArea*fine*fine
	cut(&r.Min.X, &r.Max.X, (ink.Min.X+ink.Max.X)/2, side)
	cut(&r.Min.Y, &r.Max.Y, (ink.Min.Y+ink.Max.Y)/2, min(side, area/max(r.Dx(), 1)))
	return r
}

// reset forgets the field and the layers that were made from it.
func (r *Renderer) reset() {
	if r.field != nil {
		r.field.release(r)
		r.field = nil
	}
	for k, l := range r.layers {
		r.free(l.data)
		delete(r.layers, k)
	}
}

// floats returns n numbers of any value.
func (r *Renderer) floats(n int) []float32 {
	r.taken = true
	return take(&r.spare, n)
}

func (r *Renderer) ints(n int) []int32 {
	r.taken = true
	return take(&r.spareI, n)
}

func (r *Renderer) pixels(n int) []pixel {
	r.taken = true
	return take(&r.spareP, n)
}

func (r *Renderer) sprites(n int) []sprite {
	r.taken = true
	return take(&r.spareS, n)
}

func (r *Renderer) free(b []float32)       { give(&r.spare, b) }
func (r *Renderer) freeInts(b []int32)     { give(&r.spareI, b) }
func (r *Renderer) freePixels(b []pixel)   { give(&r.spareP, b) }
func (r *Renderer) freeSprites(b []sprite) { give(&r.spareS, b) }

func take[T any](spare *[][]T, n int) []T {
	for i, b := range *spare {
		if cap(b) >= n && cap(b) <= 2*n+1024 {
			*spare = slices.Delete(*spare, i, i+1)
			return b[:n]
		}
	}
	return make([]T, n)
}

// trim lets go of memory after a picture: of everything for a very large one,
// and else bit by bit while nothing needs it.
func (r *Renderer) trim() {
	const large = 1 << 22
	if f := r.field; f.w*f.h > large {
		if !f.steep {
			f.slopeX, f.slopeY = nil, nil
		}
		r.spare, r.spareI, r.spareP = nil, nil, nil
	}
	if !r.taken {
		r.spare = slices.Delete(r.spare, 0, (len(r.spare)+1)/2)
		r.spareI = slices.Delete(r.spareI, 0, (len(r.spareI)+1)/2)
		r.spareP = slices.Delete(r.spareP, 0, (len(r.spareP)+1)/2)
		r.spareS = slices.Delete(r.spareS, 0, (len(r.spareS)+1)/2)
	}
	r.taken = false
}

func give[T any](spare *[][]T, b []T) {
	const most = 16
	if cap(b) == 0 {
		return
	}
	if len(*spare) == most {
		*spare = slices.Delete(*spare, 0, 1)
	}
	*spare = append(*spare, b)
}

// layer is something about the pixels of the field that stays the same while
// the colors change.
type layer struct {
	data  []float32
	folds [][]rough // of a bevel, by rows
	used  bool
}

// layerKey says what a layer was made for.
type layerKey struct {
	kind       layerKind
	a, b, c, d [2]float32
}

type layerKind uint8

const (
	shadowLayer layerKind = iota
	innerShadowLayer
	glowLayer
	innerGlowLayer
	sideLayer
	bevelLayer
	holesLayer
	cloudLayer
	depthLayer
	snowLayer
	veilLayer
	traceLayer
	flameLayer
)

// layer returns n numbers, which build fills when they are new.
func (r *Renderer) layer(key layerKey, n int, build func(data []float32)) []float32 {
	data, _ := r.foldedLayer(key, n, func(data []float32) [][]rough {
		build(data)
		return nil
	})
	return data
}

func (r *Renderer) foldedLayer(key layerKey, n int, build func(data []float32) [][]rough) ([]float32, [][]rough) {
	if l := r.layers[key]; l != nil {
		l.used = true
		return l.data, l.folds
	}
	data := r.floats(n)
	folds := build(data)
	if r.layers == nil {
		r.layers = map[layerKey]*layer{}
	}
	r.layers[key] = &layer{data: data, folds: folds, used: true}
	return data, folds
}

// plan is everything that must be done for each row.
type plan struct {
	*layout
	scale   float32
	steps   []step
	picture image.Rectangle // in pixels of the field
	at      image.Point     // where the picture is in the text, in pixels of the display
	after   []func()        // give back memory when the picture is painted
}

// step paints on row y of the field.
type step func(c *canvas, y int)

// canvas has the memory to paint a row.
type canvas struct {
	row   []pixel // what is painted so far
	face  []surface
	copy  []pixel
	cover []float32
	way   []float32
	below *canvas // for a row that is mirrored
	sum   []pixel // of the rows that make one of the display
}

func newCanvas(w int) *canvas {
	return &canvas{
		row: make([]pixel, w), face: make([]surface, w), copy: make([]pixel, w),
		cover: make([]float32, w), way: make([]float32, w),
	}
}

// run does the first steps of row y.
func (p *plan) run(c *canvas, y, steps int) {
	clear(c.row)
	for _, s := range p.steps[:steps] {
		s(c, y)
	}
}

// release gives back the memory of the steps, when they are done.
func (p *plan) release() {
	for _, do := range p.after {
		do()
	}
	p.after = p.after[:0]
}

// paint returns the picture, or nil if it is empty.
func (p *plan) paint(r *Renderer) *image.RGBA {
	w, h := p.picture.Dx()/p.fine, p.picture.Dy()/p.fine
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	filled := make([]bool, h)
	r.eachRow(p.field.w, h, rowGrain(w*p.fine*p.fine), func(c *canvas, y int) {
		filled[y] = quantize(img.Pix[y*img.Stride:(y+1)*img.Stride], p.row(c, y), p.at.X, p.at.Y+y)
	})
	p.release()
	if !slices.Contains(filled, true) {
		return nil
	}
	return img
}

// eachRow calls do for h rows, from several goroutines, with a canvas that is w
// pixels wide.
func (r *Renderer) eachRow(w, h, grain int, do func(c *canvas, y int)) {
	canvases := make(chan *canvas, len(r.rows))
	for _, c := range r.rows {
		if len(c.row) == w {
			canvases <- c
		}
	}
	used := make([]*canvas, (h+grain-1)/grain)
	parallel(h, grain, func(from, to int) {
		var c *canvas
		select {
		case c = <-canvases:
		default:
			c = newCanvas(w)
		}
		for y := from; y < to; y++ {
			do(c, y)
		}
		select {
		case canvases <- c:
		default:
			used[from/grain] = c
		}
	})
	r.rows = r.rows[:0]
	for len(canvases) > 0 {
		r.rows = append(r.rows, <-canvases)
	}
	for _, c := range used {
		if c != nil && len(r.rows) < 64 {
			r.rows = append(r.rows, c)
		}
	}
}

// row returns row y of the picture.
func (p *plan) row(c *canvas, y int) []pixel {
	if p.fine == 1 {
		p.run(c, y+p.picture.Min.Y, len(p.steps))
		return c.row[p.picture.Min.X:p.picture.Max.X]
	}
	w := p.picture.Dx() / 2
	if len(c.sum) < w {
		c.sum = make([]pixel, w)
	}
	sum := c.sum[:w]
	clear(sum)
	for i := range 2 {
		p.run(c, 2*y+i+p.picture.Min.Y, len(p.steps))
		row := c.row[p.picture.Min.X:p.picture.Max.X]
		for x := range sum {
			a, b, s := &row[2*x], &row[2*x+1], &sum[x]
			for j := range s {
				s[j] += (a[j] + b[j]) * 0.25
			}
		}
	}
	return sum
}

// grain is noise to add before rounding, so that slow gradients have no
// steps. It is the same for all channels, so that no color exceeds its alpha.
var grain = func() (g [64][64]float32) {
	for y := range g {
		for x := range g[y] {
			// Interleaved gradient noise, by Jorge Jimenez.
			v := 0.06711056*float64(x) + 0.00583715*float64(y)
			v = 52.9829189 * (v - math.Floor(v))
			g[y][x] = float32(0.002 + 0.996*(v-math.Floor(v)))
		}
	}
	return g
}()

// quantize writes a row that starts at x, y. It reports whether it has anything.
func quantize(out []uint8, row []pixel, x0, y int) bool {
	noise := &grain[y&63]
	var seen uint8
	out = out[:4*len(row)]
	for x := range row {
		p := &row[x]
		if p[3] <= 0 {
			continue
		}
		n := noise[(x0+x)&63]
		a := min(p[3], 1)
		o := out[4*x : 4*x+4 : 4*x+4]
		o[0] = uint8(min(p[0], a)*255 + n)
		o[1] = uint8(min(p[1], a)*255 + n)
		o[2] = uint8(min(p[2], a)*255 + n)
		o[3] = uint8(a*255 + n)
		seen |= o[3]
	}
	return seen != 0
}
