package render

import (
	"fmt"
	"math"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/go-gl/mathgl/mgl64"
	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
)

const (
	pupilCols = 12
	pupilRows = 8
	pupilBins = 16 * 16
)

// Intersect from either side. Start at the vertex plane and clamp
// the sag evaluation to the clear disk during Newton iteration.
func (s LensSurface) intersect(vertex float64, p, d mgl64.Vec3) (mgl64.Vec3, mgl64.Vec3, bool) {
	t := (vertex - p[2]) / d[2]
	limit := float64(s.ClearRadius) * float64(s.ClearRadius)
	for range 10 {
		h := p.Add(d.Mul(t))
		q := h[0]*h[0] + h[1]*h[1]
		z, slope := s.sag(min(q, limit))
		n := mgl64.Vec3{h[0] * slope, h[1] * slope, -1}
		e := h[2] - vertex - z
		if math.Abs(e) < 1e-9 {
			return h, n.Normalize(), q <= limit && t > 0
		}
		if q > limit {
			t = (vertex + z - p[2]) / d[2]
		} else {
			t += e / n.Dot(d)
		}
	}
	return p, d, false
}

type lensStop struct {
	iris      gfx.Iris
	field     mgl64.Vec2
	z, radius float64
}

// Undo pupil compression before testing the rotated blade boundary.
func (a lensStop) admits(p, d mgl64.Vec3) bool {
	h := p.Add(d.Mul((a.z - p[2]) / d[2]))
	v := mgl64.Vec2{h[0], -h[1]}.Mul(1 / a.radius)
	radial := a.field.Mul(1 / max(.0001, a.field.Len()))
	loss := float64(a.iris.CatEye) * min(.9, .5*a.field.Dot(a.field))
	v = v.Add(radial.Mul(v.Dot(radial) * loss / (1 - loss)))
	if a.iris.Squeeze != 0 {
		v[0] /= float64(a.iris.Squeeze)
	}
	limit := 1.
	if a.iris.Blades >= 3 {
		sector := 2 * math.Pi / float64(a.iris.Blades)
		t := math.Remainder(math.Atan2(v[1], v[0])-float64(a.iris.Rotation), sector)
		limit = math.Cos(sector*.5) / math.Cos(t)
		limit += (1 - limit) * float64(a.iris.Roundness)
	}
	return v.Dot(v) <= limit*limit
}

// A double precision pilot path. Sampling the actual wavelength, clipping
// against every surface and computing exposure are still the GPU's job.
func (c ReferenceSettings) pupilGain(film, stop mgl64.Vec2, gap, nm float64, aperture lensStop) float64 {
	p := mgl64.Vec3{stop[0], stop[1], 0}
	d := mgl64.Vec3{stop[0] - film[0], stop[1] - film[1], gap}.Normalize()
	g := d[2] * d[2] * d[2] * d[2]
	index, z := 1., 0.
	for _, s := range c.Lens {
		if z < aperture.z && z+float64(s.Distance) > aperture.z && !aperture.admits(p, d) {
			return 0
		}
		z += float64(s.Distance)
		h, n, ok := s.intersect(z, p, d)
		if !ok {
			return 0
		}
		next := float64(s.Index)
		if s.Abbe > 0 && nm > 0 {
			next = max(1, next+(next-1)/float64(s.Abbe)*(523655/(nm*nm)-1.5168))
		}
		eta, cosine := index/next, -n.Dot(d)
		sq := 1 - eta*eta*max(0, 1-cosine*cosine)
		if sq <= 0 || cosine <= 0 {
			return 0
		}
		ct := math.Sqrt(sq)
		rs, rp := (eta*cosine-ct)/(eta*cosine+ct), (cosine-eta*ct)/(cosine+eta*ct)
		g *= 1 - (rs*rs+rp*rp)*.5
		d = d.Mul(eta).Add(n.Mul(eta*cosine - ct)).Normalize()
		if d[2] <= 0 {
			return 0
		}
		p, index = h, next
	}
	return g
}

// Mirror pupil.wgsl in sensor space, then flip Y to camera space.
func pupilPoint(iris gfx.Iris, field mgl64.Vec2, u, v, radius float64) mgl64.Vec2 {
	angle := 2 * math.Pi * u
	sn, cs := math.Sincos(angle)
	axis := mgl64.Vec2{cs, sn}
	if iris.Blades >= 3 {
		sector := 2 * math.Pi / float64(iris.Blades)
		t := (angle - float64(iris.Rotation)) / sector
		t -= math.Floor(t + .5)
		y, x := math.Sincos(angle - t*sector)
		h, w := math.Sincos(sector / 2)
		edge := mgl64.Vec2{x*w - 2*t*y*h, y*w + 2*t*x*h}
		axis = edge.Add(axis.Sub(edge).Mul(float64(iris.Roundness)))
	}
	if iris.Squeeze != 0 {
		axis[0] *= float64(iris.Squeeze)
	}
	radial := field.Mul(1 / max(.0001, field.Len()))
	loss := float64(iris.CatEye) * min(.9, .5*field.Dot(field))
	axis = axis.Sub(radial.Mul(loss * axis.Dot(radial)))
	axis[1] = -axis[1]
	return axis.Mul(radius * math.Sqrt(v))
}

func (c ReferenceSettings) pupilTable(v gfx.View, gap, gate, radius, physical float64) ([]byte, error) {
	inv := v.Proj.Inv()
	iris := v.Optics.Iris
	if !validIris(iris) {
		return nil, fmt.Errorf("render: invalid pupil shape")
	}
	var weights [pupilBins]float64
	data := make([]byte, 4*pupilCols*pupilRows*pupilBins)
	for tile := range pupilCols * pupilRows {
		field := mgl64.Vec2{(float64(tile%pupilCols)+.5)*2/pupilCols - 1, (float64(tile/pupilCols)+.5)*2/pupilRows - 1}
		p := inv.Mul4x1(mgl32.Vec4{float32(field[0]), float32(-field[1]), 1, 1})
		if !finite(p[0], p[1], p[2]) || p[2] >= 0 {
			return nil, fmt.Errorf("render: invalid pupil projection")
		}
		film := mgl64.Vec2{float64(p[0]), float64(p[1])}.Mul(-gate / float64(p[2]))
		shape, r := iris, radius
		stop := lensStop{iris, field, float64(c.Diaphragm), physical}
		// An intercept on the rear plane is a convex combination of
		// the film point and the first clear disk.
		if c.Diaphragm > 0 {
			shape = gfx.Iris{}
			r = max(film.Len(), float64(c.Lens[0].ClearRadius))
		}
		sum := 0.
		for i := range weights {
			weights[i] = 0
			for j := range 4 {
				u := (float64(i%16) + .25 + .5*float64(j%2)) / 16
				t := (float64(i/16) + .25 + .5*float64(j/2)) / 16
				nm := 0.
				if c.Spectral {
					nm = 445 + 70*float64(j)
				}
				weights[i] += c.pupilGain(film, pupilPoint(shape, field, u, t, r), gap, nm, stop)
			}
			sum += weights[i]
		}
		// A uniform component keeps every stratum reachable under field
		// variation, chromatic aberration and sub-bin clipping.
		cdf := 0.
		for i, w := range weights {
			mass := 1. / pupilBins
			if sum > 0 {
				mass = .875*w/sum + .125/pupilBins
			}
			cdf += mass
			putU32(data[4*(tile*pupilBins+i):], math.Float32bits(float32(cdf)))
		}
	}
	return data, nil
}
