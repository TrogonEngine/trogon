package physics

import (
	"encoding/binary"
	"fmt"
	"math/rand/v2"
	"slices"
	"testing"
	"uuid"
)

// Each moving character probes a 3 m square near its position. Keep average
// density constant and shuffle the locations relative to stable ID order.
func queryCrowd(n int) *space {
	r := rand.New(rand.NewPCG(41, 42))
	side := 1
	for side*side < n {
		side++
	}
	dyn := make([]shape, n)
	for i := range dyn {
		pos := vec3{(r.Float32() - .5) * float32(side*3), 0, (r.Float32() - .5) * float32(side*3)}
		dyn[i] = charShape(0, pos, .3, 1.2)
		binary.BigEndian.PutUint64(dyn[i].id[8:], uint64(i+1))
	}
	return &space{dyn: dyn}
}

func BenchmarkDynamicQueries(b *testing.B) {
	for _, n := range []int{32, 64, 96, 128, 200, 512, 2048, 8192} {
		b.Run(fmt.Sprint(n), func(b *testing.B) {
			sp := queryCrowd(n)
			pad := vec3{1.5, 2, 1.5}
			b.ReportAllocs()
			for b.Loop() {
				sp.grid.reset()
				for i := range sp.dyn {
					sh := &sp.dyn[i]
					sp.candidates(sub(sh.a, pad), add(sh.a, pad), 1, uuid.UUID{})
				}
			}
		})
	}
}

// Compare every hit, including ordering and a preexisting static prefix.
func TestDynamicGrid(t *testing.T) {
	sp := queryCrowd(1536)
	r := rand.New(rand.NewPCG(32, 17))
	check := func(lo, hi vec3) {
		t.Helper()
		sp.cand = []int32{4, 2}
		var indexed bool
		mask := uint32(1)
		sp.cand, indexed = sp.grid.indexedCandidates(sp.dyn, lo, hi, &mask, 9, sp.cand)
		if !indexed {
			if len(sp.grid.links) > 0 && hi[0]-lo[0] < 20 && lo[0] > -1e9 {
				t.Fatal("local query bypassed grid")
			}
			return
		}
		got := sp.cand
		want := []int32{4, 2}
		for i := range sp.dyn {
			sh := &sp.dyn[i]
			if overlaps(lo, hi, sh.lo, sh.hi) {
				want = append(want, int32(i+9))
			}
		}
		if !slices.Equal(got, want) {
			t.Fatalf("bounds %v %v got %v, want %v", lo, hi, got, want)
		}
	}
	for pass := range 3 {
		sp.grid.reset()
		for j := range 1200 {
			i := r.IntN(len(sp.dyn))
			v := vec3{float32(r.IntN(51)-25) * 4, 0, float32(r.IntN(51)-25) * 4}
			pad := vec3{r.Float32() * 7, 4, r.Float32() * 7}
			if j%9 == 0 {
				pad = vec3{}
			}
			if pass > 0 {
				size := vec3{.25, .1, .5}
				if j%24 == 0 {
					size[0] = 80
				}
				sp.dyn[i] = boxShape(1, v, size, ident())
				sp.grid.update(i, &sp.dyn[i])
			}
			check(sub(v, pad), add(v, pad))
		}
		if len(sp.grid.links) == 0 {
			t.Fatal("grid never built")
		}
	}
	check(vec3{-1e30, -2, -1e30}, vec3{1e30, 2, 1e30})
	restore, err := sp.capture()
	if err != nil {
		t.Fatal(err)
	}
	sp.dyn[0].lo = vec3{-1e10, 0, 0}
	sp.grid.update(0, &sp.dyn[0])
	check(vec3{-1e10, 0, 0}, vec3{-1e10, 1, 1})
	if err := restore(); err != nil {
		t.Fatal(err)
	}
	for range 10 {
		check(vec3{-4, -1, 0}, vec3{4, 2, 4})
	}
}

func TestSmallDynamicListStaysLinear(t *testing.T) {
	sp := queryCrowd(32)
	for range 1000 {
		sp.candidates(vec3{-1, 0, -1}, vec3{1, 4, 1}, 1, uuid.UUID{})
	}
	if len(sp.grid.heads) != 0 {
		t.Fatal("allocated grid for small scene")
	}
}

func TestDynamicGridBodyMove(t *testing.T) {
	sp := queryCrowd(512)
	old := boxShape(9, vec3{-44, 2, 12}, vec3{1, 1, 1}, ident())
	old.layer = 2
	sp.dyn[11] = old
	sp.grid.build(sp.dyn)
	b := body{dyn: 11}
	check := func(s shape, want bool) {
		t.Helper()
		sp.candidates(s.lo, s.hi, 2, uuid.UUID{})
		if want && !slices.Equal(sp.cand, []int32{11}) || !want && len(sp.cand) != 0 {
			t.Fatal(sp.cand)
		}
	}
	check(old, true)
	b.place(sp, vec3{26, 1, -33}, ident())
	check(old, false)
	check(sp.dyn[11], true)
}

// Changing IDs or reordering an unchanged count still requires a refresh.
// Exercise changes to large shapes, layer zero and the prefix of static hits.
func TestGridRebuildAfterReplacement(t *testing.T) {
	var grid dynamicGrid
	const n = 256
	shapes := queryCrowd(n + 1).dyn
	for pass, count := range []int{n, n, n + 1, n + 1, n, n} {
		dyn := shapes[:count]
		grid.reset()
		for i := range dyn {
			center := vec3{float32((i*79+pass)%37-18) * 3, 0, float32((i*61+pass)%13-6) * 3}
			half := vec3{1, 1, 1}
			if (i+pass)%17 == 0 {
				half[0] = 40
			}
			dyn[i] = boxShape(byte(i+pass), center, half, ident())
			dyn[i].layer = uint32((i + pass) % 4)
		}
		grid.build(dyn)
		for i := 0; i < len(dyn); i += 5 {
			s := &dyn[i]
			if s.half[0] > 1 {
				continue
			}
			for _, layers := range []uint32{0, 1, 2, 3} {
				got := grid.overlap(dyn, s.lo, s.hi, layers, 7, []int32{4})
				want := []int32{4}
				for j := range dyn {
					other := &dyn[j]
					if other.layer&layers != 0 && overlaps(s.lo, s.hi, other.lo, other.hi) {
						want = append(want, int32(j+7))
					}
				}
				if !slices.Equal(got, want) {
					t.Fatalf("pass %d query %d layers %d: got %v, want %v", pass, i, layers, got, want)
				}
			}
		}
	}
}

// Exercise both the small-list scan and the fallback for broad queries.
// Include exact face touches, other floors, filtered layers and a prefix.
func TestDynamicScanBounds(t *testing.T) {
	for _, n := range []int{64, 256} {
		sp := queryCrowd(n)
		for i := range sp.dyn {
			s := &sp.dyn[i]
			s.layer = 1 << (i % 4)
			y := float32(i%7 - 3)
			s.lo[1], s.hi[1] = y, y+1
		}
		for i := range sp.dyn {
			p := sp.dyn[i].hi
			for _, pad := range []vec3{{}, {1, 0, 2}, {100, 1, 100}} {
				lo, hi := sub(p, pad), add(p, pad)
				mask := uint32(i % 16)
				got := sp.grid.overlap(sp.dyn, lo, hi, mask, 9, []int32{4, 2})
				want := []int32{4, 2}
				for j := range sp.dyn {
					s := &sp.dyn[j]
					if s.layer&mask != 0 && overlaps(lo, hi, s.lo, s.hi) {
						want = append(want, int32(9+j))
					}
				}
				if !slices.Equal(got, want) {
					t.Fatalf("n=%d lo=%v hi=%v mask=%d: got %v, want %v", n, lo, hi, mask, got, want)
				}
			}
		}
	}
}
