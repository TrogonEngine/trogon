package rigid

import (
	"errors"
	"math"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/trogonengine/trogon/foundation/core/contracts/physics"
	"github.com/trogonengine/trogon/foundation/core/exact"
)

// AntiRoll couples two wheel indices on one axle. Rate is the load
// transferred per metre of differential compression, in N/m.
type AntiRoll struct {
	Left, Right int
	Rate        float32
}

// Vehicle adds spinning wheels, power and torque limits, Ackermann steering,
// anti-roll load transfer, rolling resistance and aerodynamic drag to Drive.
// Use one Vehicle per concurrently stepped car. Units are SI.
type Vehicle struct {
	Wheels                 []Wheel
	Bars                   []AntiRoll
	Inertia                float32 // kg m² per wheel
	MaxTorque, BrakeTorque float32 // N m per powered wheel and per brake
	MaxPower               float32 // watts per powered wheel, zero disables the cap
	Wheelbase              float32 // metres, zero for parallel steering
	RollingResistance      float32 // coefficient
	DragArea               float32 // drag coefficient times frontal area in m²
	samples                []suspension
}

type Pedals struct {
	Steer    float32 // steering angle at front axle midpoint, positive left
	Throttle float32 // -1 for reverse, +1 for forward
	Brake    float32 // 0 to 1
}

// WheelState is indexed like Vehicle.Wheels. Angle and AngularSpeed must
// persist between ticks. The remaining fields are outputs for suspension,
// wheel animation, audio and skid effects.
type WheelState struct {
	WheelContact
	Angle, AngularSpeed, Steering float32
	SlipSpeed                     float32 // tread minus road speed, m/s before traction
	TireForce                     vec     // world force in N, excluding normal load
}

// Step applies wheel forces before a fixed physics tick. As in Drive, the
// ray mask should select drivable ground and exclude the chassis.
func (v *Vehicle) Step(space physics.Space, b Body, input Pedals, mask uint32, dt float32, state []WheelState) error {
	if err := checkWheels(v.Wheels, dt, mask, len(state)); err != nil {
		return err
	}
	if !(v.Inertia > 0 && v.MaxTorque >= 0 && v.BrakeTorque >= 0 && v.MaxPower >= 0 && v.Wheelbase >= 0 &&
		v.RollingResistance >= 0 && v.DragArea >= 0 && mgl32.Abs(input.Throttle) <= 1 && input.Brake >= 0 && input.Brake <= 1 &&
		mgl32.Abs(input.Steer) < math.Pi/2 && b.Motion.Mass > 0) {
		return errors.New("rigid: invalid vehicle or controls")
	}
	for _, bar := range v.Bars {
		if bar.Left == bar.Right || min(bar.Left, bar.Right) < 0 || max(bar.Left, bar.Right) >= len(v.Wheels) || !(bar.Rate >= 0) {
			return errors.New("rigid: invalid anti-roll bar")
		}
	}
	if len(v.samples) < len(v.Wheels) {
		v.samples = make([]suspension, len(v.Wheels))
	}
	for i, w := range v.Wheels {
		angle := float32(0)
		if w.Steer {
			angle = input.Steer
			if v.Wheelbase > 0 {
				s, c := exact.Sincos(float64(angle))
				// Each wheel points tangent to a circle around the same
				// instantaneous turning centre on the rear axle.
				angle = float32(exact.Atan2(s*float64(v.Wheelbase), float64(c*float64(v.Wheelbase))+float64(s*float64(w.Mount[0]))))
			}
		}
		state[i].Steering = angle
		v.samples[i] = b.suspension(space, w, angle, mask)
	}
	for _, bar := range v.Bars {
		l, r := &v.samples[bar.Left], &v.samples[bar.Right]
		if !l.Grounded || !r.Grounded {
			continue
		}
		transfer := min(r.Load, max(-l.Load, float32(bar.Rate*(l.Compression-r.Compression))))
		l.Load += transfer
		r.Load -= transfer
	}
	share := b.Motion.Mass / float32(len(v.Wheels))
	pull := b.pull(space, len(v.Wheels))
	for i, w := range v.Wheels {
		s, q := v.samples[i], &state[i]
		q.WheelContact = s.WheelContact
		q.TireForce = vec{}
		q.SlipSpeed = 0
		omega := q.AngularSpeed
		if w.Powered {
			torque := v.MaxTorque
			if v.MaxPower > 0 {
				torque = min(torque, v.MaxPower/max(.001, mgl32.Abs(omega)))
			}
			omega += input.Throttle * torque * dt / v.Inertia
		}
		brake := float32(input.Brake*v.BrakeTorque) + float32(s.Load*v.RollingResistance*w.Radius)
		cap := dt * brake / v.Inertia
		if s.Grounded {
			// With what the tick's gravity adds, so that a brake that can
			// hold the car does.
			gain := float32(dot(pull, s.forward) * dt / share)
			speed := dot(s.velocity, s.forward) + gain
			// If both wheel and chassis could stop, this is the wheel
			// speed the brake must remove after the tyre impulse.
			stop := omega + speed*share*w.Radius/v.Inertia
			rolling := omega - min(cap, max(-cap, stop))
			slip := float32(w.Radius*rolling) - speed
			q.SlipSpeed = slip + gain
			// Match tread and road speeds using their combined inverse
			// mass, then limit the impulse by the friction circle.
			drive := slip / (dt * (1/share + w.Radius*w.Radius/v.Inertia))
			q.TireForce = s.friction(w.Grip, drive, share/(dt+.035), pull)
			omega -= dot(q.TireForce, s.forward) * dt * w.Radius / v.Inertia
			if err := space.ApplyForceAt(b.ID, madd(q.TireForce, s.normal, s.Load), s.Point); err != nil {
				return err
			}
		}
		// The contact may have saturated and changed the impulse needed
		// to lock the wheel. Never reverse its spin using the brake.
		omega -= min(cap, max(-cap, omega))
		q.AngularSpeed = omega
		q.Angle = float32(math.Remainder(float64(q.Angle+float32(omega*dt)), 2*math.Pi))
	}
	if v.DragArea > 0 {
		speed := b.Motion.LinearVelocity
		return space.ApplyForce(b.ID, scale(speed, -.5*1.225*v.DragArea*length(speed)))
	}
	return nil
}
