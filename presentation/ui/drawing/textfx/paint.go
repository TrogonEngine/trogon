package textfx

import (
	"image"
	"math"
	"slices"

	"github.com/trogonengine/trogon/presentation/ui/geometry"
	"github.com/trogonengine/trogon/presentation/ui/widget"
)

// pixel is a color with premultiplied alpha, or light: how bright it is in
// red, green and blue, and the brightest of them.
type pixel [4]float32

// over paints c over p.
func (p *pixel) over(c *pixel, cover float32) {
	k := 1 - c[3]*cover
	p[0] = p[0]*k + c[0]*cover
	p[1] = p[1]*k + c[1]*cover
	p[2] = p[2]*k + c[2]*cover
	p[3] = p[3]*k + c[3]*cover
}

// light adds c, so that nothing gets brighter than white.
func (p *pixel) light(c *pixel, cover float32) {
	p[0] += c[0] * cover * (1 - p[0])
	p[1] += c[1] * cover * (1 - p[1])
	p[2] += c[2] * cover * (1 - p[2])
	p[3] += c[3] * cover * (1 - p[3])
}

// add adds a part of another color, to mix several.
func (p *pixel) add(c *pixel, part float32) {
	for i := range p {
		p[i] += c[i] * part
	}
}

func (p *pixel) scale(k float32) {
	p[0] *= k
	p[1] *= k
	p[2] *= k
	p[3] *= k
}

// beside paints c on the part of p that the letters do not cover. What p shows
// there is what its alpha has more than they.
func (p *pixel) beside(c *pixel, cover, letters float32) {
	free := 1 - letters
	if letters <= 0 || p[3] <= 0 {
		p.over(c, cover*free)
		return
	}
	p.scale(1 - c[3]*cover*max(p[3]-letters, 0)/p[3])
	cover *= free
	for i := range p {
		p[i] = min(p[i]+c[i]*cover, 1)
	}
}

// surface is the inside of the letters, as if it had no edges: what is painted
// on it, and how much of what is below still shows through, for each channel.
// So light that falls on it also adds to what is below.
type surface struct{ color, under pixel }

func (s *surface) over(c *pixel, cover float32) {
	s.color.over(c, cover)
	s.under.scale(1 - c[3]*cover)
}

func (s *surface) light(c *pixel, cover float32) {
	s.color.light(c, cover)
	s.under[0] *= 1 - c[0]*cover
	s.under[1] *= 1 - c[1]*cover
	s.under[2] *= 1 - c[2]*cover
	s.under[3] *= 1 - c[3]*cover
}

// join puts the surface on a pixel that it covers in part.
func (s *surface) join(p *pixel, cover float32) {
	for i := range p {
		p[i] = p[i]*(1-cover*(1-s.under[i])) + s.color[i]*cover
	}
}

func premultiply(c widget.Color) pixel { return pixel{c.R * c.A, c.G * c.A, c.B * c.A, c.A} }

// laidColors is how many colors a paint has along its way from 0 to 1.
const laidColors = 1024

// shader is a paint that is ready to be painted.
type shader struct {
	solid bool
	color pixel
	laid  []pixel
	kind  Kind
	// places has the matrix to the place of a pixel: x from 0 to 1 for a
	// linear paint, and else a circle around 0, 0. It is one for the text, or
	// one for each letter.
	places []affine
	phase  float32
	repeat bool
	// depths are the cores that a contour runs to: one, or one for each letter.
	depths []float32
	deep   []float32 // of [Renderer.depths], for a contour in the letters
	opaque bool
	field  *field
}

// layout is what a shader must know about the text.
type layout struct {
	letters *letters
	poses   []pose
	field   *field
	now     float64
	color   widget.Color
	size    geometry.Size // in points
	fine    int           // pixels that make one of the display, each way
	mixes   *mixes
}

// shader prepares a paint. One that follows the letters moves with them.
func (l *layout) shader(p Paint, follow bool) shader {
	colors := make([]widget.Color, len(p.Colors))
	for i, c := range p.Colors {
		colors[i] = cleanColor(c)
	}
	if len(colors) == 0 {
		colors = []widget.Color{l.color}
	}
	s := shader{color: premultiply(colors[0]), opaque: true, field: l.field}
	for _, c := range colors {
		s.opaque = s.opaque && c.A > 0.999
	}
	if !slices.ContainsFunc(colors, func(c widget.Color) bool { return c != colors[0] }) {
		s.solid = true
		return s
	}
	s.kind = p.Kind
	if p.Speed != 0 {
		s.repeat = true
		turns := l.now * float64(p.Speed)
		s.phase = float32(turns - math.Floor(turns))
	}
	s.laid = l.mixes.lay(colors, p.Stops, s.repeat)
	if p.PerLetter {
		s.depths = l.field.cores
	} else {
		s.depths = []float32{l.field.core}
	}
	whole := place(p, l.letters.ink)
	if !p.PerLetter && (!follow || l.poses == nil) {
		s.places = []affine{whole}
		return s
	}
	s.places = make([]affine, len(l.letters.glyphs))
	for i := range s.places {
		g := &l.letters.glyphs[i]
		s.places[i] = whole
		if p.PerLetter {
			s.places[i] = place(p, g.ink)
		}
		if l.poses != nil {
			if back, ok := l.poses[i].back(g); ok {
				s.places[i] = s.places[i].before(back)
			}
		}
	}
	return s
}

// place returns the matrix from pixels to the way of the paint.
func place(p Paint, ink image.Rectangle) affine {
	w, h := float32(max(ink.Dx(), 1)), float32(max(ink.Dy(), 1))
	cx, cy := float32(ink.Min.X)+w/2, float32(ink.Min.Y)+h/2
	x, y := direction(p.Angle)
	if p.Kind == Linear {
		l := w*abs(x) + h*abs(y)
		return affine{x / l, y / l, 0.5 - (cx*x+cy*y)/l, 0, 0, 0}
	}
	// A circle that reaches the corners, as wide and high as the text.
	sx, sy := math.Sqrt2/w, math.Sqrt2/h
	m := affine{float32(sx), 0, float32(-sx) * cx, 0, float32(sy), float32(-sy) * cy}
	return affine{x, y, 0, -y, x, 0}.before(m)
}

// mixes keeps what [lay] returned, as long as it is in use.
type mixes []mix

type mix struct {
	colors []widget.Color
	stops  []float32
	repeat bool
	laid   []pixel
	used   bool
}

func (m *mixes) lay(colors []widget.Color, stops []float32, repeat bool) []pixel {
	for i := range *m {
		if k := &(*m)[i]; k.repeat == repeat && slices.Equal(k.colors, colors) && slices.Equal(k.stops, stops) {
			k.used = true
			return k.laid
		}
	}
	laid := lay(colors, stops, repeat)
	*m = append(*m, mix{colors, slices.Clone(stops), repeat, laid, true})
	return laid
}

// sweep forgets what was not in use since the last time.
func (m *mixes) sweep() {
	*m = slices.DeleteFunc(*m, func(k mix) bool { return !k.used })
	for i := range *m {
		(*m)[i].used = false
	}
}

// lay spreads colors from 0 to 1. Colors that repeat run from the last one to
// the first.
func lay(colors []widget.Color, stops []float32, repeat bool) []pixel {
	loop := repeat && colors[0] != colors[len(colors)-1]
	at := placeStops(len(colors), stops, loop)
	if loop {
		at = append(at, at[0]+1)
		colors = append(slices.Clone(colors), colors[0])
	}
	mixes := make([]pixel, len(colors))
	for i, c := range colors {
		mixes[i] = toMix(c)
	}
	out := make([]pixel, laidColors+1)
	k := 0
	for i := range out {
		v := float32(i) / laidColors
		if loop && v < at[0] {
			v++
		}
		if v < at[k] {
			k = 0
		}
		for k+1 < len(at) && v > at[k+1] {
			k++
		}
		if v <= at[0] || k+1 == len(at) {
			out[i] = fromMix(mixes[min(k, len(mixes)-1)])
			continue
		}
		f := (v - at[k]) / max(at[k+1]-at[k], 1e-6)
		var m pixel
		for j := range m {
			m[j] = lerp(mixes[k][j], mixes[k+1][j], f)
		}
		out[i] = fromMix(m)
	}
	return out
}

// placeStops returns where each of n colors is, from 0 to 1. In a loop it
// leaves room for the way from the last color to the first.
func placeStops(n int, stops []float32, loop bool) []float32 {
	at := make([]float32, n, n+1)
	if len(stops) != n || slices.ContainsFunc(stops, func(s float32) bool { return s != s }) {
		last := float32(n - 1)
		if loop {
			last++
		}
		for i := range at {
			at[i] = float32(i) / last
		}
		return at
	}
	for i := range at {
		at[i] = min(max(stops[i], 0), 1)
		if i > 0 {
			at[i] = max(at[i], at[i-1])
		}
	}
	if room := float32(n-1) / float32(n); loop && at[n-1]-at[0] > room {
		for i := range at {
			at[i] = at[0] + (at[i]-at[0])*room
		}
	}
	return at
}

// toMix returns a color in Oklab with premultiplied alpha. Colors mix there as
// the eye expects: evenly, and without gray between two bright ones.
func toMix(c widget.Color) pixel {
	linear := func(v float32) float64 {
		if v <= 0.04045 {
			return float64(v) / 12.92
		}
		return math.Pow((float64(v)+0.055)/1.055, 2.4)
	}
	r, g, b := linear(c.R), linear(c.G), linear(c.B)
	l := math.Cbrt(0.4122214708*r + 0.5363325363*g + 0.0514459929*b)
	m := math.Cbrt(0.2119034982*r + 0.6806995451*g + 0.1073969566*b)
	s := math.Cbrt(0.0883024619*r + 0.2817188376*g + 0.6299787005*b)
	return pixel{
		float32(0.2104542553*l+0.7936177850*m-0.0040720468*s) * c.A,
		float32(1.9779984951*l-2.4285922050*m+0.4505937099*s) * c.A,
		float32(0.0259040371*l+0.7827717662*m-0.8086757660*s) * c.A,
		c.A,
	}
}

func fromMix(p pixel) pixel {
	if p[3] <= 0 {
		return pixel{}
	}
	la, a, b := float64(p[0]/p[3]), float64(p[1]/p[3]), float64(p[2]/p[3])
	l := la + 0.3963377774*a + 0.2158037573*b
	m := la - 0.1055613458*a - 0.0638541728*b
	s := la - 0.0894841775*a - 1.2914855480*b
	l, m, s = l*l*l, m*m*m, s*s*s
	out := func(v float64) float32 {
		if v <= 0.0031308 {
			v *= 12.92
		} else {
			v = 1.055*math.Pow(v, 1/2.4) - 0.055
		}
		return min(max(float32(v), 0), 1) * p[3]
	}
	return pixel{
		out(4.0767416621*l - 3.3077115913*m + 0.2309699292*s),
		out(-1.2684380046*l + 2.6097574011*m - 0.3413193965*s),
		out(-0.0041960863*l - 0.7034186147*m + 1.7076147010*s),
		p[3],
	}
}

// at returns the color at a place from 0 to 1.
func (s *shader) at(v float32) *pixel {
	if s.repeat {
		v -= s.phase
		v -= float32(floor(v))
	}
	i := int(v*laidColors + 0.5)
	return &s.laid[min(max(i, 0), laidColors)]
}

// ways writes the place of each pixel of a row, from x0 on, along the paint.
// depth is the way of a contour and the only thing that one needs.
func (s *shader) ways(out []float32, f *field, x0, y int, shiftX, shiftY float32, depth func(x int) float32) {
	if s.solid {
		return
	}
	if s.kind == Contour {
		for i := range out {
			out[i] = depth(x0 + i)
		}
		return
	}
	px := float32(f.rect.Min.X+x0) + 0.5 - shiftX
	py := float32(f.rect.Min.Y+y) + 0.5 - shiftY
	if len(s.places) == 1 {
		m := &s.places[0]
		if s.kind == Linear {
			v := m[1]*py + m[2]
			for i := range out {
				out[i] = m[0]*(px+float32(i)) + v
			}
			return
		}
		for i := range out {
			out[i] = s.round(m.at(px+float32(i), py))
		}
		return
	}
	// The letter is the one whose shifted pixel this is.
	byX, byY := floor(shiftX+0.5), floor(shiftY+0.5)
	near := f.near[min(max(y-byY, 0), f.h-1)*f.w:][:f.w]
	for i := range out {
		letter := near[min(max(x0+i-byX, 0), f.w-1)]
		u, v := s.places[letter].at(px+float32(i), py)
		if s.kind == Linear {
			out[i] = u
		} else {
			out[i] = s.round(u, v)
		}
	}
}

func (s *shader) round(u, v float32) float32 {
	if s.kind == Radial {
		return float32(math.Sqrt(float64(u*u + v*v)))
	}
	return turnsOf(u, v)
}

// turnsOf returns the angle of a vector in turns, from 0 to 1, with an error
// that is much smaller than a step between two colors.
func turnsOf(x, y float32) float32 {
	ax, ay := abs(x), abs(y)
	lo, hi := min(ax, ay), max(ax, ay)
	if hi == 0 {
		return 0
	}
	t := lo / hi
	q := t * t
	a := t * (0.1591199 + q*(-0.0518373+q*(0.0247486-q*0.0070538)))
	if ay > ax {
		a = 0.25 - a
	}
	if x < 0 {
		a = 0.5 - a
	}
	if y < 0 {
		a = 1 - a
	}
	return a
}

// How a contour paint runs into the letters.
const (
	depthBlur = 0.14 // of the core, so that it has no crease in the middle
	depthEnd  = 0.82 // of the core, where most strokes are in the middle
)

// depths returns how deep in the letters a pixel is, as [field.dist] says it,
// but round in the middle of the strokes.
func (r *Renderer) depths() []float32 {
	return r.layer(layerKey{kind: depthLayer}, r.field.w*r.field.h, func(data []float32) {
		f := r.field
		sigma := f.core * depthBlur
		room := sigma * blurReach
		parallel(f.h, rowGrain(f.w), func(from, to int) {
			for i := from * f.w; i < to*f.w; i++ {
				data[i] = max(f.dist[i]+room, 0)
			}
		})
		tmp := r.floats(len(data))
		blurWith(parallel, data, tmp, f.w, f.h, sigma)
		r.free(tmp)
		for i := range data {
			data[i] -= room
		}
	})
}

// inwards returns the way of a contour in the letters, from their edge.
func (s *shader) inwards(y int) func(x int) float32 {
	if s.deep == nil {
		return nil
	}
	f := s.field
	deep, near := s.deep[y*f.w:(y+1)*f.w], f.near[y*f.w:(y+1)*f.w]
	if len(s.depths) == 1 {
		by := 1 / max(s.depths[0]*depthEnd, 1)
		return func(x int) float32 { return min(deep[x]*by, 1) }
	}
	return func(x int) float32 { return min(deep[x]/max(s.depths[near[x]]*depthEnd, 1), 1) }
}
