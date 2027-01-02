package main

import (
	"math/rand/v2"

	"github.com/trogonengine/trogon/foundation/core"
	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
	"github.com/trogonengine/trogon/graphics/render"
	"github.com/trogonengine/trogon/graphics/render/scene/surfaces"
)

const (
	dt     = float32(1) / core.DefaultTickRate
	grains = 3600
	plumes = 720
)

type grain struct {
	p, v            vec
	age, life, size float32
	exposure        float32
	bounced         bool
}

type wind struct {
	rng    *rand.Rand
	tick   uint64
	travel float64
	force  float32
	storm  bool
	sand   [grains + plumes]grain
}

func (w *wind) reset(storm bool) {
	*w = wind{rng: rand.New(rand.NewPCG(2049, 77)), force: 1, storm: storm}
	// Stagger the initial launches so the first frame is already airborne.
	for i := range w.sand {
		w.sand[i].age = -w.rng.Float32()
	}
	for range core.DefaultTickRate {
		w.advance()
	}
}

// Two oblique gust fronts sweep along a crest. Neighbouring grains
// leave in the same burst and carry their source density downwind.
func (w *wind) gust(x, z float32) float32 {
	travel := float32(w.travel)
	return .5 + float32(.3*sin(float32(.52*x)+float32(.92*z)-float32(1.8*travel))) + float32(.2*cos(float32(.88*x)-float32(.54*z)-float32(2.63*travel)))
}

func (w *wind) launch(i int, c controls) {
	random := w.rng.Float32
	k := w.rng.IntN(len(ridges))
	d := ridges[k]
	v := (random() - .5) * 1.45
	bend, _ := d.crest(v, c[k])
	x, z := c[k]+bend+float32((random()-.73)*d.width*.18), d.z+float32(v*d.depth)
	// Follow the nearest copy of this launch point across a crest wrap.
	x = d.wrap(x)
	if i%5 == 0 {
		x, z = float32(random()*17)-9, 5-float32(random()*16)
	}
	y := surface(x, z, c)
	g := grain{p: vec{x, y + .035, z}, v: vec{1.3 + float32(random()*2), .55 + float32(random()*1.97), (random() - .5) * 1.3}, life: .7 + float32(random()*.85), size: .005 + float32(random()*.012)}
	g.exposure = w.gust(x, z)
	g.v[1] *= .58 + float32(.79*g.exposure)
	if i >= grains {
		g.v[1] = .06 + float32(random()*.28) + float32(.36*g.exposure)
		g.size = .35 + float32(.64*random())
		g.life = .62 + float32(random()*.91)
	}
	w.sand[i] = g
}

func (w *wind) advance() {
	w.tick++
	t := float32(w.tick) * dt
	target := 1 + float32(.32*sin(1.31*t)) + float32(.13*sin(2.9*t))
	if w.storm {
		target += 1.2
	}
	w.force += float32((target - w.force) * .067)
	w.travel += float64(w.force) / core.DefaultTickRate
	c := centers(w.travel)
	for i := range w.sand {
		g := &w.sand[i]
		g.age += dt
		if g.age < 0 {
			continue
		}
		if g.age >= g.life {
			w.launch(i, c)
			continue
		}
		// Saltation: gravity and drag drive short hops. The first
		// collision loses energy, the second deposits the grain.
		fine := i >= grains
		local := w.gust(g.p[0], g.p[2])
		gust := w.force * (2.63 + float32(2.12*local))
		g.v[0] += float32((gust - g.v[0]) * (dt * 1.9))
		if fine {
			g.v[1] += float32(dt * (float32(.86*(local-.55)) - float32(.53*g.v[1])))
			g.v[2] += float32(dt * (float32(.65*cos(float32(.88*g.p[0])+g.p[2]-float32(1.84*t))) - float32(.66*g.v[2])))
		} else {
			g.v[1] -= 9.81 * dt
		}
		g.p = g.p.Add(g.v.Mul(dt))
		y := surface(g.p[0], g.p[2], c)
		if g.p[1] < y+.012 {
			if !fine && g.bounced {
				w.launch(i, c)
				continue
			}
			g.p[1] = y + .012
			g.v[1] = max(.24, -.43*g.v[1])
			g.bounced = true
		}
	}
}

// Wind stretches the veil of fine sand into streaks. Vary the widths
// and the broken edges inside the sprite so overlapping plumes stay airy.
func driftingSand(r *render.Renderer) (gfx.ParticleLook, error) {
	const n = 128
	pixels := make([]byte, 4*n*n)
	rng := rand.New(rand.NewPCG(859, 52))
	for i := range n * n {
		x, y := float32(i%n)*2/n-1, float32(i/n)*2/n-1
		v := y + .13*sin(4*x+2*y) + .065*sin(9*x-3*y)
		edge := max(0, 1-x*x-y*y)
		wisps := .42 + .18*sin(17*v+2*x) + .11*sin(39*v+5*x) + .068*sin(61*v-8*x)
		alpha := edge * edge * wisps * (.43 + .57*rng.Float32())
		pixels[i*4], pixels[i*4+1], pixels[i*4+2], pixels[i*4+3] = 255, 255, 255, byte(255*alpha)
	}
	t, err := surfaces.SquareTexture("drifting sand", n, pixels, false)
	if err != nil {
		return gfx.ParticleLook{}, err
	}
	id, err := r.UploadTexture(&t)
	return gfx.ParticleLook{Texture: id, Light: .54, Scatter: .89, Soft: .2}, err
}

func (w *wind) appendSand(p *gfx.FramePacket, dust gfx.ParticleLook) {
	p.Looks = append(p.Looks, dust)
	for i, g := range w.sand {
		if g.age <= 0 || g.life == 0 {
			continue
		}
		age := g.age / g.life
		alpha := min(1, min(9*age, 5*(1-age)))
		b := gfx.Billboard{Position: g.p, Age: age, Seconds: g.age}
		if i >= grains {
			b.Look = 1
			b.HalfSize = pair{g.size * (.88 + 1.73*age), g.size * (.19 + .39*age)}
			b.Color = controls{1, .62, .3, alpha * (.037 + .21*g.exposure*g.exposure) * w.force}
			b.Spin = .14*sin(g.p[2]+g.age) + .24*g.v[1]
		} else {
			b.HalfSize = pair{g.size * .55, g.size * (1.47 + .55*w.force)}
			b.Up = g.v.Normalize()
			b.Color = controls{1.33, .81, .36, (.28 + .58*g.exposure) * alpha}
		}
		p.Billboards = append(p.Billboards, b)
	}
}
