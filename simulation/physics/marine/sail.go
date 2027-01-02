//god3:sim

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
	if d == nil || !(r.Mass > 0 && dt > 0 && dt <= .25 && dot2(heading, heading) > 1e-8) {
		return
	}
	forward := heading.Mul(1 / float32(math.Sqrt(float64(dot2(heading, heading)))))
	across := mgl32.Vec2{-forward[1], forward[0]}
	apparent := mgl32.Vec2{wind[0] - float32(forward[0]*d.Speed), wind[1] - float32(forward[1]*d.Speed)}
	air := float32(math.Sqrt(float64(dot2(apparent, apparent))))
	along, side := dot2(apparent, forward)/max(.001, air), dot2(apparent, across)/max(.001, air)
	pressure := .5 * 1.225 * max(0, r.Area) * max(0, min(1, sheet)) * air * air
	// Automatic trim. Lift contributes on a reach and drag downwind.
	fill := min(1, max(0, (along+.88)/.51))
	lift := fill * float32(math.Abs(float64(side)))
	d.Thrust = pressure * (float32(.98*lift) + float32(.84*max(0, along)))
	d.SideLoad = pressure * fill * side
	// Semi-implicit damping cannot drive the boat backwards in a gust.
	drag := max(0, r.LinearDrag) + float32(max(0, r.QuadraticDrag)*max(0, d.Speed))
	d.Speed = (max(0, d.Speed) + dt*d.Thrust/r.Mass) / (1 + dt*drag/r.Mass)
}
