package main

import (
	"math"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
	"github.com/trogonengine/trogon/foundation/core/contracts/weather"
	"github.com/trogonengine/trogon/graphics/render"
)

func (s *scene) advance() error {
	if err := s.sim.step(); err != nil {
		return err
	}
	// Simulate the small flame at 30 Hz, independent of camera redraws.
	if s.sim.tick%2 != 0 {
		return nil
	}
	t := float64(s.sim.tick)
	step := render.SmokeStep{Min: brazier.Add(vec{-1.2, -.35, -1.2}), Width: 2.4, Seconds: 2 * dt, Wind: vec{1.35 + float32(.45*float32(math.Sin(.17*t))), 0, .12}}
	if !s.sim.out {
		for i := -1; i <= 1; i++ {
			p := brazier.Add(vec{float32(i) * .105, .22, .047 * float32(math.Sin(float64(float64(s.sim.tick)*.28)+float64(i)))})
			heat := float32(17 + float64(8*math.Cos(float64(t*.29)+float64(float64(i)*1.34))))
			step.Sources = append(step.Sources, render.SmokeSource{Position: p, Radius: .198, Density: 6, Heat: heat, Updraft: 1.2})
		}
	}
	return s.r.StepSmoke(step)
}

func (s *scene) frame(p *gfx.FramePacket, w, h uint32, target gfx.ViewTarget) error {
	sim := s.sim
	t := float32(sim.tick) * dt
	eye := vec{float32(math.Sin(float64(s.yaw))) * 6.2, 2.76, float32(math.Cos(float64(s.yaw))) * 6.2}
	p.Views = append(p.Views, gfx.View{Width: w, Height: h, Target: target,
		View: mgl32.LookAtV(eye, vec{0, 1.49, -.55}, vec{0, 1, 0}), Proj: gfx.PerspectiveReverseZ(.86, float32(w)/float32(h), .06),
		Lens: gfx.Lens{Vignette: .37, Vibrance: .24, Contrast: .08}})
	p.Sun = gfx.DirectionalLight{Direction: vec{.56, -.74, -.37}, Color: vec{.53, .64, .83}, Shadows: true, ShadowDistance: 26}
	p.Environment = gfx.Environment{RayTracing: s.rays, Exposure: .83, Bloom: .047,
		Sky:     weather.Sky{Zenith: vec{.057, .14, .29}, Horizon: vec{.16, .28, .42}, Ground: vec{.1, .115, .125}},
		Climate: weather.Climate{Seconds: t, PuddleReflections: .4}, Wind: weather.Wind{Seconds: t, Velocity: xz{.52, .1}},
		Clouds: weather.CloudLayer{BaseHeight: 6, Thickness: 4, Coverage: .38, Scale: 6, Density: .93, ShadowStrength: .84, Steps: 10, Distance: 180, Offset: xz{t * .44, t * .2}}}
	p.Fog = weather.Fog{Color: vec{.124, .222, .34}, Density: .037, Falloff: .14, Sun: .08}
	p.Instances = append(p.Instances, s.static...)
	p.Lights = append(p.Lights, s.lights...)
	if !sim.out {
		p.Instances = append(p.Instances, part(s.sphere, s.glow, pose(brazier.Add(vec{0, .085, 0}), vec{.26, .05, .26}), vec{1, .4, .08}))
		p.Lights = append(p.Lights, gfx.Light{Position: brazier.Add(vec{0, .36, 0}), Range: 4, Color: vec{1, .23, .031}, Intensity: 2.2 + .52*float32(math.Sin(float64(t)*22))})
	}
	if sim.damage == nil {
		p.Instances = append(p.Instances, s.gate...)
	} else {
		for i, piece := range sim.damage.Pieces {
			if i >= len(s.shards) {
				m := piece.MeshData()
				handle, err := s.r.CreateMesh(&m)
				if err != nil {
					return err
				}
				s.shards = append(s.shards, handle)
			}
			piece.Append(p, sim.store, s.shards[i], s.wood, s.cut)
		}
		sim.damage.AppendDust(p, 52)
	}
	for i := range sim.reeds {
		sim.reeds[i].Append(p, s.year, .98)
	}
	storms := []render.Storm{sim.storm()}
	if err := s.r.SetLocalWeather(sim.water, storms, p.Sun.Direction); err != nil {
		return err
	}
	// A single reflection plane follows the average downstream level.
	var level float32
	for i := range 8 {
		y, _, _, _ := sim.water.Sample(0, float32(i)*.5)
		level += y / 8
	}
	ocean := render.OceanFrame{Center: vec{0, level, 0}, Water: sim.water, Seconds: float64(t)}
	if err := s.surface.Append(p, ocean); err != nil {
		return err
	}
	field := render.RainField{Min: vec{-5, 0, -5}, Max: vec{5, 6, 5}, Count: 1150, Seed: 921}
	return field.AppendStorms(p, ocean.Surface, storms)
}
