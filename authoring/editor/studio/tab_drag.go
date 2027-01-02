package studio

import (
	"image"
	"slices"

	"github.com/trogonengine/trogon/authoring/editor/workspace/project"
)

// tabDrag moves the tab of a scene among the others.
type tabDrag struct {
	scene *project.Scene
	from  image.Point
	moved bool
}

// tabPlace is where a tab was painted.
type tabPlace struct {
	scene *project.Scene
	r     image.Rectangle
}

func (e *studio) moveTab(d *tabDrag, pt image.Point) {
	if by := pt.X - d.from.X; !d.moved && by*by < 36 {
		return
	}
	d.moved = true
	for _, t := range e.tabPlaces {
		if t.scene == d.scene || pt.X < t.r.Min.X || pt.X >= t.r.Max.X {
			continue
		}
		from, to := slices.Index(e.open, d.scene), slices.Index(e.open, t.scene)
		// Past the middle, so that tabs of different widths do not flicker.
		if from < 0 || to < 0 || (pt.X > (t.r.Min.X+t.r.Max.X)/2) != (to > from) {
			continue
		}
		e.open = slices.Insert(slices.Delete(e.open, from, from+1), to, d.scene)
		e.remember()
		e.redraw()
		return
	}
}

func (e *studio) endTab(d *tabDrag) {
	if d.moved {
		e.status = "Moved the tab    /    " + d.scene.Path
	} else {
		e.showScene(d.scene.Path)
	}
	e.redraw()
}

// closeOthers closes the scenes beside s, except those with changes.
func (e *studio) closeOthers(s *project.Scene) {
	kept := 0
	for _, o := range slices.Clone(e.open) {
		if o == s {
			continue
		}
		if o.Document.Dirty() || e.playedIn(o) > 0 {
			kept++
			continue
		}
		e.closeScene(o.Path)
	}
	if kept > 0 {
		e.status = "Kept open    /    " + plural(kept, "scene") + " with changes that are not saved"
	}
	e.redraw()
}

func (e *studio) tabMenu(s *project.Scene, pt image.Point) {
	others := len(e.open) < 2 || e.canCloseScene() != nil
	items := append([]popupItem{{action{icon: "scene-file", label: "Show"}, func() { e.showScene(s.Path) }}}, e.sceneItems(s.Path)...)
	if s == e.scene {
		items = append(items, popupItem{action{icon: "save", label: "Save scene as", off: e.canCopyScene() != nil}, e.askSaveAs})
	}
	items = append(items,
		popupItem{action{label: "Close", icon: "close", off: e.canCloseScene() != nil, rule: true}, func() { e.closeScene(s.Path) }},
		popupItem{action{label: "Close all others", icon: "close", off: others}, func() { e.closeOthers(s) }})
	e.showMenu(s.Path, pt, items)
}

// menuOnTab opens the menu of the tab under pt.
func (e *studio) menuOnTab(pt image.Point) bool {
	if e.tabsHeight() == 0 || !e.canMenu() {
		return false
	}
	for _, t := range e.tabPlaces {
		if pt.In(t.r) && slices.Contains(e.open, t.scene) {
			e.tabMenu(t.scene, pt)
			return true
		}
	}
	return false
}
