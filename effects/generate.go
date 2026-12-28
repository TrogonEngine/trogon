package effects

import (
	"encoding/json/jsontext"
	"fmt"
	"maps"
	"math"
	"slices"

	"github.com/go-gl/mathgl/mgl32"
)

// Recipe describes an effect to [Generate]. Its zero factors mean 1, so
// Recipe{Kind: "fire"} is the fire of [Preset].
type Recipe struct {
	// Kind is one of [Presets].
	Kind string `json:"kind"`
	// Name is the effect's name. Empty is the Kind.
	Name string `json:"name,omitzero"`
	// Flat makes the effect for a 2D scene: see [Effect.Flat].
	Flat bool `json:"flat,omitzero"`
	// Seed picks one variation of the kind, the same each time. Zero is the
	// kind as designed. Vary is how far a variation strays, up to 1; zero
	// means 0.3.
	Seed uint64  `json:"seed,omitzero"`
	Vary float32 `json:"vary,omitzero"`
	// Size multiplies every length, and speeds with them.
	Size float32 `json:"size,omitzero"`
	// Speed multiplies how fast particles leave.
	Speed float32 `json:"speed,omitzero"`
	// Density multiplies the number of particles.
	Density float32 `json:"density,omitzero"`
	// Time stretches the whole effect: 2 is slow motion at half speed.
	Time float32 `json:"time,omitzero"`
	// Light multiplies the light the effect casts. Dark casts none.
	Light float32 `json:"light,omitzero"`
	Dark  bool    `json:"dark,omitzero"`
	// Colors replace the hues: the main one, then accents. Each keeps the
	// brightness the kind had. Smoke, water and stone keep their own colour
	// unless there are three.
	Colors []mgl32.Vec3 `json:"colors,omitempty"`
	// Look replaces the main source's Look, for a shader of your own.
	Look *Look `json:"look,omitempty"`
	// Shaders travel with the effect.
	Shaders []Shader `json:"shaders,omitempty"`
	// Set changes any value at the end, by its [Effect.Set] path.
	Set map[string]jsontext.Value `json:"set,omitempty"`
}

// Generate makes an effect from a recipe. Equal recipes make equal effects.
// The result is plain data to change further, Save or give to New.
func Generate(r Recipe) (Effect, error) {
	fail := func(format string, args ...any) (Effect, error) {
		return Effect{}, fmt.Errorf("effects: recipe %q: %w", r.Kind, fmt.Errorf(format, args...))
	}
	e, roles, ok := design(r.Kind)
	if !ok {
		return Effect{}, unknownKind(r.Kind)
	}
	for _, f := range []struct {
		name string
		v    *float32
	}{{"size", &r.Size}, {"speed", &r.Speed}, {"density", &r.Density}, {"time", &r.Time}, {"light", &r.Light}} {
		if *f.v == 0 {
			*f.v = 1
		}
		if !within(*f.v, .01, 100) {
			return fail("%s: %v is outside 0.01 to 100", f.name, *f.v)
		}
	}
	if r.Vary == 0 {
		r.Vary = .3
	}
	if !within(r.Vary, 0, 1) {
		return fail("vary: %v is outside 0 to 1", r.Vary)
	}
	for i, c := range r.Colors {
		if !within(max(c[0], c[1], c[2]), 1e-3, maxExtent) || !within(min(c[0], c[1], c[2]), 0, maxExtent) {
			return fail("colors[%d]: %v is black or out of range", i, c)
		}
	}
	if r.Name != "" {
		e.Name = r.Name
	}
	if r.Flat {
		e.flatten()
	}
	e.paint(r.Colors, roles)
	if r.Seed != 0 {
		e.stray(r.Seed, float64(r.Vary))
	}
	e.scale(&r)
	if r.Look != nil {
		e.Sources[0].Look = *r.Look
	}
	e.Shaders = slices.Clone(r.Shaders)
	for _, path := range slices.Sorted(maps.Keys(r.Set)) {
		if err := e.set(path, r.Set[path]); err != nil {
			return fail("%w", err)
		}
	}
	if e.Budget == 0 {
		peak := 0
		for i := range e.Sources {
			if s := &e.Sources[i]; s.Duration > 0 && s.Lifetime > 0 {
				peak += s.peak()
			}
		}
		if peak > DefaultBudget {
			e.Budget = min(peak, maxCount)
		}
	}
	if err := e.Validate(); err != nil {
		return Effect{}, err
	}
	return e, nil
}

// flatten moves a design into the XY plane.
func (e *Effect) flatten() {
	e.Flat = true
	for i := range e.Sources {
		s := &e.Sources[i]
		for _, v := range []*mgl32.Vec3{&s.Offset, &s.Shape.Half, &s.Direction, &s.Acceleration, &s.Wind, &s.Wobble.Amplitude} {
			v[2] = 0
		}
		s.Facing = ""
	}
}

// paint gives each source the hue of its role, and keeps its brightness.
func (e *Effect) paint(colors []mgl32.Vec3, roles []int) {
	if len(colors) == 0 {
		return
	}
	hue := func(old, c mgl32.Vec3) mgl32.Vec3 {
		return c.Mul(max(old[0], old[1], old[2]) / max(c[0], c[1], c[2]))
	}
	for i, role := range roles {
		if role == natural && len(colors) < 3 {
			continue
		}
		if role == natural {
			role = 2
		}
		s := &e.Sources[i]
		s.Color = hue(s.Color.Vec3(), colors[min(role, len(colors)-1)]).Vec4(s.Color[3])
		for j := range s.ColorOver {
			k := &s.ColorOver[j].Color
			b := max(k[0], k[1], k[2])
			*k = mgl32.Vec4{b, b, b, k[3]}
		}
	}
	for i := range e.Glows {
		e.Glows[i].Color = hue(e.Glows[i].Color, colors[0])
	}
}

// stray varies the design by up to a share v either way.
func (e *Effect) stray(id uint64, v float64) {
	r := rng(mix(id))
	by := func(f *float32) { *f *= float32(math.Exp(v * r.signed())) }
	for i := range e.Sources {
		s := &e.Sources[i]
		grow := float32(math.Exp(v * r.signed()))
		if s.Offset[1] > 0 && s.Offset[1] == s.Size[1] { // It stands on the ground: keep it there.
			s.Offset[1] *= grow
		}
		s.Size = s.Size.Mul(grow)
		n := math.Exp(v * r.signed())
		if s.Count > 1 { // A single one stays single, here and in bursts.
			s.Count = int(math.Ceil(float64(s.Count) * n))
		}
		for j := range s.Bursts {
			if s.Bursts[j].Count > 1 {
				s.Bursts[j].Count = int(math.Ceil(float64(s.Bursts[j].Count) * n))
			}
		}
		by(&s.Speed)
		by(&s.Shape.Radius)
		s.Spread = min(s.Spread*float32(math.Exp(v*r.signed())), math.Pi)
		s.Shape.Angle = min(s.Shape.Angle*float32(math.Exp(v*r.signed())), math.Pi/2)
		s.Lifetime = uint32(max(1, math.Round(float64(s.Lifetime)*math.Exp(v*r.signed()))))
		by(&s.Wobble.Frequency)
		s.Wobble.Frequency = min(s.Wobble.Frequency, 30)
		by(&s.Swirl)
		if r.unit() < .5 {
			s.Swirl = -s.Swirl
		}
		by(&s.Look.Params[0])
		by(&s.Look.Params[1])
	}
	for i := range e.Glows {
		by(&e.Glows[i].Intensity)
	}
}

func (e *Effect) scale(r *Recipe) {
	ticks := func(t *uint32) {
		if *t > 0 {
			*t = uint32(max(1, math.Round(float64(*t)*float64(r.Time))))
		}
	}
	slow := 1 / r.Time
	for i := range e.Sources {
		s := &e.Sources[i]
		dust := func(n int) int { return int(math.Ceil(float64(n) * float64(r.Density))) }
		s.Count = dust(s.Count)
		for j := range s.Bursts {
			b := &s.Bursts[j]
			b.At = uint32(float64(b.At) * float64(r.Time))
			if j > 0 {
				b.At = max(b.At, s.Bursts[j-1].At+1)
			}
			if b.Count > 1 {
				b.Count = dust(b.Count)
			}
		}
		for _, t := range []*uint32{&s.Duration, &s.Pause, &s.Prewarm, &s.Lifetime} {
			ticks(t)
		}
		for j := range s.Bursts { // Duration may round below the last burst.
			s.Duration = max(s.Duration, s.Bursts[j].At+1)
		}
		s.Offset, s.Shape.Half, s.Shape.Radius = s.Offset.Mul(r.Size), s.Shape.Half.Mul(r.Size), s.Shape.Radius*r.Size
		s.Size, s.Wobble.Amplitude = s.Size.Mul(r.Size), s.Wobble.Amplitude.Mul(r.Size)
		s.Speed *= r.Size * r.Speed * slow
		s.Wind = s.Wind.Mul(r.Size * slow)
		s.Acceleration = s.Acceleration.Mul(r.Size * slow * slow)
		s.Drag *= slow
		s.Wobble.Frequency = min(s.Wobble.Frequency*slow, 30)
		s.Swirl *= slow
		s.Spin.Rate *= slow
		s.Stretch *= r.Time
		if s.Floor != nil {
			s.Floor.Height *= r.Size
		}
	}
	if r.Dark {
		e.Glows = nil
	}
	for i := range e.Glows {
		g := &e.Glows[i]
		ticks(&g.Life)
		g.Offset, g.Range = g.Offset.Mul(r.Size), g.Range*r.Size
		g.Intensity *= r.Light * r.Size * r.Size // As bright at the new distance.
	}
}
