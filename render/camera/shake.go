package camera

import "github.com/go-gl/mathgl/mgl32"

// Shake shakes a camera after hits and explosions. It dies away by itself.
type Shake struct {
	// Move and Turn are the strongest shake, in metres and radians. Set both
	// to 0 for players who turned camera shake off.
	Move, Turn float32
	// Seconds is how long the strongest shake lasts. 0 means 1.
	Seconds float32

	level float32
	clock float64
}

// Hit adds to the shake. 1 is the strongest, also after several hits.
func (s *Shake) Hit(strength float32) { s.level = min(s.level+max(strength, 0), 1) }

// Update moves the shake on by dt seconds and returns the shaken pose. Keep
// the unshaken one for the next frame.
func (s *Shake) Update(p Pose, dt float32) Pose {
	if s.level <= 0 {
		return p
	}
	seconds := s.Seconds
	if seconds <= 0 {
		seconds = 1
	}
	// Squared, so that small hits are felt less and the end is soft.
	power := float32(s.level * s.level)
	s.level = max(s.level-dt/seconds, 0)
	if s.level == 0 {
		s.clock = 0
	} else {
		s.clock += float64(dt)
	}
	// Two waves a channel whose lengths do not fit into each other.
	wave := func(channel float64) float32 {
		a, _ := sincos(float64(s.clock*(61+float64(7*channel))) + channel)
		b, _ := sincos(float64(s.clock*(97+float64(11*channel))) + float64(2*channel))
		return float32(power * (a + b) / 2)
	}
	move, turn := s.Move, s.Turn
	p.Position = add(p.Position, rotate(p.Rotation, mgl32.Vec3{1, 0, 0}), float32(move*wave(1)))
	p.Position = add(p.Position, rotate(p.Rotation, mgl32.Vec3{0, 1, 0}), float32(move*wave(2)))
	p.Rotation = tilt(p.Rotation, mgl32.Vec3{
		float32(turn*wave(3)) / 2, float32(turn*wave(4)) / 2, float32(turn*wave(5)) / 2,
	})
	return p
}
