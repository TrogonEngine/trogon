package textfx

import (
	"math"

	"github.com/trogonengine/trogon/presentation/ui/widget"
)

// Times of a bolt, in seconds.
const (
	boltLife  = 0.22
	boltShape = 0.055 // until it jumps to another way
	boltRest  = 0.5   // at most, until the next one
)

// mostBolts is how many slots for bolts there are at most.
const mostBolts = 96

// The light of a bolt reaches as far as some of its widths, but no further than
// some points.
const haloWidth, mostHalo = 5, 24

// bolt is a line of light through some points, in pixels of the field.
type bolt struct {
	points       []joint
	left, right  float32 // with its light
	top, bottom  float32
	width, cover float32
	halo         float32
}

// joint is a point of a bolt. Two lines of one bolt share the list: where one
// begins, start is set.
type joint struct {
	x, y, wide float32
	start      bool
}

// jump adds a line from a to b that strays to the sides, without b.
func (b *bolt) jump(from, to joint, stray float32, seed uint32, depth int) {
	if depth == 0 {
		b.points = append(b.points, from)
		return
	}
	dx, dy := to.x-from.x, to.y-from.y
	at := 0.5 + 0.18*hashSigned(seed, 1)
	off := hashSigned(seed, 2) * stray
	middle := joint{x: from.x + dx*at - dy*off, y: from.y + dy*at + dx*off, wide: lerp(from.wide, to.wide, at)}
	b.jump(from, middle, stray*0.94, seed*2+1, depth-1)
	b.jump(middle, to, stray*0.94, seed*2+2, depth-1)
}

// line adds a whole line.
func (b *bolt) line(from, to joint, stray float32, seed uint32, depth int) {
	from.start = true
	b.jump(from, to, stray, seed, depth)
	b.points = append(b.points, to)
}

// bolts returns all that are there now.
func (p *plan) bolts(e Lightning) []bolt {
	f, l := p.field, p.letters
	reach, width := e.Reach*p.scale, max(e.Width*p.scale, 0.6)
	ink := l.ink
	long := float32(ink.Dx()) / max(p.lineHeight(), 1) * float32(l.lines)
	many := min(int(e.Amount*(6*long+6)+0.999), mostBolts)
	halo := min(width*haloWidth, width/2+mostHalo*p.scale)
	// Bolts with a wide light are few, or else they would all lie on each other.
	x0, y0, x1, y1 := p.region(reach)
	many = min(many, int(3*(x1-x0)*(y1-y0)/square(halo))+1)
	now := p.now * float64(e.Speed)
	var out []bolt
	place := func(s spot) joint {
		return joint{x: s.x - float32(f.rect.Min.X) - 0.5, y: s.y - float32(f.rect.Min.Y) - 0.5, wide: 1}
	}
	for i := range many {
		seed := hash(e.Seed, uint32(i), 23)
		every := boltLife + boltRest*float64(0.2+0.8*hashUnit(seed, 1))
		turns := now/every + float64(hashUnit(seed, 2))
		whole := math.Floor(turns)
		at := (turns - whole) * every
		if at >= boltLife {
			continue
		}
		born := hash(seed, low64(whole), 29)
		start, ok := l.spot(born, p.poses, false)
		if !ok {
			continue
		}
		seen := visible(p.poses, start.letter)
		// It looks for another edge that is near, or else ends in the air.
		far := (0.5 + 0.5*hashUnit(born, 3)) * reach
		from := place(start)
		turn := 0.9 * hashSigned(born, 4)
		sin, cos := math.Sincos(float64(turn))
		nx, ny := start.nx*float32(cos)-start.ny*float32(sin), start.nx*float32(sin)+start.ny*float32(cos)
		to := joint{x: from.x + nx*far, y: from.y + ny*far, wide: 0.25}
		for try := range uint32(6) {
			end, ok := l.spot(hash(born, try, 37), p.poses, false)
			if !ok {
				continue
			}
			q := place(end)
			if d := math.Hypot(float64(q.x-from.x), float64(q.y-from.y)); d > float64(far)*0.5 && d < float64(reach)*2.2 {
				to = q
				seen = min(seen, visible(p.poses, end.letter))
				break
			}
		}
		shape := hash(born, low64(at/boltShape), 41)
		b := bolt{width: width * (0.7 + 0.6*hashUnit(born, 5)), halo: halo}
		b.line(from, to, 0.34, shape, 5)
		for n := range uint32(2) {
			if hashUnit(shape, 50+n) >= 0.55 {
				continue
			}
			// A small one leaves it on the way.
			j := b.points[4+int(hashUnit(shape, 60+n)*22)]
			a := 2 * math.Pi * float64(hashUnit(shape, 70+n))
			s, c := math.Sincos(a)
			far := (0.2 + 0.35*hashUnit(shape, 80+n)) * reach
			b.line(joint{x: j.x, y: j.y, wide: 0.55}, joint{x: j.x + float32(c)*far, y: j.y + float32(s)*far, wide: 0.1}, 0.3, shape+n+5, 3)
		}
		// It strikes at once and flickers out.
		k := float32(at / boltLife)
		b.cover = (1 - k*k) * (0.75 + 0.25*hashUnit(shape, 90)) * seen
		if f.hard {
			b.cover = 1
		}
		b.bound()
		out = append(out, b)
	}
	return out
}

// bound says where the bolt is.
func (b *bolt) bound() {
	b.left, b.top = math.MaxFloat32, math.MaxFloat32
	b.right, b.bottom = -math.MaxFloat32, -math.MaxFloat32
	for _, j := range b.points {
		b.left, b.right = min(b.left, j.x-b.halo-1), max(b.right, j.x+b.halo+1)
		b.top, b.bottom = min(b.top, j.y-b.halo-1), max(b.bottom, j.y+b.halo+1)
	}
}

func (p *plan) lightning(_ *Renderer, e Lightning) step { //nolint:gocognit // loops over pixels or grains, where calls cost too much
	f := p.field
	paint := e.Paint
	if len(paint.Colors) == 0 {
		paint = Solid(widget.Hex(0x62b4ff))
	}
	paint.Kind, paint.PerLetter = Contour, false
	s := p.shader(paint, false)
	all := p.bolts(e)
	return func(c *canvas, y int) {
		at := float32(y)
		for i := range all {
			b := &all[i]
			if at < b.top || at > b.bottom {
				continue
			}
			from, to := max(floor(b.left), 0), min(floor(b.right)+2, f.w)
			if from >= to {
				continue
			}
			near := c.cover[from:to]
			b.near(near, from, at)
			for x, d := range near {
				if d >= b.halo {
					continue
				}
				px := &c.row[from+x]
				color := *s.color4(d / b.halo)
				if f.hard {
					if d < b.width/2+1 {
						if d < b.width/2 {
							color = pixel{1, 1, 1, 1}
						}
						px.over(&color, 1)
					}
					continue
				}
				k := 1 - d/b.halo
				px.light(&color, (0.12*k+0.6*k*k*k*k)*b.cover)
				if core := band(b.width/2-d, 0) * b.cover; core > 0 {
					white := color
					for j := range 3 {
						white[j] += (white[3] - white[j]) * 0.88
					}
					px.over(&white, core)
				}
			}
		}
	}
}

// near writes how far each pixel of a row is from the bolt, as if it were
// equally wide everywhere.
func (b *bolt) near(out []float32, x0 int, y float32) {
	for i := range out {
		out[i] = math.MaxFloat32
	}
	for i := 1; i < len(b.points); i++ {
		p, q := &b.points[i-1], &b.points[i]
		if q.start || min(p.y, q.y)-b.halo > y || max(p.y, q.y)+b.halo < y {
			continue
		}
		dx, dy := q.x-p.x, q.y-p.y
		n := 1 / max(dx*dx+dy*dy, 1e-6)
		from, to := max(floor(min(p.x, q.x)-b.halo)-x0, 0), min(floor(max(p.x, q.x)+b.halo)+2-x0, len(out))
		for x := from; x < to; x++ {
			u, v := float32(x0+x)-p.x, y-p.y
			t := min(max((u*dx+v*dy)*n, 0), 1)
			u, v = u-t*dx, v-t*dy
			thin := (1 - lerp(p.wide, q.wide, t)) * b.width / 2
			out[x] = min(out[x], float32(math.Sqrt(float64(u*u+v*v)))+thin)
		}
	}
}
