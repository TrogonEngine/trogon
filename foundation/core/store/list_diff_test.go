package store_test

import (
	"bytes"
	"encoding/binary"
	"math"
	"math/rand/v2"
	"reflect"
	"testing"

	"github.com/go-gl/mathgl/mgl32"

	"github.com/trogonengine/trogon/foundation/core"
	cw "github.com/trogonengine/trogon/foundation/core/contracts/world"
	"github.com/trogonengine/trogon/foundation/core/contracts/world/worldtest"
	"github.com/trogonengine/trogon/foundation/core/store"
)

// plainStore hides what a *world.Store offers beside world.Store, so that
// hashing and saving ask it about every type.
type plainStore struct{ cw.Store }

// A backend may list components without providing direct reads by row.
type resolvedList struct {
	cw.Store
	cw.Lister
	cw.Resolver
}

func TestListedCheckpointReuse(t *testing.T) {
	s := store.NewStore(worldtest.NewTypes())
	for _, n := range []int{7, 2, 5} {
		e, err := s.Spawn(worldtest.ID(n))
		if err != nil {
			t.Fatal(err)
		}
		if n != 5 {
			if _, err := s.Add(e, cw.TransformComponentID); err != nil {
				t.Fatal(err)
			}
		}
		body, err := s.Add(e, worldtest.BodyComponentID)
		if err != nil {
			t.Fatal(err)
		}
		body.(*worldtest.Body).Count = int32(n)
	}
	var state cw.StateCopy
	for _, src := range []cw.Store{s, resolvedList{s, s, s}, plainStore{s}} {
		for _, mask := range []core.ClassMask{core.SnapshotPersist, core.Runtime.Mask(), core.ScenePersist} {
			// Mix field-backed components with whole transforms. The sign
			// of zero is observable in memory even when the save bytes match.
			e, _ := s.Lookup(worldtest.ID(7))
			tr := s.Get(e, cw.TransformComponentID).(*cw.Transform)
			tr.Position[0] = math.Float32frombits(1 << 31)
			tr.Rotation.V[2] = 0.5
			want := refSave(s, mask)
			state.Take(src, mask)
			*tr = cw.IdentityTransform()
			for range 2 {
				dst := store.NewStore(s.Types())
				if err := state.Restore(dst); err != nil {
					t.Fatal(err)
				}
				if !bytes.Equal(refSave(dst, mask), want) {
					t.Fatalf("%T mask %x changed restored fields", src, mask)
				}
				e, _ := dst.Lookup(worldtest.ID(7))
				if mask.Has(core.Authored) {
					pos := dst.Get(e, cw.TransformComponentID).(*cw.Transform).Position
					if math.Float32bits(pos[0]) != 1<<31 {
						t.Fatal("checkpoint lost signed zero")
					}
				} else if dst.Has(e, cw.TransformComponentID) {
					t.Fatal("runtime-only capture retained a transform")
				}
			}
		}
	}
}

// refHash and refSave are hashing and saving written out with nothing but
// the Store contract: every type of every entity, by Get.
func refHash(s cw.Store) uint64 {
	h := core.NewStateHasher(0)
	h.Uint64(s.SpawnCounter())
	h.Uint64(uint64(s.Len()))
	for i := range s.Len() {
		h.UUID(s.ID(s.At(i)))
		for j := range s.Types().Len() {
			ct := s.Types().At(j)
			if p := s.Get(s.At(i), ct.ID()); p != nil && ct.Stored(core.HashedClasses) {
				ct.HashState(p, &h)
			}
		}
	}
	return h.Sum64()
}

func refSave(s cw.Store, m core.ClassMask) []byte {
	out := append([]byte("G3WD"), cw.BinaryFormat, byte(m))
	out = binary.AppendUvarint(out, s.SpawnCounter())
	out = binary.AppendUvarint(out, uint64(s.Len()))
	for i := range s.Len() {
		id := s.ID(s.At(i))
		out = append(out, id[:]...)
		count, body := uint64(0), []byte(nil)
		for j := range s.Types().Len() {
			ct := s.Types().At(j)
			p := s.Get(s.At(i), ct.ID())
			if p == nil || !ct.Stored(m) {
				continue
			}
			count++
			state := ct.AppendState(p, nil, m)
			body = binary.AppendUvarint(body, uint64(ct.ID()))
			body = binary.AppendUvarint(body, uint64(ct.Schema().Version))
			body = binary.AppendUvarint(body, uint64(len(state)))
			body = append(body, state...)
		}
		out = append(binary.AppendUvarint(out, count), body...)
	}
	return out
}

func hashStore(s cw.Store) uint64 {
	h := core.NewStateHasher(0)
	cw.HashStore(s, &h)
	return h.Sum64()
}

// TestListedEncoding: hashing, saving and capturing a store that lists its
// entities' components give what asking for every type gives, through random
// spawns, destroys, component changes and types registered late.
func TestListedEncoding(t *testing.T) {
	masks := []core.ClassMask{core.SavePersist, core.SnapshotPersist, core.BakedPersist, core.ScenePersist}
	for seed := range uint64(4) {
		r := rand.New(rand.NewPCG(seed, 1))
		types, late := worldtest.NewTypes(), gameTypes()
		s := store.NewStore(types)
		n := uint64(0)
		for step := range 6000 {
			if step%500 == 250 && len(late) > 0 {
				// Not in ID order: the indices of the types shift.
				k := r.IntN(len(late))
				if err := types.Add(late[k]); err != nil {
					t.Fatal(err)
				}
				late = append(late[:k], late[k+1:]...)
			}
			if s.Len() == 0 || r.IntN(5) == 0 {
				n++
				if _, err := s.Spawn(cw.DeriveID(seed, n)); err != nil {
					t.Fatal(err)
				}
				s.SetSpawnCounter(n)
			}
			e := s.At(r.IntN(s.Len()))
			c := types.At(r.IntN(types.Len())).ID()
			switch op := r.IntN(12); {
			case op == 0:
				if err := s.Destroy(e); err != nil {
					t.Fatal(err)
				}
			case op < 3:
				if s.Has(e, c) {
					if err := s.Remove(e, c); err != nil {
						t.Fatal(err)
					}
				}
			case !s.Has(e, c):
				p, err := s.Add(e, c)
				if err != nil {
					t.Fatal(err)
				}
				if tr, ok := p.(*cw.Transform); ok {
					tr.Position = mgl32.Vec3{r.Float32(), math.Float32frombits(r.Uint32()), float32(math.Copysign(0, -1))}
				}
			}
			if step%97 != 0 {
				continue
			}
			plain := plainStore{s}
			if got, want := hashStore(s), refHash(s); got != want || hashStore(plain) != want {
				t.Fatalf("seed %d step %d: hash %016x, want %016x", seed, step, got, want)
			}
			for _, m := range masks {
				want := refSave(s, m)
				if !bytes.Equal(cw.AppendWorld(nil, s, m), want) || !bytes.Equal(cw.AppendWorld(nil, plain, m), want) {
					t.Fatalf("seed %d step %d mask %#x: the saved bytes differ", seed, step, m)
				}
			}
			if step%970 == 0 && !sameScene(cw.Capture(s, core.ScenePersist), cw.Capture(plain, core.ScenePersist)) {
				t.Fatalf("seed %d step %d: the captured scenes differ", seed, step)
			}
		}
		if len(late) == len(gameTypes()) {
			t.Fatal("no type was registered late")
		}
	}
}

func sameScene(a, b *cw.Scene) bool { return reflect.DeepEqual(a, b) }

// TestListNoTypes: a store without component types still lists.
func TestListNoTypes(t *testing.T) {
	s := store.NewStore(cw.NewTypes())
	want, _ := s.Spawn(worldtest.ID(1))
	if e, id, has := s.List(0); e != want || id != worldtest.ID(1) || has != (cw.TypeSet{}) {
		t.Fatalf("List = %v, %v, %v", e, id, has)
	}
	if hashStore(s) != refHash(s) {
		t.Fatal("the hash differs")
	}
}
