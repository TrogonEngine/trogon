package looks

import (
	"time"

	"github.com/trogonengine/trogon/presentation/ui/drawing/textfx"
	"github.com/trogonengine/trogon/presentation/ui/widget"
)

// The same option has the same name in all looks:
//
//	color, color2   what the letters are made of
//	light           the color of the light around them
//	edge, side      the colors of the rim and of the sides
//	palette         many colors by a name
//	glow            how much light is around them
//	shine, line     how polished they are, and how bright the line along the edge is
//	depth, outline  how thick they are, and their rim
//	width           how thick a line is
//	shadow          how strong the shadow is
//	flicker         how bad the lamp is
//	amount          how many small things fly around, and for some of them
//	bubbles, sparks
//	size            how large those are, or how far a motion goes
//	rough           how uneven the surface or the edge is
//	progress        how much is done, from 0 to 1
//	speed           how fast it moves, where 0 stands still
//	every           the seconds from one motion to the next

func number(name, doc string, least, most, def float32) Option {
	return Option{Name: name, Doc: doc, Kind: Number, Min: least, Max: most, Default: def}
}

func part(name, doc string, def float32) Option { return number(name, doc, 0, 1, def) }

func hue(name, doc string, hex uint32) Option {
	return Option{Name: name, Doc: doc, Kind: Color, Default: rgb(hex)}
}

// ownHue is a color that is that of the text by default.
func ownHue(name, doc string) Option {
	return Option{Name: name, Doc: doc + " Clear is the color of the text.", Kind: Color, Default: widget.ColorTransparent}
}

func toggle(name, doc string, def bool) Option {
	return Option{Name: name, Doc: doc, Kind: Switch, Default: def}
}

func choice(name, doc string, all ...string) Option {
	return Option{Name: name, Doc: doc, Kind: Choice, Choices: all, Default: all[0]}
}

func glowBy(def float32) Option {
	return number("glow", "How bright the light around it is.", 0, 2, def)
}
func shineBy(def float32) Option {
	return part("shine", "How polished it is.", def)
}
func depthBy(doc string) Option   { return number("depth", doc, 0, 2, 1) }
func outlineBy(doc string) Option { return number("outline", doc, 0, 2, 1) }
func shadowBy() Option            { return number("shadow", "How strong its shadow is.", 0, 1.5, 1) }
func speedBy(doc string, def float32) Option {
	return number("speed", doc+" 0 stands still.", 0, 3, def)
}

// classic is the first preset of every look.
func classic(doc string) Preset { return Preset{Name: "classic", Doc: doc} }

// preset takes the names and values of its settings in turn. A whole number is a
// color.
func preset(name, doc string, pairs ...any) Preset {
	s := Settings{}
	for i := 0; i+1 < len(pairs); i += 2 {
		v := pairs[i+1]
		switch x := v.(type) {
		case int:
			v = rgb(uint32(x)) //nolint:gosec // a color has 24 bits
		case float64:
			v = float32(x)
		}
		s[pairs[i].(string)] = v
	}
	return Preset{Name: name, Doc: doc, Settings: s}
}

func (s Settings) num(name string) float32 {
	v, _ := s[name].(float32)
	return v
}

func (s Settings) color(name string) widget.Color {
	v, _ := s[name].(widget.Color)
	return v
}

func (s Settings) on(name string) bool {
	v, _ := s[name].(bool)
	return v
}

func (s Settings) pick(name string) string {
	v, _ := s[name].(string)
	return v
}

// own returns a paint of a color, or of that of the text if it is clear.
func (s Settings) own() textfx.Paint {
	if c := s.color("color"); c.A > 0 {
		return textfx.Solid(c)
	}
	return textfx.Paint{}
}

// still returns a speed for effects that take 0 for their default.
func still(speed float32) float32 {
	if speed == 0 {
		return -1
	}
	return speed
}

// every returns the time between two passes at a speed, or 0 for none.
func every(seconds, speed float32) time.Duration {
	if speed <= 0 {
		return 0
	}
	return time.Duration(seconds / speed * float32(time.Second))
}

// some returns effects without those that are nil.
func some(all ...textfx.Effect) []textfx.Effect {
	out := all[:0]
	for _, e := range all {
		if e != nil {
			out = append(out, e)
		}
	}
	return out
}

// when returns an effect, or nil if there is none of it.
func when(amount float32, e textfx.Effect) textfx.Effect {
	if amount > 0 {
		return e
	}
	return nil
}
