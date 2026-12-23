package main

import (
	"slices"
	"testing"
)

func TestBreach(t *testing.T) {
	start := func(data []byte) *simulation {
		t.Helper()
		s, err := newSimulation(data)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() {
			if err := s.app.Shutdown(); err != nil {
				t.Error(err)
			}
		})
		return s
	}
	step := func(s *simulation, n int) {
		t.Helper()
		for range n {
			if err := s.step(); err != nil {
				t.Fatal(err)
			}
		}
	}
	s := start(nil)
	step(s, 60)
	_, d, _, _ := s.water.Sample(0, 1)
	if d > .25 || s.out {
		t.Fatal("leaking gate", d)
	}
	if err := s.launch(); err != nil {
		t.Fatal(err)
	}
	step(s, 30)
	if s.damage == nil || len(s.damage.Pieces) != 20 || s.store.Alive(s.gate) {
		t.Fatal("missing destruction")
	}
	if v := s.water.Current(0, gateZ); v[1] < .2 {
		t.Fatal("no downstream flow", v)
	}
	t.Log("impact", s.damage.Tick)
	step(s, 90)
	if !s.out {
		t.Fatal("flood did not put out the fire")
	}
	data, err := s.save()
	if err != nil {
		t.Fatal(err)
	}
	other := start(data)
	if _, ok := other.store.Lookup(id(1)); ok || !other.out || other.tick != s.tick {
		t.Fatal("checkpoint state")
	}
	if s.reeds != other.reeds {
		t.Fatal("reed motion changed on reload")
	}
	step(s, 25)
	step(other, 25)
	if !slices.Equal(s.water.Snapshot(), other.water.Snapshot()) {
		t.Fatal("water diverged after reload")
	}
}
