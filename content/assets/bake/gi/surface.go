package gi

import (
	"fmt"
	"math"
	"sort"
)

// SurfaceTracer estimates indirect diffuse light at arbitrary surface points.
// Sun and point lights are evaluated after a bounce, since the raster shader
// already handles their direct contribution. Scene data must remain immutable.
type SurfaceTracer struct {
	t       *tracer
	options Options
	sources []emitter
	area    float32
}

type emitter struct {
	end float32
	tri int
}

func NewSurfaceTracer(s *Scene, o Options) (*SurfaceTracer, error) {
	if err := validate(s, vec3{}, vec3{}, [3]int{1, 1, 1}, o); err != nil {
		return nil, err
	}
	if o.Samples == 0 {
		o.Samples = DefaultSamples
	}
	if o.Bounces == 0 {
		o.Bounces = DefaultBounces
	}
	if o.Bounces > 64 {
		return nil, fmt.Errorf("gi: at most 64 surface bounces")
	}
	b := &SurfaceTracer{t: newTracer(s, o.Bounces), options: o}
	for i, c := range s.Emissive {
		if maxComp(c) <= 0 {
			continue
		}
		tri := s.Triangles[i]
		a, x, y := s.Positions[tri[0]], s.Positions[tri[1]], s.Positions[tri[2]]
		area := length(cross(sub(x, a), sub(y, a))) * .5
		if area > 0 {
			b.area += area
			b.sources = append(b.sources, emitter{b.area, i})
		}
	}
	return b, nil
}

type endpoint struct{ p, n, power vec3 }

func (b *SurfaceTracer) emitter(r *rng) endpoint {
	v := r.float() * b.area
	i := sort.Search(len(b.sources), func(j int) bool { return b.sources[j].end > v })
	tri := b.sources[min(i, len(b.sources)-1)].tri
	s := b.t.s
	ids := s.Triangles[tri]
	a, x, y := s.Positions[ids[0]], s.Positions[ids[1]], s.Positions[ids[2]]
	u, w := r.float(), r.float()
	if u+w > 1 {
		u, w = 1-u, 1-w
	}
	p := madd(madd(a, sub(x, a), u), sub(y, a), w)
	n := b.t.normals[tri]
	return endpoint{offset(p, n), n, scale(s.Emissive[tri], b.area)}
}

// step transports flux or importance along a cosine-weighted diffuse edge.
// The outgoing cosine and PDF cancel, leaving just the new albedo.
func (b *SurfaceTracer) step(a endpoint, d vec3) (endpoint, bool) {
	t := b.t
	s := t.s
	distance, id, _, _ := t.bvh.Intersect(s.Positions, s.Triangles, a.p, d, float32(math.Inf(1)))
	if id < 0 {
		return endpoint{}, true
	}
	n := t.normals[id]
	if dot(n, d) >= 0 {
		return endpoint{}, false
	}
	return endpoint{offset(madd(a.p, d, distance), n), n, mul(a.power, s.Albedo[id])}, false
}

// connect uses an area density at the light endpoint. Both endpoints have
// already been offset. There is no visibility contribution through a wall.
func (b *SurfaceTracer) connect(a, l endpoint) (vec3, vec3) {
	v := sub(l.p, a.p)
	d := length(v)
	if d < 1e-5 {
		return vec3{}, vec3{}
	}
	dir := scale(v, 1/d)
	k := max(0, dot(dir, a.n)) * max(0, -dot(dir, l.n)) / (math.Pi * d * d)
	s := b.t.s
	if k <= 0 || b.t.bvh.Occluded(s.Positions, s.Triangles, a.p, dir, d*(1-1e-5)) {
		return vec3{}, dir
	}
	return scale(mul(a.power, l.power), k), dir
}

// Sample traces one light and one receiver subpath per sample. For a path
// with k diffuse bounces, each of the k+1 possible connection edges has
// weight 1/(k+1). Emission is counted only through these connections.
// The returned direction is the energy-weighted first angular moment.
func (b *SurfaceTracer) Sample(p, n [3]float32) (energy, direction [3]float32) {
	n = normalize(n)
	if n == (vec3{}) {
		return
	}
	r := newRNG(b.options.Seed, uint64(math.Float32bits(p[0]))<<32^uint64(math.Float32bits(p[1]))^uint64(math.Float32bits(p[2]))*0x9e3779b9)
	addLight := func(c, d vec3) {
		energy = add(energy, c)
		direction = madd(direction, d, dot(c, vec3{.2126, .7152, .0722}))
	}
	var lights [65]endpoint
	for range b.options.Samples {
		count := 0
		if len(b.sources) > 0 {
			l := b.emitter(&r)
			for count <= b.options.Bounces && maxComp(l.power) > 0 {
				lights[count] = l
				count++
				if count <= b.options.Bounces {
					l, _ = b.step(l, cosineDir(l.n, &r))
				}
			}
		}
		eye := endpoint{offset(p, n), n, vec3{1, 1, 1}}
		var first vec3
		for i := 0; i <= b.options.Bounces; i++ {
			for j := 0; j < count && i+j <= b.options.Bounces; j++ {
				c, d := b.connect(eye, lights[j])
				if i > 0 {
					d = first
				}
				addLight(scale(c, 1/float32(1+i+j)), d)
			}
			if i > 0 {
				addLight(mul(eye.power, b.t.direct(eye.p, eye.n, &r)), first)
			}
			d := cosineDir(eye.n, &r)
			if i == 0 {
				first = d
			}
			next, miss := b.step(eye, d)
			if miss && b.t.sky {
				addLight(mul(eye.power, scale(b.t.s.Sky.Radiance(d), b.t.skyScale)), first)
			}
			if maxComp(next.power) <= 0 {
				break
			}
			eye = next
		}
	}
	if y := dot(energy, vec3{.2126, .7152, .0722}); y > 0 {
		direction = scale(direction, 1/y)
	}
	return scale(energy, 1/float32(b.options.Samples)), direction
}
