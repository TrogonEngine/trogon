package anim_test

import (
	"fmt"
	"math"
	"slices"
	"strings"
	"testing"

	"github.com/go-gl/mathgl/mgl32"

	"github.com/trogonengine/trogon/actors/animation"
	"github.com/trogonengine/trogon/foundation/core/contracts/assets"
	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
)

const (
	smile = iota // rests at .25
	blink
	frown // of another joint
)

func ramp(v ...float32) []anim.Key[float32] {
	var k []anim.Key[float32]
	for i := 0; i < len(v); i += 2 {
		k = append(k, anim.Key[float32]{Tick: v[i], Value: v[i+1]})
	}
	return k
}

// faces has a body with two heads. Its clips: "still" has no morph tracks,
// "grin" raises the smile from 0 to 1 and steps the blink, "pout" holds all.
func faces(tb testing.TB) *anim.Rig {
	tb.Helper()
	j := anim.Joint{Parent: -1, Bind: anim.Identity(), InverseBind: mgl32.Ident4()}
	a, b := j, j
	a.Parent, b.Parent = 0, 0
	r := &anim.Rig{
		Joints: []anim.Joint{j, a, b},
		Clips:  []anim.Clip{{Name: "still", Duration: 10, Loop: true}, {Name: "grin", Duration: 10, Loop: true, Fade: 4}, {Name: "pout", Duration: 20, Loop: true}},
		Tracks: [][]anim.Track{make([]anim.Track, 3), make([]anim.Track, 3), make([]anim.Track, 3)},
		Morphs: []anim.Morph{{Joint: 1, Name: "smile", Weight: .25}, {Joint: 1, Name: "blink"}, {Joint: 2, Name: "smile"}},
		MorphTracks: [][][]anim.Key[float32]{nil,
			{ramp(0, 0, 10, 1), {{Tick: 2, Step: true, Value: 0}, {Tick: 5, Value: 1}}, nil},
			{ramp(0, -.5), ramp(0, .5), ramp(3, 2)}},
	}
	if err := r.Validate(); err != nil {
		tb.Fatal(err)
	}
	return r
}

func wantWeights(t *testing.T, what string, got []float32, want ...float32) {
	t.Helper()
	if !slices.EqualFunc(got, want, func(a, b float32) bool { return mgl32.Abs(a-b) < 1e-6 }) {
		t.Errorf("%s: weights %v, want %v", what, got, want)
	}
}

func playing(tb testing.TB, r *anim.Rig, clip string, ticks int) anim.Layer {
	tb.Helper()
	g := compile(tb, anim.GraphSpec{States: []anim.State{{Name: "s", Clip: clip}}, Entry: "s"}, r)
	s := g.Start()
	for range ticks {
		g.Advance(&s, rate, nil)
	}
	return anim.Layer{Graph: g, State: &s, Weight: 1}
}

func TestClockMorphs(t *testing.T) {
	r := faces(t)
	w := r.NewMorphs()
	wantWeights(t, "new", w, .25, 0, 0)
	var c anim.Clock
	w[smile] = 9
	r.SampleMorphs(w, c)
	wantWeights(t, "before the start", w, .25, 0, 0)
	for range 3 {
		c.Advance(r.Clips, 2, rate, nil)
	}
	r.SampleMorphs(w, c)
	wantWeights(t, "pout", w, -.5, .5, 2)
	c.Advance(r.Clips, 1, rate, nil) // a quarter of the fade, at tick 1 of grin
	r.SampleMorphs(w, c)
	wantWeights(t, "fading", w, -.5*.75+.1*.25, .5*.75, 1.5)
	for range 3 {
		c.Advance(r.Clips, 1, rate, nil)
	}
	r.SampleMorphs(w, c)
	wantWeights(t, "grin", w, .4, 0, 0) // the step holds until tick 5
	c.Advance(r.Clips, 1, rate, nil)
	r.SampleMorphs(w, c)
	wantWeights(t, "stepped", w, .5, 1, 0)

	// A batch does the same beside the pose, and leaves out those without a
	// buffer.
	items := []anim.Instance{{Rig: r, Clock: c, Model: make([]mgl32.Mat4, 3), Morphs: r.NewMorphs(), Visible: true}, {Rig: r, Clock: c, Model: make([]mgl32.Mat4, 3), Visible: true}}
	var b anim.Batch
	b.Sample(workers(t, 2), items)
	wantWeights(t, "batch", items[0].Morphs, .5, 1, 0)
}

// Blend spaces, fades, layers, masks and overrides treat a weight as they do
// a joint.
func TestGraphMorphs(t *testing.T) {
	r := faces(t)
	g := compile(t, anim.GraphSpec{
		Parameters:  []anim.Parameter{{Name: "mood", Kind: anim.FloatParam, Value: .75}, {Name: "go", Kind: anim.TriggerParam}},
		Spaces:      []anim.BlendSpace{{Name: "mood", X: "mood", Points: []anim.BlendPoint{{Clip: "still", X: 0}, {Clip: "pout", X: 1}}}},
		States:      []anim.State{{Name: "mood", Space: "mood"}, {Name: "grin", Clip: "grin"}},
		Transitions: []anim.Transition{{From: "mood", To: "grin", Fade: 4, When: []anim.Condition{{Param: "go", Op: anim.Set}}}},
		Entry:       "mood",
	}, r)
	s := g.Start()
	w := r.NewMorphs()
	w[smile] = 9
	g.Morphs(&s, w)
	wantWeights(t, "before the start", w, .25, 0, 0)
	g.Advance(&s, rate, nil)
	g.Morphs(&s, w)
	mood := []float32{.25*.25 - .5*.75, .5 * .75, 2 * .75}
	wantWeights(t, "blend space", w, mood...)
	s.Fire(must(g.Trigger("go")))
	g.Advance(&s, rate, nil)
	g.Morphs(&s, w)
	wantWeights(t, "fading", w, mood[0]*.75+.1*.25, mood[1]*.75, mood[2]*.75)

	c := anim.Character{Rig: r, Pose: r.NewPose(), Model: make([]mgl32.Mat4, 3), Morphs: r.NewMorphs(), Visible: true}
	evaluate := func() []float32 {
		t.Helper()
		if err := c.Validate(); err != nil {
			t.Fatal(err)
		}
		c.Evaluate()
		return c.Morphs
	}
	wantWeights(t, "no layers", evaluate(), .25, 0, 0)
	grin, pout := playing(t, r, "grin", 6), playing(t, r, "pout", 1)
	c.Layers = []anim.Layer{grin}
	wantWeights(t, "one layer", evaluate(), .6, 1, 0)
	pout.Weight, pout.Mask = .5, r.Branch(1, 1)
	c.Layers = []anim.Layer{grin, pout}
	wantWeights(t, "masked", evaluate(), .6*.5-.5*.5, .75, 0)
	c.Layers[1].Reference, c.Layers[1].Mask = r.NewPose(), nil
	wantWeights(t, "added", evaluate(), .6-.75*.5, 1.25, 1)
	c.Layers[1].Weight = 0
	wantWeights(t, "weight 0", evaluate(), .6, 1, 0)
	c.Layers[1].Weight, c.Layers[1].State = 1, new(anim.GraphState)
	wantWeights(t, "not started", evaluate(), .6, 1, 0)
	c.Overrides = []anim.MorphOverride{{Morph: blink, Weight: .2, Blend: 1}, {Morph: smile, Weight: -1, Blend: .5}, {Morph: frown, Weight: 7}}
	wantWeights(t, "overridden", evaluate(), -.2, .2, 0)
	// Without a buffer the character poses as before.
	c.Morphs, c.Overrides = nil, nil
	evaluate()
}

func TestMorphRigValidation(t *testing.T) {
	nan := float32(math.NaN())
	for want, spoil := range map[string]func(*anim.Rig){
		"morph 1 \"blink\" of joint 3":       func(r *anim.Rig) { r.Morphs[1].Joint = 3 },
		"morph 1 \"blink\" of joint -1":      func(r *anim.Rig) { r.Morphs[1].Joint = -1 },
		"morph 1 \"\"":                       func(r *anim.Rig) { r.Morphs[1].Name = "" },
		"morph 2 \"smile\" of joint 1":       func(r *anim.Rig) { r.Morphs[2].Joint = 1 },
		"weight NaN":                         func(r *anim.Rig) { r.Morphs[0].Weight = nan },
		"tracks for 4 of 3 clips":            func(r *anim.Rig) { r.MorphTracks = append(r.MorphTracks, nil) },
		"clip grin has tracks for 2 of 3":    func(r *anim.Rig) { r.MorphTracks[1] = r.MorphTracks[1][:2] },
		"invalid keys in pout morph \"blink": func(r *anim.Rig) { r.MorphTracks[2][1][0].Value = nan },
		"invalid keys in grin morph \"smile": func(r *anim.Rig) { r.MorphTracks[1][0][1].Tick = 11 },
	} {
		r := faces(t)
		spoil(r)
		if err := r.Validate(); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("want %q: %v", want, err)
		}
	}
	for i, spoil := range []func(*anim.Character){
		func(c *anim.Character) { c.Morphs = c.Morphs[:2] },
		func(c *anim.Character) { c.Morphs = nil },
		func(c *anim.Character) { c.Overrides[0].Morph = 3 },
		func(c *anim.Character) { c.Overrides[0].Morph = -1 },
		func(c *anim.Character) { c.Overrides[0].Weight = nan },
		func(c *anim.Character) { c.Overrides[0].Blend = nan },
		func(c *anim.Character) { c.Overrides[0].Blend = 1.5 },
	} {
		r := faces(t)
		c := anim.Character{Rig: r, Pose: r.NewPose(), Model: make([]mgl32.Mat4, 3), Morphs: r.NewMorphs(), Overrides: make([]anim.MorphOverride, 1)}
		if err := c.Validate(); err != nil {
			t.Fatal(err)
		}
		if spoil(&c); c.Validate() == nil {
			t.Errorf("case %d accepted", i)
		}
	}
	if w := human(t).NewMorphs(); w != nil {
		t.Error("a rig without morphs has weights", w)
	}
}

// A model without a skin brings its targets and their tracks along.
func TestMorphsFromModel(t *testing.T) {
	unit := [3]float32{1, 1, 1}
	m := &assets.Model{Name: "mask", Nodes: []assets.ModelNode{
		{Name: "root", Parent: -1, Mesh: assets.GUID{1}, Rotation: [4]float32{0, 0, 0, 1}, Scale: unit, Morphs: []assets.NodeMorph{{Name: "up", Weight: .5}}},
		{Name: "face", Parent: 0, Mesh: assets.GUID{1}, Rotation: [4]float32{0, 0, 0, 1}, Scale: unit, Morphs: []assets.NodeMorph{{Name: "up"}, {Name: "in"}}},
	}, Animations: []assets.Animation{
		{Name: "still", Duration: 10, Channels: []assets.Channel{{Node: 0, Path: assets.Translation, Keys: []assets.Keyframe{{}}}}},
		{Name: "in", Duration: 10, Morphs: []assets.MorphTrack{{Node: 1, Target: 1, Step: true, Keys: []assets.MorphKey{{Tick: 1, Weight: .25}, {Tick: 5, Weight: 1}}}}},
	}}
	r, err := anim.FromModel(m, anim.NoSkin)
	if err != nil {
		t.Fatal(err)
	}
	if want := []anim.Morph{{Joint: 0, Name: "up", Weight: .5}, {Joint: 1, Name: "up"}, {Joint: 1, Name: "in"}}; !slices.Equal(r.Morphs, want) {
		t.Errorf("morphs %v, want %v", r.Morphs, want)
	}
	if r.Morph(1, "in") != 2 || r.Morph(0, "in") != -1 {
		t.Error("found the wrong morph")
	}
	w := r.NewMorphs()
	for _, c := range []struct {
		clip uint16
		tick uint64
		in   float32
	}{{0, 5, 0}, {1, 0, .25}, {1, 4, .25}, {1, 5, 1}, {1, 9, 1}} {
		r.SampleMorphs(w, anim.Clock{Current: c.clip, Time: c.tick * anim.One, Started: true})
		wantWeights(t, fmt.Sprint(c), w, .5, 0, c.in)
	}
	for _, b := range []int{-2, 0} {
		if _, err := anim.FromModel(m, b); err == nil {
			t.Errorf("binding %d of a model without any", b)
		}
	}
}

func TestMorphLink(t *testing.T) {
	r := faces(t)
	names := r.MorphNames(1)
	if want := []string{"smile", "blink"}; !slices.Equal(names, want) {
		t.Fatalf("names %q, want %q", names, want)
	}
	w := must(gfx.NewMorphWeights(names...))
	r.LinkMorphs(1, &w).Write(&w, r.NewMorphs())
	if want := (mgl32.Vec4{.25}); w.W0 != want {
		t.Errorf("at rest %v, want %v", w.W0, want)
	}
	// Another order, and a target the rig does not know.
	w = must(gfx.NewMorphWeights("jaw", "blink", "smile"))
	w.Set("jaw", .9)
	r.LinkMorphs(1, &w).Write(&w, []float32{.1, .2, .3})
	if want := (mgl32.Vec4{.9, .2, .1}); w.W0 != want {
		t.Errorf("weights %v, want %v", w.W0, want)
	}
}

// talkers are characters whose faces and bodies play out of step.
func talkers(tb testing.TB, n, count int) []anim.Character {
	tb.Helper()
	r := faces(tb)
	for i := len(r.Morphs); i < count; i++ {
		r.Morphs = append(r.Morphs, anim.Morph{Joint: 1, Name: fmt.Sprint(i)})
		r.MorphTracks[1] = append(r.MorphTracks[1], ramp(0, 0, float32(i%9+1), 1, 10, 0))
		r.MorphTracks[2] = append(r.MorphTracks[2], nil)
	}
	base, over := playing(tb, r, "grin", 0), playing(tb, r, "pout", 0)
	items := make([]anim.Character, n)
	for i := range items {
		a, b := base, over
		a.State, b.State = new(anim.GraphState), new(anim.GraphState)
		for range i%13 + 1 {
			a.Graph.Advance(a.State, rate, nil)
			b.Graph.Advance(b.State, rate*3/2, nil)
		}
		b.Weight = .3
		items[i] = anim.Character{Rig: r, Layers: []anim.Layer{a, b}, Pose: r.NewPose(), Model: make([]mgl32.Mat4, 3), Morphs: r.NewMorphs(),
			Overrides: []anim.MorphOverride{{Morph: blink, Weight: float32(i) / 10, Blend: .5}}, Visible: true}
		if err := items[i].Validate(); err != nil {
			tb.Fatal(err)
		}
	}
	return items
}

// The same steps give the same bits on any number of workers.
func TestMorphsReplay(t *testing.T) {
	var want [][]float32
	for _, n := range []int{1, 1, 2, 7} {
		items, pool := talkers(t, 40, 20), workers(t, n)
		var b anim.CharacterBatch
		var got [][]float32
		for range 25 {
			for i := range items {
				l := &items[i].Layers[0]
				l.Graph.Advance(l.State, rate, nil)
			}
			b.Evaluate(pool, items)
			for i := range items {
				got = append(got, slices.Clone(items[i].Morphs))
			}
		}
		if want == nil {
			want = got
		}
		if !slices.EqualFunc(got, want, slices.Equal) {
			t.Fatalf("other weights with %d workers", n)
		}
	}
}

func TestMorphsDoNotAllocate(t *testing.T) {
	items, pool := talkers(t, 8, 52), workers(t, 4)
	w := must(gfx.NewMorphWeights(items[0].Rig.MorphNames(1)...))
	link := items[0].Rig.LinkMorphs(1, &w)
	var b anim.CharacterBatch
	b.Evaluate(pool, items)
	if n := testing.AllocsPerRun(100, func() {
		l := &items[0].Layers[0]
		l.Graph.Advance(l.State, rate, nil)
		b.Evaluate(pool, items)
		link.Write(&w, items[0].Morphs)
		items[0].Rig.SampleMorphs(items[1].Morphs, anim.Clock{Current: 1, Started: true})
	}); n != 0 {
		t.Errorf("%v allocations per tick", n)
	}
}

func BenchmarkCharacterMorphs52(b *testing.B) {
	c := talkers(b, 1, 52)[0]
	w := must(gfx.NewMorphWeights(c.Rig.MorphNames(1)...))
	link := c.Rig.LinkMorphs(1, &w)
	b.ReportAllocs()
	for b.Loop() {
		c.Evaluate()
		link.Write(&w, c.Morphs)
	}
}

// A face plays a clip while the game blinks its eyes.
func ExampleCharacter_morphs() {
	rig := &anim.Rig{
		Joints: []anim.Joint{{Parent: -1, Bind: anim.Identity(), InverseBind: mgl32.Ident4()}},
		Clips:  []anim.Clip{{Name: "greet", Duration: 10}},
		Tracks: [][]anim.Track{{{}}},
		Morphs: []anim.Morph{{Joint: 0, Name: "smile"}, {Joint: 0, Name: "blink"}},
		MorphTracks: [][][]anim.Key[float32]{{
			{{Tick: 0, Value: 0}, {Tick: 10, Value: 1}}, // smile
			nil, // blink rests
		}},
	}
	graph, err := anim.GraphSpec{States: []anim.State{{Name: "greet", Clip: "greet"}}, Entry: "greet"}.Compile(rig)
	if err != nil {
		fmt.Println(err)
		return
	}
	state := graph.Start()
	hero := anim.Character{
		Rig: rig, Layers: []anim.Layer{{Graph: graph, State: &state, Weight: 1}},
		Pose: rig.NewPose(), Model: make([]mgl32.Mat4, 1), Morphs: rig.NewMorphs(), Visible: true,
	}
	component, err := gfx.NewMorphWeights(rig.MorphNames(0)...) // a gfx.morph_weights for the entity of the mesh
	if err != nil {
		fmt.Println(err)
		return
	}
	link := rig.LinkMorphs(0, &component)
	for tick := range 5 {
		graph.Advance(&state, uint32(anim.One), nil)
		hero.Overrides = hero.Overrides[:0]
		if tick == 4 {
			hero.Overrides = append(hero.Overrides, anim.MorphOverride{Morph: rig.Morph(0, "blink"), Weight: 1, Blend: 1})
		}
		hero.Evaluate()
		link.Write(&component, hero.Morphs)
	}
	fmt.Println(component.At(component.Index("smile")), component.At(component.Index("blink")))
	// Output: 0.5 1
}

func TestMorphAtSubtickBeforeKey(t *testing.T) {
	r := faces(t)
	r.Clips[1].Duration = 301
	r.MorphTracks[1][blink] = []anim.Key[float32]{{Tick: 299, Step: true}, {Tick: 300, Value: 1}}
	if err := r.Validate(); err != nil {
		t.Fatal(err)
	}
	w := r.NewMorphs()
	c := anim.Clock{Current: 1, Started: true, Blended: r.Clips[1].Fade, Time: 300*anim.One - 1}
	r.SampleMorphs(w, c)
	if w[blink] != 0 {
		t.Fatal("blink stepped a subtick early", w)
	}
	c.Time++
	r.SampleMorphs(w, c)
	if w[blink] != 1 {
		t.Fatal("blink missed its key", w)
	}
}
