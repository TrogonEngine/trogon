package style

import (
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"math"
	"sync"
)

// Sample carries UV at the pixel center in the original, unclipped bounds
// and the tinted texture sample, in straight-alpha sRGB.
type Sample struct {
	U, V  float64
	Color color.NRGBA
}

// Material stretches an optional texture over the box, multiplies it by
// the brush, then optionally runs a host-supplied CPU fragment shader.
// Time and other uniforms can be captured by the function per frame.
type Material struct {
	Texture image.Image
	Shade   func(Sample) color.NRGBA
}

// Materials maps authored names to trusted host resources. Documents never
// supply executable code. The map and its textures are read-only while drawing.
type Materials map[string]Material

// Draw composites the shadow, fill and border over dst. Clip limits writes,
// not alignment. The host draws text separately with its shaping engine.
// A missing material fails before this box writes any pixels.
func Draw(dst *image.RGBA, bounds, clip image.Rectangle, s Style, materials Materials) error {
	if dst == nil {
		return fmt.Errorf("style: nil target")
	}
	if bounds.Empty() {
		return nil
	}
	clip = clip.Intersect(dst.Bounds())
	if clip.Empty() {
		return nil
	}
	var mat Material
	if name := s.Fill.Material; name != "" {
		var ok bool
		mat, ok = materials[name]
		if !ok || (mat.Texture == nil && mat.Shade == nil) || (mat.Texture != nil && mat.Texture.Bounds().Empty()) {
			return fmt.Errorf("style: unavailable material %q", name)
		}
	}
	r := min(max(0, s.Radius), float64(bounds.Dx())/2, float64(bounds.Dy())/2)
	cast(dst, bounds, clip, r, s.Shadow)
	cast(dst, bounds, clip, r, s.Ambient)
	area := bounds.Intersect(clip)
	w := max(0, s.Border.Width)
	if s.Border.Color.A == 0 && s.Border.Low.A == 0 {
		w = 0
	}
	plain := w == 0 && s.Inset.Color.A == 0 && s.Fill.Material == ""
	if area.Empty() || plain && s.Fill.Top.A == 0 && s.Fill.Bottom.A == 0 {
		return nil
	}
	if plain && r == 0 && s.Fill.Top == s.Fill.Bottom {
		draw.Draw(dst, area, image.NewUniform(s.Fill.Top), image.Point{}, draw.Over)
		return nil
	}
	outer, inner := rounded{bounds, 0, r}, rounded{bounds, w, max(0, r-w)}
	var well blurred
	if s.Inset.Color.A != 0 {
		spread := -int(math.Round(s.Inset.Spread))
		well = blurBox(grow(bounds, spread).Add(s.Inset.Offset), max(0, r+float64(spread)), s.Inset.Blur)
	}
	low := s.Border.Low
	if low == (color.NRGBA{}) {
		low = s.Border.Color
	}
	// A gradient spans few of the 256 levels, so it is dithered: rounding
	// every pixel alike would show its steps as bands.
	gradient := s.Fill.Material == "" && s.Fill.Top != s.Fill.Bottom || w > 0 && low != s.Border.Color
	// Away from the edges only the fill is left.
	edge := w + r + 1
	if s.Inset.Color.A != 0 {
		edge += float64(well.ext) + math.Abs(s.Inset.Spread) + float64(max(abs(s.Inset.Offset.X), abs(s.Inset.Offset.Y)))
	}
	middle := grow(bounds, -int(math.Ceil(min(edge, 1e6))))
	for y := area.Min.Y; y < area.Max.Y; y++ {
		v := (float64(y-bounds.Min.Y) + 0.5) / float64(bounds.Dy())
		row, rim := mix(s.Fill.Top, s.Fill.Bottom, v), mix(s.Border.Color, low, v)
		for x := area.Min.X; x < area.Max.X; x++ {
			if s.Fill.Material == "" && (image.Point{X: x, Y: y}).In(middle) {
				round := 0.5
				if gradient {
					round = bayer(x, y)
				}
				row.blend(dst, x, y, round)
				continue
			}
			cover := outer.coverage(x, y)
			if cover <= 0 {
				continue
			}
			c := row
			if s.Fill.Material != "" {
				u := (float64(x-bounds.Min.X) + 0.5) / float64(bounds.Dx())
				c = premultiply(mat.sample(u, v, lerp(s.Fill.Top, s.Fill.Bottom, v)))
			}
			if s.Inset.Color.A != 0 {
				c = premultiply(s.Inset.Color).scale(1 - well.at(x, y)).over(c)
			}
			if w > 0 {
				if edge := 1 - inner.coverage(x, y); edge > 0 {
					c = rim.scale(edge).over(c)
				}
			}
			round := 0.5
			if gradient {
				round = bayer(x, y)
			}
			c.scale(cover).blend(dst, x, y, round)
		}
	}
	return nil
}

func (m Material) sample(u, v float64, c color.NRGBA) color.NRGBA {
	if m.Texture != nil {
		b := m.Texture.Bounds()
		x := b.Min.X + min(b.Dx()-1, int(u*float64(b.Dx())))
		y := b.Min.Y + min(b.Dy()-1, int(v*float64(b.Dy())))
		tex := color.NRGBAModel.Convert(m.Texture.At(x, y)).(color.NRGBA)
		mul := func(a, b uint8) uint8 { return uint8((uint32(a)*uint32(b) + 127) / 255) }
		c = color.NRGBA{mul(c.R, tex.R), mul(c.G, tex.G), mul(c.B, tex.B), mul(c.A, tex.A)}
	}
	if m.Shade != nil {
		return m.Shade(Sample{u, v, c})
	}
	return c
}

func lerp(a, b color.NRGBA, t float64) color.NRGBA {
	if a == b {
		return a
	}
	f := func(x, y uint8) uint8 { return uint8(float64(x)*(1-t) + float64(y)*t + 0.5) }
	return color.NRGBA{f(a.R, b.R), f(a.G, b.G), f(a.B, b.B), f(a.A, b.A)}
}

// pixel is a premultiplied colour with channels from 0 to 255.
type pixel struct{ r, g, b, a float64 }

func premultiply(c color.NRGBA) pixel {
	k := float64(c.A) / 255
	return pixel{float64(c.R) * k, float64(c.G) * k, float64(c.B) * k, float64(c.A)}
}

func mix(a, b color.NRGBA, t float64) pixel {
	p, q := premultiply(a), premultiply(b)
	if a == b {
		return p
	}
	f := func(x, y float64) float64 { return x + (y-x)*t }
	return pixel{f(p.r, q.r), f(p.g, q.g), f(p.b, q.b), f(p.a, q.a)}
}

func (p pixel) scale(k float64) pixel {
	if k == 1 {
		return p
	}
	return pixel{p.r * k, p.g * k, p.b * k, p.a * k}
}

// over composites p on q.
func (p pixel) over(q pixel) pixel {
	k := 1 - p.a/255
	return pixel{p.r + q.r*k, p.g + q.g*k, p.b + q.b*k, p.a + q.a*k}
}

// blend composites p on one pixel of dst. round, from 0 to 1, is added
// before the fraction is cut.
func (p pixel) blend(dst *image.RGBA, x, y int, round float64) {
	if p.a <= 0 {
		return
	}
	i := dst.PixOffset(x, y)
	d := dst.Pix[i : i+4 : i+4]
	k := 1 - p.a/255
	d[0] = uint8(min(255, p.r+float64(d[0])*k+round))
	d[1] = uint8(min(255, p.g+float64(d[1])*k+round))
	d[2] = uint8(min(255, p.b+float64(d[2])*k+round))
	d[3] = uint8(min(255, p.a+float64(d[3])*k+round))
}

// bayer is an 8 by 8 ordered dither threshold between 0 and 1.
func bayer(x, y int) float64 {
	v := 0
	for bit := range 3 {
		a, b := x>>bit&1, y>>bit&1
		v = v<<2 | (a^b)<<1 | b
	}
	return (float64(v) + .5) / 64
}

func grow(b image.Rectangle, by int) image.Rectangle {
	return image.Rect(b.Min.X-by, b.Min.Y-by, max(b.Min.X-by, b.Max.X+by), max(b.Min.Y-by, b.Max.Y+by))
}

func abs(v int) int { return max(v, -v) }

// rounded is a box inset on every side, with a corner radius.
type rounded struct {
	b        image.Rectangle
	inset, r float64
}

// coverage is how much of a pixel the box covers, from its signed distance
// to the pixel's centre.
func (s rounded) coverage(x, y int) float64 {
	if !(image.Point{X: x, Y: y}).In(s.b) {
		return 0
	}
	dx := s.inset + max(float64(s.b.Min.X-x), float64(x-s.b.Max.X+1)) - .5 + s.r
	dy := s.inset + max(float64(s.b.Min.Y-y), float64(y-s.b.Max.Y+1)) - .5 + s.r
	d := max(dx, dy)
	if dx > 0 && dy > 0 {
		d = math.Sqrt(dx*dx + dy*dy)
	}
	return max(0, min(1, .5-d+s.r))
}

// cast draws a shadow around a box, not under it, so that a translucent
// fill keeps its own colour.
func cast(dst *image.RGBA, b, clip image.Rectangle, r float64, s Shadow) {
	if s.Color.A == 0 {
		return
	}
	spread := int(math.Round(s.Spread))
	mask := blurBox(grow(b, spread).Add(s.Offset), max(0, r+float64(spread)), s.Blur)
	if mask.b.Empty() {
		return
	}
	box, ink := rounded{b, 0, r}, premultiply(s.Color)
	area := grow(mask.b, mask.ext).Intersect(clip)
	hidden := grow(b, -int(math.Ceil(r)))
	for y := area.Min.Y; y < area.Max.Y; y++ {
		for x := area.Min.X; x < area.Max.X; x++ {
			if x == hidden.Min.X && !hidden.Empty() && y >= hidden.Min.Y && y < hidden.Max.Y {
				x = hidden.Max.X - 1 // under the box
				continue
			}
			if k := mask.at(x, y); k > 0 {
				if k *= 1 - box.coverage(x, y); k > 0 {
					ink.scale(k).blend(dst, x, y, bayer(x, y))
				}
			}
		}
	}
}

// blurred is the blurred silhouette of a box. Its tile has the corners and
// one row and column between them, which stand for the rest of the box.
type blurred struct {
	b    image.Rectangle
	ext  int // how far the blur reaches outside b
	size image.Point
	tile []float32 // size plus ext on every side
}

type blurKey struct {
	w, h     int
	r, sigma float64
}

var blurs struct {
	sync.Mutex
	tiles map[blurKey][]float32
}

// maxBlurs bounds the cache: a screen uses a few sizes of shadow.
const maxBlurs = 128

func blurBox(b image.Rectangle, r, blur float64) blurred {
	if b.Empty() {
		return blurred{b: b}
	}
	sigma := max(0, min(128, blur/2))
	ext := int(math.Ceil(3 * sigma))
	r = min(r, float64(b.Dx())/2, float64(b.Dy())/2)
	corner := 2*(int(math.Ceil(r))+ext) + 1
	m := blurred{b: b, ext: ext, size: image.Pt(min(b.Dx(), corner), min(b.Dy(), corner))}
	key := blurKey{m.size.X, m.size.Y, r, sigma}
	blurs.Lock()
	defer blurs.Unlock()
	if t, ok := blurs.tiles[key]; ok {
		m.tile = t
		return m
	}
	m.tile = blurTile(m.size, ext, r, sigma)
	if blurs.tiles == nil || len(blurs.tiles) >= maxBlurs {
		blurs.tiles = map[blurKey][]float32{}
	}
	blurs.tiles[key] = m.tile
	return m
}

func blurTile(size image.Point, ext int, r, sigma float64) []float32 {
	w, h := size.X+2*ext, size.Y+2*ext
	tile := make([]float32, w*h)
	box := rounded{image.Rectangle{Min: image.Pt(ext, ext), Max: image.Pt(ext+size.X, ext+size.Y)}, 0, r}
	for y := ext; y < ext+size.Y; y++ {
		for x := ext; x < ext+size.X; x++ {
			tile[y*w+x] = float32(box.coverage(x, y))
		}
	}
	if ext == 0 {
		return tile
	}
	kernel, sum := make([]float32, 2*ext+1), 0.0
	for i := range kernel {
		d := float64(i-ext) / sigma
		sum += math.Exp(-d * d / 2)
	}
	for i := range kernel {
		d := float64(i-ext) / sigma
		kernel[i] = float32(math.Exp(-d*d/2) / sum)
	}
	pass := make([]float32, w*h)
	convolve := func(dst, src []float32, lines, n, next, step int) {
		for line := range lines {
			for i := range n {
				var v float32
				for k := max(0, ext-i); k < min(len(kernel), n-i+ext); k++ {
					v += kernel[k] * src[line*next+(i+k-ext)*step]
				}
				dst[line*next+i*step] = v
			}
		}
	}
	convolve(pass, tile, h, w, w, 1)
	convolve(tile, pass, w, h, 1, w)
	return tile
}

// at is the shadow's strength at a pixel, from 0 to 1.
func (m blurred) at(x, y int) float64 {
	w := m.size.X + 2*m.ext
	x, y = fold(x-m.b.Min.X+m.ext, m.b.Dx(), m.size.X, m.ext), fold(y-m.b.Min.Y+m.ext, m.b.Dy(), m.size.Y, m.ext)
	if x < 0 || y < 0 {
		return 0
	}
	return float64(m.tile[y*w+x])
}

// fold maps a coordinate of the whole box onto the tile, or to -1 outside.
func fold(v, full, size, ext int) int {
	if v < 0 || v >= full+2*ext {
		return -1
	}
	if mid := ext + size/2; v > mid {
		return max(mid, v-(full-size))
	}
	return v
}
