package studio

import (
	"image"
	"path"
	"slices"
	"strings"

	theme "github.com/trogonengine/trogon/presentation/ui/style/studio"
)

// The folders of the project at the left of the assets panel. A narrow panel
// keeps its width for the files, unless the person wants the folders.
type treeWish int

const (
	treeAuto treeWish = iota
	treeShown
	treeHidden
)

const (
	assetTreeW    = 176
	assetTreeH    = 24
	assetTreeRoom = 660 // the panel has to be this wide to show the folders by itself
	assetTreeMin  = 400 // and this wide to show them at all
)

type folderTree struct {
	area   image.Rectangle
	top    int
	shown  int
	total  int
	wheel  float32
	open   map[string]bool // what the person opened or closed
	inside string          // the folder that was brought into sight last
}

type folderRow struct {
	dir   string
	depth int
	more  bool // it has folders in it
	open  bool
}

func (e *studio) folderTreeShown() bool {
	w := e.assetsRect(e.size).Dx()
	switch e.assetKeep.Tree {
	case treeShown:
		return w >= assetTreeMin
	case treeHidden:
		return false
	}
	return w >= assetTreeRoom
}

func (e *studio) toggleAssetTree() {
	next := treeShown
	if e.folderTreeShown() {
		next = treeHidden
	} else if e.assetsRect(e.size).Dx() < assetTreeMin {
		e.assetPanel.say("The panel is too narrow for the folders", true)
	}
	e.assetKeep.Tree = next
	e.saveAssetKeep()
}

// paintTreeSwitch draws the button that shows or folds the folders. It
// returns where the path may start.
func (e *studio) paintTreeSwitch(p painter, r image.Rectangle) int {
	at := image.Rect(r.Min.X-4, r.Min.Y, r.Min.X+20, r.Max.Y)
	on := e.folderTreeShown()
	ink, name := uint32(theme.Quiet), "Show the folders at the left"
	if on {
		ink, name = theme.Jade, "Fold the folders at the left"
	}
	if p.over(at) {
		ink = theme.Bright
	}
	p.icon("hierarchy", (at.Min.X+at.Max.X)/2, (at.Min.Y+at.Max.Y)/2, 13, ink)
	p.register(at, button{name: name, tip: name, field: "assets/tree-switch", selected: on, do: e.toggleAssetTree})
	return at.Max.X + 6
}

// opened reports whether the tree shows what is in a folder. The way to the
// open folder is always in sight, until the person closes it.
func (ui *assetPanel) opened(dir string) bool {
	if open, ok := ui.tree.open[dir]; ok {
		return open
	}
	return dir == "." || strings.HasPrefix(ui.dir, dir+"/")
}

func (ui *assetPanel) folderRows() []folderRow {
	inside := map[string][]string{}
	for _, f := range ui.folders {
		inside[path.Dir(f)] = append(inside[path.Dir(f)], f)
	}
	var rows []folderRow
	var add func(dir string, depth int)
	add = func(dir string, depth int) {
		row := folderRow{dir: dir, depth: depth, more: len(inside[dir]) > 0, open: ui.opened(dir)}
		rows = append(rows, row)
		if row.open {
			for _, f := range inside[dir] {
				add(f, depth+1)
			}
		}
	}
	add(".", 0)
	return rows
}

func (e *studio) paintAssetTree(p painter, r image.Rectangle) {
	ui := e.assetPanel
	t := &ui.tree
	t.area = r
	p.fill(r, theme.Coal)
	p.vline(r.Max.X-1, r.Min.Y, r.Max.Y, theme.Seam)
	y := r.Min.Y
	for _, k := range []assetKind{favouriteKind, recentKind} {
		row := image.Rect(r.Min.X+4, y, r.Max.X-6, y+assetTreeH)
		on := ui.kind == k
		ink := e.paintTreeBack(p, row, on)
		p.icon(assetKinds[k].icon, row.Min.X+14, y+assetTreeH/2, 13, theme.Quiet)
		p.text(image.Rect(row.Min.X+28, y, row.Max.X, row.Max.Y), assetKinds[k].name, theme.Small, ink, false)
		p.register(row, button{name: assetKinds[k].name, field: "assets/list/" + assetKinds[k].icon, selected: on, do: func() { ui.showKind(k) }})
		y += assetTreeH
	}
	p.hline(r.Min.X+8, r.Max.X-8, y+1, theme.Seam)
	y += 4
	if ui.index == nil {
		return
	}
	rows := ui.folderRows()
	t.total, t.shown = len(rows), max(0, (r.Max.Y-y)/assetTreeH)
	if t.shown == 0 {
		return
	}
	if t.inside != ui.dir {
		t.inside = ui.dir
		if i := slices.IndexFunc(rows, func(f folderRow) bool { return f.dir == ui.dir }); i >= 0 {
			t.top = max(i-t.shown+1, min(t.top, i))
		}
	}
	t.top = max(0, min(t.top, t.total-t.shown))
	for _, f := range rows[t.top:min(len(rows), t.top+t.shown)] {
		row := image.Rect(r.Min.X+4, y, r.Max.X-10, y+assetTreeH)
		y += assetTreeH
		on := f.dir == ui.dir && !ui.searching()
		ink := e.paintTreeBack(p, row, on)
		if e.dropsOn(f.dir) {
			outline(p.fill, row, theme.Jade, 2)
		}
		// Deep folders keep room for their names.
		x := row.Min.X + 2 + 10*min(f.depth, 6)
		if f.more {
			icon, what := "chevron-right", "Open "
			if f.open {
				icon, what = "chevron-down", "Close "
			}
			turn := image.Rect(x, row.Min.Y, x+18, row.Max.Y)
			p.icon(icon, x+9, (row.Min.Y+row.Max.Y)/2, 11, theme.Quiet)
			p.register(turn, button{name: what + folderName(f.dir) + " in the list of folders", field: "assets/turn/" + f.dir, do: func() {
				if t.open == nil {
					t.open = map[string]bool{}
				}
				t.open[f.dir] = !f.open
			}})
		}
		name := path.Base(f.dir)
		q := p.own()
		if f.dir == "." {
			name, q = "Project", p
		}
		labelX := x + 20
		if row.Max.X-labelX >= 85 {
			tint := uint32(theme.Quiet)
			if on {
				tint = theme.Jade
			}
			p.icon("assets", labelX+7, (row.Min.Y+row.Max.Y)/2, 13, tint)
			labelX += 21
		}
		q.text(image.Rect(labelX, row.Min.Y, row.Max.X-2, row.Max.Y), name, theme.Small, ink, on)
		row.Min.X = x + 18
		p.register(row, button{name: "Folder " + name, value: f.dir, tip: folderTipOf(f.dir), field: "assets/tree/" + f.dir, selected: on, do: func() { ui.open(f.dir) }})
	}
	p.scroll(r.Max.X-1, r.Min.Y+2*assetTreeH+4, r.Max.Y, t.top, t.shown, t.total)
}

// treeOrder is where the keyboard finds a button. It goes through all folders
// before it comes to the files beside them, not from line to line.
func (e *studio) treeOrder(b button) image.Rectangle {
	for _, at := range []string{"assets/tree/", "assets/turn/", "assets/list/"} {
		if e.assetPanel != nil && strings.HasPrefix(b.field, at) {
			y := e.assetPanel.tree.area.Min.Y
			return image.Rect(b.bounds.Min.Y*4096+b.bounds.Min.X, y, 1<<30, y)
		}
	}
	return b.bounds
}

func folderTipOf(dir string) string {
	if dir == "." {
		return "The project folder"
	}
	return dir
}

func (e *studio) paintTreeBack(p painter, r image.Rectangle, on bool) uint32 {
	switch {
	case on:
		p.box(r, 4, theme.Selected, theme.Selected)
		return theme.Bright
	case p.over(r):
		p.box(r, 4, theme.Steel, theme.Steel)
		return theme.Bright
	}
	return theme.Soft
}

func (e *studio) scrollAssetTree(pt image.Point, dy float32) bool {
	t := &e.assetPanel.tree
	if !e.folderTreeShown() || !pt.In(t.area) {
		return false
	}
	t.wheel += dy
	rows := int(t.wheel)
	t.wheel -= float32(rows)
	if top := max(0, min(t.top+rows, t.total-t.shown)); top != t.top {
		t.top = top
		e.painted = image.Point{}
	}
	return true
}

// showKind shows all files of one kind, from every folder.
func (ui *assetPanel) showKind(k assetKind) {
	ui.kind, ui.list.top = k, 0
	ui.say("", false)
	if k == unusedKind {
		ui.say("Code of the game could still load these files", false)
	}
}
