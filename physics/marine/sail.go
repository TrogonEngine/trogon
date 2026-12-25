// Package marine models sailing forces and water support in SI units.
package marine

import (
	"math"

	"github.com/go-gl/mathgl/mgl32"
)

// Rig integrates the longitudinal motion of a displacement hull. Steering
// supplies a course through the water. The trimmed sail's lift coefficient
// drops to zero inside the no-go angle. Drag models hull and wave resistance.
type Rig struct {
	Mass, Area, LinearDrag, QuadraticDrag float32
}

type Drive struct {
	Speed, Thrust, SideLoad float32
}

// Step receives world-space wind at the mast. Sheet is the deployed fraction
// of the sail. A furled sail coasts under drag alone.
func (r Rig) Step(d *Drive, dt float32, heading, wind mgl32.Vec2, sheet float32) {
	if d == nil || !(r.Mass > 0 && dt > 0 && dt <= .25 && heading.LenSqr() > 1e-8) {
		return
	}
	forward := heading.Normalize()
	across := mgl32.Vec2{-forward[1], forward[0]}
	apparent := wind.Sub(forward.Mul(d.Speed))
	air := apparent.Len()
	along, side := apparent.Dot(forward)/max(.001, air), apparent.Dot(across)/max(.001, air)
	pressure := .5 * 1.225 * max(0, r.Area) * max(0, min(1, sheet)) * air * air
	// Automatic trim. Lift contributes on a reach and drag downwind.
	fill := min(1, max(0, (along+.88)/.51))
	lift := fill * float32(math.Abs(float64(side)))
	d.Thrust = pressure * (.98*lift + .84*max(0, along))
	d.SideLoad = pressure * fill * side
	// Semi-implicit damping cannot drive the boat backwards in a gust.
	d.Speed = (max(0, d.Speed) + dt*d.Thrust/r.Mass) / (1 + dt*(max(0, r.LinearDrag)+max(0, r.QuadraticDrag)*max(0, d.Speed))/r.Mass)
}
