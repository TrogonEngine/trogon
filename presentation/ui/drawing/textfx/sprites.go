package textfx

import "math"

// shape is the form of a [sprite].
type shape uint8

const (
	disc   shape = iota // with a soft edge
	star                // with four rays
	streak              // from a bright head at the right to a tail
	flake               // with six arms
	paper               // a rectangle
	bubble
	petal
)

// sprite is a small thing in the picture, in pixels of the field.
type sprite struct {
	x, y     float32
	r        float32 // no pixel of it is further away
	cos, sin float32 // how it is turned
	a, b     float32 // half its length and width
	cover    float32 // how much of it is there
	heat     float32 // how white its middle is
	color    pixel
	shape    shape
}

// at returns how much of a pixel is in the sprite, dx and dy from its middle.
func (s *sprite) at(dx, dy float32) float32 {
	u, v := dx*s.cos+dy*s.sin, dy*s.cos-dx*s.sin
	switch s.shape {
	case star:
		far := 1 - float32(math.Sqrt(float64(u*u+v*v)))/s.a
		if far <= 0 {
			return 0
		}
		u, v = abs(u), abs(v)
		ray := func(along, across float32) float32 {
			k := 1 - along/s.a
			return band(s.b*k-across, 0) * k
		}
		core := max(far*2.2-1.2, 0)
		return min(max(ray(u, v), ray(v, u), core)+0.22*far*far, 1)
	case streak:
		k := min(max((u/s.a+1)/2, 0), 1)
		u -= min(max(u, -s.a), s.a)
		return band(s.b*(0.3+0.7*k)-float32(math.Sqrt(float64(u*u+v*v))), 0) * (0.15 + 0.85*k*k)
	case flake:
		d := float32(math.Sqrt(float64(u*u + v*v)))
		const c, t = 0.5, 0.8660254 // of 60 degrees
		u2, v2 := u*c+v*t, v*c-u*t
		u3, v3 := u*c-v*t, v*c+u*t
		arm := func(u, v float32) float32 {
			u, v = abs(u), abs(v)
			// Two small branches stand on each arm.
			branch := abs((u-0.55*s.a)-v*0.6) * 0.86
			if v > 0.34*s.a {
				branch = v
			}
			return min(v, branch)
		}
		near := min(arm(u, v), arm(u2, v2), arm(u3, v3))
		return band(s.b-near, 0) * band(s.a-d, 0)
	case paper:
		return band(s.a-abs(u), 0) * band(s.b-abs(v), 0)
	case bubble:
		d := float32(math.Sqrt(float64(dx*dx + dy*dy)))
		k := d / s.a
		ring := band(s.b-abs(d-s.a+s.b), 0) * (0.55 - 0.35*dy/s.a)
		hx, hy := dx/s.a+0.36, dy/s.a+0.4
		shine := max(1-(hx*hx+hy*hy)*16, 0)
		return min(band(s.a-d, 0)*(0.06+0.16*k*k*k+shine)+ring, 1)
	case petal:
		k := u / s.a
		if k <= -1 || k >= 1 {
			return 0
		}
		// Narrow at its foot, with a notch at the other end.
		half := s.b * float32(math.Sqrt(float64(1-k*k))) * (1 + 0.45*k)
		notch := (k - 0.72) * s.a * 0.9
		return band(half-abs(v), 0) * band(abs(v)-notch, 0) * (0.8 + 0.2*min(abs(v)/max(s.b, 0.1)*2, 1))
	}
	return band(s.a-float32(math.Sqrt(float64(dx*dx+dy*dy))), s.b)
}

// swarm is many sprites, sorted by the bands of rows that they are in.
type swarm struct {
	all   []sprite
	first []int32 // of each band, in index
	index []int32
	light bool // they give light, and do not cover
	hard  bool
}

const swarmBand = 16 // rows

// sort finds the sprites of each band, in their order.
func (s *swarm) sort(r *Renderer, h int) {
	bands := (h + swarmBand - 1) / swarmBand
	reach := func(p *sprite) (int, int) {
		if !(p.cover > 0.004 && p.r > 0) {
			return 0, 0
		}
		from, to := floor(p.y-p.r)/swarmBand, floor(p.y+p.r+1)/swarmBand+1
		return min(max(from, 0), bands), min(max(to, 0), bands)
	}
	s.first = r.ints(bands + 1)
	clear(s.first)
	for i := range s.all {
		from, to := reach(&s.all[i])
		for b := from; b < to; b++ {
			s.first[b+1]++
		}
	}
	for b := range bands {
		s.first[b+1] += s.first[b]
	}
	s.index = r.ints(int(s.first[bands]))
	next := r.ints(bands + 1)
	defer r.freeInts(next)
	copy(next, s.first)
	for i := range s.all {
		from, to := reach(&s.all[i])
		for b := from; b < to; b++ {
			s.index[next[b]] = int32(i)
			next[b]++
		}
	}
}

// release gives the memory back.
func (s *swarm) release(r *Renderer) {
	r.freeSprites(s.all)
	r.freeInts(s.first)
	r.freeInts(s.index)
}

// row paints row y of the sprites, on the letters if face is set.
func (s *swarm) row(c *canvas, y int, face bool) {
	b := y / swarmBand
	for _, i := range s.index[s.first[b]:s.first[b+1]] {
		p := &s.all[i]
		dy := float32(y) - p.y
		wide := p.r*p.r - dy*dy
		if wide <= 0 {
			continue
		}
		half := float32(math.Sqrt(float64(wide)))
		from, to := max(floor(p.x-half), 0), min(floor(p.x+half)+2, len(c.row))
		for x := from; x < to; x++ {
			a := p.at(float32(x)-p.x, dy) * p.cover
			if s.hard {
				a = float32(floor(min(a, 1) + 0.5))
			}
			if a <= 0.002 {
				continue
			}
			color := p.color
			if p.heat > 0 {
				h := p.heat * a * a * color[3]
				for j := range 3 {
					color[j] += (color[3] - color[j]) * h
				}
			}
			switch {
			case face && s.light:
				c.face[x].light(&color, a)
			case face:
				c.face[x].over(&color, a)
			case s.light:
				c.row[x].light(&color, a)
			default:
				c.row[x].over(&color, a)
			}
		}
	}
}

// spot is a place at the edge of a letter, and which way is out of it.
type spot struct {
	letter int
	x, y   float32 // in pixels of the text
	nx, ny float32
}

// spot returns a place at the edge of a letter, or with inner, in one, or false
// if it found none. It is the same one of the letter wherever that is now.
func (l *letters) spot(seed uint32, poses []pose, inner bool) (spot, bool) {
	at := hashUnit(seed, 1) * l.mass[len(l.mass)-1]
	letter := 0
	for letter+1 < len(l.mass) && l.mass[letter] <= at {
		letter++
	}
	g := &l.glyphs[letter]
	in := func(x, y float32) bool {
		ix, iy := floor(x)-g.rect.Min.X, floor(y)-g.rect.Min.Y
		return ix >= 0 && iy >= 0 && ix < g.rect.Dx() && iy < g.rect.Dy() && g.pix[iy*g.stride+ix] >= 128
	}
	for try := range uint32(10) {
		x := float32(g.ink.Min.X) + hashUnit(seed, 10+try)*float32(g.ink.Dx())
		y := float32(g.ink.Min.Y) + hashUnit(seed, 30+try)*float32(g.ink.Dy())
		if !in(x, y) {
			continue
		}
		// Walk out of the letter.
		sin, cos := math.Sincos(2 * math.Pi * float64(hashUnit(seed, 2)))
		nx, ny := float32(cos), float32(sin)
		for n := 0; !inner && in(x, y) && n < 4096; n++ {
			x, y = x+nx, y+ny
		}
		if poses != nil {
			p := &poses[letter]
			dx, dy := x-g.pivot[0], y-g.pivot[1]
			x = p.turn[0]*dx + p.turn[1]*dy + g.pivot[0] + p.move[0]
			y = p.turn[2]*dx + p.turn[3]*dy + g.pivot[1] + p.move[1]
		}
		return spot{letter, x, y, nx, ny}, true
	}
	return spot{}, false
}

// visible returns how much of a letter shows.
func visible(poses []pose, letter int) float32 {
	if poses == nil {
		return 1
	}
	return poses[letter].alpha
}
