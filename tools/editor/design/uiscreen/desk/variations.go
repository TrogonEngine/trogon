package desk

import (
	"errors"
	"math"
	"slices"
	"strings"

	"github.com/trogonengine/trogon/presentation/ui/core/button"
	"github.com/trogonengine/trogon/presentation/ui/core/popover"
	"github.com/trogonengine/trogon/presentation/ui/screen"
	"github.com/trogonengine/trogon/presentation/ui/widget"
)

// Keep variation choices on the node. They travel with a copied or moved
// widget, work on the root, and are ordinary comments to a game.
const protection = "// @keep "
const subtree = "*"

func protections(n *screen.Node) []string {
	var out []string
	for _, line := range n.End {
		if words, ok := strings.CutPrefix(line, protection); ok {
			out = append(out, strings.Fields(words)...)
		}
	}
	return out
}

// Protect marks the selected widgets for future variations. A protected
// property can still be edited by hand. "*" covers all descendants too.
func (d *Desk) Protect(prop string, on bool) error {
	if prop == "" || strings.ContainsAny(prop, " \n\r\t") {
		return errors.New("choose a property to protect")
	}
	paths := d.selection()
	if len(paths) == 0 {
		return errors.New("select a widget to protect")
	}
	return d.change("", func(f *screen.File) []*screen.Node {
		nodes := pick(f, paths)
		for _, n := range nodes {
			words := protections(n)
			if slices.Contains(words, prop) == on {
				continue
			}
			if on {
				words = append(words, prop)
			} else {
				words = slices.DeleteFunc(words, func(w string) bool { return w == prop })
			}
			n.End = slices.DeleteFunc(n.End, func(line string) bool { return strings.HasPrefix(line, protection) })
			if len(words) > 0 {
				slices.Sort(words)
				n.End = append(n.End, protection+strings.Join(slices.Compact(words), " "))
			}
		}
		return nodes
	})
}

func (d *Desk) protectButton() widget.Widget {
	var b *button.Widget
	b = button.New(button.Text("Protect in variations"), button.PainterOpt(buttonPainter{s: d.s, on: func() bool {
		return slices.ContainsFunc(d.nodes(), func(n *screen.Node) bool { return len(protections(n)) > 0 })
	}}), button.OnClick(func() {
		nodes := d.nodes()
		if len(nodes) == 0 {
			return
		}
		var rows []Command
		add := func(name, label string) {
			protected := 0
			for _, n := range nodes {
				if slices.Contains(protections(n), name) {
					protected++
				}
			}
			all := protected == len(nodes)
			row := Command{Label: label, Do: func() { _ = d.Protect(name, !all) }}
			if all {
				row.Icon = "lock"
			} else if protected != 0 {
				row.Key = "Mixed"
			}
			rows = append(rows, row)
		}
		add(subtree, "Whole widget and children")
		for _, prop := range variationProps {
			if !slices.ContainsFunc(nodes, func(n *screen.Node) bool {
				a, b := d.ed.Props(n)
				has := func(p screen.Prop) bool { return p.Name == prop }
				return !slices.ContainsFunc(a, has) && !slices.ContainsFunc(b, has)
			}) {
				add(prop, nameOf(prop))
			}
		}
		d.cfg.Menu("Protect in variations", below(b), rows)
	}))
	return d.s.tip(b, "Keep a widget or one property unchanged in Compact and Spacious.", popover.Bottom)
}

var variationProps = []string{"gap", "padding", "margin", "radius", "size"}

// Vary only authored visual values. Do not edit bindings, component
// parameters, actions, positions, effects, percentages or shared styles.
func vary(n *screen.Node, spacious bool) int {
	keep := protections(n)
	if slices.Contains(keep, subtree) {
		return 0
	}
	factor := 0.8
	buttonSize := "small"
	if spacious {
		factor, buttonSize = 1.25, "large"
	}
	changed := 0
	update := func(values *screen.Node, base bool) {
		for _, it := range values.Items {
			if it.Property || !slices.Contains(variationProps, it.Name) || slices.Contains(keep, it.Name) {
				continue
			}
			old := it.Value.String()
			if it.Name == "size" {
				switch n.Type {
				case "Button":
					if it.Value.Kind == screen.Name && slices.Contains([]string{"small", "medium", "large"}, it.Value.Text) {
						it.Value = screen.NameValue(buttonSize)
					}
				case "Text", "Icon":
					it.Value = scaled(it.Value, factor)
				}
			} else {
				it.Value = scaled(it.Value, factor)
			}
			if it.Value.String() != old {
				changed++
			}
		}
		if base && n.Type == "Button" && n.Get("size").Kind == screen.NoValue && !slices.Contains(keep, "size") {
			n.Set("size", screen.NameValue(buttonSize))
			changed++
		}
	}
	update(n, true)
	for _, it := range n.Items {
		if it.When != nil {
			update(it.When.Values, false)
		}
		if it.Child != nil {
			if _, locked := marked(it.After); !locked {
				changed += vary(it.Child, spacious)
			}
		}
	}
	return changed
}

func scaled(v screen.Value, factor float64) screen.Value {
	switch v.Kind {
	case screen.Number:
		if x := v.Num(); x > 0 && x < 1e6 {
			return screen.NumberValue(max(math.Round(x*factor*4)/4, min(x, 0.25)))
		}
	case screen.List:
		for i, x := range v.List {
			if x.Kind == screen.Number {
				v.List[i] = scaled(x, factor)
			}
		}
	}
	return v
}

// ToggleVariations compares two density choices at the current device size.
func (d *Desk) ToggleVariations() {
	d.setCompare(!d.compare.variants, true)
}

func (d *Desk) applyVariation(i int) error {
	c := d.compare
	if !c.variants || i < 0 || i >= len(c.views) || c.of != d.ed.File() || c.size != d.ed.Size() {
		return errors.New("refresh the comparison before choosing a variation")
	}
	v := c.views[i]
	if err := v.ed.Err(); err != nil {
		return err
	}
	if i > 0 && v.changes > 0 {
		paths := d.selection()
		if err := d.change("", func(f *screen.File) []*screen.Node {
			vary(f.Root, i == 2)
			return pick(f, paths)
		}); err != nil {
			return err
		}
	}
	d.setCompare(false, false)
	return nil
}
