package anim_test

import (
	"math"
	"math/rand/v2"
	"slices"
	"testing"

	"github.com/go-gl/mathgl/mgl32"

	"github.com/trogonengine/trogon/actors/animation"
)

// terrain is ground given by its height, without end.
type terrain func(x, z float32) float32

func (h terrain) normal(x, z float32) mgl32.Vec3 {
	const d = 1e-2
	return mgl32.Vec3{(h(x-d, z) - h(x+d, z)) / (2 * d), 1, (h(x, z-d) - h(x, z+d)) / (2 * d)}.Normalize()
}

func (h terrain) cast(from mgl32.Vec3, reach float32) (point, normal mgl32.Vec3, ok bool) {
	y := h(from[0], from[2])
	return mgl32.Vec3{from[0], y, from[2]}, h.normal(from[0], from[2]), y <= from[1] && y >= from[1]-reach
}

func slope(x, z float32) terrain { return func(px, pz float32) float32 { return x*px + z*pz } }

func footing() *anim.Footing {
	right := anim.Limb{Upper: rightHip, Mid: rightKnee, End: rightAnkle, Pole: ahead}
	return &anim.Footing{HalfLife: 3, At: anim.Still(), FootPlacement: anim.FootPlacement{Pelvis: pelvis, MaxDrop: .6, MaxRise: .6, MaxTilt: .8,
		Feet: []anim.Foot{{Limb: leg, Weight: 1}, {Limb: right, Weight: 1}}}}
}

// walker walks the way it faces, its origin on the ground.
type walker struct {
	r     *anim.Rig
	g     *anim.Graph
	state anim.GraphState
	f     *anim.Footing
	on    terrain
	flat  anim.Pose // without the ground
	p     anim.Pose
}

func newWalker(tb testing.TB, on terrain, heading float32) *walker {
	r := human(tb)
	w := &walker{r: r, f: checked(tb, r, footing()), on: on, flat: r.NewPose(), p: r.NewPose(),
		g: compile(tb, anim.GraphSpec{States: []anim.State{{Name: "walk", Clip: "walk"}}, Entry: "walk", Root: anim.Root{Joint: pelvis, Mode: anim.RootPlanar}}, r)}
	w.state = w.g.Start()
	w.f.At.Rotation = turned(heading, mgl32.Vec3{0, 1, 0})
	return w
}

func (w *walker) tick() {
	w.f.At = w.f.At.Then(w.g.Advance(&w.state, uint32(anim.One), nil))
	w.f.At.Translation[1] = w.on(w.f.At.Translation[0], w.f.At.Translation[2])
	w.f.Probe(w.on.cast)
	w.pose()
}

func (w *walker) pose() {
	l := anim.Layer{Graph: w.g, State: &w.state, Weight: 1}
	w.r.BindPose(w.flat)
	l.Apply(w.flat)
	copy(w.p, w.flat)
	w.f.Apply(w.r, w.p)
}

func (w *walker) at(p anim.Pose, joint int) mgl32.Vec3 {
	return w.f.At.Translation.Add(w.f.At.Rotation.Rotate(w.r.Global(p, joint).Position))
}

// On a slope each sole keeps the height over the ground that it has in the
// clip, and lies along it, from the first tick and whatever the heading.
func TestFootingWalksSlopes(t *testing.T) {
	for _, on := range []terrain{slope(0, 0), slope(.35, 0), slope(-.2, .25)} {
		for _, heading := range []float32{0, 1, 2, 3, 4, 5} {
			w := newWalker(t, on, heading)
			for tick := range 200 {
				w.tick()
				sound(t, w.p)
				for _, ankle := range []int{leftAnkle, rightAnkle} {
					at, flat := w.at(w.p, ankle), w.r.Global(w.flat, ankle)
					n := on.normal(at[0], at[2])
					over := (at[1] - on(at[0], at[2])) * n[1]
					if !near(over, flat.Position[1], 2e-3) {
						t.Fatalf("heading %v tick %d: ankle %d is %v over the slope, %v in the clip", heading, tick, ankle, over, flat.Position[1])
					}
					sole := w.f.At.Rotation.Rotate(w.r.Global(w.p, ankle).Rotation.Mul(flat.Rotation.Conjugate()).Rotate(mgl32.Vec3{0, 1, 0}))
					if !sameVec(sole, n, 2e-3) {
						t.Fatalf("heading %v tick %d: sole %d faces %v on %v", heading, tick, ankle, sole, n)
					}
				}
			}
		}
	}
}

// Up and down stairs the body jumps by a whole step in a tick. The feet and
// the pelvis do not, and a character that stops ends with its feet on them.
func TestFootingTakesSteps(t *testing.T) {
	const rise = .18
	stairs := terrain(func(_, z float32) float32 { return rise * float32(math.Floor(float64(z)/.3)) })
	for _, heading := range []float32{0, math.Pi} {
		w := newWalker(t, stairs, heading)
		w.tick()
		was, sim, jumped := [3]mgl32.Vec3{}, w.f.At, float32(0)
		for tick := range 300 {
			if w.tick(); tick > 0 {
				for i, joint := range []int{pelvis, leftAnkle, rightAnkle} {
					if rose := mgl32.Abs(w.at(w.p, joint)[1] - was[i][1]); rose > .075 {
						t.Fatalf("heading %v tick %d: joint %d moves %v in a tick", heading, tick, joint, rose)
					}
				}
			}
			jumped = max(jumped, mgl32.Abs(w.f.At.Translation[1]-sim.Translation[1]))
			was, sim = [3]mgl32.Vec3{w.at(w.p, pelvis), w.at(w.p, leftAnkle), w.at(w.p, rightAnkle)}, w.f.At
		}
		if jumped < rise/2 {
			t.Fatal("no step was taken")
		}
		for range 60 {
			w.f.Probe(stairs.cast)
			w.pose()
		}
		if w.f.At != sim {
			t.Fatal("the character was moved")
		}
		for i, ankle := range []int{leftAnkle, rightAnkle} {
			at := w.at(w.p, ankle)
			if over := at[1] - stairs(at[0], at[2]); !near(over, w.r.Global(w.flat, ankle).Position[1], 2e-3) || w.f.Steps[i].Weight != 1 {
				t.Fatalf("heading %v: ankle %d ends %v over its step", heading, ankle, over)
			}
		}
	}
}

func TestFootingLetsGo(t *testing.T) {
	w := newWalker(t, slope(0, .3), 0)
	w.f.Airborne = true
	if w.tick(); !slices.Equal(w.p, w.flat) {
		t.Fatal("starts in the air and holds on")
	}
	w.f.Airborne = false
	for i := range 3 {
		if w.tick(); !near(w.f.Steps[0].Weight, 1-float32(math.Exp2(-float64(i+1)/3)), 1e-6) {
			t.Fatal("weight", w.f.Steps[0].Weight)
		}
	}
	for range 60 {
		w.tick()
	}
	if slices.Equal(w.p, w.flat) {
		t.Fatal("ignored the slope")
	}
	nan := float32(math.NaN())
	none := func(mgl32.Vec3, float32) (p, n mgl32.Vec3, ok bool) { return }
	for name, c := range map[string]struct {
		airborne bool
		cast     anim.Cast
	}{
		"airborne": {true, w.on.cast},
		"nothing":  {false, none},
		"a wall":   {false, func(f mgl32.Vec3, _ float32) (p, n mgl32.Vec3, ok bool) { return f, mgl32.Vec3{1, 0, 0}, true }},
		"no point": {false, func(mgl32.Vec3, float32) (p, n mgl32.Vec3, ok bool) {
			return mgl32.Vec3{0, nan, 0}, mgl32.Vec3{0, 1, 0}, true
		}},
		"no normal": {false, func(f mgl32.Vec3, _ float32) (p, n mgl32.Vec3, ok bool) {
			return f, mgl32.Vec3{nan, 1, 0}, true
		}},
	} {
		f := *w.f
		f.Steps, f.Airborne = slices.Clone(f.Steps), c.airborne
		over := &walker{r: w.r, g: w.g, state: w.state, f: &f, flat: w.r.NewPose(), p: w.r.NewPose()}
		for range 60 {
			f.Probe(c.cast)
			over.pose()
			sound(t, over.p)
		}
		if !slices.Equal(over.p, over.flat) {
			t.Errorf("%s: the feet still hold on", name)
		}
	}
}

// Far away ground is not a step to walk: the feet are on it at once.
func TestFootingTeleports(t *testing.T) {
	on := terrain(func(x, _ float32) float32 {
		if x > 50 {
			return 20 + .2*(x-100)
		}
		return 0
	})
	w := newWalker(t, on, 0)
	for range 60 {
		w.tick()
	}
	w.f.At.Translation[0] = 100
	w.tick()
	for i := range w.f.Steps {
		if s := w.f.Steps[i]; s.Offset != 0 || s.Tilt != s.Normal {
			t.Fatalf("foot %d is under way: %+v", i, s)
		}
	}
}

// Steps is the whole memory: a copy goes on like the original.
func TestFootingReplays(t *testing.T) {
	bumps := terrain(func(x, z float32) float32 { return .2 * float32(math.Sin(float64(x)*2)*math.Cos(float64(z)*3)) })
	a := newWalker(t, bumps, 1)
	for range 77 {
		a.tick()
	}
	b := newWalker(t, bumps, 0)
	b.state, b.f.At, b.f.Steps = a.state, a.f.At, slices.Clone(a.f.Steps)
	checked(t, b.r, b.f)
	for tick := range 100 {
		a.tick()
		b.tick()
		if !slices.Equal(a.p, b.p) || !slices.Equal(a.f.Steps, b.f.Steps) {
			t.Fatal("differs after", tick)
		}
	}
	// Posing a tick again changes nothing.
	was := slices.Clone(a.p)
	if a.pose(); !slices.Equal(was, a.p) {
		t.Fatal("a second pose differs")
	}
	if n := testing.AllocsPerRun(100, a.tick); n != 0 {
		t.Fatal("allocates", n)
	}
}

func TestFootingRefuses(t *testing.T) {
	r := human(t)
	nan := float32(math.NaN())
	for i, edit := range []func(*anim.Footing){
		func(f *anim.Footing) { f.HalfLife = -1 },
		func(f *anim.Footing) { f.HalfLife = nan },
		func(f *anim.Footing) { f.Steps = make([]anim.Step, 1) },
		func(f *anim.Footing) { f.Steps = []anim.Step{{}, {Weight: 2}} },
		func(f *anim.Footing) { f.Steps = []anim.Step{{}, {Offset: nan}} },
		func(f *anim.Footing) { f.Pelvis = 99 },
	} {
		f := footing()
		if edit(f); f.Validate(r) == nil {
			t.Errorf("accepted %d: %+v", i, f)
		}
	}
	// Without a probe it does nothing.
	p := r.NewPose()
	if footing().Apply(r, p); !slices.Equal(p, r.NewPose()) {
		t.Error("moved without ground")
	}
}

func FuzzFooting(f *testing.F) {
	f.Add(uint64(1), float32(0), float32(1), float32(0), float32(3))
	f.Add(uint64(2), float32(1e38), float32(1e-30), float32(math.Inf(1)), float32(0))
	r := human(f)
	f.Fuzz(func(t *testing.T, seed uint64, x, y, z, half float32) {
		rng := rand.New(rand.NewPCG(seed, 5))
		g := footing()
		if g.HalfLife = half; g.Validate(r) != nil {
			return
		}
		for range 5 {
			g.At.Translation = mgl32.Vec3{float32(rng.NormFloat64()) * x, float32(rng.NormFloat64()) * y, z}
			g.Probe(func(from mgl32.Vec3, _ float32) (p, n mgl32.Vec3, ok bool) {
				return mgl32.Vec3{from[0], y * rng.Float32(), from[2]}, mgl32.Vec3{x, y, z}, true
			})
			p := randomPose(r, rng)
			g.Apply(r, p)
			sound(t, p)
		}
	})
}

func BenchmarkFooting(b *testing.B) {
	w := newWalker(b, slope(.1, .2), 0)
	for b.Loop() {
		w.tick()
	}
}
