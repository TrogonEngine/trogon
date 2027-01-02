//god3:sim

package physics

import (
	"math"
	"uuid"

	"github.com/go-gl/mathgl/mgl32"

	"github.com/trogonengine/trogon/foundation/core"
)

// MassProperties describes uniform-density parts in the collider's local
// frame. Inertia is about Center, in kg m². Volume is in cubic metres.
// Overlapping pieces contribute mass independently.
type MassProperties struct {
	Volume  float64
	Center  mgl32.Vec3
	Inertia mgl32.Mat3
}

// MassProperties computes the volume-weighted centre and full inertia tensor.
// Assign Center plus the collider offset to a rigid.Body used for attachments.
func (parts Compound) MassProperties(mass float32) (MassProperties, error) {
	if !(mass > 0 && finite(mass)) {
		return MassProperties{}, core.Codef(core.CodeInvalid, "physics: invalid compound mass")
	}
	c, err := buildCompound(uuid.UUID{}, parts)
	if err != nil {
		return MassProperties{}, err
	}
	p := c.mass
	for i := range p.Inertia {
		p.Inertia[i] *= mass
		if !finite(p.Inertia[i]) {
			return MassProperties{}, core.Codef(core.CodeInvalid, "physics: non-finite compound inertia")
		}
	}
	return p, nil
}

// Use six times the volume throughout. A fan from any vertex of a convex
// hull to its triangular faces partitions the solid into tetrahedra.
// Combining their central moments avoids subtracting large raw moments
// when a small shape is far from the entity origin.
type volumeMoments struct {
	weight float64
	center [3]float64
	cov    [3][3]float64
}

// Round both products before subtraction, including on FMA hardware.
func minor2(a, b, c, d float64) float64 {
	return float64(a*d) - float64(b*c)
}

func (m *volumeMoments) addHull(p []vec3, faces []convexFace) {
	for _, f := range faces {
		if f.a == 0 || f.b == 0 || f.c == 0 {
			continue
		}
		var a, b, c, mean, delta [3]float64
		for i := range 3 {
			o := float64(p[0][i])
			a[i], b[i], c[i] = float64(p[f.a][i])-o, float64(p[f.b][i])-o, float64(p[f.c][i])-o
			mean[i] = float64((a[i] + b[i] + c[i]) * .25)
			delta[i] = o + mean[i] - m.center[i]
		}
		w := math.Abs(float64(a[0]*minor2(b[1], b[2], c[1], c[2])) +
			float64(a[1]*minor2(b[2], b[0], c[2], c[0])) +
			float64(a[2]*minor2(b[0], b[1], c[0], c[1])))
		if w == 0 {
			continue
		}
		total := m.weight + w
		for i := range 3 {
			m.center[i] += float64(delta[i] * (w / total))
			for j := i; j < 3; j++ {
				// Covariance of a uniform tetrahedron is the sum of
				// outer products about its centroid divided by 20.
				local := (float64(a[i]*a[j]) + float64(b[i]*b[j]) + float64(c[i]*c[j]) - float64(4*mean[i]*mean[j])) / 20
				m.cov[i][j] += float64(w*local) + float64((m.weight*w/total)*delta[i]*delta[j])
			}
		}
		m.weight = total
	}
}

func (m *volumeMoments) properties() (MassProperties, bool) {
	p := MassProperties{Volume: m.weight / 6}
	if !(m.weight > 0) {
		return p, false
	}
	for i := range 3 {
		p.Center[i] = float32(m.center[i])
		j, k := (i+1)%3, (i+2)%3
		p.Inertia[i*4] = float32((m.cov[j][j] + m.cov[k][k]) / m.weight)
		for j := i + 1; j < 3; j++ {
			v := float32(-m.cov[i][j] / m.weight)
			p.Inertia[3*i+j], p.Inertia[3*j+i] = v, v
		}
	}
	_, _, ok := p.inverse(1, 0)
	return p, finite3(p.Center) && ok
}

// Remove locked rows and columns before inversion. Zeroing rows of an
// unconstrained inverse would keep coupling through the locked axes.
func (p *MassProperties) inverse(mass float32, locked uint8) (diag, off vec3, ok bool) {
	t := p.Inertia
	a, b, c := float64(t[0]), float64(t[4]), float64(t[8])
	x, y, z := float64(t[1]), float64(t[2]), float64(t[5])
	if locked&1 != 0 {
		a, x, y = 1, 0, 0
	}
	if locked&2 != 0 {
		b, x, z = 1, 0, 0
	}
	if locked&4 != 0 {
		c, y, z = 1, 0, 0
	}
	xx, yy, zz := minor2(b, z, z, c), minor2(a, y, y, c), minor2(a, x, x, b)
	xy, xz, yz := minor2(y, x, c, z), minor2(x, y, b, z), minor2(x, a, z, y)
	det := float64(a*xx) + float64(x*xy) + float64(y*xz)
	if !(det > 0 && xx > 0 && yy > 0 && zz > 0) {
		return diag, off, false
	}
	scale := 1 / (det * float64(mass))
	diag = vec3{float32(xx * scale), float32(yy * scale), float32(zz * scale)}
	off = vec3{float32(xy * scale), float32(xz * scale), float32(yz * scale)}
	for i := range 3 {
		if !finite(t[i*4] * mass) {
			return diag, off, false
		}
		if locked>>i&1 != 0 {
			diag[i] = 0
		} else if !(diag[i] > 0) {
			return diag, off, false
		}
	}
	return diag, off, finite3(diag) && finite3(off)
}

// off holds the symmetric xy, xz and yz entries.
func tensorProduct(diag, off, v vec3) vec3 {
	r := vec3{float32(diag[0] * v[0]), float32(diag[1] * v[1]), float32(diag[2] * v[2])}
	if off != (vec3{}) {
		r[0] += float32(off[0]*v[1]) + float32(off[1]*v[2])
		r[1] += float32(off[0]*v[0]) + float32(off[2]*v[2])
		r[2] += float32(off[1]*v[0]) + float32(off[2]*v[1])
	}
	return r
}
