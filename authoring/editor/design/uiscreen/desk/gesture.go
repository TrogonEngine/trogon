package desk

import (
	"math"
	"slices"

	"github.com/trogonengine/trogon/presentation/ui/geometry"
	"github.com/trogonengine/trogon/presentation/ui/screen"
)

type gestureKind uint8

const (
	pressing gestureKind = iota // may still become one of the others
	yielded                     // the stock canvas has it: a handle or an entry
	moving                      // selected widgets
	boxing                      // a frame that selects what is in it
	adding                      // a new widget from the Add list
)

// gesture is what the pointer does while its button is down.
type gesture struct {
	kind   gestureKind
	from   geometry.Point // on the screen
	at     geometry.Point
	node   screen.Path   // under the press
	keep   []screen.Path // what was selected before
	ctrl   bool
	more   bool // adds to what is selected
	given  bool // the stock canvas has the press too
	silent bool // the press has chosen its widget already

	// Of a move.
	paths  []screen.Path // what moves, the pressed one first
	rects  []geometry.Rect
	x, y   []float32
	merge  string
	live   bool // the file has changed already
	land   *landing
	guides []geometry.Rect // lines that edges have in common
	gaps   []gap
	clash  []clash

	add  []*screen.Node // of a new widget
	name string
}

// gap is a distance between two edges.
type gap struct {
	a, b geometry.Point
	size float32
}

// beginMove starts moving the selected widgets by the one under the press.
func (d *Desk) beginMove(g *gesture) bool {
	f := d.ed.File()
	n := f.At(g.node)
	if n == nil || d.isEffect(n) {
		return false
	}
	if d.checkLocks() != nil {
		return false
	}
	g.kind, g.merge = moving, d.step("drag")
	parent, _ := f.Parent(n)
	add := func(p screen.Path) {
		m := f.At(p)
		g.paths = append(g.paths, p)
		g.rects = append(g.rects, d.ed.Rect(m))
		g.x = append(g.x, float32(d.ed.PropertyValue(m, "x").Num()))
		g.y = append(g.y, float32(d.ed.PropertyValue(m, "y").Num()))
	}
	main := g.node
	for _, p := range d.Paths() {
		if within(g.node, p) {
			main = p
		}
	}
	if m := f.At(main); m != n {
		n = m
		parent, _ = f.Parent(n)
	}
	add(main)
	for _, p := range d.Paths() {
		m := f.At(p)
		if other, _ := f.Parent(m); !slices.Equal(p, main) && m != nil && (other == parent || !freeIn(typeName(parent))) {
			add(p)
		}
	}
	return true
}

func typeName(n *screen.Node) string {
	if n == nil {
		return ""
	}
	return n.Type
}

// moveTo follows the pointer. loose keeps a free widget in its container and
// turns lining up off. In a free container the widgets move at once,
// and elsewhere a mark shows where they would land.
func (d *Desk) moveTo(g *gesture, p geometry.Point, loose bool) {
	g.at, g.guides, g.gaps, g.clash = p, nil, nil, nil
	f := d.ed.File()
	n := f.At(g.paths[0])
	parent, index := f.Parent(n)
	g.land = d.land(p, g.paths, d.stage.scale())
	here := screen.Path(nil)
	if parent != nil {
		here = g.paths[0][:len(g.paths[0])-1]
	}
	if loose && d.isFree(f, n) {
		g.land = nil // stays in its container, also over another one
	}
	same := g.land != nil && parent != nil && slices.Equal(g.land.to, here)
	if d.isFree(f, n) && (g.land == nil || same || parent == nil) {
		g.land = nil
		d.slide(g, p.Sub(g.from), loose)
		return
	}
	if parent == nil {
		g.land = nil
		return
	}
	if same && len(g.paths) == 1 && (g.land.index == index || g.land.index == index+1) {
		g.land = nil // it is there already
	}
	if g.land != nil && g.land.free {
		g.land.spot = g.rects[0].Min.Add(p.Sub(g.from)).Sub(d.ed.Rect(f.At(g.land.to)).Min)
		g.clash = d.clashes(g.paths, p.Sub(g.from).Add(g.rects[0].Min).Sub(d.ed.Rect(n).Min))
	}
}

// slide moves free widgets by a distance, and to the edges and the middle of
// what is around if they are close. loose turns that off.
func (d *Desk) slide(g *gesture, by geometry.Point, loose bool) {
	f := d.ed.File()
	n := f.At(g.paths[0])
	around := d.around(g.paths)
	r := g.rects[0].Translate(by)
	reach := 6 / d.stage.scale()
	pull := func(low, high float32, edges func(geometry.Rect) (low, high float32)) (float32, bool) {
		best, found := reach, false
		for _, o := range around {
			a, b := edges(o)
			for _, x := range []float32{a - low, b - high, a - high, b - low, (a+b)/2 - (low+high)/2} {
				if abs(x) < abs(best) || !found && abs(x) <= reach {
					best, found = x, true
				}
			}
		}
		return best, found
	}
	var dx, dy float32
	var onX, onY bool
	if !loose {
		if dx, onX = pull(r.Min.X, r.Max.X, acrossX); onX {
			by.X += dx
		}
		if dy, onY = pull(r.Min.Y, r.Max.Y, acrossY); onY {
			by.Y += dy
		}
	}
	ax, ay := d.anchorSide(f, n)
	place := func(side int, was, by float32, on bool) float32 {
		if side == 1 {
			by = -by
		}
		switch {
		case on: // half a point is what a middle can need
			return float32(math.Round(float64(was+by)*2) / 2)
		case loose:
			return float32(math.Round(float64(was + by)))
		}
		return snap(was + by)
	}
	x0, y0 := place(ax, g.x[0], by.X, onX), place(ay, g.y[0], by.Y, onY)
	stepX, stepY := x0-g.x[0], y0-g.y[0]
	if ax == 1 {
		stepX = -stepX
	}
	if ay == 1 {
		stepY = -stepY
	}
	before := d.ed.Text()
	if d.change(g.merge, func(f *screen.File) []*screen.Node {
		all := pick(f, g.paths)
		for i, n := range all {
			ax, ay := d.anchorSide(f, n)
			x, y := stepX, stepY
			if ax == 1 {
				x = -x
			}
			if ay == 1 {
				y = -y
			}
			d.ed.SetProperty(n, "x", screen.NumberValue(float64(g.x[i]+x)))
			d.ed.SetProperty(n, "y", screen.NumberValue(float64(g.y[i]+y)))
		}
		return all
	}) != nil {
		return
	}
	// Without a change there is no step for Esc to take back.
	g.live = g.live || d.ed.Text() != before
	d.measure(g, around)
	g.clash = d.clashes(g.paths, geometry.Point{})
}

func acrossX(r geometry.Rect) (low, high float32) { return r.Min.X, r.Max.X }
func acrossY(r geometry.Rect) (low, high float32) { return r.Min.Y, r.Max.Y }

func abs(v float32) float32 { return max(v, -v) }

// around returns the places that a free widget lines up with: its container
// first, and then its visible siblings.
func (d *Desk) around(paths []screen.Path) []geometry.Rect {
	f := d.ed.File()
	parent, _ := f.Parent(f.At(paths[0]))
	if parent == nil {
		return []geometry.Rect{geometry.FromPointSize(geometry.Point{}, d.ed.Size())}
	}
	all := []geometry.Rect{d.ed.Rect(parent)}
	moving := pick(f, paths)
	for _, kid := range parent.Kids() {
		if r := d.ed.Rect(kid); !slices.Contains(moving, kid) && !r.IsEmpty() {
			all = append(all, r)
		}
	}
	return all
}

// measure finds the lines that the moved widget shares with others, and its
// distance to the nearest thing on each side.
func (d *Desk) measure(g *gesture, around []geometry.Rect) {
	r := d.ed.Rect(d.ed.File().At(g.paths[0]))
	same := func(a, b float32) bool { return abs(a-b) < .6 }
	for _, o := range around {
		c, m := o.Center(), r.Center()
		top, bottom := min(o.Min.Y, r.Min.Y), max(o.Max.Y, r.Max.Y)
		left, right := min(o.Min.X, r.Min.X), max(o.Max.X, r.Max.X)
		for _, x := range [][2]float32{{o.Min.X, r.Min.X}, {o.Max.X, r.Max.X}, {o.Min.X, r.Max.X}, {o.Max.X, r.Min.X}, {c.X, m.X}} {
			if same(x[0], x[1]) {
				g.guides = append(g.guides, geometry.NewRect(x[0], top, 0, bottom-top))
			}
		}
		for _, y := range [][2]float32{{o.Min.Y, r.Min.Y}, {o.Max.Y, r.Max.Y}, {o.Min.Y, r.Max.Y}, {o.Max.Y, r.Min.Y}, {c.Y, m.Y}} {
			if same(y[0], y[1]) {
				g.guides = append(g.guides, geometry.NewRect(left, y[0], right-left, 0))
			}
		}
	}
	in, c := around[0], r.Center()
	left, right, up, down := r.Min.X-in.Min.X, in.Max.X-r.Max.X, r.Min.Y-in.Min.Y, in.Max.Y-r.Max.Y
	nearest := func(size *float32, now float32) {
		if now >= 0 && now < *size {
			*size = now
		}
	}
	for _, o := range around[1:] {
		if o.Min.Y < r.Max.Y && o.Max.Y > r.Min.Y {
			nearest(&left, r.Min.X-o.Max.X)
			nearest(&right, o.Min.X-r.Max.X)
		}
		if o.Min.X < r.Max.X && o.Max.X > r.Min.X {
			nearest(&up, r.Min.Y-o.Max.Y)
			nearest(&down, o.Min.Y-r.Max.Y)
		}
	}
	for _, x := range []gap{
		{geometry.Pt(r.Min.X-left, c.Y), geometry.Pt(r.Min.X, c.Y), left}, {geometry.Pt(r.Max.X, c.Y), geometry.Pt(r.Max.X+right, c.Y), right},
		{geometry.Pt(c.X, r.Min.Y-up), geometry.Pt(c.X, r.Min.Y), up}, {geometry.Pt(c.X, r.Max.Y), geometry.Pt(c.X, r.Max.Y+down), down},
	} {
		if x.size >= 1 {
			g.gaps = append(g.gaps, x)
		}
	}
}

// drop ends a move.
func (d *Desk) drop(g *gesture) {
	if l := g.land; l != nil {
		_ = d.moveInto(g, l) // Message has the error
	}
	d.ed.EndMerge()
	d.warnClash()
}

func (d *Desk) moveInto(g *gesture, l *landing) error {
	return d.change(g.merge, func(f *screen.File) []*screen.Node {
		to, all := f.At(l.to), pick(f, g.paths)
		if t := d.typeOf(to); t != nil && t.Children == screen.OneChild {
			all = all[:1]
		}
		inOrder := slices.Clone(all)
		slices.SortFunc(inOrder, func(a, b *screen.Node) int {
			p, _ := f.PathOf(a)
			q, _ := f.PathOf(b)
			return comparePaths(p, q)
		})
		// The sibling that they go before stays the same while they move.
		var before *screen.Node
		for _, kid := range to.Kids()[min(l.index, len(to.Kids())):] {
			if !slices.Contains(all, kid) {
				before = kid
				break
			}
		}
		for _, n := range inOrder {
			from, _ := f.Parent(n)
			i := slices.Index(to.Kids(), before)
			if i < 0 {
				i = len(to.Kids())
			}
			f.Move(n, to, i)
			if from == to {
				continue
			}
			if l.free {
				k := slices.Index(all, n)
				clearPlace(n)
				by := g.rects[k].Min.Sub(g.rects[0].Min)
				// The new container is there at every size of the screen, and
				// so is the place in it, also if changes are for one size.
				n.Set("x", screen.NumberValue(float64(snap(l.spot.X+by.X))))
				n.Set("y", screen.NumberValue(float64(snap(l.spot.Y+by.Y))))
			} else if to.Type == "Hud" {
				for _, p := range linkNames {
					n.Unset(p)
				}
			} else {
				clearPlace(n)
			}
		}
		return all
	})
}

// enclosed returns the outermost widgets that stand completely in a frame.
func (d *Desk) enclosed(r geometry.Rect) []screen.Path {
	f := d.ed.File()
	var all []screen.Path
	var walk func(n *screen.Node, p screen.Path)
	walk = func(n *screen.Node, p screen.Path) {
		b := d.ed.Rect(n)
		if len(p) > 0 && d.ownLock(p) {
			return
		}
		if len(p) > 0 && !b.IsEmpty() && b.Min.X >= r.Min.X && b.Min.Y >= r.Min.Y && b.Max.X <= r.Max.X && b.Max.Y <= r.Max.Y {
			all = append(all, p)
			return
		}
		for i, kid := range n.Kids() {
			if !d.isEffect(kid) {
				walk(kid, append(p[:len(p):len(p)], i))
			}
		}
	}
	walk(f.Root, screen.Path{})
	return all
}

func frame(a, b geometry.Point) geometry.Rect {
	return geometry.Rect{Min: geometry.Pt(min(a.X, b.X), min(a.Y, b.Y)), Max: geometry.Pt(max(a.X, b.X), max(a.Y, b.Y))}
}
