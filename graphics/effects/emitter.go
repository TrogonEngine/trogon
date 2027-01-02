// Package effects samples presentation-only CPU emitters. Particle
// phases follow the host's simulation clock without owning any RNG state.
package effects

import (
	"github.com/go-gl/mathgl/mgl32"

	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
)

// Emitter describes a continuous source with a uniform initial spread,
// velocity jitter and constant acceleration. Durations are in ticks at 60 Hz.
type Emitter struct {
	ID                                             uint32
	Layer                                          int32
	Count                                          int
	Lifetime                                       uint32
	Origin, Spread, Velocity, Jitter, Acceleration mgl32.Vec3
	Start, End                                     mgl32.Vec2
	Color                                          mgl32.Vec4
}

func noise(x uint32) float32 {
	x ^= x >> 16
	x *= 0x7feb352d
	x ^= x >> 15
	x *= 0x846ca68b
	x ^= x >> 16
	return float32(x>>8)*(2.0/(1<<24)) - 1
}

// Append adds Count billboards to p at the given simulation tick and fractional
// tick alpha in [0, 1). A nonpositive Count or a zero Lifetime disables emission.
func (e Emitter) Append(p *gfx.FramePacket, tick uint64, alpha float32) {
	if e.Lifetime == 0 || e.Count <= 0 {
		return
	}
	half := float32(e.Lifetime) / 120
	center := e.Origin.Add(e.Velocity.Mul(half)).Add(e.Acceleration.Mul(.5 * half * half))
	for i := range e.Count {
		seed := e.ID*0x9e3779b9 + uint32(i)*7
		age := float32((tick%uint64(e.Lifetime)+uint64(seed%e.Lifetime))%uint64(e.Lifetime)) + alpha
		u := age / float32(e.Lifetime)
		t := age / 60
		pos := e.Origin
		for j := range 3 {
			pos[j] += e.Spread[j]*noise(seed+uint32(j)+1) + (e.Velocity[j]+e.Jitter[j]*noise(seed+uint32(j)+4))*t + .5*e.Acceleration[j]*t*t
		}
		color := e.Color
		color[3] *= 4 * u * (1 - u)
		p.Billboards = append(p.Billboards, gfx.Billboard{Position: pos, Center: center, Emitter: e.ID, Layer: e.Layer, HalfSize: e.Start.Mul(1 - u).Add(e.End.Mul(u)), Color: color})
	}
}
