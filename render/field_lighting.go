package render

import (
	"math"

	"github.com/go-gl/mathgl/mgl32"
)

// SignedDistance interpolates the object-space field. Outside its grid
// it returns a conservative distance to the grid box, useful for stepping
// rays towards a mesh fully enclosed by the grid.
func (f *LiquidField) SignedDistance(p mgl32.Vec3) float32 {
	q := p.Sub(f.Min).Mul(1 / f.Cell)
	var outside mgl32.Vec3
	for j, n := range f.Size {
		outside[j] = q[j] - max(0, min(q[j], float32(n-1)))
	}
	if outside.LenSqr() > 0 {
		return outside.Len() * f.Cell
	}
	return f.sampleGrid(q)
}

// SoftShadow traces a cone towards a light through a closed mesh field.
// Return values range from fully occluded (0) to open (1). The slope is
// the tangent of the light's angular radius. Use zero for a hard shadow.
func (f *LiquidField) SoftShadow(p, toward mgl32.Vec3, reach, slope float32) float32 {
	if !(reach > 0 && toward.LenSqr() > 0) {
		return 1
	}
	d := toward.Normalize()
	eps := f.Cell * .08
	open := float32(1)
	for i, t := 0, float32(0); i < 192 && t < reach; i++ {
		pos := p.Add(d.Mul(t))
		dist := f.sampleSolid(pos)
		if dist == math.MaxFloat32 {
			// A grid boundary is not an occluder. Skip the empty space
			// without counting it towards the penumbra.
			t += max(eps, f.SignedDistance(pos))
			continue
		}
		if dist <= eps {
			return 0
		}
		if slope > 0 && t > 0 {
			open = min(open, dist/(slope*t))
		}
		t += max(eps, dist*.8)
	}
	return open
}

// AmbientVisibility averages cosine-weighted directions over the hemisphere.
// The origin must be in the field's local coordinates.
func (f *LiquidField) AmbientVisibility(p, normal mgl32.Vec3, reach float32) float32 {
	if !(normal.LenSqr() > 0 && reach > 0) {
		return 1
	}
	n := normal.Normalize()
	axis := mgl32.Vec3{1, 0, 0}
	if math.Abs(float64(n[0])) > .8 {
		axis = mgl32.Vec3{0, 1, 0}
	}
	u := n.Cross(axis).Normalize()
	v := n.Cross(u)
	var sum float32
	const count = 16
	for i := range count {
		r2 := (float64(i) + .5) / count
		y, x := math.Sincos(float64(i) * 2.399963229728653)
		d := u.Mul(float32(x)).Add(v.Mul(float32(y))).Mul(float32(math.Sqrt(r2))).Add(n.Mul(float32(math.Sqrt(1 - r2))))
		sum += f.SoftShadow(p, d, reach, 0)
	}
	return sum / count
}

// FieldLighting samples an ambient term and a distant light. All positions
// and directions share the mesh field's coordinates. Sample can be passed
// directly to surfaces.BakeLightmap. Reach bounds both visibility queries.
type FieldLighting struct {
	Field                  *LiquidField
	Ambient, Light, Toward mgl32.Vec3
	Reach, Slope           float32
}

func (l FieldLighting) Sample(p, n mgl32.Vec3) (radiance, direction mgl32.Vec3) {
	if n.LenSqr() == 0 {
		return
	}
	n = n.Normalize()
	start := p.Add(n.Mul(l.Field.Cell * .55))
	if l.Ambient.LenSqr() > 0 {
		radiance = l.Ambient.Mul(l.Field.AmbientVisibility(start, n, l.Reach))
	}
	if l.Light.LenSqr() > 0 && l.Toward.Dot(n) > 0 {
		d := l.Toward.Normalize()
		direct := l.Light.Mul(n.Dot(d) * l.Field.SoftShadow(start, d, l.Reach, l.Slope))
		radiance = radiance.Add(direct)
		if weight := radiance.Len(); weight > 0 {
			direction = d.Mul(direct.Len() / weight)
		}
	}
	return
}
