//go:build !(js && wasm)

package main

import (
	"math"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
	"github.com/trogonengine/trogon/foundation/core/contracts/weather"
	"github.com/trogonengine/trogon/graphics/render"
)

var poolMin = vec{-2.65, -.32, -3.9}

// Sample rising fuel columns at the same world coordinates on either side
// of a brick boundary. Warping the coordinates folds the flame fronts
// without adding independent noise to the brightness of each voxel.
func brazierPoint(q vec) gfx.VolumePoint {
	x, y, z := q[0], q[1], q[2]
	if mgl32.Abs(x) > .94-.18*y || mgl32.Abs(z) > .45-.08*y {
		return gfx.VolumePoint{}
	}
	wind := noise(vec{2.6*x + 6, 2.2*y + 1, 3*z + 5}) - .5
	eddy := noise(vec{7*x + wind, 4.1*y - 1.3*wind, 6 * z}) - .5
	fine := noise(vec{16*x + 1.8*eddy, 8*y + wind, 12 * z}) - .5
	fold := noise(vec{35*x + 2*fine, 15*y - eddy, 24 * z}) - .5
	whorl := noise(vec{64*x + 3*fold, 23*y + fine, 38*z + eddy}) - .5
	x -= (.16+.36*y)*wind + .23*eddy + .105*fine + .048*fold + .022*whorl + .06*y
	z += .128*eddy - .068*fine + .032*fold
	// Cross sections narrow as the fuel is consumed. Each jet has its
	// own height, depth and lean, but shares the surrounding flow.
	fuel := float32(-1)
	for _, jet := range [...]struct{ x, z, radius, height, lean float32 }{
		{-.54, .04, .115, .56, -.08},
		{-.37, -.08, .17, 1.28, .07},
		{-.18, .12, .14, .78, -.11},
		{-.05, -.05, .21, 1.69, .025},
		{.15, .14, .13, 1.35, .04},
		{.33, -.06, .145, .85, .12},
		{.49, .06, .105, .49, .14},
	} {
		r := jet.radius * (1 - y/jet.height)
		if r < -.12 {
			continue
		}
		dx, dz := x-jet.x-y*jet.lean, z-jet.z
		fuel = max(fuel, r-float32(math.Sqrt(float64(dx*dx+dz*dz))))
	}
	fuel += .076*eddy + .056*fine + .026*fold + .01*whorl
	if fuel < -.09 {
		return gfx.VolumePoint{}
	}
	// The thin mixing layer burns brighter than the unburnt gas inside.
	// Heat falls away faster than visible orange emission near the tips.
	front := max(0, 1-mgl32.Abs(fuel-.015)/.038)
	core := max(0, min(1, 12*fuel))
	h := max(0, 1-.43*y) * min(1, max(0, (1.92-y)*3))
	density := min(1, 10*(fuel+.09))
	return gfx.VolumePoint{
		Density:     density * (.26 + .18*y),
		Emission:    (front*front + .065*core) * h * (1 + .52*fine),
		Temperature: (front + .18*core) * h * (1 + .66*eddy + .16*fine),
	}
}

func brazier() (*gfx.VolumeData, error) {
	const edge = gfx.VolumeBrick + 1
	// Equal cell spacing in all directions. Empty bricks are omitted.
	bricks := [3]uint32{32, 36, 16}
	lo, hi := vec{-1, 0, -.5}, vec{1, 2.25, .5}
	spacing := (hi[0] - lo[0]) / float32(bricks[0]*gfx.VolumeBrick)
	return gfx.NewVolumeData("brazier", bricks, lo, hi, func(b [3]uint32, points *[gfx.VolumeBrickPoints]gfx.VolumePoint) bool {
		base := vec{float32(b[0]), float32(b[1]), float32(b[2])}.Mul(gfx.VolumeBrick)
		some := false
		for k := range points {
			local := vec{float32(k % edge), float32(k / edge % edge), float32(k / (edge * edge))}
			points[k] = brazierPoint(lo.Add(base.Add(local).Mul(spacing)))
			some = some || points[k].Density > 0
		}
		return some
	})
}

func (s *set) afterglow() error {
	var err error
	if compareReflections {
		// Keep the sparse-grid traversal benchmark on its frozen reference.
		flame, err := brazier()
		if err != nil {
			return err
		}
		s.volume, err = s.r.CreateVolume(flame)
		if err != nil {
			return err
		}
	} else {
		s.fire.smoke, err = s.r.NewSmoke(render.SmokeConfig{
			Grid: 128, Turbulence: 3.6, Fade: 2.8, Cooling: 6.8,
			Look: gfx.Volume{Density: .4, Albedo: vec{.4, .31, .25}, Glow: 17, Kelvin: 3490},
		})
		if err != nil {
			return err
		}
	}
	white := mgl32.Vec4{1, 1, 1, 1}
	s.panel, err = s.r.CreateMaterial(&gfx.MaterialDesc{Label: "skylights", Features: []string{"UNLIT"}, Params: gfx.MaterialParams{BaseColor: white}})
	if err != nil {
		return err
	}
	s.openPost, err = s.r.CreateMaterial(&gfx.MaterialDesc{Label: "post without shadow", NoCastShadows: true, Params: gfx.MaterialParams{BaseColor: white, Roughness: .7}})
	if err != nil {
		return err
	}
	return s.water(render.LiquidConfig{Min: poolMin, Max: vec{2.65, .85, .15}, Spacing: .055, Particles: 72000,
		Look: gfx.Liquid{ReflectionSamples: reflectionSamples}})
}

// A reflected pair of overhead luminaires lies above the camera frustum.
// The same moving flame lights both pictures. On the right, the colonnade
// casts shadows and the illuminated ceiling is visible in the water.
func afterglow(s *set, p *gfx.FramePacket, tick int, on bool) error {
	s.eye, s.at, s.fov = vec{0, 1.25, 1.88}, vec{0, .15, -4.2}, .72
	if s.fire.smoke == nil {
		s.eye, s.at, s.fov = vec{0, 1.4, 2.15}, vec{0, .15, -1.85}, .84
	}
	p.Environment.Sky = weather.Sky{Zenith: vec{.02, .045, .11}, Horizon: vec{.08, .12, .18}, Ground: vec{.01, .02, .04}}
	p.Sun = gfx.DirectionalLight{Direction: vec{-.6, -.4, -.35}.Normalize(), Color: vec{.08, .14, .24}}
	stone := vec{.36, .39, .46}
	add(p, s.m.Cube, s.stone, stone, vec{0, -.43, -2}, vec{12, .1, 12})
	add(p, s.m.Cube, s.stone, stone, vec{0, -.16, -5.7}, vec{10, .19, 1.8})
	add(p, s.m.Cube, s.stone, stone, vec{0, 2, -7}, vec{10, 2, .12})
	posts := s.openPost
	if on {
		posts = s.stone
	}
	for _, x := range []float32{-1, 1} {
		add(p, s.m.Cube, s.stone, stone, vec{x * 3.1, -.1, -1.9}, vec{.45, .23, 2.1})
		add(p, s.m.Cube, s.stone, stone, vec{x * 4.65, .8, -1.6}, vec{1.1, .98, 3.4})
		for k := range 5 {
			z := float32(k)*.91 - 3.69
			add(p, s.m.Cube, s.stone, stone.Mul(.8), vec{x * 2.92, .16, z}, vec{.32, .036, .44})
		}
		for k := range 4 {
			a := float32(k)*.86 + 1.04
			add(p, s.m.Cube, posts, stone, vec{x * a, 1.3, -5.53}, vec{.12, 1.35, .14})
		}
		if on {
			for k := range 3 {
				add(p, s.m.Cube, s.panel, vec{1.3, 10, 16}, vec{x * (1.7 + float32(k)*.34), 3.08, -5.04}, vec{.095, .53, .03})
			}
		}
	}
	add(p, s.m.Cube, s.stone, stone, vec{0, .14, -4.55}, vec{.77, .14, .6})
	add(p, s.m.Cube, s.stone, stone.Mul(.5), vec{0, .32, -4.55}, vec{.63, .04, .48})
	if s.fire.smoke != nil {
		if err := s.fire.append(p, tick); err != nil {
			return err
		}
	} else {
		at := mgl32.Translate3D(0, .36, -4.64).Mul4(mgl32.Scale3D(.9, .91, .87))
		p.Volumes = append(p.Volumes, gfx.Volume{Volume: s.volume, Transform: at, Density: 1.5, Albedo: vec{.4, .31, .25}, Emission: vec{52, 3.4, .12}, Glow: 25, Kelvin: 2010})
	}
	step := render.LiquidStep{Seconds: 1. / 60}
	if tick == 0 {
		step.Reset = true
		step.Blocks = []render.LiquidBlock{{Min: poolMin, Max: vec{2.65, 0, .15}}}
	}
	return s.flow(p, step, tick)
}
