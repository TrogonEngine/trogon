package desk

import (
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strings"

	"github.com/trogonengine/ui/screen"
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
// its file. The texts in it become values, which each copy can change.
func (d *Desk) MakePart(name string, write func(text string) error) error {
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
	return d.edit("", func(f *screen.File, all []*screen.Node) []*screen.Node {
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
		set(use, "id", root.Get("id"))
		movePlace(root, use, placeProps)
		root.Unset("id")
	} else {
		parent, _ := f.Parent(first)
		root = &screen.Node{Type: "Column"}
		if parent != nil {
			if parent.Type == "Row" || parent.Type == "Wrap" {
				root.Type = parent.Type
			}
			set(root, "gap", parent.Get("gap"))
			set(root, "align", parent.Get("align"))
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
	exposed := exposeTexts(root)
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

// exposeTexts turns written texts into properties of the part, with the text
// as the default.
func exposeTexts(root *screen.Node) []*screen.Item {
	taken := map[string]bool{}
	for _, p := range screen.Common() {
		taken[p.Name] = true
	}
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
		name := base
		for i := 2; taken[name]; i++ {
			name = fmt.Sprint(base, i)
		}
		taken[name] = true
		out = append(out, &screen.Item{Name: name, Property: true, Value: v})
		n.Set("text", screen.NameValue(name))
		return true
	})
	return out
}
