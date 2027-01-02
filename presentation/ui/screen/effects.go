package screen

import (
	"context"
	"math"
	"path"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/trogonengine/trogon/presentation/ui/drawing/primitives"
	"github.com/trogonengine/trogon/presentation/ui/drawing/textfx"
	"github.com/trogonengine/trogon/presentation/ui/drawing/textfx/looks"
	"github.com/trogonengine/trogon/presentation/ui/state"
	"github.com/trogonengine/trogon/presentation/ui/widget"
)

// role is where a node may stand.
type role uint8

const (
	noRole role = iota // it has a mistake
	widgetRole
	effectRole
)

// role looks through forms for what a node makes.
func (b *builder) role(n *Node, s *scope) role {
	for range maxDepth {
		if t := b.typeOf(n, s); t != nil {
			if t.IsEffect() {
				return effectRole
			}
			return widgetRole
		}
		f := b.form(n, s)
		if f == nil || f.root == nil {
			return noRole
		}
		n, s = f.root, &scope{file: f.file}
	}
	return noRole
}

// effect is an effect or a look of a text, with the values it is made from.
type effect struct {
	t *Type
	a *Args
}

// make returns what it stands for on a text of a font size. It reports
// mistakes.
func (e effect) make(size float32) []textfx.Effect {
	if k := e.t.look; k != nil {
		scale := e.a.Number("scale", 1)
		if scale < 0 && e.a.values["scale"].Kind == Number {
			e.a.Failf("scale", "scale cannot be less than 0")
		}
		if scale <= 0 {
			return nil
		}
		return k.Effects(size*scale, e.a.String("preset"), settings(k, e.a))
	}
	if fx := e.t.Effect(e.a); fx != nil {
		return []textfx.Effect{fx}
	}
	return nil
}

// settings returns what a file sets of a look. Numbers of the program may be
// out of range for a moment, and then the look limits them.
func settings(k *looks.Look, a *Args) looks.Settings {
	s := looks.Settings{}
	for _, o := range k.Options {
		if !a.Has(o.Name) {
			continue
		}
		switch o.Kind {
		case looks.Number:
			v := a.Number(o.Name, 0)
			if a.values[o.Name].Kind == Number && (v < o.Min || v > o.Max) {
				a.Failf(o.Name, "%s must be from %v to %v, not %v", o.Name, o.Min, o.Max, v)
			}
			s[o.Name] = v
		case looks.Color:
			s[o.Name], _ = a.Color(o.Name)
		case looks.Switch:
			s[o.Name] = a.Bool(o.Name, false)
		case looks.Choice:
			s[o.Name] = a.String(o.Name)
		}
	}
	return s
}

// effects returns the effects that nodes stand for, in painting order.
func (b *builder) effects(of *Node, kids []*Node, s *scope) []effect {
	var all []effect
	for _, n := range kids {
		switch b.role(n, s) {
		case noRole:
			b.node(n, s, false) // says why
		case widgetRole:
			b.failf(s, n.Pos, "%s takes only effects inside, such as Shadow, and %s is a widget", of.Type, n.Type)
		case effectRole:
			all = append(all, b.effect(n, s)...)
		}
	}
	return all
}

func (b *builder) effect(n *Node, s *scope) []effect {
	t := b.typeOf(n, s)
	if t == nil {
		inner, a := b.enter(n, s, b.form(n, s), &Type{Name: n.Type, group: true})
		if inner == nil {
			return nil
		}
		defer func() { b.depth-- }()
		if a.bad {
			return nil
		}
		return b.effect(b.form(n, s).root, inner)
	}
	before := b.fails
	a := b.args(n, s, t)
	if t.group {
		return b.effects(n, a.kids, s)
	}
	if len(a.kids) > 0 {
		b.failf(s, a.kids[0].Pos, "%s cannot have anything inside", n.Type)
	}
	if b.fails > before {
		return nil
	}
	e := effect{t, a}
	e.make(sampleSize) // reports mistakes
	a.quiet = true
	return []effect{e}
}

// sampleSize is the font size of a text that shows effects.
const sampleSize = 96

// sample shows effects that are the outermost of a file on a text.
func (b *builder) sample(n *Node, s *scope) widget.Widget {
	before := b.fails
	fx := b.effect(n, s)
	if b.fails > before {
		return nil
	}
	name := strings.TrimSuffix(path.Base(b.name), Ext)
	text := primitives.Text(name).FontSize(sampleSize).Bold().Color(b.Look.Colors["onSurface"])
	text.EffectsSignal(b.follows(fx, func() float32 { return sampleSize }))
	w := primitives.Sized(text, primitives.Extent{}, primitives.Extent{}).Anchor(primitives.AnchorCenter)
	b.view.nodes[text], b.view.nodes[w], b.view.widgets[n] = n, n, w
	return w
}

// Effects returns the effects inside a widget with [EffectChildren], which
// follow the values of the program, or nil if there are none. fontSize returns
// the font size of their text, which looks grow with.
func (a *Args) Effects(fontSize func() float32) state.ReadonlySignal[[]textfx.Effect] {
	if len(a.effects) == 0 {
		return nil
	}
	return a.b.follows(a.effects, fontSize)
}

// live is a value of the program of any type.
type live struct {
	get    func() any
	follow func(fn func()) state.Unsubscribe
}

func liveOf[T any](s state.ReadonlySignal[T]) live {
	return live{func() any { return s.Get() }, func(fn func()) state.Unsubscribe { return s.SubscribeForever(func(T) { fn() }) }}
}

// lives returns the values that the properties of an effect name.
func (a *Args) lives(t *Type) []live {
	var all []live
	for _, p := range t.Props {
		if _, ok := a.data(p.Name); !ok {
			continue
		}
		switch p.Kind {
		case KindNumber:
			all = append(all, liveOf(a.LiveNumber(p.Name, 0)))
		case KindBool:
			all = append(all, liveOf(a.LiveBool(p.Name, false)))
		case KindText:
			all = append(all, liveOf(a.LiveText(p.Name, -1)))
		case KindColor:
			if s, ok := a.LiveColor(p.Name); ok {
				all = append(all, liveOf(s))
			}
		}
	}
	return all
}

// liveEffects is a signal of effects. It makes new ones only after a value
// has changed, so that a text can tell that nothing has.
type liveEffects struct {
	from   []effect
	size   func() float32 // of the font
	values []live

	mu   sync.Mutex
	made []textfx.Effect
	of   []any
}

func (b *builder) follows(from []effect, size func() float32) *liveEffects {
	l := &liveEffects{from: from, size: size}
	for _, e := range from {
		l.values = append(l.values, e.a.lives(e.t)...)
		if e.t.look != nil {
			b.view.looks[e.a.node] = func() []textfx.Effect { return e.make(size()) }
		}
	}
	return l
}

func (l *liveEffects) Get() []textfx.Effect {
	l.mu.Lock()
	defer l.mu.Unlock()
	size := l.size()
	now := make([]any, len(l.values), len(l.values)+1)
	for i, v := range l.values {
		now[i] = v.get()
	}
	now = append(now, size)
	if l.made != nil && slices.Equal(now, l.of) {
		return l.made
	}
	l.of, l.made = now, make([]textfx.Effect, 0, len(l.from))
	for _, e := range l.from {
		l.made = append(l.made, e.make(size)...)
	}
	return l.made
}

func (l *liveEffects) SubscribeForever(fn func([]textfx.Effect)) state.Unsubscribe {
	all := make([]state.Unsubscribe, 0, len(l.values))
	for _, v := range l.values {
		all = append(all, v.follow(func() { fn(l.Get()) }))
	}
	return func() {
		for _, stop := range all {
			stop()
		}
	}
}

func (l *liveEffects) Subscribe(ctx context.Context, fn func([]textfx.Effect)) state.Unsubscribe {
	stop := l.SubscribeForever(fn)
	done := context.AfterFunc(ctx, stop)
	return func() { done(); stop() }
}

const paintSolid = 3 // how many of paintProps every paint has

// paintProps are the properties of a [textfx.Paint]. An effect that has an
// angle or a speed of its own calls those of the colors differently.
//
//nolint:goconst // a table
func paintProps(angle, speed string) []Prop {
	return []Prop{
		{Name: "color", Kind: KindColor, Live: true, Doc: "One color. The default is the color of the text, black for a Shadow and white for a Shine."},
		{Name: "colors", Kind: KindColors, Doc: "Colors that run into each other, instead of color."},
		{Name: "stops", Kind: KindNumbers, Doc: "Where each of the colors is, from 0 to 1. Without it they are spaced evenly."},
		{Name: speed, Kind: KindNumber, Doc: "Moves the colors, in runs per second."},
		{Name: angle, Kind: KindNumber, Live: true, Doc: "The direction of linear colors and the start of sweep. 0 is to the right and 90 down."},
		{Name: "kind", Kind: KindChoice, Choices: []string{"linear", "radial", "sweep", "contour"},
			Doc: "How the colors lie: across the text, from its middle, around it, or along the edge of the letters. The default is linear."},
		{Name: "perLetter", Kind: KindBool, Doc: "Whether each letter has all the colors."},
	}
}

// colorDoc replaces what is said of the default color of paintProps.
func colorDoc(props []Prop, doc string) []Prop {
	props[0].Doc = doc
	return props
}

// paint reads the paintProps.
func paint(a *Args, angle, speed string) textfx.Paint {
	p := textfx.Paint{
		Colors: a.Colors("colors"), Stops: a.Numbers("stops"), Kind: choice[textfx.Kind](a, "kind"),
		Angle: a.Number(angle, 0), PerLetter: a.Bool("perLetter", false), Speed: a.Number(speed, 0),
	}
	if c, ok := a.Color("color"); ok {
		if len(p.Colors) > 0 {
			a.Failf("colors", "use color or colors, not both")
		}
		p.Colors = []widget.Color{c}
	}
	checkStops(a, "stops", p)
	return p
}

// checkStops reports stops that do not fit the colors of a paint.
func checkStops(a *Args, prop string, p textfx.Paint) {
	if a.Has(prop) && len(p.Stops) != len(p.Colors) {
		a.Failf(prop, "%s needs a number for each of the colors, %d instead of %d", prop, len(p.Colors), len(p.Stops))
	}
	if n := len(p.Stops); n > 0 && (p.Stops[0] < 0 || p.Stops[n-1] > 1 || !slices.IsSorted(p.Stops)) {
		a.Failf(prop, "%s must go up, from 0 to 1", prop)
	}
}

// strength reads a number of which 0 means the default in textfx, but none in
// a file.
func strength(a *Args, prop string) float32 {
	if !a.Has(prop) {
		return 0
	}
	if v := a.Number(prop, 0); v > 0 {
		return v
	}
	return -1
}

func seed(a *Args) uint32 {
	v := float64(a.Number("seed", 0))
	if v < 0 || v > 1<<24 || v != math.Trunc(v) {
		a.Failf("seed", "seed must be a whole number from 0")
		return 0
	}
	return uint32(v)
}

const maxEchoes = 16

// echoes reads how many copies an Echo has. As with strength, none is less than
// 0 in textfx.
func echoes(a *Args) int {
	if !a.Has("count") {
		return 0
	}
	v := a.Number("count", 0)
	if v < 0 || v > maxEchoes || v != float32(int(v)) {
		a.Failf("count", "count must be a whole number from 0 to %d", maxEchoes)
		return 0
	}
	if v == 0 {
		return -1
	}
	return int(v)
}

// The words of a file for the constants of textfx, in their order.
var (
	motions = []string{"wave", "shake", "swing", "bounce", "breathe", "nod", "jitter", "ripple", "grow", "shrink", "explode", "bloom",
		"jelly", "float", "flip"}
	entrances = []string{"fade", "rise", "drop", "zoom", "type", "focus", "spring", "turn", "scatter", "swirl"}
	grains    = []string{"sparkles", "sparks", "snow", "confetti", "bubbles", "dust", "petals"}
)

// effectTypes are the effects of package textfx.
func effectTypes() []*Type { //nolint:funlen,maintidx // a table
	number := func(name, doc string) Prop { return Prop{Name: name, Kind: KindNumber, Doc: doc} }
	live := func(name, doc string) Prop { return Prop{Name: name, Kind: KindNumber, Live: true, Doc: doc} }
	inner := func(doc string) Prop { return Prop{Name: "inner", Kind: KindBool, Doc: doc} }
	seedProp := number("seed", "Another whole number gives another pattern.")
	speed := number("speed", "How fast it moves. The default is 1, and 0 stands still.")
	return []*Type{
		{Name: "Effects", Example: `Effects { Shadow { y: 2; blur: 4; color: "#0008" } }`, Doc: "Several effects, for a file that other files use as one.", Children: EffectChildren, group: true},
		{Name: "Fill", Example: `Fill { colors: ["#fff3b0", "#ff8a00"]; angle: 90 }`, Doc: "Paints the letters. Text without it has its own color.",
			Props:  paintProps("angle", "speed"),
			Effect: func(a *Args) textfx.Effect { return textfx.Fill{Paint: paint(a, "angle", "speed")} }},
		{Name: "Outline", Example: `Outline { width: 2; color: "#000" }`, Doc: "A line around the letters, or in them.",
			Props: props([]Prop{
				live("width", "How thick it is. The default is 2."),
				live("offset", "Distance from the edge of the letters. Less than 0 is inside."),
				live("soft", "Blur of the line."),
			}, paintProps("angle", "speed")),
			Effect: func(a *Args) textfx.Effect {
				return textfx.Outline{Width: a.Number("width", 2), Offset: a.Number("offset", 0), Soft: a.Number("soft", 0), Paint: paint(a, "angle", "speed")}
			}},
		{Name: "Shadow", Example: `Shadow { y: 4; blur: 6; color: "#0008" }`, Doc: "The shape of the letters behind them.",
			Props: props([]Prop{
				live("x", "Distance to the right."), live("y", "Distance down."), live("blur", "How soft it is."),
				live("spread", "How much larger than the letters it is."),
				inner("Whether it falls on the letters, from their edge."),
			}, paintProps("angle", "speed")),
			Effect: func(a *Args) textfx.Effect {
				return textfx.Shadow{X: a.Number("x", 0), Y: a.Number("y", 0), Blur: a.Number("blur", 0), Spread: a.Number("spread", 0),
					Inner: a.Bool("inner", false), Paint: paint(a, "angle", "speed")}
			}},
		{Name: "Glow", Example: `Glow { size: 12; color: "#3df" }`, Doc: "Light around the letters.",
			Props: props([]Prop{
				live("size", "How far it reaches. The default is 8."),
				live("strength", "How bright it is. The default is 1."),
				live("heat", "How white the light is next to the letters, from 0 to 1."),
				inner("Whether it shines into the letters instead."),
				live("flicker", "How much it flickers, from 0 to 1."),
				live("pulse", "How much it swells and fades, from 0 to 1."),
				number("speed", "How often it swells per second. The default is 1, and 0 stands still."),
			}, paintProps("angle", "colorSpeed")),
			Effect: func(a *Args) textfx.Effect {
				e := textfx.Glow{Size: a.Number("size", 8), Strength: strength(a, "strength"), Heat: a.Number("heat", 0), Inner: a.Bool("inner", false),
					Flicker: a.Number("flicker", 0), Pulse: a.Number("pulse", 0), Speed: a.Number("speed", 1), Paint: paint(a, "angle", "colorSpeed")}
				if e.Speed <= 0 { // stands still
					e.Flicker, e.Pulse = 0, 0
				}
				return e
			}},
		{Name: "Bevel", Example: `Bevel { depth: 3; light: 225 }`, Doc: "A raised edge that light falls on.",
			Props: []Prop{
				live("depth", "How far the edge reaches into the letters. The default is 2."),
				number("round", "From 0 for a flat edge to 1 for a round one."),
				live("light", "Where the light comes from: 0 is the right, 90 below and 270 above."),
				live("elevation", "How high the light stands, from 0 to 90. The default is 45."),
				live("shine", "How strong the bright spots are, from 0 to 1."),
				{Name: "sunken", Kind: KindBool, Doc: "Whether the letters are pressed in."},
				{Name: "highlight", Kind: KindColor, Live: true, Doc: "Color of the light. The default is white."},
				{Name: "shade", Kind: KindColor, Live: true, Doc: "Color of the shadow. The default is black."},
				live("soft", "How round the folds are where the edges meet."),
				{Name: wordMirror, Kind: KindColors, Doc: "What the edges reflect, as metal does: colors from above the text to below it."},
				{Name: "mirrorStops", Kind: KindNumbers, Doc: "Where each color of the mirror is, from 0 to 1."},
				number("mirrorSpeed", "Moves the colors of the mirror, in runs per second."),
			},
			Effect: func(a *Args) textfx.Effect {
				e := textfx.Bevel{Depth: a.Number("depth", 2), Round: a.Number("round", 0), Light: a.Number("light", 0), Elevation: strength(a, "elevation"),
					Shine: a.Number("shine", 0), Sunken: a.Bool("sunken", false), Soft: a.Number("soft", 0),
					Mirror: textfx.Paint{Colors: a.Colors(wordMirror), Stops: a.Numbers("mirrorStops"), Speed: a.Number("mirrorSpeed", 0)}}
				checkStops(a, "mirrorStops", e.Mirror)
				e.Highlight, _ = a.Color("highlight")
				e.Shade, _ = a.Color("shade")
				return e
			}},
		{Name: "Extrude", Example: `Extrude { depth: 8; angle: 60; color: "#531"; shade: 0.5 }`, Doc: "Solid sides, as if the letters were cut out of a board.",
			Props: props([]Prop{
				live("depth", "How thick the letters are. The default is 6."),
				live("angle", "The direction in which the sides go back. 0 is to the right and 90 down."),
				live("shade", "How dark the sides away from the light are, from 0 to 1."),
				live("spread", "How much larger than the letters the board is, so that an outline can stand on it."),
			}, paintProps("", "speed")[:paintSolid+1]),
			Effect: func(a *Args) textfx.Effect {
				return textfx.Extrude{Depth: a.Number("depth", 6), Angle: a.Number("angle", 0), Shade: a.Number("shade", 0), Spread: a.Number("spread", 0), Paint: paint(a, "", "speed")}
			}},
		{Name: "Pattern", Example: `Pattern { figure: stripes; size: 8; angle: 45; color: "#0004" }`, Doc: "A figure in the letters.",
			Props: props([]Prop{
				{Name: "figure", Kind: KindChoice, Choices: []string{"stripes", "dots", "checks", "noise"}, Doc: "The default is stripes."},
				live("size", "Size of one repetition. The default is 8."),
				live("amount", "How much is painted, from 0 to 1. The default is 0.5."),
				live("angle", "The direction of the figure."),
				live("soft", "Blur of its edges."),
				number("speed", "How many repetitions it moves per second."),
			}, paintProps("colorAngle", "colorSpeed")),
			Effect: func(a *Args) textfx.Effect {
				return textfx.Pattern{Figure: choice[textfx.Figure](a, "figure"), Size: strength(a, "size"), Amount: strength(a, "amount"), Angle: a.Number("angle", 0),
					Soft: a.Number("soft", 0), Speed: a.Number("speed", 0), Paint: paint(a, "colorAngle", "colorSpeed")}
			}},
		{Name: "Shine", Example: `Shine { every: 3; angle: 20; color: "#fff" }`, Doc: "A band of light across the letters.",
			Props: props([]Prop{
				live("width", "Width of the band. The default is the height of the text."),
				live("angle", "How much the band leans. 0 is upright."),
				number("every", "Seconds from one pass to the next. Without it the band stands still."),
				live("at", "Where a band that stands still is, from 0 at the left to 1 at the right."),
			}, paintProps("colorAngle", "speed")),
			Effect: func(a *Args) textfx.Effect {
				return textfx.Shine{Width: strength(a, "width"), Angle: a.Number("angle", 0), Every: time.Duration(float64(a.Number("every", 0)) * float64(time.Second)),
					At: a.Number("at", 0), Paint: paint(a, "colorAngle", "speed")}
			}},
		{Name: "Move", Example: `Move { motion: wave; size: 4 }`, Doc: "Moves each letter, with all effects on it.",
			Props: []Prop{
				{Name: "motion", Kind: KindChoice, Choices: motions,
					Doc: "wave is up and down, shake and jitter are small, swing turns around the baseline, bounce is as a ball, breathe and ripple grow and shrink, nod tips the whole text, grow and shrink swell it, explode lets letters fly apart, bloom opens them, jelly squashes them, float is slow, and flip turns them as cards. The default is wave."},
				live("size", "How far: in pixels, in degrees for swing, nod and flip, where 360 is a whole turn, and in percent for breathe, ripple, grow, shrink, bloom and jelly. The default is 4, which is little for flip, explode and bloom."),
				number("speed", "Times per second. The default is 1, and 0 stands still."),
				number("delay", "From one letter to the next, as a part of a turn. The default is 0.1."),
				number("every", "Seconds from the start of one play to the next, with a rest between them. Without it the motion goes on and on."),
			},
			Effect: func(a *Args) textfx.Effect {
				e := textfx.Move{Motion: textfx.Motion(a.Choice("motion", 0)), Size: a.Number("size", 4), Speed: a.Number("speed", 1), Delay: delay(a), //nolint:gosec // there are few choices
					Every: time.Duration(math.Round(float64(a.Number("every", 0))*1000)) * time.Millisecond}
				if e.Speed == 0 {
					return nil // stands still, which 0 does not mean in textfx
				}
				return e
			}},
		{Name: "Reveal", Example: `Reveal { entrance: rise; amount: 1 }`, Doc: "Shows the letters one after the other.",
			Props: []Prop{
				{Name: "entrance", Kind: KindChoice, Choices: entrances,
					Doc: "How a letter appears: rise and spring from below, drop from above, zoom from a point, type at once, focus from a blur, turn as a card, scatter from all over, and swirl on a spiral. The default is fade."},
				live("amount", "How much of the text shows, from 0 to 1. The default is 1."),
				number("overlap", "How many letters appear at once."),
			},
			Effect: func(a *Args) textfx.Effect {
				return textfx.Reveal{Entrance: choice[textfx.Entrance](a, "entrance"), Amount: a.Number("amount", 1), Overlap: a.Number("overlap", 0)}
			}},
		{Name: "Dissolve", Example: `Dissolve { amount: 0.3; edge: 3; color: "#f80" }`, Doc: "Eats holes into the text and the effects before it.",
			Props: props([]Prop{
				live("amount", "How much is gone, from 0 to 1."),
				live("size", "Size of the holes. The default is 12."),
				live("edge", "Width of the burning edge, which has the colors."), seedProp,
			}, paintProps("angle", "speed")),
			Effect: func(a *Args) textfx.Effect {
				return textfx.Dissolve{Amount: a.Number("amount", 0), Size: strength(a, "size"), Edge: a.Number("edge", 0), Seed: seed(a), Paint: paint(a, "angle", "speed")}
			}},
		{Name: "Glitch", Example: `Glitch { size: 6; speed: 8 }`, Doc: "Tears the text and the effects before it into strips.",
			Props: []Prop{
				live("size", "How far. The default is 4."),
				number("speed", "How often it changes per second. Without it the strips stand still."), seedProp,
			},
			Effect: func(a *Args) textfx.Effect {
				return textfx.Glitch{Size: a.Number("size", 4), Speed: a.Number("speed", 0), Seed: seed(a)}
			}},
		{Name: "Reflection", Example: `Reflection { gap: 2 }`, Doc: "Mirrors the text and the effects before it below the text.",
			Props: []Prop{
				live("height", "How much of the text shows, from 0 to 1. The default is 0.5."),
				live("gap", "Distance from the text."),
				live("opacity", "Next to the text, from 0 to 1. The default is 0.5."),
			},
			Effect: func(a *Args) textfx.Effect {
				return textfx.Reflection{Height: strength(a, "height"), Gap: a.Number("gap", 0), Opacity: strength(a, "opacity")}
			}},
		{Name: "Trace", Example: `Trace { amount: 0.6; width: 2; color: "#3df" }`, Doc: "Draws the edge of the letters as a pen does. The text and the effects before it show only where the pen has been.",
			Props: props([]Prop{
				live("amount", "How far the pen is, from 0 to 1, where the letters are whole. The default is 1."),
				live("width", "Width of the line. The default is 2."),
			}, paintProps("angle", "speed")),
			Effect: func(a *Args) textfx.Effect {
				return textfx.Trace{Amount: a.Number("amount", 1), Width: strength(a, "width"), Paint: paint(a, "angle", "speed")}
			}},
		{Name: "Wipe", Example: `Wipe { amount: 0.5; color: "#ffd54a" }`, Doc: "Paints over the letters from one side up to a place, as the words of a song that is sung.",
			Props: props([]Prop{
				live("amount", "How much is painted, from 0 to 1."),
				live("angle", "The direction in which it goes. 0 is to the right and 90 down."),
				live("soft", "Width of its front."),
				{Name: "byLine", Kind: KindBool, Doc: "Whether it goes one line after the other instead of all at once."},
			}, paintProps("colorAngle", "speed")),
			Effect: func(a *Args) textfx.Effect {
				return textfx.Wipe{Amount: a.Number("amount", 0), Angle: a.Number("angle", 0), Soft: a.Number("soft", 0), ByLine: a.Bool("byLine", false),
					Paint: paint(a, "colorAngle", "speed")}
			}},
		{Name: "Liquid", Example: `Liquid { level: 0.5; color: "#2aa8ff" }`, Doc: "Fills the letters with a liquid up to a level.",
			Props: props([]Prop{
				live("level", "How full they are, from 0 to 1."),
				live("wave", "Height of the waves. The default is 3, and 0 is calm."),
				speed,
				live("foam", "Width of the bright surface."),
			}, paintProps("angle", "colorSpeed")),
			Effect: func(a *Args) textfx.Effect {
				return textfx.Liquid{Level: a.Number("level", 0), Wave: strength(a, "wave"), Speed: strength(a, "speed"), Foam: a.Number("foam", 0),
					Paint: paint(a, "angle", "colorSpeed")}
			}},
		{Name: "Particles", Example: `Particles { grain: sparkles; colors: ["#fff", "#ffe27a"] }`, Doc: "Small things that fly around the letters, or in them.",
			Props: props([]Prop{
				{Name: "grain", Kind: KindChoice, Choices: grains,
					Doc: "What they are: sparkles light up where they are, sparks fly up and cool down, snow lies down on the letters, confetti turns as it falls, bubbles rise and burst, dust hangs in the air, and petals sail down. The default is sparkles."},
				live("amount", "How many there are, from 0 to 1. The default is 0.5."),
				live("size", "Size of one. The default is 3."),
				live("reach", "How far from the letters they come. The default is 24."),
				speed, inner("Whether they are in the letters instead."), seedProp,
			}, colorDoc(paintProps("", "")[:2], "Their color. The default is that of the text.")),
			Effect: func(a *Args) textfx.Effect {
				return textfx.Particles{Grain: textfx.Grain(a.Choice("grain", 0)), Amount: strength(a, "amount"), Size: strength(a, "size"), Reach: strength(a, "reach"), //nolint:gosec // there are few choices
					Speed: strength(a, "speed"), Inner: a.Bool("inner", false), Seed: seed(a), Paint: paint(a, "", "")}
			}},
		{Name: "Veil", Example: `Veil { amount: 1 }`, Doc: "Hides the text and the effects before it behind shimmering dust, as invisible ink.",
			Props: props([]Prop{
				live("amount", "How much is hidden, from 0 to 1. The default is 1."),
				live("size", "Size of a grain. The default is 1.5."),
				speed, seedProp,
			}, paintProps("angle", "colorSpeed")),
			Effect: func(a *Args) textfx.Effect {
				return textfx.Veil{Amount: a.Number("amount", 1), Size: strength(a, "size"), Speed: strength(a, "speed"), Seed: seed(a), Paint: paint(a, "angle", "colorSpeed")}
			}},
		{Name: "Flame", Example: `Flame { height: 24 }`, Doc: "Fire that burns up from the letters.",
			Props: props([]Prop{
				live("height", "How high it burns. The default is 24."),
				live("heat", "How much of it is white, from 0 to 1."),
				speed, seedProp,
			}, colorDoc(paintProps("angle", "colorSpeed"), "One color. The default are those of fire. colors run from the letters to the tips.")),
			Effect: func(a *Args) textfx.Effect {
				return textfx.Flame{Height: strength(a, "height"), Heat: a.Number("heat", 0), Speed: strength(a, "speed"), Seed: seed(a), Paint: paint(a, "angle", "colorSpeed")}
			}},
		{Name: "Lightning", Example: `Lightning { reach: 16 }`, Doc: "Sparks that jump along and off the edge of the letters.",
			Props: props([]Prop{
				live("reach", "How far they jump. The default is 16."),
				live("width", "Width of a spark. The default is 1.5."),
				live("amount", "How many there are, from 0 to 1. The default is 0.5."),
				speed, seedProp,
			}, colorDoc(paintProps("angle", "colorSpeed"), "One color. The default is a cold blue.")),
			Effect: func(a *Args) textfx.Effect {
				return textfx.Lightning{Reach: strength(a, "reach"), Width: strength(a, "width"), Amount: strength(a, "amount"), Speed: strength(a, "speed"),
					Seed: seed(a), Paint: paint(a, "angle", "colorSpeed")}
			}},
		{Name: "Echo", Example: `Echo { count: 4; x: -8 }`, Doc: "Copies of the text and the effects before it behind them, each further away and fainter.",
			Props: props([]Prop{
				number("count", "How many, up to 16. The default is 4."),
				live("x", "From one to the next, to the right."), live("y", "From one to the next, down."),
				live("grow", "How much larger each is, in percent."),
				live("fade", "How much fainter each is, from 0 to 1. The default is 0.4."),
				number("speed", "Moves the copies outwards, in copies per second."),
			}, colorDoc(paintProps("angle", "colorSpeed"), "One color. Without any they keep their own.")),
			Effect: func(a *Args) textfx.Effect {
				return textfx.Echo{Count: echoes(a), X: a.Number("x", 0), Y: a.Number("y", 0), Grow: a.Number("grow", 0), Fade: strength(a, "fade"),
					Speed: a.Number("speed", 0), Paint: paint(a, "angle", "colorSpeed")}
			}},
		{Name: "Rough", Example: `Rough { size: 1.5 }`, Doc: "Uneven edges, as those of chalk, torn paper or a drawing that moves. It counts for all effects of the text.",
			Props: []Prop{
				live("size", "How far the edge strays. The default is 1.5."),
				live("scale", "Length of one bump. The default is 8."),
				number("speed", "How often it is drawn anew per second. Without it the edges stand still."), seedProp,
			},
			Effect: func(a *Args) textfx.Effect {
				return textfx.Rough{Size: strength(a, "size"), Scale: strength(a, "scale"), Speed: a.Number("speed", 0), Seed: seed(a)}
			}},
		{Name: "Pixelate", Example: `Pixelate { size: 6 }`, Doc: "Turns the text and the effects before it into squares.",
			Props: []Prop{live("size", "Size of a square. The default is 6."),
				{Name: "hard", Doc: "Squares are whole or not there, as in an old game.", Kind: KindBool}},
			Effect: func(a *Args) textfx.Effect {
				return textfx.Pixelate{Size: strength(a, "size"), Hard: a.Bool("hard", false)}
			}},
	}
}

// delay keeps letters that move together, which 0 does not mean in textfx.
func delay(a *Args) float32 {
	if d := a.Number("delay", .1); d != 0 {
		return d
	}
	return 1e-6
}
