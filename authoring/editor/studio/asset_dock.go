package studio

import (
	"fmt"
	"image"
	"path"
	"slices"
	"strings"
	"unicode"

	"github.com/trogonengine/trogon/authoring/editor/panels/browser"
	"github.com/trogonengine/trogon/foundation/core"
	"github.com/trogonengine/trogon/foundation/core/contracts/audio"
	"github.com/trogonengine/trogon/foundation/core/contracts/platform"
	theme "github.com/trogonengine/trogon/presentation/ui/style/studio"
)

// The panel lies under the view, between the hierarchy and the inspector. In
// UI Design, which has the whole width, it does too.
const (
	assetBarH   = 36 // the search and the buttons
	assetPathH  = 22 // where the files are
	assetFootH  = 30 // the selected file
	assetTileH  = 88
	assetTileW  = 92
	assetAuto   = 268 // two rows of tiles
	assetLeast  = 180
	assetViewH  = 160 // what always stays of the view
	assetPic    = 48
	assetPicL   = 96  // of a large picture
	assetNarrow = 430 // below this width the buttons lose their labels
)

// assetDock is what the panel leaves behind when it closes, and what comes in
// before it opens.
type assetDock struct {
	assetDir    string // the folder that was open last
	assetTall   int    // the height the user chose, or 0
	assetSizing bool   // the drag that runs changes it
	drop        assetDrop

	assetKeep assetKeep
	assetCtrl bool       // Ctrl was down at the last press
	fileSteps []fileStep // changes of files to undo, the last one last
	sound     *assetSound
	soundOut  func() audio.Device // instead of the one of the computer
	turning   *turnBox
}

type assetList struct {
	area       image.Rectangle
	top        int // first row of tiles
	rows, cols int // that fit
	total      int // rows
	wheel      float32
	reveal     bool // bring the selected file into sight
	step       *assetStep
}

// assetsShown reports whether the panel is in front. While a game plays or
// something else owns the view it steps aside and comes back afterwards.
func (e *studio) assetsShown() bool {
	return e.assetPanel != nil && !e.char.on && e.play == nil && e.design.live == nil && e.game.host == nil && e.recording == nil &&
		e.compare.run == nil && e.conflict == nil && e.previewDoc == nil && e.surfaceEditor == nil && !e.frameReport.open && !e.panelOpen &&
		e.closing == nil && !e.logicCanvas()
}

// assetHeight is the room the panel takes from the view of a window of size.
func (e *studio) assetsHeight(size image.Point) int {
	if !e.assetsShown() {
		return 0
	}
	room := size.Y - footH - topH - e.tabsHeight()
	if e.assetTall == 0 {
		return max(assetLeast, min(assetAuto, room*2/5))
	}
	return max(assetLeast, min(e.assetTall, room-assetViewH))
}

func (e *studio) assetsRect(size image.Point) image.Rectangle {
	h := e.assetsHeight(size)
	if h == 0 {
		return image.Rectangle{}
	}
	r := image.Rect(0, size.Y-footH-h, size.X, size.Y-footH)
	if !e.design.on {
		v := e.wholeView(size)
		r.Min.X, r.Max.X = v.Min.X, v.Max.X
	}
	return r
}

func (e *studio) overAssets(pt image.Point) bool { return pt.In(e.assetsRect(e.size)) }

// assetMenu opens a menu of the panel, which may show over any view.
func (e *studio) assetMenu(title string, at image.Point, items []popupItem) {
	e.showMenu(title, at, items)
	e.assetPanel.menu = e.menu
}

func (e *studio) isAssetMenu(m *popup) bool {
	return e.assetsShown() && e.assetPanel.menu == m
}

// paintAssets draws the panel. Only what shows is laid out.
func (e *studio) paintAssets(p painter) {
	r := e.assetsRect(p.size)
	if r.Empty() {
		return
	}
	ui := e.assetPanel
	ui.want = ui.want[:0]
	ui.list.step = ui.step.Load()
	p.fill(r, theme.Rail)
	p.fill(image.Rect(r.Min.X, r.Min.Y, r.Max.X, r.Min.Y+assetBarH), theme.Coal)
	p.hline(r.Min.X, r.Max.X, r.Min.Y, theme.Seam)
	e.paintAssetEdge(p, r)
	e.paintAssetBar(p, image.Rect(r.Min.X, r.Min.Y+3, r.Max.X, r.Min.Y+assetBarH))
	list := ui.entries()
	foot := image.Rect(r.Min.X, r.Max.Y-assetFootH, r.Max.X, r.Max.Y)
	if e.folderTreeShown() {
		e.paintAssetTree(p, image.Rect(r.Min.X, r.Min.Y+assetBarH+2, r.Min.X+assetTreeW, foot.Min.Y))
		r.Min.X += assetTreeW
	}
	e.paintAssetPath(p, image.Rect(r.Min.X+10, r.Min.Y+assetBarH, r.Max.X-10, r.Min.Y+assetBarH+assetPathH), len(list))
	area := image.Rect(r.Min.X+8, r.Min.Y+assetBarH+assetPathH+2, r.Max.X-10, foot.Min.Y-2)
	area.Min.Y = e.paintImportReport(p, area)
	e.paintAssetTiles(p, area, list)
	e.paintAssetFoot(p, foot)
}

func (e *studio) canToggleAssets() bool {
	return e.library != nil && e.library.group != nil && e.play == nil && e.conflict == nil && e.game.host == nil
}

// The count and Help stay visible even in a narrow hierarchy. Fit a
// compact folder icon when there isn't room for the label.
func (e *studio) paintAssetToggle(p painter, r image.Rectangle) {
	q := p
	q.out = q.size
	label, icon := "Assets", "assets"
	w := q.width(label, theme.Small, true) + 40
	if w > r.Dx() {
		icon = ""
		w -= 22
	}
	if w > r.Dx() {
		label, icon, w = "", "assets", 30
	}
	r.Min.X = r.Max.X - w
	on := e.assetsShown()
	fill, line := uint32(theme.Steel), uint32(theme.Bevel)
	if on {
		fill, line = theme.Selected, theme.Selected
	}
	if p.over(r) {
		line = theme.Jade
	}
	p.box(r, 5, fill, line)
	p.viewTool(r.Min.X, r.Min.Y, w, icon, label, "", on, button{name: "Assets", field: "assets/open", tip: "Show or hide the files of the project", shortcut: "Ctrl+Shift+A", do: e.toggleAssets})
}

// paintAssetEdge is the upper edge of the panel. Dragging it changes the
// height, for as long as Studio is open.
func (e *studio) paintAssetEdge(p painter, r image.Rectangle) {
	edge := image.Rect(r.Min.X, r.Min.Y-2, r.Max.X, r.Min.Y+4)
	e.assetSizing = e.assetSizing && e.drag != nil
	if p.over(edge) && e.drag == nil || e.assetSizing {
		p.fill(image.Rect(r.Min.X, r.Min.Y, r.Max.X, r.Min.Y+2), theme.Jade)
	}
	size := p.size
	p.register(edge, button{name: "Height of the assets panel", role: "separator", value: fmt.Sprintf("%d points", r.Dy()), field: "assets/height", tip: "Drag to change the height",
		begin: func(pt image.Point) {
			start, tall := pt.Y, r.Dy()
			e.assetSizing = true
			e.drag = &drag{slide: func(pt image.Point) {
				e.assetTall = max(assetLeast, min(tall+start-pt.Y, size.Y-footH-topH-e.tabsHeight()-assetViewH))
			}}
		},
		do: func() {
			if e.assetTall == 0 {
				e.assetTall = 1 << 20 // as high as fits
			} else {
				e.assetTall = 0
			}
		}})
}

func (e *studio) paintAssetBar(p painter, r image.Rectangle) {
	ui := e.assetPanel
	busy, narrow := ui.busy(), r.Dx() < assetNarrow
	x, y0, y1 := r.Max.X-8, r.Min.Y+3, r.Max.Y-3
	put := func(id, icon, label, name, tip string, off bool, do func(at image.Point)) {
		w := y1 - y0
		a := action{icon: icon, off: off}
		if label != "" && !narrow {
			a.label = label
			w = p.width(label, theme.Body, true) + 44
		}
		at := image.Rect(x-w, y0, x, y1)
		p.button(at, a, button{name: name, field: "assets/" + id, tip: tip, do: func() { do(image.Pt(at.Min.X, at.Max.Y+2)) }})
		x = at.Min.X - 6
	}
	put("close", "close", "", "Close the assets panel", "", false, func(image.Point) { e.closeAssets() })
	put("more", "more-options", "", "More for the selected file", "", false, func(at image.Point) { e.fileMenu(at) })
	p.help(x-helpSize, (y0+y1)/2, "Assets")
	x -= helpSize + 6
	put("import", "import-asset", "Import", "Import files", "Copy files into the open folder. You can also drop them on the window.", busy, func(image.Point) { e.askImport() })
	put("new", "add", "New", "New file or folder", "Make a folder, a material or a scene here", busy, func(at image.Point) { e.newMenu(at) })
	kind := assetKinds[ui.kind]
	label := kind.name
	if ui.kind == everyKind {
		label = "All kinds"
	}
	if r.Dx() < assetNarrow+110 {
		label = "" // the search needs the room
	}
	put("kind", kind.icon, label, "Show: "+kind.name, "Show only one kind of file", ui.index == nil, func(at image.Point) { e.kindMenu(at) })
	// Keep the complete view menu in compact panels. In a larger panel,
	// each display mode is one click away next to the search field.
	modes := x-r.Min.X > 300
	viewIcon := assetModes[e.assetKeep.Mode].icon
	if modes {
		viewIcon = "chevron-down"
	}
	put("view", viewIcon, "", "View: "+assetModes[e.assetKeep.Mode].name, "Pictures or a list, the order, and what shows", false, func(at image.Point) { e.assetViewMenu(at) })

	if modes {
		w := y1 - y0
		x -= (w + 2) * len(assetModes)
		p.box(image.Rect(x-2, y0, x+(w+2)*len(assetModes), y1), 5, theme.Rail, theme.Bevel)
		for i, m := range assetModes {
			left := x + (w+2)*i
			at := image.Rect(left, y0+2, left+w, y1-2)
			on := assetMode(i) == e.assetKeep.Mode
			tint := uint32(theme.Soft)
			if on {
				p.box(at, 4, theme.Selected, theme.Selected)
				tint = theme.Jade
			} else if p.over(at) {
				p.box(at, 4, theme.Steel, theme.Steel)
			}
			p.icon(m.icon, left+w/2, (y0+y1)/2, 14, tint)
			p.register(at, button{role: "radio", name: m.name, tip: m.name, field: fmt.Sprintf("assets/mode/%d", i), selected: on, do: func() { e.setAssetMode(assetMode(i)) }})
		}
		x -= 10
	}
	field := image.Rect(r.Min.X+8, y0, min(x, r.Min.X+8+360), y1)
	p.well(field, ui.typing)
	mid := (field.Min.Y + field.Max.Y) / 2
	p.icon("search", field.Min.X+14, mid, 13, theme.Quiet)
	in := image.Rect(field.Min.X+27, field.Min.Y, field.Max.X-8, field.Max.Y)
	if ui.search.text != "" {
		clear := image.Rect(field.Max.X-24, field.Min.Y, field.Max.X, field.Max.Y)
		p.icon("close", clear.Min.X+12, mid, 12, theme.Quiet)
		p.register(clear, button{name: "Clear search", field: "assets/clear", do: e.clearAssetSearch})
		field.Max.X, in.Max.X = clear.Min.X, clear.Min.X-2
	}
	switch {
	case ui.typing:
		p.line(in, &ui.search)
	case ui.search.text != "":
		p.own().text(in, ui.search.text, theme.Small, theme.Bright, false)
	default:
		p.text(in, "Search assets", theme.Small, theme.Quiet, false)
	}
	p.register(field, button{name: "Search assets", role: "searchbox", value: ui.search.text, editing: ui.typing, field: "assets/search", do: func() {
		e.leaveControls()
		ui.typing = true
	}})
}

func (e *studio) clearAssetSearch() {
	ui := e.assetPanel
	ui.search, ui.typing, ui.list.top = lineEdit{}, false, 0
	e.painted = image.Point{}
}

// paintAssetPath shows the way to the open folder. Each part of it leads
// there. A search or a filter covers all folders instead.
func (e *studio) paintAssetPath(p painter, r image.Rectangle, found int) {
	ui := e.assetPanel
	r.Min.X = e.paintTreeSwitch(p, r)
	if ui.index == nil {
		p.text(r, "Reading the project…", theme.Small, theme.Quiet, false)
		return
	}
	if ui.searching() {
		text := files(found) + " in the whole project"
		x := p.text(r, text, theme.Small, theme.Soft, false)
		all := image.Rect(x+12, r.Min.Y, x+12+p.width("Show folders", theme.Small, false)+8, r.Max.Y)
		if all.In(r) {
			ink := uint32(theme.Jade)
			if p.over(all) {
				ink = theme.Bright
			}
			p.text(all, "Show folders", theme.Small, ink, false)
			p.register(all, button{name: "Show folders", field: "assets/folders", do: func() { ui.open(ui.dir) }})
		}
		return
	}
	type crumb struct{ label, dir string }
	crumbs := []crumb{{"Project", "."}}
	if ui.dir != "." {
		at := ""
		for part := range strings.SplitSeq(ui.dir, "/") {
			at = path.Join(at, part)
			crumbs = append(crumbs, crumb{part, at})
		}
	}
	// A deep path keeps its end, which says where the user is.
	width := func(c crumb) int { return p.width(c.label, theme.Small, false) + 22 }
	total := 0
	for _, c := range crumbs {
		total += width(c)
	}
	for len(crumbs) > 1 && total > r.Dx() {
		total -= width(crumbs[0])
		crumbs = crumbs[1:]
	}
	x := r.Min.X
	for i, c := range crumbs {
		at := image.Rect(x, r.Min.Y, min(x+width(c)-16, r.Max.X), r.Max.Y)
		last := i == len(crumbs)-1
		ink := uint32(theme.Soft)
		if last || p.over(at) {
			ink = theme.Bright
		}
		p.named(i > 0).text(at, c.label, theme.Small, ink, last)
		if e.dropsOn(c.dir) {
			outline(p.fill, at.Inset(-2), theme.Jade, 1)
		}
		p.register(at, button{name: "Open " + folderName(c.dir), field: "assets/crumb/" + c.dir, selected: last, do: func() { ui.open(c.dir) }})
		if !last {
			p.icon("chevron-right", at.Max.X+6, (r.Min.Y+r.Max.Y)/2, 10, theme.Quiet)
		}
		x += width(c)
	}
}

// paintImportReport keeps what was not imported in sight until it is
// dismissed. It returns where the tiles may start.
func (e *studio) paintImportReport(p painter, area image.Rectangle) int {
	ui := e.assetPanel
	if ui.report == nil {
		return area.Min.Y
	}
	const head, row = 26, 18
	bad := ui.report.failed
	n := min(3, len(bad))
	if room := area.Dy() - head - row*n - 10; room < assetTileH {
		n = min(len(bad), max(1, (area.Dy()-head-6)/row)) // no tile would fit anyway
	}
	box := image.Rect(area.Min.X, area.Min.Y, area.Max.X, area.Min.Y+head+row*n+6)
	p.box(box, 5, theme.Coal, theme.Danger)
	p.icon("warning", box.Min.X+14, box.Min.Y+head/2, 13, theme.Danger)
	x := box.Max.X - 4
	for _, b := range []struct {
		id, label string
		do        func()
	}{{"dismiss", "Dismiss", func() { ui.report = nil }}, {"failed", "Show all", e.showImportProblems}} {
		w := p.width(b.label, theme.Small, true) + 26
		p.button(image.Rect(x-w, box.Min.Y+3, x, box.Min.Y+head-1), action{label: b.label}, button{name: b.label + " files that were not imported", field: "assets/" + b.id, do: b.do})
		x -= w + 6
	}
	title := fmt.Sprintf("%d of %s not imported", len(bad), files(ui.report.total))
	p.text(image.Rect(box.Min.X+28, box.Min.Y, x, box.Min.Y+head), title, theme.Small, theme.Bright, true)
	for i, f := range bad[:n] {
		line := image.Rect(box.Min.X+28, box.Min.Y+head+row*i, box.Max.X-8, box.Min.Y+head+row*(i+1))
		x := p.text(image.Rect(line.Min.X, line.Min.Y, line.Min.X+line.Dx()/2, line.Max.Y), f.name, theme.Small, theme.Soft, true)
		p.text(image.Rect(x+10, line.Min.Y, line.Max.X, line.Max.Y), f.why, theme.Small, theme.Soft, false)
		p.tip(line, f.name+"\n"+f.why)
	}
	return box.Max.Y + 4
}

func (e *studio) paintAssetTiles(p painter, area image.Rectangle, list []assetEntry) {
	ui := e.assetPanel
	l := &ui.list
	l.area = area
	tw, th, pic := e.tileSize(area.Dy())
	lines := e.assetKeep.Mode == listMode
	if lines && area.Dy() >= assetHeadH+assetListH {
		e.paintAssetHead(p, image.Rect(area.Min.X, area.Min.Y, area.Max.X-4, area.Min.Y+assetHeadH))
		area.Min.Y += assetHeadH
		l.area, tw, th = area, area.Dx(), assetListH
	}
	l.cols = max(1, area.Dx()/tw)
	l.rows = area.Dy() / th
	l.total = (len(list) + l.cols - 1) / l.cols
	if l.rows < 1 {
		return // the report has the room
	}
	if l.reveal {
		if i := slices.IndexFunc(list, func(a assetEntry) bool { return a.path == ui.file }); i >= 0 {
			l.top = max(i/l.cols-l.rows+1, min(l.top, i/l.cols))
		}
		l.reveal = ui.index == nil
	}
	l.top = max(0, min(l.top, l.total-l.rows))
	if len(list) == 0 && ui.index != nil {
		title, what := "This folder is empty", "Drop files here, or choose Import or New."
		technicalOnly := !ui.searching() && slices.ContainsFunc(ui.index.Items, func(it browser.Item) bool { return path.Dir(it.Path) == ui.dir })
		switch {
		case ui.kind == favouriteKind && ui.search.text == "":
			title, what = "No favourites yet", "Right-click a file and choose Add to favourites."
		case ui.kind == recentKind && ui.search.text == "":
			title, what = "Nothing here yet", "Files that you place, open or play show up here."
		case technicalOnly:
			title, what = "Only technical files here", "The menu left of All kinds can show them."
		case ui.searching():
			title, what = "Nothing found", "Try part of a name, or show all kinds."
		}
		// Leave the drop target clear and put the most useful action inside it.
		y := area.Min.Y + max(0, (area.Dy()-84)/2)
		p.put(image.Rect(area.Min.X, y, area.Max.X, y+22), title, theme.Body, theme.Bright, true, alignMid)
		p.put(image.Rect(area.Min.X, y+22, area.Max.X, y+42), what, theme.Small, theme.Quiet, false, alignMid)
		a := action{icon: "import-asset", label: "Import files", off: ui.busy()}
		b := button{field: "assets/empty/import", do: e.askImport}
		switch {
		case ui.searching():
			a = action{icon: "assets", label: "Show folders"}
			b = button{field: "assets/empty/folders", do: func() { ui.open(ui.dir) }}
		case technicalOnly:
			a = action{icon: "settings", label: "Show technical files"}
			b = button{field: "assets/empty/technical", do: func() { e.assetKeep.Technical = true; e.saveAssetKeep() }}
		}
		if width := p.actionWidth(a); width <= area.Dx() && y+80 <= area.Max.Y {
			x := area.Min.X + (area.Dx()-width)/2
			p.button(image.Rect(x, y+48, x+width, y+80), a, b)
		}
		return
	}
	w := area.Dx() / l.cols
	for i := l.top * l.cols; i < min(len(list), (l.top+l.rows)*l.cols); i++ {
		at := area.Min.Add(image.Pt(i%l.cols*w, (i/l.cols-l.top)*th))
		if lines {
			e.paintAssetRow(p, image.Rectangle{Min: at, Max: at.Add(image.Pt(w-4, th-1))}, list[i], i)
			continue
		}
		e.paintAssetTile(p, image.Rectangle{Min: at, Max: at.Add(image.Pt(w-4, th-4))}, list[i], i, pic)
	}
	p.scroll(area.Max.X+9, area.Min.Y, area.Max.Y, l.top, l.rows, l.total)
}

func (e *studio) paintAssetTile(p painter, r image.Rectangle, a assetEntry, i, size int) {
	ui := e.assetPanel
	picked := !a.folder && ui.picked(a.path)
	p.box(r, 6, theme.Coal, theme.Bevel)
	fg := e.paintAssetBack(p, r, a, picked)
	mid := (r.Min.X + r.Max.X) / 2
	pic := image.Rect(mid-size/2, r.Min.Y+3, mid+size/2, r.Min.Y+3+size)
	if a.folder {
		p.icon("assets", mid, (pic.Min.Y+pic.Max.Y)/2, size*6/10, theme.Jade)
	} else {
		e.paintThumb(p, pic, a.path)
	}
	// Marks go beside the picture, since pictures are drawn over everything else.
	if a.broken != "" {
		p.icon("warning", pic.Min.X-8, r.Min.Y+11, 12, theme.Danger)
	}
	if !a.folder && e.assetKeep.favourite([]string{a.path}) {
		p.icon("favorite", pic.Max.X+8, r.Min.Y+11, 12, theme.Orange)
	}
	if kindOf(a.path) == soundKind && !a.folder {
		e.paintPlayMark(p, image.Rect(pic.Max.X-22, pic.Max.Y-22, pic.Max.X+4, pic.Max.Y+4), a.path)
	}
	const step = 15
	y := pic.Max.Y + 3
	for _, line := range p.nameLines(path.Base(a.path), r.Dx()-6) {
		p.own().put(image.Rect(r.Min.X+3, y, r.Max.X-3, y+step), line, theme.Small, fg, false, alignMid)
		y += step
	}
	e.registerAsset(p, r, a, i, picked)
}

// paintAssetBack draws what lies behind a file, and returns the ink for its
// name.
func (e *studio) paintAssetBack(p painter, r image.Rectangle, a assetEntry, picked bool) uint32 {
	switch {
	case a.folder && e.dropsOn(a.path):
		p.box(r, 4, theme.Steel, theme.Jade)
	case picked:
		p.box(r, 4, theme.Selected, theme.Jade)
	case p.over(r):
		p.box(r, 4, theme.Steel, theme.Steel)
	default:
		return theme.Soft
	}
	return theme.Bright
}

func (e *studio) registerAsset(p painter, r image.Rectangle, a assetEntry, i int, picked bool) {
	ui := e.assetPanel
	b := button{name: path.Base(a.path), role: "listitem", selected: picked, tip: a.path, field: fmt.Sprintf("assets/file/%s", a.path)}
	if a.broken != "" {
		b.tip, b.value = a.path+"\n"+sentence(errorText(a.broken)), "broken link"
		b.field = fmt.Sprintf("assets/broken/%d/%s", i, a.path) // one file may have several
	}
	if a.folder {
		b.value, b.field = "folder", "assets/folder/"+a.path
		b.do = func() { ui.open(a.path) }
	} else {
		say := func() {
			if a.broken != "" {
				ui.say(sentence(errorText(a.broken)), true)
			}
		}
		b.do = func() {
			if picked && !e.assetShift() { // Enter on the selected tile does what its button does
				e.useAsset()
				return
			}
			e.assetCtrl = false
			e.pressAsset(a.path)
			say()
		}
		b.begin = func(pt image.Point) {
			e.beginAsset(a.path, pt)
			say()
		}
	}
	p.register(r, b)
}

// isTile reports whether a button is a file or folder of the list.
func isTile(b button) bool {
	return b.role == "listitem" && strings.HasPrefix(b.field, "assets/")
}

// mainAction is what the button beside the selected file does.
func (e *studio) mainAction() (label, tip string, do func()) {
	if e.assetPanel.many() {
		return e.manyAction()
	}
	switch kindOf(e.assetPanel.file) {
	case modelKind:
		return "Place", "Put the model into the middle of the 3D view. You can also drag it there.", e.placeSelected
	case prefabKind:
		return "Place", "Put the prefab into the middle of the 3D view. You can also drag it there.", e.placeSelectedPrefab
	case materialKind:
		return "Apply", "Put the material on the selected objects. You can also drag it onto one.", e.applySelected
	case sceneKind:
		return "Open", "Open the scene in the 3D view", func() { e.showScene(e.assetPanel.file) }
	case screenKind:
		return "Open", "Open the screen in the UI Design view", e.openViewFile
	case characterKind:
		return "Open", "Open the character in the Character view", e.openViewFile
	}
	return "", "", nil
}

func (e *studio) useAsset() {
	if e.assetPanel.file == "" {
		return
	}
	if _, _, do := e.mainAction(); do != nil {
		e.usedAsset(e.assetPanel.picks()...)
		do()
	}
}

// paintAssetFoot names the selected file and offers what it is for. A job or
// the last message takes the place of the name.
func (e *studio) paintAssetFoot(p painter, r image.Rectangle) {
	ui := e.assetPanel
	p.fill(r, theme.Coal)
	p.hline(r.Min.X, r.Max.X, r.Min.Y, theme.Seam)
	x0, x1 := r.Min.X+10, r.Max.X-8
	if s := ui.list.step; s != nil && s.total > 0 {
		bar := image.Rect(x1-120, r.Min.Y+12, x1, r.Min.Y+18)
		p.box(bar, 3, theme.Edge, theme.Seam)
		if w := bar.Dx() * s.done / s.total; w > 4 {
			p.box(image.Rect(bar.Min.X, bar.Min.Y, bar.Min.X+w, bar.Max.Y), 3, theme.Jade, theme.Jade)
		}
		text := image.Rect(x0, r.Min.Y, bar.Min.X-10, r.Max.Y)
		p.text(text, s.text, theme.Small, theme.Bright, false)
		p.register(bar, button{name: "Import", role: "progressbar", value: s.text, field: "assets/progress", disabled: true})
		return
	}
	busy := ui.busy()
	picks := ui.picks()
	if _, ok := ui.item(ui.file); ok {
		put := func(id, label, tip string, primary bool, do func()) {
			w := p.width(label, theme.Body, true) + 26
			if x1-w < x0+150 && !primary {
				return // the name needs the room; the menu has it too
			}
			p.button(image.Rect(x1-w, r.Min.Y+3, x1, r.Max.Y-3), action{label: label, off: busy, primary: primary}, button{field: "assets/" + id, tip: tip, do: do})
			x1 -= w + 6
		}
		if label, tip, do := e.mainAction(); do != nil {
			put("use", label, tip, true, e.useAsset)
		}
		switch {
		case len(picks) > 1:
			put("move", "Move", "Move the files to another folder", false, e.moveSheet)
			put("delete", "Delete", "Move the files to the trash of the project", false, e.askDelete)
		default:
			switch kindOf(ui.file) {
			case materialKind:
				put("edit", "Edit", "Change how the material looks", false, e.editMaterial)
			case modelKind:
				put("turn", "Preview", "Look at the model from all sides", false, e.openTurn)
			}
			put("links", "Links", "See what uses this file and what it uses", false, e.showLinks)
			if e.hasImportSettings() {
				put("settings", "Import settings", "How the file is imported", false, e.openImportSettings)
			}
		}
	}
	text := image.Rect(x0, r.Min.Y, x1-6, r.Max.Y)
	switch {
	case ui.note != "":
		ink := uint32(theme.Bright)
		if ui.problem {
			p.icon("warning", x0+6, (r.Min.Y+r.Max.Y)/2, 13, theme.Danger)
			text.Min.X += 20
		}
		p.text(text, ui.note, theme.Small, ink, false)
		p.tip(text, ui.note)
	case len(picks) > 1:
		p.text(text, files(len(picks))+" selected", theme.Small, theme.Bright, false)
		p.own().tip(text, strings.Join(picks[:min(len(picks), 12)], "\n"))
	case ui.file != "":
		p.own().text(text, ui.file, theme.Small, theme.Bright, false)
		p.tip(text, ui.file)
	default:
		p.text(text, "Select a file, or drag a model or a prefab into the 3D view", theme.Small, theme.Quiet, false)
	}
}

func (e *studio) editMaterial() {
	ui := e.assetPanel
	if item, ok := ui.item(ui.file); ok && !item.ID.IsZero() {
		e.usedAsset(item.Path)
		e.openSurface(item.ID.UUID())
	}
}

func (e *studio) kindMenu(at image.Point) {
	ui := e.assetPanel
	counts := make([]int, len(assetKinds))
	for _, it := range ui.index.Items {
		if !ui.hides(it.Path) {
			counts[everyKind]++
			counts[kindOf(it.Path)]++
		}
	}
	for _, f := range ui.index.Orphans {
		if !ui.hides(f) {
			counts[unusedKind]++
		}
	}
	for _, f := range ui.keep.Favourites {
		if _, ok := ui.item(f); ok {
			counts[favouriteKind]++
		}
	}
	for _, f := range ui.keep.Recent {
		if _, ok := ui.item(f); ok {
			counts[recentKind]++
		}
	}
	counts[brokenKind] = len(ui.index.Broken)
	var items []popupItem
	for i, k := range assetKinds {
		icon := k.icon
		if assetKind(i) == ui.kind {
			icon = "check"
		}
		items = append(items, popupItem{action{icon: icon, label: k.name, key: fmt.Sprint(counts[i]), off: counts[i] == 0 && assetKind(i) != ui.kind}, func() { ui.showKind(assetKind(i)) }})
	}
	e.assetMenu("Show", at, items)
}

// fileMenu holds everything that can be done with the selected file, and with
// the panel.
func (e *studio) fileMenu(at image.Point) {
	ui := e.assetPanel
	var items []popupItem
	add := func(icon, label string, off bool, do func()) {
		items = append(items, popupItem{action{icon: icon, label: label, off: off}, do})
	}
	title := "Assets"
	busy := ui.busy()
	picks := ui.picks()
	if _, ok := ui.item(ui.file); ok {
		title = path.Base(ui.file)
		if len(picks) > 1 {
			title = files(len(picks))
		}
		if label, _, do := e.mainAction(); do != nil {
			add("play", label, busy, e.useAsset)
		}
	}
	favourite := func() {
		label := "Add to favourites"
		if e.assetKeep.favourite(picks) {
			label = "Take out of favourites"
		}
		add("favorite", label, false, func() { e.toggleFavourites(picks) })
	}
	if item, ok := ui.item(ui.file); ok && len(picks) == 1 {
		switch kindOf(ui.file) {
		case materialKind:
			add("settings", "Edit", busy, e.editMaterial)
		case modelKind:
			add("rotate-tool", "Preview", busy, e.openTurn)
		case soundKind:
			if e.sound != nil && e.sound.file == ui.file {
				add("stop", "Stop the sound", false, func() { e.toggleSound(ui.file) })
			} else {
				add("speech", "Play the sound", false, func() { e.toggleSound(ui.file) })
			}
		}
		if e.hasImportSettings() {
			add("import-asset", "Import settings", busy, e.openImportSettings)
		}
		if !item.ID.IsZero() {
			add("text", "Asset metadata", busy, e.editMetadata)
		}
		add("hierarchy", "See what uses it", busy, e.showLinks)
		favourite()
		if kindOf(ui.file) == sceneKind {
			items = append(items, e.sceneItems(ui.file)...)
		} else {
			add("group", "Duplicate", busy, e.duplicateAsset)
		}
		add("move-tool", "Rename or move", busy, e.askMove)
		add("assets", "Move to a folder", busy, e.moveSheet)
		add("minus", "Delete", busy, e.askDelete)
	} else if ok {
		favourite()
		add("assets", "Move to a folder", busy, e.moveSheet)
		add("minus", "Delete", busy, e.askDelete)
	}
	if n := len(e.fileSteps); n > 0 {
		add("undo", "Undo "+e.fileSteps[n-1].what(), busy, e.undoFiles)
	}
	add("selection", "Select all files here", ui.index == nil, ui.markAll)
	add("refresh", "Read the project again", busy, func() { e.assetJob("Reading the project…", nil) })
	e.assetMenu(title, at, items)
}

// hasImportSettings reports whether the selected file can be imported in
// other ways.
func (e *studio) hasImportSettings() bool {
	it, ok := e.assetPanel.item(e.assetPanel.file)
	return ok && !it.ID.IsZero() && len(importFields(it)) > 0
}

// assetMenuAt opens the menu of the tile at pt with the right button. It
// reports whether pt is in the panel.
func (e *studio) assetMenuAt(pt image.Point) bool {
	if !e.overAssets(pt) {
		return false
	}
	for _, b := range e.buttons {
		if pt.In(b.bounds) && b.role == "listitem" && b.value != "folder" && strings.HasPrefix(b.field, "assets/") {
			if name := b.tipPath(); !e.assetPanel.picked(name) {
				e.assetPanel.selectFile(name)
			}
			e.fileMenu(pt)
			return true
		}
	}
	if pt.In(e.assetPanel.list.area) {
		e.newMenu(pt)
	}
	return true
}

// tipPath is the path of a tile: the first line of its tip.
func (b button) tipPath() string {
	file, _, _ := strings.Cut(b.tip, "\n")
	return file
}

func (e *studio) assetTyping() bool { return e.assetPanel != nil && e.assetPanel.typing }

func (e *studio) assetText(r rune) bool {
	if !e.assetTyping() || !e.assetsShown() || e.menu != nil {
		return false
	}
	ui := e.assetPanel
	if unicode.IsPrint(r) && e.access.focus == "" {
		_ = ui.search.insert(string(r), 60)
		ui.list.top = 0
		e.painted = image.Point{}
	}
	return true
}

// assetKey keeps the keys of the search field from the shortcuts of the view.
// A key with Ctrl that means nothing in the field ends the typing and goes on.
func (e *studio) assetKey(key platform.Key, ctrl bool) bool {
	if !e.assetTyping() {
		return false
	}
	ui := e.assetPanel
	if !e.assetsShown() || e.menu != nil || key == keyPlay {
		ui.typing = false
		e.painted = image.Point{}
		return false
	}
	e.painted = image.Point{}
	switch key {
	case platform.KeyEscape:
		e.clearAssetSearch()
		return true
	case platform.KeyEnter, platform.KeyNumpadEnter, platform.KeyTab, platform.KeyDown:
		ui.typing = false
		if ctrl {
			return false
		}
		if list := ui.entries(); ui.search.text != "" && len(list) > 0 && !list[0].folder {
			ui.selectFile(list[0].path)
			ui.list.reveal = true
		}
		return true
	}
	if ctrl && !slices.Contains([]platform.Key{platform.KeyA, platform.KeyC, platform.KeyV, platform.KeyX, platform.KeyBackspace}, key) {
		ui.typing = false
		return false
	}
	if ctrl && key == platform.KeyBackspace {
		ui.search = lineEdit{}
		return true
	}
	if _, err := e.lineKey(&ui.search, key, ctrl, 60); err != nil {
		ui.say(sentence(err), true)
	}
	ui.list.top = max(0, ui.list.top)
	return true
}

// scrollAssets takes a turn of the wheel over the panel.
func (e *studio) scrollAssets(pt image.Point, dy float32) bool {
	if e.turnWheel(dy) {
		return true
	}
	if !e.overAssets(pt) || e.menu != nil || e.drag != nil {
		return false
	}
	if e.scrollAssetTree(pt, dy) {
		return true
	}
	l := &e.assetPanel.list
	l.wheel += dy
	rows := int(l.wheel)
	l.wheel -= float32(rows)
	if top := max(0, min(l.top+rows, l.total-l.rows)); top != l.top {
		l.top = top
		e.painted = image.Point{}
	}
	return true
}

// assetFocus moves the keyboard past the first or the last tile that shows
// by turning the list, so that every file can be reached.
func (e *studio) assetFocus(dir int) bool {
	if !e.assetsShown() || !strings.HasPrefix(e.access.focus, "row/assets/") {
		return false
	}
	l := &e.assetPanel.list
	var tiles []int
	for _, i := range e.access.order {
		if e.buttons[i].role == "listitem" && strings.HasPrefix(e.buttons[i].field, "assets/") {
			tiles = append(tiles, i)
		}
	}
	at := slices.IndexFunc(tiles, func(i int) bool { return e.controlID(e.buttons[i]) == e.access.focus })
	if at < 0 || dir > 0 && (at < len(tiles)-1 || l.top+l.rows >= l.total) || dir < 0 && (at > 0 || l.top == 0) {
		return false
	}
	l.top += dir
	e.access.focus = ""
	e.paintAt(e.size, e.lastOutput)
	e.controlOrder()
	list := e.assetPanel.entries()
	next := l.top * l.cols // the first tile of the first row
	if dir > 0 {
		next = min(len(list)-1, (l.top+l.rows-1)*l.cols)
	} else {
		next += l.cols - 1
	}
	for _, i := range e.access.order {
		if b := e.buttons[i]; b.role == "listitem" && strings.HasPrefix(b.field, "assets/") && b.tipPath() == list[next].path {
			e.access.focus = e.controlID(b)
		}
	}
	e.painted = image.Point{}
	return true
}

// assetInput takes what belongs to the panel while UI Design is in front,
// whose own widgets would get the event otherwise. A press on a button takes
// the usual way.
func (e *studio) assetInput(ev core.InputEvent, x, y float32) bool {
	pt, _, ok := e.logicalAt(x, y)
	if ok && e.turnInput(ev, pt) {
		return true
	}
	if !ok || !e.assetsShown() || e.menu != nil {
		return false
	}
	press, mouse := ev.Kind == core.InputPress, ev.Device == core.DeviceMouse
	switch {
	case e.drag != nil && ev.Kind == core.InputPointer:
		e.pointer(x, y)
		return true
	case e.drag != nil && mouse && ev.Code == platform.MouseLeft && ev.Kind == core.InputRelease:
		e.pointer(x, y)
		e.release()
		return true
	case e.drag != nil && press && ev.Device == core.DeviceKeyboard && ev.Code == platform.KeyEscape:
		e.cancelDrag()
		return true
	}
	return e.assetEvent(ev, pt)
}

// assetEvent is assetInput without a drag, at a place in Studio's own points.
func (e *studio) assetEvent(ev core.InputEvent, pt image.Point) bool {
	inside := e.overAssets(pt)
	press, mouse := ev.Kind == core.InputPress, ev.Device == core.DeviceMouse
	switch {
	case inside && ev.Kind == core.InputPointer:
		e.hover(pt)
		return true
	case inside && ev.Kind == core.InputScroll:
		return e.scrollAssets(pt, ev.Y)
	case inside && mouse && ev.Code == platform.MouseRight:
		if press {
			e.assetMenuAt(pt)
		}
		return true
	case press && mouse && !inside && e.assetPanel.typing:
		e.assetPanel.typing = false
		e.painted = image.Point{}
	case ev.Kind == core.InputText:
		return e.assetText(rune(ev.X))
	case press && ev.Device == core.DeviceKeyboard && modifiers[ev.Code] == 0:
		return e.assetKey(ev.Code, e.design.mods.IsCtrl())
	}
	return false
}
