package render

import (
	"github.com/go-gl/mathgl/mgl32"
	"github.com/trogonengine/trogon/core/contracts/gfx"
	"github.com/trogonengine/trogon/render/testscene"
	"testing"
	"time"
)

func TestLiquidSurfaceFeedback(t *testing.T) {
	s := volumeStage(t, Config{})
	l := s.liquid(LiquidConfig{Min: mgl32.Vec3{-2, -1, -2}, Max: mgl32.Vec3{2, 2, 2}, Spacing: .1, Particles: 4096})
	defer l.Close()
	points := []mgl32.Vec2{{0, 0}, {1.5, 1.5}}
	dst := make([]LiquidSurface, 2)
	request := func() {
		t.Helper()
		if ok, err := l.RequestSurface(points); !ok || err != nil {
			t.Fatal(ok, err)
		}
		if ok, err := l.RequestSurface(points); ok || err != nil {
			t.Fatal("overwriting query", ok, err)
		}
	}
	read := func() {
		t.Helper()
		start := time.Now()
		for {
			ok, err := l.PollSurface(dst)
			if err != nil {
				t.Fatal(err)
			}
			if ok {
				t.Log("samples", dst, time.Since(start))
				return
			}
			if time.Since(start) > 10*time.Second {
				t.Fatal("feedback timeout")
			}
			time.Sleep(time.Millisecond)
		}
	}
	request()
	read()
	if dst[0].Wet || dst[1].Wet {
		t.Fatal(dst)
	}
	for _, v := range []float32{0, 1} {
		block := LiquidBlock{Min: mgl32.Vec3{-.5, 0, -.5}, Max: mgl32.Vec3{.5, .5, .5}, Velocity: mgl32.Vec3{v, 0, 0}}
		if err := l.Step(LiquidStep{Seconds: .01, Reset: true, Blocks: []LiquidBlock{block}}); err != nil {
			t.Fatal(err)
		}
		request()
		if err := l.Step(LiquidStep{Seconds: .01, Reset: true}); err != nil {
			t.Fatal(err)
		}
		read()
		if !dst[0].Wet || dst[1].Wet || mgl32.Abs(dst[0].Height-.5) > .12 || mgl32.Abs(dst[0].Velocity[0]-v) > .35 {
			t.Fatal(dst)
		}
	}
}

func TestLiquidRaySurface(t *testing.T) {
	s := causticStage(t, 48, 48, Config{})
	s.looksDown(3)
	s.put(testscene.QuadMesh(), matte(.7), mgl32.Vec3{0, -.1, 0}, mgl32.Vec3{3, 1, 3})
	l := s.liquid(LiquidConfig{Min: mgl32.Vec3{-.75, 0, -.75}, Max: mgl32.Vec3{.75, 1, .75}, Spacing: .1, Particles: 4096})
	defer l.Close()
	fill := func(y float32) {
		t.Helper()
		if err := l.Step(LiquidStep{Seconds: .01, Reset: true, Blocks: []LiquidBlock{{Min: l.cfg.Min, Max: mgl32.Vec3{.75, y, .75}}}}); err != nil {
			t.Fatal(err)
		}
		start := time.Now()
		for {
			s.p.Instances = s.p.Instances[:1]
			s.p.Liquids = nil
			ready, err := l.AppendTraced(s.p)
			if err != nil {
				t.Fatal(err)
			}
			if ready {
				break
			}
			if time.Since(start) > 5*time.Second {
				t.Fatal("timed out waiting for surface")
			}
			time.Sleep(time.Millisecond)
		}
	}
	measure := func() float32 {
		f := captureCaustics(t, s, ReferenceSettings{Samples: 1, Centred: true, Bounces: 3})
		if len(f.Glass) == 0 {
			t.Fatal("missing ray geometry")
		}
		h := f.Glass[24*48+24]
		if h.Object != 2 || h.Normal[1] < .9 {
			t.Fatal("water guide", h)
		}
		return h.Depth
	}
	fill(.3)
	a := measure()
	fill(.6)
	b := measure()
	if a-b < .20 {
		t.Fatal("stale water", a, b)
	}
	s.p.Sun = gfx.DirectionalLight{Direction: mgl32.Vec3{.2, -1, 0}, Color: mgl32.Vec3{1, 1, 1}, Shadows: true}
	s.p.Environment.Caustics = gfx.Caustics{Photons: 8192}
	s.focused(3)
	t.Log("water depths and photon casters", a, b, s.r.views[0].caustics.casters)
	if len(s.r.views[0].caustics.casters) != 1 {
		t.Fatal("water not selected")
	}
	s.p.Instances = s.p.Instances[:1]
	s.settle(3)
	if s.r.CausticsActive(0) {
		t.Fatal("stale caustics")
	}
}
