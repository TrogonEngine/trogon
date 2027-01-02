package replicate

import (
	"math"
	"math/rand/v2"
	"testing"

	"github.com/go-gl/mathgl/mgl32"

	"github.com/trogonengine/trogon/foundation/core/contracts/world"
	"github.com/trogonengine/trogon/foundation/core/store"
)

func gridWorld(t *testing.T, radius float32) (world.Store, *Server) {
	t.Helper()
	types := world.NewTypes()
	for _, ct := range world.EngineTypes() {
		if err := types.Add(ct); err != nil {
			t.Fatal(err)
		}
	}
	layout, err := NewLayout(types, Component{Name: "world.transform"})
	if err != nil {
		t.Fatal(err)
	}
	st := store.NewStore(types)
	s, err := NewServer(ServerConfig{Store: st, Layout: layout, Radius: radius})
	if err != nil {
		t.Fatal(err)
	}
	return st, s
}

// The grid leaves out nothing that is in reach of a player, wherever entities
// move and whoever owns them.
func TestGridFindsAllInReach(t *testing.T) {
	for _, radius := range []float32{0, 1e-20, 3, 50, 1e30, float32(math.Inf(1))} {
		rng := rand.New(rand.NewPCG(1, 9))
		st, s := gridWorld(t, radius)
		players := []*Client{s.Add(nil), s.Add(nil), s.Add(nil)}
		far := []float32{0, 1e9, -1e20, float32(math.Inf(1)), float32(math.NaN())}
		somewhere := func() mgl32.Vec3 {
			at := mgl32.Vec3{rng.Float32()*400 - 200, rng.Float32()*40 - 20, rng.Float32()*400 - 200}
			if rng.IntN(10) == 0 {
				at[rng.IntN(3)] = far[rng.IntN(len(far))]
			}
			return at
		}
		options := func() Options {
			o := Options{Always: rng.IntN(20) == 0, Scene: rng.IntN(4) == 0}
			if i := rng.IntN(12); i < len(players) {
				o.Owner = players[i]
			}
			return o
		}
		transform := world.Transform{}.Schema().ID
		var all []world.Entity
		for round := range 60 {
			for range 20 {
				if len(all) < 300 {
					e, err := st.Spawn(world.DeriveID(3, uint64(round*100+len(all))))
					if err != nil {
						continue
					}
					if rng.IntN(20) > 0 {
						if _, err := st.Add(e, transform); err != nil {
							t.Fatal(err)
						}
					}
					all = append(all, e)
				}
				i := rng.IntN(len(all))
				if rng.IntN(8) == 0 {
					if err := st.Destroy(all[i]); err != nil {
						t.Fatal(err)
					}
					all = append(all[:i], all[i+1:]...)
					continue
				}
				if p, _ := st.Get(all[i], transform).(*world.Transform); p != nil {
					p.Position = somewhere()
					st.Touch()
				}
				if err := s.Track(all[i], options()); err != nil {
					t.Fatal(err)
				}
				if rng.IntN(20) == 0 {
					s.Untrack(all[i])
				}
			}
			st.Propagate()
			s.sends++
			s.look()
			for i, c := range players {
				if i > 0 {
					c.SetView(somewhere())
				}
				found := map[*entity]bool{}
				c.around(func(e *entity) { found[e] = true })
				for _, e := range s.entities {
					if !e.gone && c.reach(e) >= 1-hideAt && !found[e] {
						t.Fatalf("radius %g: an entity at %v is not found from %v", radius, e.at, c.eye)
					}
					if e.gone && found[e] {
						t.Fatalf("radius %g: an entity that is gone is found", radius)
					}
				}
			}
			n := 0
			for k, in := range s.cells {
				n += len(in)
				for i, e := range in {
					if e.cell != k || e.slot != i || s.byID[e.id] != e {
						t.Fatalf("radius %g: a cell holds an entity that is not in it", radius)
					}
				}
			}
			if n > len(s.entities) {
				t.Fatalf("%d entities in the cells, and %d in all", n, len(s.entities))
			}
		}
	}
}

// A player costs what is near, not what is in the world.
func TestGridLeavesOutTheRest(t *testing.T) {
	st, s := gridWorld(t, 50)
	c := s.Add(nil)
	c.SetView(mgl32.Vec3{3000, 0, 3000})
	for i := range uint64(10000) {
		e, err := st.Spawn(world.DeriveID(3, i))
		if err != nil {
			t.Fatal(err)
		}
		p, err := st.Add(e, world.Transform{}.Schema().ID)
		if err != nil {
			t.Fatal(err)
		}
		p.(*world.Transform).Position = mgl32.Vec3{float32(i%100) * 60, 0, float32(i/100) * 60}
		if err := s.Track(e, Options{}); err != nil {
			t.Fatal(err)
		}
	}
	st.Propagate()
	s.sends++
	s.look()
	n := 0
	c.around(func(*entity) { n++ })
	if n == 0 || n > 25 {
		t.Errorf("the server looks at %d of 10000 entities for one player", n)
	}
}
