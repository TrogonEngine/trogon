package nav_test

import (
	"bytes"
	"fmt"
	"math"
	"math/rand/v2"
	"slices"
	"testing"

	nav "github.com/trogonengine/trogon/simulation/navigation"
)

// islands is two floors, 10 m apart from edge to edge along X, on the same
// mesh. The far one is 2 m higher.
func islands(t testing.TB) nav.Mesh {
	return bake(t, meshConfig(30),
		box(vec{X: 5, Y: -0.25, Z: 15}, vec{X: 5, Y: 0.25, Z: 15}),
		box(vec{X: 25, Y: 1.75, Z: 15}, vec{X: 5, Y: 0.25, Z: 15}))
}

func withLinks(t testing.TB, m nav.Mesh, links ...nav.MeshLink) nav.Mesh {
	t.Helper()
	m, err := m.WithLinks(links)
	if err != nil {
		t.Fatal(err)
	}
	return m
}

func setLink(t testing.TB, m nav.Mesh, link int, enabled bool) nav.Mesh {
	t.Helper()
	m, err := m.WithLink(link, enabled)
	if err != nil {
		t.Fatal(err)
	}
	return m
}

// checkHops checks that each hop goes from one end of its link to the
// other, and that a straight walk joins all other corners.
func checkHops(t *testing.T, m nav.Mesh, q *nav.MeshQuery, p nav.MeshPath) {
	t.Helper()
	links, at := m.Links(), 0
	points, hops := slices.Clone(p.Points), slices.Clone(p.Hops)
	for _, h := range hops {
		from, to, ok := m.LinkEnds(h.Link)
		a, b := points[h.Step], points[h.Step+1]
		l := links[h.Link]
		if !ok || l.Disabled || h.Kind != l.Kind || !(a == from && b == to || l.TwoWay && a == to && b == from) {
			t.Fatalf("hop %+v from %v to %v, link %+v from %v to %v", h, a, b, l, from, to)
		}
		checkWalk(t, m, q, nav.MeshPath{Points: points[at : h.Step+1]})
		at = h.Step + 1
	}
	checkWalk(t, m, q, nav.MeshPath{Points: points[at:]})
}

func near(a, b vec) bool { return math.Hypot(math.Hypot(a.X-b.X, a.Y-b.Y), a.Z-b.Z) < 0.9 }

func TestMeshLink(t *testing.T) {
	bare := islands(t)
	start, goal := vec{X: 2, Z: 2}, vec{X: 28, Y: 2, Z: 28}
	var q nav.MeshQuery
	if p := q.Find(bare, start, goal); !p.Partial || p.Reason != nav.Unreachable {
		t.Fatalf("islands without a link: %+v", p)
	}
	jump := nav.MeshLink{Kind: "jump", From: vec{X: 9.8, Z: 15}, To: vec{X: 20.2, Y: 2, Z: 15}, Cost: 12}
	m := withLinks(t, bare, jump)
	p := q.Find(m, start, goal)
	if p.Partial || len(p.Hops) != 1 || p.Hops[0].Link != 0 || p.Hops[0].Kind != "jump" {
		t.Fatalf("path %+v", p)
	}
	if a, b := p.Points[p.Hops[0].Step], p.Points[p.Hops[0].Step+1]; !near(a, jump.From) || !near(b, jump.To) {
		t.Fatalf("the jump goes from %v to %v", a, b)
	}
	checkHops(t, m, &q, p)
	// The cost of the link is part of the path's.
	dearer, cost := jump, p.Cost
	dearer.Cost += 5
	if p := q.Find(withLinks(t, bare, dearer), start, goal); math.Abs(p.Cost-cost-5) > 0.01 {
		t.Fatalf("cost %v with a link of 17, %v with one of 12", p.Cost, cost)
	}
	// One way only.
	if p := q.Find(m, goal, start); !p.Partial || p.Reason != nav.Unreachable || len(p.Hops) != 0 {
		t.Fatalf("back over a one-way jump: %+v", p)
	}
	jump.TwoWay = true
	both := withLinks(t, bare, jump)
	if p := q.Find(both, goal, start); p.Partial || len(p.Hops) != 1 || !near(p.Points[p.Hops[0].Step], jump.To) {
		t.Fatalf("back over a two-way jump: %+v", p)
	}
	// Some agents cannot jump.
	heavy, err := nav.NewProfile(nil, "jump")
	if err != nil {
		t.Fatal(err)
	}
	q.Profile = heavy
	if p := q.Find(both, start, goal); !p.Partial || len(p.Hops) != 0 {
		t.Fatalf("an agent without jumps: %+v", p)
	}
	// The mesh without links is as it was.
	q.Profile = nav.Profile{}
	if p := q.Find(bare, start, goal); !p.Partial {
		t.Fatal("WithLinks changed the mesh it was called on")
	}
}

// Closing a door sends agents the long way round, and bakes nothing.
func TestMeshDoor(t *testing.T) {
	// A wall across the floor, with a gap at one end. The door is in the
	// middle, too narrow for the mesh to pass.
	wall := box(vec{X: 10, Y: 1, Z: 8}, vec{X: 0.2, Y: 1, Z: 8})
	m := withLinks(t, bake(t, meshConfig(20), floor(20), wall),
		nav.MeshLink{Kind: "door", From: vec{X: 9, Z: 5}, To: vec{X: 11, Z: 5}, Cost: 2, TwoWay: true})
	start, goal := vec{X: 4, Z: 5}, vec{X: 16, Z: 5}
	cache := nav.NewPathCache(4)
	q := nav.MeshQuery{Cache: cache}
	open := q.Find(m, start, goal)
	if len(open.Hops) != 1 || open.Partial || math.Abs(pathLength(open.Points)-12) > 0.5 {
		t.Fatalf("through the door: %+v", open)
	}
	shut := setLink(t, m, 0, false)
	if p := q.Find(shut, start, goal); p.Cached || p.Partial || len(p.Hops) != 0 || pathLength(p.Points) < 20 {
		t.Fatalf("around the shut door: %+v", p)
	}
	if p := q.Find(shut, start, goal); !p.Cached {
		t.Fatal("no hit while nothing changed")
	}
	if p := q.Find(setLink(t, shut, 0, false), start, goal); !p.Cached {
		t.Fatal("shutting a shut door dropped the path")
	}
	again := setLink(t, shut, 0, true)
	if p := q.Find(again, start, goal); p.Cached || len(p.Hops) != 1 {
		t.Fatalf("through the door again: %+v", p)
	}
	// The way round is better than an expensive door.
	dear := withLinks(t, m, nav.MeshLink{Kind: "door", From: vec{X: 9, Z: 5}, To: vec{X: 11, Z: 5}, Cost: 40, TwoWay: true})
	if p := q.Find(dear, start, goal); p.Cached || p.Partial || len(p.Hops) != 0 {
		t.Fatalf("past an expensive door: %+v", p)
	}
}

// A teleport far cheaper than its length is found even though it starts
// away from the goal.
func TestMeshTeleport(t *testing.T) {
	m := withLinks(t, bake(t, meshConfig(48), floor(48)),
		nav.MeshLink{Kind: "teleport", From: vec{X: 2, Z: 2}, To: vec{X: 45, Z: 45}, Cost: 0.5})
	var q nav.MeshQuery
	p := q.Find(m, vec{X: 8, Z: 8}, vec{X: 44, Z: 44})
	if p.Partial || len(p.Hops) != 1 || p.Cost > 30 { // 50 m on foot
		t.Fatalf("path %+v", p)
	}
	checkHops(t, m, &q, p)
}

func TestMeshLinkErrors(t *testing.T) {
	m := islands(t)
	ok := nav.MeshLink{From: vec{X: 9, Z: 5}, To: vec{X: 21, Y: 2, Z: 5}, Cost: 1}
	for i, f := range []func(l *nav.MeshLink){
		func(l *nav.MeshLink) { l.To = l.From },
		func(l *nav.MeshLink) { l.From.X = -1 },
		func(l *nav.MeshLink) { l.To.Y = math.NaN() },
		func(l *nav.MeshLink) { l.Cost = 0 },
		func(l *nav.MeshLink) { l.Cost = math.Inf(1) },
	} {
		l := ok
		f(&l)
		if _, err := m.WithLinks([]nav.MeshLink{ok, l}); err == nil {
			t.Errorf("link %d accepted", i)
		}
	}
	if _, err := withLinks(t, m, ok).WithLink(1, true); err == nil {
		t.Error("enabled a link that does not exist")
	}
	if _, err := (nav.Mesh{}).WithLinks(nil); err == nil {
		t.Error("links on a zero mesh")
	}
}

// randomLinks joins random places, some without ground.
func randomLinks(r *rand.Rand, size float64, n int) []nav.MeshLink {
	place := func() vec { return vec{X: r.Float64() * size, Z: r.Float64() * size} }
	var out []nav.MeshLink
	for range n {
		out = append(out, nav.MeshLink{
			Kind: []string{"jump", "ladder", "door"}[r.IntN(3)], From: place(), To: place(),
			Cost: 0.5 + r.Float64()*20, TwoWay: r.IntN(2) == 0, Disabled: r.IntN(4) == 0,
		})
	}
	return out
}

func describe(p nav.MeshPath) string {
	return fmt.Sprint(p.Points, p.Polys, p.Hops, p.Cost, p.Reason, p.Expanded)
}

// While crates come and go and links open and close, a cache gives what a
// new search does, and a rebaked mesh what a new bake does. A mesh loaded
// from its bytes is the same mesh.
func TestMeshLinksChange(t *testing.T) {
	const size = 32
	r := rand.New(rand.NewPCG(7, 8))
	noJump, err := nav.NewProfile(nil, "jump")
	if err != nil {
		t.Fatal(err)
	}
	hops, hits := 0, 0
	for range 6 {
		solids := crates(r.Uint64(), size)
		m := withLinks(t, bake(t, meshConfig(size), solids...), randomLinks(r, size, 12)...)
		cache := nav.NewPathCache(64)
		cached := []*nav.MeshQuery{{Cache: cache}, {Cache: cache, Profile: noJump}}
		var pairs [][2]vec
		for range 8 {
			pairs = append(pairs, [2]vec{{X: r.Float64() * size, Z: r.Float64() * size}, {X: r.Float64() * size, Z: r.Float64() * size}})
		}
		for range 25 {
			if r.IntN(3) == 0 {
				at := vec{X: r.Float64() * size, Y: 0.5, Z: r.Float64() * size}
				half := vec{X: 0.7, Y: 0.5, Z: 0.7}
				solids = append(solids, box(at, half))
				if m, err = m.Rebake(solids, nav.Bounds{Min: vec{X: at.X - 0.7, Z: at.Z - 0.7}, Max: vec{X: at.X + 0.7, Y: 1, Z: at.Z + 0.7}}); err != nil {
					t.Fatal(err)
				}
			} else {
				m = setLink(t, m, r.IntN(12), r.IntN(2) == 0)
			}
			fresh := withLinks(t, bake(t, meshConfig(size), solids...), m.Links()...)
			if !bytes.Equal(encode(t, m), encode(t, fresh)) {
				t.Fatal("a rebaked mesh with links is not the one a new bake gives")
			}
			var loaded nav.Mesh
			if err := loaded.UnmarshalBinary(encode(t, m)); err != nil {
				t.Fatal(err)
			}
			for _, q := range cached {
				plain := nav.MeshQuery{Profile: q.Profile}
				for _, pair := range pairs {
					got := q.Find(m, pair[0], pair[1])
					text := describe(got)
					for _, other := range []nav.Mesh{m, fresh, loaded} {
						if want := describe(plain.Find(other, pair[0], pair[1])); text != want {
							t.Fatalf("cached %v: got\n%s\nwant\n%s", got.Cached, text, want)
						}
					}
					if len(got.Hops) > 0 {
						hops++
					}
					if got.Cached {
						hits++
					}
					for _, h := range got.Hops {
						if q != cached[0] && h.Kind == "jump" {
							t.Fatal("an agent that cannot jump did")
						}
					}
					checkHops(t, m, &plain, got)
				}
			}
		}
	}
	if hops < 100 || hits < 100 {
		t.Fatalf("only %d paths with links and %d from the cache", hops, hits)
	}
}

// Rebake finds the ends of links again when their ground goes and returns.
func TestRebakeMovesLinkEnds(t *testing.T) {
	near, far := box(vec{X: 5, Y: -0.25, Z: 15}, vec{X: 5, Y: 0.25, Z: 15}), box(vec{X: 25, Y: 1.75, Z: 15}, vec{X: 5, Y: 0.25, Z: 15})
	m := withLinks(t, bake(t, meshConfig(30), near),
		nav.MeshLink{Kind: "ladder", From: vec{X: 9, Z: 5}, To: vec{X: 21, Y: 2, Z: 5}, Cost: 12})
	if _, _, ok := m.LinkEnds(0); ok {
		t.Fatal("a link into the void")
	}
	q := nav.MeshQuery{Cache: nav.NewPathCache(4), Extents: vec{X: 30, Y: 3, Z: 1}}
	start, goal := vec{X: 5, Z: 5}, vec{X: 25, Y: 2, Z: 5}
	q.Find(m, start, goal)
	change := nav.Bounds{Min: vec{X: 20, Y: 1.5, Z: 0}, Max: vec{X: 30, Y: 2, Z: 30}}
	up, err := m.Rebake([]nav.Solid{near, far}, change)
	if err != nil {
		t.Fatal(err)
	}
	if p := q.Find(up, start, goal); p.Partial || p.Cached || len(p.Hops) != 1 || p.Points[p.Hops[0].Step+1].Y < 1.8 {
		t.Fatalf("up the ladder: %+v", p)
	}
	down, err := up.Rebake([]nav.Solid{near}, change)
	if err != nil {
		t.Fatal(err)
	}
	if p := q.Find(down, start, goal); len(p.Hops) != 0 {
		t.Fatalf("a ladder to nowhere: %+v", p)
	}
}

func TestMeshLinksNoAllocations(t *testing.T) {
	m := withLinks(t, islands(t),
		nav.MeshLink{Kind: "jump", From: vec{X: 9.8, Z: 15}, To: vec{X: 20.2, Y: 2, Z: 15}, Cost: 12},
		nav.MeshLink{Kind: "rope", From: vec{X: 9.8, Z: 25}, To: vec{X: 20.2, Y: 2, Z: 25}, Cost: 12})
	profile, err := nav.NewProfile(nil, "rope")
	if err != nil {
		t.Fatal(err)
	}
	for _, cache := range []*nav.PathCache{nil, nav.NewPathCache(4)} {
		q := nav.MeshQuery{Profile: profile, Cache: cache}
		find := func() {
			if p := q.Find(m, vec{X: 2, Z: 2}, vec{X: 28, Y: 2, Z: 28}); len(p.Hops) != 1 {
				t.Fatal("no hop")
			}
		}
		if n := testing.AllocsPerRun(20, find); n != 0 {
			t.Fatalf("%v allocations per query", n)
		}
	}
}

// Damaged bytes give an error, not a panic, and leave the mesh alone.
func TestMeshLoadDamaged(t *testing.T) {
	m := withLinks(t, islands(t), nav.MeshLink{Kind: "jump", From: vec{X: 9.8, Z: 15}, To: vec{X: 20.2, Y: 2, Z: 15}, Cost: 12})
	data := encode(t, m)
	loaded := m
	for n := range len(data) {
		if loaded.UnmarshalBinary(data[:n]) == nil {
			t.Fatalf("%d of %d bytes accepted", n, len(data))
		}
	}
	if loaded.UnmarshalBinary(append(slices.Clone(data), 0)) == nil {
		t.Fatal("a byte too many accepted")
	}
	r := rand.New(rand.NewPCG(1, 1))
	var q nav.MeshQuery
	for range 5000 {
		bad := slices.Clone(data)
		for range 1 + r.IntN(3) {
			bad[r.IntN(len(bad))] = byte(r.Uint32())
		}
		var o nav.Mesh
		if o.UnmarshalBinary(bad) == nil { // another valid mesh
			if !bytes.Equal(encode(t, o), bad) {
				t.Fatal("a mesh loaded from bytes that are not its own")
			}
			q.Find(o, vec{X: 2, Z: 2}, vec{X: 28, Y: 2, Z: 28})
		}
	}
	if !bytes.Equal(encode(t, loaded), data) {
		t.Fatal("a failed load changed the mesh")
	}
}
