package main

import (
	"math"
	"math/rand/v2"

	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
)

// Layered sandstone stacks break up the low sun. They are ordinary mesh
// casters so the shafts move through the haze as the sun travels.
func sandstone() *gfx.MeshData {
	m := &gfx.MeshData{Label: "sandstone fins", Format: gfx.MeshPosNormalUVTangentUV1Color}
	rng := rand.New(rand.NewPCG(657, 33))
	tri := func(a, b, c vec, tint float32) {
		t := b.Sub(a)
		n := t.Cross(c.Sub(a)).Normalize()
		t = t.Normalize()
		i := uint32(len(m.Vertices) / gfx.MeshExtraVertexFloats)
		for _, p := range [3]vec{a, b, c} {
			m.Vertices = append(m.Vertices, p[0], p[1], p[2], n[0], n[1], n[2], 0, 0, t[0], t[1], t[2], 1, 0, 0, tint, .93*tint, .85*tint, 1)
		}
		m.Indices = append(m.Indices, i, i+1, i+2)
	}
	// One fractured outline runs through the whole stack. Hard layers
	// project beyond softer beds. Loose stone flares out at the base.
	type layer struct{ level, radius float32 }
	beds := []layer{
		{0, 2.3}, {.27, 1.67}, {.41, 1.08}, {.51, .89}, {.535, .86}, {.549, .93},
		{.566, .94}, {.58, .84}, {.605, .79}, {.655, .81}, {.677, .76},
		{.707, .72}, {.72, .77}, {.735, .76}, {.748, .69}, {.839, .65},
		{.859, .6}, {.903, .55}, {.917, .6}, {.947, .61}, {.953, .51},
		{.983, .50}, {1, .39},
	}
	stack := func(x, z, h, w, depth float32) {
		sides := 38
		profile := beds
		if z < -29 {
			sides = 17
			profile = []layer{beds[0], beds[2], beds[6], beds[9], beds[14], beds[18], beds[21], beds[22]}
		}
		ring, next := make([]vec, sides), make([]vec, sides)
		seed := rng.Float32() * 6
		lean := .2 * sin(seed)
		for j, bed := range profile {
			tint := .6 + .31*rng.Float32()
			u := bed.level
			for i := range sides {
				a := 2 * math.Pi * float32(i) / float32(sides)
				// Cut long, uneven ravines down folded, blocky walls.
				sa, ca := sin(a), cos(a)
				facet := 1 / max(.76, max(float32(math.Abs(float64(sa))), float32(math.Abs(float64(ca)))))
				crack := max(0, cos(6*a+seed)+.42*sin(11*a-.2*seed))
				flute := .089*sin(5*a+seed+u) + .068*sin(13*a-seed) + .04*cos(17*a+u)
				r := bed.radius * facet * (1 + flute - .19*crack*crack + .041*rng.Float32())
				y := (h+3)*u - 3 + u*(.085*sin(5*a+seed)+.31*sin(2*a-seed)+.15*cos(3*a))
				next[i] = vec{x + w*(ca*r+lean*(u-.5)), y, z + depth*(sa*r+.13*u*cos(seed))}
			}
			if j > 0 {
				for i := range sides {
					k := (i + 1) % sides
					face := tint * (.97 + .11*sin(float32(i)*3+seed))
					tri(ring[i], next[i], ring[k], face)
					tri(ring[k], next[i], next[k], face)
				}
			}
			ring, next = next, ring
		}
		top := vec{x + w*lean*.5, h + .19, z + depth*.13*cos(seed)}
		for i := range sides {
			tri(top, ring[(i+1)%sides], ring[i], .89)
		}
	}
	// Sunlit gaps frame the far end of the valley.
	stack(9.96, -10.7, 9.22, .87, .98)
	stack(10.27, -10.84, 7.35, .75, .88)
	stack(6.89, -8.8, 7.58, .53, .69)
	stack(6.39, -8.6, 5.92, .68, .71)
	stack(17.4, -14.1, 11.1, 2.09, 2.31)
	stack(20.6, -13.7, 12.8, 3.6, 3.6)
	stack(20.8, -19, 8.5, 3.4, 3)
	stack(16.9, -42, 10.9, 4.19, 3.62)
	stack(13.3, -40, 8.6, 2.12, 2.5)
	stack(19.7, -39, 8.6, 1.78, 2.93)
	stack(-31, -43, 9.18, 7.3, 4.1)
	stack(-23, -42, 7.83, 3.49, 2.67)
	stack(-35, -40, 11.45, 6.46, 4.92)
	for i := range 26 {
		x := float32(i)*5 - 64
		stack(x, -71-28*rng.Float32(), 3.9+rng.Float32()*5.5, 4+5*rng.Float32(), 4)
	}
	return m
}
