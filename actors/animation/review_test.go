package anim_test

import (
	"math"
	"math/rand/v2"
	"slices"
	"strings"
	"testing"

	"github.com/go-gl/mathgl/mgl32"

	"github.com/trogonengine/trogon/actors/animation"
)

func when(param string) []anim.Condition { return []anim.Condition{{Param: param, Op: anim.Set}} }

func faster(v float32) []anim.Condition {
	return []anim.Condition{{Param: "v", Op: anim.Above, Value: v}}
}

// triggered declares a trigger per name.
func triggered(names ...string) (out []anim.Parameter) {
	for _, n := range names {
		out = append(out, anim.Parameter{Name: n, Kind: anim.TriggerParam})
	}
	return out
}

func fire(g *anim.Graph, s *anim.GraphState, name string) { s.Fire(must(g.Trigger(name))) }

// A synced state continues the stride of the state it leaves, which under the
// source rule is not the one fading in.
func TestSyncFollowsTheSource(t *testing.T) {
	g := compile(t, anim.GraphSpec{
		Parameters: triggered("jump", "run"),
		States:     []anim.State{{Name: "walk", Clip: "walk"}, {Name: "jump", Clip: "jump"}, {Name: "run", Clip: "run"}},
		Transitions: []anim.Transition{
			{From: "walk", To: "jump", Fade: 20, Interrupt: anim.InterruptSource, When: when("jump")},
			{From: "walk", To: "run", Fade: 6, Sync: true, When: when("run")},
		},
		Entry: "walk",
	}, human(t))
	s := g.Start()
	run(g, &s, 10)
	fire(g, &s, "jump")
	run(g, &s, 12)
	fire(g, &s, "run")
	ids, _ := run(g, &s, 1)
	top := s.Heads[s.Playing-1]
	if got, want := float64(top.Time)/float64(top.Length), 22./40+1./24; g.Current(&s) != "run" || math.Abs(got-want) > 1e-6 || ids != nil {
		t.Fatalf("%s at phase %v, want %v, markers %v", g.Current(&s), got, want, ids)
	}
}

func sources() anim.GraphSpec {
	src := anim.InterruptSource
	return anim.GraphSpec{
		Parameters: triggered("b", "c", "d", "x", "y"),
		States:     []anim.State{{Name: "a", Clip: "idle"}, {Name: "b", Clip: "walk"}, {Name: "c", Clip: "run"}, {Name: "d", Clip: "wave"}, {Name: "x", Clip: "strafe"}, {Name: "y", Clip: "jump"}},
		Transitions: []anim.Transition{
			{From: "a", To: "b", Fade: 10, Interrupt: src, When: when("b")},
			{From: "a", To: "c", Fade: 20, Interrupt: src, When: when("c")},
			{From: "a", To: "d", Fade: 20, Interrupt: src, When: when("d")},
			{From: "b", To: "x", Fade: 10, When: when("x")},
			{From: "c", To: "y", Fade: 10, When: when("y")},
		},
		Entry: "a",
	}
}

func TestSourceRuleRemembersTheSource(t *testing.T) {
	g := compile(t, sources(), human(t))
	enter := func() anim.GraphState {
		s := g.Start()
		run(g, &s, 1)
		for _, p := range []string{"b", "c"} {
			fire(g, &s, p)
			run(g, &s, 2)
		}
		if g.Current(&s) != "c" || s.Playing != 3 {
			t.Fatal(s)
		}
		return s
	}
	for p, want := range map[string]string{"d": "d", "x": "c", "y": "c"} {
		s := enter()
		fire(g, &s, p)
		if run(g, &s, 1); g.Current(&s) != want {
			t.Errorf("%s leads to %q, want %q", p, g.Current(&s), want)
		}
	}
	// Once b has faded in fully, a is gone and c decides for itself.
	for p, want := range map[string]string{"d": "c", "x": "c", "y": "y"} {
		s := enter()
		if run(g, &s, 8); s.Playing != 2 {
			t.Fatal(s)
		}
		fire(g, &s, p)
		if run(g, &s, 1); g.Current(&s) != want {
			t.Errorf("without a, %s leads to %q, want %q", p, g.Current(&s), want)
		}
	}
}

// Fades that pile up past the limit and end in any order keep every head's
// source straight. Check compares it with the transition's.
func TestSourcesSurviveDroppedHeads(t *testing.T) {
	spec := sources()
	names := []string{"a", "b", "c", "d", "x", "y"}
	spec.Transitions = nil
	for i, from := range names {
		for k := 1; k < 4; k++ {
			to := names[(i+k)%len(names)]
			spec.Transitions = append(spec.Transitions, anim.Transition{From: from, To: to, Fade: uint16(3 + 5*k), Interrupt: anim.InterruptSource, When: when([]string{"b", "c", "d"}[k-1])})
		}
	}
	g := compile(t, spec, human(t))
	s := g.Start()
	rng := rand.New(rand.NewPCG(24, 25))
	full, gone, deep := 0, 0, 0
	for tick := range 5000 {
		before := s
		if rng.IntN(3) == 0 {
			fire(g, &s, []string{"b", "c", "d"}[rng.IntN(3)])
		}
		run(g, &s, 1)
		if err := g.Check(&s); err != nil {
			t.Fatal(tick, err, before, s)
		}
		for i, h := range s.Heads[:s.Playing] {
			switch {
			case i > 0 && h.From == 0:
				gone++
			case i > 0 && int(h.From) < i:
				deep++
			}
		}
		if s.Playing == 4 && before.Playing == 4 && s.Heads[3].State != before.Heads[3].State {
			full++
		}
	}
	if full == 0 || gone == 0 || deep == 0 {
		t.Fatal("cases not reached", full, gone, deep)
	}
}

func TestAnyStateSparesItsSource(t *testing.T) {
	g := compile(t, anim.GraphSpec{
		Parameters: append(triggered("jump"), anim.Parameter{Name: "calm", Kind: anim.BoolParam, Value: 1}),
		States:     []anim.State{{Name: "idle", Clip: "idle"}, {Name: "jump", Clip: "jump"}},
		Transitions: []anim.Transition{
			{To: "idle", Exit: 8, Fade: 4, When: when("calm")},
			{From: "idle", To: "jump", Fade: 6, Interrupt: anim.InterruptSource, When: when("jump")},
		},
		Entry: "idle",
	}, human(t))
	s := g.Start()
	run(g, &s, 20)
	fire(g, &s, "jump")
	for tick := range 8 {
		if run(g, &s, 1); g.Current(&s) != "jump" {
			t.Fatalf("jump cancelled after %d ticks", tick)
		}
	}
	if run(g, &s, 1); g.Current(&s) != "idle" {
		t.Fatal("any-state transition never left the jump")
	}
}

func TestConflictsOnlyWhenCertain(t *testing.T) {
	r := human(t)
	states := []anim.State{{Name: "s", Clip: "idle"}, {Name: "t", Clip: "walk"}, {Name: "u", Clip: "run"}}
	params := append(triggered("hit"), anim.Parameter{Name: "v", Kind: anim.FloatParam})

	g := compile(t, anim.GraphSpec{Parameters: params, States: states, Entry: "s", Transitions: []anim.Transition{
		{To: "t", When: when("hit")}, {To: "u", When: when("hit")}, {From: "u", To: "s", When: faster(9)},
	}}, r)
	s := g.Start()
	run(g, &s, 1)
	for _, want := range []string{"t", "u", "t"} {
		fire(g, &s, "hit")
		if run(g, &s, 1); g.Current(&s) != want {
			t.Fatalf("in %q, want %q", g.Current(&s), want)
		}
	}

	spec := anim.GraphSpec{Parameters: params, States: states, Entry: "s", Transitions: []anim.Transition{
		{From: "s", To: "t", Fade: 9, Interrupt: anim.InterruptSource, When: when("hit")},
		{From: "s", To: "t", When: faster(1)},
		{From: "s", To: "u", When: faster(1)},
	}}
	g = compile(t, spec, r)
	s = g.Start()
	run(g, &s, 1)
	fire(g, &s, "hit")
	run(g, &s, 1)
	s.SetFloat(must(g.Float("v")), 2)
	if run(g, &s, 1); g.Current(&s) != "u" {
		t.Fatal(g.Current(&s))
	}

	for _, c := range []struct {
		want string
		list []anim.Transition
	}{
		// A cut has no fade during which its source could act.
		{`state "s": transition to "u" can never fire`, []anim.Transition{
			{From: "s", To: "t", Fade: 1, Interrupt: anim.InterruptSource, When: when("hit")}, {From: "s", To: "t", When: faster(1)}, {From: "s", To: "u", When: faster(1)},
		}},
		{`any-state transition to "u" can never fire`, []anim.Transition{
			{From: "s", To: "t", When: faster(1)}, {To: "u", When: when("hit")}, {To: "u", When: append(when("hit"), faster(1)...)},
		}},
		{`state "t": transition to "u" can never fire`, []anim.Transition{
			{From: "s", To: "t", When: faster(1)}, {To: "s", When: when("hit")}, {From: "t", To: "s", When: faster(3)}, {From: "t", To: "u", When: faster(4)},
		}},
	} {
		spec.Transitions = c.list
		if _, err := spec.Compile(r); err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("got %v, want %s", err, c.want)
		}
	}
}

func silence(t *testing.T) (*anim.Graph, anim.GraphState) {
	g := compile(t, anim.GraphSpec{
		Parameters: []anim.Parameter{{Name: "v", Kind: anim.FloatParam}},
		Spaces:     []anim.BlendSpace{{Name: "line", X: "v", Points: []anim.BlendPoint{{Clip: "strafe", X: -1}, {Clip: "idle"}, {Clip: "walk", X: 1}}}},
		States:     []anim.State{{Name: "move", Space: "line"}},
		Entry:      "move",
	}, human(t))
	return g, g.Start()
}

func TestMarkersSurviveSilence(t *testing.T) {
	type leg struct {
		v     float32
		ticks int
	}
	for _, c := range []struct {
		name string
		legs []leg
		want []uint16
	}{
		{"strafe, idle, walk", []leg{{-1, 4}, {0, 1}, {1, 6}}, []uint16{1}},
		{"walk, idle, strafe", []leg{{1, 5}, {0, 1}, {-1, 6}}, []uint16{1}},
		{"walk, mostly idle, strafe", []leg{{1, 5}, {-.3, 1}, {-1, 6}}, []uint16{1}},
		{"mostly idle in between", []leg{{-1, 4}, {.3, 1}, {1, 6}}, []uint16{1}},
		{"half a cycle of idle", []leg{{1, 4}, {0, 30}, {1, 10}}, []uint16{2}},
		{"idle over the seam", []leg{{1, 30}, {0, 18}, {1, 10}}, []uint16{1, 2, 1}},
	} {
		g, s := silence(t)
		var ids []uint16
		for _, l := range c.legs {
			s.SetFloat(0, l.v)
			more, _ := run(g, &s, l.ticks)
			ids = append(ids, more...)
			if err := g.Check(&s); err != nil {
				t.Fatal(err)
			}
		}
		if !slices.Equal(ids, c.want) {
			t.Errorf("%s: markers %v, want %v", c.name, ids, c.want)
		}
	}
	// Never twice in a cycle, however the weights wander.
	rng := rand.New(rand.NewPCG(14, 15))
	g, s := silence(t)
	heard, last := map[uint16]bool{}, float64(0)
	for tick := range 20000 {
		s.SetFloat(0, rng.Float32()*3-1.5)
		var ids []uint16
		g.Advance(&s, rate, func(id uint16) { ids = append(ids, id) })
		phase := float64(s.Heads[0].Time) / float64(s.Heads[0].Length)
		if phase < last {
			clear(heard)
		}
		last = phase
		for _, id := range ids {
			if heard[id] {
				t.Fatalf("tick %d: marker %d twice in a cycle", tick, id)
			}
			heard[id] = true
		}
	}
}

func TestSyncOntoMarker(t *testing.T) {
	build := func(idle, wave []anim.Marker) (*anim.Graph, anim.GraphState) {
		r := human(t)
		r.Clips[0].Events, r.Clips[4].Events = idle, wave
		g := compile(t, anim.GraphSpec{
			Parameters:  triggered("wave"),
			States:      []anim.State{{Name: "idle", Clip: "idle"}, {Name: "wave", Clip: "wave"}},
			Transitions: []anim.Transition{{From: "idle", To: "wave", Sync: true, When: when("wave")}},
			Entry:       "idle",
		}, r)
		return g, g.Start()
	}
	for _, c := range []struct {
		idle, wave []anim.Marker
		after      int
		want       []uint16
	}{
		{nil, []anim.Marker{{Tick: 0, ID: 5}}, 59, []uint16{5}},
		{nil, []anim.Marker{{Tick: 0, ID: 5}}, 60, []uint16{5}},
		{nil, []anim.Marker{{Tick: 0, ID: 5}}, 61, nil},
		{nil, []anim.Marker{{Tick: 15, ID: 5}}, 29, []uint16{5}},
		{nil, []anim.Marker{{Tick: 15, ID: 5}}, 30, []uint16{5}},
		{nil, []anim.Marker{{Tick: 15, ID: 5}}, 31, nil},
		// The old state already sounded this one at the same moment.
		{[]anim.Marker{{Tick: 0, ID: 5}}, []anim.Marker{{Tick: 0, ID: 5}, {Tick: 20, ID: 6}}, 60, nil},
	} {
		g, s := build(c.idle, c.wave)
		run(g, &s, c.after)
		fire(g, &s, "wave")
		if ids, _ := run(g, &s, 1); !slices.Equal(ids, c.want) {
			t.Errorf("after %d ticks onto %v: markers %v, want %v", c.after, c.wave, ids, c.want)
		}
	}
}

func TestFootWeightsAreContinuous(t *testing.T) {
	r := human(t)
	right := anim.Limb{Upper: rightHip, Mid: rightKnee, End: rightAnkle, Pole: ahead, Soft: .05}
	left := leg
	left.Soft = .05
	place := func(p anim.Pose, lw, rw float32) anim.Pose {
		p = slices.Clone(p)
		anim.FootPlacement{Pelvis: pelvis, MaxDrop: 1, MaxRise: 1, MaxTilt: 1, Feet: []anim.Foot{
			{Limb: left, Height: -.2, Normal: mgl32.Vec3{.3, 1, 0}, Weight: lw}, {Limb: right, Normal: mgl32.Vec3{0, 1, .2}, Weight: rw},
		}}.Apply(r, p)
		sound(t, p)
		return p
	}
	// The case from review: the right foot stays on the ground at any weight.
	stand := r.NewPose()
	stand[rightKnee].Rotation, stand[rightHip].Rotation = turned(.6, mgl32.Vec3{1, 0, 0}), turned(-.3, mgl32.Vec3{1, 0, 0})
	for _, lw := range []float32{.5, 1} {
		want := r.Global(stand, rightAnkle)
		got := r.Global(place(stand, lw, 0), rightAnkle)
		if !sameVec(got.Position, want.Position, 2e-3) || !sameTurn(got.Rotation, want.Rotation, 1e-5) {
			t.Fatalf("left weight %v moves the right ankle from %v to %v", lw, want, got)
		}
	}
	rng := rand.New(rand.NewPCG(16, 17))
	for trial := range 500 {
		p := r.NewPose()
		for _, l := range []anim.Limb{left, right} {
			p[l.Upper].Rotation = turned(rng.Float32()-.5, mgl32.Vec3{1, 0, 0}).Mul(turned(rng.Float32()-.5, mgl32.Vec3{0, 0, 1}))
			p[l.Mid].Rotation = turned(.1+rng.Float32(), mgl32.Vec3{1, 0, 0}).Mul(turned(rng.Float32()*.4-.2, mgl32.Vec3{0, 0, 1}))
		}
		for _, c := range [][4]float32{{1, 1e-6, 1, 0}, {.4, 1e-6, .4, 0}, {1e-6, 1, 0, 1}, {1e-6, 0, 0, 0}, {1e-6, 1e-6, 0, 0}, {0, 1e-6, 0, 0}} {
			a, b := place(p, c[0], c[1]), place(p, c[2], c[3])
			for j := range p {
				x, y := r.Global(a, j), r.Global(b, j)
				if !sameVec(x.Position, y.Position, 3e-3) || !sameTurn(x.Rotation, y.Rotation, .02) {
					t.Fatalf("trial %d, weights %v: joint %d goes from %v to %v", trial, c, j, x, y)
				}
			}
		}
		// And no step anywhere on the way up.
		prev := place(p, .7, 0)
		for i := 1; i <= 50; i++ {
			next := place(p, .7, float32(i)/50)
			for j := range p {
				if x, y := r.Global(prev, j), r.Global(next, j); !sameVec(x.Position, y.Position, .03) || !sameTurn(x.Rotation, y.Rotation, .15) {
					t.Fatalf("trial %d, step %d: joint %d goes from %v to %v", trial, i, j, x, y)
				}
			}
			prev = next
		}
	}
}

func TestPartialReachKeepsTheEndRotation(t *testing.T) {
	r := human(t)
	rng := rand.New(rand.NewPCG(18, 19))
	for trial := range 500 {
		p, target := r.NewPose(), mgl32.Vec3{.3, 1.6, .2}
		if trial > 0 {
			p, target = randomPose(r, rng), mgl32.Vec3{rng.Float32() - .3, rng.Float32() + .8, rng.Float32() - .5}
		}
		want := r.Global(p, leftHand).Rotation
		for _, w := range []float32{.01, .5, .9, 1} {
			q := slices.Clone(p)
			anim.TwoBone{Limb: arm, Target: target, Weight: w}.Apply(r, q)
			if got := r.Global(q, leftHand).Rotation; !sameTurn(got, want, 1e-4) {
				t.Fatalf("trial %d: weight %v turns the hand by %v", trial, w, angle(got.Mul(want.Conjugate())))
			}
		}
	}
}

func TestFeetMustNotShareJoints(t *testing.T) {
	r := human(t)
	// Pelvis to knee to ankle is a valid limb, but not a leg of its own.
	whole := anim.Limb{Upper: pelvis, Mid: leftKnee, End: leftAnkle, Pole: ahead}
	if err := whole.Validate(r); err != nil {
		t.Fatal(err)
	}
	for _, feet := range [][]anim.Foot{{{Limb: whole, Weight: 1}}, {{Limb: leg, Weight: 1}, {Limb: leg, Weight: 1}}} {
		f := anim.FootPlacement{Pelvis: pelvis, MaxDrop: 1, MaxRise: 1, MaxTilt: 1, Feet: feet}
		if f.Validate(r) == nil {
			t.Errorf("accepted %+v", feet)
		}
	}
	// The spine as pelvis parent of both hips would also move both feet.
	for i := range r.Joints {
		if i == leftHip || i == rightHip {
			r.Joints[i].Parent = spine
		}
	}
	shared := func(end, mid int) anim.Foot {
		return anim.Foot{Limb: anim.Limb{Upper: spine, Mid: mid, End: end, Pole: ahead}, Weight: 1}
	}
	if (anim.FootPlacement{Pelvis: pelvis, MaxDrop: 1, MaxRise: 1, MaxTilt: 1, Feet: []anim.Foot{shared(leftAnkle, leftKnee), shared(rightAnkle, rightKnee)}}).Validate(r) == nil {
		t.Error("accepted two feet that hang from one thigh")
	}
}

func rebuild(s *anim.Space, points []anim.BlendPoint, x, y float32) (gx, gy float64) {
	for _, w := range s.Weights(x, y) {
		p := points[w.Clip]
		gx += float64(w.Weight) / float64(anim.One) * float64(p.X)
		gy += float64(w.Weight) / float64(anim.One) * float64(p.Y)
	}
	return gx, gy
}

// numbered gives every point a clip of its own, so weights name points.
func numbered(points [][2]float32) (*anim.Rig, anim.BlendSpace) {
	r := &anim.Rig{Joints: []anim.Joint{{Parent: -1, Bind: anim.Identity()}}}
	space := anim.BlendSpace{Name: "cloud", X: "x", Y: "y"}
	for i, p := range points {
		name := string(rune('A' + i))
		r.Clips = append(r.Clips, anim.Clip{Name: name, Duration: 10, Loop: true})
		r.Tracks = append(r.Tracks, make([]anim.Track, 1))
		space.Points = append(space.Points, anim.BlendPoint{Clip: name, X: p[0], Y: p[1]})
	}
	return r, space
}

func TestBlendSpaceHasNoHoles(t *testing.T) {
	r, space := numbered([][2]float32{{.7496, 1.0001}, {-.0004, .0003}, {.2483, .4976}, {.2503, .5005}, {.0126, .5130}})
	s := must(space.Compile(r))
	if x, y := rebuild(s, space.Points, .4285, .5721); math.Hypot(x-.4285, y-.5721) > 1e-4 {
		t.Fatalf("query .4285, .5721 blends to %v, %v", x, y)
	}
	// Tight clusters and near lines, queried inside the hull.
	rng := rand.New(rand.NewPCG(20, 21))
	compiled := 0
	for trial := range 4000 {
		points := make([][2]float32, 4+rng.IntN(9))
		for i := range points {
			points[i] = [2]float32{rng.Float32(), rng.Float32()}
			if i > 1 && rng.IntN(2) == 0 { // hug the line between two others
				a, b, f := points[rng.IntN(i)], points[rng.IntN(i)], rng.Float32()
				for k := range 2 {
					points[i][k] = a[k] + (b[k]-a[k])*f + (rng.Float32()-.5)*.004
				}
			}
		}
		r, space := numbered(points)
		s, err := space.Compile(r)
		if err != nil {
			continue
		}
		compiled++
		for range 100 {
			var x, y, total float64
			for _, p := range points {
				w := rng.ExpFloat64()
				w *= w
				x, y, total = x+w*float64(p[0]), y+w*float64(p[1]), total+w
			}
			x, y = x/total, y/total
			if gx, gy := rebuild(s, space.Points, float32(x), float32(y)); math.Hypot(gx-x, gy-y) > 1e-4 {
				t.Fatalf("trial %d, points %v: query %v, %v blends to %v, %v", trial, points, x, y, gx, gy)
			}
		}
	}
	if compiled < 2000 {
		t.Fatalf("only %d layouts compiled", compiled)
	}
}

// Rows of points that are straight up to rounding blend between neighbours,
// not across to the far end of the row.
func TestBlendSpaceRoundedLines(t *testing.T) {
	var points [][2]float32
	for i := range 4 {
		points = append(points, [2]float32{float32(i) / 3, float32(i) / 3 * .7}, [2]float32{float32(i)/3 + .05, float32(i)/3*.7 - .8}, [2]float32{float32(i)/3 - .05, float32(i)/3*.7 + .8})
	}
	r, space := numbered(points)
	s := must(space.Compile(r))
	for row := range 3 {
		for i := range 3 {
			a, b := points[3*i+row], points[3*i+3+row]
			for k := range 11 {
				f := float32(k) / 10
				for _, w := range s.Weights(a[0]+(b[0]-a[0])*f, a[1]+(b[1]-a[1])*f) {
					if n := int(w.Clip); w.Weight > 700 && n != 3*i+row && n != 3*i+3+row {
						t.Fatalf("row %d, %v from %d to %d: point %d weighs %v", row, f, 3*i+row, 3*i+3+row, n, float64(w.Weight)/65536)
					}
				}
			}
		}
	}
}

func TestLayerWeightStopsAtOne(t *testing.T) {
	c := crowd(t, 1)[0]
	c.Solvers = nil
	for _, ref := range []anim.Pose{nil, c.Rig.NewPose()} {
		c.Layers[1].Reference, c.Layers[1].Mask = ref, c.Rig.Branch(leftShoulder, .5)
		c.Layers[1].Weight = 1
		c.Evaluate()
		want := slices.Clone(c.Pose)
		c.Layers[1].Weight = 2
		if c.Evaluate(); !slices.Equal(c.Pose, want) {
			t.Fatal("weight 2 overrules the mask")
		}
	}
}

func TestLookAtNearTargets(t *testing.T) {
	r := human(t)
	rng := rand.New(rand.NewPCG(22, 23))
	worst := float32(0)
	for trial := range 3000 {
		p := r.NewPose()
		for _, j := range []int{spine, neck, head} {
			p[j].Rotation = turned(rng.Float32()*.2-.1, mgl32.Vec3{1, 0, 0}).Mul(turned(rng.Float32()*.2-.1, mgl32.Vec3{0, 1, 0}))
		}
		h := r.Global(p, head)
		// A target further down is out of sight once the body leans in.
		yaw, pitch := rng.Float32()*1.6-.8, rng.Float32()*.75-.5
		to := turned(yaw, mgl32.Vec3{0, 1, 0}).Mul(turned(pitch, mgl32.Vec3{1, 0, 0})).Rotate(ahead)
		l := gaze()
		l.MaxYaw, l.MaxPitch = math.Pi, math.Pi/2
		if trial%2 == 0 {
			l.Shares = []float32{2, 2, 3} // leans further
		}
		l.Target = h.Position.Add(to.Mul(.2 + rng.Float32()*.3))
		l.Apply(r, p)
		h = r.Global(p, head)
		off := h.Rotation.Rotate(ahead).Cross(l.Target.Sub(h.Position).Normalize()).Len()
		worst = max(worst, off)
	}
	if worst > 1e-3 {
		t.Fatalf("misses by up to %v rad", worst)
	}
	// A near target that moves smoothly is followed smoothly, also where it
	// cannot be faced.
	l, prev := gaze(), r.NewPose()
	for i := range 2001 {
		a := float64(i) / 2000 * 2 * math.Pi
		l.Target = r.Global(r.NewPose(), head).Position.Add(mgl32.Vec3{.2 * float32(math.Sin(2*a)), .2 * float32(math.Sin(a)), .25})
		p := r.NewPose()
		l.Apply(r, p)
		sound(t, p)
		if i > 0 {
			samePose(t, p, prev, .02)
		}
		prev = p
	}
}

// A leg that is nearly straight, bent a little against its pole, must not
// spin while the weight fades.
func TestFadingFootDoesNotSpin(t *testing.T) {
	r := human(t)
	for _, bent := range []float32{-.3, -.11, -.09, -.01, -1e-3, -1e-5, 0, 1e-5, .01, .3} {
		p := r.NewPose()
		p[leftKnee].Position, p[leftAnkle].Position = mgl32.Vec3{0, -.45, 0}, mgl32.Vec3{0, -.4, 0}
		p[leftKnee].Rotation = turned(bent, mgl32.Vec3{1, 0, 0})
		ankle := r.Global(p, leftAnkle)
		place := func(w float32) anim.Pose {
			q := slices.Clone(p)
			anim.FootPlacement{Pelvis: pelvis, MaxTilt: .6, Feet: []anim.Foot{{Limb: leg, Weight: w}}}.Apply(r, q)
			return q
		}
		full := angle(place(1)[leftHip].Rotation.Mul(p[leftHip].Rotation.Conjugate()))
		for _, w := range []float32{1e-6, 1e-3, .01, .1, .3, .5, .7, .9, .999} {
			q := place(w)
			if got := angle(q[leftHip].Rotation.Mul(p[leftHip].Rotation.Conjugate())); got > full*w+2e-3 {
				t.Errorf("knee %v, weight %v: the hip turns %v, at full weight %v", bent, w, got, full)
			}
			if got := r.Global(q, leftAnkle); !sameVec(got.Position, ankle.Position, 2e-3) {
				t.Errorf("knee %v, weight %v: the ankle goes from %v to %v", bent, w, ankle.Position, got.Position)
			}
		}
	}
}

// Float noise along a row neither rejects a layout nor cuts a point off.
func TestBlendSpaceNoisyRow(t *testing.T) {
	const c = 1. / (1 << 20)
	rng := rand.New(rand.NewPCG(30, 31))
	for trial := range 4000 {
		row := [4]float32{1, 0, 2, 11}
		if trial > 0 {
			for i := range row {
				row[i] = float32(rng.IntN(13))
			}
		}
		r, space := numbered([][2]float32{{0, row[0] * c}, {.333, row[1] * c}, {.667, row[2] * c}, {0, 1}, {1, row[3] * c}})
		s, err := space.Compile(r)
		if err != nil {
			t.Fatalf("row %v: %v", row, err)
		}
		// Just off the row, the point right there has the say.
		for i, x := range []float32{.333, .667} {
			if w := s.Weights(x, .01); !slices.ContainsFunc(w[:], func(w anim.ClipWeight) bool { return int(w.Clip) == i+1 && w.Weight > 60000 }) {
				t.Fatalf("row %v: beside point %d the weights are %v", row, i+1, w)
			}
		}
	}
}

// Weights of a clip that is at several points count together.
func TestRepeatedClipSpeaks(t *testing.T) {
	r := human(t)
	space := anim.BlendSpace{Name: "s", X: "x", Y: "y", Points: []anim.BlendPoint{{Clip: "walk"}, {Clip: "walk", X: 1}, {Clip: "idle", X: .5, Y: 1}}}
	w := must(space.Compile(r)).Weights(.5, .4)
	var total, walk uint32
	for i, c := range w {
		total += c.Weight
		if r.Clips[c.Clip].Name == "walk" && c.Weight > 0 {
			walk = c.Weight
			for _, d := range w[:i] {
				if d.Clip == c.Clip && d.Weight > 0 {
					t.Fatalf("walk is listed twice in %v", w)
				}
			}
		}
	}
	if total != uint32(anim.One) || walk < 39000 {
		t.Fatalf("weights are %v", w)
	}
	g := compile(t, anim.GraphSpec{
		Parameters: []anim.Parameter{{Name: "x", Kind: anim.FloatParam}, {Name: "y", Kind: anim.FloatParam}},
		Spaces:     []anim.BlendSpace{space}, States: []anim.State{{Name: "s", Space: "s"}}, Entry: "s",
	}, r)
	s := g.Start()
	s.SetFloat(must(g.Float("x")), .5)
	s.SetFloat(must(g.Float("y")), .4)
	steps := 0
	for range 150 {
		g.Advance(&s, uint32(anim.One), func(uint16) { steps++ })
	}
	if steps < 4 {
		t.Fatalf("heard %d steps", steps)
	}
}
