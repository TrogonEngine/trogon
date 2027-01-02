package effects

import (
	"fmt"
	"math"

	"github.com/go-gl/mathgl/mgl32"

	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
)

// Glow is a point light the effect casts on the scene, and on other
// particles whose Look takes light.
type Glow struct {
	Name   string     `json:"name"`
	Offset mgl32.Vec3 `json:"offset,omitzero"`
	// Color is linear RGB, Intensity multiplies it and Range is where the
	// light ends, in metres.
	Color     mgl32.Vec3 `json:"color"`
	Intensity float32    `json:"intensity"`
	Range     float32    `json:"range"`
	// Life is the length of the Over curve in ticks, after which the light is
	// out, or starts again with Loop. Zero shines until the Play stops, then
	// fades over a quarter of a second.
	Life uint32    `json:"life,omitzero"`
	Over []SizeKey `json:"over,omitempty"`
	Loop bool      `json:"loop,omitzero"`
	// Flicker is the share of the intensity that wavers, in [0, 1].
	Flicker float32 `json:"flicker,omitzero"`
	Shadows bool    `json:"shadows,omitzero"`
}

const glowFade = 15 // ticks

func (g *Glow) limits() []limit {
	return []limit{
		{"offset", 0, g.Offset[:], -maxExtent, maxExtent},
		{"color", 0, g.Color[:], 0, maxExtent},
		{"intensity", -1, []float32{g.Intensity}, 0, maxExtent},
		{"range", -1, []float32{g.Range}, 1e-3, maxExtent},
		{"flicker", -1, []float32{g.Flicker}, 0, 1},
	}
}

func (g *Glow) validate() error {
	if err := checkLimits(g.limits()); err != nil {
		return err
	}
	switch {
	case g.Life > maxTicks:
		return fmt.Errorf("life: %d ticks is outside 0 to %d", g.Life, maxTicks)
	case g.Life == 0 && (g.Loop || len(g.Over) > 0):
		return fmt.Errorf("life: loop and over need one")
	}
	return checkSizeKeys("over", g.Over)
}

// shine is the share of the intensity at a tick of the play.
func (g *Glow) shine(play *Play, id uint32, now float64) float32 {
	age := now - float64(play.Start)
	if age < 0 || play.Stop != 0 && play.Stop <= play.Start {
		return 0
	}
	k := float32(1)
	left := math.Inf(1)
	if play.Stop != 0 {
		left = float64(play.Stop) - now
	}
	if g.Life == 0 {
		k = float32(min(1, max(0, 1+left/glowFade)))
	} else {
		life := float64(g.Life)
		cycle := math.Floor(age / life)
		// A cycle that began before the stop runs to its end.
		if cycle > 0 && !g.Loop || left <= 0 && cycle*life >= float64(play.Stop-play.Start) {
			return 0
		}
		k = sizeAt(g.Over, float32(age/life-cycle))
	}
	if g.Flicker > 0 {
		// Smooth noise with a new value every six ticks.
		at := age / 6
		step := math.Floor(at)
		a, b := seed(id, uint64(step), math.MaxUint32, 0), seed(id, uint64(step)+1, math.MaxUint32, 0)
		u := at - step
		u *= u * (3 - 2*u)
		k *= 1 - g.Flicker*float32(a.unit()*(1-u)+b.unit()*u)
	}
	return k
}

func (g *Glow) append(p *gfx.FramePacket, play *Play, id uint32, now float64) {
	k := g.shine(play, id, now)
	if k <= 0 || g.Intensity == 0 {
		return
	}
	p.Lights = append(p.Lights, gfx.Light{
		Type: gfx.LightPoint, Position: play.at(now).apply(g.Offset),
		Color: g.Color, Intensity: g.Intensity * k, Range: g.Range, Shadows: g.Shadows,
	})
}
