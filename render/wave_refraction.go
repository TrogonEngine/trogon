package render

import (
	"errors"
	"math"

	"github.com/go-gl/mathgl/mgl32"
)

// WaveRefraction stores unwrapped phase delays for a static bathymetry.
// Translate Min along with the source catchment when rebasing.
type WaveRefraction struct {
	Min   mgl32.Vec2
	wind  [2]float64
	n     int
	step  float32
	delay [][waveCount]float32
}

// Refract bakes the current water depths for the eight swell bands. This
// does not retain the catchment. Rebuild when the still water level changes.
func (o *Ocean) Refract(h *Catchment) (*WaveRefraction, error) {
	if h == nil || h.n < 2 || o.sea != nil || o.waves[0].k <= 0 {
		return nil, errors.New("render: wave refraction needs a catchment and swell ocean")
	}
	b := &WaveRefraction{Min: h.Min, wind: o.wind, n: h.n, step: h.spacing, delay: make([][waveCount]float32, len(h.cells))}
	n := h.n
	cost, phase := make([]float64, len(h.cells)), make([]float64, len(h.cells))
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
						if x > 0 {
							a = phase[i-1]
						}
						if x+1 < n {
							a = min(a, phase[i+1])
						}
						if z > 0 {
							b = phase[i-n]
						}
						if z+1 < n {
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
			b.delay[i][band] = float32(p - plane(i))
		}
	}
	return b, nil
}

// Differentiate the bilinear phase itself so displaced positions, normals,
// foam and crest direction describe the same wave. Hold delay past the edge.
func (b *WaveRefraction) sample(x, z float32, band int) (offset, gx, gz float64) {
	u, v := (x-b.Min[0])/b.step, (z-b.Min[1])/b.step
	high := float32(b.n - 1)
	i, j := min(b.n-2, max(0, int(u))), min(b.n-2, max(0, int(v)))
	s, t := min(1, max(0, u-float32(i))), min(1, max(0, v-float32(j)))
	k := j*b.n + i
	a, c := b.delay[k][band], b.delay[k+b.n][band]
	dx, ex := b.delay[k+1][band]-a, b.delay[k+b.n+1][band]-c
	if u >= 0 && u <= high {
		gx = float64((dx + (ex-dx)*t) / b.step)
	}
	a += s * dx
	c += s * ex
	if v >= 0 && v <= high {
		gz = float64((c - a) / b.step)
	}
	return float64(a + t*(c-a)), gx, gz
}
