package desk

import (
	"errors"
	"slices"

	"github.com/trogonengine/trogon/presentation/ui/geometry"
	"github.com/trogonengine/trogon/presentation/ui/screen"
)

// Set gives a property of all selected widgets a value. Setting the same one
// again is undone together.
func (d *Desk) Set(prop string, v screen.Value) error {
	merge := "set " + prop
	if prop == "id" {
		if len(d.also) > 0 {
			return errors.New("each widget needs a name of its own")
		}
		return d.rename(d.main, merge, v)
	}
	main := d.main
	return d.edit(merge, func(f *screen.File, all []*screen.Node) []*screen.Node {
		for _, n := range all {
			d.ed.SetProperty(n, prop, v)
		}
		return first(f.At(main), all)
	})
}

// first puts the main widget of a selection in front.
func first(n *screen.Node, all []*screen.Node) []*screen.Node {
	return append([]*screen.Node{n}, slices.DeleteFunc(slices.Clone(all), func(x *screen.Node) bool { return x == n })...)
}

// rename changes an id, also where siblings stand relative to it.
func (d *Desk) rename(p screen.Path, merge string, v screen.Value) error {
	return d.editAt(p, merge, func(f *screen.File, n *screen.Node) {
		was := n.Get("id").Text
		n.Set("id", v)
		if was != "" && v.Text != "" {
			relink(f.Root, map[string]string{was: v.Text})
		}
	})
}

// Delete removes the selected widgets.
func (d *Desk) Delete() error {
	if err := d.checkLocks(); err != nil {
		return err
	}
	if len(d.also) == 0 {
		return d.ed.Delete()
	}
	return d.edit("", func(f *screen.File, all []*screen.Node) []*screen.Node {
		parent, _ := f.Parent(all[0])
		for _, n := range all {
			f.Remove(n)
		}
		if parent == nil {
			return nil
		}
		return []*screen.Node{parent}
	})
}

// Copy puts the selected widgets on the clipboard.
func (d *Desk) Copy() {
	var all []string
	for _, n := range d.nodes() {
		all = append(all, n.String())
	}
	if len(all) > 0 {
		*d.cfg.Clip = all
	}
}

// Cut copies the selected widgets and removes them.
func (d *Desk) Cut() error { d.Copy(); return d.Delete() }

// Paste adds what was copied.
func (d *Desk) Paste() error {
	texts := *d.cfg.Clip
	if len(texts) == 0 {
		return nil
	}
	var all []*screen.Node
	for _, text := range texts {
		f, err := screen.Parse("", text)
		if err != nil {
			return err
		}
		if d.isEffect(f.Root) {
			return d.ed.Add(text)
		}
		all = append(all, f.Root)
	}
	return d.insert(all, nil, "paste")
}

// Duplicate adds copies after the selected widgets, without their ids. Only
// what others in the copy stand relative to gets a new one.
func (d *Desk) Duplicate() error {
	if n := d.ed.Selected(); n != nil && d.isEffect(n) {
		return d.ed.Duplicate()
	}
	return d.edit("", func(f *screen.File, all []*screen.Node) []*screen.Node {
		var copies []*screen.Node
		for _, n := range all {
			parent, i := f.Parent(n)
			if parent == nil {
				continue
			}
			c := n.Clone()
			targets := targetsIn(c)
			c.Walk(func(x *screen.Node) bool {
				if !targets[x.Get("id").Text] {
					x.Unset("id")
				}
				return true
			})
			freeIDs(f, c)
			if freeIn(parent.Type) {
				d.nudgeCopy(f, n, c)
			}
			parent.Insert(i+1, c)
			copies = append(copies, c)
		}
		if copies == nil {
			return all
		}
		return copies
	})
}

// nudgeCopy keeps a copy from hiding what it was made from, at every size of
// the screen.
func (d *Desk) nudgeCopy(f *screen.File, n, c *screen.Node) {
	const by = 16
	ax, ay := d.anchorSide(f, n)
	move := func(prop string, side int) {
		if side == 1 {
			side = -1
		} else {
			side = 1
		}
		c.Set(prop, screen.NumberValue(c.Get(prop).Num()+float64(by*side)))
		for _, it := range c.Items {
			if it.When != nil {
				if x := ownItem(it.When.Values, prop); x != nil {
					x.Value = screen.NumberValue(x.Value.Num() + float64(by*side))
				}
			}
		}
	}
	move("x", ax)
	move("y", ay)
}

// Wrap puts the selected widgets into one new container.
func (d *Desk) Wrap(container string) error {
	if len(d.main) == 0 {
		return d.ed.Wrap(container)
	}
	return d.edit("", func(f *screen.File, all []*screen.Node) []*screen.Node {
		parent, i := f.Parent(all[0])
		c := &screen.Node{Type: container}
		if len(all) > 1 {
			c.Set("gap", screen.NumberValue(8))
		}
		movePlace(all[0], c, freeProps()) // the place is the container's now
		parent.Insert(i, c)
		for k, n := range all {
			clearPlace(n)
			f.Move(n, c, k)
		}
		return []*screen.Node{c}
	})
}

// freeProps say where a widget stands in a Stack.
func freeProps() []string { return append([]string{"anchor", "x", "y"}, linkNames...) }

func clearPlace(n *screen.Node) { movePlace(n, &screen.Node{}, freeProps()) }

// movePlace moves properties from one widget to another without them, also
// the values for some sizes of the screen.
func movePlace(from, to *screen.Node, props []string) {
	move := func(from, to *screen.Node) {
		for _, p := range props {
			if it := ownItem(from, p); it != nil {
				to.Set(p, it.Value)
				ownItem(to, p).After = it.After
				from.Unset(p)
			}
		}
	}
	move(from, to)
	from.Items = slices.DeleteFunc(from.Items, func(it *screen.Item) bool {
		if it.When == nil {
			return false
		}
		values := &screen.Node{OneLine: true}
		move(it.When.Values, values)
		if len(values.Items) > 0 {
			to.Items = append(to.Items, &screen.Item{When: &screen.When{Tests: slices.Clone(it.When.Tests), Values: values}})
		}
		return len(it.When.Values.Items) == 0 && len(it.When.Values.End) == 0 && len(it.Before) == 0
	})
}

// movesWithSize reports whether a widget has another place for some sizes of
// the screen.
func movesWithSize(n *screen.Node) bool {
	return slices.ContainsFunc(n.Items, func(it *screen.Item) bool {
		return it.When != nil && slices.ContainsFunc(freeProps(), func(p string) bool {
			return it.When.Values.Get(p).Kind != screen.NoValue
		})
	})
}

// canShift reports whether the selected widget has a sibling on that side.
func (d *Desk) canShift(by int) bool {
	f := d.ed.File()
	n := d.ed.Selected()
	if f == nil || n == nil || len(d.also) > 0 {
		return false
	}
	parent, i := f.Parent(n)
	return parent != nil && i+by >= 0 && i+by < len(parent.Kids())
}

// insert adds widgets where a drag ended, or without one where Add puts
// them. New containers get a size that can be seen, and in a Stack a new
// widget looks for a place without text. All of it is one step of undo.
func (d *Desk) insert(all []*screen.Node, at *landing, what string) error {
	merge := d.step(what)
	var into screen.Path
	err := d.change(merge, func(f *screen.File) []*screen.Node {
		var parent *screen.Node
		var index int
		if at != nil {
			parent, index = f.At(at.to), at.index
		} else {
			parent, index = d.place(f)
		}
		if parent == nil { // such as a screen that is a single Text
			parent, index = f.WrapRoot("Column"), 1
		}
		var added []*screen.Node
		for i, n := range all {
			if t := d.typeOf(parent); i > 0 && t != nil && t.Children == screen.OneChild {
				break
			}
			n = n.Clone()
			freeIDs(f, n)
			if what == "paste" || at != nil {
				clearPlace(n)
			}
			if freeIn(parent.Type) {
				if at != nil {
					n.Set("x", screen.NumberValue(float64(snap(at.spot.X)+16*float32(i))))
					n.Set("y", screen.NumberValue(float64(snap(at.spot.Y)+16*float32(i))))
				}
			} else if parent.Type != "Hud" {
				clearPlace(n) // means nothing there
			}
			parent.Insert(index+i, n)
			comment(parent, n, d.notes)
			added = append(added, n)
		}
		into, _ = f.PathOf(parent)
		return added
	})
	if err != nil {
		return err
	}
	d.grow(merge)
	if f := d.ed.File(); at == nil && freeIn(f.At(into).Type) {
		d.findRoom(merge)
	}
	d.ed.EndMerge()
	d.warnClash()
	return nil
}

// The least size of an empty container that a person can find and drop into.
const (
	emptyWidth  = 160
	emptyHeight = 80
)

// grow gives new empty containers a size. Only the least one is set, so that
// a container still grows with what is put into it.
func (d *Desk) grow(merge string) {
	f := d.ed.File()
	type fix struct {
		path          screen.Path
		width, height bool
	}
	var fixes []fix
	for _, root := range d.nodes() {
		root.Walk(func(n *screen.Node) bool {
			t := d.typeOf(n)
			if t == nil || t.Children != screen.ManyChildren || len(n.Kids()) > 0 {
				return true
			}
			r := d.ed.Rect(n)
			if x := (fix{width: r.Width() < 40, height: r.Height() < 40}); x.width || x.height {
				x.path, _ = f.PathOf(n)
				fixes = append(fixes, x)
			}
			return true
		})
	}
	if len(fixes) == 0 {
		return
	}
	paths := d.selection()
	// The message has the reason, and the widget is there without a size.
	_ = d.change(merge, func(f *screen.File) []*screen.Node {
		for _, x := range fixes {
			n := f.At(x.path)
			if x.width {
				n.Set("minWidth", screen.NumberValue(emptyWidth))
			}
			if x.height {
				n.Set("minHeight", screen.NumberValue(emptyHeight))
			}
		}
		return pick(f, paths)
	})
}

// selection is all selected paths with the main one first.
func (d *Desk) selection() []screen.Path {
	if d.main == nil {
		return nil
	}
	return append([]screen.Path{d.main}, d.also...)
}

func pick(f *screen.File, paths []screen.Path) []*screen.Node {
	all := make([]*screen.Node, 0, len(paths))
	for _, p := range paths {
		if n := f.At(p); n != nil {
			all = append(all, n)
		}
	}
	return all
}

// findRoom moves new widgets in a Stack below the texts that they would cover.
func (d *Desk) findRoom(merge string) {
	f := d.ed.File()
	paths := d.selection()
	taken := d.texts(paths)
	type move struct{ x, y float32 }
	moves := map[int]move{}
	for i, p := range paths {
		n := f.At(p)
		parent, _ := f.Parent(n)
		if parent == nil || d.ed.PropertyValue(n, "anchor").Kind != screen.NoValue || d.ed.PropertyValue(n, "x").Kind != screen.NoValue {
			continue
		}
		in, r := d.ed.Rect(parent), d.ed.Rect(n)
		const edge, gap = 16, 8
		spot := geometry.FromPointSize(in.Min.Add(geometry.Pt(edge, edge)), r.Size())
		if r.Width() > in.Width()-2*edge { // it fills the width
			spot = spot.TranslateXY(-edge, 0)
		}
		for range taken {
			for _, t := range taken {
				if overlaps(spot, t.rect) {
					spot = geometry.NewRect(spot.Min.X, t.rect.Max.Y+gap, spot.Width(), spot.Height())
				}
			}
		}
		if spot.Max.Y > in.Max.Y {
			continue // full; the message says what is covered
		}
		moves[i] = move{snap(spot.Min.X - in.Min.X), snapUp(spot.Min.Y - in.Min.Y)}
		taken = append(taken, words{rect: spot})
	}
	if len(moves) == 0 {
		return
	}
	_ = d.change(merge, func(f *screen.File) []*screen.Node {
		all := pick(f, paths)
		for i, m := range moves {
			all[i].Set("x", screen.NumberValue(float64(m.x)))
			all[i].Set("y", screen.NumberValue(float64(m.y)))
		}
		return all
	})
}
