package render

import (
	"math"
	"testing"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
	"github.com/trogonengine/trogon/foundation/core/contracts/weather"
	"github.com/trogonengine/trogon/graphics/render/scene/shapes"
)

func TestRainbowRidge(t *testing.T) {
	s := opticsStage(t)
	s.p.Environment.Optics = weather.Optics{Rainbow: 1, Rain: 1}
	s.p.Environment.RainShadows = true
	s.settle(3)
	// Two points on the primary ring. A ridge behind the observer
	// intercepts the sun only on the right.
	const theta = 42.3 * math.Pi / 180
	dir := aim(0, -30).Mul(float32(math.Cos(theta))).Add(aim(0, 60).Mul(float32(.85 * math.Sin(theta))))
	dir[0] = float32(math.Sqrt(1-.85*.85) * math.Sin(theta))
	red := func(d mgl32.Vec3) float32 { return s.toward(d)[0] }
	clear := red(dir)
	s.p.Instances = []gfx.Instance{{Mesh: s.mesh(shapes.CubeMesh()), Material: s.unlit(mgl32.Vec4{0, 0, 0, 1}), Transform: placed(mgl32.Vec3{3000, 3000, 300}, mgl32.Vec3{3000, 3000, 50})}}
	blocked := red(dir)
	dir[0] *= -1
	lit := red(dir)
	s.p.Instances[0].Transform[12] *= -1
	moved := red(dir)
	s.p.Environment.RainShadows = false
	restored := red(dir)
	t.Logf("primary red clear %.4f, in shadow %.4f, opposite %.4f, moved %.4f, disabled %.4f", clear, blocked, lit, moved, restored)
	if clear < .04 || blocked > .08*clear || lit < .75*clear || moved > .08*lit || restored < .9*lit {
		t.Fatal("rainbow misses moving ridge")
	}
}

func TestRainShaftRidge(t *testing.T) {
	s := cloudStage(t)
	e := &s.p.Environment
	e.RainShadows = true
	e.Intensity = .01
	s.p.Sun.Color = mgl32.Vec3{25, 25, 25}
	s.p.Sun.Direction = mgl32.Vec3{-1, -.2, 0}
	m := e.CloudCover.Map
	for i := 3; i < len(m.Texels); i += 4 {
		m.Texels[i] = 255
	}
	m.Version++
	s.p.Instances[0].Transform = placed(mgl32.Vec3{12000, 1500, 0}, mgl32.Vec3{100, 3000, 40000})
	s.settle(4)
	see := func() float32 {
		eye := mgl32.Vec3{9000, 350, 0}
		s.look(eye, eye.Add(mgl32.Vec3{0, 0, -100}))
		s.p.Views[0].Lens.Cut = true
		s.draw()
		return luminance(s.middle())
	}
	dark := see()
	s.p.Sun.Direction[0] = 1
	open := see()
	s.p.Sun.Direction[0] = -1
	s.p.Instances = nil
	restored := see()
	t.Logf("rain under ridge %.4f, sun opposite %.4f, ridge removed %.4f", dark, open, restored)
	if open < .01 || dark > .5*open || restored < .5*open {
		t.Fatal("rain did not track visibility")
	}
}
