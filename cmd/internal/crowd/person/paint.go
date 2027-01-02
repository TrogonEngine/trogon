package person

import (
	"math"
	"math/rand/v2"

	"github.com/trogonengine/trogon/foundation/core/contracts/assets"
)

// rgb is a linear colour.
type rgb [3]float64

// hex reads an sRGB colour such as 0xd9a282.
func hex(c uint32) (out rgb) {
	for i := range out {
		v := float64(c>>(16-8*i)&255) / 255
		if v <= .04045 {
			out[i] = v / 12.92
		} else {
			out[i] = math.Pow((v+.055)/1.055, 2.4)
		}
	}
	return out
}

func (a rgb) to(b rgb, t float64) rgb {
	return rgb{mix(a[0], b[0], t), mix(a[1], b[1], t), mix(a[2], b[2], t)}
}
func (a rgb) times(k float64) rgb { return rgb{a[0] * k, a[1] * k, a[2] * k} }

// picture is a texture in the making, linear.
type picture struct {
	w, h int
	pix  []rgb
}

func newPicture(w, h int) *picture { return &picture{w, h, make([]rgb, w*h)} }

// texture bakes the picture with its mip levels, or without where
// neighbouring colours must not run together.
func (p *picture) texture(name string, mips bool) *assets.Texture {
	t := &assets.Texture{Name: name, Format: assets.TexRGBA8SRGB, Width: uint32(p.w), Height: uint32(p.h)}
	for l := p; ; {
		b := make([]byte, 0, 4*len(l.pix))
		for _, c := range l.pix {
			for _, v := range c {
				if v = clamp01(v); v <= .0031308 {
					v *= 12.92
				} else {
					v = 1.055*math.Pow(v, 1/2.4) - .055
				}
				b = append(b, byte(v*255+.5))
			}
			b = append(b, 255)
		}
		t.Mips = append(t.Mips, b)
		if !mips || l.w == 1 && l.h == 1 {
			return t
		}
		n := newPicture(max(l.w/2, 1), max(l.h/2, 1))
		for y := range n.h {
			for x := range n.w {
				var c rgb
				for k := range 4 {
					q := l.pix[min(2*y+k/2, l.h-1)*l.w+min(2*x+k%2, l.w-1)]
					c = rgb{c[0] + q[0]/4, c[1] + q[1]/4, c[2] + q[2]/4}
				}
				n.pix[y*n.w+x] = c
			}
		}
		l = n
	}
}

// complexion is the colours of a face.
type complexion struct {
	skin, lips rgb
	beard      float64 // how much of a shadow
	iris       rgb
}

// faceOf paints the face of a head onto the net that headOf lays.
func faceOf(h *shape, c complexion, hair rgb) *picture {
	p := newPicture(256, 256)
	dark := rgb{.045, .008, .008}
	noise := rand.New(rand.NewPCG(5, 6))
	for y := range p.h {
		v := (float64(y) + .5) / float64(p.h)
		if v > faceShare { // the flat colours
			flat := [8]rgb{flatSkin: c.skin, flatTeeth: {.80, .76, .68}, flatTongue: {.42, .12, .12}, flatLash: hex(0x1c1310), flatEar: c.skin.to(c.lips, .18), flatLid: c.skin.to(c.lips, .15).times(.72)}
			for x := range p.w {
				p.pix[y*p.w+x] = flat[x*8/p.w]
			}
			continue
		}
		r := min(max(v/faceShare*rings-.5, 0), rings-1.001)
		for x := range p.w {
			a := (float64(x) + .5) / float64(p.w) * around
			at := h.onNet(r, a).sub(vec{0, headUp, 0})
			p.pix[y*p.w+x] = c.paint(at, r-inside, 2*math.Pi*a/around, hair, dark).times(1 + .03*(noise.Float64()-.5))
		}
	}
	return p
}

// onNet is the point of the head at a ring and a place around it.
func (s *shape) onNet(r, a float64) vec {
	ri, ai := int(r), min(int(a), around-1)
	at := func(r, a int) vec { return s.at[r*(around+1)+a] }
	u, v := a-float64(ai), r-float64(ri)
	lo := at(ri, ai).add(at(ri, ai+1).sub(at(ri, ai)).mul(u))
	hi := at(ri+1, ai).add(at(ri+1, ai+1).sub(at(ri+1, ai)).mul(u))
	return lo.add(hi.sub(lo).mul(v))
}

// paint is the colour of a point of the face, k rings out from the line of
// the lips.
func (c complexion) paint(p vec, k, angle float64, hair, dark rgb) rgb {
	out := c.skin
	ahead := step(.01, .05, p[2])
	x := math.Abs(p[0])
	gauss := func(dx, dy, w float64) float64 { return math.Exp(-(dx*dx + dy*dy) / (w * w)) }
	out = out.to(c.lips, .30*ahead*(gauss(x-.040, p[1]-.070, .016)+.8*gauss(x, p[1]-.080, .011)))
	out = out.times(1 - .09*ahead*gauss(x-eyeSide, (p[1]-eyeUp+.004)*1.2, .019)) // the sockets
	if c.beard > 0 {
		low := step(.078, .050, p[1]+.25*(.04-min(x, .04))) * step(-.02, .03, p[2])
		lip := step(2, 5, k-lipRings) * gauss(x*.55, p[1]-.0605, .011)
		out = out.to(hair.to(c.skin, .25), c.beard*max(low*step(0, 2.5, k-lipRings), lip)*step(-.03, -.005, p[1]+.03))
	}
	out = out.to(dark, .85*step(.07, .085, p[2])*gauss(x-.0072, (p[1]-.0735)*1.5, .0040)) // nostrils
	if ahead > 0 {                                                                        // brows
		in, mid, tip := vec{.0135, .1385}, vec{.0330, .1440}, vec{.0500, .1375}
		q := vec{x, p[1]}
		d := min(bone(in, mid, .0034, .0030)(q), bone(mid, tip, .0030, .0012)(q))
		out = out.to(hair.times(.7), .88*ahead*step(.0014, -.0010, d))
	}
	// Under the hair the skin is of its colour, so that none shines through.
	out = out.to(hair, step(.172, .190, p[1])*.9)
	out = out.to(c.lips, step(lipRings+1, lipRings-1.2, k)*.75+.25*step(1.4, 0, k))
	out = out.to(dark, step(.2, -.9, k))
	return out
}

// eyePicture paints an eyeball from its front to its back.
func eyePicture(iris rgb) *picture {
	p := newPicture(128, 128)
	noise := rand.New(rand.NewPCG(7, 8))
	streak := make([]float64, p.w)
	for i := range streak {
		streak[i] = noise.Float64()
	}
	white, black := rgb{.78, .75, .70}, rgb{.006, .006, .008}
	for y := range p.h {
		a := (float64(y) + .5) / float64(p.h) * 180 // degrees from the front
		for x := range p.w {
			c := iris.times(.55 + .75*step(10, 22, a)).times(.75 + .5*streak[x])
			c = black.to(c, step(9.5, 11.5, a))
			c = c.to(black, .75*step(21, 25, a))
			c = c.to(white, step(25, 27.5, a))
			c = c.to(rgb{.55, .25, .20}, .35*step(45, 80, a))
			p.pix[y*p.w+x] = c
		}
	}
	return p
}

// clothes paints one flat colour for each cell of a body.
func clothes(cells [numCells]rgb) *picture {
	p := newPicture(64, 8)
	for i := range p.pix {
		p.pix[i] = cells[min(i%p.w*8/p.w, numCells-1)]
	}
	return p
}
