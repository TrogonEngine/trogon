package physics

import (
	"math"
	"math/rand/v2"
	"testing"
	"uuid"
)

// The original two passes without external compound proxies. Recompute
// the contact at the stopping position for every candidate, including the winner.
func referenceAdvance(sp *space, p, q vec3, r float32, dir vec3, limit float32, pusher uuid.UUID) sweepHit {
	h := sweepHit{dist: limit}
	for _, i := range sp.cand {
		sh := sp.at(i)
		if pusher != (uuid.UUID{}) && sh.id == pusher {
			continue
		}
		if sh.parts == nil {
			sh.stop(p, q, r, dir, &h)
			continue
		}
		for j := range sh.parts.parts {
			part := sh.partOf(j)
			part.stop(p, q, r, dir, &h)
		}
	}
	if !h.hit || h.dist == 0 {
		return h
	}
	cp, cq := madd(p, dir, h.dist), madd(q, dir, h.dist)
	for _, i := range sp.cand {
		sh := sp.at(i)
		if pusher != (uuid.UUID{}) && sh.id == pusher {
			continue
		}
		c := sh.distance(cp, cq, r)
		if c.dist <= float32(skin*1.5) && dot(dir, c.normal) < -1e-4 &&
			(c.dist < h.gap || c.dist == h.gap && uuidLess(sh.id, h.id)) && sh.entered(cp, cq, r, dir, c) {
			h.gap, h.normal, h.point, h.id = c.dist, c.normal, c.point, sh.id
		}
	}
	return h
}

func checkAdvance(t *testing.T, sp *space, p, q vec3, r float32, dir vec3, limit float32, mask uint32, pusher uuid.UUID) sweepHit {
	t.Helper()
	lo, hi := sweptBounds(p, q, r, dir, limit)
	sp.candidates(lo, hi, mask, uuid.UUID{})
	want := referenceAdvance(sp, p, q, r, dir, limit, pusher)
	got := sp.advance(p, q, r, dir, limit, pusher)
	if got.hit != want.hit || got.id != want.id || !same(got.dist, want.dist) || !same(got.gap, want.gap) ||
		!same3(got.normal, want.normal) || !same3(got.point, want.point) {
		t.Fatalf("p=%v q=%v r=%v dir=%v limit=%v mask=%d pusher=%v: got %+v, want %+v", p, q, r, dir, limit, mask, pusher, got, want)
	}
	return got
}

func TestAdvanceContactBits(t *testing.T) {
	// The static candidate is visited first. The lower dynamic ID wins
	// the tie only when the mask allows it and it isn't the pusher.
	wall := boxShape(9, vec3{}, vec3{1, 1, 1}, ident())
	other := wall
	other.id, other.layer = id(2), 2
	sp := newSpace([]shape{wall}, []shape{other}, nil)
	for _, tc := range []struct {
		mask         uint32
		pusher, want uuid.UUID
	}{
		{3, uuid.UUID{}, other.id},
		{3, other.id, wall.id},
		{1, uuid.UUID{}, wall.id},
		{2, other.id, uuid.UUID{}},
	} {
		h := checkAdvance(t, sp, vec3{-4, 0, 0}, vec3{-4, .5, 0}, .3, vec3{1, 0, 0}, 6, tc.mask, tc.pusher)
		if h.id != tc.want || h.hit != (tc.want != (uuid.UUID{})) {
			t.Fatalf("mask %d pusher %v: got %+v, want ID %v", tc.mask, tc.pusher, h, tc.want)
		}
	}

	rng := rand.New(rand.NewPCG(45, 73))
	shapes := randomShapes(rng, 48)
	for i := range shapes {
		shapes[i].id = id(byte(i + 1))
		shapes[i].layer = 1 << (i % 3)
	}
	// Several triangles share an ID, but only one has the winning contact.
	sp = newSpace(append(shapes[:24:24], cubeMesh(80, vec3{}, vec3{1, 1, 1})...), shapes[24:], nil)
	vec := func() vec3 { return vec3{rng.Float32() - .5, rng.Float32() - .5, rng.Float32() - .5} }
	for _, far := range []float32{.005, .5, 3, 20, 1000} {
		for i := range 160 {
			dir, _ := normalize(vec())
			p := madd(scale(vec(), 4), dir, -far)
			q := p
			switch i % 3 {
			case 1:
				q[1] += 1.2
			case 2:
				q = add(p, vec())
			}
			checkAdvance(t, sp, p, q, rng.Float32()*.6, dir, far+2, uint32(1+rng.IntN(7)), id(byte(rng.IntN(49))))
		}
	}
}

// Two faces of one mesh round to the same distance at the start. The
// nearer face becomes distinguishable at the stop. Skipping by collider
// ID instead of candidate index would discard it with the first face.
func TestAdvanceSameMesh(t *testing.T) {
	face := func(x float32) shape {
		sh := shape{id: id(1), layer: 1, tri: true, a: vec3{x, -1, -1}, b: vec3{x, 1, -1}, c: vec3{x, 0, 1}}
		sh.bounds()
		return sh
	}
	x := math.Nextafter32(-.5, -1)
	sp := newSpace([]shape{face(-.5), face(x)}, nil, nil)
	p := vec3{-1.75, 0, 0}
	h := checkAdvance(t, sp, p, p, .3, vec3{1, 0, 0}, 2, 1, uuid.UUID{})
	if !h.hit || h.point[0] != x {
		t.Fatalf("expected the nearer face at %v, got %+v", x, h)
	}
}

func TestAdvanceLastStep(t *testing.T) {
	// At 2^21, X has a spacing of 0.25. Each step advances about 0.004
	// and only the 32nd crosses the rounding midpoint. The last measured
	// gap is positive, but the contact at the new position is inside.
	wall := boxShape(1, vec3{1 << 21, 0, 0}, vec3{.5, 1, 1}, ident())
	sp := newSpace([]shape{wall}, nil, nil)
	p := vec3{1<<21 + 1, 0, 0}
	h := checkAdvance(t, sp, p, p, .491, vec3{-1, 0, 0}, 1, 1, uuid.UUID{})
	if !h.hit || !same(h.gap, float32(.25)-float32(.491)) {
		t.Fatalf("expected the final position's gap, got %+v", h)
	}
}

// Only the compound's first part shortens the sweep. At the resulting
// position the second part is closer and must supply the contact.
func TestAdvanceCompoundContact(t *testing.T) {
	half := vec3{.5, 1, 1}
	first := boxShape(1, vec3{}, half, ident())
	second := boxShape(2, vec3{-0x1p-24, 0, 0}, half, ident())
	group := shape{id: id(3), layer: 1, parts: &compound{parts: []shape{first, second}}, rot: ident()}
	group.bounds()
	wall := boxShape(4, vec3{1, 0, 0}, half, ident())
	sp := newSpace([]shape{wall}, []shape{group}, nil)
	p := vec3{-1.75, 0, 0}
	h := checkAdvance(t, sp, p, p, .3, vec3{1, 0, 0}, 3, 1, uuid.UUID{})
	if !h.hit || h.id != group.id || h.point[0] != math.Nextafter32(-.5, -1) {
		t.Fatalf("expected the second part's face, got %+v", h)
	}
}
