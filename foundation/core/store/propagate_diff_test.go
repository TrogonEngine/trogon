package store_test

import (
	"math"
	"math/rand/v2"
	"testing"

	"github.com/go-gl/mathgl/mgl32"

	"github.com/trogonengine/trogon/foundation/core"
	cw "github.com/trogonengine/trogon/foundation/core/contracts/world"
	"github.com/trogonengine/trogon/foundation/core/contracts/world/worldtest"
	"github.com/trogonengine/trogon/foundation/core/store"
)

// TestPropagateMatchesFullSweep drives two stores through the same random
// edits: one propagates as it does in a game, the other is made before each
// Propagate to rebuild the sweep and compose every pose, as propagation
// did before it compared what changed. Global transforms, previous poses, depths, cycles and
// the changes a Propagate counts must agree to the bit after every
// Propagate.
func TestPropagateMatchesFullSweep(t *testing.T) {
	for seed := range uint64(300) {
		diffRun(t, seed)
	}
}

func diffRun(t *testing.T, seed uint64) {
	t.Helper()
	const pool = 24
	rng := rand.New(rand.NewPCG(seed, 7))
	got, ref := store.NewStore(worldtest.NewTypes()), store.NewStore(worldtest.NewTypes())
	both := func(f func(s *store.Store)) { f(got); f(ref) }
	lookup := func(s *store.Store, n int) (cw.Entity, bool) { return s.Lookup(worldtest.ID(n)) }
	num := func() float32 {
		switch rng.IntN(12) {
		case 0:
			return float32(math.Copysign(0, -1))
		case 1:
			return 0
		case 2:
			if rng.IntN(4) == 0 {
				return float32(math.NaN())
			}
		}
		return float32(rng.IntN(9)-4) * 0.5
	}
	vec := func() mgl32.Vec3 { return mgl32.Vec3{num(), num(), num()} }
	quat := func() mgl32.Quat { return mgl32.Quat{W: num(), V: vec()} }
	pose := func() cw.Transform { return cw.Transform{Position: vec(), Rotation: quat(), Scale: vec()} }
	var buf [2]cw.CommandBuffer
	// held are pointers kept across steps and propagates, written later:
	// valid until the next structural change.
	var held [2]*cw.Transform
	var heldG [2]*cw.GlobalTransform
	for step := range 400 {
		n, m := rng.IntN(pool), rng.IntN(pool+2) // m may name no entity
		op := rng.IntN(24)
		if op <= 5 || op == 13 || op == 15 {
			held, heldG = [2]*cw.Transform{}, [2]*cw.GlobalTransform{} // structural
		}
		switch op {
		case 0, 1: // spawn, with a transform and maybe a parent
			tr, parent := pose(), rng.IntN(2) == 0
			both(func(s *store.Store) {
				if _, ok := lookup(s, n); ok {
					return
				}
				e, _ := s.Spawn(worldtest.ID(n))
				p, _ := s.Add(e, cw.TransformComponentID)
				*p.(*cw.Transform) = tr
				if parent {
					p, _ := s.Add(e, cw.ParentComponentID)
					p.(*cw.Parent).Entity = worldtest.ID(m)
				}
			})
		case 2: // destroy
			both(func(s *store.Store) {
				if e, ok := lookup(s, n); ok {
					_ = s.Destroy(e)
				}
			})
		case 3: // add or remove the transform
			tr := pose()
			both(func(s *store.Store) {
				e, ok := lookup(s, n)
				switch {
				case !ok:
				case s.Has(e, cw.TransformComponentID):
					_ = s.Remove(e, cw.TransformComponentID)
				default:
					p, _ := s.Add(e, cw.TransformComponentID)
					*p.(*cw.Transform) = tr
				}
			})
		case 4: // add or remove the parent
			both(func(s *store.Store) {
				e, ok := lookup(s, n)
				switch {
				case !ok:
				case s.Has(e, cw.ParentComponentID):
					_ = s.Remove(e, cw.ParentComponentID)
				default:
					p, _ := s.Add(e, cw.ParentComponentID)
					p.(*cw.Parent).Entity = worldtest.ID(m)
				}
			})
		case 5: // reparent through a pointer, the command bus or a buffer
			how := rng.IntN(3)
			both(func(s *store.Store) {
				e, ok := lookup(s, n)
				if !ok || !s.Has(e, cw.ParentComponentID) {
					return
				}
				switch how {
				case 0:
					s.Get(e, cw.ParentComponentID).(*cw.Parent).Entity = worldtest.ID(m)
				case 1:
					_ = s.WriteField(core.FieldRef{Entity: worldtest.ID(n), Component: cw.ParentComponentID, Field: 1}, core.UUIDValue(worldtest.ID(m)))
				}
			})
			if how == 2 {
				for i := range buf {
					buf[i].Set(cw.RefID(worldtest.ID(n)), cw.ParentComponentID, 1, core.UUIDValue(worldtest.ID(m)))
				}
			}
		case 6, 7, 8, 9: // move: through Get, a write view, the command bus or a buffer
			how, tr := rng.IntN(4), pose()
			both(func(s *store.Store) {
				e, ok := lookup(s, n)
				if !ok || !s.Has(e, cw.TransformComponentID) {
					return
				}
				switch how {
				case 0:
					*s.Get(e, cw.TransformComponentID).(*cw.Transform) = tr
				case 1:
					cw.Write[cw.Transform](nil, s).Get(e).Position = tr.Position
				case 2:
					_ = s.WriteField(core.FieldRef{Entity: worldtest.ID(n), Component: cw.TransformComponentID, Field: 2}, core.QuatValue([4]float32{tr.Rotation.V[0], tr.Rotation.V[1], tr.Rotation.V[2], tr.Rotation.W}))
				}
			})
			if how == 3 {
				for i := range buf {
					buf[i].Set(cw.RefID(worldtest.ID(n)), cw.TransformComponentID, 1, core.Vec3Value(tr.Position))
				}
			}
		case 10, 11: // write a global transform directly
			how, g := rng.IntN(2), pose()
			both(func(s *store.Store) {
				e, ok := lookup(s, n)
				if !ok || !s.Has(e, cw.GlobalTransformComponentID) {
					return
				}
				var p *cw.GlobalTransform
				if how == 0 {
					p = s.Get(e, cw.GlobalTransformComponentID).(*cw.GlobalTransform)
				} else {
					p = cw.Write[cw.GlobalTransform](nil, s).Get(e)
				}
				p.Position = g.Position
			})
		case 12: // teleport
			both(func(s *store.Store) {
				if e, ok := lookup(s, n); ok {
					_ = s.Teleport(e)
				}
			})
		case 13: // add or remove the global transform alone
			both(func(s *store.Store) {
				e, ok := lookup(s, n)
				switch {
				case !ok:
				case s.Has(e, cw.GlobalTransformComponentID):
					_ = s.Remove(e, cw.GlobalTransformComponentID)
				default:
					_, _ = s.Add(e, cw.GlobalTransformComponentID)
				}
			})
		case 14: // read only
			both(func(s *store.Store) {
				if e, ok := lookup(s, n); ok {
					_ = cw.Read[cw.Transform](nil, s).Get(e)
					_ = cw.Read[cw.GlobalTransform](nil, s).Get(e)
					_ = cw.Read[cw.Parent](nil, s).Get(e)
				}
			})
		case 15: // a buffer that spawns a child and destroys
			gone := rng.IntN(pool)
			for i := range buf {
				r := buf[i].SpawnID(worldtest.ID(n))
				buf[i].Add(r, cw.TransformComponentID)
				buf[i].Add(r, cw.ParentComponentID)
				buf[i].Set(r, cw.ParentComponentID, 1, core.UUIDValue(worldtest.ID(m)))
				buf[i].Destroy(cw.RefID(worldtest.ID(gone)))
			}
		case 20: // keep pointers
			for i, s := range []*store.Store{got, ref} {
				held[i], heldG[i] = nil, nil
				if e, ok := lookup(s, n); ok {
					held[i], _ = s.Get(e, cw.TransformComponentID).(*cw.Transform)
					heldG[i], _ = s.Get(e, cw.GlobalTransformComponentID).(*cw.GlobalTransform)
				}
			}
		case 21: // write through kept pointers, or a read view
			tr, global := pose(), rng.IntN(2) == 0
			for i := range held {
				if held[i] != nil {
					held[i].Position = tr.Position
				}
				if heldG[i] != nil && global {
					heldG[i].Scale = tr.Scale
				}
			}
			both(func(s *store.Store) {
				if e, ok := lookup(s, m); ok {
					if p := cw.Read[cw.Transform](nil, s).Get(e); p != nil {
						p.Rotation = tr.Rotation
					}
				}
			})
		default: // a tick: flush and propagate
			if buf[0].Len() > 0 {
				held, heldG = [2]*cw.Transform{}, [2]*cw.GlobalTransform{}
			}
			buf[0].Flush(got, 1)
			buf[1].Flush(ref, 1)
			store.ForceFullPropagate(ref)
			g0, r0 := got.Changes(), ref.Changes()
			got.Propagate()
			ref.Propagate()
			if dg, dr := got.Changes()-g0, ref.Changes()-r0; dg != dr {
				t.Fatalf("seed %d step %d: propagate counted %d changes, full sweep %d", seed, step, dg, dr)
			}
			diffCompare(t, seed, step, got, ref)
		}
	}
}

func diffCompare(t *testing.T, seed uint64, step int, got, ref *store.Store) {
	t.Helper()
	if got.Len() != ref.Len() || got.Cycles() != ref.Cycles() {
		t.Fatalf("seed %d step %d: len %d/%d cycles %d/%d", seed, step, got.Len(), ref.Len(), got.Cycles(), ref.Cycles())
	}
	for i := range got.Len() {
		eg, er := got.At(i), ref.At(i)
		id := got.ID(eg)
		if id != ref.ID(er) {
			t.Fatalf("seed %d step %d: entity %d is %v, want %v", seed, step, i, id, ref.ID(er))
		}
		gg, gr := got.Get(eg, cw.GlobalTransformComponentID), ref.Get(er, cw.GlobalTransformComponentID)
		if (gg == nil) != (gr == nil) || gg != nil && !sameGlobal(*gg.(*cw.GlobalTransform), *gr.(*cw.GlobalTransform)) {
			t.Fatalf("seed %d step %d: %v global %v, want %v", seed, step, id, gg, gr)
		}
		pg, okg := got.Previous(eg)
		pr, okr := ref.Previous(er)
		if okg != okr || !sameGlobal(pg, pr) {
			t.Fatalf("seed %d step %d: %v previous %v %v, want %v %v", seed, step, id, pg, okg, pr, okr)
		}
		dg, okg := got.Depth(eg)
		dr, okr := ref.Depth(er)
		if dg != dr || okg != okr {
			t.Fatalf("seed %d step %d: %v depth %d %v, want %d %v", seed, step, id, dg, okg, dr, okr)
		}
	}
}

func sameGlobal(a, b cw.GlobalTransform) bool {
	x := [10]float32{a.Position[0], a.Position[1], a.Position[2], a.Rotation.W, a.Rotation.V[0], a.Rotation.V[1], a.Rotation.V[2], a.Scale[0], a.Scale[1], a.Scale[2]}
	y := [10]float32{b.Position[0], b.Position[1], b.Position[2], b.Rotation.W, b.Rotation.V[0], b.Rotation.V[1], b.Rotation.V[2], b.Scale[0], b.Scale[1], b.Scale[2]}
	for i := range x {
		if math.Float32bits(x[i]) != math.Float32bits(y[i]) {
			return false
		}
	}
	return true
}

// TestPropagateClosesHoles removes most nodes from the front of the sweep,
// so their holes outnumber what the store keeps before it rebuilds the
// sweep, and checks the result against a full sweep.
func TestPropagateClosesHoles(t *testing.T) {
	got, ref := store.NewStore(worldtest.NewTypes()), store.NewStore(worldtest.NewTypes())
	for _, s := range []*store.Store{got, ref} {
		for i := range 400 {
			e, _ := s.Spawn(worldtest.ID(i))
			p, _ := s.Add(e, cw.TransformComponentID)
			p.(*cw.Transform).Position = mgl32.Vec3{float32(i), 1, 0}
			if i >= 200 {
				p, _ := s.Add(e, cw.ParentComponentID)
				p.(*cw.Parent).Entity = worldtest.ID(i - 200)
			}
		}
		s.Propagate()
		for i := range 150 { // childless, and not at the end of the sweep
			e, _ := s.Lookup(worldtest.ID(200 + i))
			_ = s.Destroy(e)
			if s == got {
				s.Propagate()
			}
		}
		e, _ := s.Lookup(worldtest.ID(399))
		s.Get(e, cw.TransformComponentID).(*cw.Transform).Position = mgl32.Vec3{-1, 0, 0}
	}
	store.ForceFullPropagate(ref)
	got.Propagate()
	ref.Propagate()
	diffCompare(t, 0, 0, got, ref)
}

// TestPropagateTransformReadded removes the transform of a parent and adds
// it back, the same value, before the next Propagate: the parent starts
// again with no pose to blend from, though its sweep node survives the
// rebuild.
func TestPropagateTransformReadded(t *testing.T) {
	got, ref := store.NewStore(worldtest.NewTypes()), store.NewStore(worldtest.NewTypes())
	for _, s := range []*store.Store{got, ref} {
		p, _ := s.Spawn(worldtest.ID(1))
		_, _ = s.Add(p, cw.TransformComponentID)
		c, _ := s.Spawn(worldtest.ID(2))
		_, _ = s.Add(c, cw.TransformComponentID)
		l, _ := s.Add(c, cw.ParentComponentID)
		l.(*cw.Parent).Entity = worldtest.ID(1)
		s.Propagate()
		s.Propagate()
		_ = s.Remove(p, cw.TransformComponentID)
		_, _ = s.Add(p, cw.TransformComponentID)
	}
	store.ForceFullPropagate(ref)
	got.Propagate()
	ref.Propagate()
	diffCompare(t, 0, 0, got, ref)
}
