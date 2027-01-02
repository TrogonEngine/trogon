package physics

import (
	"math/rand/v2"
	"testing"
)

// A shape set down by a cast slides over the joints of a level floor.
func TestCastsSlideOverJoints(t *testing.T) {
	var tiles, hulls, balls []shape
	for i := range 10 {
		c, half := vec3{float32(i), -.5, 3}, vec3{.5, .5, 2}
		tiles = append(tiles, boxShape(byte(i+1), c, half, ident()))
		h := boxHull(t, c, ident(), half)
		h.id, h.layer = id(byte(i+1)), 1
		hulls = append(hulls, h)
	}
	for i := range 40 {
		balls = append(balls, capShape(byte(i+1), vec3{float32(i) * .25, -.5, 1}, vec3{float32(i) * .25, -.5, 5}, .5))
	}
	proxies := newSpace(tiles, nil, nil)
	for i := range tiles {
		if _, err := SetCompound(proxies, tiles[i].id, Compound{{Hull: proxyHull(t, hullBox(tiles[i].half))}}); err != nil {
			t.Fatal(err)
		}
	}
	land9 := newSpace(nil, nil, nil)
	setGround(t, land9, 5, land(-2, -2, .5, 33, 33, func(x, z float64) float64 { return 0 }))
	r := rand.New(rand.NewPCG(1, 2))
	down, east := vec3{0, -1, 0}, vec3{1, 0, 0}
	half := vec3{.4, .4, .4}
	for name, sp := range map[string]*space{"tiles": newSpace(tiles, nil, nil), "hulls": newSpace(hulls, nil, nil), "mesh": newSpace(flatGrid(1, 8, 0), nil, nil), "proxies": proxies, "ground": land9, "logs": newSpace(balls, nil, nil)} {
		sphere, capsule, box := 0, 0, 0
		for i := range 300 {
			p := vec3{1 + r.Float32(), 1 + 3*r.Float32(), 3.3}
			if name == "logs" {
				p[0] = 1 + .25*float32(i%4)
			}
			h, _ := sp.SphereCast(p, .4, down, 10, 1)
			if _, ok := sp.SphereCast(madd(p, down, h.Distance), .4, east, 5, 1); ok && name != "logs" {
				sphere++
			}
			q := add(p, vec3{0, 1, 0})
			h, _ = sp.CapsuleCast(p, q, .4, down, 10, 1)
			if _, ok := sp.CapsuleCast(madd(p, down, h.Distance), madd(q, down, h.Distance), .4, east, 5, 1); ok && name != "logs" {
				capsule++
			}
			h, _ = sp.BoxCast(p, ident(), half, down, 10, 1)
			if _, ok := sp.BoxCast(madd(p, down, h.Distance), ident(), half, east, 5, 1); ok {
				box++
			}
		}
		if sphere+capsule+box > 0 {
			t.Errorf("%s: caught %d spheres, %d capsules, %d boxes of 300", name, sphere, capsule, box)
		}
	}
	// The wall at the end of the floor still stops them, and says so.
	sp := newSpace(append(tiles, boxShape(99, vec3{8, 1, 3}, vec3{.5, 1, 2}, ident())), nil, nil)
	p := vec3{1.3, .4 + skin - 3e-8, 3.3}
	if h, ok := sp.SphereCast(p, .4, east, 20, 1); !ok || h.Entity != id(99) || h.Normal[0] > -.99 || !near(h.Distance, 7.5-1.3-.4-skin) {
		t.Errorf("sphere at the wall: %+v %t", h, ok)
	}
	if h, ok := sp.BoxCast(p, ident(), half, east, 20, 1); !ok || h.Entity != id(99) || h.Normal[0] > -.99 || !near(h.Distance, 7.5-1.3-.4-skin) {
		t.Errorf("box at the wall: %+v %t", h, ok)
	}
}
