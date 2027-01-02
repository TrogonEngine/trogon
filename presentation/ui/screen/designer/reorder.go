package designer

import (
	"errors"

	"github.com/trogonengine/trogon/presentation/ui/screen"
)

const typeDropdown = "Dropdown"

// Only choices written in this file have an order the designer owns. A
// repeated List and the contents of a live binding belong to the program.
func (e *Editor) choices(n *screen.Node) []screen.Value {
	if n == nil || e.look != nil {
		return nil
	}
	switch n.Type {
	case typeDropdown, "Radio", "GridView", "ListView":
		return e.PropertyValue(n, "items").List
	}
	return nil
}

// MoveItem puts a literal menu entry or list item at a final zero-based index.
// The associated icon and selection travel with it in the same undo step.
func (e *Editor) MoveItem(from, to int) error {
	count := len(e.choices(e.Selected()))
	if min(from, to) < 0 || max(from, to) >= count {
		return errors.New("choose two positions in a list of literal items")
	}
	if from == to {
		return nil
	}
	return e.edit("", func(_ *screen.File, n *screen.Node) *screen.Node {
		// When only the labels have an override, keep the matching selection
		// and icons there too, without changing them for other sizes.
		block := e.PropertyBlock(n, "items")
		write := func(name string, v screen.Value) {
			if e.scope == "" && block != nil && e.PropertyBlock(n, name) == nil {
				n.SetWhen(block, name, v)
			} else {
				e.SetProperty(n, name, v)
			}
		}
		items := e.PropertyValue(n, "items")
		moveChoice(items.List, from, to)
		write("items", items)
		if icons := e.PropertyValue(n, "icons"); n.Type == "GridView" && len(icons.List) > min(from, to) {
			// Missing trailing icons mean empty slots.
			for len(icons.List) <= max(from, to) {
				icons.List = append(icons.List, screen.StringValue(""))
			}
			moveChoice(icons.List, from, to)
			write("icons", icons)
		}
		if v := e.PropertyValue(n, "selected"); v.Kind == screen.Number {
			i := int(v.Num())
			switch {
			case i == from:
				i = to
			case from < i && i <= to:
				i--
			case to <= i && i < from:
				i++
			default:
				return n
			}
			write("selected", screen.NumberValue(float64(i)))
		}
		return n
	})
}

func moveChoice(items []screen.Value, from, to int) {
	item := items[from]
	if from < to {
		copy(items[from:to], items[from+1:to+1])
	} else {
		copy(items[to+1:from+1], items[to:from])
	}
	items[to] = item
}
