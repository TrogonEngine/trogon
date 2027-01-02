package main

import (
	"slices"
	"strings"
	"testing"

	"github.com/trogonengine/trogon/foundation/core/exact/exacttest"
	"github.com/trogonengine/trogon/simulation/ai/act"
)

func newSim(t testing.TB, guards int, seed uint64) *Sim {
	t.Helper()
	s, err := NewSim(guards, seed)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := s.Close(); err != nil {
			t.Error(err)
		}
	})
	return s
}

func step(t testing.TB, s *Sim) {
	t.Helper()
	if err := s.Step(); err != nil {
		t.Fatal(err)
	}
}

func TestStory(t *testing.T) {
	s := newSim(t, 1, 1)
	g := &s.Guards[0]
	var story []string
	reachedStone, caught, stops := false, false, map[int]bool{}
	for range 80 * rate {
		step(t, s)
		at := g.Legs.At
		doing := s.Doing(0)
		if doing != "" && (len(story) == 0 || story[len(story)-1] != doing) {
			story = append(story, doing)
		}
		reachedStone = reachedStone || doing == "investigate" && at.Sub(stone()).Len() < 1
		caught = caught || at.Sub(playerAt(s.Now)).Len() < 1
		if doing == "patrol" && s.Now > 30*rate {
			stops[g.Mind.Get(s.stop)] = true
		}
		if ground := s.guide.Ground.(*act.Grid); !ground.Grid.Open(ground.Point(at).Cell()) {
			t.Fatalf("tick %d: the guard is in a wall at %v", s.Now, at)
		}
	}
	want := []string{"patrol", "investigate", "patrol", "chase", "search", "patrol"}
	if !slices.Equal(story, want) {
		t.Errorf("the guard did %v, want %v", story, want)
	}
	if !reachedStone || caught {
		t.Errorf("reached the stone: %t, caught the player: %t", reachedStone, caught)
	}
	if len(stops) < 3 || g.Legs.At[0] > 12 {
		t.Errorf("did not go back to its rounds: stops %v, at %v", stops, g.Legs.At)
	}
	if d := s.Dump(0); !strings.Contains(d, "$sees = false") || !strings.Contains(d, "$seen_at = [") {
		t.Errorf("dump:\n%s", d)
	}
}

const run = 30 * rate // the whole story

func hashes(t *testing.T, saveEvery uint64) []uint64 {
	s := newSim(t, 12, 7)
	var out []uint64
	for range run {
		if saveEvery > 0 && s.Now%saveEvery == saveEvery-1 {
			data, err := s.Save()
			if err != nil {
				t.Fatal(err)
			}
			was := s.Hash()
			s = newSim(t, 12, 99) // another seed: all must come from the save
			if err := s.Load(data); err != nil {
				t.Fatal(err)
			}
			if s.Hash() != was {
				t.Fatalf("tick %d: a loaded save has another hash", s.Now)
			}
		}
		step(t, s)
		out = append(out, s.Hash())
	}
	return out
}

func TestSameHash(t *testing.T) {
	want := hashes(t, 0)
	if !slices.Equal(hashes(t, 0), want) {
		t.Error("two runs differ")
	}
	// 97 ticks apart, the saves fall into every part of the story.
	if got := hashes(t, 97); !slices.Equal(got, want) {
		for i := range got {
			if got[i] != want[i] {
				t.Fatalf("a run with saves differs from tick %d", i)
			}
		}
	}
	if s := newSim(t, 12, 8); s.Hash() == newSim(t, 12, 7).Hash() {
		t.Error("the seed does not matter")
	}
}

func TestLoadRefuses(t *testing.T) {
	s := newSim(t, 2, 1)
	data, err := s.Save()
	if err != nil {
		t.Fatal(err)
	}
	if err := newSim(t, 3, 1).Load(data); err == nil {
		t.Error("loaded a save with another number of guards")
	}
	if err := s.Load(data[:len(data)/2]); err == nil {
		t.Error("loaded half a save")
	}
}

func TestSameOnEveryProcessor(t *testing.T) { exacttest.Check(t, []string{"."}) }

// The whole story for 1000 guards: they hear, see, chase and search at once.
func BenchmarkStep1000(b *testing.B) {
	for _, part := range []struct {
		name string
		to   uint64
	}{{"patrol", stoneTick}, {"all", run}} {
		b.Run(part.name, func(b *testing.B) {
			s := newSim(b, 1000, 1)
			start, err := s.Save()
			if err != nil {
				b.Fatal(err)
			}
			b.ReportAllocs()
			for b.Loop() {
				if s.Now == part.to {
					b.StopTimer()
					if err := s.Load(start); err != nil {
						b.Fatal(err)
					}
					b.StartTimer()
				}
				step(b, s)
			}
		})
	}
}
