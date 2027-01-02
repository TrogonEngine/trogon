package cloth

import (
	"math/rand/v2"
	"slices"
	"testing"
)

func sailFaces() (faces [][3]int) {
	for j := 0; j < 14; j++ {
		for i := 0; i < 14-j; i++ {
			a := j*(31-j)/2 + i
			d := a + 15 - j
			faces = append(faces, [3]int{a, a + 1, d})
			if i+j < 13 {
				faces = append(faces, [3]int{a + 1, d + 1, d})
			}
		}
	}
	return faces
}

func TestPanelParity(t *testing.T) {
	rng := rand.New(rand.NewPCG(11, 32))
	faces := sailFaces()
	var s, ref Solver
	for step := range 300 {
		pos := restSail()
		pin := make([]bool, len(pos))
		for i, p := range pos {
			pin[i] = rng.IntN(7) == 0
			if step%3 != 0 {
				p[0] += rng.Float32() * .3
				p[1] += rng.Float32() * .26
				p[2] = rng.Float32() * .1
			}
			for k := range 3 {
				pos[i][(k+step)%3] = p[k]
			}
		}
		if step%5 == 1 {
			pos[119] = scale(add(add(pos[0], pos[1]), pos[15]), 1.0/3)
		}
		want := slices.Clone(pos)
		smallContacts(want, pin, .022)
		ref.faceContacts(want, pin, faces, .022)
		s.contacts(pos, pin, faces, .022)
		if !slices.Equal(pos, want) {
			t.Fatalf("changed projection order at step %d", step)
		}
	}
}

func BenchmarkPanelFaces(b *testing.B) {
	pos, faces := restSail(), sailFaces()
	pin := make([]bool, len(pos))
	for _, mode := range []string{"grid", "mask"} {
		b.Run(mode, func(b *testing.B) {
			var s Solver
			s.faceContacts(pos, pin, faces, .022)
			b.ReportAllocs()
			for b.Loop() {
				if mode == "grid" || !clearPanel(pos, faces, .022) {
					s.faceContacts(pos, pin, faces, .022)
				}
			}
		})
	}
}
