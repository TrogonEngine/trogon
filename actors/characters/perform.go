package characters

import (
	"fmt"
	"math"
	"slices"
	"sort"
	"time"

	"github.com/trogonengine/trogon/foundation/core/exact"
)

// Layer names a morph source in a performance.
type Layer string

const (
	// LayerExpression holds the tracked expression morphs at their keyed values.
	LayerExpression Layer = "expression"
	// LayerSpeech owns the mouth while a viseme cue is active.
	LayerSpeech Layer = "speech"
	// LayerBlink closes the blink morph during each blink.
	LayerBlink Layer = "blink"
)

// DefaultOrder lets speech override expression on the mouth and blinks
// override both on the lids.
var DefaultOrder = []Layer{LayerExpression, LayerSpeech, LayerBlink}

// Script describes one character performance. All times are absolute from
// the start of the performance, normally the speech audio cursor.
type Script struct {
	Expression []Track `json:"expression,omitempty"`
	Speech     Speech  `json:"speech"`
	Blink      Blink   `json:"blink"`
	Gaze       Gaze    `json:"gaze"`
	// Order lists every morph layer from lowest to highest precedence. A
	// higher layer replaces lower values on the morphs it drives, while it is
	// active. Nil means DefaultOrder.
	Order []Layer `json:"order,omitempty"`
}

// Cue starts a viseme at its weight. An empty viseme is rest: the mouth
// returns to lower layers. A cue holds until the next one.
type Cue struct {
	At     time.Duration `json:"at_ns"`
	Viseme string        `json:"viseme,omitempty"`
	Weight float64       `json:"weight,omitempty"`
}

// Speech is a timed viseme track. While a viseme is active speech drives all
// visemes in the track plus Mouth, such as a smile that would fight the lips.
// Each cue crossfades from the previous one over Blend, which must not exceed
// the spacing between cues.
type Speech struct {
	Cues  []Cue         `json:"cues,omitempty"`
	Blend time.Duration `json:"blend_ns,omitempty"`
	Mouth []string      `json:"mouth,omitempty"`
}

// Blink closes Morph over Close and reopens it over Open from each start.
// Blinks must not overlap.
type Blink struct {
	Morph  string          `json:"morph,omitempty"`
	Starts []time.Duration `json:"starts_ns,omitempty"`
	Close  time.Duration   `json:"close_ns,omitempty"`
	Open   time.Duration   `json:"open_ns,omitempty"`
}

// Angles are radians. Yaw turns toward the character's left and pitch up.
type Angles struct {
	Yaw   float64 `json:"yaw"`
	Pitch float64 `json:"pitch"`
}

// Look aims at a target point relative to the head pivot in the character's
// glTF frame: +Y up, +Z forward and +X to the character's left. Targets
// interpolate linearly between looks and hold outside them.
type Look struct {
	At     time.Duration `json:"at_ns"`
	Target [3]float64    `json:"target"`
}

// Gaze turns the eyes first, up to Eyes, and the head only for the remainder,
// up to Head. Limits are maximum magnitudes.
type Gaze struct {
	Looks []Look `json:"looks,omitempty"`
	Eyes  Angles `json:"eyes"`
	Head  Angles `json:"head"`
}

// Frame is one sampled face. Eyes are relative to the head and Head is an
// offset for the body's head joint, so body motion itself is never edited.
type Frame struct {
	Weights    []Weight
	Eyes, Head Angles
}

// Performance is immutable. Sampling depends only on the cursor, so replays,
// seeks and pauses give bit-identical frames for the same time.
type Performance struct {
	expr   *Clip
	order  []Layer
	cues   []cue
	mouth  []int
	blend  time.Duration
	blink  int
	blinks []time.Duration
	close  time.Duration
	open   time.Duration
	gaze   Gaze
}

type cue struct {
	at     time.Duration
	morph  int // -1 is rest
	weight float64
}

// Perform compiles a script for this character.
func (c *Character) Perform(s Script) (*Performance, error) {
	expr, err := c.Compile(s.Expression)
	if err != nil {
		return nil, err
	}
	p := &Performance{expr: expr, order: slices.Clone(s.Order), blend: s.Speech.Blend, blink: -1}
	if p.order == nil {
		p.order = slices.Clone(DefaultOrder)
	}
	if sorted := slices.Sorted(slices.Values(p.order)); !slices.Equal(sorted, []Layer{LayerBlink, LayerExpression, LayerSpeech}) {
		return nil, fmt.Errorf("order %v must list expression, speech and blink once", s.Order)
	}
	if err := p.speech(c, s.Speech); err != nil {
		return nil, err
	}
	if err := p.blinking(c, s.Blink); err != nil {
		return nil, err
	}
	if err := p.looks(s.Gaze); err != nil {
		return nil, err
	}
	return p, nil
}

func (c *Character) control(name string) (int, error) {
	i, ok := slices.BinarySearch(c.controls, name)
	if !ok {
		return -1, fmt.Errorf("unknown morph %q", name)
	}
	return i, nil
}

func (p *Performance) speech(c *Character, s Speech) error {
	if s.Blend < 0 {
		return fmt.Errorf("negative speech blend")
	}
	mouth := map[int]bool{}
	for _, name := range s.Mouth {
		i, err := c.control(name)
		if err != nil {
			return err
		}
		mouth[i] = true
	}
	for j, k := range s.Cues {
		if k.At < 0 || j > 0 && k.At-s.Cues[j-1].At < max(s.Blend, 1) {
			return fmt.Errorf("cue %d is negative or closer than the blend to the previous cue", j)
		}
		next := cue{at: k.At, morph: -1}
		switch {
		case k.Viseme == "" && k.Weight != 0:
			return fmt.Errorf("rest cue %d has a weight", j)
		case k.Viseme != "":
			i, err := c.control(k.Viseme)
			if err != nil {
				return err
			}
			if !validWeight(k.Weight) {
				return fmt.Errorf("invalid weight on cue %d", j)
			}
			next.morph, next.weight, mouth[i] = i, k.Weight, true
		}
		p.cues = append(p.cues, next)
	}
	for i := range mouth {
		p.mouth = append(p.mouth, i)
	}
	slices.Sort(p.mouth)
	return nil
}

func (p *Performance) blinking(c *Character, b Blink) error {
	if b.Morph == "" && len(b.Starts) == 0 {
		return nil
	}
	i, err := c.control(b.Morph)
	if err != nil {
		return err
	}
	if b.Close <= 0 || b.Open <= 0 {
		return fmt.Errorf("blink close and open times must be positive")
	}
	for j, at := range b.Starts {
		if at < 0 || j > 0 && at-b.Starts[j-1] < b.Close+b.Open {
			return fmt.Errorf("blink %d is negative or overlaps the previous one", j)
		}
	}
	p.blink, p.blinks, p.close, p.open = i, slices.Clone(b.Starts), b.Close, b.Open
	return nil
}

func (p *Performance) looks(g Gaze) error {
	for _, a := range []float64{g.Eyes.Yaw, g.Eyes.Pitch, g.Head.Yaw, g.Head.Pitch} {
		if !(a >= 0 && a <= math.Pi) {
			return fmt.Errorf("gaze limits must be between 0 and pi")
		}
	}
	for j, l := range g.Looks {
		if l.At < 0 || j > 0 && l.At <= g.Looks[j-1].At {
			return fmt.Errorf("look %d is negative or out of order", j)
		}
		for _, v := range l.Target {
			if math.IsNaN(v) || math.IsInf(v, 0) {
				return fmt.Errorf("look %d has a non-finite target", j)
			}
		}
		if l.Target == [3]float64{} {
			return fmt.Errorf("look %d targets the head pivot", j)
		}
	}
	p.gaze = Gaze{Looks: slices.Clone(g.Looks), Eyes: g.Eyes, Head: g.Head}
	return nil
}

// Sample evaluates the performance at the cursor, reusing dst.Weights when
// capacity permits. Weights are in morph name order.
func (p *Performance) Sample(at time.Duration, dst *Frame) {
	dst.Weights = append(dst.Weights[:0], p.expr.base...)
	for _, layer := range p.order {
		switch layer {
		case LayerExpression:
			p.expr.apply(at, dst.Weights)
		case LayerSpeech:
			p.sampleSpeech(at, dst.Weights)
		case LayerBlink:
			p.sampleBlink(at, dst.Weights)
		}
	}
	dst.Eyes, dst.Head = p.sampleGaze(at)
}

// mix rounds the product by itself, so that no platform fuses it with the
// sum and gets other bits.
func mix(a, b, t float64) float64 { return a + float64((b-a)*t) }

// Length is the cursor from which on the frame no longer changes: when the
// last key, crossfade, blink and look are over.
func (p *Performance) Length() time.Duration {
	var end time.Duration
	until := func(at, more time.Duration) {
		if at > math.MaxInt64-more {
			at, more = math.MaxInt64, 0
		}
		end = max(end, at+more)
	}
	for _, keys := range p.expr.keys {
		if n := len(keys); n > 0 {
			until(keys[n-1].At, 0)
		}
	}
	if n := len(p.cues); n > 0 {
		until(p.cues[n-1].at, p.blend)
	}
	if n := len(p.blinks); n > 0 {
		until(p.blinks[n-1], p.close+p.open)
	}
	if n := len(p.gaze.Looks); n > 0 {
		until(p.gaze.Looks[n-1].At, 0)
	}
	return end
}

func (p *Performance) sampleSpeech(at time.Duration, w []Weight) {
	j := sort.Search(len(p.cues), func(j int) bool { return p.cues[j].at > at }) - 1
	if j < 0 {
		return
	}
	cur, f := p.cues[j], 1.0
	if d := at - cur.at; d < p.blend {
		f = float64(d) / float64(p.blend)
	}
	for _, m := range p.mouth {
		below := w[m].Value
		v := cur.drive(m, below)
		if f < 1 {
			prev := below
			if j > 0 {
				prev = p.cues[j-1].drive(m, below)
			}
			v = mix(prev, v, f)
		}
		w[m].Value = v
	}
}

// drive is the value a cue gives a mouth morph above a lower layer's value.
func (c cue) drive(m int, below float64) float64 {
	switch {
	case c.morph < 0:
		return below
	case c.morph == m:
		return c.weight
	}
	return 0
}

func (p *Performance) sampleBlink(at time.Duration, w []Weight) {
	j := sort.Search(len(p.blinks), func(j int) bool { return p.blinks[j] > at }) - 1
	if j < 0 {
		return
	}
	var closed float64
	switch d := at - p.blinks[j]; {
	case d < p.close:
		closed = float64(d) / float64(p.close)
	case d < p.close+p.open:
		closed = 1 - float64(d-p.close)/float64(p.open)
	default:
		return
	}
	w[p.blink].Value = mix(w[p.blink].Value, 1, closed)
}

func (p *Performance) sampleGaze(at time.Duration) (eyes, head Angles) {
	looks := p.gaze.Looks
	if len(looks) == 0 {
		return
	}
	j := sort.Search(len(looks), func(j int) bool { return looks[j].At >= at })
	var v [3]float64
	switch {
	case j == 0:
		v = looks[0].Target
	case j == len(looks):
		v = looks[j-1].Target
	default:
		a, b := looks[j-1], looks[j]
		t := float64(at-a.At) / float64(b.At-a.At)
		for i := range v {
			v[i] = mix(a.Target[i], b.Target[i], t)
		}
	}
	want := Angles{Yaw: exact.Atan2(v[0], v[2]), Pitch: exact.Atan2(v[1], exact.Hypot(v[0], v[2]))}
	eyes = Angles{clamp(want.Yaw, p.gaze.Eyes.Yaw), clamp(want.Pitch, p.gaze.Eyes.Pitch)}
	head = Angles{clamp(want.Yaw-eyes.Yaw, p.gaze.Head.Yaw), clamp(want.Pitch-eyes.Pitch, p.gaze.Head.Pitch)}
	return eyes, head
}

func clamp(v, limit float64) float64 { return max(-limit, min(limit, v)) }

// Body samples skeletal motion into a caller-owned pose P, such as joint
// matrices from the animation module. It must depend only on the cursor so
// replays match.
type Body[P any] interface {
	Pose(at time.Duration, dst P) P
}

// Performer drives a face performance and body motion from one cursor. The
// body pose passes through unchanged; apply Frame.Head on top of it.
type Performer[P any] struct {
	Face *Performance
	Body Body[P]
}

// Sample fills face and returns the body pose for the same cursor.
func (p Performer[P]) Sample(at time.Duration, face *Frame, body P) P {
	p.Face.Sample(at, face)
	return p.Body.Pose(at, body)
}
