package anim_test

import (
	"encoding/json"
	"math"
	"slices"
	"strings"
	"testing"

	"github.com/trogonengine/trogon/actors/animation"
)

func TestInstantCuts(t *testing.T) {
	r := human(t)
	s := locomotion()
	s.States[1] = anim.State{Name: "move", Clip: "run"}
	s.Spaces = nil
	s.Transitions = []anim.Transition{
		{From: "idle", To: "move", When: []anim.Condition{{Param: "speed", Op: anim.Above, Value: 1}}},
		{From: "move", To: "jump", When: []anim.Condition{{Param: "grounded", Op: anim.Set}}},
		{From: "jump", To: "idle", When: []anim.Condition{{Param: "speed", Op: anim.Below, Value: 2}}},
	}
	reject := func() {
		t.Helper()
		if _, err := s.Compile(r); err == nil || !strings.Contains(err.Error(), "instantaneous transition cycle") {
			t.Fatalf("expected cycle, got %v", err)
		}
	}
	reject()
	edge := &s.Transitions[2]
	edge.When[0].Value = math.Nextafter32(1, 2)
	compile(t, s, r) // no representable value between the thresholds
	edge.When[0].Value = 2
	edge.Exit = 1
	compile(t, s, r)
	edge.Exit = 0
	edge.Fade = 1
	compile(t, s, r)
	edge.Fade = 0
	edge.When = append(edge.When, anim.Condition{Param: "grounded", Op: anim.Unset})
	compile(t, s, r)
	edge.When[1] = anim.Condition{Param: "jump", Op: anim.Set}
	compile(t, s, r)
	edge.When = edge.When[:1]
	// Any-state guard takes priority even when written last. It blocks
	// the move -> jump cut precisely when speed would close the cycle.
	s.States = append(s.States, anim.State{Name: "rest", Clip: "idle"})
	s.Transitions = append(s.Transitions, anim.Transition{To: "rest", Fade: 2, When: []anim.Condition{{Param: "speed", Op: anim.Above, Value: 1}, {Param: "grounded", Op: anim.Set}}})
	compile(t, s, r)
	s.Transitions[3].When[0].Value = 1.5
	reject()
	s.Transitions = []anim.Transition{{To: "move", When: when("grounded")}, {To: "jump", When: when("grounded")}, {From: "jump", To: "rest", Exit: 1}}
	reject()
}

func TestLandingCheckpoint(t *testing.T) {
	spec := locomotion()
	spec.Spaces = nil
	spec.States[1] = anim.State{Name: "run", Clip: "run"}
	spec.States = append(spec.States, anim.State{Name: "land", Clip: "idle"})
	spec.Transitions[1].To = "run"
	spec.Transitions[2].From = "run"
	spec.Transitions[3].To = "land"
	spec.Transitions = append(spec.Transitions, anim.Transition{From: "land", To: "idle", Exit: 5})
	r := human(t)
	g := compile(t, spec, r)
	s := g.Start()
	run(g, &s, 1)
	s.SetFloat(must(g.Float("speed")), 2)
	s.Fire(must(g.Trigger("jump")))
	run(g, &s, 1)
	if g.Current(&s) != "jump" || s.Playing != 2 || s.Heads[1].Via != 0 {
		t.Fatalf("jump must beat run: %+v", s)
	}
	data, err := json.Marshal(s)
	if err != nil {
		t.Fatal(err)
	}
	var restored anim.GraphState
	if err = json.Unmarshal(data, &restored); err != nil {
		t.Fatal(err)
	}
	replay := compile(t, spec, human(t))
	if err = replay.Check(&restored); err != nil {
		t.Fatal(err)
	}
	a, b := r.NewPose(), r.NewPose()
	var events []uint16
	states := []string{"jump"}
	for tick := range 38 {
		ids, m := run(g, &s, 1)
		got, n := run(replay, &restored, 1)
		g.Pose(&s, a)
		replay.Pose(&restored, b)
		if s != restored || m != n || !slices.Equal(ids, got) || !slices.Equal(a, b) {
			t.Fatalf("diverged after %d ticks", tick+1)
		}
		events = append(events, ids...)
		if name := g.Current(&s); name != states[len(states)-1] {
			states = append(states, name)
		}
	}
	if !slices.Equal(states, []string{"jump", "land", "idle", "run"}) || !slices.Equal(events, []uint16{land, leftStep, rightStep}) {
		t.Fatal(states, events)
	}
}
