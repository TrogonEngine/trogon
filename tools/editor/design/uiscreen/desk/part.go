package desk

import (
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strings"

	"github.com/trogonengine/trogon/presentation/ui/screen"
)

// A reusable part is a screen file beside this one, which stands in screens
// as a widget with the name of the file.

var partName = regexp.MustCompile(`^[A-Z][A-Za-z0-9_]*$`)

// CheckPart reports whether a part may have a name.
func (d *Desk) CheckPart(name string) error {
	switch {
	case !partName.MatchString(name):
		return errors.New("start with a capital letter and use letters and digits, for example HealthBar")
	case d.ed.Options().Library.Type(name) != nil:
		return fmt.Errorf("%s is a widget already", name)
	}
	return nil
}

// placeProps say where a widget stands, and so stay with the screen.
var placeProps = append([]string{"anchor", "x", "y", "weight", "margin", "visible"}, linkNames...)

// CanPart reports why the selected widgets cannot become a part.
func (d *Desk) CanPart() error {
	f := d.ed.File()
	switch all := d.nodes(); {
	case f == nil || len(all) == 0:
		return errors.New("select one or more widgets first")
	case len(d.main) == 0:
		return errors.New("this is the whole screen: select widgets in it")
	case slices.ContainsFunc(all, d.isEffect):
		return errors.New("an effect belongs to its widget: select that")
	case d.ed.Scope() != "":
		return errors.New("choose All sizes first")
	case len(all) > 1 && slices.ContainsFunc(all, movesWithSize):
		// One place and size of the part cannot follow each of them.
		if parent, _ := f.Parent(all[0]); parent != nil && freeIn(parent.Type) {
			return errors.New("these widgets move on their own at some screen sizes: make a part of each one")
		}
	}
	return d.checkLocks()
}

// MakePart moves the selected widgets into a part. write stores the text of
// its file, and remove takes that file away again if the screen cannot use
// it. The texts in it become values, which each copy can change.
func (d *Desk) MakePart(name string, write func(text string) error, remove func() error) error {
	if err := errors.Join(d.CanPart(), d.CheckPart(name)); err != nil {
		return err
	}
	text, _, err := d.part(name)
	if err != nil {
		return err
	}
	if err := write(text); err != nil {
		return err
	}
	paths := d.selection()
	d.ed.Refresh() // so that the editor knows the new file
	d.Select(paths...)
	err = d.edit("", func(f *screen.File, all []*screen.Node) []*screen.Node {
		_, use, err := d.part(name)
		if err != nil {
			return all
		}
		parent, i := f.Parent(all[0])
		parent.Insert(i, use)
		for _, n := range all {
			f.Remove(n)
		}
		return []*screen.Node{use}
	})
	if err != nil {
		err = errors.Join(err, remove())
		d.ed.Refresh()
		d.Select(paths...)
	}
	return err
}

// part makes the file of a part and the widget that stands for it.
func (d *Desk) part(name string) (text string, use *screen.Node, err error) {
	f := d.ed.File()
	nodes := d.nodes()
	first := nodes[0]
	use = &screen.Node{Type: name, OneLine: true}
	var root *screen.Node
	if len(nodes) == 1 {
		root = first.Clone()
		use.Set("id", root.Get("id"))
		movePlace(root, use, placeProps)
		root.Unset("id")
	} else {
		parent, _ := f.Parent(first)
		root = &screen.Node{Type: "Column"}
		if parent != nil {
			if parent.Type == "Row" || parent.Type == "Wrap" {
				root.Type = parent.Type
			}
			root.Set("gap", parent.Get("gap"))
			root.Set("align", parent.Get("align"))
		}
		free := parent != nil && freeIn(parent.Type)
		if free {
			root.Type = "Stack"
			root.Unset("gap")
			root.Unset("align")
		}
		box := d.ed.Rect(first)
		for _, n := range nodes {
			box = box.Union(d.ed.Rect(n))
		}
		if free {
			at := d.ed.Rect(parent)
			root.Set("width", screen.NumberValue(float64(snapUp(box.Width()))))
			root.Set("height", screen.NumberValue(float64(snapUp(box.Height()))))
			use.Set("x", screen.NumberValue(float64(snap(box.Min.X-at.Min.X))))
			use.Set("y", screen.NumberValue(float64(snap(box.Min.Y-at.Min.Y))))
		}
		for i, n := range nodes {
			c := n.Clone()
			if free {
				clearPlace(c)
				r := d.ed.Rect(n)
				c.Set("x", screen.NumberValue(float64(snap(r.Min.X-box.Min.X))))
				c.Set("y", screen.NumberValue(float64(snap(r.Min.Y-box.Min.Y))))
			}
			root.Insert(i, c)
		}
	}
	exposed := append(d.passNames(root, use), d.exposeTexts(root)...)
	for i, it := range exposed {
		root.Items = slices.Insert(root.Items, i, it)
	}
	root.OneLine = false
	text = "// A reusable part. Every screen that uses it changes with this file.\n" + root.String() + "\n"
	if _, err := screen.Parse(name+screen.Ext, text); err != nil {
		return "", nil, err
	}
	return text, use, nil
}

// mostTexts keeps the inspector of a part short.
const mostTexts = 8

var notName = regexp.MustCompile(`[^A-Za-z0-9]+`)

// isWord reports whether a name stands for itself in a property, such as fill
// in width, and is not the name of a value.
func (d *Desk) isWord(n *screen.Node, prop, name string) bool {
	all := screen.Common()
	if t := d.typeOf(n); t != nil {
		all = append(slices.Clone(t.Props), all...)
	}
	i := slices.IndexFunc(all, func(p screen.Prop) bool { return p.Name == prop })
	if i < 0 {
		return false
	}
	look, ok := d.ed.Options().Look, false
	switch p := all[i]; p.Kind {
	case screen.KindID:
		ok = true
	case screen.KindBool:
		ok = name == "true" || name == "false"
	case screen.KindSize:
		ok = name == "fill" || name == "hug"
	case screen.KindChoice:
		ok = slices.Contains(p.Choices, name)
	case screen.KindColor, screen.KindColors:
		_, ok = look.Colors[name]
	case screen.KindTextStyle:
		_, ok = look.Text[name]
	case screen.KindBoxStyle:
		_, ok = look.Box[name]
	}
	return ok
}

// eachName calls fn for all names of values that a widget and what is in it
// use. row is whether the name is in a List that is part of the widget.
func (d *Desk) eachName(n *screen.Node, row bool, fn func(v *screen.Value, row bool)) {
	var values func(items []*screen.Item)
	values = func(items []*screen.Item) {
		for _, it := range items {
			switch {
			case it.When != nil:
				values(it.When.Values.Items)
			case it.Child != nil:
				d.eachName(it.Child, row || n.Type == "List", fn)
			case !it.Property:
				if it.Value.Kind == screen.Name && !d.isWord(n, it.Name, it.Value.Text) {
					fn(&it.Value, row)
				}
				for i := range it.Value.List {
					if e := &it.Value.List[i]; e.Kind == screen.Name && !d.isWord(n, it.Name, e.Text) {
						fn(e, row)
					}
				}
			}
		}
	}
	values(n.Items)
}

func isCommon(name string) bool {
	return slices.ContainsFunc(screen.Common(), func(p screen.Prop) bool { return p.Name == name })
}

// takenNames are the names that a new property of a part cannot have: it
// would win over a value that the part uses.
func (d *Desk) takenNames(root *screen.Node) map[string]bool {
	taken := map[string]bool{}
	d.eachName(root, false, func(v *screen.Value, _ bool) { taken[v.Text] = true })
	return taken
}

// freeName also leaves out the properties that every widget has.
func freeName(taken map[string]bool, base string) string {
	name := base
	for i := 2; taken[name] || isCommon(name); i++ {
		name = fmt.Sprint(base, i)
	}
	taken[name] = true
	return name
}

// passNames gives the part a property for each name that only means something
// where the widgets were: a property of this file, or a value of the row of a
// List. The widget that uses the part passes them on.
func (d *Desk) passNames(root, use *screen.Node) []*screen.Item {
	f := d.ed.File()
	own, inRow := map[string]screen.Value{}, false
	for _, it := range f.Root.Items {
		if it.Property {
			own[it.Name] = it.Value
		}
	}
	for i := range d.main {
		inRow = inRow || f.At(d.main[:i]).Type == "List"
	}
	taken := d.takenNames(root)
	names := map[string]string{}
	var out []*screen.Item
	d.eachName(root, false, func(v *screen.Value, row bool) {
		was := v.Text
		def, mine := own[was]
		field, ofRow := strings.CutPrefix(was, "item.")
		if !mine && (!ofRow || !inRow || row) {
			return
		}
		if names[was] == "" {
			switch {
			case ofRow:
				names[was] = freeName(taken, notName.ReplaceAllString(field, "_"))
			case isCommon(was):
				names[was] = freeName(taken, was)
			default:
				names[was] = was
			}
			out = append(out, &screen.Item{Name: names[was], Property: true, Value: def})
			use.Set(names[was], screen.NameValue(was))
		}
		*v = screen.NameValue(names[was])
	})
	return out
}

// exposeTexts turns written texts into properties of the part, with the text
// as the default.
func (d *Desk) exposeTexts(root *screen.Node) []*screen.Item {
	taken := d.takenNames(root)
	var out []*screen.Item
	root.Walk(func(n *screen.Node) bool {
		v := n.Get("text")
		if v.Kind != screen.String || len(out) == mostTexts || strings.Contains(v.Text, "{") {
			return true
		}
		base := notName.ReplaceAllString(n.Get("id").Text, "")
		if base == "" || base[0] < 'a' || base[0] > 'z' {
			base = "text"
		}
		name := freeName(taken, base)
		out = append(out, &screen.Item{Name: name, Property: true, Value: v})
		n.Set("text", screen.NameValue(name))
		return true
	})
	return out
}
