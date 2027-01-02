package effects_test

import (
	"math"
	"slices"
	"testing"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
	"github.com/trogonengine/trogon/graphics/effects"
)

func TestWeatherSlope(t *testing.T) {
	// Falling along (2,-2,0) from y=1.5 onto y=x/2 hits at (1,.5,0), t=.5.
	sys := system(t, source(func(s *effects.Source) {
		s.Direction = mgl32.Vec3{0, -1, 0}
		s.Speed = 2
		s.Offset[1] = 1.5
		s.Stretch = .02
		s.Loops = 1
	}))
	w := &effects.Weather{
		Flow:          func(mgl32.Vec3, float64) mgl32.Vec3 { return mgl32.Vec3{2, 0, 0} },
		Height:        func(x, z float32) float32 { return x * .5 },
		RippleSeconds: .25, RippleRadius: .2,
	}
	play := effects.Play{ID: 45, Weather: w}
	before := frame(sys, play, 15, 0)
	if len(before) != 1 || !near(before[0].Position, mgl32.Vec3{.5, 1, 0}, 1e-5) || !near(before[0].Up, mgl32.Vec3{1, -1, 0}.Normalize(), 1e-5) {
		t.Fatalf("drifting streak: %+v", before)
	}
	var p gfx.FramePacket
	sys.Append(&p, play, 37, .5)
	if len(p.Billboards) != 1 || len(p.Looks) != 1 || p.Looks[0].Shader != gfx.ParticleShaderOf("trogon.ring") {
		t.Fatalf("missing ring: %+v looks %+v", p.Billboards, p.Looks)
	}
	hit := p.Billboards[0]
	normal := mgl32.Vec3{-.5, 1, 0}.Normalize()
	if !near(hit.Right.Cross(hit.Up), normal, 1e-4) || !near(hit.Position, mgl32.Vec3{1, .5, 0}.Add(normal.Mul(.003)), 1e-4) ||
		hit.Emitter != 45 || hit.Seed != before[0].Seed || math.Abs(float64(hit.Age)-.5) > 1e-4 || math.Abs(float64(hit.Color[3])-.5) > 1e-4 || math.Abs(float64(hit.HalfSize[0])-.11) > 1e-4 {
		t.Fatalf("incorrect impact: %+v", hit)
	}
	if got := frame(sys, play, 46, 0); len(got) != 0 {
		t.Fatal("expired ring persisted")
	}
	var target shaderTarget
	if err := w.AddShaders(&target); err != nil || !slices.Equal(target.names, []string{"trogon.ring"}) {
		t.Fatalf("shader registration: %v %v", err, target.names)
	}
	w.RippleSeconds = 0
	if got := frame(sys, play, 31, 0); len(got) != 0 {
		t.Fatal("zero-duration ring must remove the drop")
	}
}

func TestWeatherReplay(t *testing.T) {
	for _, kind := range []string{"snow", "rain"} {
		t.Run(kind, func(t *testing.T) {
			e, err := effects.Preset(kind)
			if err != nil {
				t.Fatal(err)
			}
			sys, err := effects.New(e)
			if err != nil {
				t.Fatal(err)
			}
			w := &effects.Weather{
				Flow: func(pos mgl32.Vec3, tick float64) mgl32.Vec3 {
					return mgl32.Vec3{float32(math.Sin(tick*.02 + float64(pos[2]))), 0, .2}
				},
				Height:        func(x, z float32) float32 { return 1 + x*.1 },
				RippleSeconds: .2, RippleRadius: .12,
			}
			play := effects.Play{ID: 8, Weather: w}
			before := frame(sys, play, 1, .75)
			frame(sys, play, 800, .1)
			if len(before) == 0 || len(before) > sys.Peak() || !slices.Equal(before, frame(sys, play, 1, .75)) {
				t.Fatal("seek changed particle output or exceeded budget")
			}
			impacts := 0
			for _, b := range before {
				if b.Position[1] < w.Height(b.Position[0], b.Position[2]) {
					t.Fatal("particle below terrain")
				}
				if b.Right != (mgl32.Vec3{}) {
					impacts++
				}
			}
			if impacts == 0 || impacts == len(before) {
				t.Fatal("expected a mix of impacts and falling particles")
			}
			p := gfx.FramePacket{Billboards: make([]gfx.Billboard, 0, sys.Peak()), Looks: make([]gfx.ParticleLook, 0, sys.Sources()+1)}
			if alloc := testing.AllocsPerRun(3, func() {
				p.Reset()
				sys.Append(&p, play, 1, .75)
			}); alloc != 0 {
				t.Fatalf("%v allocations", alloc)
			}
		})
	}
}

func TestWeatherStepBudget(t *testing.T) {
	sys := system(t, source(func(s *effects.Source) { s.Lifetime = 60000; s.Loops = 1 }))
	count := 0
	play := effects.Play{Weather: &effects.Weather{Flow: func(mgl32.Vec3, float64) mgl32.Vec3 { count++; return mgl32.Vec3{.1, 0, 0} }}}
	b := frame(sys, play, 59999, .5)
	if count > 96 || len(b) != 1 || math.Abs(float64(b[0].Position[0])-99.99917) > .0001 {
		t.Fatalf("long-lived flow samples %d: %v", count, b)
	}
}

func TestWeatherSweptRidge(t *testing.T) {
	// Both endpoints clear the ridge. A query at the current position
	// alone would allow a particle to cross the hill and reappear.
	sys := system(t, source(func(s *effects.Source) { s.Direction = mgl32.Vec3{1, 0, 0}; s.Speed = 10; s.Offset[1] = 1; s.Loops = 1 }))
	play := effects.Play{Weather: &effects.Weather{Height: func(x, z float32) float32 { return max(0, 2-(x-3)*(x-3)) }}}
	if got := frame(sys, play, 54, 0); len(got) != 0 {
		t.Fatal("crossed ridge")
	}
}
