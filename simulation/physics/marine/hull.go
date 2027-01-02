//god3:sim

package marine

import (
	"errors"
	"math"
	"uuid"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/trogonengine/trogon/foundation/core/contracts/physics"
	"github.com/trogonengine/trogon/foundation/core/exact"
)

// Load is a world-space force in newtons and a moment in N m about the
// hull's centre of mass. Use Add for multiple sails on one hull.
type Load struct {
	Force, Torque vec
}

func (l Load) Add(r Load) Load {
	return Load{add(l.Force, r.Force), add(l.Torque, r.Torque)}
}

// SailLoad integrates two-sided aerodynamic pressure over deformed panels.
// Positions and previous positions are world metres one cloth step apart,
// including pinned nodes. Pass nil prev for a stationary sail. Faces index
// pos. Wind is the air velocity at the mast in m/s. center is world-space.
func SailLoad(pos, prev []vec, faces [][3]int, wind, center vec, dt, coefficient float32) (l Load) {
	if !(coefficient > 0) || (prev != nil && (len(prev) != len(pos) || !(dt > 0))) {
		return
	}
	for _, f := range faces {
		a, b, c := pos[f[0]], pos[f[1]], pos[f[2]]
		n := cross(sub(b, a), sub(c, a))
		twiceArea := length(n)
		if twiceArea < 1e-8 {
			continue
		}
		n = scale(n, 1/twiceArea)
		flow := wind
		if prev != nil {
			moved := add(add(sub(a, prev[f[0]]), sub(b, prev[f[1]])), sub(c, prev[f[2]]))
			flow = madd(flow, moved, -1/(3*dt))
		}
		speed := dot(flow, n)
		// Dynamic pressure times projected area with air at 1.225 kg/m³.
		force := scale(n, .25*1.225*coefficient*twiceArea*speed*mgl32.Abs(speed))
		arm := sub(scale(add(add(a, b), c), 1.0/3), center)
		l.Force = add(l.Force, force)
		l.Torque = add(l.Torque, cross(arm, force))
	}
	return
}

// BuoyantBody provides the pose and attachment velocities of a hull and
// applies buoyancy at the submerged samples. A rigid.Body satisfies it.
type BuoyantBody interface {
	Pose() (uuid.UUID, mgl32.Vec3, mgl32.Quat)
	Point(mgl32.Vec3) (mgl32.Vec3, mgl32.Vec3)
	Displace(physics.Space, []physics.Pontoon, func(float32, float32) (float32, bool), mgl32.Vec3, float32, float32, func(float32, float32, float32)) error
}

// Hull couples a sail load to a buoyant rigid body with independent keel
// and rudder loads. Local bow is -Z, starboard +X. Keel and Rudder are local
// attachment positions. Drag coefficients multiply squared speed (kg/m).
// Foil forces are horizontal and only act below the sampled waterline.
type Hull struct {
	Floats                            []physics.Pontoon
	Keel, Rudder                      vec
	ForwardDrag, KeelDrag, RudderDrag float32
	Density, FloatDrag                float32
}

// Apply before the fixed physics step. Steering in radians rotates the
// rudder normal about Y. Pass a RippleGrid's HeightAt and Displace methods
// for two-way surface interaction, or nil displaced for a prescribed ocean.
func (h Hull) Apply(space physics.Space, b BuoyantBody, sail Load, steering float32, current vec, surface func(x, z float32) (float32, bool), displaced func(x, z, volume float32)) error {
	if b == nil || !(h.ForwardDrag >= 0 && h.KeelDrag >= 0 && h.RudderDrag >= 0 && mgl32.Abs(steering) <= math.Pi/2) {
		return errors.New("marine: invalid hull or steering")
	}
	id, com, rotation := b.Pose()
	forward := rotate(rotation, vec{0, 0, -1})
	forward[1] = 0
	if dot(forward, forward) > 1e-8 {
		forward = normalize(forward)
		right := vec{-forward[2], 0, forward[0]}
		foil := func(local, axis vec, drag float32) {
			if drag == 0 || surface == nil {
				return
			}
			point, v := b.Point(local)
			height, ok := surface(point[0], point[2])
			if !ok || height <= point[1] {
				return
			}
			u := dot(sub(current, v), axis)
			force := scale(axis, drag*u*mgl32.Abs(u))
			sail = sail.Add(Load{force, cross(sub(point, com), force)})
		}
		foil(h.Keel, forward, h.ForwardDrag)
		foil(h.Keel, right, h.KeelDrag)
		sn, cs := exact.Sincos(float64(steering))
		foil(h.Rudder, madd(scale(right, float32(cs)), forward, float32(sn)), h.RudderDrag)
	}
	if err := b.Displace(space, h.Floats, surface, current, h.Density, h.FloatDrag, displaced); err != nil {
		return err
	}
	if err := space.ApplyForce(id, sail.Force); err != nil {
		return err
	}
	return space.ApplyTorque(id, sail.Torque)
}
