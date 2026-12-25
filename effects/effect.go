package effects

import (
	"bytes"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"fmt"
	"math"
	"slices"
	"strings"

	"github.com/go-gl/mathgl/mgl32"
)

// DefaultBudget is the particle budget of an Effect that sets none.
const DefaultBudget = 4096

const (
	maxSources = 64
	maxTicks   = 1 << 20 // 4.8 hours: ages stay exact to a fraction of a tick.
	maxCount   = 1 << 20
	maxExtent  = 1e6 // Largest magnitude of an authored length, speed or colour.
	maxBounces = 16
)

// Effect is a named group of sources that play together. It is authored data:
// [New] validates it and [Load] reads it from JSON.
type Effect struct {
	Name string `json:"name"`
	// Budget caps the particles alive at once, summed over the sources.
	// New refuses an effect that can exceed it. Zero means DefaultBudget.
	Budget int `json:"budget,omitzero"`
	// Flat keeps the effect in the pose's XY plane, for a 2D scene: births,
	// directions and Swirl turn in that plane and every Z stays zero.
	Flat    bool     `json:"flat,omitzero"`
	Sources []Source `json:"sources"`
	Glows   []Glow   `json:"glows,omitempty"`
	Shaders []Shader `json:"shaders,omitempty"`
}

// Source emits particles in cycles of Duration ticks at 60 Hz. Lengths are in
// metres, speeds in metres per second and angles in radians; +Y is up.
type Source struct {
	Name  string `json:"name"`
	Layer int32  `json:"layer,omitzero"`

	// Count particles leave at even intervals over each cycle, so a cycle
	// repeated without a Pause is a steady stream.
	Count    int     `json:"count,omitzero"`
	Bursts   []Burst `json:"bursts,omitempty"`
	Duration uint32  `json:"duration"`
	Pause    uint32  `json:"pause,omitzero"`
	// Loops is the number of cycles. Zero repeats until the Play stops.
	Loops uint32 `json:"loops,omitzero"`
	// Prewarm starts the source as if it had already run for this many ticks.
	Prewarm uint32 `json:"prewarm,omitzero"`
	// Local particles follow the moving pose. Others keep the pose of their
	// birth and move in world space.
	Local bool `json:"local,omitzero"`

	Offset mgl32.Vec3 `json:"offset,omitzero"`
	Shape  Shape      `json:"shape,omitzero"`
	// Direction is where particles leave to. Zero means outward from the Shape.
	Direction mgl32.Vec3 `json:"direction,omitzero"`
	// Spread is the half angle of the cone of directions around Direction.
	Spread float32 `json:"spread,omitzero"`
	// Speed may be negative, to pull particles in towards the Shape's centre.
	Speed float32 `json:"speed,omitzero"`

	Acceleration mgl32.Vec3 `json:"acceleration,omitzero"`
	// Drag pulls the velocity towards Wind at this rate per second.
	Drag   float32    `json:"drag,omitzero"`
	Wind   mgl32.Vec3 `json:"wind,omitzero"`
	Wobble Wobble     `json:"wobble,omitzero"`
	// Swirl turns particles around the axis through Offset, in radians per
	// second: local Y, or Z in a Flat effect.
	Swirl float32 `json:"swirl,omitzero"`
	Floor *Floor  `json:"floor,omitempty"`

	Lifetime uint32 `json:"lifetime"`
	// Size is the half-size of the billboard and Color its linear RGBA. The
	// curves multiply them over the particle's life; an empty curve is one.
	Size      mgl32.Vec2 `json:"size"`
	SizeOver  []SizeKey  `json:"size_over,omitempty"`
	Color     mgl32.Vec4 `json:"color"`
	ColorOver []ColorKey `json:"color_over,omitempty"`
	Vary      Vary       `json:"vary,omitzero"`

	Look Look `json:"look,omitzero"`
	// Facing is how the billboard turns: the camera by default.
	Facing string `json:"facing,omitzero"`
	// Spin turns each particle on its own.
	Spin Spin `json:"spin,omitzero"`
	// Stretch makes a streak that follows the velocity, longer by this many
	// seconds of travel on each side.
	Stretch float32 `json:"stretch,omitzero"`
}

// Facings.
const (
	FaceCamera = "camera"
	// FaceGround lies in the pose's XZ plane, as a shock wave does.
	FaceGround = "ground"
)

// Spin turns each particle by a random angle up to Angle either way, and
// keeps turning it at a random rate up to Rate radians per second either way.
type Spin struct {
	Angle float32 `json:"angle,omitzero"`
	Rate  float32 `json:"rate,omitzero"`
}

// Burst emits Count particles at once, At ticks into each cycle.
type Burst struct {
	At    uint32 `json:"at"`
	Count int    `json:"count"`
}

// Shape kinds. Particles are born uniformly over the shape's volume or area.
const (
	Point  = "point"
	Sphere = "sphere" // Radius; Hollow leaves out the inner part.
	Box    = "box"    // Half: one zero extent makes a rectangle, two a line.
	Disc   = "disc"   // Radius and Hollow, in the local XZ plane.
	// Cone is a Disc whose outward directions open from +Y at the centre to
	// Angle at the rim.
	Cone = "cone"
)

// Shape is where particles are born. An empty Kind is a Point.
type Shape struct {
	Kind   string     `json:"kind,omitzero"`
	Radius float32    `json:"radius,omitzero"`
	Half   mgl32.Vec3 `json:"half,omitzero"`
	// Hollow is the inner radius as a fraction of Radius; 1 is a thin shell.
	Hollow float32 `json:"hollow,omitzero"`
	Angle  float32 `json:"angle,omitzero"`
}

// Wobble sways each particle around its path, starting from no displacement.
// It moves at most twice Amplitude along each axis.
type Wobble struct {
	Amplitude mgl32.Vec3 `json:"amplitude,omitzero"`
	Frequency float32    `json:"frequency,omitzero"` // Cycles per second.
}

// Floor is a horizontal plane at Height, in world space or, for a Local
// source, in the pose's space. It needs a downward Acceleration without
// horizontal parts, and neither Drag nor Wobble.
type Floor struct {
	Height float32 `json:"height,omitzero"`
	// Kill removes a particle when it lands. Otherwise it bounces.
	Kill bool `json:"kill,omitzero"`
	// Bounce is the share of vertical speed kept by each bounce and Friction
	// the share of horizontal speed lost. A particle lies still once its
	// bounces end.
	Bounce   float32 `json:"bounce,omitzero"`
	Friction float32 `json:"friction,omitzero"`
}

// SizeKey is a size factor At a fraction of the particle's life.
type SizeKey struct {
	At    float32 `json:"at"`
	Scale float32 `json:"scale"`
	// Smooth eases from this key to the next instead of going straight.
	Smooth bool `json:"smooth,omitzero"`
}

// ColorKey is a colour factor At a fraction of the particle's life.
type ColorKey struct {
	At     float32    `json:"at"`
	Color  mgl32.Vec4 `json:"color"`
	Smooth bool       `json:"smooth,omitzero"`
}

// Vary randomises each particle by up to this fraction either way, in [0, 1).
type Vary struct {
	Lifetime   float32 `json:"lifetime,omitzero"`
	Speed      float32 `json:"speed,omitzero"`
	Size       float32 `json:"size,omitzero"`
	Brightness float32 `json:"brightness,omitzero"`
}

// Load reads one effect from JSON and checks it as [New] does. It refuses
// unknown and repeated fields and vectors of the wrong length.
func Load(data []byte) (Effect, error) {
	var e Effect
	if err := json.Unmarshal(data, &e, json.RejectUnknownMembers(true)); err != nil {
		return Effect{}, fmt.Errorf("effects: %w", err)
	}
	if err := e.Validate(); err != nil {
		return Effect{}, err
	}
	return e, nil
}

// Save writes a valid effect as indented JSON that Load reads back unchanged.
func (e Effect) Save() ([]byte, error) {
	if err := e.Validate(); err != nil {
		return nil, err
	}
	var b bytes.Buffer
	if err := json.MarshalWrite(&b, e, jsontext.WithIndent("  ")); err != nil {
		return nil, fmt.Errorf("effects: %w", err)
	}
	b.WriteByte('\n')
	return b.Bytes(), nil
}

// Validate reports the first field that New would refuse, with the names of
// the effect and the source.
func (e Effect) Validate() error {
	fail := func(format string, args ...any) error {
		return fmt.Errorf("effects: effect %q: %w", e.Name, fmt.Errorf(format, args...))
	}
	switch {
	case e.Name == "":
		return fail("name is empty")
	case e.Budget < 0 || e.Budget > maxCount:
		return fail("budget %d is outside 0 to %d", e.Budget, maxCount)
	case len(e.Sources) == 0 || len(e.Sources) > maxSources:
		return fail("has %d sources, want 1 to %d", len(e.Sources), maxSources)
	}
	peak := 0
	for i := range e.Sources {
		s := &e.Sources[i]
		if s.Name == "" {
			return fail("source %d: name is empty", i)
		}
		if slices.ContainsFunc(e.Sources[:i], func(o Source) bool { return o.Name == s.Name }) {
			return fail("source %q: name is used twice", s.Name)
		}
		if err := s.validate(); err != nil {
			return fail("source %q: %w", s.Name, err)
		}
		if n := s.Look.Shader; strings.HasPrefix(n, "trogon.") && !slices.Contains(StockShaders(), n) &&
			!slices.ContainsFunc(e.Shaders, func(o Shader) bool { return o.Name == n }) {
			return fail("source %q: look.shader: unknown stock shader %q", s.Name, n)
		}
		if e.Flat {
			if err := s.validateFlat(); err != nil {
				return fail("source %q: flat: %w", s.Name, err)
			}
		}
		peak += s.peak()
	}
	if len(e.Glows) > maxSources || len(e.Shaders) > maxSources {
		return fail("has %d glows and %d shaders, want at most %d of each", len(e.Glows), len(e.Shaders), maxSources)
	}
	for i := range e.Glows {
		g := &e.Glows[i]
		if g.Name == "" || slices.ContainsFunc(e.Glows[:i], func(o Glow) bool { return o.Name == g.Name }) {
			return fail("glow %d: name %q is empty or used twice", i, g.Name)
		}
		if err := g.validate(); err != nil {
			return fail("glow %q: %w", g.Name, err)
		}
	}
	for i, s := range e.Shaders {
		if s.Name == "" || slices.ContainsFunc(e.Shaders[:i], func(o Shader) bool { return o.Name == s.Name }) {
			return fail("shader %d: name %q is empty or used twice", i, s.Name)
		}
		if s.WGSL == "" {
			return fail("shader %q: wgsl is empty", s.Name)
		}
	}
	if b := e.budget(); peak > b {
		return fail("up to %d particles live at once, over the budget of %d", peak, b)
	}
	return nil
}

func (e Effect) budget() int {
	if e.Budget == 0 {
		return DefaultBudget
	}
	return e.Budget
}

// within also refuses NaN, which fails every comparison.
func within(v, lo, hi float32) bool { return v >= lo && v <= hi }

// limit is the range of one number or vector of an effect. The path of
// component i of v ends in base+i, or has no index when base is negative.
type limit struct {
	name   string
	base   int
	v      []float32
	lo, hi float32
}

func (s *Source) limits() []limit {
	return []limit{
		{"offset", 0, s.Offset[:], -maxExtent, maxExtent},
		{"shape.radius", -1, []float32{s.Shape.Radius}, 0, maxExtent},
		{"shape.half", 0, s.Shape.Half[:], 0, maxExtent},
		{"shape.hollow", -1, []float32{s.Shape.Hollow}, 0, 1},
		{"shape.angle", -1, []float32{s.Shape.Angle}, 0, math.Pi / 2},
		{"direction", 0, s.Direction[:], -maxExtent, maxExtent},
		{"spread", -1, []float32{s.Spread}, 0, math.Pi},
		{"speed", -1, []float32{s.Speed}, -maxExtent, maxExtent},
		{"acceleration", 0, s.Acceleration[:], -maxExtent, maxExtent},
		{"drag", -1, []float32{s.Drag}, 0, 1000},
		{"wind", 0, s.Wind[:], -maxExtent, maxExtent},
		{"wobble.amplitude", 0, s.Wobble.Amplitude[:], 0, maxExtent},
		{"wobble.frequency", -1, []float32{s.Wobble.Frequency}, 0, 30},
		{"size", 0, s.Size[:], 0, maxExtent},
		{"color", 0, s.Color[:3], 0, maxExtent},
		{"color", 3, s.Color[3:], 0, 1},
		{"vary.lifetime", -1, []float32{s.Vary.Lifetime}, 0, .99},
		{"vary.speed", -1, []float32{s.Vary.Speed}, 0, .99},
		{"vary.size", -1, []float32{s.Vary.Size}, 0, .99},
		{"vary.brightness", -1, []float32{s.Vary.Brightness}, 0, .99},
		{"swirl", -1, []float32{s.Swirl}, -1000, 1000},
		{"spin.angle", -1, []float32{s.Spin.Angle}, 0, math.Pi},
		{"spin.rate", -1, []float32{s.Spin.Rate}, 0, 1000},
		{"stretch", -1, []float32{s.Stretch}, 0, 1000},
		{"look.params", 0, s.Look.Params[:], -maxExtent, maxExtent},
		{"look.light", -1, []float32{s.Look.Light}, 0, 1},
		{"look.scatter", -1, []float32{s.Look.Scatter}, 0, 1},
		{"look.round", -1, []float32{s.Look.Round}, 0, 1},
		{"look.soft", -1, []float32{s.Look.Soft}, 0, maxExtent},
		{"look.heat", -1, []float32{s.Look.Heat}, 0, 100},
		{"look.flipbook.rate", -1, []float32{s.Look.Flipbook.Rate}, 0, 1000},
	}
}

func (l *limit) path(i int) string {
	if l.base < 0 {
		return l.name
	}
	return fmt.Sprintf("%s.%d", l.name, l.base+i)
}

func checkLimits(limits []limit) error {
	for _, l := range limits {
		for i, v := range l.v {
			if !within(v, l.lo, l.hi) {
				return fmt.Errorf("%s: %v is outside %v to %v", l.path(i), v, l.lo, l.hi)
			}
		}
	}
	return nil
}

func (s *Source) validateFlat() error {
	for _, v := range []struct {
		name string
		z    float32
	}{
		{"offset", s.Offset[2]}, {"shape.half", s.Shape.Half[2]}, {"direction", s.Direction[2]},
		{"acceleration", s.Acceleration[2]}, {"wind", s.Wind[2]}, {"wobble.amplitude", s.Wobble.Amplitude[2]},
	} {
		if v.z != 0 {
			return fmt.Errorf("%s: has a depth of %v", v.name, v.z)
		}
	}
	if s.Facing == FaceGround {
		return fmt.Errorf("facing: %q needs depth", s.Facing)
	}
	if s.Floor != nil && s.Swirl != 0 {
		return fmt.Errorf("floor: excludes swirl")
	}
	return nil
}

func (s *Source) validate() error {
	if err := checkLimits(s.limits()); err != nil {
		return err
	}
	if err := s.Look.validate(); err != nil {
		return fmt.Errorf("look.%w", err)
	}
	switch {
	case s.Facing != "" && s.Facing != FaceCamera && s.Facing != FaceGround:
		return fmt.Errorf("facing: unknown %q", s.Facing)
	case s.Stretch != 0 && (s.Facing == FaceGround || s.Spin != Spin{}):
		return fmt.Errorf("stretch: excludes spin and facing the ground")
	}
	for _, t := range []struct {
		name  string
		v, lo uint32
	}{{"duration", s.Duration, 1}, {"pause", s.Pause, 0}, {"prewarm", s.Prewarm, 0}, {"lifetime", s.Lifetime, 1}} {
		if t.v < t.lo || t.v > maxTicks {
			return fmt.Errorf("%s: %d ticks is outside %d to %d", t.name, t.v, t.lo, maxTicks)
		}
	}
	if s.Count < 0 || s.Count > maxCount {
		return fmt.Errorf("count: %d is outside 0 to %d", s.Count, maxCount)
	}
	if s.Count == 0 && len(s.Bursts) == 0 {
		return fmt.Errorf("emits nothing: set count or bursts")
	}
	for i, b := range s.Bursts {
		switch {
		case b.Count < 1 || b.Count > maxCount:
			return fmt.Errorf("bursts[%d].count: %d is outside 1 to %d", i, b.Count, maxCount)
		case b.At >= s.Duration:
			return fmt.Errorf("bursts[%d].at: %d is not before the duration of %d", i, b.At, s.Duration)
		case i > 0 && b.At <= s.Bursts[i-1].At:
			return fmt.Errorf("bursts[%d].at: %d is not after the previous burst", i, b.At)
		}
	}
	if err := s.Shape.validate(); err != nil {
		return err
	}
	if d := s.Direction.Len(); d != 0 && d < 1e-6 {
		return fmt.Errorf("direction: too short to normalise")
	} else if d == 0 && s.Spread != 0 {
		return fmt.Errorf("spread: needs a direction")
	}
	if s.Drag == 0 && s.Wind != (mgl32.Vec3{}) {
		return fmt.Errorf("wind: needs drag")
	}
	if f := s.Floor; f != nil {
		switch a := s.Acceleration; {
		case !within(f.Height, -maxExtent, maxExtent):
			return fmt.Errorf("floor.height: %v is outside %v to %v", f.Height, -maxExtent, maxExtent)
		case !within(f.Bounce, 0, 1):
			return fmt.Errorf("floor.bounce: %v is outside 0 to 1", f.Bounce)
		case !within(f.Friction, 0, 1):
			return fmt.Errorf("floor.friction: %v is outside 0 to 1", f.Friction)
		case f.Kill && (f.Bounce != 0 || f.Friction != 0):
			return fmt.Errorf("floor: kill excludes bounce and friction")
		case a[1] >= 0 || a[0] != 0 || a[2] != 0:
			return fmt.Errorf("floor: needs an acceleration straight down, not %v", a)
		case s.Drag != 0 || s.Wobble != (Wobble{}):
			return fmt.Errorf("floor: excludes drag and wobble")
		}
	}
	if err := checkSizeKeys("size_over", s.SizeOver); err != nil {
		return err
	}
	for i, k := range s.ColorOver {
		for j, v := range k.Color {
			if !within(v, 0, maxExtent) || j == 3 && v > 1 {
				return fmt.Errorf("color_over[%d].color: %v is out of range", i, k.Color)
			}
		}
		if err := keyOrder("color_over", i, k.At, i > 0 && !(k.At > s.ColorOver[max(i, 1)-1].At)); err != nil {
			return err
		}
	}
	return nil
}

func checkSizeKeys(curve string, keys []SizeKey) error {
	for i, k := range keys {
		if !within(k.Scale, 0, maxExtent) {
			return fmt.Errorf("%s[%d].scale: %v is outside 0 to %v", curve, i, k.Scale, maxExtent)
		}
		if err := keyOrder(curve, i, k.At, i > 0 && !(k.At > keys[max(i, 1)-1].At)); err != nil {
			return err
		}
	}
	return nil
}

func keyOrder(curve string, i int, at float32, behind bool) error {
	if !within(at, 0, 1) {
		return fmt.Errorf("%s[%d].at: %v is outside 0 to 1", curve, i, at)
	}
	if behind {
		return fmt.Errorf("%s[%d].at: %v is not after the previous key", curve, i, at)
	}
	return nil
}

func (s Shape) validate() error {
	used := map[string]Shape{
		"": {}, Point: {}, Sphere: {Radius: 1, Hollow: 1}, Box: {Half: mgl32.Vec3{1, 1, 1}},
		Disc: {Radius: 1, Hollow: 1}, Cone: {Radius: 1, Hollow: 1, Angle: 1},
	}
	u, ok := used[s.Kind]
	switch {
	case !ok:
		return fmt.Errorf("shape.kind: unknown kind %q", s.Kind)
	case s.Radius != 0 && u.Radius == 0:
		return fmt.Errorf("shape.radius: not used by kind %q", s.Kind)
	case s.Half != (mgl32.Vec3{}) && u.Half[0] == 0:
		return fmt.Errorf("shape.half: not used by kind %q", s.Kind)
	case s.Hollow != 0 && u.Hollow == 0:
		return fmt.Errorf("shape.hollow: not used by kind %q", s.Kind)
	case s.Angle != 0 && u.Angle == 0:
		return fmt.Errorf("shape.angle: not used by kind %q", s.Kind)
	}
	return nil
}

func (s *Source) period() uint64   { return uint64(s.Duration) + uint64(s.Pause) }
func (s *Source) maxLife() float64 { return float64(s.Lifetime) * (1 + float64(s.Vary.Lifetime)) }

func (s *Source) perCycle() int {
	n := s.Count
	for _, b := range s.Bursts {
		n += b.Count
	}
	return n
}

// peak bounds the particles alive at once: the most that can be born in a
// window as long as the longest life.
func (s *Source) peak() int {
	life, per := uint64(math.Ceil(s.maxLife())), s.perCycle()
	full, rest := life/s.period(), life%s.period()
	stream := uint64(s.Count)*min(rest, uint64(s.Duration))/uint64(s.Duration) + 1
	partial := min(uint64(per), stream+uint64(per-s.Count))
	n := full*uint64(per) + partial
	if s.Loops > 0 {
		n = min(n, uint64(s.Loops)*uint64(per))
	}
	return int(min(n, math.MaxInt32))
}
