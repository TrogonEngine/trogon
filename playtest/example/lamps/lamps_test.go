package lamps

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"maps"
	"strings"
	"testing"
)

func scene() *Scene {
	return &Scene{Lamps: map[string]bool{"cellar": false, "hall": false, "porch": true}}
}

// TestCancelLeavesSceneUntouched cancels a run after its actions have
// changed the simulated lamps. The open scene keeps the same bytes and
// the run reports no result.
func TestCancelLeavesSceneUntouched(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	p := Default()
	// A project may register its own names; this one stops the run.
	p.Actions["cancel"] = Action{Ticks: func(Step) uint64 { return 1 }, Apply: func(st *State, _ Step) error {
		st.Lamps["porch"] = false
		st.Lamps["attic"] = true
		cancel()
		return nil
	}}
	s := scene()
	want := maps.Clone(s.Lamps)
	before, err := s.Encode()
	if err != nil {
		t.Fatal(err)
	}
	data := []byte(`{"seed":3,"steps":[{"action":"toggle","target":"hall"},{"action":"flicker"},{"action":"cancel"},{"action":"toggle","target":"cellar"}]}`)
	c, err := Lab{Project: p, Scene: s}.Run(ctx, "cancel", data)
	if !errors.Is(err, context.Canceled) || c.Name != "" {
		t.Fatal(c, err)
	}
	after, err := s.Encode()
	if err != nil || !bytes.Equal(before, after) || !maps.Equal(s.Lamps, want) {
		t.Fatalf("scene changed: %s -> %s", before, after)
	}
}

// TestRunLeavesSceneUntouched checks a completed run does not write back.
func TestRunLeavesSceneUntouched(t *testing.T) {
	s := scene()
	before, _ := s.Encode()
	c, err := Lab{Project: Default(), Scene: s}.Run(t.Context(), "x", []byte(`{"seed":1,"steps":[{"action":"toggle","target":"hall","expect":{"predicate":"lit","target":"hall"}}]}`))
	after, _ := s.Encode()
	if err != nil || c.Failure != "" || c.Tick != 1 || !bytes.Equal(before, after) {
		t.Fatal(c, err, string(after))
	}
}

func TestHashFollowsSeedAndState(t *testing.T) {
	lab := Lab{Project: Default(), Scene: scene()}
	run := func(seed uint64) string {
		c, err := lab.Run(t.Context(), "x", fmt.Appendf(nil, `{"seed":%d,"steps":[{"action":"flicker"},{"action":"flicker"},{"action":"flicker"}]}`, seed))
		if err != nil || c.Failure != "" || c.Seed != seed || c.Tick != 3 {
			t.Fatal(c, err)
		}
		return c.Hash
	}
	hashes := map[string]bool{}
	for seed := range uint64(8) {
		h := run(seed)
		if run(seed) != h {
			t.Fatalf("seed %d is not repeatable", seed)
		}
		hashes[h] = true
	}
	if len(hashes) < 2 {
		t.Fatal("seed does not reach the state")
	}
}

func TestRejectTrailingDelimiters(t *testing.T) {
	for _, tail := range []string{"}", "]"} {
		if _, err := DecodeScene([]byte(`{"lamps":{}}` + tail)); err == nil {
			t.Errorf("scene accepted trailing %q", tail)
		}
		if _, err := Default().Parse(strings.NewReader(`{"steps":[{"action":"wait"}]}` + tail)); err == nil {
			t.Errorf("scenario accepted trailing %q", tail)
		}
	}
}

func TestParseRejects(t *testing.T) {
	for _, in := range []string{
		``,
		`{"seed":1,"steps":[]}`,
		`{"seed":1,"steps":[{"action":"jump"}]}`,
		`{"seed":1,"steps":[{"action":"wait","expect":{"predicate":"warm"}}]}`,
		`{"seed":1,"steps":[{"action":"wait","ticks":100001}]}`,
		`{"seed":1,"steps":[{"action":"wait","ticks":60000},{"action":"wait","ticks":60000}]}`,
		`{"seed":1,"steps":[{"action":"wait"}],"extra":1}`,
		`{"seed":1,"steps":[{"action":"wait"}]} {}`,
		`{"seed":1,"steps":[` + strings.Repeat(`{"action":"wait"},`, MaxSteps) + `{"action":"wait"}]}`,
	} {
		if _, err := Default().Parse(strings.NewReader(in)); err == nil {
			t.Fatalf("accepted %.60q", in)
		}
	}
}

func TestRunFailures(t *testing.T) {
	lab := Lab{Project: Default(), Scene: scene()}
	c, err := lab.Run(t.Context(), "x", []byte(`{"seed":1,"steps":[{"action":"wait"},{"action":"toggle","target":"garage"}]}`))
	if err != nil || c.Step != 2 || c.Action != "toggle" || c.Previous != "wait" || c.Failure != `no lamp "garage"` {
		t.Fatal(c, err)
	}
	c, err = lab.Run(t.Context(), "x", []byte(`{"seed":1,"steps":[{"action":"wait","expect":{"predicate":"dark","target":"garage"}}]}`))
	if err != nil || c.Predicate != "dark" || c.Failure == "" {
		t.Fatal(c, err)
	}
	empty := Lab{Project: Default(), Scene: &Scene{Lamps: map[string]bool{}}}
	if c, err := empty.Run(t.Context(), "x", []byte(`{"seed":1,"steps":[{"action":"flicker"}]}`)); err != nil || c.Failure != "no lamps" {
		t.Fatal(c, err)
	}
	if _, err := DecodeScene([]byte(`{"lamps":{}} {}`)); err == nil {
		t.Fatal("trailing scene data accepted")
	}
	if _, err := DecodeScene([]byte(`{}`)); err == nil {
		t.Fatal("scene without lamps accepted")
	}
}
