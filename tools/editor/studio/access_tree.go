package studio

import (
	"fmt"
	"image"
	"slices"
	"time"
	"uuid"

	"github.com/trogonengine/trogon/foundation/core/contracts/platform"
	"github.com/trogonengine/trogon/foundation/core/contracts/world"
	"github.com/trogonengine/trogon/presentation/ui/screen"
)

// AccessibleObject represents an authored scene or canvas object. An empty
// ParentID denotes a top-level object. Position uses world or design units.
// Objects are read-only to assistive clients. Local keyboard navigation
// drives the same selection that Studio draws.
type AccessibleObject struct {
	ID, ParentID, Name, Kind, Position string
	Selected, Focused                  bool
}

func (e *studio) canBrowse() bool {
	if e.accessScope() != "" || e.char.on || e.conflict != nil || e.recording != nil || e.play != nil || e.game.host != nil || e.prefab.plan != nil {
		return false
	}
	if e.design.on {
		d := &e.design
		return d.live == nil && d.editor != nil && !d.editor.App.Window().HasOverlays() && d.s != nil && d.s.File() != nil && d.s.File().Root != nil
	}
	return e.scene != nil && len(e.nodes) > 0
}

// sceneOrder walks visible entities parent first, retaining the hierarchy
// panel's sibling order. A hidden parent makes its children roots.
// The caller must not change the lists. In Edit the store's change
// counter catches reparenting and sibling edits between refreshes. Play
// refreshes the nodes on structural changes, but also moves them every tick.
func (e *studio) sceneOrder() ([]int, []int) {
	c := &e.tree.kept
	st := e.store()
	if c.scene == e.scene && c.play == e.play && c.refreshes == e.refreshes &&
		len(c.parents) == len(e.nodes) && (e.play != nil || c.changes == st.Changes()) {
		return c.order, c.parents
	}
	// Bucket zero holds the roots. The other buckets are indexed by the
	// parent's node index plus one. Share one backing array across families.
	parents := make([]int, len(e.nodes))
	counts := make([]int, len(e.nodes)+1)
	for i := range e.nodes {
		n := &e.nodes[i]
		p := -1
		var parent uuid.UUID
		if n.kind != authored && e.graph != nil {
			parent = e.graph.host
		} else if obj, ok := st.Lookup(n.id); ok {
			if v, ok := st.Get(obj, world.ParentComponentID).(*world.Parent); ok {
				parent = v.Entity
			}
		}
		if j := e.at(parent); j >= 0 && i != j {
			p = j
		}
		parents[i] = p
		counts[p+1]++
	}
	children := make([][]int, len(counts))
	indices := make([]int, len(e.nodes))
	for i, count := range counts {
		children[i], indices = indices[:0:count], indices[count:]
	}
	for i, p := range parents {
		children[p+1] = append(children[p+1], i)
	}
	e.sortSiblings(children)
	order := make([]int, 0, len(e.nodes))
	depth := make([]int, len(e.nodes))
	holds := make([]bool, len(e.nodes))
	seen := make([]bool, len(e.nodes))
	var visit func(int, int)
	visit = func(i, p int) {
		if seen[i] {
			return
		}
		seen[i] = true
		order = append(order, i)
		parents[i] = p
		if p >= 0 {
			depth[i], holds[p] = depth[p]+1, true
		}
		for _, child := range children[i+1] {
			visit(child, i)
		}
	}
	for _, i := range children[0] {
		visit(i, -1)
	}
	// A malformed cycle has no root. Visit each remaining node once.
	for i := range e.nodes {
		visit(i, -1)
	}
	*c = keptOrder{scene: e.scene, play: e.play, refreshes: e.refreshes, changes: st.Changes(),
		order: order, parents: parents, depth: depth, holds: holds}
	return order, parents
}

func (e *studio) objectTree() []AccessibleObject {
	focus := e.access.browsing && !e.access.inactive
	if e.design.on {
		d := e.design.s
		selected := d.Selected()
		ids := e.access.canvas.sync(d.File(), selected)
		var result []AccessibleObject
		var walk func(*screen.Node, string)
		walk = func(n *screen.Node, parent string) {
			r := d.Rect(n)
			// Never use a property, label, field value or diagnostic as a name.
			result = append(result, AccessibleObject{ID: ids[n], ParentID: parent, Kind: n.Type, Name: humanize(n.Type), Position: fmt.Sprintf("x %g, y %g", r.Min.X, r.Min.Y), Selected: n == selected, Focused: focus && n == selected})
			for _, child := range n.Kids() {
				walk(child, ids[n])
			}
		}
		walk(d.File().Root, "")
		return result
	}
	order, parents := e.sceneOrder()
	result := []AccessibleObject{{ID: "scene", Name: "Scene", Kind: "Hierarchy"}}
	for _, i := range order {
		n := e.nodes[i]
		parent := "scene"
		if p := parents[i]; p >= 0 {
			parent = "scene/" + e.nodes[p].id.String()
		}
		kind := "Entity"
		switch {
		case n.kind != authored:
			kind = "Graph instance"
		case n.land != nil:
			kind = "Terrain"
		case n.mesh.Mesh != (uuid.UUID{}):
			kind = "Mesh"
		case n.holds:
			kind = "Group"
		case n.piece != nil:
			kind = "Layout piece"
		}
		v := n.pose.Position
		result = append(result, AccessibleObject{ID: "scene/" + n.id.String(), ParentID: parent, Name: n.name, Kind: kind, Position: fmt.Sprintf("x %g, y %g, z %g", v[0], v[1], v[2]), Selected: e.selected == i || e.marked(n.id), Focused: focus && e.selected == i})
	}
	return result
}

func (e *studio) browseKey(key platform.Key, shift bool) {
	delta := 0
	switch key {
	case platform.KeyEscape:
		e.leaveControls()
		return
	case platform.KeyUp, platform.KeyLeft:
		delta = -1
	case platform.KeyDown, platform.KeyRight:
		delta = 1
	case platform.KeyTab:
		delta = 1
		if shift {
			delta = -1
		}
	case platform.KeyEnter:
	case platform.KeyDelete:
		if e.painted.X == 0 || shift {
			return
		} // require a paint before another deletion
	default:
		return
	}
	if e.design.on {
		d := &e.design
		d.held = 0
		switch {
		case d.s.Selected() == nil:
			d.s.Select(d.s.File().Root)
		case key == platform.KeyDelete || shift && (key == platform.KeyUp || key == platform.KeyDown):
			e.editCanvas(delta)
		case delta != 0:
			d.s.SelectNext(delta)
		}
		d.editor.RequestRedraw()
		e.painted = image.Point{}
		return
	}
	order, _ := e.sceneOrder()
	at := slices.Index(order, e.selected)
	if at < 0 && delta <= 0 {
		at = 0 // nothing is selected: step to the last one, or stay at the first
	}
	if key == platform.KeyDelete {
		n := e.current()
		if n.kind != authored || n.land != nil || n.piece != nil || e.graph != nil || len(order) < 2 {
			e.status = "Select a removable entity and keep one scene object"
		} else if err := e.deletable(); err != nil {
			e.fail(err)
		} else if err := e.scene.Document.DeleteLeaf(n.id); err != nil {
			e.fail(err)
		} else {
			next := at + 1
			if next == len(order) {
				next = at - 1
			}
			e.refresh(e.nodes[order[next]].id)
			e.status = "Deleted entity"
		}
	} else {
		e.pick(order[(at+delta+len(order))%len(order)], false)
	}
	e.focusPicked()
	e.remember()
	e.redraw()
}

// A designer edit reparses the file. Keep opaque tokens for the current
// document only. Explicit widget ids are local matching keys, never sent
// to clients. Anonymous siblings retain their tokens across keyboard edits.
type canvasIdentity struct {
	serial   uint64
	file     *screen.File
	ids      map[*screen.Node]string
	selected *screen.Node
}

func (c *canvasIdentity) sync(f *screen.File, selected *screen.Node) map[*screen.Node]string {
	if c.file != f {
		// A pointer reorder also reparses the file. The designer carries its
		// selection to the new path. Match that move before pairing siblings.
		var parent *screen.Node
		var before []*screen.Node
		if c.file != nil && c.selected != nil && selected != nil {
			old, _ := c.file.PathOf(c.selected)
			now, _ := f.PathOf(selected)
			if n := len(old); n > 0 && n == len(now) && slices.Equal(old[:n-1], now[:n-1]) {
				a, b := old[n-1], now[n-1]
				prev := c.file.At(old[:n-1])
				kids := prev.Kids()
				count := len(f.At(now[:n-1]).Kids())
				switch {
				case count == len(kids)-1:
					parent, before = prev, slices.Delete(kids, a, a+1)
				case count == len(kids) && a != b && selected.Type == c.selected.Type:
					kids = slices.Delete(kids, a, a+1)
					parent, before = prev, slices.Insert(kids, b, c.selected)
				}
			}
		}
		c.rebind(f, parent, before)
	}
	c.selected = selected
	return c.ids
}

// before replaces one parent's previous child order after Shift or Delete.
// For identical siblings Shift can change selection without changing the file.
func (c *canvasIdentity) rebind(f *screen.File, parent *screen.Node, before []*screen.Node) {
	type key struct{ parent, kind, id string }
	old := map[key][]string{}
	match := func(n *screen.Node, p string) key {
		id := n.Get("id").Text
		if id != "" {
			p = ""
		}
		return key{p, n.Type, id}
	}
	var collect func(*screen.Node, string)
	collect = func(n *screen.Node, p string) {
		k := match(n, p)
		old[k] = append(old[k], c.ids[n])
		kids := n.Kids()
		if n == parent {
			kids = before
		}
		for _, child := range kids {
			collect(child, c.ids[n])
		}
	}
	if c.file != nil {
		collect(c.file.Root, "")
	}
	c.file = f
	c.ids = map[*screen.Node]string{}
	var assign func(*screen.Node, string)
	assign = func(n *screen.Node, p string) {
		k := match(n, p)
		if pool := old[k]; len(pool) > 0 {
			c.ids[n] = pool[0]
			old[k] = pool[1:]
		} else {
			c.serial++
			c.ids[n] = fmt.Sprintf("canvas/%d", c.serial)
		}
		for _, child := range n.Kids() {
			assign(child, c.ids[n])
		}
	}
	assign(f.Root, "")
}

func (e *studio) editCanvas(delta int) {
	d := e.design.s
	f := d.File()
	parent, i := f.Parent(d.Selected())
	if parent == nil {
		return
	}
	kids := parent.Kids()
	if i+delta < 0 || i+delta >= len(kids) {
		return
	}
	c := &e.access.canvas
	c.sync(f, d.Selected())
	var err error
	if delta == 0 {
		err = d.Delete()
		kids = slices.Delete(kids, i, i+1)
	} else {
		err = d.Shift(delta)
		kids[i], kids[i+delta] = kids[i+delta], kids[i]
	}
	if err == nil {
		c.rebind(d.File(), parent, kids)
		c.selected = d.Selected()
		e.design.edited = time.Now()
	}
}
