package desk

import (
	"fmt"
	"regexp"
	"slices"
	"strings"

	"github.com/trogonengine/trogon/presentation/ui/screen"
)

// This file reads and writes properties of nodes like the stock designer:
// a value can stand in a when block for some sizes of the screen only.

var linkNames = []string{"xTarget", "yTarget", "xAlign", "yAlign"}

// freeIn reports whether the children of a container stand where their x and
// y say, and not one after the other.
func freeIn(container string) bool { return container == "Stack" || container == "Relative" }

// ownItem is the entry of a property outside of when blocks, or nil.
func ownItem(n *screen.Node, prop string) *screen.Item {
	for _, it := range n.Items {
		if it.Child == nil && it.When == nil && !it.Property && it.Name == prop {
			return it
		}
	}
	return nil
}

func (d *Desk) typeOf(n *screen.Node) *screen.Type {
	return d.ed.Options().Library.Type(n.Type)
}

func (d *Desk) isEffect(n *screen.Node) bool {
	if t := d.typeOf(n); t != nil {
		return t.IsEffect()
	}
	return d.effectForms[n.Type]
}

// takes reports whether a widget can go into a node.
func (d *Desk) takes(n *screen.Node) bool {
	t := d.typeOf(n)
	return t != nil && (t.Children == screen.ManyChildren || t.Children == screen.OneChild && len(n.Kids()) == 0)
}

// place is where something new goes without a pointer: into the selected
// container, or after the selected widget.
func (d *Desk) place(f *screen.File) (parent *screen.Node, index int) {
	parent = f.Root
	if d.main != nil {
		if n := f.At(d.main); n != nil {
			parent = n
		}
	}
	index = len(parent.Kids())
	for parent != nil && !d.takes(parent) {
		parent, index = f.Parent(parent)
		index++
	}
	return parent, index
}

var idName = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*$`)

func ids(f *screen.File) map[string]bool {
	all := map[string]bool{}
	f.Root.Walk(func(n *screen.Node) bool {
		if id := n.Get("id").Text; id != "" {
			all[id] = true
		}
		return true
	})
	return all
}

// freeIDs gives a new widget and what is in it ids that no other widget has.
func freeIDs(f *screen.File, n *screen.Node) {
	taken := ids(f)
	names := map[string]string{}
	n.Walk(func(x *screen.Node) bool {
		id := x.Get("id").Text
		if id == "" {
			return true
		}
		name := id
		for i := 2; taken[name]; i++ {
			name = fmt.Sprintf("%s_%d", id, i)
		}
		taken[name], names[id] = true, name
		x.Set("id", screen.NameValue(name))
		return true
	})
	relink(n, names)
}

// targetsIn are the ids that a widget and what is in it stand relative to.
func targetsIn(n *screen.Node) map[string]bool {
	all := map[string]bool{}
	n.Walk(func(x *screen.Node) bool {
		for _, p := range []string{"xTarget", "yTarget"} {
			all[x.Get(p).Text] = true
			for _, it := range x.Items {
				if it.When != nil {
					all[it.When.Values.Get(p).Text] = true
				}
			}
		}
		return true
	})
	return all
}

// relink follows new names in what stands relative to a widget.
func relink(n *screen.Node, names map[string]string) {
	n.Walk(func(x *screen.Node) bool {
		for _, p := range []string{"xTarget", "yTarget"} {
			if to := names[x.Get(p).Text]; to != "" {
				x.Set(p, screen.NameValue(to))
			}
			for _, it := range x.Items {
				if it.When != nil {
					if to := names[it.When.Values.Get(p).Text]; to != "" {
						it.When.Values.Set(p, screen.NameValue(to))
					}
				}
			}
		}
		return true
	})
}

// caption names a widget in messages: its id, its text or its type.
func (d *Desk) caption(n *screen.Node) string {
	if id := n.Get("id").Text; id != "" {
		return n.Type + " " + id
	}
	if s := d.textOf(n); s != "" {
		return n.Type + " “" + short(s) + "”"
	}
	return n.Type
}

func short(s string) string {
	r := []rune(strings.Join(strings.Fields(s), " "))
	if len(r) > 24 {
		return string(r[:23]) + "…"
	}
	return string(r)
}

// textOf is the text that a widget shows, or "".
func (d *Desk) textOf(n *screen.Node) string {
	if v := d.ed.PropertyValue(n, "textKey"); v.Text != "" {
		if tr := d.ed.Options().Data.Text; tr != nil {
			if s, ok := tr(v.Text); ok {
				return s
			}
		}
		return v.Text
	}
	return d.ed.PropertyValue(n, "text").Text
}

// anchorSide is the side a free widget is held to: -1 left or top, 0 the
// middle, 1 right or bottom.
func (d *Desk) anchorSide(f *screen.File, n *screen.Node) (x, y int) {
	x, y = -1, -1
	if d.isFree(f, n) {
		a := d.ed.PropertyValue(n, "anchor").Text
		switch {
		case a == "right" || strings.HasSuffix(a, "Right"):
			x = 1
		case a == "top" || a == "center" || a == "bottom":
			x = 0
		}
		switch {
		case strings.HasPrefix(a, "bottom"):
			y = 1
		case a == "left" || a == "center" || a == "right":
			y = 0
		}
	}
	if d.ed.PropertyValue(n, "xTarget").Kind != screen.NoValue {
		x = -1
	}
	if d.ed.PropertyValue(n, "yTarget").Kind != screen.NoValue {
		y = -1
	}
	return x, y
}

// isFree reports whether a widget stands where its x and y say.
func (d *Desk) isFree(f *screen.File, n *screen.Node) bool {
	parent, _ := f.Parent(n)
	if parent == nil {
		return d.ed.PropertyValue(n, "anchor").Kind != screen.NoValue
	}
	return freeIn(parent.Type)
}

func comparePaths(a, b screen.Path) int { return slices.Compare(a, b) }

// within reports whether p is q or inside it.
func within(p, q screen.Path) bool { return len(p) >= len(q) && slices.Equal(p[:len(q)], q) }
