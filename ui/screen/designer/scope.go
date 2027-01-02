package designer

import (
	"fmt"
	"slices"
	"strings"

	"github.com/trogonengine/trogon/ui/geometry"
	"github.com/trogonengine/trogon/ui/primitives"
	"github.com/trogonengine/trogon/ui/screen"
	"github.com/trogonengine/trogon/ui/state"
	"github.com/trogonengine/trogon/ui/widget"
)

// usual are conditions that files often have, for a start.
var usual = []string{"width < 600", "width < 900", "height < 500", "portrait"}

// condition returns the tests of a when block as the file has them.
func condition(w *screen.When) string {
	all := make([]string, len(w.Tests))
	for i, t := range w.Tests {
		all[i] = t.String()
	}
	return strings.Join(all, " and ")
}

// whenOf reads a condition such as "width < 600".
func whenOf(text string) (*screen.Item, error) {
	f, err := screen.Parse("", "Box {\n    when "+text+" {}\n}\n")
	if err != nil || len(f.Root.Items) != 1 || f.Root.Items[0].When == nil {
		return nil, fmt.Errorf("%s is no condition, such as width < 600 or portrait", text)
	}
	return f.Root.Items[0], nil
}

// Scope returns the condition that changes are for, or "" for all sizes. See
// [Editor.SetScope].
func (e *Editor) Scope() string { return e.scope }

// Scopes returns conditions for [Editor.SetScope]: those in the file, and a few
// usual ones.
func (e *Editor) Scopes() []string {
	var all []string
	if e.file != nil {
		e.file.Root.Walk(func(n *screen.Node) bool {
			for _, it := range n.Items {
				if it.When != nil {
					all = append(all, condition(it.When))
				}
			}
			return true
		})
	}
	all = append(all, usual...)
	if e.scope != "" {
		all = append(all, e.scope)
	}
	slices.Sort(all)
	return slices.Compact(all)
}

// SetScope makes the next changes of properties for some sizes of the screen
// only, such as "width < 600" or "portrait". They go into a when block. The
// canvas gets such a size if it has none. With "" changes are for all sizes
// again, but a value that a when block gives at the size of the canvas is
// changed there, so that a change always shows.
func (e *Editor) SetScope(when string) error {
	if when != "" { //nolint:nestif // the steps belong together
		it, err := whenOf(when)
		if err != nil {
			e.Say(err.Error())
			return err
		}
		when = condition(it.When)
		if !it.When.Holds(e.size) {
			size, ok := sizeFor(it.When, e.size)
			if !ok {
				err := fmt.Errorf("no screen has %s", when)
				e.Say(err.Error())
				return err
			}
			e.SetSize(size)
		}
	}
	e.scope = when
	e.EndMerge()
	e.notify()
	return nil
}

// sizeFor returns a size at which a block applies, one of [Sizes] if possible.
func sizeFor(w *screen.When, now geometry.Size) (geometry.Size, bool) {
	for _, s := range Sizes {
		if w.Holds(s.Size) {
			return s.Size, true
		}
	}
	widths, heights := []float32{now.Width}, []float32{now.Height}
	for _, t := range w.Tests {
		n := float32(t.Num.Num())
		switch t.Name {
		case "width":
			widths = append(widths, n-1, n, n+1)
		case "height":
			heights = append(heights, n-1, n, n+1)
		}
	}
	for _, x := range widths {
		// Portrait and landscape may need another side as well.
		for _, y := range append(slices.Clone(heights), x-1, x+1) {
			if s := geometry.Sz(x, y); x >= 1 && y >= 1 && w.Holds(s) {
				return s, true
			}
		}
	}
	for _, y := range heights {
		for _, x := range []float32{y - 1, y + 1} {
			if s := geometry.Sz(x, y); x >= 1 && y >= 1 && w.Holds(s) {
				return s, true
			}
		}
	}
	return geometry.Size{}, false
}

// block returns the when block that gives a property at the size of the canvas,
// or nil if it is not from one.
func (e *Editor) block(n *screen.Node, prop string) *screen.When {
	for _, it := range slices.Backward(n.Items) {
		if it.When != nil && it.When.Holds(e.size) && it.When.Values.Get(prop).Kind != screen.NoValue {
			return it.When
		}
	}
	return nil
}

// value returns what a property of a node is at the size of the canvas.
func (e *Editor) value(n *screen.Node, prop string) screen.Value {
	if w := e.block(n, prop); w != nil {
		return w.Values.Get(prop)
	}
	return n.Get(prop)
}

// put sets a property of a node for the sizes that changes are for. An empty
// value removes it.
func (e *Editor) put(n *screen.Node, prop string, v screen.Value) {
	if e.scope == "" || prop == "id" {
		if w := e.block(n, prop); w != nil {
			e.putIn(n, w, prop, v)
		} else {
			set(n, prop, v)
		}
		return
	}
	last := -1
	for i, it := range n.Items {
		if it.When != nil && condition(it.When) == e.scope {
			e.putIn(n, it.When, prop, v)
			return
		}
		if it.Child == nil {
			last = i
		}
	}
	it, err := whenOf(e.scope)
	if err != nil || v.Kind == screen.NoValue {
		return
	}
	it.When.Values.OneLine = true
	it.When.Values.Set(prop, v)
	n.Items = slices.Insert(n.Items, last+1, it)
}

// putIn sets a property in a when block, and removes a block without any.
func (e *Editor) putIn(n *screen.Node, w *screen.When, prop string, v screen.Value) {
	set(w.Values, prop, v)
	if len(w.Values.Items) == 0 && len(w.Values.End) == 0 {
		n.Items = slices.DeleteFunc(n.Items, func(it *screen.Item) bool { return it.When == w && len(it.Before) == 0 })
	}
}

// allSizes is the choice without a condition.
const allSizes = "All sizes"

// scopeMenu makes the choice of the sizes that changes are for.
func (s Style) scopeMenu(ed *Editor) (w widget.Widget, update func()) {
	place := primitives.Box().CrossAlign(primitives.CrossAxisStretch)
	index := state.NewSignal(0)
	var items []string
	update = func() {
		now := []string{allSizes} //nolint:prealloc // a few names
		for _, c := range ed.Scopes() {
			now = append(now, "When "+c)
		}
		if !slices.Equal(now, items) {
			items = now
			place.ClearChildren()
			place.AddChild(s.menu(primitives.Fill(), index, items, nil, func(i int, _ string) {
				when := ""
				if i > 0 {
					when = strings.TrimPrefix(now[i], "When ")
				}
				_ = ed.SetScope(when) // Message has the error
			}))
		}
		index.Set(max(0, slices.Index(items, "When "+ed.Scope())))
	}
	update()
	return primitives.HBox(s.label("Changes for"), primitives.Expanded(place)).Gap(8).CrossAlign(primitives.CrossAxisCenter), update
}
