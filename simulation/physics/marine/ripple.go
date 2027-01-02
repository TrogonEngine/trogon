//god3:sim

package marine

import (
	"errors"
	"math"
)

// RippleGrid solves the linear shallow-water wave equation in a rectangular
// patch. Heights are in metres. Reflecting edges retain displaced volume.
// Update and sample on the simulation thread. A completed step's heights
// can be read concurrently until the next Step.
type RippleGrid struct {
	width, depth                                     int
	originX, originZ, level, spacing, speed, damping float32
	height, velocity, prior, next                    []float32
}

// NewRippleGrid locates the first sample at (x,level,z). Speed is the
// propagation rate in m/s, damping is velocity decay per second. For water
// of depth d a useful starting speed is sqrt(9.81*d).
func NewRippleGrid(width, depth int, x, z, level, spacing, speed, damping float32) (*RippleGrid, error) {
	for _, value := range [...]float32{x, z, level, spacing, speed, damping} {
		if math.IsInf(float64(value), 0) || math.IsNaN(float64(value)) {
			return nil, errors.New("marine: non-finite ripple setting")
		}
	}
	if width < 2 || depth < 2 || width > 4194304/depth || !(spacing >= 1e-5 && speed > 0 && damping >= 0) {
		return nil, errors.New("marine: invalid ripple grid")
	}
	n := width * depth
	return &RippleGrid{width: width, depth: depth, originX: x, originZ: z, level: level, spacing: spacing, speed: speed, damping: damping, height: make([]float32, n), velocity: make([]float32, n), prior: make([]float32, n), next: make([]float32, n)}, nil
}

func (r *RippleGrid) cell(x, z float32) (i int, u, v float32, ok bool) {
	x, z = (x-r.originX)/r.spacing, (z-r.originZ)/r.spacing
	if !(x >= 0 && x <= float32(r.width-1) && z >= 0 && z <= float32(r.depth-1)) {
		return
	}
	a, b := min(int(x), r.width-2), min(int(z), r.depth-2)
	return a + b*r.width, x - float32(a), z - float32(b), true
}

// HeightAt is a surface callback for rigid.Body.Float and Hull.Apply.
func (r *RippleGrid) HeightAt(x, z float32) (float32, bool) {
	i, u, v, ok := r.cell(x, z)
	if !ok {
		return 0, false
	}
	h, j := r.height, i+r.width
	near := float32((1-u)*h[i]) + float32(u*h[i+1])
	far := float32((1-u)*h[j]) + float32(u*h[j+1])
	return r.level + float32((1-v)*near) + float32(v*far), true
}

// Displace deposits a submerged volume in m³ using the same weights as
// HeightAt. Submit ALL immersed samples each step. Only their change moves
// the water, so a stationary submerged body does not continuously add water.
// Spread a large hull over pontoons smaller than a grid cell's waterplane.
func (r *RippleGrid) Displace(x, z, volume float32) {
	i, u, v, ok := r.cell(x, z)
	if !ok || !(volume > 0 && volume <= math.MaxFloat32) {
		return
	}
	h := volume / (r.spacing * r.spacing)
	j := i + r.width
	r.next[i] += float32(h * (1 - u) * (1 - v))
	r.next[i+1] += float32(h * u * (1 - v))
	r.next[j] += float32(h * (1 - u) * v)
	r.next[j+1] += float32(h * u * v)
}

// Step advances the patch after collecting displacement from every body.
// Internal substeps keep the two-dimensional Courant number below 1/sqrt(2).
// A rejected step leaves both the wave and pending displacement unchanged.
func (r *RippleGrid) Step(dt float32) error {
	ratio := dt * r.speed / r.spacing
	if !(dt > 0 && dt <= .25 && ratio <= 32) {
		return errors.New("marine: reduce ripple timestep or increase spacing")
	}
	steps := max(1, int(math.Ceil(float64(ratio)*2)))
	sub := dt / float32(steps)
	k := sub * (r.speed / r.spacing) * (r.speed / r.spacing)
	decay := 1 / (1 + float32(sub*r.damping))
	w, h, v := r.width, r.height, r.velocity
	for i := range h {
		h[i] += r.next[i] - r.prior[i]
	}
	r.prior, r.next = r.next, r.prior
	clear(r.next)
	for range steps {
		for z := range r.depth {
			for x := range w {
				i := z*w + x
				// Each interior edge exchanges equal and opposite volume.
				if x > 0 {
					d := float32((h[i-1] - h[i]) * k)
					v[i] += d
					v[i-1] -= d
				}
				if z > 0 {
					d := float32((h[i-w] - h[i]) * k)
					v[i] += d
					v[i-w] -= d
				}
			}
		}
		for i := range v {
			v[i] *= decay
			h[i] += float32(v[i] * sub)
		}
	}
	return nil
}
