package effects_test

import (
	"math"
	"math/rand/v2"
	"reflect"
	"sync"
	"testing"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
	"github.com/trogonengine/trogon/graphics/effects"
)

// drifting is a random source that Weather can move.
func drifting(r *rand.Rand, name string) effects.Source {
	s := random(r, name)
	s.Local, s.Floor = false, nil
	return s
}

// TestWeatherCacheKeepsThePicture plays random effects through random seeks,
// pauses and edits, and compares each frame with one sampled without a cache.
func TestWeatherCacheKeepsThePicture(t *testing.T) {
	same := func(t *testing.T, sys *effects.System, play effects.Play, tick uint64, alpha float32) int {
		t.Helper()
		var got, want gfx.FramePacket
		sys.Append(&got, play, tick, alpha)
		play.WeatherCache = nil
		sys.Append(&want, play, tick, alpha)
		if !reflect.DeepEqual(got, want) {
			t.Fatalf("tick %d+%v: the cache changed the picture", tick, alpha)
		}
		return len(want.Billboards)
	}
	drawn := 0
	for seed := range uint64(300) {
		r := rand.New(rand.NewPCG(seed, 7))
		flow := func() func(mgl32.Vec3, float64) mgl32.Vec3 {
			if r.IntN(4) == 0 {
				return nil
			}
			gust := r.Float32() * 4
			return func(p mgl32.Vec3, tick float64) mgl32.Vec3 {
				return mgl32.Vec3{gust * float32(math.Sin(tick*.05+float64(p[2]))), 0, gust * .3}
			}
		}
		height := func() func(x, z float32) float32 {
			if r.IntN(4) == 0 {
				return nil
			}
			base, tilt := r.Float32()*8-6, r.Float32()-.5
			return func(x, z float32) float32 { return base + tilt*x + .2*z }
		}
		systems := []*effects.System{
			system(t, drifting(r, "a"), random(r, "b"), drifting(r, "c")),
			system(t, drifting(r, "a"), drifting(r, "b"), drifting(r, "c")),
			system(t, drifting(r, "a")),
		}
		sys := systems[0]
		w := &effects.Weather{Flow: flow(), Height: height(), RippleSeconds: .3, RippleRadius: .2}
		play := effects.Play{ID: uint32(seed), Start: 40, Weather: w, WeatherCache: new(effects.WeatherCache)}
		wind := float32(1)
		tick := uint64(40)
		for range 150 {
			switch r.IntN(40) {
			case 0:
				tick = 30 + r.Uint64N(600)
			case 1:
				tick -= min(tick, r.Uint64N(20))
			case 2:
				w.Flow = flow()
			case 3:
				w.Height = height()
			case 4:
				w.RippleSeconds, w.RippleRadius = r.Float32()*.5, r.Float32()*.5
			case 5:
				w.RippleSeconds = 0
			case 6:
				play.Pose = effects.Pose{Position: mgl32.Vec3{r.Float32(), r.Float32(), 0}, Rotation: mgl32.Quat{W: 1, V: mgl32.Vec3{0, r.Float32()}}}
			case 7:
				speed := r.Float32() * .1
				play.Follow = func(tick float64) effects.Pose { return effects.Pose{Position: mgl32.Vec3{speed * float32(tick)}} }
			case 8:
				play.Follow = nil
			case 9:
				play.ID, play.Start = uint32(r.IntN(3)), 40+r.Uint64N(9)
			case 10:
				play.Stop = r.Uint64N(300)
			case 11:
				sys = systems[r.IntN(3)]
			case 12: // The same function reads a new setting.
				w.Flow = func(mgl32.Vec3, float64) mgl32.Vec3 { return mgl32.Vec3{wind} }
				same(t, sys, play, tick, 0)
				wind = -wind
				play.WeatherCache.Reset()
			case 13: // Pause.
			default:
				tick++
			}
			drawn += same(t, sys, play, tick, r.Float32())
		}
	}
	if drawn < 100000 {
		t.Fatalf("only %d particles compared", drawn)
	}
}

// Each live particle needs a slot of its own: sharing one would repeat whole
// flights. A frame then samples the wind once, or twice as a step completes.
func TestWeatherCacheContinuesFlights(t *testing.T) {
	for seed := range uint64(200) {
		r := rand.New(rand.NewPCG(seed, 9))
		calls := 0
		sys := system(t, drifting(r, "a"), drifting(r, "b"))
		play := effects.Play{WeatherCache: new(effects.WeatherCache), Weather: &effects.Weather{
			Flow: func(p mgl32.Vec3, _ float64) mgl32.Vec3 { calls++; return mgl32.Vec3{p[2]} },
		}}
		frame(sys, play, 0, .5)
		for tick := uint64(1); tick < 500; tick++ {
			calls = 0
			if live := len(frame(sys, play, tick, .5)); calls > 2*live {
				t.Fatalf("seed %d, tick %d: %d wind samples for %d particles", seed, tick, calls, live)
			}
		}
	}
}

func TestWeatherCacheDoesNotAllocate(t *testing.T) {
	for _, kind := range []string{"rain", "snow"} {
		sys, w := storm(t, kind, 600)
		play := effects.Play{ID: 8, Weather: w, WeatherCache: new(effects.WeatherCache)}
		p := gfx.FramePacket{Billboards: make([]gfx.Billboard, 0, sys.Peak()), Looks: make([]gfx.ParticleLook, 0, 2)}
		tick := uint64(0)
		if n := testing.AllocsPerRun(200, func() {
			p.Reset()
			sys.Append(&p, play, tick, .5)
			tick++
		}); n != 0 || len(p.Billboards) == 0 {
			t.Fatalf("%s: %v allocations for %d particles", kind, n, len(p.Billboards))
		}
	}
}

func TestWeatherCacheShared(t *testing.T) {
	sys, w := storm(t, "rain", 300)
	play := effects.Play{ID: 8, Weather: w, WeatherCache: new(effects.WeatherCache)}
	alone := play
	alone.WeatherCache = nil
	var group sync.WaitGroup
	for g := range uint64(4) {
		group.Go(func() {
			for tick := g * 7; tick < g*7+60; tick++ {
				if !reflect.DeepEqual(frame(sys, play, tick, .25), frame(sys, alone, tick, .25)) {
					t.Errorf("tick %d: sharing changed the picture", tick)
					return
				}
				if tick%20 == 0 {
					play.WeatherCache.Reset()
				}
			}
		})
	}
	group.Wait()
}
