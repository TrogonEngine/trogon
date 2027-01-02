//go:build !(js && wasm)

package main

import (
	"math"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
	"github.com/trogonengine/trogon/graphics/render"
)

// Ignite ahead of the first view so the hot gas has time to rise.
const ignitionTicks = 100

type brazierFire struct {
	smoke *render.Smoke
	steps int
	light gfx.Light
}

// The fuel bed stays on the plinth. Vary the flow and the injection
// point within each burner. The solver advects the heat and unburnt fuel.
func burners(step int, sources *[7]render.SmokeSource) gfx.Light {
	var power, moment float32
	for k, jet := range [...]struct{ x, z, radius, rate float32 }{
		{-.44, .025, .127, .65}, {-.306, -.05, .178, .91}, {-.162, .076, .151, .78},
		{-.045, -.032, .202, 1}, {.135, .063, .161, .95}, {.279, -.038, .161, .76}, {.432, .038, .137, .58},
	} {
		rate := jet.rate * (.48 + .91*noise(vec{float32(k) * 4.78, float32(step) * .16, 3.21}))
		x := jet.x + .10*(noise(vec{float32(k) * 3.1, float32(step) * .105, 6.1})-.5)
		sources[k] = render.SmokeSource{
			Position: vec{x, .399, -4.64 + jet.z}, Radius: jet.radius, Density: .35,
			Fuel: 13 * rate, Heat: 12 * rate, Updraft: 4.2 * rate,
		}
		power += rate
		moment += x * rate
	}
	// Hot coals cast a warm pool of light under the moving plume.
	return gfx.Light{
		Type: gfx.LightRect, Position: vec{moment / power, .76, -4.57}, Direction: vec{0, 0, -1}, Up: vec{0, 1, 0},
		Width: .9, Height: .42, TwoSided: true, Shadows: true,
		Color: vec{1, .21, .035}, Intensity: .44 * power, Range: 5.8,
	}
}

func (f *brazierFire) append(p *gfx.FramePacket, tick int) error {
	target := ignitionTicks + tick
	// The two stills replay the same tick range. Settling pipelines may
	// render a tick repeatedly and must not advance the fire or its light.
	if target < f.steps {
		f.steps = 0
	}
	var sources [7]render.SmokeSource
	for f.steps < target {
		light := burners(f.steps, &sources)
		if err := f.smoke.Step(render.SmokeStep{
			Seconds: 1. / 60, Width: 2.25, Min: vec{-1.125, .19, -5.765},
			Wind: vec{.12, 0, .12}, Sources: sources[:], Reset: f.steps == 0,
		}); err != nil {
			return err
		}
		f.light = light
		f.steps++
	}
	f.smoke.Append(p)
	p.Lights = append(p.Lights, f.light)
	embers(p, tick)
	return nil
}

// A few hot fragments rise with the draft, drift sideways and cool.
// Derive each path from its birth tick so repeated captures agree.
func embers(p *gfx.FramePacket, tick int) {
	for i := range 18 {
		life := 48 + (i*23)%43
		t := tick + (i*37)%life
		age := float32(t%life) / float32(life)
		seed := vec{float32(i) * 2.7, float32(t/life) * 3.8, 1.1}
		side := noise(seed)*2 - 1
		drift := float32(math.Sin(float64(6*age + 11*side)))
		pos := vec{side*(.39+.32*age) + .09*drift, .46 + age*(1.05+.9*noise(seed.Add(vec{4, 0, 0}))), -4.45 + .12*drift}
		alpha := min(1, age*9) * (1 - age*age)
		p.Billboards = append(p.Billboards, gfx.Billboard{
			Position: pos, Center: pos, HalfSize: mgl32.Vec2{.009, .018},
			Color: mgl32.Vec4{7, 1.85 * (1 - age), .065, alpha}, Age: age,
		})
	}
}
