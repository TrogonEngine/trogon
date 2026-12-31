package rules

import (
	"github.com/trogonengine/trogon/examples/livego/controls"
	"github.com/trogonengine/trogon/examples/livego/state"
)

// Steer and Lift share a source file, but each has its own worker.
func Steer(m state.Motion) state.Motion {
	m.X = clamp(m.X+controls.HorizontalSpeed(m.Left, m.Right), .1, .9)
	return m
}

func Lift(m state.Motion) state.Motion {
	m.VY += .0006
	if m.Climb {
		m.VY -= .0014
	}
	m.VY = clamp(m.VY, -.009, .009)
	m.Y += m.VY
	if m.Y > .73 || m.Y < .12 {
		m.VY = 0
		m.Y = clamp(m.Y, .12, .73)
	}
	return m
}

// Changing this helper updates both workers.
func clamp(value, low, high float64) float64 {
	return max(low, min(high, value))
}
