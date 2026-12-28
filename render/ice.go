package render

import (
	"errors"
	"math"

	"github.com/go-gl/mathgl/mgl32"
)

// IceThickness is thickness in metres. Ice is stored as liquid equivalent
// so the pond stage does not jump when the water changes phase.
func (c WaterCell) IceThickness() float32 { return c.Ice / .917 }

// StepIce integrates a prescribed local surface temperature in °C over
// seconds. Cooling follows a conduction-limited square-root growth law.
// Shaded banks can thaw later than sunlit water. Advance between flow ticks.
func (h *Catchment) StepIce(seconds float32, temperature func(x, z float32) float32) error {
	if h.n < 2 || temperature == nil || !(seconds >= 0 && seconds <= 86400) {
		return errors.New("render: invalid pond ice update")
	}
	for i := range h.cells {
		t := temperature(h.Min[0]+float32(i%h.n)*h.spacing, h.Min[1]+float32(i/h.n)*h.spacing)
		if !(mgl32.Abs(t) < 1000) {
			return errors.New("render: invalid pond temperature")
		}
		h.work[i].water = t
	}
	if seconds == 0 {
		return nil
	}
	for i := range h.cells {
		c := &h.cells[i]
		t := h.work[i].water
		if t < 0 && c.Depth > 0 {
			// Snow insulates the ice. Moving water limits new ice formation.
			cooling := float64(-t*seconds) / float64(1+20*c.SnowHeight()+4*c.Velocity.LenSqr())
			old := float64(c.IceThickness())
			grow := float32((math.Sqrt(old*old+1.34e-8*cooling) - old) * .917)
			freeze := min(c.Depth, grow)
			c.Ice += freeze
			c.Depth -= freeze
		} else if t > 0 && c.Ice > 0 {
			melt := min(c.Ice, t*seconds*1.2e-6)
			c.Ice -= melt
			c.Depth += melt
		}
	}
	// A dry or completely frozen column cannot carry residual face flux.
	for i := range h.cells {
		c := &h.cells[i]
		for k, step := range [2]int{1, h.n} {
			if i+step >= len(h.cells) || k == 0 && i%h.n == h.n-1 {
				continue
			}
			b := h.cells[i+step]
			if c.Depth == 0 && c.Ice > 0 || b.Depth == 0 && b.Ice > 0 {
				c.Flux[k], c.Velocity[k] = 0, 0
			}
		}
	}
	return nil
}
