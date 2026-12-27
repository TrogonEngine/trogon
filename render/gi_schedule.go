package render

import (
	"github.com/go-gl/mathgl/mgl32"
	"github.com/trogonengine/trogon/core/contracts/gfx"
)

// GIWork describes the indirect representation and scheduled budget of
// the latest automatic update. Triangle savings count repeated instances.
type GIWork struct {
	Authored, Simplified, TrianglesSaved int
	ProbeBudget                          int
	Regions, Probes                      int
}

func (r *Renderer) GIWork() GIWork {
	if !r.autoGI.active || r.low() {
		return GIWork{}
	}
	return r.autoGI.work
}

type giLighting struct {
	sun, moon      directionalState
	lamps          mgl32.Vec3
	age, remaining int
}

type directionalState struct{ direction, color mgl32.Vec3 }

func directionalNow(l *gfx.DirectionalLight) directionalState {
	if l.Direction.LenSqr() == 0 {
		return directionalState{}
	}
	return directionalState{l.Direction.Normalize(), l.Color}
}

// changed tells whether the light turned by 10 degrees or changed colour.
func (s *directionalState) changed(last *directionalState) bool {
	return significantLight(s.color, last.color) ||
		s.color.LenSqr() > .0025 && s.direction.Dot(last.direction) < .98480775
}

func significantLight(a, b mgl32.Vec3) bool {
	// A 20 percent relative change, with a floor to ignore faint night noise.
	return a.Sub(b).LenSqr() > .04*max(a.LenSqr(), b.LenSqr(), .0025)
}

func (l *giLighting) schedule(c GIConfig, p *gfx.FramePacket, probes int) int {
	if c.BurstProbeBudget <= c.ProbeBudget {
		*l = giLighting{}
		return c.ProbeBudget
	}
	var lamps mgl32.Vec3
	for i := range p.Lights {
		light := &p.Lights[i]
		lamps = lamps.Add(light.Color.Mul(light.Intensity))
	}
	sun, moon := directionalNow(&p.Sun), directionalNow(&p.Moon)
	// Accumulate smooth motion over eight updates, so rapid time lapses can
	// trigger a sweep without bumping the budget for slow outdoor changes.
	change := l.age != 0 && (sun.changed(&l.sun) || moon.changed(&l.moon) || significantLight(lamps, l.lamps))
	if change {
		l.remaining = probes
	}
	if l.age == 0 || l.age >= 8 || change {
		l.sun, l.moon, l.lamps, l.age = sun, moon, lamps, 0
	}
	l.age++
	if l.remaining > 0 {
		l.remaining = max(0, l.remaining-c.BurstProbeBudget)
		return c.BurstProbeBudget
	}
	return c.ProbeBudget
}
