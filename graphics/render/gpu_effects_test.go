package render

import (
	"bytes"
	"encoding/binary"
	"math"
	"os"
	"testing"
	"time"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
	"github.com/trogonengine/trogon/foundation/core/contracts/weather"
	"github.com/trogonengine/trogon/graphics/render/scene/shapes"
)

func checkGPUEmitters(t *testing.T) {
	for _, optical := range []bool{false, true} {
		s, d := newParityStage(t, 128, 128, Config{NoBackgroundPrewarm: true, DisableRayTracing: true, AntiAliasing: AAOff, OrderIndependentTransparency: optical})
		p := s.p
		stats := func() []EffectStats {
			rows, err := s.r.ReadEffectStats(0)
			if err != nil || len(rows) != len(p.GPUEmitters) {
				t.Fatal(rows, err)
			}
			return rows
		}
		white := mgl32.Vec4{1, 1, 1, 1}
		p.Instances = []gfx.Instance{{Mesh: s.mesh(shapes.QuadMesh()), Transform: mgl32.Translate3D(0, 0, -3).Mul4(mgl32.HomogRotate3DX(math.Pi / 2)).Mul4(mgl32.Scale3D(4, 1, 4)), Material: s.unlit(mgl32.Vec4{0, 0, 0, 1}), Color: white}}
		e := gfx.GPUEmitter{Count: 1, Seed: 13, StartTick: 10, Burst: true, Lifetime: 120, Origin: mgl32.Vec3{0, 0, -2}, Velocity: mgl32.Vec3{0, 0, -2}, Start: mgl32.Vec2{.24, .24}, End: mgl32.Vec2{.24, .24}, Color: mgl32.Vec4{1, 0, 0, 1}}
		p.GPUEmitters = []gfx.GPUEmitter{e}
		p.Tick = 70
		if px := s.draw().NRGBAAt(64, 64); px.R > 4 {
			t.Fatal("occluded", px, stats())
		}
		p.GPUEmitters[0].DepthCollision = true
		p.GPUEmitters[0].Restitution = .5
		hit := s.draw()
		if (s.r.frame.OpticalBlend != 0) != optical || d.dispatches[s.r.effects.pipe] == 0 {
			t.Fatalf("requested optical %t, got %d, particle dispatches %d", optical, s.r.frame.OpticalBlend, d.dispatches[s.r.effects.pipe])
		}
		if px := hit.NRGBAAt(64, 64); px.R < 120 || stats()[0].Contacts != 1 {
			t.Fatal("collision", optical, px, stats())
		}
		for _, tick := range []uint64{0, 130} {
			p.Tick = tick
			s.draw()
			if stats()[0].Visible != 0 {
				t.Fatal("outside event", tick, stats())
			}
		}
		p.Tick = 70
		if !bytes.Equal(hit.Pix, s.draw().Pix) {
			t.Fatal("rewind")
		}
		p.Instances = nil
		e.Velocity = mgl32.Vec3{}
		e.Count = 256
		e.Spread[2] = .7
		e.FieldSize = 2
		for i := range e.Field {
			e.Field[i][0] = .6
		}
		p.GPUEmitters = []gfx.GPUEmitter{e, e, e, e}
		p.GPUEmitters[1].Distance = 1
		p.GPUEmitters[2].Significance = .25
		p.GPUEmitters[3].Origin[0] = 25
		s.draw()
		rows := stats()
		if rows[0].Visible != 256 || rows[1].Admitted != 0 || rows[2].Visible != 64 || rows[3].Visible != 0 || rows[0].PixelArea < 10000 {
			t.Fatal(rows)
		}
		raw := make([]byte, effectBlock)
		if err := s.r.dev.(gfx.BufferReader).ReadBuffer(s.r.views[0].effects.output, 0, raw); err != nil {
			t.Fatal(err)
		}
		prev := float32(-10)
		for i := range 256 {
			get := func(word int) float32 {
				return math.Float32frombits(binary.LittleEndian.Uint32(raw[i*instanceStride+word*4:]))
			}
			if x, y, z := get(0), get(1), get(2); !finite(x, y, z) || math.Abs(float64(x-.3)) > .0001 || y != 0 || z < prev || z > -1.299 || z < -2.701 {
				t.Fatal("field or sort", i, x, y, z, prev)
			}
			prev = get(2)
		}
		e.Ribbon = true
		e.Spread = mgl32.Vec3{}
		e.FieldSize = 0
		e.Origin[0] = -.8
		e.Velocity[0] = .8
		e.Count = 16
		e.Start = mgl32.Vec2{.04, .04}
		e.End = e.Start
		p.GPUEmitters = []gfx.GPUEmitter{e}
		ribbon := s.draw()
		for x := 20; x < 108; x++ {
			if px := ribbon.NRGBAAt(x, 64); px.R < 110 {
				t.Fatal("ribbon", x, px, stats())
			}
		}
		e.Ribbon = false
		e.TrailSeconds = .5
		e.Count = 1
		p.GPUEmitters[0] = e
		if px := s.draw().NRGBAAt(52, 64); px.R < 130 {
			t.Fatal("trail", px)
		}
		e.TrailSeconds = 0
		e.Mesh = s.mesh(shapes.CubeMesh())
		mat, err := s.r.CreateMaterial(&gfx.MaterialDesc{Alpha: gfx.AlphaBlend, Features: []string{"UNLIT"}, Params: gfx.MaterialParams{BaseColor: white, Roughness: 1}})
		if err != nil {
			t.Fatal(err)
		}
		e.Material = mat
		e.Start = mgl32.Vec2{.6, .6}
		e.End = e.Start
		p.GPUEmitters[0] = e
		if px := s.draw().NRGBAAt(64, 64); px.R < 120 {
			t.Fatal("mesh", px, stats())
		}
		if !s.r.Caps().Features.Has(gfx.FeatureTimestampQuery) {
			t.Log("GPU timestamps unavailable, coverage", rows)
			continue
		}
		var total time.Duration
		for tick := range 10 {
			p.Tick = uint64(tick + 70)
			if err := s.r.CaptureNextFrame(func(samples []PassSample, err error) {
				if err != nil {
					t.Fatal(err)
				}
				for _, row := range samples {
					if row.Name == "particle simulation" {
						total += row.GPU
					}
				}
			}); err != nil {
				t.Fatal(err)
			}
			s.draw()
		}
		if total == 0 {
			t.Fatal("missing simulation timings")
		}
		t.Log("optical", optical, "mean simulation", total/10, "coverage", rows)
	}
}

func checkParticleLighting(t *testing.T) {
	s, d := newParityStage(t, 128, 128, Config{NoBackgroundPrewarm: true, AntiAliasing: AAOff, DisableRayTracing: true})
	p := s.p
	p.Looks = []gfx.ParticleLook{{Light: 1, Scatter: .5, Round: .25, Soft: .2}}
	white := mgl32.Vec4{1, 1, 1, 1}
	p.GPUEmitters = []gfx.GPUEmitter{{Count: 1, Burst: true, Lifetime: 60, Origin: mgl32.Vec3{0, 0, -3}, Start: mgl32.Vec2{.32, .32}, Color: white, Look: 1}}
	p.Sun = gfx.DirectionalLight{Direction: mgl32.Vec3{-1, 0, -1}.Normalize(), Color: mgl32.Vec3{1, 1, 1}, Shadows: true}
	black := s.unlit(mgl32.Vec4{0, 0, 0, 1})
	q := s.mesh(shapes.QuadMesh())
	p.Instances = []gfx.Instance{{Mesh: q, Transform: mgl32.Translate3D(0, 0, -5).Mul4(mgl32.HomogRotate3DX(math.Pi / 2)).Mul4(mgl32.Scale3D(10, 1, 10)), Material: black, Color: white}}
	sharp := s.draw()
	if d.dispatches[s.r.effects.pipe] == 0 {
		t.Fatal("lit particles rendered without a simulation dispatch")
	}
	lit := sharp.NRGBAAt(64, 64).R
	p.Instances = append(p.Instances, gfx.Instance{Mesh: s.mesh(shapes.CubeMesh()), Transform: mgl32.Translate3D(1.5, 0, -1.5).Mul4(mgl32.Scale3D(.85, .85, .85)), Material: black, Color: white})
	dark := s.draw().NRGBAAt(64, 64).R
	p.Fog = weather.Fog{Density: .4, Color: mgl32.Vec3{0, 1, 0}}
	fog := s.draw().NRGBAAt(64, 64).G
	p.Fog = weather.Fog{}
	p.Instances = p.Instances[:1]
	p.Views[0].Lens = gfx.Lens{FStop: .8, FocusDistance: .3}
	blurred := s.draw()
	peak := 0
	for x := 64; x < 88; x++ {
		peak = max(peak, int(math.Abs(float64(sharp.NRGBAAt(x, 64).R)-float64(blurred.NRGBAAt(x, 64).R))))
	}
	t.Log("lit, shaded, fog, defocus edge delta", lit, dark, fog, peak)
	if lit < 145 || int(lit)-int(dark) < 50 || int(fog)-int(dark) < 50 || peak < 6 {
		t.Fail()
	}
}

func TestVulkanVolumeSparks(t *testing.T) {
	s := volumeStage(t, Config{AntiAliasing: AAOff})
	if !s.r.dev.Caps().Features.Has(gfx.FeatureIndirectFirstInstance) {
		t.Skip("needs first instance")
	}
	id := s.volume(block(t, 2, gfx.VolumePoint{Density: 1}))
	s.p.Volumes = []gfx.Volume{{Volume: id, Albedo: mgl32.Vec3{1e-6, 1e-6, 1e-6}, Transform: mgl32.Translate3D(0, 0, -4)}}
	s.p.GPUEmitters = []gfx.GPUEmitter{{Seed: 13, Count: 1, Burst: true, Lifetime: 120, Start: mgl32.Vec2{.45, .45}, End: mgl32.Vec2{.45, .45}, Color: mgl32.Vec4{1, 0, 0, 1}}}
	e := &s.p.GPUEmitters[0]
	s.p.Tick = 2
	read := func(z float32) float32 {
		e.Origin[2] = z
		c := s.settle(2)[32*64+32]
		return c[0] - c[2]
	}
	near, middle, far := read(-2.5), read(-4), read(-5.5)
	t.Logf("spark red excess %.3f near, %.3f middle, %.3f far", near, middle, far)
	if near < .4 || middle < .25*near || middle > .5*near || far > .22*near || far < .07*near {
		t.Fatal("spark did not attenuate with depth")
	}
	e.Count, e.Spread = 256, mgl32.Vec3{0, 0, 1.5}
	read(-4)
	b := &s.r.views[0].effects
	commands := make([]byte, 32*(plumeSlabs+1))
	if err := s.r.dev.(gfx.BufferReader).ReadBuffer(b.args, 32, commands); err != nil {
		t.Fatal(err)
	}
	end := uint32(256)
	for j := 0; j <= plumeSlabs; j++ {
		d := commands[j*32:]
		n, first := binary.LittleEndian.Uint32(d[4:]), binary.LittleEndian.Uint32(d[12:])
		if n == 0 || first+n != end {
			t.Fatalf("slice %d gives [%d,%d), want end %d", j, first, first+n, end)
		}
		end = first
	}
	if end != 0 {
		t.Fatalf("%d undrawn", end)
	}
}

// A sprite fades over its life with every blend.
func TestVulkanEmitterFades(t *testing.T) {
	if os.Getenv("GOD3_GFX_BACKEND") != "vulkan" {
		t.Skip("select Vulkan")
	}
	s, _ := newParityStage(t, 64, 64, Config{NoBackgroundPrewarm: true, DisableRayTracing: true, AntiAliasing: AAOff})
	p := s.p
	for _, b := range []gfx.ParticleBlend{gfx.ParticleAlpha, gfx.ParticleAdditive, gfx.ParticlePremultiplied} {
		p.Looks = []gfx.ParticleLook{{Blend: b}}
		p.GPUEmitters = []gfx.GPUEmitter{{Count: 1, Lifetime: 60, Burst: true, Look: 1, Origin: mgl32.Vec3{0, 0, -2}, Start: mgl32.Vec2{.5, .5}, End: mgl32.Vec2{.5, .5}, Color: mgl32.Vec4{.5, 0, 0, 1}}}
		var red [3]uint8
		for i, tick := range []uint64{0, 30, 59} {
			p.Tick = tick
			p.Frame++
			red[i] = s.draw().NRGBAAt(32, 32).R
			// Reflections see the same colour, times its alpha unless it is
			// premultiplied.
			var a rayParticles
			a.emitter(s.r, p, &p.GPUEmitters[0], mgl32.Vec3{})
			c := a.cards[0].Color
			light := c[0]
			if b != gfx.ParticlePremultiplied {
				light *= c[3]
			}
			if want := .5 * (1 - float32(tick)/60); abs32(light-want) > 1e-4 {
				t.Errorf("blend %d at tick %d: a reflection has the light %v, want %v", b, tick, light, want)
			}
		}
		if red[0] < 190 || red[1] > red[0]-25 || red[1] < 100 || red[2] > 30 {
			t.Errorf("blend %d fades as %v", b, red)
		}
	}
}
