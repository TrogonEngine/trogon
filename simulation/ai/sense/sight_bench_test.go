package sense_test

import (
	"fmt"
	"testing"
	"uuid"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/trogonengine/trogon/simulation/ai/sense"
)

// Every watcher has every target in its cone. Warm through a whole round so
// the result includes the work of keeping all the visible targets up to date.
func BenchmarkSight(b *testing.B) {
	for _, tc := range []struct {
		n, targets int
		blocked    bool
	}{
		{1000, 1, false},
		{200, 200, true},
		{200, 200, false},
		{1000, 1000, true},
		{1000, 1000, false},
	} {
		b.Run(fmt.Sprintf("%dx%d/blocked=%t", tc.n, tc.targets, tc.blocked), func(b *testing.B) {
			s, w := see(b, eyes), crowd(tc.n)
			space := &wall{at: 50}
			if tc.blocked {
				space.at = 5
			}
			targets := make([]sense.Target, tc.targets)
			for i := range targets {
				targets[i] = sense.Target{ID: uuid.UUID{2, byte(i >> 8), byte(i)}, At: mgl32.Vec3{10, 0, float32(i%7) - 3}}
			}
			// Use a large first budget to fill the memories in one tick.
			s.Rays = len(w) * len(targets)
			if err := s.Step(0, space, w, targets); err != nil {
				b.Fatal(err)
			}
			s.Rays = sense.DefaultRays
			b.ReportAllocs()
			now := uint64(1)
			for b.Loop() {
				if err := s.Step(now, space, w, targets); err != nil {
					b.Fatal(err)
				}
				now++
			}
		})
	}
}
