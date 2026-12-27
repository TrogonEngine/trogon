package render

import (
	"testing"

	"github.com/go-gl/mathgl/mgl32"
)

func TestVulkanLiquidContact(t *testing.T) {
	s := liquidStage(t, Config{})
	var profile [3][5]float32
	for k, angle := range []float32{25, 90, 155} {
		cfg := LiquidConfig{Min: mgl32.Vec3{-.5, 0, -.5}, Max: mgl32.Vec3{.5, .9, .5}, Spacing: .05, Particles: 4096, Viscosity: .35, CapillaryLength: .075, ContactAngle: angle}
		l := s.liquid(cfg)
		initial := LiquidStep{Reset: true, Blocks: []LiquidBlock{{Min: cfg.Min, Max: mgl32.Vec3{.5, .4, .5}}}}
		start := s.run(l, initial, LiquidStep{}, 1)
		s.run(l, LiquidStep{}, LiquidStep{}, 100)
		for frame := range 8 {
			px := s.run(l, LiquidStep{}, LiquidStep{}, 6)
			if len(px) != len(start) || len(px) != 3200 {
				t.Fatal("volume changed", len(start), len(px))
			}
			var bins [5][]mgl32.Vec4
			for _, p := range px {
				distance := .5 - max(mgl32.Abs(p[0]), mgl32.Abs(p[2]))
				bin := min(4, int(distance/.05))
				bins[bin] = append(bins[bin], p)
			}
			for j, bin := range bins {
				if len(bin) == 0 {
					t.Fatalf("no samples in bin %d (frame %d)", j, frame)
				}
				profile[k][j] += top(bin) / 8
			}
		}
		t.Logf("angle %.0f heights %.5f, edge to centre %.5f, second difference %.5f, particles %d", angle, profile[k], profile[k][0]-profile[k][4], profile[k][0]-2*profile[k][1]+profile[k][2], len(start))
		if err := l.Close(); err != nil {
			t.Fatal(err)
		}
	}
	rise := func(index int) float32 { return profile[index][0] - profile[index][4] }
	if !(rise(0) > rise(1)+.005 && rise(1) > rise(2)+.005) {
		t.Errorf("wall response %v", profile)
	}
}
