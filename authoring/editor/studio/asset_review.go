package studio

import (
	"image"
	"path"
	"path/filepath"
	"strings"

	"github.com/trogonengine/trogon/authoring/editor/panels/browser"
	theme "github.com/trogonengine/trogon/presentation/ui/style/studio"
)

// Keep project paths and names out of the translation table, even when
// the name of a folder happens to be a word used in the interface.
func (p painter) assetPathLine(r image.Rectangle, label, name string) {
	p.box(r, 5, theme.Coal, theme.Seam)
	mid := (r.Min.Y + r.Max.Y) / 2
	p.icon("assets", r.Min.X+18, mid, 16, theme.Quiet)
	p.text(image.Rect(r.Min.X+36, r.Min.Y, r.Min.X+122, r.Max.Y), label, theme.Small, theme.Soft, true)
	if name == "." {
		name = p.say("Project folder")
	}
	p.folderPath(image.Rect(r.Min.X+126, r.Min.Y, r.Max.X-12, r.Max.Y), name)
}

func (p painter) emptyAssetList(r image.Rectangle, importing bool) {
	icon, title, note := "search", "No matching folders", "Try another folder name."
	if importing {
		icon, title, note = "assets", "No files selected", "Paste one path per line or drop files on the Studio window."
	}
	mid := (r.Min.Y + r.Max.Y) / 2
	p.icon(icon, (r.Min.X+r.Max.X)/2, mid-26, 22, theme.Quiet)
	p.put(image.Rect(r.Min.X, mid-5, r.Max.X, mid+15), title, theme.Body, theme.Bright, true, alignMid)
	p.put(image.Rect(r.Min.X, mid+16, r.Max.X, mid+38), note, theme.Small, theme.Quiet, false, alignMid)
}

// Share the cached thumbnails of the library, without reading any file
// on the paint thread. Pending imports have no project thumbnail yet.
func (p painter) assetMark(box image.Rectangle, file, icon string) {
	if ui := p.e.assetPanel; ui != nil && file != "" {
		if t := ui.thumbs[file]; t != nil && t.img != nil {
			p.e.paintThumbOf(p, box, ui, file)
			return
		}
	}
	p.box(box, 5, theme.Coal, theme.Seam)
	p.icon(icon, (box.Min.X+box.Max.X)/2, (box.Min.Y+box.Max.Y)/2, box.Dy()/2, theme.Soft)
}

func paintAssetDetail(p painter, r image.Rectangle, it sheetRow, fg uint32) {
	x, mid, right := r.Min.X, (r.Min.Y+r.Max.Y)/2, r.Max.X
	name := filepath.ToSlash(it.label)
	p.assetMark(image.Rect(x, mid-17, x+34, mid+17), name, it.icon)
	x += 46
	if !it.raw {
		label := image.Rect(x, r.Min.Y, right, r.Max.Y)
		if it.note != "" {
			label.Max.Y = mid + 2
			p.own().text(image.Rect(x, mid+1, right, mid+20), it.note, theme.Small, theme.Quiet, false)
		}
		p.text(label, it.label, theme.Body, fg, true)
		return
	}
	dir := path.Dir(name)
	if dir == "." {
		dir = p.say("Project folder")
	}
	if it.note != "" {
		right = p.sceneStatus(r, right, it.note, theme.Soft)
	}
	p.own().text(image.Rect(x, mid-20, right, mid+2), path.Base(name), theme.Body, fg, true)
	p.own().text(image.Rect(x, mid+1, right, mid+20), dir, theme.Small, theme.Quiet, false)
}

func paintMoveFolder(p painter, r image.Rectangle, it sheetRow, fg uint32) {
	x, mid, right := r.Min.X, (r.Min.Y+r.Max.Y)/2, r.Max.X
	if it.off != "" {
		right = p.sceneStatus(r, right, "Current folder", theme.Quiet)
	}
	p.icon("assets", x+12, mid, 19, fg)
	p.named(it.raw).text(image.Rect(x+36, r.Min.Y, right, r.Max.Y), it.label, theme.Body, fg, false)
}

func (e *studio) fileImpactSheet(title, note string, rows []sheetRow) {
	for i := range rows {
		row := &rows[i]
		if row.heading {
			continue
		}
		file := row.label
		row.raw = true
		row.side = &popupItem{action{icon: "assets", label: "Show in the library"}, func() {
			e.closeSheet()
			e.assetPanel.show(file)
			e.painted = image.Point{}
		}}
	}
	// The dependency check finishes asynchronously. A repaint may have
	// already returned keyboard focus from the file menu to its invoker.
	a := &e.access
	focus, scope := a.focus, e.accessScope()
	e.showSheet(&sheet{name: "used", title: title, note: note, readOnly: true, rowHeight: 46, paintDetail: paintAssetDetail,
		rows: func(string) []sheetRow { return rows },
		foot: []popupItem{{action{label: "Close", key: "Esc"}, e.closeSheet}}})
	if scope == "" && e.sheet != nil {
		if n := len(a.returns); n > 0 && a.returns[n-1].child == "menu" {
			a.returns[n-1].child = "sheet"
		} else if focus != "" {
			a.returns = append(a.returns, modalReturn{child: "sheet", id: focus})
		}
	}
}

// The review list is informational. Pressing Enter on a file must never
// implicitly approve trashing the whole selection.
func (e *studio) trashSheet(items []browser.Item) {
	title, note, command := "Delete "+files(len(items))+"?", "No other file uses them. Code of the game still could", "Move them to the trash"
	if len(items) == 1 {
		title, note, command = "Delete "+path.Base(items[0].Path)+"?", "No scene, prefab or asset uses it. Code of the game still could", "Move it to the trash"
	}
	rows := make([]sheetRow, 0, len(items))
	for _, it := range items {
		row := sheetRow{id: "file/" + it.Path, raw: true, label: it.Path, icon: assetKinds[kindOf(it.Path)].icon}
		if fact, ok := e.assetPanel.facts[it.Path]; ok {
			row.note = fileSize(fact.size)
		}
		rows = append(rows, row)
	}
	e.showSheet(&sheet{name: "delete", title: title, note: note, readOnly: true, rowHeight: 48, paintDetail: paintAssetDetail,
		rows: func(string) []sheetRow { return rows },
		foot: []popupItem{
			{action{icon: "trash", label: command, tint: theme.Danger}, func() { e.closeSheet(); e.deleteAssets(items) }},
			{action{label: "Cancel", key: "Esc"}, e.closeSheet},
		}})
}

func (e *studio) moveReview(plan browser.MovePlan) {
	rows := make([]sheetRow, 0, len(plan.Rewrites))
	for _, file := range plan.Rewrites {
		rows = append(rows, sheetRow{icon: assetKinds[kindOf(file)].icon, label: file, raw: true, note: "Path update"})
	}
	if len(rows) == 0 {
		rows = append(rows, sheetRow{icon: "check", label: "No other file has to change"})
	}
	note := ""
	if len(plan.Rewrites) > 0 {
		note = "Studio corrects the path in " + files(len(plan.Rewrites))
	}
	e.showSheet(&sheet{name: "confirm", title: "Review move", note: note, readOnly: true, chart: 84, rowHeight: 46, paintDetail: paintAssetDetail,
		paintChart: func(p painter, r image.Rectangle) {
			p.assetPathLine(image.Rect(r.Min.X, r.Min.Y, r.Max.X, r.Min.Y+38), "From", plan.From)
			p.assetPathLine(image.Rect(r.Min.X, r.Min.Y+44, r.Max.X, r.Max.Y), "Destination", plan.To)
		},
		rows: func(string) []sheetRow { return rows },
		foot: []popupItem{
			{action{icon: "check", label: "Move it", primary: true}, func() { e.closeSheet(); e.moveAsset(plan) }},
			{action{label: "Cancel", key: "Esc"}, e.closeSheet},
		}})
}

// Keep the heading with a matching file and hide groups with no matches.
func matchingLinks(rows []sheetRow, query string) []sheetRow {
	if strings.TrimSpace(query) == "" {
		return rows
	}
	var result []sheetRow
	var heading *sheetRow
	for i, row := range rows {
		if row.heading {
			heading = &rows[i]
			continue
		}
		if !matches(query, row.label+" "+row.note) {
			continue
		}
		if heading != nil {
			result = append(result, *heading)
			heading = nil
		}
		result = append(result, row)
	}
	return result
}

func paintImportFailure(p painter, r image.Rectangle, it sheetRow, fg uint32) {
	x, mid := r.Min.X, (r.Min.Y+r.Max.Y)/2
	p.icon("warning", x+10, mid, 17, theme.Warn)
	p.own().text(image.Rect(x+32, r.Min.Y, r.Max.X, mid), it.label, theme.Body, fg, true)
	p.text(image.Rect(x+32, mid-4, r.Max.X, r.Max.Y), it.note, theme.Small, theme.Soft, false)
}
