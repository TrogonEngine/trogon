// Package looks has ready-made effects for text, such as gold or neon, each with
// settings and presets. They are lists of the effects of package textfx, to use
// as they are, or to take as a start.
//
//	effects := looks.Gold(48)                                                  // as it is
//	effects = look.Effects(48, "rose", looks.Settings{"shine": float32(0.4)}) // one of [All]
package looks

import (
	"slices"
	"strings"

	"github.com/trogonengine/trogon/presentation/ui/drawing/textfx"
	"github.com/trogonengine/trogon/presentation/ui/widget"
)

// Look is a named list of effects with settings.
type Look struct {
	Name  string   // as in a .screen file, such as "Gold"
	Doc   string   // what it looks like, and whether it is animated
	Group string   // of similar looks, such as "Metal"
	Tags  []string // more words that a search finds it by, such as "rich"
	// Options are what can be set, the most useful first.
	Options []Option
	// Presets are named settings. The first one is that of the look without
	// any: it has no Settings.
	Presets []Preset

	// Make returns the effects for settings that are complete and in range.
	// Use [Look.Effects], which makes them so.
	Make func(size float32, s Settings) []textfx.Effect
}

// Kind is the type of an [Option].
type Kind uint8

// Kinds of options, and the types of their values.
const (
	Number Kind = iota // float32
	Color              // widget.Color
	Switch             // bool
	Choice             // string
)

// Option is something that can be set in a look.
type Option struct {
	Name     string // as in a .screen file, such as "shine"
	Doc      string
	Kind     Kind
	Min, Max float32  // of a Number
	Choices  []string // of a Choice
	Default  any
}

// Preset is a variant of a look, such as rose gold.
type Preset struct {
	Name     string // as in a .screen file, such as "rose"
	Doc      string
	Settings Settings
}

// Settings are values of options by their name. What is missing has its
// default.
type Settings map[string]any

// Effects returns the effects for text of a font size in points. They grow with
// it, so that a look is the same at every size. preset may be empty. settings
// win over those of the preset. What the look does not have, or has the wrong
// type, is ignored, and numbers are kept within their limits.
func (l Look) Effects(size float32, preset string, settings Settings) []textfx.Effect {
	all := Settings{}
	for _, o := range l.Options {
		all[o.Name] = o.Default
	}
	for _, p := range l.Presets {
		if p.Name == preset {
			l.set(all, p.Settings)
		}
	}
	l.set(all, settings)
	return l.Make(size, all)
}

func (l Look) set(all, from Settings) {
	for _, o := range l.Options {
		v, ok := from[o.Name]
		if !ok {
			continue
		}
		switch x := v.(type) {
		case float32:
			if o.Kind == Number && x == x {
				all[o.Name] = min(max(x, o.Min), o.Max)
			}
		case widget.Color:
			if o.Kind == Color {
				all[o.Name] = x
			}
		case bool:
			if o.Kind == Switch {
				all[o.Name] = x
			}
		case string:
			if o.Kind == Choice && slices.Contains(o.Choices, x) {
				all[o.Name] = x
			}
		}
	}
}

var all = append([]Look{
	arcade, aurora, broken, burning, candy, chalk, chrome, comic, electric, engraved, fire, frozen, glass, glaze, gold,
	hologram, ice, ink, iridescent, karaoke, lava, lifted, magic, neon, outlined, party, rainbow, retro, shimmer, silver,
	speed, stone, sunset, titanium, toxic, tubes, water, written,
}, plays...)

func init() {
	slices.SortFunc(all, func(a, b Look) int { return strings.Compare(a.Name, b.Name) })
}

// All returns every look, in the order of their names.
func All() []Look { return slices.Clone(all) }
