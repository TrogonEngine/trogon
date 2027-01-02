package anim_test

import (
	"fmt"
	"math"
	"math/rand/v2"
	"slices"
	"strings"
	"testing"

	"github.com/go-gl/mathgl/mgl32"

	"github.com/trogonengine/trogon/actors/animation"
	"github.com/trogonengine/trogon/foundation/core"
)

const rate = uint32(anim.One)

func run(g *anim.Graph, s *anim.GraphState, ticks int) (ids []uint16, move anim.Motion) {
	move = anim.Still()
	for range ticks {
		move = move.Then(g.Advance(s, rate, func(id uint16) { ids = append(ids, id) }))
	}
	return ids, move
}

func TestGraphMatchesClock(t *testing.T) {
	r := human(t)
	spec := locomotion()
	spec.Root = anim.Root{}
	spec.Spaces = nil
	spec.States[1] = anim.State{Name: "move", Clip: "walk"}
	g := compile(t, spec, r)
	r.Clips[0].Fade, r.Clips[1].Fade = 8, 6
	s, speed := g.Start(), must(g.Float("speed"))
	var c anim.Clock
	got, want := make(anim.Pose, joints), make(anim.Pose, joints)
	g.Pose(&s, got)
	r.SampleClock(want, c)
	if !slices.Equal(got, want) {
		t.Fatal("not in the bind pose before the start")
	}
	for tick := range 200 {
		target := uint16(tick / 30 % 2)
		s.SetFloat(speed, float32(target))
		var a, b []uint16
		c.Advance(r.Clips, target, rate/2*3, func(id uint16) { a = append(a, id) })
		g.Advance(&s, rate/2*3, func(id uint16) { b = append(b, id) })
		g.Pose(&s, got)
		r.SampleClock(want, c)
		if !slices.Equal(a, b) || !slices.Equal(got, want) {
			t.Fatalf("tick %d: markers %v, want %v", tick, b, a)
		}
		if tick%7 == 0 && g.Socket(&s, leftHand) != r.Socket(c, leftHand) {
			t.Fatalf("tick %d: sockets differ", tick)
		}
	}
}

func TestTransitionTicks(t *testing.T) {
	g := compile(t, locomotion(), human(t))
	s := g.Start()
	speed, jump, grounded := must(g.Float("speed")), must(g.Trigger("jump")), must(g.Bool("grounded"))
	if g.Current(&s) != "" {
		t.Fatal("started early")
	}
	run(g, &s, 5)
	s.SetFloat(speed, 1)
	run(g, &s, 1)
	if g.Current(&s) != "move" || s.Playing != 2 || s.Heads[1].Blended != 1 || s.Heads[1].Time != rate || s.Heads[0].Time != 6*rate {
		t.Fatal(s)
	}
	run(g, &s, 4)
	if s.Playing != 2 || s.Heads[1].Blended != 5 {
		t.Fatal(s)
	}
	run(g, &s, 1)
	if s.Playing != 1 || s.Heads[0].Time != 6*rate || s.Heads[1] != (anim.Playhead{}) {
		t.Fatal("fade did not end after 6 ticks", s)
	}
	s.SetBool(grounded, false)
	s.Fire(jump)
	run(g, &s, 1)
	if g.Current(&s) != "jump" || s.Flags != 0 {
		t.Fatal("trigger not consumed", s)
	}
	run(g, &s, 12)
	if g.Current(&s) != "jump" || s.Heads[0].Time != 10*rate {
		t.Fatal("left before landing", s)
	}
	s.SetBool(grounded, true)
	run(g, &s, 1)
	if g.Current(&s) != "idle" {
		t.Fatal(s)
	}
	// The exit time alone: 10 ticks of play, so the 11th leaves.
	s = g.Start()
	s.Fire(jump)
	run(g, &s, 1)
	if g.Current(&s) != "idle" {
		t.Fatal("the first tick only enters", s)
	}
	run(g, &s, 10)
	if g.Current(&s) != "jump" {
		t.Fatal(s)
	}
	run(g, &s, 1)
	if g.Current(&s) != "idle" {
		t.Fatal(s)
	}
	s.Fire(jump)
	s.Clear(jump)
	if run(g, &s, 1); g.Current(&s) != "idle" {
		t.Fatal("cleared trigger fired")
	}
}

func TestInterruption(t *testing.T) {
	for _, rule := range []anim.Interrupt{anim.InterruptTarget, anim.InterruptSource, anim.InterruptNever} {
		set := func(p string) []anim.Condition { return []anim.Condition{{Param: p, Op: anim.Set}} }
		g := compile(t, anim.GraphSpec{
			Parameters: []anim.Parameter{{Name: "b", Kind: anim.BoolParam}, {Name: "c", Kind: anim.BoolParam}, {Name: "d", Kind: anim.BoolParam}},
			States:     []anim.State{{Name: "a", Clip: "idle"}, {Name: "b", Clip: "walk"}, {Name: "c", Clip: "run"}, {Name: "d", Clip: "wave"}},
			Transitions: []anim.Transition{
				{From: "a", To: "b", Fade: 10, When: set("b"), Interrupt: rule},
				{From: "a", To: "c", Fade: 10, When: set("c")},
				{From: "b", To: "d", Fade: 10, When: set("d")},
			},
			Entry: "a",
		}, human(t))
		s := g.Start()
		b, c, d := must(g.Bool("b")), must(g.Bool("c")), must(g.Bool("d"))
		run(g, &s, 1)
		s.SetBool(b, true)
		run(g, &s, 2)
		if s.Heads[1].Blended != 2 {
			t.Fatalf("%q restarted its own fade", rule)
		}
		s.SetBool(c, true)
		s.SetBool(d, true)
		run(g, &s, 1)
		want := map[anim.Interrupt]string{anim.InterruptTarget: "d", anim.InterruptSource: "c", anim.InterruptNever: "b"}[rule]
		if g.Current(&s) != want {
			t.Fatalf("%q went to %q", rule, g.Current(&s))
		}
		if run(g, &s, 9); rule == anim.InterruptNever {
			if run(g, &s, 1); g.Current(&s) != "d" {
				t.Fatal("stayed locked after the fade")
			}
		}
	}
}

// Transitions cut in on each other every few ticks, yet no joint may jump.
func TestInterruptedFadesStayContinuous(t *testing.T) {
	r := human(t)
	g := compile(t, anim.GraphSpec{
		Parameters: []anim.Parameter{{Name: "a", Kind: anim.TriggerParam}, {Name: "b", Kind: anim.TriggerParam}, {Name: "c", Kind: anim.TriggerParam}},
		States:     []anim.State{{Name: "a", Clip: "idle"}, {Name: "b", Clip: "strafe"}, {Name: "c", Clip: "wave"}},
		Transitions: []anim.Transition{
			{To: "a", Fade: 12, When: []anim.Condition{{Param: "a", Op: anim.Set}}},
			{To: "b", Fade: 12, When: []anim.Condition{{Param: "b", Op: anim.Set}}},
			{To: "c", Fade: 12, When: []anim.Condition{{Param: "c", Op: anim.Set}}},
		},
		Entry: "a",
	}, r)
	s := g.Start()
	run(g, &s, 1)
	triggers := []anim.Trigger{must(g.Trigger("b")), must(g.Trigger("c")), must(g.Trigger("a"))}
	prev, p := r.NewPose(), r.NewPose()
	g.Pose(&s, prev)
	for i := range 200 {
		if i%5 == 0 {
			s.Fire(triggers[i/5%3])
		}
		run(g, &s, 1)
		if err := g.Check(&s); err != nil {
			t.Fatal(err)
		}
		g.Pose(&s, p)
		for j := range p {
			if d := p[j].Rotation.Dot(prev[j].Rotation); d < .985 {
				t.Fatalf("tick %d: joint %d jumps, dot %v", i, j, d)
			}
		}
		copy(prev, p)
	}
	if s.Playing < 3 {
		t.Fatal("test no longer stacks fades")
	}
}

// Whatever the weights and rates do, feet alternate and each cycle has one of
// each. The cycle count comes from the playhead, not from the markers.
func TestMarkersFireOnce(t *testing.T) {
	rng := rand.New(rand.NewPCG(9, 10))
	for trial := range 60 {
		g := compile(t, locomotion(), human(t))
		s, speed := g.Start(), must(g.Float("speed"))
		s.SetFloat(speed, 2)
		run(g, &s, 8)
		if s.Playing != 1 {
			t.Fatal(s)
		}
		var steps []uint16
		cycles, last := 0, float64(0)
		for range 400 {
			switch trial % 3 {
			case 0:
				s.SetFloat(speed, rng.Float32()*3+.2) // jitter across the dominant clip
			case 1:
				s.SetFloat(speed, 2+float32(len(steps)%2)*.02)
			}
			g.Advance(&s, rng.Uint32N(5)*rate/2, func(id uint16) { steps = append(steps, id) })
			phase := float64(s.Heads[0].Time) / float64(s.Heads[0].Length)
			if phase < last-1e-9 {
				cycles++
			}
			last = phase
		}
		for i := 1; i < len(steps); i++ {
			if steps[i] == steps[i-1] {
				t.Fatalf("trial %d: step %d repeats %d", trial, i, steps[i])
			}
		}
		if n := len(steps); n < 2*cycles-1 || n > 2*cycles+2 || cycles < 10 {
			t.Fatalf("trial %d: %d steps in %d cycles", trial, n, cycles)
		}
	}
}

func TestMarkersAcrossLoopsInOneTick(t *testing.T) {
	r := human(t)
	r.Clips[4] = anim.Clip{Name: "wave", Duration: 30, Loop: true, Events: []anim.Marker{{Tick: 0, ID: 5}, {Tick: 15, ID: 6}}}
	g := compile(t, anim.GraphSpec{States: []anim.State{{Name: "a", Clip: "wave", Rate: 2 * rate}}, Entry: "a"}, r)
	s := g.Start()
	var ids []uint16
	g.Advance(&s, 35*rate, func(id uint16) { ids = append(ids, id) }) // 70 clip ticks
	if !slices.Equal(ids, []uint16{5, 6, 5, 6, 5}) || s.Heads[0].Time != 10*rate || s.Heads[0].Elapsed != 70*rate {
		t.Fatal(ids, s)
	}
	ids = nil
	g.Advance(&s, 0, func(id uint16) { ids = append(ids, id) })
	if ids != nil || s.Heads[0].Time != 10*rate {
		t.Fatal("moved at rate zero", ids)
	}
}

// The outgoing walk keeps quiet and a synced run neither repeats nor skips
// the step they share.
func TestSyncedTransition(t *testing.T) {
	above, below := anim.Condition{Param: "fast", Op: anim.Set}, anim.Condition{Param: "fast", Op: anim.Unset}
	g := compile(t, anim.GraphSpec{
		Parameters: []anim.Parameter{{Name: "fast", Kind: anim.BoolParam}},
		States:     []anim.State{{Name: "walk", Clip: "walk"}, {Name: "run", Clip: "run"}},
		Transitions: []anim.Transition{
			{From: "walk", To: "run", Fade: 4, Sync: true, When: []anim.Condition{above}},
			{From: "run", To: "walk", Fade: 4, Sync: true, When: []anim.Condition{below}},
		},
		Entry: "walk",
	}, human(t))
	for at := range 40 {
		s := g.Start()
		steps, _ := run(g, &s, 1+at)
		old := s.Heads[0]
		s.SetBool(must(g.Bool("fast")), true)
		paused := s
		g.Advance(&paused, 0, nil)
		if err := g.Check(&paused); err != nil {
			t.Fatalf("paused switch at %d: %v", at, err)
		}
		h := paused.Heads[1]
		if h.Length != 24*rate || h.Time != uint32(uint64(old.Time)*24/40) {
			t.Fatalf("paused switch at %d: head %+v", at, h)
		}
		more, _ := run(g, &s, 1)
		want := float64(old.Time)/float64(old.Length) + 1./24
		if got := float64(s.Heads[1].Time) / float64(s.Heads[1].Length); math.Abs(got-math.Mod(want, 1)) > 1e-6 {
			t.Fatalf("switch at %d: phase %v, want %v", at, got, want)
		}
		steps = append(steps, more...)
		more, _ = run(g, &s, 10)
		steps = append(steps, more...)
		s.SetBool(must(g.Bool("fast")), false)
		more, _ = run(g, &s, 60)
		steps = append(steps, more...)
		for i, id := range steps {
			if id != uint16(i%2+1) {
				t.Fatalf("switch at %d: steps %v", at, steps)
			}
		}
	}
}

func TestSilentClipsStaySilent(t *testing.T) {
	spec := locomotion()
	spec.Spaces[0].Points = append(spec.Spaces[0].Points, anim.BlendPoint{Clip: "idle"})
	g := compile(t, spec, human(t))
	s, speed := g.Start(), must(g.Float("speed"))
	s.SetFloat(speed, .2) // mostly idle inside the space
	if ids, _ := run(g, &s, 200); ids != nil || g.Current(&s) != "move" {
		t.Fatal(ids)
	}
	// Speaking up in the middle of a cycle does not replay earlier steps.
	for float64(s.Heads[0].Time)/float64(s.Heads[0].Length) < .4 || float64(s.Heads[0].Time)/float64(s.Heads[0].Length) > .5 {
		run(g, &s, 1)
	}
	s.SetFloat(speed, 1)
	if ids, _ := run(g, &s, 15); !slices.Equal(ids, []uint16{rightStep}) {
		t.Fatal(ids)
	}
}

func drive(g *anim.Graph, s *anim.GraphState, rng *rand.Rand) {
	if rng.IntN(5) == 0 {
		s.SetFloat(anim.Float(0), rng.Float32()*4)
	}
	s.SetBool(anim.Bool(0), rng.IntN(3) > 0)
	if rng.IntN(40) == 0 {
		s.Fire(anim.Trigger(1))
	}
}

func TestSnapshotReplay(t *testing.T) {
	g := compile(t, locomotion(), human(t))
	type frame struct {
		state anim.GraphState
		move  anim.Motion
		hash  uint64
		ids   string
	}
	play := func(s anim.GraphState, from, to uint64) (out []frame) {
		for tick := from; tick < to; tick++ {
			drive(g, &s, rand.New(rand.NewPCG(tick, 11)))
			f := frame{}
			f.move = g.Advance(&s, rate, func(id uint16) { f.ids += fmt.Sprint(id) })
			h := core.NewStateHasher(0)
			s.Hash(&h)
			f.state, f.hash = s, h.Sum64()
			if err := g.Check(&s); err != nil {
				t.Fatal(tick, err)
			}
			out = append(out, f)
		}
		return out
	}
	all := play(g.Start(), 0, 600)
	seen := map[string]bool{}
	hashes := map[uint64]bool{}
	for i, f := range all {
		seen[g.Current(&f.state)] = true
		hashes[f.hash] = true
		if i%37 == 0 {
			if again := play(f.state, uint64(i+1), 600); !slices.Equal(again, all[i+1:]) {
				t.Fatalf("replay from %d differs", i)
			}
		}
	}
	if len(seen) != 3 || len(hashes) < 500 {
		t.Fatalf("visited %v, %d hashes", seen, len(hashes))
	}
}

func TestCheckRejectsForeignState(t *testing.T) {
	g := compile(t, locomotion(), human(t))
	good := g.Start()
	run(g, &good, 5)
	good.SetFloat(0, 2)
	run(g, &good, 3)
	if err := g.Check(&good); err != nil || good.Playing != 2 {
		t.Fatal(err, good)
	}
	for name, spoil := range map[string]func(*anim.GraphState){
		"playing": func(s *anim.GraphState) { s.Playing = 9 },
		"flags":   func(s *anim.GraphState) { s.Flags |= 1 << 20 },
		"nan":     func(s *anim.GraphState) { s.Floats[0] = float32(math.NaN()) },
		"float":   func(s *anim.GraphState) { s.Floats[7] = 1 },
		"state":   func(s *anim.GraphState) { s.Heads[1].State = 80 },
		"via":     func(s *anim.GraphState) { s.Heads[1].Via = 3 },
		"entry":   func(s *anim.GraphState) { s.Heads[0].State = 1 },
		"blended": func(s *anim.GraphState) { s.Heads[1].Blended = 60 },
		"length":  func(s *anim.GraphState) { s.Heads[0].Length = 0 },
		"time":    func(s *anim.GraphState) { s.Heads[0].Time = s.Heads[0].Length },
		"tail":    func(s *anim.GraphState) { s.Heads[3].Time = 1 },
	} {
		s := good
		if spoil(&s); g.Check(&s) == nil {
			t.Errorf("%s accepted", name)
		}
	}
	if good.SetFloat(0, float32(math.Inf(1))) || good.Floats[0] != 2 {
		t.Fatal("stored an infinite parameter")
	}
}

func TestCompileErrors(t *testing.T) {
	cond := func(p string, op anim.Op, v float32) []anim.Condition {
		return []anim.Condition{{Param: p, Op: op, Value: v}}
	}
	for _, c := range []struct {
		want string
		edit func(*anim.GraphSpec)
	}{
		{`parameter "jump" is defined twice`, func(s *anim.GraphSpec) { s.Parameters[0].Name = "jump" }},
		{`unknown kind "int"`, func(s *anim.GraphSpec) { s.Parameters[0].Kind = "int" }},
		{"parameter 0 has no name", func(s *anim.GraphSpec) { s.Parameters[0].Name = "" }},
		{`"speed" starts at NaN`, func(s *anim.GraphSpec) { s.Parameters[0].Value = float32(math.NaN()) }},
		{`trigger "jump" cannot start set`, func(s *anim.GraphSpec) { s.Parameters[2].Value = 1 }},
		{"limit of 16 floats", func(s *anim.GraphSpec) {
			for i := range 16 {
				s.Parameters = append(s.Parameters, anim.Parameter{Name: fmt.Sprint(i), Kind: anim.FloatParam})
			}
		}},
		{"limit of 32 bools", func(s *anim.GraphSpec) {
			for i := range 31 {
				s.Parameters = append(s.Parameters, anim.Parameter{Name: fmt.Sprint(i), Kind: anim.BoolParam})
			}
		}},
		{`state "idle" is defined twice`, func(s *anim.GraphSpec) { s.States[2].Name = "idle" }},
		{`state "jump" plays both`, func(s *anim.GraphSpec) { s.States[2].Space = "gait" }},
		{`state "jump" plays nothing`, func(s *anim.GraphSpec) { s.States[2].Clip = "" }},
		{`state "jump": unknown clip "leap"`, func(s *anim.GraphSpec) { s.States[2].Clip = "leap" }},
		{`state "move": unknown blend space "trot"`, func(s *anim.GraphSpec) { s.States[1].Space = "trot" }},
		{`state "jump": rate is over`, func(s *anim.GraphSpec) { s.States[2].Rate = math.MaxUint32 }},
		{"graph has 0 states", func(s *anim.GraphSpec) { s.States = nil }},
		{`entry state "sit" does not exist`, func(s *anim.GraphSpec) { s.Entry = "sit" }},
		{`blend space "gait" is defined twice`, func(s *anim.GraphSpec) { s.Spaces = append(s.Spaces, s.Spaces[0]) }},
		{`blend space "gait": parameter "grounded" is a bool`, func(s *anim.GraphSpec) { s.Spaces[0].X = "grounded" }},
		{`blend space "gait" uses parameter "speed" on both axes`, func(s *anim.GraphSpec) { s.Spaces[0].Y = "speed" }},
		{`state "idle": transition to "fly": unknown state "fly"`, func(s *anim.GraphSpec) { s.Transitions[1].To = "fly" }},
		{`unknown state "fly"`, func(s *anim.GraphSpec) { s.Transitions[1].From = "fly" }},
		{`state "idle": transition to "move": unknown parameter "pace"`, func(s *anim.GraphSpec) { s.Transitions[1].When[0].Param = "pace" }},
		{`cannot test float "speed" with "set"`, func(s *anim.GraphSpec) { s.Transitions[1].When[0].Op = anim.Set }},
		{`cannot test trigger "jump" with "unset"`, func(s *anim.GraphSpec) { s.Transitions[1].When = cond("jump", anim.Unset, 0) }},
		{`compares "speed" with NaN`, func(s *anim.GraphSpec) { s.Transitions[1].When[0].Value = float32(math.NaN()) }},
		{`unknown interruption rule "maybe"`, func(s *anim.GraphSpec) { s.Transitions[1].Interrupt = "maybe" }},
		{`state "idle": transition to "move" has no condition`, func(s *anim.GraphSpec) { s.Transitions[1].When = nil }},
		{`any-state transition to "jump" has no condition`, func(s *anim.GraphSpec) { s.Transitions[0].When, s.Transitions[0].Exit = nil, 3 }},
		{`state "idle": transition to "move" can never fire, its conditions on "speed"`, func(s *anim.GraphSpec) {
			s.Transitions[1].When = append(s.Transitions[1].When, cond("speed", anim.Below, .1)...)
		}},
		{`state "move": transition to "move" would restart every tick`, func(s *anim.GraphSpec) {
			s.Transitions = append(s.Transitions, anim.Transition{From: "move", To: "move", When: cond("grounded", anim.Unset, 0)})
		}},
		{`state "idle": transition to "jump" can only sync two loops`, func(s *anim.GraphSpec) {
			s.Transitions = append(s.Transitions, anim.Transition{From: "idle", To: "jump", Sync: true, When: cond("grounded", anim.Unset, 0)})
		}},
		{`any-state transition to "jump" cannot sync`, func(s *anim.GraphSpec) { s.Transitions[0].Sync = true }},
		{`state "idle": transition to "jump" can never fire, the state "idle": transition to "move" always wins`, func(s *anim.GraphSpec) {
			s.Transitions = append(s.Transitions, anim.Transition{From: "idle", To: "jump", When: cond("speed", anim.Above, 2)})
		}},
		{`state "idle": transition to "move" can never fire, the any-state transition to "jump" always wins`, func(s *anim.GraphSpec) {
			s.Transitions[1].When = cond("jump", anim.Set, 0)
		}},
		{`any-state transition to "jump" can never fire`, func(s *anim.GraphSpec) {
			s.Transitions = append(s.Transitions, anim.Transition{To: "jump", When: append(cond("jump", anim.Set, 0), cond("grounded", anim.Set, 0)...)})
		}},
		{`state "move" cannot be reached from "idle"`, func(s *anim.GraphSpec) { s.Transitions = slices.Delete(s.Transitions, 1, 2) }},
		{`unknown root motion mode "sideways"`, func(s *anim.GraphSpec) { s.Root.Mode = "sideways" }},
		{"root motion joint 99", func(s *anim.GraphSpec) { s.Root.Joint = 99 }},
		{`clip "idle" animates joint 3 above root motion joint 4`, func(s *anim.GraphSpec) { s.Root.Joint = head }},
	} {
		s := locomotion()
		c.edit(&s)
		g, err := s.Compile(human(t))
		if err == nil || g != nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("got %v, want %s", err, c.want)
		}
	}
	// One compile reports all of them.
	s := locomotion()
	s.States[0].Clip, s.States[2].Clip = "x", "y"
	if _, err := s.Compile(human(t)); err == nil || !strings.Contains(err.Error(), `"x"`) || !strings.Contains(err.Error(), `"y"`) {
		t.Error(err)
	}
	if _, err := locomotion().Compile(nil); err == nil {
		t.Error("accepted no rig")
	}
	for _, spoil := range []func(*anim.Rig){
		func(r *anim.Rig) { r.Clips[0].Duration = 0 },
		func(r *anim.Rig) { r.Joints[2].Bind.Position[0] = float32(math.NaN()) },
		func(r *anim.Rig) { r.Joints[2].Bind.Rotation = mgl32.Quat{} },
		func(r *anim.Rig) { r.Tracks[1][pelvis].Position[0].Value[1] = float32(math.Inf(1)) },
		func(r *anim.Rig) { r.Tracks[1][leftHip].Rotation[0].Value = mgl32.Quat{} },
		func(r *anim.Rig) { r.Joints[armature].Bind.Scale = mgl32.Vec3{1, 0, 1} },
	} {
		r := human(t)
		spoil(r)
		if _, err := locomotion().Compile(r); err == nil {
			t.Error("accepted a broken rig")
		}
	}
}

func TestParameterHandles(t *testing.T) {
	g := compile(t, locomotion(), human(t))
	if _, err := g.Float("grounded"); err == nil || !strings.Contains(err.Error(), "is a bool") {
		t.Error(err)
	}
	if _, err := g.Trigger("pace"); err == nil {
		t.Error("found a parameter that does not exist")
	}
	if s := g.Start(); s.Flags != 1 || g.Rig() == nil {
		t.Error("initial values lost", s)
	}
}

func FuzzGraph(f *testing.F) {
	f.Add(uint64(1), uint32(1<<16), float32(2))
	f.Add(uint64(2), uint32(math.MaxUint32), float32(-1e38))
	spec := locomotion()
	spec.Transitions[0].Interrupt = anim.InterruptSource
	g := compile(f, spec, human(f))
	f.Fuzz(func(t *testing.T, seed uint64, rate uint32, speed float32) {
		rng := rand.New(rand.NewPCG(seed, 3))
		s, p := g.Start(), make(anim.Pose, joints)
		for i := range 80 {
			drive(g, &s, rng)
			if i%9 == 0 {
				s.SetFloat(0, speed)
			}
			g.Advance(&s, rate, nil)
			if err := g.Check(&s); err != nil {
				t.Fatal(err)
			}
			g.Pose(&s, p)
			sound(t, p)
		}
	})
}

// Leaving a clip for a blend space of the same gait keeps the stride.
func TestSyncIntoBlendSpace(t *testing.T) {
	spec := locomotion()
	spec.States[0].Clip = "strafe"
	spec.Transitions[1].Sync = true
	g := compile(t, spec, human(t))
	for at := range 32 {
		s := g.Start()
		steps, _ := run(g, &s, at+1)
		s.SetFloat(must(g.Float("speed")), 1.7)
		more, _ := run(g, &s, 80)
		for i, id := range append(steps, more...) {
			if id != uint16(i%2+1) {
				t.Fatalf("switch at %d: steps %v, %v", at, steps, more)
			}
		}
	}
}

// Under the source rule a fade gives way to a transition it would otherwise
// always beat, so that pair is no conflict.
func TestSourceRuleAllowsStrongerCondition(t *testing.T) {
	spec := locomotion()
	spec.Transitions[1].Interrupt = anim.InterruptSource
	spec.Transitions = append(spec.Transitions, anim.Transition{From: "idle", To: "jump", When: []anim.Condition{{Param: "speed", Op: anim.Above, Value: 2}}})
	g := compile(t, spec, human(t))
	s := g.Start()
	s.SetFloat(must(g.Float("speed")), 3)
	for _, want := range []string{"idle", "move", "jump"} {
		if run(g, &s, 1); g.Current(&s) != want {
			t.Fatalf("in %q, want %q", g.Current(&s), want)
		}
	}
}
