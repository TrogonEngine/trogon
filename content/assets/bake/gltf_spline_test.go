package bake_test

import (
	"math"
	"math/rand/v2"
	"testing"

	"github.com/trogonengine/trogon/foundation/core/contracts/assets"
)

// A spline becomes lines that stay with it as well as float32 values and
// ticks can, far from the origin and late in a clip too.
func TestImportSplineFarAndLate(t *testing.T) {
	const keys = 4
	for _, path := range []string{"translation", "rotation"} {
		parts, kind := 3, "VEC3"
		if path == "rotation" {
			parts, kind = 4, "VEC4"
		}
		for _, base := range []float32{0, 100, 300, 5000} {
			if path == "rotation" && base != 0 {
				continue
			}
			for _, late := range []float32{0, 300, 1000} {
				rng := rand.New(rand.NewPCG(1, uint64(base+late)))
				var times, values []float32 // in tangent, value, out tangent
				for k := range keys {
					times = append(times, late+float32(k)*.5)
					for p := range 3 * parts {
						v := rng.Float32()*2 - 1
						if p/parts == 1 {
							v += base
						} else {
							v *= 4
						}
						if path == "rotation" && p == 2*parts-1 {
							v = 2 // never near zero, which is no rotation
						}
						values = append(values, v)
					}
				}
				in, err := importBytes(t, "m.glb", triangle(t, func(g *glb, doc, _, _ map[string]any) {
					doc["animations"] = []any{map[string]any{"name": "ease",
						"channels": []any{map[string]any{"sampler": 0, "target": map[string]any{"node": 0, "path": path}}},
						"samplers": []any{map[string]any{"input": g.scalar(times...), "output": g.floats(kind, parts, values...), "interpolation": "CUBICSPLINE"}}}}
				}), nil)
				if err != nil {
					t.Errorf("%s near %v at %v s: %v", path, base, late, err)
					continue
				}
				got := decoded(t, in)[""].(*assets.Model).Animations[0].Channels[0].Keys
				if len(got) > 1500 {
					t.Errorf("%s near %v at %v s: %d keys", path, base, late, len(got))
				}
				// The steps of a value, and how far it goes in a step of a tick.
				near := 3e-5 + float64(base)*0x1p-21 + float64(late)*60*0x1p-23*.5
				for i, k := range got[1:] {
					if k.Tick <= got[i].Tick {
						t.Fatalf("%s near %v at %v s: key %d at tick %v after %v", path, base, late, i+1, k.Tick, got[i].Tick)
					}
					tick := (float64(k.Tick) + float64(got[i].Tick)) / 2
					s := min(int((tick/60-float64(late))/.5), keys-2)
					u := (tick/60 - float64(times[s])) / .5
					var want, line [4]float64
					var long, length float64
					for j := range parts {
						at := func(key, part int) float64 { return float64(values[(key*3+part)*parts+j]) }
						want[j] = (1+2*u)*(1-u)*(1-u)*at(s, 1) + u*(1-u)*(1-u)*.5*at(s, 2) + u*u*(3-2*u)*at(s+1, 1) - u*u*(1-u)*.5*at(s+1, 0)
						line[j] = (float64(k.Value[j]) + float64(got[i].Value[j])) / 2
						length, long = length+want[j]*want[j], long+line[j]*line[j]
					}
					for j := range parts {
						if path == "rotation" {
							want[j], line[j] = want[j]/math.Sqrt(length), line[j]/math.Sqrt(long)
						}
						if d := math.Abs(want[j] - line[j]); d > near {
							t.Fatalf("%s near %v at %v s: %v from the curve at tick %v, want %v", path, base, late, d, tick, near)
						}
					}
				}
			}
		}
	}
}
