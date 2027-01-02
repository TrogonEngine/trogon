package physics

import "testing"

// BenchmarkCharacterSweep measures the controller's sweep, including the
// broad phase and the choice of contact after travelling a positive distance.
func BenchmarkCharacterSweep(b *testing.B) {
	body := charShape(9, vec3{0, skin, 0}, .3, 1.2)
	wall := boxShape(1, vec3{2.125, 1, 0}, vec3{.125, 2, 3}, ident())
	side := boxShape(2, vec3{0, 1, 2.125}, vec3{3, 2, .125}, ident())
	floor := cubeMesh(3, vec3{0, -.25, 0}, vec3{4, .25, 4})
	// The swept bounds include this post but the diagonal path clears it.
	post := boxShape(4, vec3{.375, 1, 1.75}, vec3{.125, 1, .125}, ident())
	diagonal, _ := normalize(vec3{1, 0, 1})
	const travel = 3
	for _, tc := range []struct {
		name       string
		statics    []shape
		dir        vec3
		candidates int
		hit        bool
	}{
		{"wall", []shape{wall}, vec3{1, 0, 0}, 1, true},
		{"corner-on-mesh", append(floor, wall, side), diagonal, 4, true},
		{"miss-post", []shape{post}, diagonal, 1, false},
	} {
		b.Run(tc.name, func(b *testing.B) {
			sp := newSpace(tc.statics, nil, nil)
			lo, hi := sweptBounds(body.a, body.b, body.radius, tc.dir, travel)
			sp.candidates(lo, hi, body.mask, body.id)
			if len(sp.cand) != tc.candidates {
				b.Fatalf("got %d candidates, want %d", len(sp.cand), tc.candidates)
			}
			h := sp.sweep(body.a, body.b, body.radius, tc.dir, travel, body.mask, body.id)
			if h.hit != tc.hit {
				b.Fatalf("got %+v, want hit %v", h, tc.hit)
			}
			if tc.hit {
				// At the corner both walls stop the capsule together. The
				// smaller ID wins and the floor triangles do not impede it.
				want := (2 - body.radius - skin) / tc.dir[0]
				if h.id != wall.id || !near(h.dist, want) || !near(h.normal[0], -1) {
					b.Fatalf("want wall at %g, got %+v", want, h)
				}
			} else if h.dist != travel {
				b.Fatalf("miss travelled %g, want %d", h.dist, travel)
			}
			b.ReportAllocs()
			for b.Loop() {
				sp.sweep(body.a, body.b, body.radius, tc.dir, travel, body.mask, body.id)
			}
		})
	}
}
