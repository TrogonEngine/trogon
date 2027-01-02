package physics

import (
	"math"
	"math/rand/v2"
	"slices"
	"testing"
	"uuid"

	"github.com/trogonengine/trogon/foundation/core/contracts/physics"
	"github.com/trogonengine/trogon/foundation/core/contracts/world"
)

func TestSeenColliderInputs(t *testing.T) {
	var sp space
	e, id := world.MakeEntity(7, 1), uuid.UUID{7}
	c := physics.DefaultCollider()
	g := world.GlobalTransform(world.IdentityTransform())
	check := func(reuse bool) {
		t.Helper()
		sp.visitedWas, sp.visited = sp.visited, 0
		in, same := sp.seen(e, id, &c, &g)
		m := &sp.colliders[0]
		if same != reuse || m.sh.id != id || in.e != e {
			t.Fatalf("reuse=%v want %v, entity=%v shape=%v", same, reuse, in.e, m.sh.id)
		}
		if m.massOK != reuse || m.solidOK != reuse || m.trisOK != reuse {
			t.Fatal("derived data outlived its input or was discarded on a hit")
		}
		if !reuse && in.scanAt != -1 {
			t.Fatal("new input inherited a prior scan slot")
		}
		m.massOK, m.solidOK, m.trisOK = true, true, true
		in.scanAt = 0
	}
	check(false)
	check(true)
	// Edits of equal magnitude in two lanes must not cancel.
	c.Center[0], c.Center[2] = math.Float32frombits(1<<31), math.Float32frombits(1<<31)
	check(false)
	g.Rotation.V[1] = math.Float32frombits(0x7fc00001)
	check(false)
	check(true)
	g.Rotation.V[1] = math.Float32frombits(0x7fc00002)
	check(false)
	e = world.MakeEntity(7, 2)
	check(false)
	id[0]++
	check(false)
	check(true)
}

// The permutation kept from the last step sorts like a sort, whatever the
// order changed to.
func TestRefOrder(t *testing.T) {
	r := rand.New(rand.NewPCG(3, 9))
	refs := make([]charRef, 300)
	for i := range refs {
		refs[i] = charRef{id: uuid.UUID{byte(r.Uint32()), byte(i >> 8), byte(i), 9: byte(r.Uint32())}, e: world.MakeEntity(uint32(i+1), 1)}
	}
	var o refOrder
	check := func() {
		t.Helper()
		want := slices.Clone(refs)
		slices.SortFunc(want, func(a, b charRef) int { return a.id.Compare(b.id) })
		got := slices.Clone(refs)
		o.sort(got)
		if !slices.Equal(got, want) {
			t.Fatal("not in stable-ID order")
		}
	}
	for range 20 {
		check()
		check()
		i, j := r.IntN(len(refs)), r.IntN(len(refs))
		refs[i], refs[j] = refs[j], refs[i]
		check()
		r.Shuffle(len(refs), func(i, j int) { refs[i], refs[j] = refs[j], refs[i] })
		check()
		refs = refs[:len(refs)-1]
		check()
	}
}

// compareUUID orders like the bytes.
func TestCompareUUID(t *testing.T) {
	r := rand.New(rand.NewPCG(1, 2))
	for range 2000 {
		var a, b uuid.UUID
		for i := range a {
			a[i], b[i] = byte(r.Uint32()), byte(r.Uint32())
			if r.IntN(3) == 0 {
				b[i] = a[i]
			}
		}
		if got, want := compareUUID(a, b), a.Compare(b); got != want {
			t.Fatalf("compareUUID(%v, %v) = %d, want %d", a, b, got, want)
		}
	}
}

// A mesh expands to several triangles with the same ID. A character can
// also share a collider ID. The previous order must preserve all ties even
// if a new scan changes the IDs without changing its length.
func TestShapeOrder(t *testing.T) {
	var sp space
	r := rand.New(rand.NewPCG(4, 29))
	var order []int32
	check := func(scan []shape) {
		t.Helper()
		want := slices.Clone(scan)
		slices.SortStableFunc(want, byID)
		got := slices.Clone(scan)
		order = sp.sortShapes(got, order)
		if !slices.Equal(got, want) {
			t.Fatalf("sort differed from stable ID order for %d shapes", len(scan))
		}
	}
	for _, n := range []int{0, 1, 2, 3, 256, 256, 0, 256, 17} {
		scan := make([]shape, n)
		for i := range scan {
			scan[i] = shape{id: uuid.UUID{byte(r.IntN(32))}, rev: uint32(i)}
		}
		check(scan)
		check(scan)
		r.Shuffle(n, func(i, j int) { scan[i], scan[j] = scan[j], scan[i] })
		check(scan)
		for i := range scan {
			scan[i].id = uuid.UUID{1}
		}
		check(scan)
	}
}

// Include a removed platform, a new one, a changed one, and a moving mesh
// with no triangles available. Only complete matches may push a character.
func TestPlatformPushRanges(t *testing.T) {
	platform := func(id byte) shape { return shape{id: uuid.UUID{id}, box: true} }
	var sp space
	for _, id := range []byte{1, 3, 4, 5, 6, 8, 10} {
		sp.prior = append(sp.prior, platform(id))
	}
	for _, id := range []byte{8, 3, 7, 4, 2, 6, 5, 9} {
		sh := platform(id)
		sh.center[0] = .25
		if id == 5 {
			sh.rev++
		}
		if id == 6 {
			sh.isMesh = true
		}
		sp.kin = append(sp.kin, sh)
	}
	for _, id := range []byte{2, 3, 3, 3, 4, 5, 7, 8, 8, 9} {
		sp.dyn = append(sp.dyn, platform(id))
	}
	sp.collectPushes(true)
	var want []translation
	for _, x := range []struct {
		id         byte
		first, end int
	}{{3, 1, 4}, {4, 4, 5}, {8, 7, 9}} {
		want = append(want, translation{id: uuid.UUID{x.id}, first: x.first, end: x.end, dir: vec3{1, 0, 0}, distance: .25})
	}
	if !slices.Equal(sp.pushes, want) {
		t.Fatalf("push ranges got %+v, want %+v", sp.pushes, want)
	}
	slices.Reverse(sp.kin)
	sp.collectPushes(false)
	if len(sp.pushes) != 0 || !slices.IsSortedFunc(sp.kin, byID) {
		t.Fatal("platform state left stale after removing the last character")
	}
}
