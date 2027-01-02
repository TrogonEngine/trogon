package studio

import (
	"errors"
	"fmt"
	"image"
	"math"
	"slices"
	"uuid"

	"github.com/trogonengine/trogon/foundation/core/contracts/platform"
)

const keyDrop = platform.KeyEnd

// span is the box around a selected object and everything under it.
type span struct{ lo, hi vec }

// spans measures the meshes of each root of the selection, in root order.
// owner gives the root of a node, or -1.
func (e *studio) spans(t *transformEdit) (boxes []span, owner func(uuid.UUID) int) {
	roots := make([]int, len(t.order))
	for i, p := range t.order {
		if roots[i] = p.root; p.parent >= 0 {
			roots[i] = roots[p.parent] // a parent comes first
		}
	}
	owner = func(id uuid.UUID) int {
		if i, ok := t.byID[id]; ok && i >= 0 {
			return roots[i]
		}
		return -1
	}
	boxes = make([]span, len(t.roots))
	seen := make([]bool, len(t.roots))
	for i := range e.nodes {
		n := &e.nodes[i]
		at := owner(n.id)
		if at < 0 || n.mesh.Mesh == (uuid.UUID{}) {
			continue
		}
		lo, hi := e.view.bounds(n)
		if seen[at] {
			for k := range 3 {
				lo[k], hi[k] = min(lo[k], boxes[at].lo[k]), max(hi[k], boxes[at].hi[k])
			}
		}
		boxes[at], seen[at] = span{lo, hi}, true
	}
	for i, r := range t.roots {
		if !seen[i] {
			boxes[i].lo, boxes[i].hi = e.view.bounds(&e.nodes[e.at(r.id)])
		}
	}
	return boxes, owner
}

// arrange moves the selected objects with fn, as one undo step.
func (e *studio) arrange(label string, fn func(*transformEdit) error) error {
	switch {
	case e.play != nil:
		return errors.New("stop Play before editing the document")
	case e.none():
		return errors.New("select an object first")
	case !e.editable3D():
		return errors.New("select scene objects in the 3D view")
	}
	t, err := e.transformSelection()
	if err == nil {
		err = fn(t)
	}
	if err == nil {
		err = t.commit(e, label)
	}
	e.refresh(e.current().id)
	return err
}

// dropObjects puts each selected object on the highest surface under it.
// An object that is sunk in by less than half comes up.
func (e *studio) dropObjects() error {
	onto, moved := "", false
	err := e.arrange("Put on surface", func(t *transformEdit) error {
		boxes, owner := e.spans(t)
		order := make([]int, len(boxes))
		for i := range order {
			order[i] = i
		}
		// The lowest goes first, so that the next one can land on it.
		slices.SortStableFunc(order, func(a, b int) int {
			if boxes[a].lo[1] < boxes[b].lo[1] {
				return -1
			}
			return 1
		})
		for _, i := range order {
			b := boxes[i]
			y, name, ok := e.surfaceUnder(b, func(id uuid.UUID) bool { return owner(id) == i })
			if !ok {
				n, _ := e.find(t.roots[i].id)
				return fmt.Errorf("there is nothing under %s", n.name)
			}
			onto = name
			by := y - b.lo[1]
			if math.Abs(float64(by)) < 1e-4 {
				continue
			}
			moved = true
			if err := t.roots[i].shift(vec{0, by, 0}); err != nil {
				return err
			}
			t.show(e.nodes)
		}
		return nil
	})
	switch {
	case err != nil:
		return err
	case !moved:
		e.status = "Already on " + onto
	case len(e.group) > 1:
		e.status = "Put on what is under them"
	default:
		e.status = "Put on " + onto
	}
	return nil
}

// surfaceUnder finds the highest surface below the middle of b, from the
// meshes that skip does not name. Without one it is the ground.
func (e *studio) surfaceUnder(b span, skip func(uuid.UUID) bool) (y float32, name string, ok bool) {
	limit := (b.lo[1]+b.hi[1])/2 + 1e-4
	take := func(h float32, what string) {
		if h <= limit && (!ok || h > y) {
			y, name, ok = h, what, true
		}
	}
	for i := range e.nodes {
		n := &e.nodes[i]
		if n.land != nil || n.hidden || n.mesh.Mesh == (uuid.UUID{}) || skip(n.id) {
			continue
		}
		lo, hi := e.view.bounds(n)
		x0, x1, z0, z1 := max(lo[0], b.lo[0]), min(hi[0], b.hi[0]), max(lo[2], b.lo[2]), min(hi[2], b.hi[2])
		if x0 >= x1 || z0 >= z1 {
			continue
		}
		if h, found := e.view.solid(n).top(x0, x1, z0, z1); found {
			take(h, n.name)
		}
	}
	x, z := (b.lo[0]+b.hi[0])/2, (b.lo[2]+b.hi[2])/2
	if m, land := e.view.terrain(); land {
		if h, found := m.Height(x, z); found {
			take(h, "the terrain")
		}
	} else if !ok {
		take(floorLevel, "the grid")
	}
	return y, name, ok
}

// top is the highest point of the box over a rectangle of the ground, from
// nine rays down.
func (b solidBox) top(x0, x1, z0, z1 float32) (best float32, ok bool) {
	for k, arm := range b.arms {
		if arm == (vec{}) { // a flat mesh: a ray needs some thickness to meet
			if side := b.arms[(k+1)%3].Cross(b.arms[(k+2)%3]); side != (vec{}) {
				b.arms[k] = side.Normalize().Mul(1e-4)
			}
		}
	}
	for _, u := range []float32{.001, .5, .999} {
		for _, w := range []float32{.001, .5, .999} {
			from := vec{x0 + (x1-x0)*u, 0, z0 + (z1-z0)*w}.Sub(b.mid)
			lo, hi := float32(-math.MaxFloat32), float32(math.MaxFloat32)
			for _, arm := range b.arms {
				size := arm.Dot(arm)
				at, up := from.Dot(arm), arm[1]
				if up == 0 {
					if at < -size || at > size {
						lo, hi = 1, 0
						break
					}
					continue
				}
				p, q := (-size-at)/up, (size-at)/up
				lo, hi = max(lo, min(p, q)), min(hi, max(p, q))
			}
			if lo <= hi && hi < math.MaxFloat32 && (!ok || hi > best) {
				best, ok = hi, true
			}
		}
	}
	return best, ok
}

type alignSide int

const (
	lowSide alignSide = iota
	middleSide
	highSide
)

// alignObjects lines up the selected objects on one side, or on the centre,
// of the box around all of them.
func (e *studio) alignObjects(axis int, side alignSide) error {
	return e.arrange("Align", func(t *transformEdit) error {
		boxes, _ := e.spans(t)
		if len(boxes) < 2 {
			return errors.New("select two objects or more")
		}
		all := boxes[0]
		for _, b := range boxes[1:] {
			all.lo[axis], all.hi[axis] = min(all.lo[axis], b.lo[axis]), max(all.hi[axis], b.hi[axis])
		}
		for i, b := range boxes {
			var by vec
			switch side {
			case lowSide:
				by[axis] = all.lo[axis] - b.lo[axis]
			case middleSide:
				by[axis] = (all.lo[axis] + all.hi[axis] - b.lo[axis] - b.hi[axis]) / 2
			case highSide:
				by[axis] = all.hi[axis] - b.hi[axis]
			}
			if err := t.roots[i].shift(by); err != nil {
				return err
			}
		}
		return nil
	})
}

// spaceObjects leaves the same gap between each selected object and the
// next along an axis. The first and the last stay.
func (e *studio) spaceObjects(axis int) error {
	return e.arrange("Space evenly", func(t *transformEdit) error {
		boxes, _ := e.spans(t)
		if len(boxes) < 3 {
			return errors.New("select three objects or more")
		}
		order := make([]int, len(boxes))
		var sizes float32
		for i, b := range boxes {
			order[i] = i
			sizes += b.hi[axis] - b.lo[axis]
		}
		slices.SortStableFunc(order, func(a, b int) int {
			x, y := boxes[a], boxes[b]
			if x.lo[axis]+x.hi[axis] < y.lo[axis]+y.hi[axis] {
				return -1
			}
			return 1
		})
		first, last := boxes[order[0]], boxes[order[len(order)-1]]
		gap := (last.hi[axis] - first.lo[axis] - sizes) / float32(len(order)-1)
		at := first.hi[axis] + gap
		for _, i := range order[1 : len(order)-1] {
			b := boxes[i]
			var by vec
			by[axis] = at - b.lo[axis]
			if err := t.roots[i].shift(by); err != nil {
				return err
			}
			at += b.hi[axis] - b.lo[axis] + gap
		}
		return nil
	})
}

// arrangeItems are the rows of an object's menu that place it by others.
func (e *studio) arrangeItems(at image.Point) []popupItem {
	if e.flat {
		return nil
	}
	off := !e.editable3D()
	items := []popupItem{{action{icon: "chevron-down", label: "Put on surface below", key: "End", off: off}, func() { e.execute(keyDrop, false) }}}
	if len(e.group) > 1 {
		items = append(items, popupItem{action{icon: "panel", label: "Align and space", off: off}, func() { e.alignMenu(at) }})
	}
	return items
}

func (e *studio) alignMenu(at image.Point) {
	var items []popupItem
	add := func(icon, label string, off bool, fn func() error) {
		items = append(items, popupItem{action{icon: icon, label: label, off: off}, func() {
			if err := fn(); err != nil {
				e.fail(err)
				return
			}
			e.status = label + "    /    Ctrl+Z puts them back"
		}})
	}
	for axis, names := range [3][3]string{
		{"Align low sides on X", "Align centres on X", "Align high sides on X"},
		{"Align bottoms on Y", "Align centres on Y", "Align tops on Y"},
		{"Align low sides on Z", "Align centres on Z", "Align high sides on Z"},
	} {
		for side, name := range names {
			add("panel", name, false, func() error { return e.alignObjects(axis, alignSide(side)) })
		}
	}
	for axis, name := range []string{"X", "Y", "Z"} {
		add("grid", "Space evenly on "+name, len(e.group) < 3, func() error { return e.spaceObjects(axis) })
	}
	e.showMenu(fmt.Sprintf("Align %d objects", len(e.group)), at, items)
}
