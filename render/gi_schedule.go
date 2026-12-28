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
}

func (r *Renderer) GIWork() GIWork {
	if !r.autoGI.active || r.low() {
		return GIWork{}
	}
	return r.autoGI.work
}

type giLighting struct {
	direction, sun, lamps mgl32.Vec3
	age, remaining        int
	local                 []giLamp
}

// Store only the values relevant to the sweep decision. A bright
// distant lamp can otherwise hide a local switch in the combined sum.
type giLamp struct {
	power, position mgl32.Vec3
	reach           float32
}

func lampForGI(l *gfx.Light) giLamp {
	return giLamp{power: l.Color.Mul(l.Intensity), position: l.Position, reach: l.Range}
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
	localChange := false
	for i := range max(len(p.Lights), len(l.local)) {
		var prev, cur giLamp
		if i < len(l.local) {
			prev = l.local[i]
		}
		if i < len(p.Lights) {
			cur = lampForGI(&p.Lights[i])
		}
		lamps = lamps.Add(cur.power)
		if !localChange {
			reach := max(.5, prev.reach, cur.reach)
			localChange = significantLight(prev.power, cur.power) ||
				cur.power.LenSqr() > .0025 && cur.position.Sub(prev.position).LenSqr() > .04*reach*reach
		}
	}
	dir := p.Sun.Direction
	sun := p.Sun.Color
	if dir.LenSqr() > 0 {
		dir = dir.Normalize()
	} else {
		sun = mgl32.Vec3{}
	}
	// Accumulate smooth motion over eight updates, so rapid time lapses can
	// trigger a sweep without bumping the budget for slow outdoor changes.
	change := l.age != 0 && (localChange || significantLight(sun, l.sun) || significantLight(lamps, l.lamps) ||
		sun.LenSqr() > .0025 && dir.Dot(l.direction) < .98480775) // 10 degrees
	if change {
		l.remaining = probes
	}
	if l.age == 0 || l.age >= 8 || change {
		l.direction, l.sun, l.lamps, l.age = dir, sun, lamps, 0
		l.local = l.local[:0]
		for i := range p.Lights {
			l.local = append(l.local, lampForGI(&p.Lights[i]))
		}
	}
	l.age++
	if l.remaining > 0 {
		l.remaining = max(0, l.remaining-c.BurstProbeBudget)
		return c.BurstProbeBudget
	}
	return c.ProbeBudget
}
