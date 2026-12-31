package physics

import (
	"math/rand/v2"
	"slices"
	"testing"
	"uuid"
)

func TestChangedStaticBounds(t *testing.T) {
	// The old and new static lists can both have missing IDs. Meshes
	// supply an entire run of triangles for one ID.
	var sp space
	for i := 1; i <= 96; i++ {
		for j := range 1 + i%4 {
			sp.statics = append(sp.statics, shape{id: uuid.UUID{byte(i * 2)},
				lo: vec3{float32(i), -float32(j), 0}, hi: vec3{float32(i + j), 1, 1}})
		}
	}
	for _, stride := range []int{1, 19} {
		sp.changedIDs, sp.stirs = nil, nil
		var want []shape
		for i := 1; i <= 210; i += stride {
			id := uuid.UUID{byte(i)}
			sp.changedIDs = append(sp.changedIDs, id)
			if i%2 == 0 && i <= 192 {
				k := i / 2
				want = append(want, shape{lo: vec3{float32(k), -float32(k % 4), 0}, hi: vec3{float32(k + k%4), 1, 1}})
			}
		}
		sp.d.bodies = nil
		sp.stirChanged()
		if len(sp.stirs) != 0 {
			t.Fatal("no bodies to wake")
		}
		sp.d.bodies = []body{{asleep: true}}
		sp.stirChanged()
		if !slices.Equal(sp.stirs, want) {
			t.Fatalf("stride %d: got %d spans, want %d in ID order", stride, len(sp.stirs), len(want))
		}
	}
}

func shuffledStatics(t *testing.T) *space {
	t.Helper()
	r := rand.New(rand.NewPCG(312, 13))
	sp := &space{scan: boxes(128, func(i int) vec3 {
		return vec3{float32(i % 16), 0, float32(i / 16)}
	}, vec3{.4, .4, .4})}
	r.Shuffle(len(sp.scan), func(i, j int) { sp.scan[i], sp.scan[j] = sp.scan[j], sp.scan[i] })
	if !sp.syncStaticKeys() {
		t.Fatal("first sync did not populate keys")
	}
	(&Plugin{}).statics(sp)
	for slot, key := range sp.keyAt {
		if sp.order[key] != slot || sp.keys[key].id != sp.scan[slot].id {
			t.Fatal("bad inverse stable-ID permutation")
		}
	}
	return sp
}

func TestSparseStaticSlotsMatchFullRebuild(t *testing.T) {
	r := rand.New(rand.NewPCG(421, 37))
	sp := shuffledStatics(t)
	for step := range 64 {
		sp.changedKeys = sp.changedKeys[:0]
		for slot := step % 13; slot < len(sp.scan); slot += 13 {
			sh := &sp.scan[slot]
			if step%3 == 0 {
				sh.layer ^= 3 // no change to bounds, still wake sleeping bodies
			} else {
				sh.center[r.IntN(3)] += float32(r.IntN(9) - 4)
				sh.half[0] += .125
				sh.bounds()
			}
			sp.changedKeys = append(sp.changedKeys, sp.keyAt[slot])
		}
		sp.scanSame = len(sp.scan) - len(sp.changedKeys)
		before := sp.rebuilt
		if !sp.updateStaticSlots() || sp.rebuilt != before+1 {
			t.Fatalf("step %d: sparse change did not update the tree", step)
		}
		if !sp.updateStaticSlots() || sp.rebuilt != before+1 {
			t.Fatal("unchanged geometry caused another rebuild")
		}
		want := slices.Clone(sp.scan)
		slices.SortFunc(want, byID)
		var fresh bvh
		fresh.build(want)
		if !slices.Equal(sp.keys, want) || !slices.Equal(sp.statics, want) ||
			!slices.Equal(sp.tree.idx, fresh.idx) || !slices.Equal(sp.tree.nodes, fresh.nodes) {
			t.Fatalf("step %d differs from complete sort and rebuild", step)
		}
	}
}

func TestSparseStaticFallbackIsAtomic(t *testing.T) {
	for _, variant := range []string{"reorder", "replace", "mesh", "revision", "expanded", "deck", "dense"} {
		t.Run(variant, func(t *testing.T) {
			sp := shuffledStatics(t)
			sp.scan[2].layer++
			i, j := sp.keyAt[2], sp.keyAt[27]
			sp.changedKeys = append(sp.changedKeys, i, j)
			sp.scanSame = len(sp.scan) - 2
			switch variant {
			case "reorder":
				sp.scan[27], sp.scan[31] = sp.scan[31], sp.scan[27]
				sp.changedKeys = append(sp.changedKeys, sp.keyAt[31])
				sp.scanSame--
			case "replace":
				sp.scan[27].id = id(205)
			case "mesh":
				sp.scan[27].isMesh = true
			case "revision":
				sp.keys[j].isMesh, sp.scan[27].isMesh = true, true
				sp.scan[27].rev++
			case "expanded":
				sp.statics[j].id = id(202)
			case "deck":
				sp.hasDecks = true
			case "dense":
				sp.scanSame = 0 // bounded change list no longer covers every edit
			}
			keys, statics, before := slices.Clone(sp.keys), slices.Clone(sp.statics), sp.rebuilt
			if sp.updateStaticSlots() || !slices.Equal(keys, sp.keys) || !slices.Equal(statics, sp.statics) || sp.rebuilt != before {
				t.Fatal("invalid patch partially committed")
			}
			if !sp.syncStaticKeys() {
				t.Fatal("full comparison missed first changed slot")
			}
		})
	}
}
