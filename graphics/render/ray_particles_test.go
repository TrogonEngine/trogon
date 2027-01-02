package render

import (
	"math"
	"os"
	"testing"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
	"github.com/trogonengine/trogon/graphics/render/scene/shapes"
)

// A particle behind the camera must appear in the mirror even when Play
// started with a shader compiled for a scene with no particles.
func TestTracePreviewParticle(t *testing.T) {
	if testing.Short() || os.Getenv("GOD3_GFX_BACKEND") != "vulkan" {
		t.Skip("Vulkan")
	}
	for _, hardware := range []bool{false, true} {
		s := newStage(t, 64, 64, Config{AntiAliasing: AAOff, HardwareRayQueries: hardware, BackgroundRayPipelines: true})
		p := s.p
		p.Environment.RayTracing = true
		p.Environment.Intensity = .001
		white := mgl32.Vec4{1, 1, 1, 1}
		mirror, err := s.r.CreateMaterial(&gfx.MaterialDesc{Params: gfx.MaterialParams{BaseColor: white, Metallic: 1, Roughness: .04}})
		if err != nil {
			t.Fatal(err)
		}
		p.Instances = []gfx.Instance{{Mesh: s.mesh(shapes.CubeMesh()), Material: mirror, Transform: mgl32.Translate3D(0, 0, -4).Mul4(mgl32.Scale3D(3, 3, .1)), Color: white}}
		before := s.draw().NRGBAAt(32, 32)
		pipe := &s.r.rt.pipe
		if s.r.HardwareRayQueriesActive() {
			pipe = &s.r.rt.native.pipe
		}
		if !s.r.RayTracingActive() || !pipe.simple {
			t.Fatal("expected a settled mesh-only preview")
		}
		p.Billboards = []gfx.Billboard{{Position: mgl32.Vec3{0, 0, 1}, Right: mgl32.Vec3{1, 0, 0}, Up: mgl32.Vec3{0, 1, 0}, HalfSize: mgl32.Vec2{2, 2}, Color: mgl32.Vec4{1, 0, 0, 1}}}
		red := s.draw().NRGBAAt(32, 32)
		p.Billboards = nil
		after := s.draw().NRGBAAt(32, 32)
		t.Logf("hardware %t mirror before %v, with particle %v, after %v", s.r.HardwareRayQueriesActive(), before, red, after)
		if pipe.simple || !s.r.RayTracingActive() || int(red.R)-int(before.R) < 80 || before != after {
			t.Fatal("particle missing or stale reflection after shader upgrade")
		}
	}
}

func TestParticleMirror(t *testing.T) {
	if testing.Short() || os.Getenv("GOD3_GFX_BACKEND") != "vulkan" {
		t.Skip("Vulkan")
	}
	s := newStage(t, 64, 64, Config{AntiAliasing: AAOff, HardwareRayQueries: true, NoBackgroundPrewarm: true})
	p := s.p
	p.Environment.RayTracing = true
	p.Environment.Intensity = .001
	white := mgl32.Vec4{1, 1, 1, 1}
	mat := func(d gfx.MaterialDesc) gfx.MaterialID {
		id, err := s.r.CreateMaterial(&d)
		if err != nil {
			t.Fatal(err)
		}
		return id
	}
	mirror := mat(gfx.MaterialDesc{Params: gfx.MaterialParams{BaseColor: white, Metallic: 1, Roughness: .04}})
	sheet := mat(gfx.MaterialDesc{Alpha: gfx.AlphaBlend, DoubleSided: true, Params: gfx.MaterialParams{BaseColor: mgl32.Vec4{0, 0, 0, .5}, Emissive: mgl32.Vec3{0, 0, 1}, Roughness: 1}})
	p.Instances = []gfx.Instance{
		{Mesh: s.mesh(shapes.CubeMesh()), Material: mirror, Transform: mgl32.Translate3D(0, 0, -4).Mul4(mgl32.Scale3D(3, 3, .1)), Color: white},
		{Mesh: s.mesh(shapes.QuadMesh()), Material: sheet, Transform: mgl32.Translate3D(0, 0, 2).Mul4(mgl32.HomogRotate3DX(-math.Pi / 2)).Mul4(mgl32.Scale3D(2, 2, 2)), Color: white},
	}
	card := gfx.Billboard{Position: mgl32.Vec3{0, 0, 1}, Right: mgl32.Vec3{1, 0, 0}, Up: mgl32.Vec3{0, 1, 0}, HalfSize: mgl32.Vec2{2, 2}, Color: mgl32.Vec4{1, 0, 0, .5}}
	p.Billboards = []gfx.Billboard{card}
	// Force branching and multiple leaves with off-axis particles.
	for i := range 12 {
		q := card
		q.Position[0] = float32(i + 9)
		p.Billboards = append(p.Billboards, q)
	}
	raw := make([]byte, 64*64*8)
	draw := func() mgl32.Vec3 {
		p.Frame++
		s.finish()
		if err := s.r.dev.ReadTextureRegion(s.r.views[0].hdr, 64, 64, raw); err != nil {
			t.Fatal(err)
		}
		b := raw[(32*64+32)*8:]
		return mgl32.Vec3{halfValue(b), halfValue(b[2:]), halfValue(b[4:])}
	}
	front := draw()
	p.Billboards[0].Position[2] = 3
	back := draw()
	p.Billboards = nil
	only := draw()
	p.Instances = p.Instances[:1]
	p.Looks = []gfx.ParticleLook{{Blend: gfx.ParticleAdditive}}
	p.GPUEmitters = []gfx.GPUEmitter{{Count: 1, Lifetime: 60, Burst: true, Origin: card.Position, Start: card.HalfSize, End: card.HalfSize, Look: 1, Color: mgl32.Vec4{0, 1, 0, .75}}}
	spark := draw()
	p.Tick = 60
	gone := draw()
	t.Logf("native %t front %v back %v sheet %v spark %v expired %v", s.r.HardwareRayQueriesActive(), front, back, only, spark, gone)
	near := func(a, b float32) bool { return mgl32.Abs(a-b) < .035 }
	if !near(front[0], .5) || !near(front[2], .25) || !near(back[0], .25) || !near(back[2], .5) || !near(only[0], 0) || !near(only[2], .5) || spark[1] < .55 || gone[1] > .02 {
		t.Fatal("mirror compositing")
	}

	atlas, err := s.r.UploadTexture(&gfx.TextureData{Width: 2, Height: 1, Format: gfx.FormatRGBA8Unorm, Mips: [][]byte{{255, 0, 0, 255, 0, 255, 0, 255}}})
	if err != nil {
		t.Fatal(err)
	}
	p.GPUEmitters = nil
	p.Looks = []gfx.ParticleLook{{Texture: atlas, Atlas: [2]uint16{2, 1}}}
	card.Color = white
	card.Look = 1
	p.Billboards = []gfx.Billboard{card}
	red := draw()
	p.Billboards[0].Age = .75
	green := draw()
	p.Billboards[0].Look = 0
	p.Billboards[0].GaussianDepth = .25
	blue := mgl32.Vec4{0, 0, 1, 1}
	p.Billboards[0].Color = blue
	splat := draw()
	t.Log("atlas and Gaussian", red, green, splat)
	if red[0] < .65 || red[1] > .2 || green[1] < .65 || green[0] > .2 || splat[2] < .7 {
		t.Fatal("particle appearance")
	}
}

// Off-centre parallel rays should reflect the card directly behind the
// corresponding part of the mirror, even when the camera moves back.
func TestOrthographicMirror(t *testing.T) {
	const size = 96
	s := causticStage(t, size, size, Config{})
	p := s.p
	p.Sun = gfx.DirectionalLight{}
	p.Views[0].Proj = orthoReverseZ(2, 2, .1, 30)
	s.put(shapes.CubeMesh(), gfx.MaterialParams{BaseColor: mgl32.Vec4{1, 1, 1, 1}, Metallic: 1, Roughness: .04}, mgl32.Vec3{0, 0, -4}, mgl32.Vec3{3, 3, .1})
	p.Billboards = []gfx.Billboard{{
		Position: mgl32.Vec3{1, 0, 12}, Right: mgl32.Vec3{1, 0, 0}, Up: mgl32.Vec3{0, 1, 0},
		HalfSize: mgl32.Vec2{.4, .4}, Color: mgl32.Vec4{1, 0, 0, 1},
	}}
	for _, z := range []float32{0, 6} {
		p.Views[0].View = mgl32.Translate3D(0, 0, -z)
		px := s.settle(2)
		card, centre := around(px, s.floorPixel(1, -4), size, 1), around(px, s.floorPixel(0, -4), size, 1)
		if !(card[0] > .8 && centre[0] < .05) {
			t.Errorf("eye z=%v: card %v, centre %v", z, card, centre)
		}
	}
}
