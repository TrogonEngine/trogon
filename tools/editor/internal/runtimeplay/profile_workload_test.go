package runtimeplay_test

import (
	"reflect"
	"strconv"
	"testing"

	"github.com/trogonengine/trogon/foundation/core/contracts/world"
	"github.com/trogonengine/trogon/foundation/core/contracts/world/worldtest"
	"github.com/trogonengine/trogon/foundation/core/store"
	"github.com/trogonengine/trogon/foundation/diagnostics/sceneprofile"
)

// Mixed archetypes model sparse scenes. The large case repeatedly grows
// columns and helps detect a regression in the cost of populating a world.
func populate(b *testing.B, types *world.Types, n int) *store.Store {
	s := store.NewStore(types)
	for i := range n {
		e, err := s.Spawn(worldtest.ID(i))
		if err != nil {
			b.Fatal(err)
		}
		if _, err = s.Add(e, world.TransformComponentID); err != nil {
			b.Fatal(err)
		}
		if i%2 == 0 {
			if _, err = s.Add(e, worldtest.BodyComponentID); err != nil {
				b.Fatal(err)
			}
		}
		if i%3 == 0 {
			if _, err = s.Add(e, world.NameComponentID); err != nil {
				b.Fatal(err)
			}
		}
		if i%5 == 0 {
			if _, err = s.Add(e, worldtest.MarkerComponentID); err != nil {
				b.Fatal(err)
			}
		}
	}
	s.Propagate()
	return s
}

func BenchmarkPopulate(b *testing.B) {
	t := worldtest.NewTypes()
	for _, n := range []int{7, 55, 1024, 10000} {
		b.Run(strconv.Itoa(n), func(b *testing.B) {
			b.ReportAllocs()
			for b.Loop() {
				if got := populate(b, t, n).Len(); got != n {
					b.Fatal(got)
				}
			}
		})
	}
}

func BenchmarkProfile(b *testing.B) {
	for _, n := range []int{7, 55, 1024, 10000} {
		b.Run(strconv.Itoa(n), func(b *testing.B) {
			s := populate(b, worldtest.NewTypes(), n)
			b.ReportAllocs()
			var snap sceneprofile.Snapshot
			for b.Loop() {
				snap = sceneprofile.Capture(s, nil)
			}
			if len(snap.Objects) != n || (sceneprofile.HeapBlocksEnabled && snap.Heap.Bytes == 0) {
				b.Fatal("missing measurements")
			}
			if sceneprofile.HeapBlocksEnabled {
				b.ReportMetric(float64(snap.Heap.ComponentBytes), "block-B")
			}
		})
	}
}

// The fallback deliberately hides the optional Lister and Resolver methods.
type basicStore struct{ world.Store }

func TestProfileFastPathMatchesPlainStore(t *testing.T) {
	s := store.NewStore(worldtest.NewTypes())
	for i := range 2050 {
		e, err := s.Spawn(worldtest.ID(i))
		if err != nil {
			t.Fatal(err)
		}
		if i%4 != 0 {
			if _, err = s.Add(e, world.TransformComponentID); err != nil {
				t.Fatal(err)
			}
		}
		if i%3 == 0 {
			if _, err = s.Add(e, worldtest.BodyComponentID); err != nil {
				t.Fatal(err)
			}
		}
		if i%7 == 0 {
			if _, err = s.Add(e, worldtest.MarkerComponentID); err != nil {
				t.Fatal(err)
			}
		}
	}
	s.Propagate()
	check := func(nodes []sceneprofile.Subject) {
		t.Helper()
		got := sceneprofile.Measure(s, nodes, nil)
		want := sceneprofile.Measure(basicStore{s}, nodes, nil)
		if !reflect.DeepEqual(got, want) {
			t.Fatalf("capture mismatch for %d subjects: %#v vs %#v", len(nodes), got.Storage, want.Storage)
		}
	}
	nodes := sceneprofile.Subjects(s)
	check(nodes)
	nodes[12], nodes[3] = nodes[3], nodes[12]
	check(append(nodes, sceneprofile.Subject{Name: "preview"}))
	check(nodes[200:720])
}
