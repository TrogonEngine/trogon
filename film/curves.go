package film

import (
	"fmt"
	"math"

	"github.com/go-gl/mathgl/mgl32"
)

// Interpolation controls the segments between keys. A cut always holds
// the preceding value until the cut frame.
type Interpolation string

const (
	Linear Interpolation = ""
	Ease   Interpolation = "ease"
	Smooth Interpolation = "smooth"
)

// Tangent values are derivatives in value units per source frame.
// On a Retime track the independent variable is the output frame.
type Tangent struct{ In, Out mgl32.Vec4 }

func (t Track) rotation() bool { return t.Kind == ActorRotation || t.Kind == JointRotation }

func (t Track) validateCurve() error {
	n := len(t.Keys)
	if t.Interpolation != Linear && t.Interpolation != Ease && (t.Interpolation != Smooth || t.rotation()) {
		return fmt.Errorf("invalid interpolation for %s", t.Kind)
	}
	if len(t.Tangents) > 0 && (t.Interpolation != Smooth || len(t.Tangents) != n) {
		return fmt.Errorf("tangents require one entry per smooth key")
	}
	for _, k := range t.Tangents {
		if k != nil && !(k.In.LenSqr() < 1e20 && k.Out.LenSqr() < 1e20) {
			return fmt.Errorf("invalid tangent")
		}
	}
	if len(t.Turns) > 0 && (len(t.Turns) != n-1 || !t.rotation()) {
		return fmt.Errorf("turns require one entry per rotation interval")
	}
	for _, turns := range t.Turns {
		if turns < -4096 || turns > 4096 {
			return fmt.Errorf("excessive rotation")
		}
	}
	if !(t.SpinAxis.LenSqr() < 1e20) || !t.rotation() && t.SpinAxis != (mgl32.Vec3{}) {
		return fmt.Errorf("invalid spin axis")
	}
	if t.Kind == Retime && t.Keys[0].Frame != 0 {
		return fmt.Errorf("source time must start at output frame zero")
	}
	for _, k := range t.Keys {
		if t.rotation() && !(k.Value.LenSqr() > 1e-12) {
			return fmt.Errorf("zero orientation")
		}
		if t.Kind == Retime && !(k.Value[0] >= 0 && k.Value[0] < 1<<31) {
			return fmt.Errorf("invalid source frame")
		}
	}
	return nil
}

func (t Track) crossedCut(a, b float64) bool {
	for _, k := range t.Keys {
		x := float64(k.Frame)
		if k.Cut && (x > min(a, b) && x <= max(a, b) || x == 0 && a == 0 && b < 1) {
			return true
		}
	}
	return false
}

// Use the weighted harmonic mean of the neighbouring slopes. A sign
// change, a hold or a cut brings the automatic curve to rest.
func (t Track) slope(i int, out bool) mgl32.Vec4 {
	if len(t.Tangents) > 0 && t.Tangents[i] != nil {
		if out {
			return t.Tangents[i].Out
		}
		return t.Tangents[i].In
	}
	var slope mgl32.Vec4
	if i == 0 || i+1 == len(t.Keys) || t.Keys[i].Cut || t.Keys[i+1].Cut {
		return slope
	}
	a, b, c := t.Keys[i-1], t.Keys[i], t.Keys[i+1]
	left, right := float32(b.Frame-a.Frame), float32(c.Frame-b.Frame)
	u, v := b.Value.Sub(a.Value).Mul(1/left), c.Value.Sub(b.Value).Mul(1/right)
	w1, w2 := 2*right+left, 2*left+right
	for axis := range slope {
		if u[axis]*v[axis] > 0 {
			slope[axis] = (w1 + w2) / (w1/u[axis] + w2/v[axis])
		}
	}
	return slope
}

func (t Track) hermite(i int, u float32) mgl32.Vec4 {
	a, b := t.Keys[i], t.Keys[i+1]
	length := float32(b.Frame - a.Frame)
	m0, m1 := t.slope(i, true).Mul(length), t.slope(i+1, false).Mul(length)
	// Lens and time controls must remain between their keyed endpoints,
	// including when an editor supplies a very steep tangent.
	switch t.Kind {
	case Focal, Focus, Aperture, Retime:
		limit := 3 * (b.Value[0] - a.Value[0])
		lo, hi := min(0, limit), max(0, limit)
		m0[0], m1[0] = min(hi, max(lo, m0[0])), min(hi, max(lo, m1[0]))
	}
	v := 1 - u
	return a.Value.Add(b.Value.Sub(a.Value).Mul(u * u * (1 + 2*v))).Add(m0.Mul(u * v * v)).Sub(m1.Mul(u * u * v))
}

func orientation(v mgl32.Vec4) mgl32.Quat {
	return mgl32.Quat{W: v[3], V: v.Vec3()}.Normalize()
}

func (t Track) orientation(i int, u float32) mgl32.Vec4 {
	a, b := orientation(t.Keys[i].Value), orientation(t.Keys[i+1].Value)
	d := a.Conjugate().Mul(b)
	if d.W < 0 {
		d.W, d.V = -d.W, d.V.Mul(-1)
	}
	length := d.V.Len()
	angle := 2 * math.Atan2(float64(length), float64(d.W))
	if len(t.Turns) > 0 {
		angle += 2 * math.Pi * float64(t.Turns[i])
	}
	axis := d.V
	if length < 1e-7 {
		axis = t.SpinAxis
		if axis.LenSqr() < 1e-12 {
			axis = mgl32.Vec3{0, 1, 0}
		}
	}
	q := a.Mul(mgl32.QuatRotate(float32(float64(u)*angle), axis.Normalize()))
	return q.V.Vec4(q.W)
}

// Replace the orientation of a TRS matrix, retaining its translation,
// axis scales and handedness. Put any reflection on the local X axis.
func setOrientation(m *mgl32.Mat4, value mgl32.Vec4) {
	rot := orientation(value).Mat4()
	mirrored := m.Det() < 0
	for i := range 3 {
		scale := m.Col(i).Vec3().Len()
		if mirrored && i == 0 {
			scale = -scale
		}
		for j := range 3 {
			m[4*i+j] = rot[4*i+j] * scale
		}
	}
}
