package main

import (
	_ "embed"
	"math"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/trogonengine/trogon/foundation/core"
	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
	"github.com/trogonengine/trogon/foundation/core/contracts/weather"
	"github.com/trogonengine/trogon/graphics/render"
)

//go:embed sand.wgsl
var sandShader string

type scene struct {
	sand                   *render.DeformationStream
	dust                   gfx.ParticleLook
	objects                []gfx.Instance
	wind                   wind
	yaw, lift              float32
	glide                  bool
	cameraTick             uint64
	paused, noRays, noSand bool
}

func (s *scene) reset(o options) {
	s.noSand, s.noRays = o.noSand, o.noRays
	s.yaw, s.lift, s.paused = 0, 0, false
	s.glide, s.cameraTick = o.glide, 0
	s.wind.reset(o.storm)
}

func (s *scene) advance() {
	s.wind.advance()
	if s.glide {
		s.cameraTick++
	}
}

// The camera runs on the same fixed clock as the wind. Stopping the
// glide holds its last position, leaving manual adjustments available.
func (s *scene) camera() (eye, aim vec) {
	const period = 16 * core.DefaultTickRate
	phase := 2 * math.Pi * float32(s.cameraTick%period) / period
	approach := .5 - .5*cos(phase)
	lateral := -.84*sin(phase) + 2.26*approach
	arm := 13 - 4.31*approach
	eye = vec{lateral + sin(s.yaw)*arm, 5.64 + s.lift - 1.44*approach, cos(s.yaw)*arm - 4.5}
	eye[1] = max(eye[1], surface(eye[0], eye[2], centers(s.wind.travel))+.56)
	aim = vec{.90 * lateral, 3.38 + .34*s.lift - .20*approach, -9}
	return
}

func (s *scene) build(r *render.Renderer, o options) error {
	const shader = "dunes.sand"
	if err := r.RegisterShader(r.MaterialProgram(shader, sandShader, "NORMAL_MAP")); err != nil {
		return err
	}
	textures, err := sandMaps(r)
	if err != nil {
		return err
	}
	mat, err := r.CreateMaterial(&gfx.MaterialDesc{Label: "ochre sand", Shader: shader, Textures: textures, Params: gfx.MaterialParams{
		BaseColor: controls{.85, .352, .139, 1}, NormalScale: .86}})
	if err != nil {
		return err
	}
	rocks, err := r.CreateMesh(sandstone())
	if err != nil {
		return err
	}
	s.dust, err = driftingSand(r)
	if err != nil {
		return err
	}
	if err = r.PrewarmParticleLooks(s.dust); err != nil {
		return err
	}
	s.sand, err = r.NewDeformationStream(terrain(), sandMotion())
	if err != nil {
		return err
	}
	s.objects = []gfx.Instance{
		{Mesh: s.sand.Mesh(), Material: mat, Transform: mgl32.Ident4(), Color: controls{1, 1, 1, 1}},
		{Mesh: rocks, Transform: mgl32.Ident4(), Color: controls{.39, .18, .109, 1}},
	}
	s.reset(o)
	return nil
}

func (s *scene) frame(p *gfx.FramePacket, w, h uint32, target gfx.ViewTarget) error {
	wind := &s.wind
	p.Tick = wind.tick
	if err := s.sand.Update(wind.tick, centers(wind.travel)); err != nil {
		return err
	}
	t := float32(wind.tick) * dt
	eye, aim := s.camera()
	p.Views = append(p.Views, gfx.View{Width: w, Height: h, Target: target, View: mgl32.LookAtV(eye, aim, vec{0, 1, 0}),
		Proj: gfx.PerspectiveReverseZ(.907, float32(w)/float32(h), .08), Lens: gfx.Lens{Contrast: .18, Vibrance: .21, Vignette: .34}})
	p.Sun = gfx.DirectionalLight{Direction: vec{-.625 + .024*sin(.37*t), -.221 + .015*sin(.38*t), 1}, Color: vec{4.95, 2.81, 1.26}, Shadows: true, ShadowDistance: 54, Angle: .029}
	fog := weather.VolumetricFog{Density: .007, Start: 2.91, BaseHeight: 4.84, Falloff: .45, Color: vec{.216, .184, .221}, Sun: .02, Anisotropy: .25,
		GroundBounce: vec{.12, .045, .016}, Variation: .42, NoiseScale: .113, Offset: vec{-.73 * t, 0, 0}, Steps: 48, Distance: 74}
	if !s.noRays {
		fog.SunShafts = vec{1.68, 1.48, 1.29}
		fog.SunShaftDistance = 37
	}
	// Offset is measured in texture repeats. The secondary train moves
	// twice as fast, so both maps wrap without a jump.
	p.Environment = gfx.Environment{
		Wind:     weather.Wind{Velocity: pair{wind.force, 0}, Offset: pair{-float32(math.Mod(.004*wind.travel, 1)), 0}, Seconds: t},
		Clouds:   weather.CloudLayer{BaseHeight: 86, Thickness: 13, Scale: 145, Distance: 670, Coverage: .339, Density: .002, Steps: 8, Offset: pair{-.82 * t, 7}},
		Sky:      weather.Sky{Zenith: vec{.009, .201, .46}, Horizon: vec{.41, .34, .294}, Ground: vec{.14, .063, .045}},
		Daylight: weather.Daylight{SunRadius: .024, Haze: .004, Start: 24}, Fog: fog, Bloom: .027, Intensity: .64, Exposure: .84,
		NoContactShadows: true, HalfResolutionAtmosphere: true, AO: gfx.AmbientOcclusion{Strength: .77, Radius: .47}}
	p.Instances = append(p.Instances, s.objects...)
	if !s.noSand {
		wind.appendSand(p, s.dust)
	}
	return nil
}
