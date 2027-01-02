package render

import (
	"math"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
)

// Use the RMS area of the three principal projections, omitting the
// common factor 2*pi. This weights broad, translucent splats by coverage.
func splatArea(scale mgl32.Vec3) float64 {
	a, b, c := float64(scale[0]), float64(scale[1]), float64(scale[2])
	return math.Sqrt((a*a*b*b + b*b*c*c + c*c*a*a) / 3)
}

type splatMoments struct {
	weight       float64
	mean         [3]float64
	covariance   [3][3]float64
	tint         mgl32.Vec3
	bands        []mgl32.Vec3
	surface      *gfx.GaussianMaterial
	incompatible bool
}

// Merge a distribution with its internal variance, not just its centre.
func (m *splatMoments) add(g Gaussian, mass float64) {
	if mass <= 0 {
		return
	}
	total := m.weight + mass
	f := mass / total
	var delta [3]float64
	rot := g.Rotation
	if rot == (mgl32.Quat{}) {
		rot = mgl32.QuatIdent()
	}
	basis := rot.Normalize().Mat4()
	for i := range 3 {
		delta[i] = float64(g.Position[i]) - m.mean[i]
		m.mean[i] += f * delta[i]
	}
	for i := range 3 {
		for j := range 3 {
			var cov float64
			for k := range 3 {
				sigma := float64(g.Scale[k])
				cov += float64(basis[4*k+i]) * float64(basis[4*k+j]) * sigma * sigma
			}
			m.covariance[i][j] = (1-f)*m.covariance[i][j] + f*cov + f*(1-f)*delta[i]*delta[j]
		}
	}
	if m.weight == 0 {
		if g.Material != nil {
			m.surface = &gfx.GaussianMaterial{}
		}
		m.bands = make([]mgl32.Vec3, len(g.SH))
	} else if len(m.bands) != len(g.SH) || len(g.SH) > 0 && g.Color.Vec3() != m.tint {
		m.incompatible = true
	}
	if (m.surface == nil) != (g.Material == nil) {
		m.incompatible = true
	}
	if u, v := m.surface, g.Material; u != nil && v != nil {
		u.Normal = u.Normal.Add(v.Normal.Normalize().Sub(u.Normal).Mul(float32(f)))
		u.Diffuse = u.Diffuse.Add(v.Diffuse.Sub(u.Diffuse).Mul(float32(f)))
		u.Roughness += (v.Roughness - u.Roughness) * float32(f)
	}
	tint := g.Color.Vec3()
	m.tint = m.tint.Add(tint.Sub(m.tint).Mul(float32(f)))
	if !m.incompatible {
		for i, v := range g.SH {
			m.bands[i] = m.bands[i].Add(v.Sub(m.bands[i]).Mul(float32(f)))
		}
	}
	m.weight = total
}

// Jacobi rotations diagonalize the symmetric covariance. Keeping the
// product of rotations also preserves a right-handed ellipsoid frame.
func (m *splatMoments) ellipsoid() Gaussian {
	a := m.covariance
	v := [3][3]float64{{1, 0, 0}, {0, 1, 0}, {0, 0, 1}}
	for range 8 {
		changed := false
		for _, pair := range [3][2]int{{0, 1}, {0, 2}, {1, 2}} {
			p, q := pair[0], pair[1]
			if math.Abs(a[p][q]) <= 1e-14*math.Sqrt(math.Abs(a[p][p]*a[q][q])) {
				continue
			}
			changed = true
			s, c := math.Sincos(.5 * math.Atan2(2*a[p][q], a[q][q]-a[p][p]))
			for i := range 3 {
				a[i][p], a[i][q] = c*a[i][p]-s*a[i][q], s*a[i][p]+c*a[i][q]
				v[i][p], v[i][q] = c*v[i][p]-s*v[i][q], s*v[i][p]+c*v[i][q]
			}
			for i := range 3 {
				a[p][i], a[q][i] = c*a[p][i]-s*a[q][i], s*a[p][i]+c*a[q][i]
			}
			a[p][q], a[q][p] = 0, 0
		}
		if !changed {
			break
		}
	}
	var g Gaussian
	axes := mgl32.Ident4()
	for i := range 3 {
		g.Position[i] = float32(m.mean[i])
		g.Scale[i] = float32(math.Sqrt(max(1e-24, a[i][i])))
		for j := range 3 {
			axes[4*i+j] = float32(v[j][i])
		}
	}
	g.Rotation = mgl32.Mat4ToQuat(axes).Normalize()
	g.Color = m.tint.Vec4(float32(min(1, m.weight/splatArea(g.Scale))))
	g.SH = m.bands
	if m.surface != nil && m.surface.Normal.LenSqr() > 1e-10 {
		surface := *m.surface
		surface.Normal = surface.Normal.Normalize()
		g.Material = &surface
	} else if m.surface != nil {
		m.incompatible = true
	}
	return g
}
