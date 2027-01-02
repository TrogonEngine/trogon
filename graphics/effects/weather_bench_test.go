package effects_test

import (
	"math"
	"testing"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
	"github.com/trogonengine/trogon/graphics/effects"
)

// storm is a preset with enough particles for heavy weather, over hills.
func storm(t testing.TB, kind string, count int) (*effects.System, *effects.Weather) {
	t.Helper()
	e, err := effects.Preset(kind)
	if err != nil {
		t.Fatal(err)
	}
	e.Budget = 1 << 20
	e.Sources[0].Count = count
	if kind == "rain" {
		e.Sources[0].Lifetime = 66
	}
	sys, err := effects.New(e)
	if err != nil {
		t.Fatal(err)
	}
	return sys, &effects.Weather{
		Flow: func(p mgl32.Vec3, tick float64) mgl32.Vec3 {
			return mgl32.Vec3{1 + float32(math.Sin(tick/45+float64(p[2])*.3)), 0, .2}
		},
		Height:        func(x, z float32) float32 { return .3 * float32(math.Sin(float64(x))*math.Cos(float64(z))) },
		RippleSeconds: .22, RippleRadius: .14,
	}
}

func BenchmarkWeather(b *testing.B) {
	for _, weather := range []struct {
		kind  string
		count int
	}{{"rain", 6000}, {"snow", 900}} {
		// Jumping back over a step each frame is the worst case: every
		// flight in the air is repeated and stored again.
		for _, mode := range []string{"replay", "cached", "rewind"} {
			b.Run(weather.kind+"/"+mode, func(b *testing.B) {
				sys, w := storm(b, weather.kind, weather.count)
				play := effects.Play{ID: 8, Weather: w}
				if mode != "replay" {
					play.WeatherCache = new(effects.WeatherCache)
				}
				p := gfx.FramePacket{Billboards: make([]gfx.Billboard, 0, sys.Peak()), Looks: make([]gfx.ParticleLook, 0, 2)}
				tick := uint64(1 << 20)
				b.ReportAllocs()
				for b.Loop() {
					p.Reset()
					sys.Append(&p, play, tick, .5)
					if mode == "rewind" {
						tick -= 7
					} else {
						tick++
					}
				}
				b.ReportMetric(float64(len(p.Billboards)), "particles")
			})
		}
	}
}
