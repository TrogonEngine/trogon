package effects_test

import (
	"encoding/json/jsontext"
	"errors"
	"fmt"
	"math"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
	"github.com/trogonengine/trogon/graphics/effects"
)

func ExampleGenerate() {
	e, err := effects.Generate(effects.Recipe{
		Kind: "explosion", Flat: true, Seed: 7, Size: 2,
		Colors: []mgl32.Vec3{{.2, .4, 1}},
		Set:    map[string]jsontext.Value{"sources.sparks.bursts.0.count": jsontext.Value("12")},
	})
	if err != nil {
		panic(err)
	}
	e, err = e.Set("sources.smoke.look.light", .5)
	if err != nil {
		panic(err)
	}
	fmt.Println(e.Name, e.Flat, e.Sources[2].Name, e.Sources[2].Bursts[0].Count, e.Sources[1].Look.Light)
	// Output: explosion true sparks 12 0.5
}

func generate(t testing.TB, r effects.Recipe) (effects.Effect, *effects.System) {
	t.Helper()
	e, err := effects.Generate(r)
	if err != nil {
		t.Fatal(err)
	}
	sys, err := effects.New(e)
	if err != nil {
		t.Fatal(err)
	}
	return e, sys
}

// Every recipe gives a valid effect that survives a save, stays inside its
// bounds and budget, and, when flat, in its plane.
func TestGenerate(t *testing.T) {
	for _, kind := range effects.Presets() {
		for seed := range uint64(12) {
			for _, flat := range []bool{false, true} {
				r := effects.Recipe{Kind: kind, Flat: flat, Seed: seed, Vary: 1}
				if seed%3 == 2 {
					r.Size, r.Speed, r.Density, r.Time = 3, 1.5, 2, .1
				}
				e, sys := generate(t, r)
				if again, _ := generate(t, r); !reflect.DeepEqual(e, again) {
					t.Fatalf("%+v: differs the second time", r)
				}
				data, err := e.Save()
				if err != nil {
					t.Fatal(err)
				}
				if back, err := effects.Load(data); err != nil || !reflect.DeepEqual(e, back) {
					t.Fatalf("%+v: loaded differently: %v", r, err)
				}
				pose := effects.Pose{Position: mgl32.Vec3{2, 0, -3}}
				if !flat {
					pose.Rotation = mgl32.QuatRotate(.7, mgl32.Vec3{0, 1, 0})
				}
				lo, hi := sys.Bounds(pose)
				seen := 0
				for tick := uint64(0); tick < 260; tick += 13 {
					var p gfx.FramePacket
					sys.Append(&p, effects.Play{ID: 40, Pose: pose}, tick, .25)
					seen += len(p.Billboards)
					if len(p.Billboards) > sys.Peak() {
						t.Fatalf("%+v: %d particles, over the peak of %d", r, len(p.Billboards), sys.Peak())
					}
					for _, b := range p.Billboards {
						if flat && (b.Position[2] != -3 || b.Right != (mgl32.Vec3{}) || b.Up[2] != 0) {
							t.Fatalf("%+v: left the plane: %+v", r, b)
						}
						if b.Look == 0 || int(b.Look) > len(p.Looks) || !(b.Age >= 0 && b.Age < 1) || !(b.Seed >= 0 && b.Seed < 1) {
							t.Fatalf("%+v: %+v with %d looks", r, b, len(p.Looks))
						}
						reach := b.HalfSize[0]
						if b.Up == (mgl32.Vec3{}) {
							reach = b.HalfSize.Len()
						}
						for j := range 3 {
							at := b.Position[j]
							if at < lo[j] || at > hi[j] || b.Up == (mgl32.Vec3{}) && (at-reach < lo[j] || at+reach > hi[j]) {
								t.Fatalf("%+v: tick %d: %v is outside %v to %v", r, tick, at, lo, hi)
							}
							if long := abs32(b.Up[j]) * b.HalfSize[1]; at-long < lo[j] || at+long > hi[j] {
								t.Fatalf("%+v: tick %d: a streak leaves %v to %v", r, tick, lo, hi)
							}
						}
					}
				}
				if seen == 0 {
					t.Errorf("%+v: nothing to see", r)
				}
			}
		}
	}
}

func abs32(v float32) float32 { return max(v, -v) }

func TestRecipe(t *testing.T) {
	plain, _ := generate(t, effects.Recipe{Kind: "fire"})
	if preset, err := effects.Preset("fire"); err != nil || !reflect.DeepEqual(plain, preset) {
		t.Fatal("a recipe with only a kind is not the preset", err)
	}
	if other, _ := generate(t, effects.Recipe{Kind: "fire", Seed: 1}); reflect.DeepEqual(plain, other) {
		t.Error("a seed changes nothing")
	}
	// Colours change the hue, not the brightness, and leave smoke alone.
	blue, _ := generate(t, effects.Recipe{Kind: "fire", Colors: []mgl32.Vec3{{0, 0, 5}}})
	flame, smoke := blue.Sources[0], blue.Sources[2]
	if flame.Color != (mgl32.Vec4{0, 0, plain.Sources[0].Color[0], plain.Sources[0].Color[3]}) || flame.ColorOver[2].Color[0] != flame.ColorOver[2].Color[2] {
		t.Errorf("flame %v, %v", flame.Color, flame.ColorOver)
	}
	if smoke.Color != plain.Sources[2].Color || blue.Glows[0].Color != (mgl32.Vec3{0, 0, 1}) {
		t.Errorf("smoke %v, glow %v", smoke.Color, blue.Glows[0].Color)
	}
	// Slow motion shows at tick 2t what the effect shows at t.
	_, sys := generate(t, effects.Recipe{Kind: "sparks"})
	_, slow := generate(t, effects.Recipe{Kind: "sparks", Time: 2})
	a, b := frame(sys, effects.Play{}, 20, 0), frame(slow, effects.Play{}, 40, 0)
	if len(a) != len(b) || len(a) == 0 {
		t.Fatal(len(a), len(b))
	}
	for i := range a {
		if !near(a[i].Position, b[i].Position, 1e-3) || abs32(a[i].HalfSize[1]-b[i].HalfSize[1]) > 1e-3 {
			t.Fatalf("particle %d: %+v, slow %+v", i, a[i], b[i])
		}
	}
	// Twice the size is the same picture from twice as far.
	_, big := generate(t, effects.Recipe{Kind: "sparks", Size: 2})
	for i, b := range frame(big, effects.Play{}, 20, 0) {
		if !near(a[i].Position.Mul(2), b.Position, 2e-3) {
			t.Fatalf("particle %d: %v, large %v", i, a[i].Position, b.Position)
		}
	}
	if dark, _ := generate(t, effects.Recipe{Kind: "fire", Dark: true}); len(dark.Glows) != 0 {
		t.Error("dark fire glows")
	}
	own, _ := generate(t, effects.Recipe{Kind: "fire", Look: &effects.Look{Shader: "mine", Light: 1}, Shaders: []effects.Shader{{Name: "mine", WGSL: "x"}}})
	if own.Sources[0].Look.Shader != "mine" || len(own.Shaders) != 1 {
		t.Error("the recipe's shader is lost")
	}
	for want, r := range map[string]effects.Recipe{
		"unknown preset":  {Kind: "lava"},
		"size: -1":        {Kind: "fire", Size: -1},
		"vary: 2":         {Kind: "fire", Vary: 2},
		"colors[0]":       {Kind: "fire", Colors: []mgl32.Vec3{{}}},
		`no field "heat"`: {Kind: "fire", Set: map[string]jsontext.Value{"sources.flame.heat": jsontext.Value("1")}},
		"over the budget": {Kind: "fire", Set: map[string]jsontext.Value{"budget": jsontext.Value("3")}},
	} {
		if _, err := effects.Generate(r); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("error %v, want one about %q", err, want)
		}
	}
}

// A variation has more or fewer of what a kind has many of. What it has one
// of, like the ring of a portal, stays one: a second would draw over it.
func TestSeedKeepsSingles(t *testing.T) {
	for _, kind := range effects.Presets() {
		plain, _ := generate(t, effects.Recipe{Kind: kind})
		for seed := range uint64(32) {
			e, _ := generate(t, effects.Recipe{Kind: kind, Seed: seed + 1})
			for i, s := range plain.Sources {
				if got := e.Sources[i].Count; s.Count == 1 && got != 1 {
					t.Errorf("%s, seed %d: %d of %s, want 1", kind, seed+1, got, s.Name)
				}
				for j, b := range s.Bursts {
					if got := e.Sources[i].Bursts[j].Count; b.Count == 1 && got != 1 {
						t.Errorf("%s, seed %d: a burst of %d of %s, want 1", kind, seed+1, got, s.Name)
					}
				}
			}
		}
	}
}

func TestSetAndFields(t *testing.T) {
	e, _ := generate(t, effects.Recipe{Kind: "explosion"})
	before, _ := e.Save()
	for _, c := range []struct {
		path  string
		value any
		got   func(e effects.Effect) any
		want  any
	}{
		{"sources.fireball.speed", 3, func(e effects.Effect) any { return e.Sources[0].Speed }, float32(3)},
		{"sources.0.color.1", .5, func(e effects.Effect) any { return e.Sources[0].Color[1] }, float32(.5)},
		{"sources.sparks.floor.height", -1, func(e effects.Effect) any { return e.Sources[2].Floor.Height }, float32(-1)},
		{"sources.wave.look", effects.Look{Light: 1}, func(e effects.Effect) any { return e.Sources[4].Look }, effects.Look{Light: 1}},
		{"sources.fireball.bursts.2", effects.Burst{At: 7, Count: 1}, func(e effects.Effect) any { return len(e.Sources[0].Bursts) }, 3},
		{"sources.wave.facing", "camera", func(e effects.Effect) any { return e.Sources[4].Facing }, effects.FaceCamera},
		{"glows.flash.over.1.scale", .9, func(e effects.Effect) any { return e.Glows[0].Over[1].Scale }, float32(.9)},
		{"shaders.0", effects.Shader{Name: "a", WGSL: "b"}, func(e effects.Effect) any { return len(e.Shaders) }, 1},
	} {
		out, err := e.Set(c.path, c.value)
		if err != nil {
			t.Errorf("%s: %v", c.path, err)
		} else if got := c.got(out); got != c.want {
			t.Errorf("%s: %v, want %v", c.path, got, c.want)
		}
	}
	if after, _ := e.Save(); string(after) != string(before) {
		t.Error("Set changed the original")
	}
	for path, value := range map[string]any{
		"sources.lava.speed": 1, "sources.9": 1, "sources.fireball.color.4": 1, "name.x": 1, "": 1,
		"sources.fireball.speed": "fast", "sources.fireball.lifetime": 0, "sources.fireball.look": map[string]any{"lit": 1},
		"sources.fireball.drag": math.NaN(),
	} {
		if _, err := e.Set(path, value); err == nil || !strings.Contains(err.Error(), path) {
			t.Errorf("%s = %v: error %v", path, value, err)
		}
	}
	// Every field can be set to its own value and to both ends of its range,
	// or is refused for a rule between fields, never for its path.
	fields := e.Fields()
	for _, f := range fields {
		same, err := e.Set(f.Path, f.Value)
		if err != nil || !reflect.DeepEqual(same.Fields(), fields) {
			t.Fatalf("%s: %v", f.Path, err)
		}
		if f.Value < f.Min || f.Value > f.Max {
			t.Errorf("%s: %v is outside %v to %v", f.Path, f.Value, f.Min, f.Max)
		}
	}
	if len(fields) < 200 {
		t.Errorf("only %d fields", len(fields))
	}
	e.Sources[1].Name, e.Glows[0].Name = "steam 1.5", "v1.0"
	for _, f := range e.Fields() {
		if _, err := e.Set(f.Path, f.Value); err != nil {
			t.Fatalf("with dots in the names: %v", err)
		}
	}
}

func TestGlow(t *testing.T) {
	e := effects.Effect{Name: "g", Sources: []effects.Source{source(nil)}, Glows: []effects.Glow{
		{Name: "steady", Offset: mgl32.Vec3{0, 1, 0}, Color: mgl32.Vec3{1, 1, 1}, Intensity: 2, Range: 3},
		{Name: "flash", Color: mgl32.Vec3{1, 0, 0}, Intensity: 10, Range: 5, Life: 10, Over: []effects.SizeKey{{At: 0, Scale: 1}, {At: 1, Scale: 0}}},
		{Name: "pulse", Color: mgl32.Vec3{0, 1, 0}, Intensity: 1, Range: 5, Life: 20, Loop: true},
	}}
	sys, err := effects.New(e)
	if err != nil {
		t.Fatal(err)
	}
	play := effects.Play{Start: 100, Stop: 150, Pose: effects.Pose{Position: mgl32.Vec3{5, 0, 0}}}
	at := func(tick uint64) (out []float32) {
		var p gfx.FramePacket
		sys.Append(&p, play, tick, 0)
		for _, l := range p.Lights {
			out = append(out, l.Intensity)
		}
		if len(p.Lights) > 0 && p.Lights[0].Range == 3 && p.Lights[0].Position != (mgl32.Vec3{5, 1, 0}) {
			t.Errorf("light at %v", p.Lights[0].Position)
		}
		return out
	}
	for tick, want := range map[uint64][]float32{
		99: nil, 100: {2, 10, 1}, 105: {2, 5, 1}, 110: {2, 1}, 149: {2, 1},
		159: {2 * (1 - 9./15), 1}, // the pulse that began at 140 runs out
		160: {2 * (1 - 10./15)}, 165: nil,
	} {
		got := at(tick)
		if !slices.EqualFunc(got, want, func(a, b float32) bool { return abs32(a-b) < 1e-4 }) {
			t.Errorf("tick %d: %v, want %v", tick, got, want)
		}
	}
	// Flicker wavers without leaving its range or jumping between ticks.
	e.Glows = []effects.Glow{{Name: "f", Offset: mgl32.Vec3{0, 1, 0}, Color: mgl32.Vec3{1, 1, 1}, Intensity: 1, Range: 3, Flicker: .5}}
	if sys, err = effects.New(e); err != nil {
		t.Fatal(err)
	}
	last, lo, hi := at(100)[0], float32(1), float32(0)
	for tick := uint64(101); tick < 150; tick++ {
		v := at(tick)[0]
		if v < .5 || v > 1 || abs32(v-last) > .2 {
			t.Fatalf("tick %d: %v after %v", tick, v, last)
		}
		last, lo, hi = v, min(lo, v), max(hi, v)
	}
	if hi-lo < .1 {
		t.Errorf("flickers between %v and %v", lo, hi)
	}
}

func TestLookSpinStretchSwirl(t *testing.T) {
	// Two sources with one look share it; a plain one has none.
	lit := func(name string) effects.Source {
		return source(func(s *effects.Source) { s.Name, s.Look = name, effects.Look{Light: 1, Params: mgl32.Vec4{1, 2, 3, 4}} })
	}
	var p gfx.FramePacket
	system(t, lit("a"), source(nil), lit("b")).Append(&p, effects.Play{}, 30, 0)
	if len(p.Looks) != 1 || p.Billboards[0].Look != 1 || p.Billboards[1].Look != 0 || p.Billboards[2].Look != 1 {
		t.Errorf("looks %+v of %+v", p.Looks, p.Billboards)
	}
	if b := p.Billboards[0]; b.Age != .5 || b.Seconds != .5 {
		t.Errorf("age %v, %v s", b.Age, b.Seconds)
	}

	// Stretch follows the velocity, through the bounce of a floor too.
	fall := system(t, source(func(s *effects.Source) {
		s.Acceleration, s.Stretch, s.Offset = mgl32.Vec3{0, -10, 0}, .1, mgl32.Vec3{0, 5, 0}
		s.Floor = &effects.Floor{Bounce: .5}
		s.Lifetime = 200
		s.Duration = 200
	}))
	if b := frame(fall, effects.Play{}, 30, 0)[0]; !near(b.Up, mgl32.Vec3{0, -1, 0}, 1e-5) || abs32(b.HalfSize[1]-1.5) > 1e-4 || b.HalfSize[0] != 1 {
		t.Errorf("falling: %+v", b)
	}
	if b := frame(fall, effects.Play{}, 66, 0)[0]; !near(b.Up, mgl32.Vec3{0, 1, 0}, 1e-5) || abs32(b.HalfSize[1]-1.4) > 1e-3 {
		t.Errorf("rising: %+v", b)
	}

	// The velocity is the derivative of the path, with drag, wind and swirl.
	var now []effects.Particle
	play := effects.Play{Pose: effects.Pose{Position: mgl32.Vec3{1, 2, 3}, Rotation: mgl32.QuatRotate(1, mgl32.Vec3{1, 1, 0}.Normalize())},
		Modify: func(p effects.Particle) effects.Particle { now = append(now, p); return p }}
	for _, local := range []bool{false, true} {
		swirl := system(t, source(func(s *effects.Source) {
			s.Shape, s.Speed, s.Drag, s.Wind, s.Swirl = effects.Shape{Kind: effects.Sphere, Radius: 1}, 3, 2, mgl32.Vec3{1, 0, 2}, 4
			s.Bursts[0].Count, s.Local, s.Offset = 20, local, mgl32.Vec3{.5, 0, 0}
		}))
		now = nil
		frame(swirl, play, 30, 0)
		frame(swirl, play, 30, .05)
		for i := range 20 {
			want := now[i+20].Position.Sub(now[i].Position).Mul(60 / .05)
			if !near(now[i].Velocity, want, .1) {
				t.Fatalf("local %v: velocity %v, moves at %v", local, now[i].Velocity, want)
			}
		}
	}

	// Spin keeps its rate; ground cards stay orthonormal and level.
	spin := system(t, source(func(s *effects.Source) {
		s.Spin, s.Facing = effects.Spin{Angle: 1, Rate: 3}, effects.FaceGround
	}))
	a, b, c := frame(spin, effects.Play{}, 0, 0)[0], frame(spin, effects.Play{}, 10, 0)[0], frame(spin, effects.Play{}, 20, 0)[0]
	if a.Spin == b.Spin || abs32((c.Spin-b.Spin)-(b.Spin-a.Spin)) > 1e-5 || abs32(a.Spin) > 1 || abs32(b.Spin-a.Spin) > .5 {
		t.Errorf("spin %v, %v, %v", a.Spin, b.Spin, c.Spin)
	}
	if n := b.Right.Cross(b.Up); !near(n, mgl32.Vec3{0, 1, 0}, 1e-5) {
		t.Errorf("ground card faces %v", n)
	}

	turn := effects.Play{Follow: func(tick float64) effects.Pose {
		return effects.Pose{Rotation: mgl32.QuatRotate(float32(tick)/10, mgl32.Vec3{1, 0, 0})}
	}}
	for _, local := range []bool{false, true} {
		cards := system(t, source(func(s *effects.Source) { s.Local, s.Facing = local, effects.FaceGround }))
		card := frame(cards, turn, 10, 0)[0]
		want := mgl32.Vec3{0, 1, 0}
		if local {
			want = turn.Follow(10).Rotation.Rotate(want)
		}
		if normal := card.Right.Cross(card.Up); !near(normal, want, 1e-5) {
			t.Errorf("local %v: normal %v, want %v", local, normal, want)
		}
	}

	// Modify changes and hides.
	mod := effects.Play{Modify: func(p effects.Particle) effects.Particle {
		p.Color, p.Position[1], p.Hide = mgl32.Vec4{1, 0, 0, 1}, 9, p.Source == "b"
		return p
	}}
	if got := frame(system(t, lit("a"), lit("b")), mod, 0, 0); len(got) != 1 || got[0].Position[1] != 9 || got[0].Color[1] != 0 {
		t.Errorf("modified: %+v", got)
	}
}

func TestFlatAndNewRules(t *testing.T) {
	for want, change := range map[string]func(*effects.Effect){
		"offset: has a depth":  func(e *effects.Effect) { e.Flat, e.Sources[0].Offset[2] = true, 1 },
		"needs depth":          func(e *effects.Effect) { e.Flat, e.Sources[0].Facing = true, effects.FaceGround },
		"facing: unknown":      func(e *effects.Effect) { e.Sources[0].Facing = "up" },
		"stretch: excludes":    func(e *effects.Effect) { e.Sources[0].Stretch, e.Sources[0].Spin.Rate = 1, 1 },
		"look.light:":          func(e *effects.Effect) { e.Sources[0].Look.Light = 2 },
		"look.params.3:":       func(e *effects.Effect) { e.Sources[0].Look.Params[3] = float32(math.NaN()) },
		"unknown stock shader": func(e *effects.Effect) { e.Sources[0].Look.Shader = "trogon.lava" },
		`glow "g": life`:       func(e *effects.Effect) { e.Glows = []effects.Glow{{Name: "g", Range: 1, Loop: true}} },
		`glow "g": range`:      func(e *effects.Effect) { e.Glows = []effects.Glow{{Name: "g"}} },
		"glow 0: name":         func(e *effects.Effect) { e.Glows = []effects.Glow{{Range: 1}} },
		`shader "s": wgsl`:     func(e *effects.Effect) { e.Shaders = []effects.Shader{{Name: "s"}} },
		"shader 1: name":       func(e *effects.Effect) { e.Shaders = []effects.Shader{{"s", "x"}, {"s", "x"}} },
		"flat: floor: excludes s": func(e *effects.Effect) {
			s := &e.Sources[0]
			e.Flat, s.Floor, s.Acceleration, s.Swirl = true, &effects.Floor{}, mgl32.Vec3{0, -1, 0}, 1
		},
	} {
		e := effects.Effect{Name: "fx", Sources: []effects.Source{source(nil)}}
		change(&e)
		if err := e.Validate(); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("error %v, want one about %q", err, want)
		}
	}
}

type shaderTarget struct {
	names []string
	fail  string
}

func (s *shaderTarget) AddParticleShader(name, wgsl string) error {
	if name == s.fail {
		return errors.New("line 3")
	}
	if !strings.Contains(wgsl, "fn surface(p: Particle) -> Surface") {
		return fmt.Errorf("%s has no surface function", name)
	}
	s.names = append(s.names, name)
	return nil
}

func TestAddShaders(t *testing.T) {
	mine := effects.Shader{Name: "mine", WGSL: "fn surface(p: Particle) -> Surface { return painted(p.color); }"}
	own, err := effects.StockShader("trogon.smoke")
	if err != nil {
		t.Fatal(err)
	}
	own.WGSL += "// changed"
	_, sys := generate(t, effects.Recipe{Kind: "fire", Shaders: []effects.Shader{mine, own}, Look: &effects.Look{Shader: "mine"}})
	var a, b shaderTarget
	if err := sys.AddShaders(&a, &b); err != nil {
		t.Fatal(err)
	}
	if want := []string{"mine", "trogon.smoke", "trogon.streak"}; !slices.Equal(a.names, want) || !slices.Equal(b.names, want) {
		t.Errorf("added %v and %v", a.names, b.names)
	}
	err = sys.AddShaders(&shaderTarget{fail: "mine"})
	if err == nil || !strings.Contains(err.Error(), `"fire"`) || !strings.Contains(err.Error(), `"mine": line 3`) {
		t.Error(err)
	}
	for _, name := range effects.StockShaders() {
		s, err := effects.StockShader(name)
		if err != nil || s.Name != name || new(shaderTarget).AddParticleShader(name, s.WGSL) != nil {
			t.Errorf("%s: %v", name, err)
		}
	}
	if _, err := effects.StockShader("smoke"); err == nil {
		t.Error("a stock shader without its prefix")
	}
}
