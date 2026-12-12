package gi

import (
	"errors"
	"fmt"
	"math"
	"runtime"
	"sync"
	"sync/atomic"
)

// Options tune [Bake].
type Options struct {
	// Samples is the number of rays per probe. 0 means 256.
	Samples int
	// Bounces is the most times light reflects off the scene on its way
	// to a probe. 0 means 3.
	Bounces int
	// Seed seeds the random streams.
	Seed uint64
	// Workers is the number of goroutines. 0 means runtime.GOMAXPROCS.
	// The result does not depend on it.
	Workers int
}

// Defaults of [Options].
const (
	DefaultSamples = 256
	DefaultBounces = 3
)

// maxProbes bounds a volume's probe count.
const maxProbes = 1 << 24

// minValid is the validity below which a probe takes its neighbours'
// light.
const minValid = 0.5

// Bake path-traces the irradiance volume of scene s over the box lo..hi
// with res probes per axis. It fails on a malformed scene or volume.
func Bake(s *Scene, lo, hi [3]float32, res [3]int, o Options) (*Volume, error) {
	if err := validate(s, lo, hi, res, o); err != nil {
		return nil, err
	}
	samples, bounces, workers := o.Samples, o.Bounces, o.Workers
	if samples == 0 {
		samples = DefaultSamples
	}
	if bounces == 0 {
		bounces = DefaultBounces
	}
	if workers <= 0 {
		workers = runtime.GOMAXPROCS(0)
	}
	n := res[0] * res[1] * res[2]
	v := &Volume{Min: lo, Max: hi, Res: res, SH: make([][4][3]float32, n), Valid: make([]float32, n)}
	t := newTracer(s, bounces)
	dirs := fibonacci(samples)

	var next atomic.Int64
	var wg sync.WaitGroup
	for range min(workers, n) {
		wg.Go(func() {
			for {
				i := int(next.Add(1) - 1)
				if i >= n {
					return
				}
				x, y, z := i%res[0], i/res[0]%res[1], i/(res[0]*res[1])
				v.SH[i], v.Valid[i] = t.probe(v.Probe(x, y, z), dirs, o.Seed, uint64(i))
			}
		})
	}
	wg.Wait()
	dilate(v)
	return v, nil
}

func validate(s *Scene, lo, hi [3]float32, res [3]int, o Options) error {
	if s == nil {
		return errors.New("gi: nil scene")
	}
	n := 1
	for a := range 3 {
		if res[a] < 1 {
			return fmt.Errorf("gi: volume resolution %v: each axis needs a probe", res)
		}
		if n > maxProbes/res[a] {
			return fmt.Errorf("gi: volume resolution %v: more than %d probes", res, maxProbes)
		}
		n *= res[a]
		if !(hi[a] >= lo[a]) {
			return fmt.Errorf("gi: volume box %v..%v is inverted", lo, hi)
		}
	}
	if o.Samples < 0 || o.Bounces < 0 {
		return fmt.Errorf("gi: negative samples (%d) or bounces (%d)", o.Samples, o.Bounces)
	}
	if len(s.Albedo) != len(s.Triangles) {
		return fmt.Errorf("gi: %d albedos for %d triangles", len(s.Albedo), len(s.Triangles))
	}
	if s.Emissive != nil && len(s.Emissive) != len(s.Triangles) {
		return fmt.Errorf("gi: %d emissive colours for %d triangles", len(s.Emissive), len(s.Triangles))
	}
	np := uint32(len(s.Positions))
	if len(s.Positions) > math.MaxUint32 {
		np = math.MaxUint32
	}
	for i, t := range s.Triangles {
		if t[0] >= np || t[1] >= np || t[2] >= np {
			return fmt.Errorf("gi: triangle %d indexes %v past %d positions", i, t, len(s.Positions))
		}
	}
	return nil
}

// tracer is the read-only state the workers share.
type tracer struct {
	s        *Scene
	bvh      *BVH
	normals  []vec3 // unit geometric normal per triangle
	sky      bool
	skyScale float32
	sun      bool
	sunL     vec3    // unit direction towards the sun
	sunCos   float32 // cosine of the sun's angular radius; 1 for a point
	lights   []PointLight
	ranges   []float32
	bounces  int
}

func newTracer(s *Scene, bounces int) *tracer {
	t := &tracer{
		s:       s,
		bvh:     BuildBVH(s.Positions, s.Triangles),
		normals: make([]vec3, len(s.Triangles)),
		bounces: bounces,
	}
	for i, tri := range s.Triangles {
		a, b, c := s.Positions[tri[0]], s.Positions[tri[1]], s.Positions[tri[2]]
		t.normals[i] = normalize(cross(sub(b, a), sub(c, a)))
	}
	t.sky = s.Sky != (Sky{})
	t.skyScale = s.SkyIntensity
	if t.skyScale == 0 {
		t.skyScale = 1
	}
	t.sunL = normalize(scale(s.Sun.Direction, -1))
	t.sun = s.Sun.Color != (vec3{}) && t.sunL != (vec3{})
	t.sunCos = 1
	if s.Sun.Angle >= 0 {
		angle := s.Sun.Angle
		if angle == 0 {
			angle = DefaultSunAngle
		}
		t.sunCos = float32(math.Cos(float64(angle) / 2))
	}
	for i := range s.Lights {
		l := &s.Lights[i]
		if r := lightRange(l); r > 0 && l.Color != (vec3{}) {
			t.lights = append(t.lights, *l)
			t.ranges = append(t.ranges, r)
		}
	}
	return t
}

// probe traces one probe's rays: the directions dirs, turned by a random
// rotation, from position p. It returns the E/π coefficients and the
// probe's validity.
func (t *tracer) probe(p vec3, dirs []vec3, seed, index uint64) ([4][3]float32, float32) {
	r := newRNG(seed, index)
	rot := randomRotation(&r)
	var acc shAccum
	back := 0
	for _, d := range dirs {
		d = rotate(&rot, d)
		l, b := t.radiance(p, d, &r)
		if b {
			back++
			continue
		}
		acc.add(d, l)
	}
	return acc.irradiance(len(dirs)), 1 - float32(back)/float32(len(dirs))
}

// offset moves p off the surface of normal n, enough to clear rounding
// at p's magnitude.
func offset(p, n vec3) vec3 {
	m := max(abs32(p[0]), abs32(p[1]), abs32(p[2]))
	return madd(p, n, 1e-4+4e-6*m)
}

func abs32(x float32) float32 { return math.Float32frombits(math.Float32bits(x) &^ (1 << 31)) }

// radiance returns the radiance arriving at o from direction -d, apart
// from the sun and point lights seen directly, and whether the first hit
// is a back face. Back faces are black.
func (t *tracer) radiance(o, d vec3, r *rng) (vec3, bool) {
	s := t.s
	inf := float32(math.Inf(1))
	var l vec3
	thr := vec3{1, 1, 1}
	for depth := 0; ; depth++ {
		dist, tri, _, _ := t.bvh.Intersect(s.Positions, s.Triangles, o, d, inf)
		if tri < 0 {
			if t.sky {
				l = add(l, mul(thr, scale(s.Sky.Radiance(d), t.skyScale)))
			}
			return l, false
		}
		n := t.normals[tri]
		if dot(n, d) >= 0 {
			return l, depth == 0
		}
		if s.Emissive != nil {
			l = add(l, mul(thr, s.Emissive[tri]))
		}
		if depth >= t.bounces {
			return l, false
		}
		thr = mul(thr, s.Albedo[tri])
		if maxComp(thr) <= 0 {
			return l, false
		}
		p := offset(madd(o, d, dist), n)
		l = add(l, mul(thr, t.direct(p, n, r)))
		// Russian roulette once two bounces are in.
		if depth >= 1 {
			q := min(maxComp(thr), 1)
			if r.float() >= q {
				return l, false
			}
			thr = scale(thr, 1/q)
		}
		o, d = p, cosineDir(n, r)
	}
}

// direct returns the light of the sun and point lights onto point p of
// normal n, as a white diffuse surface there reflects it (no 1/π).
func (t *tracer) direct(p, n vec3, r *rng) vec3 {
	s := t.s
	var c vec3
	if t.sun {
		l := t.sunL
		if t.sunCos < 1 {
			l = coneDir(l, t.sunCos, r)
		}
		if cs := dot(n, l); cs > 0 && !t.bvh.Occluded(s.Positions, s.Triangles, p, l, float32(math.Inf(1))) {
			c = madd(c, s.Sun.Color, cs)
		}
	}
	for i := range t.lights {
		lt := &t.lights[i]
		d := sub(lt.Position, p)
		d2 := max(dot(d, d), 1e-4)
		rr := t.ranges[i]
		f := d2 / (rr * rr)
		w := min(max(1-f*f, 0), 1)
		att := w * w / d2
		if att <= 0 {
			continue
		}
		dist := sqrt32(d2)
		l := scale(d, 1/dist)
		cs := dot(n, l)
		if cs <= 0 || t.bvh.Occluded(s.Positions, s.Triangles, p, l, dist*(1-1e-4)) {
			continue
		}
		c = madd(c, lt.Color, att*cs)
	}
	return c
}

// dilate gives each probe whose validity is below minValid the
// validity-weighted mean of its valid neighbours among the 26 around it,
// or zero when it has none.
func dilate(v *Volume) {
	src := make([][4][3]float32, len(v.SH))
	copy(src, v.SH)
	rx, ry, rz := v.Res[0], v.Res[1], v.Res[2]
	for i := range v.SH {
		if v.Valid[i] >= minValid {
			continue
		}
		x, y, z := i%rx, i/rx%ry, i/(rx*ry)
		var sum [4][3]float32
		var w float32
		for dz := -1; dz <= 1; dz++ {
			for dy := -1; dy <= 1; dy++ {
				for dx := -1; dx <= 1; dx++ {
					nx, ny, nz := x+dx, y+dy, z+dz
					if nx < 0 || ny < 0 || nz < 0 || nx >= rx || ny >= ry || nz >= rz {
						continue
					}
					j := nx + rx*(ny+ry*nz)
					if v.Valid[j] < minValid {
						continue
					}
					for k := range 4 {
						sum[k] = madd(sum[k], src[j][k], v.Valid[j])
					}
					w += v.Valid[j]
				}
			}
		}
		if w > 0 {
			for k := range 4 {
				sum[k] = scale(sum[k], 1/w)
			}
		}
		v.SH[i] = sum
	}
}

// rng is a SplitMix64 generator (Steele, Lea and Flood, 2014).
type rng struct{ s uint64 }

// newRNG returns the stream of probe index under seed.
func newRNG(seed, index uint64) rng {
	r := rng{seed}
	r = rng{r.next() ^ (index+1)*0xD1B54A32D192ED03}
	r.next()
	return r
}

func (r *rng) next() uint64 {
	r.s += 0x9E3779B97F4A7C15
	z := r.s
	z = (z ^ z>>30) * 0xBF58476D1CE4E5B9
	z = (z ^ z>>27) * 0x94D049BB133111EB
	return z ^ z>>31
}

// float returns a uniform value in [0, 1).
func (r *rng) float() float32 { return float32(r.next()>>40) * (1.0 / (1 << 24)) }

// cosineDir returns a cosine-weighted direction around unit normal n.
func cosineDir(n vec3, r *rng) vec3 {
	u1, u2 := r.float(), r.float()
	rad := sqrt32(u1)
	s, c := sincos32(2 * math.Pi * u2)
	t, b := basis(n)
	return madd(madd(scale(n, sqrt32(1-u1)), t, rad*c), b, rad*s)
}

// coneDir returns a direction uniform in the cone around unit axis whose
// half-angle has cosine cosMax.
func coneDir(axis vec3, cosMax float32, r *rng) vec3 {
	u1, u2 := r.float(), r.float()
	ct := 1 - u1*(1-cosMax)
	st := sqrt32(max(1-ct*ct, 0))
	s, c := sincos32(2 * math.Pi * u2)
	t, b := basis(axis)
	return madd(madd(scale(axis, ct), t, st*c), b, st*s)
}

// fibonacci returns n directions spread evenly over the sphere, a
// spherical Fibonacci point set.
func fibonacci(n int) []vec3 {
	const golden = 0.6180339887498949
	d := make([]vec3, n)
	for k := range d {
		z := 1 - (2*float64(k)+1)/float64(n)
		rad := math.Sqrt(max(1-z*z, 0))
		_, f := math.Modf(float64(k) * golden)
		s, c := math.Sincos(2 * math.Pi * f)
		d[k] = vec3{float32(rad * c), float32(rad * s), float32(z)}
	}
	return d
}

// randomRotation returns a uniformly random rotation matrix (Shoemake,
// "Uniform Random Rotations", 1992).
func randomRotation(r *rng) [3]vec3 {
	u1, u2, u3 := float64(r.float()), float64(r.float()), float64(r.float())
	a, b := math.Sqrt(1-u1), math.Sqrt(u1)
	s2, c2 := math.Sincos(2 * math.Pi * u2)
	s3, c3 := math.Sincos(2 * math.Pi * u3)
	x, y, z, w := a*s2, a*c2, b*s3, b*c3
	return [3]vec3{
		{float32(1 - 2*(y*y+z*z)), float32(2 * (x*y - w*z)), float32(2 * (x*z + w*y))},
		{float32(2 * (x*y + w*z)), float32(1 - 2*(x*x+z*z)), float32(2 * (y*z - w*x))},
		{float32(2 * (x*z - w*y)), float32(2 * (y*z + w*x)), float32(1 - 2*(x*x+y*y))},
	}
}

// rotate returns m·d.
func rotate(m *[3]vec3, d vec3) vec3 {
	return vec3{dot(m[0], d), dot(m[1], d), dot(m[2], d)}
}
