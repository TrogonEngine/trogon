package screen

import (
	"cmp"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/trogonengine/trogon/presentation/ui/drawing/textfx"
	"github.com/trogonengine/trogon/presentation/ui/drawing/textfx/looks"
	"github.com/trogonengine/trogon/presentation/ui/geometry"
	"github.com/trogonengine/trogon/presentation/ui/widget"
)

// Kind is what a property takes.
type Kind uint8

// Kinds of properties.
const (
	KindNumber Kind = iota
	KindText
	KindKey       // of a text in the user's language
	KindBool      // true or false
	KindChoice    // one of Prop.Choices
	KindColor     // "#rrggbb", "#rrggbbaa" or a color of the look
	KindTextStyle // a text style of the look
	KindBoxStyle  // a container style of the look
	KindSize      // a number, a percentage, fill or hug
	KindSides     // a number, [horizontal, vertical] or [left, top, right, bottom]
	KindTexts     // ["a", "b"]
	KindNumbers   // [0, 0.5, 1]
	KindColors    // ["#f80", primary]
	KindAction    // the name of an action
	KindItems     // the rows of a List, which only the program has
	KindID        // a name
	KindAny       // whatever a form does with it
)

func (k Kind) String() string {
	return [...]string{
		"a number", "a text", "a text key", "true or false", "a choice", `a color such as "#ff8800"`, "a text style", "a container style",
		"a number, a percentage such as 50%, fill or hug", "a number or [horizontal, vertical]", "a list of texts", "a list of numbers", "a list of colors", "the name of an action", "the name of a list of items", "a name", "a value", "a value",
	}[k]
}

// Prop describes a property.
type Prop struct {
	Name    string
	Kind    Kind
	Doc     string
	Choices []string
	// Live properties also take the name of a value, and follow it.
	Live bool
}

// Children says what may stand inside a widget.
type Children uint8

// Children of a [Type].
const (
	NoChildren Children = iota
	OneChild
	ManyChildren
	EffectChildren // only effects, in painting order
)

// Type is a kind of widget that screen files may use.
type Type struct {
	Name     string
	Doc      string
	Props    []Prop
	Children Children
	// Example is what an editor starts a new one with, such as
	// `Text { text: "Text" }`. Empty is the type without properties.
	Example string
	// Group is the heading that the type stands under in an editor, such as
	// "Controls". Empty is that of the program's own types.
	Group string
	// Icon is the text of an SVG file that an editor shows for the type, best
	// drawn for 16 by 16 pixels. It gets the colors of the editor: shapes with
	// class="accent" have the accent, and the others that of the text. Without
	// one the editor takes an icon for types of its sort.
	Icon string
	// New makes the widget. The values in a have been checked.
	New func(a *Args) widget.Widget
	// Effect makes an effect of a text instead of a widget, such as a
	// [textfx.Func]. It runs again when the value of a Live property has
	// changed, and then [Args.Number] and [Args.Color] return the new one.
	// Effects have only their own properties, and no children.
	Effect func(a *Args) textfx.Effect
	// Draw paints the widget instead of New, such as a compass or a map. The
	// widget goes through layout, drawing and unmounting as all others do, and
	// is drawn again when the value of a Live property has changed. In a Hud,
	// the user can change its size and opacity, the choice of a property
	// "shape", and the color of a property "color": [Args.Choice] and
	// [Args.Color] return what the user wants. It has no children and takes no
	// input; make a widget in New for that.
	Draw func(p *Painting)
	// Size returns how large a widget with Draw is, if the file does not say
	// it. It also runs when the file is loaded, and can report mistakes with
	// [Args.Failf]. nil is 64 by 64.
	Size func(a *Args) geometry.Size

	look     *looks.Look // makes several effects for a font size
	relative bool        // child positions can refer to siblings
	rows     bool        // whether New makes the widgets inside, for each row
	fills    bool        // whether the widget inside fills it
	hud      bool        // whether the widgets inside are parts of a Hud
	group    bool        // whether it stands for the effects inside
}

// IsEffect reports whether the type stands inside a Text or a Button, and not
// among widgets.
func (t *Type) IsEffect() bool { return t.Effect != nil || t.group || t.look != nil }

// IsLook reports whether the type is a ready-made list of effects. A form of
// the same name takes its place.
func (t *Type) IsLook() bool { return t.look != nil }

// TextLook returns the look that the type stands for, with its options and
// presets, or nil. Do not change it.
func (t *Type) TextLook() *looks.Look { return t.look }

// common returns the properties besides its own.
func (t *Type) common() []Prop {
	if t.IsEffect() {
		return nil
	}
	if t.Name == safeAreaName {
		last := len(commonProps) - 1
		return commonProps[:last:last]
	} // its margin is a fraction
	return commonProps
}

func (t *Type) prop(name string) *Prop {
	for i := range t.Props {
		if t.Props[i].Name == name {
			return &t.Props[i]
		}
	}
	for i, p := range t.common() {
		if p.Name == name {
			return &commonProps[i]
		}
	}
	return nil
}

// props returns the names of all properties the type has.
func (t *Type) props() []string {
	names := make([]string, 0, len(t.Props)+len(t.common()))
	for _, p := range t.Props {
		names = append(names, p.Name)
	}
	for _, p := range t.common() {
		names = append(names, p.Name)
	}
	return names
}

const wordLeft = "left"
const wordRight = "right"
const wordBottom = "bottom"
const presetName = "preset"
const safeAreaName = "SafeArea"

var anchors = []string{"topLeft", "top", "topRight", wordLeft, wordCenter, wordRight, "bottomLeft", wordBottom, "bottomRight"} //nolint:goconst // names

// commonProps are the properties that every widget has.
var commonProps = []Prop{
	{Name: "id", Kind: KindID, Doc: "Name of the widget in the program and in messages."},
	{Name: "width", Kind: KindSize, Doc: "A fixed width, 50% for a part of the container, fill for a share of the space that is left, or hug for the width of the content."}, //nolint:goconst // a table
	{Name: "height", Kind: KindSize, Doc: "Like width."},                                                                                                                     //nolint:goconst // a table
	{Name: "minWidth", Kind: KindNumber, Doc: "The least width."},
	{Name: "maxWidth", Kind: KindNumber, Doc: "The greatest width."},
	{Name: "minHeight", Kind: KindNumber, Doc: "The least height."},
	{Name: "maxHeight", Kind: KindNumber, Doc: "The greatest height."},
	{Name: "weight", Kind: KindNumber, Doc: "How large the share of a filling widget is compared with others. The default is 1."},
	{Name: "anchor", Kind: KindChoice, Choices: anchors, Doc: "Where the widget stands in a Stack, Relative or Hud, or a whole screen in the window."},
	{Name: "x", Kind: KindNumber, Doc: "Distance from the left or right edge the widget is anchored to, or from the center."},
	{Name: "y", Kind: KindNumber, Doc: "Distance from the top or bottom edge the widget is anchored to, or from the center."},
	{Name: "visible", Kind: KindBool, Live: true, Doc: "Hidden widgets take no space."},
	{Name: "xTarget", Kind: KindID, Doc: "In Relative, the sibling that sets the horizontal position."},
	{Name: "xAlign", Kind: KindChoice, Choices: []string{"rightOf", "leftOf", wordLeft, wordCenter, wordRight}, Doc: "Horizontal placement against xTarget. The default is rightOf."},
	{Name: "yTarget", Kind: KindID, Doc: "In Relative, the sibling that sets the vertical position."},
	{Name: "yAlign", Kind: KindChoice, Choices: []string{"below", "above", "top", wordCenter, wordBottom}, Doc: "Vertical placement against yTarget. The default is below."},
	{Name: "padding", Kind: KindSides, Doc: "Space inside the declared size, in points."},
	{Name: "margin", Kind: KindSides, Doc: "Space outside the widget, in points. Use one value, horizontal and vertical, or left, top, right and bottom."},
}

// Library holds the widgets that screen files may use. Make one with
// [NewLibrary] and add your own with [Library.Register].
type Library struct{ types map[string]*Type }

// Register adds a widget type, or replaces one.
func (l *Library) Register(t Type) {
	if t.Name == "" || t.Name[0] < 'A' || t.Name[0] > 'Z' {
		panic(fmt.Sprintf("screen: the name of a widget type starts with a capital letter, unlike %q", t.Name))
	}
	if t.Draw != nil && (t.New != nil || t.Effect != nil || t.Children != NoChildren) {
		panic("screen: " + t.Name + " has Draw, and so neither New, Effect nor children")
	}
	l.types[t.Name] = &t
}

// RegisterLook adds a look of the program, which stands inside a Text or a
// Button as those of package looks do. Its options are properties, as is
// preset, with the name of one of its presets. It replaces another look, but
// not a type of the same name. It panics if the look has a mistake, such as an
// option called preset or scale.
func (l *Library) RegisterLook(k looks.Look) {
	if t := l.types[k.Name]; t != nil && t.look == nil {
		return
	}
	props, err := lookProps(&k)
	if err != nil {
		panic(fmt.Sprintf("screen: the look %s %v", k.Name, err))
	}
	l.Register(Type{Name: k.Name, Doc: k.Doc, look: &k, Props: props})
}

// lookProps returns the properties that a look has in a file.
func lookProps(k *looks.Look) ([]Prop, error) {
	if k.Make == nil {
		return nil, errors.New("has no Make")
	}
	var all []Prop
	if len(k.Presets) > 0 {
		p := Prop{Name: presetName, Kind: KindChoice, Doc: "Settings that go together. "}
		for _, x := range k.Presets {
			if !isName(x.Name) || slices.Contains(p.Choices, x.Name) {
				return nil, fmt.Errorf("has a preset called %q, which is taken or no name", x.Name)
			}
			p.Choices = append(p.Choices, x.Name)
			if x.Doc != "" {
				p.Doc += x.Name + ": " + x.Doc + " "
			}
		}
		p.Doc += "The default is " + p.Choices[0] + "."
		all = append(all, p)
	}
	all = append(all, Prop{Name: "scale", Kind: KindNumber, Live: true, Doc: "How strong it is for the size of the text. The default is 1. Less makes it finer."})
	for _, o := range k.Options {
		if !isName(o.Name) || o.Name == presetName || slices.ContainsFunc(all, func(p Prop) bool { return p.Name == o.Name }) {
			return nil, fmt.Errorf("has an option called %q, which is taken or no name", o.Name)
		}
		p, ok := Prop{Name: o.Name}, false
		switch o.Kind {
		case looks.Number:
			var v float32
			v, ok = o.Default.(float32)
			p.Kind, p.Live = KindNumber, true
			p.Doc = fmt.Sprintf("From %v to %v. The default is %v.", o.Min, o.Max, v)
			ok = ok && o.Min <= v && v <= o.Max
		case looks.Color:
			var v widget.Color
			v, ok = o.Default.(widget.Color)
			p.Kind, p.Live, p.Doc = KindColor, true, "The default is "+ColorValue(v).Text+"."
		case looks.Switch:
			var v bool
			v, ok = o.Default.(bool)
			p.Kind, p.Doc = KindBool, fmt.Sprintf("The default is %v.", v)
		case looks.Choice:
			var v string
			v, ok = o.Default.(string)
			p.Kind, p.Choices, p.Doc = KindChoice, o.Choices, "The default is "+v+"."
			ok = ok && slices.Contains(o.Choices, v)
		}
		if !ok {
			return nil, fmt.Errorf("has an option %s that cannot have its default, %v", o.Name, o.Default)
		}
		if o.Doc != "" {
			p.Doc = o.Doc + " " + p.Doc
		}
		all = append(all, p)
	}
	return all, nil
}

// isName reports whether a file can have a name for a property or a choice.
func isName(s string) bool {
	v, err := ParseValue(s)
	return err == nil && v.Kind == Name && v.Text == s && !strings.Contains(s, ".") && s[0] >= 'a' && s[0] <= 'z'
}

// Types returns all widget types by name.
func (l *Library) Types() []*Type {
	return slices.SortedFunc(maps.Values(l.types), func(a, b *Type) int { return strings.Compare(a.Name, b.Name) })
}

// Type returns a widget type, or nil.
func (l *Library) Type(name string) *Type { return l.types[name] }

// Common returns the properties that every widget has.
func Common() []Prop { return slices.Clone(commonProps) }

// Reference returns a description of the file format and of all widgets and
// properties, in Markdown. It is written for people and for AI tools that
// write screens.
func (l *Library) Reference() string {
	var b strings.Builder
	b.WriteString(formatDoc)
	table := func(props []Prop) {
		b.WriteString("| Property | Takes | |\n|---|---|---|\n")
		for _, p := range props {
			takes := p.Kind.String()
			if p.Kind == KindChoice {
				takes = strings.Join(p.Choices, ", ")
			}
			if p.Live {
				takes += ", or a value's name"
			}
			fmt.Fprintf(&b, "| `%s` | %s | %s |\n", p.Name, takes, p.Doc)
		}
	}
	b.WriteString("\n## Properties of every widget\n\n")
	table(commonProps)
	var ready []*Type
	types := func(effects bool, level string) {
		for _, t := range l.Types() {
			if t.IsEffect() != effects {
				continue
			}
			if t.IsLook() {
				ready = append(ready, t)
				continue
			}
			fmt.Fprintf(&b, "\n%s %s\n\n%s\n", level, t.Name, t.Doc)
			if len(t.Props) > 0 {
				b.WriteString("\n")
				table(t.Props)
			}
		}
	}
	types(false, "##")
	b.WriteString(effectsDoc)
	types(true, "###")
	if len(ready) > 0 {
		b.WriteString(looksDoc)
		slices.SortStableFunc(ready, func(x, y *Type) int { return cmp.Compare(x.look.Group, y.look.Group) })
		for _, t := range ready {
			fmt.Fprintf(&b, "\n### %s\n\n%s", t.Name, t.Doc)
			if g := t.look.Group; g != "" {
				fmt.Fprintf(&b, " Group: %s.", g)
			}
			b.WriteString("\n")
			if own := slices.DeleteFunc(slices.Clone(t.Props), func(p Prop) bool { return p.Name == "scale" }); len(own) > 0 {
				b.WriteString("\n")
				table(own)
			}
		}
	}
	return b.String()
}

const formatDoc = `# Screen files

A screen file describes one screen, or one form that other screens use, as
widgets inside each other. It is data: there are no expressions or scripts.

` + "```" + `
// Pause menu, bottom right
Column {
    anchor: bottomRight
    style: panel

    Text { textKey: "menu.paused"; style: title }
    Button { id: resume; textKey: "menu.resume"; action: game.resume; width: 240 }
    Text { text: player.gold; format: "{} gold"; visible: player.rich }
}
` + "```" + `

- Widgets and effects start with a capital letter, and properties with a small one.
- A property is ` + "`name: value`" + `. Each stands on its own line, or they are separated by ` + "`;`" + `.
- Values are numbers, "texts", names, and lists such as ` + "`[8, 16]`" + `.
- Names with a dot, such as ` + "`player.gold`" + `, stand for values and actions of the program.
- ` + "`//`" + ` starts a comment.
- A file ` + "`HealthBar.screen`" + ` makes a widget ` + "`HealthBar`" + ` for the other files in its folder.
  It declares what it takes with ` + "`property hp`" + `, or ` + "`property hp: 100`" + ` with a default, and uses
  ` + "`hp`" + ` as a value. Whoever uses it writes ` + "`HealthBar { hp: player.hp }`" + `.
- A List makes the widget inside it once for each item of the program. In there, ` + "`item.name`" + `
  stands for a value or an action of that item.

## Layout

- A widget is as large as its content unless it says otherwise. ` + "`width: fill`" + ` takes a share of the
  space that is left, and ` + "`width: 240`" + ` is fixed.
- When space is short, filling widgets get smaller first, then texts wrap. Fixed sizes and
  controls never shrink; they overflow, and the check reports it.
- ` + "`align`" + ` places children across a row or column, and ` + "`justify`" + ` shares out space that is left along it.
- The outermost widget fills the window, unless it has an ` + "`anchor`" + `.
`

const effectsDoc = `
## Effects

A Text takes effects inside it, and so does a Button for its label. They paint in order, the
first at the bottom, and do not change the layout. They have no id, size or place.

` + "```" + `
Text {
    text: "GAME OVER"
    size: 96
    Shadow { y: 6; blur: 8; color: "#0008" }
    Outline { width: 4; color: "#2a0500" }
    Fill { colors: ["#fff3b0", "#ff8a00"]; angle: 90 }
}
` + "```" + `

Text without a Fill has its own color, above the effects that go behind it. A file with
` + "`Effects { ... }`" + ` as its outermost element makes a list of effects that others use by name.
Lengths are in pixels and angles in degrees, clockwise from the right.
`

const looksDoc = `
## Looks

A look is a ready-made list of effects, such as ` + "`Text { text: \"Level 3\"; Gold { } }`" + `. It grows with
the font size, and stands among other effects, before and after it. A form with its name takes
its place, and can use the look itself to add to it.

Every look has ` + "`scale`" + `, a number or a value's name: how strong it is for the size of the text.
The default is 1, and less makes it finer. Most also have options of their own, and presets, which are
settings with a name. What the file sets wins over the preset: ` + "`Gold { preset: rose; shine: 0.8 }`" + `.
`
