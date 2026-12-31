package cloth

import (
	"math"
	"math/rand/v2"
	"slices"
	"testing"
)

func scanContacts(pos []V, pinned []bool, gap float32) {
	for i := range pos {
		for j := 0; j < i; j++ {
			if pos[i][1]-pos[j][1] < gap && pos[j][1]-pos[i][1] < gap {
				particle(pos, pinned, i, j, gap)
			}
		}
	}
}

func TestSmallContactOrder(t *testing.T) {
	const gap = float32(.022)
	rng := rand.New(rand.NewPCG(18, 62))
	for n := 0; n <= smallNet; n++ {
		pos := make([]V, n)
		pinned := make([]bool, n)
		for _, step := range []float32{0, .005, .016, gap, -.005} {
			for i := range pos {
				pos[i] = V{.042 * rng.Float32(), float32(i)*step + gap*rng.Float32(), .024 * rng.Float32()}
				pinned[i] = rng.IntN(4) == 0
			}
			// Force a correction that would invalidate a cached height.
			if n >= 10 {
				pos[7], pos[8], pos[9] = V{0, 8, 0}, V{0, 7.996, 0}, V{0, 8.024, 0}
				pinned[7], pinned[8], pinned[9] = false, true, false
			}
			want := slices.Clone(pos)
			for pass := 0; pass < 3; pass++ {
				scanContacts(want, pinned, gap)
				smallContacts(pos, pinned, gap)
				if !slices.Equal(pos, want) {
					t.Fatalf("n=%d step=%v pass=%d", n, step, pass)
				}
			}
		}
	}
}

// Same triangular grid and dimensions as the Harbor main sail at rest.
func restSail() []V {
	pos := make([]V, 0, 120)
	for j := 0; j <= 14; j++ {
		for i := 0; i <= 14-j; i++ {
			x, y := float32(i)/14, float32(j)/14
			var arc float32
			if y < 1 {
				arc = (1 - y) * float32(math.Sin(math.Pi*float64(x/(1-y))))
			}
			pos = append(pos, V{2.52 * x, 4.91 * (y + .077*x - .026*arc), 0})
		}
	}
	return pos
}

func BenchmarkSmallContacts(b *testing.B) {
	for _, test := range []struct {
		name string
		fn   func([]V, []bool, float32)
	}{{"Scan", scanContacts}, {"Prefix", smallContacts}} {
		b.Run(test.name, func(b *testing.B) {
			pos := restSail()
			pin := make([]bool, len(pos))
			b.ReportAllocs()
			for b.Loop() {
				test.fn(pos, pin, .022)
			}
		})
	}
}
