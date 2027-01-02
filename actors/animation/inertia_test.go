package anim_test

import (
	"math"
	"math/rand/v2"
	"slices"
	"testing"

	"github.com/go-gl/mathgl/mgl32"

	"github.com/trogonengine/trogon/actors/animation"
)

// inertial turns every transition of a spec into an inertialized one.
func inertial(s anim.GraphSpec) anim.GraphSpec {
	s.Transitions = slices.Clone(s.Transitions)
	for i := range s.Transitions {
		s.Transitions[i].Blend = anim.Inertialize
	}
	return s
}

// lone is a one-joint pose.
func lone(at mgl32.Vec3, turn mgl32.Quat, scale float32) anim.Pose {
	return anim.Pose{{Position: at, Rotation: turn, Scale: mgl32.Vec3{scale, scale, scale}}}
}

// settle feeds an Inertia with the old pose before a transition and the new
// one after it, and returns what it gave out from tick 0. The transition
// fires at tick at.
func settle(in *anim.Inertia, old, new func(tick int) anim.Pose, at, fade, ticks int) []anim.Pose {
	var out []anim.Pose
	for tick := range ticks {
		p := old(tick)
		done := 0
		if tick >= at {
			p, done = new(tick), tick-at+1
		}
		in.Apply(p, uint16(min(done, fade)), uint16(fade), nil)
		out = append(out, p)
	}
	return out
}

func TestInertiaKeepsPositionAndSpeed(t *testing.T) {
	const at, fade = 10, 20
	old := func(tick int) anim.Pose { return lone(mgl32.Vec3{float32(tick), 0, 0}, mgl32.QuatIdent(), 1) }
	new := func(tick int) anim.Pose { return lone(mgl32.Vec3{3, float32(-tick), 0}, mgl32.QuatIdent(), 1) }
	var in anim.Inertia
	out := settle(&in, old, new, at, fade, 40)
	// In the tick it fires the joint goes on as it moved.
	if got := out[at][0].Position; got != (mgl32.Vec3{at, 0, 0}) {
		t.Fatalf("at the transition the joint is at %v", got)
	}
	// One tick later it still moves at about the old speed, not the new.
	speed := out[at+1][0].Position.Sub(out[at][0].Position)
	if !sameVec(speed, mgl32.Vec3{1, 0, 0}, .05) {
		t.Fatalf("speed after the transition is %v", speed)
	}
	// Each step changes the speed by little: no pop.
	for tick := at - 1; tick < 39; tick++ {
		a := out[tick+1][0].Position.Sub(out[tick][0].Position)
		b := out[tick][0].Position.Sub(out[tick-1][0].Position)
		if a.Sub(b).Len() > .6 {
			t.Fatalf("tick %d: speed jumps from %v to %v", tick, b, a)
		}
	}
	// It ends on the new pose, bit for bit, and stays there.
	for tick := at + fade - 1; tick < 40; tick++ {
		if !slices.Equal(out[tick], new(tick)) {
			t.Fatalf("tick %d: %v, want %v", tick, out[tick], new(tick))
		}
	}
	if last := out[at+fade-2][0].Position.Sub(new(at + fade - 2)[0].Position); last.Len() > .05 {
		t.Fatalf("a tick before the end the joint is %v away", last)
	}
}

func TestInertiaTurnsAndScales(t *testing.T) {
	const at, fade = 6, 20
	old := func(tick int) anim.Pose {
		return lone(mgl32.Vec3{}, turned(float32(tick)*.1, mgl32.Vec3{0, 1, 0}), 1+float32(tick)*.05)
	}
	new := func(tick int) anim.Pose {
		return lone(mgl32.Vec3{}, turned(2+float32(tick)*-.08, mgl32.Vec3{1, 0, 0}), 2)
	}
	var in anim.Inertia
	out := settle(&in, old, new, at, fade, 30)
	if !sameTurn(out[at][0].Rotation, old(at)[0].Rotation, 1e-5) || !near(out[at][0].Scale[0], old(at)[0].Scale[0], 1e-5) {
		t.Fatalf("at the transition the joint is %v, want %v", out[at][0], old(at)[0])
	}
	step := func(tick int) float32 { // the angle turned in one tick
		return turnedBy(out[tick][0].Rotation, out[tick+1][0].Rotation)
	}
	if !near(step(at), .1, .02) {
		t.Fatalf("the joint turns %v after the transition, it turned .1", step(at))
	}
	for tick := at - 1; tick < 28; tick++ {
		if mgl32.Abs(step(tick+1)-step(tick)) > .1 {
			t.Fatalf("tick %d: turning speed jumps from %v to %v", tick, step(tick), step(tick+1))
		}
		sound(t, out[tick])
	}
	for tick := at + fade - 1; tick < 30; tick++ {
		if !slices.Equal(out[tick], new(tick)) {
			t.Fatalf("tick %d: %v, want %v", tick, out[tick], new(tick))
		}
	}
}

func turnedBy(a, b mgl32.Quat) float32 {
	return float32(2 * math.Acos(math.Min(1, math.Abs(float64(a.Dot(b))))))
}

// A rotation and its negation are the same: the joint must not spin round.
func TestInertiaTakesTheShortWay(t *testing.T) {
	q := turned(.3, mgl32.Vec3{0, 0, 1})
	still := func(turn mgl32.Quat) func(int) anim.Pose {
		return func(int) anim.Pose { return lone(mgl32.Vec3{}, turn, 1) }
	}
	var in anim.Inertia
	for _, p := range settle(&in, still(q), still(q.Scale(-1)), 3, 10, 15) {
		if !sameTurn(p[0].Rotation, q, 1e-5) {
			t.Fatalf("the joint turned to %v", p[0].Rotation)
		}
	}
	// Three quarters of a turn the long way is one quarter the short way.
	far := turned(1.5*math.Pi, mgl32.Vec3{0, 0, 1})
	in = anim.Inertia{}
	out := settle(&in, still(mgl32.QuatIdent()), still(far), 3, 10, 15)
	for tick := 3; tick < 14; tick++ {
		if a := turnedBy(out[tick][0].Rotation, out[tick+1][0].Rotation); a > math.Pi/2/4 {
			t.Fatalf("tick %d: turned %v in a tick", tick, a)
		}
	}
}

func TestInterruptedInertiaStartsFromWhereItIs(t *testing.T) {
	const fade = 16
	pose := func(x, speed float32) func(int) anim.Pose {
		return func(tick int) anim.Pose { return lone(mgl32.Vec3{x + speed*float32(tick), 0, 0}, mgl32.QuatIdent(), 1) }
	}
	a, b, c := pose(0, 1), pose(4, -1), pose(-6, .5)
	var in anim.Inertia
	var out []anim.Pose
	for tick := range 50 {
		var p anim.Pose
		done := 0
		switch {
		case tick < 10:
			p = a(tick)
		case tick < 15:
			p, done = b(tick), tick-9
		default:
			p, done = c(tick), min(tick-14, fade)
		}
		in.Apply(p, uint16(done), fade, nil)
		out = append(out, p)
	}
	x := func(tick int) float32 { return out[tick][0].Position[0] }
	// The second transition goes on from the settling pose.
	if want := 2*x(14) - x(13); !near(x(15), want, 1e-5) {
		t.Fatalf("after the interruption the joint is at %v, want %v", x(15), want)
	}
	for tick := 1; tick < 49; tick++ {
		if jerk := mgl32.Abs(x(tick+1) - 2*x(tick) + x(tick-1)); jerk > 1 {
			t.Fatalf("tick %d: speed jumps by %v", tick, jerk)
		}
	}
	for tick := 15 + fade - 1; tick < 50; tick++ {
		if !slices.Equal(out[tick], c(tick)) {
			t.Fatalf("tick %d: %v, want %v", tick, out[tick], c(tick))
		}
	}
}

// A ragdoll that gets up: the animation starts from where the bodies lay.
func TestInertiaHoldsARagdoll(t *testing.T) {
	r := human(t)
	lying := randomPose(r, rand.New(rand.NewPCG(1, 2)))
	stand := r.NewPose()
	var in anim.Inertia
	const fade = 30
	in.Hold(lying, nil)
	var prev anim.Pose
	for done := 1; done <= fade+2; done++ {
		p := slices.Clone(stand)
		in.Apply(p, uint16(min(done, fade)), fade, nil)
		sound(t, p)
		switch {
		case done == 1:
			samePose(t, p, lying, 1e-5)
		case done == 2:
			samePose(t, p, prev, .02) // it starts at rest
		case done >= fade:
			if !slices.Equal(p, stand) {
				t.Fatalf("tick %d: still not standing", done)
			}
		}
		prev = p
	}
}

func TestInertiaMorphs(t *testing.T) {
	var in anim.Inertia
	w := []float32{0}
	var out []float32
	for tick := range 30 {
		done := max(0, tick-9)
		w[0] = float32(tick) * .05
		if done > 0 {
			w[0] = 1
		}
		in.ApplyMorphs(w, uint16(min(done, 10)), 10)
		out = append(out, w[0])
	}
	if !near(out[10], .5, 1e-6) || !near(out[11]-out[10], .05, .01) {
		t.Fatalf("weights %v", out[8:13])
	}
	if out[19] != 1 || out[29] != 1 {
		t.Fatalf("weights %v", out[17:])
	}
}

func TestInertiaValidation(t *testing.T) {
	r := human(t)
	ok := anim.Inertia{}
	ok.Apply(r.NewPose(), 0, 0, nil)
	if err := ok.Validate(r); err != nil {
		t.Fatal(err)
	}
	for i, spoil := range []func(*anim.Inertia){
		func(in *anim.Inertia) { in.Joints = in.Joints[:3] },
		func(in *anim.Inertia) { in.Morphs = make([]anim.MorphTrail, 2) },
		func(in *anim.Inertia) { in.Joints[2].Offset.Position[1] = float32(math.NaN()) },
		func(in *anim.Inertia) { in.Joints[2].Offset.Turn = mgl32.Vec3{2, 0, 0} },
		func(in *anim.Inertia) { in.Joints[2].Last = anim.Local{} },
		func(in *anim.Inertia) { in.Joints[2] = anim.Trail{Rate: anim.Shift{Scale: mgl32.Vec3{1, 0, 0}}} },
	} {
		in := anim.Inertia{Joints: slices.Clone(ok.Joints)}
		if spoil(&in); in.Validate(r) == nil {
			t.Errorf("case %d accepted", i)
		}
	}
	c := crowd(t, 1)[0]
	c.Layers[0].Inertia = &anim.Inertia{Joints: make([]anim.Trail, 2)}
	if c.Validate() == nil {
		t.Fatal("character accepted a wrong inertia")
	}
}

func TestInertializedTransitionTicks(t *testing.T) {
	g := compile(t, inertial(locomotion()), human(t))
	s := g.Start()
	run(g, &s, 5)
	s.SetFloat(0, 2)
	for tick := 1; tick <= 6; tick++ {
		run(g, &s, 1)
		if err := g.Check(&s); err != nil {
			t.Fatal(tick, err)
		}
		done, fade := g.Settling(&s)
		if want := uint16(tick % 6); s.Playing != 1 || g.Current(&s) != "move" || done != want || fade != 6*min(want, 1) {
			t.Fatalf("tick %d: %d heads in %q, settled %d of %d", tick, s.Playing, g.Current(&s), done, fade)
		}
	}
	// Leaving while it settles starts another settle.
	run(g, &s, 2)
	s.SetFloat(0, 0)
	run(g, &s, 1)
	if done, fade := g.Settling(&s); done != 1 || fade != 8 || g.Current(&s) != "idle" {
		t.Fatal(done, fade, g.Current(&s))
	}
	// A crossfade lets it settle on, and a cut ends it.
	spec := locomotion()
	spec.Transitions[1].Blend = anim.Inertialize
	spec.Transitions[2].Fade = 0
	g = compile(t, spec, human(t))
	s = g.Start()
	run(g, &s, 2)
	s.SetFloat(0, 2)
	run(g, &s, 3)
	s.Fire(must(g.Trigger("jump")))
	run(g, &s, 1)
	if done, _ := g.Settling(&s); s.Playing != 2 || done != 4 {
		t.Fatal(s.Playing, done)
	}
	s = g.Start()
	run(g, &s, 2)
	s.SetFloat(0, 2)
	run(g, &s, 2)
	s.SetFloat(0, 0)
	run(g, &s, 1)
	if done, _ := g.Settling(&s); done != 0 || g.Current(&s) != "idle" {
		t.Fatal("a cut left a settle", done)
	}
}

func TestNeverInterruptsASettle(t *testing.T) {
	r := human(t)
	g := compile(t, anim.GraphSpec{
		Parameters: []anim.Parameter{{Name: "go", Kind: anim.TriggerParam}, {Name: "back", Kind: anim.TriggerParam}},
		States:     []anim.State{{Name: "idle", Clip: "idle"}, {Name: "walk", Clip: "walk"}},
		Transitions: []anim.Transition{
			{From: "idle", To: "walk", Fade: 5, When: []anim.Condition{{Param: "go", Op: anim.Set}}, Interrupt: anim.InterruptNever, Blend: anim.Inertialize},
			{From: "walk", To: "idle", When: []anim.Condition{{Param: "back", Op: anim.Set}}},
		},
		Entry: "idle",
	}, r)
	s := g.Start()
	run(g, &s, 1)
	s.Fire(0)
	run(g, &s, 1)
	s.Fire(1)
	for tick := range 5 {
		if g.Current(&s) != "walk" {
			t.Fatalf("left after %d ticks", tick)
		}
		run(g, &s, 1)
	}
	if g.Current(&s) != "idle" {
		t.Fatal("never left")
	}
}

func TestCheckRejectsForeignSettle(t *testing.T) {
	g := compile(t, inertial(locomotion()), human(t))
	good := g.Start()
	run(g, &good, 3)
	good.SetFloat(0, 2)
	run(g, &good, 2)
	if err := g.Check(&good); err != nil || good.Settle.Done != 2 {
		t.Fatal(err, good.Settle)
	}
	for name, spoil := range map[string]func(*anim.GraphState){
		"via":     func(s *anim.GraphState) { s.Settle.Via = 9 },
		"done":    func(s *anim.GraphState) { s.Settle.Done = 6 },
		"idle":    func(s *anim.GraphState) { s.Settle.Done = 0 },
		"stopped": func(s *anim.GraphState) { s.Playing = 0; s.Heads[0] = anim.Playhead{} },
	} {
		s := good
		if spoil(&s); g.Check(&s) == nil {
			t.Errorf("%s accepted", name)
		}
	}
	cross := compile(t, locomotion(), human(t))
	s := good
	if cross.Check(&s) == nil {
		t.Error("a crossfade accepted a settle")
	}
}

func TestInertiaCompileErrors(t *testing.T) {
	for _, change := range []func(*anim.Transition){
		func(tr *anim.Transition) { tr.Blend = "spline" },
		func(tr *anim.Transition) { tr.Blend, tr.Interrupt = anim.Inertialize, anim.InterruptSource },
	} {
		spec := locomotion()
		change(&spec.Transitions[1])
		if _, err := spec.Compile(human(t)); err == nil {
			t.Error("accepted", spec.Transitions[1])
		}
	}
}

// settler is a character whose base layer settles, under a masked wave that
// settles too.
func settler(tb testing.TB, spec anim.GraphSpec) anim.Character {
	tb.Helper()
	c := crowd(tb, 1)[0]
	c.Solvers = nil
	r := c.Rig
	base := compile(tb, spec, r)
	wave := compile(tb, inertial(anim.GraphSpec{
		Parameters:  []anim.Parameter{{Name: "up", Kind: anim.BoolParam}},
		States:      []anim.State{{Name: "rest", Clip: "idle"}, {Name: "wave", Clip: "wave"}},
		Transitions: []anim.Transition{{From: "rest", To: "wave", Fade: 9, When: []anim.Condition{{Param: "up", Op: anim.Set}}}, {From: "wave", To: "rest", Fade: 7, When: []anim.Condition{{Param: "up", Op: anim.Unset}}}},
		Entry:       "rest",
	}), r)
	states := []anim.GraphState{base.Start(), wave.Start()}
	c.Layers[0] = anim.Layer{Graph: base, State: &states[0], Weight: 1, Inertia: new(anim.Inertia)}
	c.Layers[1] = anim.Layer{Graph: wave, State: &states[1], Weight: 1, Mask: r.Branch(leftShoulder, .8), Inertia: new(anim.Inertia)}
	if err := c.Validate(); err != nil {
		tb.Fatal(err)
	}
	return c
}

func settleTick(c *anim.Character, tick int) {
	base, wave := c.Layers[0], c.Layers[1]
	speed := float32(0)
	if tick/25%2 == 1 {
		speed = float32(1 + tick/50%3)
	}
	base.State.SetFloat(0, speed)
	wave.State.SetBool(0, tick/17%2 == 1)
	base.Graph.Advance(base.State, rate, nil)
	wave.Graph.Advance(wave.State, rate, nil)
	c.Evaluate()
}

func TestSettlingLayers(t *testing.T) {
	c := settler(t, inertial(locomotion()))
	plain := settler(t, locomotion())         // the same, crossfaded
	cut := settler(t, inertial(locomotion())) // without inertia
	for i := range cut.Layers {
		cut.Layers[i].Inertia = nil
	}
	base, wave := make(anim.Pose, joints), make(anim.Pose, joints)
	model := func(c *anim.Character) []mgl32.Vec3 {
		out := make([]mgl32.Vec3, joints)
		for i, m := range c.Model {
			out[i] = m.Col(3).Vec3()
		}
		return out
	}
	var a, b, x [][]mgl32.Vec3
	var fired []int
	settled, settling := 0, 0
	for tick := range 300 {
		settleTick(&c, tick)
		settleTick(&plain, tick)
		cut.Layers[0].State, cut.Layers[1].State = c.Layers[0].State, c.Layers[1].State
		cut.Evaluate()
		sound(t, c.Pose)
		a, b, x = append(a, model(&c)), append(b, model(&plain)), append(x, model(&cut))
		// Once both settles are over the layers give the graphs' poses.
		g0, g1 := c.Layers[0], c.Layers[1]
		d0, _ := g0.Graph.Settling(g0.State)
		d1, _ := g1.Graph.Settling(g1.State)
		if d0 == 1 || d1 == 1 {
			fired = append(fired, tick)
		}
		if d0 == 0 && d1 == 0 {
			g0.Graph.Pose(g0.State, base)
			g1.Graph.Pose(g1.State, wave)
			base.Blend(wave, 1, g1.Mask)
			if !slices.Equal(c.Pose, base) {
				t.Fatalf("tick %d: the settled pose differs from the graphs'", tick)
			}
			settled++
		} else {
			settling++
		}
		// Joints that the mask leaves out are the base layer's alone.
		if !slices.Equal(c.Pose[:leftShoulder], cut.Pose[:leftShoulder]) && d0 == 0 {
			t.Fatalf("tick %d: the wave's inertia moved joints outside its mask", tick)
		}
	}
	if settled < 50 || settling < 50 || len(fired) < 8 {
		t.Fatal(settled, settling, fired)
	}
	// The largest change of speed of any joint as transitions fire: a cut
	// pops, inertia does not, and it does about as well as a crossfade.
	jerk := func(p [][]mgl32.Vec3) (most float32) {
		for _, k := range fired {
			for tick := k - 1; tick <= k+1; tick++ {
				for j := range p[tick] {
					most = max(most, p[tick+1][j].Sub(p[tick][j].Mul(2)).Add(p[tick-1][j]).Len())
				}
			}
		}
		return most
	}
	ja, jb, jx := jerk(a), jerk(b), jerk(x)
	t.Logf("largest change of speed: inertia %v, crossfade %v, cut %v", ja, jb, jx)
	if !(ja < jx/2 && ja < jb*1.25) {
		t.Fatalf("inertia %v, crossfade %v, cut %v", ja, jb, jx)
	}
}

// A layer that comes back does not go on from the pose it had before it lost
// its weight: it does as one whose Inertia is new.
func TestInertiaForgetsWithoutWeight(t *testing.T) {
	const gone = 40
	for back := gone + 1; back < 90; back++ { // before, as and after transitions fire
		c, fresh := settler(t, inertial(locomotion())), settler(t, inertial(locomotion()))
		for tick := range 110 {
			weight := float32(1)
			if tick >= gone && tick < back {
				weight = 0
			}
			for _, c := range []*anim.Character{&c, &fresh} {
				for i := range c.Layers {
					c.Layers[i].Weight = weight
				}
			}
			if tick == back {
				for i := range fresh.Layers {
					fresh.Layers[i].Inertia = new(anim.Inertia)
				}
			}
			settleTick(&c, tick)
			settleTick(&fresh, tick)
			if !slices.Equal(c.Pose, fresh.Pose) {
				t.Fatalf("back in tick %d: tick %d goes on from an old pose", back, tick)
			}
		}
		if err := c.Validate(); err != nil {
			t.Fatal(err)
		}
	}
}

// A snapshot of the graph states and the inertias replays the same bits.
func TestSettlingReplays(t *testing.T) {
	snap := func(c *anim.Character) ([]anim.GraphState, [][]anim.Trail) {
		return []anim.GraphState{*c.Layers[0].State, *c.Layers[1].State},
			[][]anim.Trail{slices.Clone(c.Layers[0].Inertia.Joints), slices.Clone(c.Layers[1].Inertia.Joints)}
	}
	c := settler(t, inertial(locomotion()))
	var poses []anim.Pose
	var states [][]anim.GraphState
	var trails [][][]anim.Trail
	for tick := range 200 {
		s, tr := snap(&c)
		states, trails = append(states, s), append(trails, tr)
		settleTick(&c, tick)
		poses = append(poses, slices.Clone(c.Pose))
	}
	for _, from := range []int{0, 26, 51, 77, 120} {
		d := settler(t, inertial(locomotion()))
		for i := range d.Layers {
			*d.Layers[i].State = states[from][i]
			d.Layers[i].Inertia.Joints = slices.Clone(trails[from][i])
		}
		if err := d.Validate(); err != nil {
			t.Fatal(err)
		}
		for tick := from; tick < 200; tick++ {
			settleTick(&d, tick)
			if !slices.Equal(d.Pose, poses[tick]) {
				t.Fatalf("replay from %d differs at %d", from, tick)
			}
		}
	}
}

func TestSettlingDoesNotAllocate(t *testing.T) {
	items := []anim.Character{settler(t, inertial(locomotion())), settler(t, inertial(locomotion()))}
	pool := workers(t, 2)
	var b anim.CharacterBatch
	tick := 0
	if n := testing.AllocsPerRun(200, func() {
		for i := range items {
			for k := range items[i].Layers {
				l := &items[i].Layers[k]
				l.State.SetFloat(0, float32((tick+i*13)/20%3))
				l.Graph.Advance(l.State, rate, nil)
			}
		}
		b.Evaluate(pool, items)
		tick++
	}); n != 0 {
		t.Fatalf("%v allocations per tick", n)
	}
}

// BenchmarkTransition evaluates a character in the middle of a change from
// idle to the blend space of walk and run.
func BenchmarkTransition(b *testing.B) {
	for _, mode := range []struct {
		name  string
		blend anim.Blend
	}{{"crossfade", anim.Crossfade}, {"inertialize", anim.Inertialize}} {
		b.Run(mode.name, func(b *testing.B) {
			spec := locomotion()
			spec.Transitions[1].Fade = 60
			spec.Transitions[1].Blend = mode.blend
			c := settler(b, spec)
			c.Layers = c.Layers[:1]
			l := c.Layers[0]
			for range 10 {
				l.Graph.Advance(l.State, rate, nil)
				c.Evaluate()
			}
			l.State.SetFloat(0, 2)
			for range 20 {
				l.Graph.Advance(l.State, rate, nil)
				c.Evaluate()
			}
			mid := *l.State
			b.ReportAllocs()
			for b.Loop() {
				c.Evaluate()
				*l.State = mid
			}
		})
	}
}

// A layer settles morph weights as it does joints, under its mask.
func TestSettlingFaces(t *testing.T) {
	r := faces(t)
	g := compile(t, anim.GraphSpec{
		Parameters:  []anim.Parameter{{Name: "sulk", Kind: anim.BoolParam}},
		States:      []anim.State{{Name: "grin", Clip: "grin"}, {Name: "pout", Clip: "pout"}},
		Transitions: []anim.Transition{{From: "grin", To: "pout", Fade: 8, Blend: anim.Inertialize, When: []anim.Condition{{Param: "sulk", Op: anim.Set}}}},
		Entry:       "grin",
	}, r)
	s := g.Start()
	mask := r.Branch(1, 1)
	c := anim.Character{Rig: r, Layers: []anim.Layer{{Graph: g, State: &s, Weight: 1, Mask: mask, Inertia: new(anim.Inertia)}}, Pose: r.NewPose(), Model: make([]mgl32.Mat4, 3), Morphs: r.NewMorphs()}
	if err := c.Validate(); err != nil {
		t.Fatal(err)
	}
	var smile []float32
	want := r.NewMorphs()
	for tick := range 20 {
		s.SetBool(0, tick >= 6)
		g.Advance(&s, rate, nil)
		c.Evaluate()
		smile = append(smile, c.Morphs[0])
		if c.Morphs[2] != r.Morphs[2].Weight {
			t.Fatalf("tick %d: the mask let a morph of the other head move", tick)
		}
		if done, _ := g.Settling(&s); done == 0 && tick > 6 {
			g.Morphs(&s, want)
			if c.Morphs[0] != want[0] || c.Morphs[1] != want[1] {
				t.Fatalf("tick %d: weights %v, want %v", tick, c.Morphs, want)
			}
		}
	}
	if d := smile[6] - smile[5]; !near(d, smile[5]-smile[4], 1e-6) {
		t.Fatalf("the smile jumped: %v", smile[3:9])
	}
	if err := c.Validate(); err != nil {
		t.Fatal(err)
	}
	c.Layers[0].Inertia.Morphs[1].Last = float32(math.Inf(1))
	if c.Validate() == nil {
		t.Fatal("accepted an infinite weight")
	}
	c.Layers[0].Inertia.Morphs[1] = anim.MorphTrail{Last: float32(math.NaN()), Rate: 1}
	if c.Validate() == nil {
		t.Fatal("accepted a rate without a weight")
	}
}

// Hold with a moving pose carries its speed into the transition.
func TestInertiaForgetsMorphsWithoutWeight(t *testing.T) {
	r := faces(t)
	g := compile(t, anim.GraphSpec{
		Parameters:  []anim.Parameter{{Name: "sulk", Kind: anim.BoolParam}},
		States:      []anim.State{{Name: "grin", Clip: "grin"}, {Name: "pout", Clip: "pout"}},
		Transitions: []anim.Transition{{From: "grin", To: "pout", Fade: 8, Blend: anim.Inertialize, When: []anim.Condition{{Param: "sulk", Op: anim.Set}}}},
		Entry:       "grin",
	}, r)
	for _, masked := range []bool{false, true} { // the whole layer, or the head in its mask
		s, mask := g.Start(), r.Branch(1, 1)
		l := anim.Layer{Graph: g, State: &s, Weight: 1, Mask: mask, Inertia: new(anim.Inertia)}
		c := anim.Character{Rig: r, Layers: []anim.Layer{l}, Pose: r.NewPose(), Model: make([]mgl32.Mat4, 3), Morphs: r.NewMorphs()}
		want := r.NewMorphs()
		for tick := range 20 {
			w := float32(1)
			if tick >= 4 && tick < 12 {
				w = 0
			}
			if masked {
				mask[1] = w
			} else {
				c.Layers[0].Weight = w
			}
			s.SetBool(0, tick >= 12)
			g.Advance(&s, rate, nil)
			c.Evaluate()
			if tick < 12 {
				continue
			}
			if g.Morphs(&s, want); c.Morphs[0] != want[0] || c.Morphs[1] != want[1] {
				t.Fatalf("masked %t, tick %d: weights %v, want %v", masked, tick, c.Morphs, want)
			}
		}
	}
}

func TestInertiaHoldsAMovingPose(t *testing.T) {
	var in anim.Inertia
	in.Hold(lone(mgl32.Vec3{1, 0, 0}, mgl32.QuatIdent(), 1), lone(mgl32.Vec3{.5, 0, 0}, mgl32.QuatIdent(), 1))
	p := lone(mgl32.Vec3{}, mgl32.QuatIdent(), 1)
	in.Apply(p, 1, 10, nil)
	if p[0].Position != (mgl32.Vec3{1.5, 0, 0}) {
		t.Fatal(p)
	}
}

// Near half a turn the difference and its change stay on one side, and a
// difference that the speed carries past half a turn holds there.
func TestInertiaNearHalfATurn(t *testing.T) {
	axis := mgl32.Vec3{0, 0, 1}
	old := func(tick int) anim.Pose { return lone(mgl32.Vec3{}, turned(float32(tick)*.4, axis), 1) }
	new := func(tick int) anim.Pose { return lone(mgl32.Vec3{}, turned(4-math.Pi+float32(tick)*-.3, axis), 1) }
	var in anim.Inertia
	out := settle(&in, old, new, 10, 12, 30)
	for tick, p := range out {
		sound(t, p)
		if tick >= 21 && !slices.Equal(p, new(tick)) {
			t.Fatalf("tick %d: %v, want %v", tick, p, new(tick))
		}
	}
}

func TestInertiaPastHalfATurn(t *testing.T) {
	z := mgl32.Vec3{0, 0, 1}
	// Going on, the joint passes half a turn from the new pose: the change
	// of the difference is taken the short way, on the side it was.
	in := anim.Inertia{Joints: []anim.Trail{{
		Before: lone(mgl32.Vec3{}, turned(math.Pi-.2, z), 1)[0],
		Last:   lone(mgl32.Vec3{}, turned(math.Pi-.05, z), 1)[0],
		Offset: anim.Shift{Turn: mgl32.Vec3{0, 0, float32(math.Sin((math.Pi - .05) / 2))}},
	}}}
	p := lone(mgl32.Vec3{}, mgl32.QuatIdent(), 1)
	in.Apply(p, 2, 10, nil)
	if r := in.Joints[0].Rate.Turn[2]; !(mgl32.Abs(r) < .01) {
		t.Fatalf("rate %v", r)
	}
	sound(t, p)
	// A difference that would ease past half a turn stays there.
	in.Joints[0].Offset.Turn, in.Joints[0].Rate.Turn = mgl32.Vec3{0, 0, .99}, mgl32.Vec3{0, 0, .2}
	p = lone(mgl32.Vec3{}, mgl32.QuatIdent(), 1)
	in.Apply(p, 3, 12, nil)
	sound(t, p)
	if !sameTurn(p[0].Rotation, turned(math.Pi, z), 1e-6) {
		t.Fatal(p[0].Rotation)
	}
}
