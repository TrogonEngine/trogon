package render

import (
	"errors"
	"math"

	"github.com/go-gl/mathgl/mgl32"
)

// WaveRefraction stores unwrapped phase delays for a static bathymetry.
// Translate Min along with the source catchment when rebasing.
type WaveRefraction struct {
	Min        mgl32.Vec2
	wind       [2]float64
	shoreBreak bool
	shoreSeed  uint64
	n          int
	step       float32
	delay      [][waveCount]float32
	gain       [][waveCount]float32
}

// Only the change in phase and propagation vector depend on bathymetry.
// Keep these in double precision, like the swell solver. Time, absolute
// origin, surface height, wakes and local wind still vary every frame.
type waveBend struct {
	sin, cos, x, z, k, gain, delay float64
}

type refractionGrid struct {
	field       *WaveRefraction
	center, min mgl32.Vec2
	bends       [][waveCount]waveBend
	ready       bool
}

// A camera-following mesh rarely samples the same field twice. Only build
// after two matching placements, and cap the cache at 16 MiB per ocean.
// Compare both positions separately: adding a large packet centre before
// subtracting Min can round differently even if their difference is constant.
func (g *refractionGrid) prepare(f OceanFrame, width int) {
	b := f.Refraction
	if b == nil || width*width > (16<<20)/(waveCount*7*8) {
		*g = refractionGrid{}
		return
	}
	center := mgl32.Vec2{f.Center[0], f.Center[2]}
	if g.field != b || g.center != center || g.min != b.Min {
		g.field, g.center, g.min = b, center, b.Min
		g.bends, g.ready = g.bends[:0], false
		return
	}
	if len(g.bends) == 0 {
		if cap(g.bends) == 0 {
			g.bends = make([][waveCount]waveBend, width*width)
		} else {
			g.bends = g.bends[:width*width]
		}
	}
}

// Refract bakes the current water depths for the eight swell bands. This
// does not retain the catchment. Rebuild when the still water level changes.
func (o *Ocean) Refract(h *Catchment) (*WaveRefraction, error) {
	if h == nil || h.n < 2 || o.sea != nil || o.waves[0].k <= 0 {
		return nil, errors.New("render: wave refraction needs a catchment and swell ocean")
	}
	b := &WaveRefraction{Min: h.Min, wind: o.wind, shoreBreak: o.shoreBreak, shoreSeed: o.shoreSeed, n: h.n, step: h.spacing, delay: make([][waveCount]float32, len(h.cells))}
	n := h.n
	cost, phase := make([]float64, len(h.cells)), make([]float64, len(h.cells))
	// Solid outcrops use the catchment's closed faces. Ordinary dry
	// sand still admits run-up. Store only the exposed wet faces.
	var faces []swellFace
	if o.shoreBreak {
		faces = h.swellFaces()
	}
	if len(faces) > 0 {
		b.gain = make([][waveCount]float32, len(h.cells))
	}
	for band, w := range o.waves {
		plane := func(i int) float64 { return (float64(i%n)*w.x + float64(i/n)*w.z) * w.k * float64(h.spacing) }
		for i, c := range h.cells {
			// The frequency is fixed. Solve k tanh(k depth) = k_deep.
			d := math.Max(.05, float64(c.Depth))
			k := math.Max(w.k, math.Sqrt(w.k/d))
			if k*d < 12 {
				for range 5 {
					t := math.Tanh(k * d)
					k -= (k*t - w.k) / (t + k*d*(1-t*t))
				}
			}
			cost[i] = k * float64(h.spacing)
			phase[i] = math.Inf(1)
			x, z := i%n, i/n
			if (x == 0 && w.x > 0) || (x == n-1 && w.x < 0) || (z == 0 && w.z > 0) || (z == n-1 && w.z < 0) {
				phase[i] = plane(i)
			}
		}
		// Fast sweeping solution of |grad phase| = k, with a plane incident
		// at the upstream faces. Keep the first arrival at crossing rays.
		for range 4 {
			changed := false
			for pass := range 4 {
				for row := range n {
					z := row
					if pass&1 != 0 {
						z = n - row - 1
					}
					for col := range n {
						x := col
						if pass&2 != 0 {
							x = n - col - 1
						}
						i := z*n + x
						a, b := math.Inf(1), math.Inf(1)
						if x > 0 && (len(faces) == 0 || !h.cells[i-1].Blocked[0]) {
							a = phase[i-1]
						}
						if x+1 < n && (len(faces) == 0 || !h.cells[i].Blocked[0]) {
							a = min(a, phase[i+1])
						}
						if z > 0 && (len(faces) == 0 || !h.cells[i-n].Blocked[1]) {
							b = phase[i-n]
						}
						if z+1 < n && (len(faces) == 0 || !h.cells[i].Blocked[1]) {
							b = min(b, phase[i+n])
						}
						step := cost[i]
						v := min(a, b) + step
						if diff := a - b; math.Abs(diff) < step {
							v = (a + b + math.Sqrt(2*step*step-diff*diff)) * .5
						}
						if v < phase[i] {
							phase[i] = v
							changed = true
						}
					}
				}
			}
			if !changed {
				break
			}
		}
		for i, p := range phase {
			if b.gain != nil {
				// Continue phase under a solid for interpolation only. The
				// displacement itself vanishes there.
				if math.IsInf(p, 1) {
					p = plane(i)
					near := math.Inf(1)
					for _, j := range [...]int{i - 1, i + 1, i - n, i + n} {
						if j >= 0 && j < len(phase) && phase[j] < near {
							near = phase[j]
							p = near
						}
					}
				} else {
					b.gain[i][band] = 1
				}
			}
			b.delay[i][band] = float32(p - plane(i))
		}
		if b.gain != nil {
			b.reflectBand(faces, band, w, cost)
		}
	}
	return b, nil
}

// Differentiate the bilinear phase itself so displaced positions, normals,
// foam and crest direction describe the same wave. Hold delay past the edge.
// All eight bands use the same four cells and bilinear weights.
func (b *WaveRefraction) bendsAt(x, z float32, waves *[waveCount]swell, dst *[waveCount]waveBend) {
	u, v := (x-b.Min[0])/b.step, (z-b.Min[1])/b.step
	high := float32(b.n - 1)
	i, j := min(b.n-2, max(0, int(u))), min(b.n-2, max(0, int(v)))
	s, t := min(1, max(0, u-float32(i))), min(1, max(0, v-float32(j)))
	k := j*b.n + i
	a0, a1 := &b.delay[k], &b.delay[k+1]
	c0, c1 := &b.delay[k+b.n], &b.delay[k+b.n+1]
	for band := range waves {
		a, c := a0[band], c0[band]
		dx, ex := a1[band]-a, c1[band]-c
		w := &waves[band]
		gx, gz := w.k*w.x, w.k*w.z
		if u >= 0 && u <= high {
			gx += float64((dx + (ex-dx)*t) / b.step)
		}
		a += s * dx
		c += s * ex
		if v >= 0 && v <= high {
			gz += float64((c - a) / b.step)
		}
		d := &dst[band]
		d.gain = 1
		if b.gain != nil {
			a0, a1 := b.gain[k][band], b.gain[k+1][band]
			c0, c1 := b.gain[k+b.n][band], b.gain[k+b.n+1][band]
			d.gain = float64((1-t)*(a0+s*(a1-a0)) + t*(c0+s*(c1-c0)))
		}
		d.delay = float64(a + t*(c-a))
		d.sin, d.cos = math.Sincos(d.delay)
		if length := math.Sqrt(gx*gx + gz*gz); length > 1e-8 {
			d.x, d.z, d.k = gx/length, gz/length, length
		} else {
			d.x, d.z, d.k = w.x, w.z, w.k
		}
	}
}

// The normal points from the wet cell into the obstruction. Adjacent
// closed faces are samples of one reflector, not independent sources.
type swellFace struct{ x, z, nx, nz float64 }

func (h *Catchment) swellFaces() []swellFace {
	var faces []swellFace
	for i, c := range h.cells {
		for axis, closed := range c.Blocked {
			if !closed {
				continue
			}
			x, z := i%h.n, i/h.n
			dx, dz := 1-axis, axis
			if x+dx >= h.n || z+dz >= h.n {
				continue
			}
			across := h.cells[i+dx+dz*h.n]
			if (c.Depth > 0) == (across.Depth > 0) {
				continue
			}
			side := 1.
			if c.Depth == 0 {
				side = -1
			}
			faces = append(faces, swellFace{float64(x) + float64(dx)*.5, float64(z) + float64(dz)*.5, float64(dx) * side, float64(dz) * side})
		}
	}
	return faces
}

// Superpose the incident and reflected waves in the frequency domain.
// Their round-trip path creates a partial standing wave at a rock face.
// Diffraction around the flanks fills the lee with a weaker first arrival.
func (b *WaveRefraction) reflectBand(faces []swellFace, band int, w swell, cost []float64) {
	n := b.n
	type response struct{ reflection, phase, shadow float64 }
	cells := make(map[int]response)
	reach := min(n, int(math.Ceil(2.25/float64(b.step))))
	for _, face := range faces {
		angle := w.x*face.nx + w.z*face.nz
		if angle < .05 {
			continue
		}
		for j := max(0, int(face.z)-reach); j <= min(n-1, int(face.z)+reach); j++ {
			for i := max(0, int(face.x)-reach); i <= min(n-1, int(face.x)+reach); i++ {
				k := j*n + i
				if b.gain[k][band] == 0 {
					continue
				}
				x, z := face.x-float64(i), face.z-float64(j)
				along, lateral := x*face.nx+z*face.nz, math.Abs(x*face.nz-z*face.nx)
				r := cells[k]
				if along > 0 {
					length := math.Hypot(along, max(0, lateral-.5)*1.6) * float64(b.step)
					attenuation := max(0, 1-length/1.85)
					amp := .88 * angle * attenuation * attenuation
					if amp > r.reflection {
						r.reflection = amp
						r.phase = 2 * along * angle * cost[k]
					}
				} else if x*w.x+z*w.z < 0 {
					side := math.Abs(x*w.z-z*w.x) * float64(b.step)
					r.shadow = max(r.shadow, .84*angle*max(0, 1-side/.91)*max(0, 1+along*float64(b.step)/2.25))
				}
				cells[k] = r
			}
		}
	}
	for k, r := range cells {
		sn, cs := math.Sincos(r.phase)
		real, imag := 1+r.reflection*cs, r.reflection*sn
		b.gain[k][band] *= float32((1 - r.shadow) * math.Hypot(real, imag))
		b.delay[k][band] += float32(math.Atan2(imag, real))
	}
}
