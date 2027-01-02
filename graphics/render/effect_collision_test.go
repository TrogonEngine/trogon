package render

import (
	"encoding/binary"
	"math"
	"os"
	"testing"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
	"github.com/trogonengine/trogon/graphics/render/scene/shapes"
)

func TestVulkanEmitterWorld(t *testing.T) {
	if os.Getenv("GOD3_GFX_BACKEND") != "vulkan" {
		t.Skip("select Vulkan")
	}
	s, d := newParityStage(t, 64, 64, Config{NoBackgroundPrewarm: true, DisableRayTracing: true, AntiAliasing: AAOff})
	p := s.p
	e := gfx.GPUEmitter{WorldCollision: true, Count: 8, Lifetime: 120, Burst: true, Origin: mgl32.Vec3{0, 0, -2}, Velocity: mgl32.Vec3{0, 0, -4}, Start: mgl32.Vec2{.1, .1}, End: mgl32.Vec2{.1, .1}, Restitution: .5, Color: mgl32.Vec4{1, 1, 1, 1}}
	p.GPUEmitters = []gfx.GPUEmitter{e}
	p.Instances = []gfx.Instance{{Mesh: s.mesh(shapes.CubeMesh()), Color: e.Color, Transform: mgl32.Translate3D(0, 0, -4).Mul4(mgl32.Scale3D(2, 2, .005))}}
	p.Tick = 60
	check := func(visible uint32) {
		t.Helper()
		p.Frame++
		s.draw()
		st, err := s.r.ReadEffectStats(0)
		if err != nil || len(st) != 1 || st[0].Visible != visible || st[0].Contacts != 8 {
			t.Fatal(st, err)
		}
		if visible == 0 {
			return
		}
		var raw [12]byte
		if err := d.ReadBuffer(s.r.views[0].effects.output, 0, raw[:]); err != nil {
			t.Fatal(err)
		}
		z := math.Float32frombits(binary.LittleEndian.Uint32(raw[8:]))
		solids, n := s.r.effectSolids(p, &p.GPUEmitters[0])
		path := func(t float32) mgl32.Vec3 { return e.Origin.Add(e.Velocity.Mul(t)) }
		pos, contact := effectWorldPath(path, solids[:n], 2, 1, e.Restitution)
		t.Logf("contacts %d CPU hit %.5f z %.5f", st[0].Contacts, contact.age, z)
		if abs32(z-pos[2]) > 1e-4 || abs32(z+3) > .02 {
			t.Fatal(z, pos)
		}
	}
	check(8)
	p.Views[0].View = mgl32.HomogRotate3DY(math.Pi)
	check(0)
	p.Views[0].View = mgl32.LookAtV(mgl32.Vec3{0, 0, -8}, e.Origin, mgl32.Vec3{0, 1, 0})
	check(8)
	p.Instances = nil
	p.GPUEmitters[0].Colliders[0] = gfx.ParticleCollider{Center: mgl32.Vec3{0, 0, -5}, Radius: 1}
	check(8)
}

func TestVulkanEmitterImpacts(t *testing.T) {
	if os.Getenv("GOD3_GFX_BACKEND") != "vulkan" {
		t.Skip("select Vulkan")
	}
	s, d := newParityStage(t, 48, 48, Config{NoBackgroundPrewarm: true, DisableRayTracing: true, AntiAliasing: AAOff})
	e := gfx.GPUEmitter{Count: 600, Seed: 11, Lifetime: 120, Burst: true, Origin: mgl32.Vec3{0, 0, -2}, Velocity: mgl32.Vec3{0, 0, -4}, Start: mgl32.Vec2{.01, .01}, End: mgl32.Vec2{.01, .01}, Restitution: .5, Color: mgl32.Vec4{1, 0, 0, 1}}
	e.Colliders[0] = gfx.ParticleCollider{Center: mgl32.Vec3{0, 0, -5}, Radius: 1}
	e.Impact = gfx.ParticleImpact{Limit: 257, Lifetime: 30, Speed: 2, Start: mgl32.Vec2{.02, .02}, End: mgl32.Vec2{.02, .02}, Color: mgl32.Vec4{0, 1, 0, 1}}
	s.p.GPUEmitters = []gfx.GPUEmitter{e}
	run := func(tick uint64, hits, children uint32) {
		t.Helper()
		s.p.Frame++
		s.p.Tick = tick
		s.draw()
		st, err := s.r.ReadEffectStats(0)
		if err != nil || len(st) != 1 || st[0].Contacts != hits || st[0].VisibleChildren != children || st[0].Admitted != 600 {
			t.Fatal(tick, st, err)
		}
		t.Logf("tick %d hits %d children %d", tick, hits, children)
		if children > 0 {
			fx := &s.r.views[0].effects
			if fx.count != 5 || fx.primary != 3 {
				t.Fatal("slots", fx.count)
			}
			var raw [100]byte
			if err := d.ReadBuffer(fx.output, 4*effectBlock, raw[:]); err != nil {
				t.Fatal(err)
			}
			f := func(i int) float32 { return math.Float32frombits(binary.LittleEndian.Uint32(raw[4*i:])) }
			age := float32(tick)/60 - .5
			if abs32(f(2)-(-3.995+2*age)) > .0001 || abs32(f(20)-age) > .0001 || f(6) != 1 {
				t.Fatal(f(2), f(20), f(6))
			}
		}
	}
	run(28, 0, 0)
	run(30, 600, 257)
	run(45, 600, 257)
	run(64, 600, 0)
	run(28, 0, 0)
	run(45, 600, 257)
}

// The parts of one model share a box, which takes one slot of the eight.
func TestVulkanEmitterModelParts(t *testing.T) {
	if os.Getenv("GOD3_GFX_BACKEND") != "vulkan" {
		t.Skip("select Vulkan")
	}
	s, _ := newParityStage(t, 64, 64, Config{NoBackgroundPrewarm: true, DisableRayTracing: true, AntiAliasing: AAOff})
	p, white := s.p, mgl32.Vec4{1, 1, 1, 1}
	part := particlePanels()
	for len(part.Submeshes) < 8 {
		part.Submeshes = append(part.Submeshes, part.Submeshes[0])
	}
	model, floor, mat := s.mesh(part), s.mesh(shapes.QuadMesh()), s.unlit(white)
	p.Instances = []gfx.Instance{{Mesh: floor, Material: mat, Color: white, Transform: mgl32.Translate3D(0, -1, -3).Mul4(mgl32.Scale3D(5, 1, 5))}}
	for i := range uint32(16) {
		p.Instances = append(p.Instances, gfx.Instance{Mesh: model, Submesh: i % 8, Material: mat, Color: white, Transform: mgl32.Translate3D(1.2*float32(i/8), 0, -3.6).Mul4(mgl32.Scale3D(.2, .2, .2))})
	}
	p.GPUEmitters = []gfx.GPUEmitter{{WorldCollision: true, Count: 8, Lifetime: 120, Burst: true, Origin: mgl32.Vec3{0, 0, -3}, Velocity: mgl32.Vec3{0, -2, 0}, Start: mgl32.Vec2{.05, .05}, End: mgl32.Vec2{.05, .05}, Color: white}}
	p.Tick = 45
	p.Frame++
	s.draw()
	if _, n := s.r.effectSolids(p, &p.GPUEmitters[0]); n != 3 {
		t.Errorf("%d solids, want two models and a floor", n)
	}
	if st, err := s.r.ReadEffectStats(0); err != nil || len(st) != 1 || st[0].Contacts != 8 {
		t.Errorf("the particles miss the floor: %+v %v", st, err)
	}
}
