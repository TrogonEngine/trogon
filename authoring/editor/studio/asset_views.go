package studio

import (
	"cmp"
	"context"
	"fmt"
	"image"
	"os"
	"path"
	"slices"
	"strings"
	"time"

	"github.com/trogonengine/trogon/authoring/editor/panels/browser"
	"github.com/trogonengine/trogon/authoring/editor/workspace/project"
	theme "github.com/trogonengine/trogon/presentation/ui/style/studio"
)

// assetMode is how the panel shows files.
type assetMode int

const (
	smallMode assetMode = iota
	largeMode
	listMode
)

type assetSort int

const (
	sortName assetSort = iota
	sortKind
	sortSize
	sortDate
)

var assetModes = [...]struct{ name, icon string }{{"Small pictures", "grid"}, {"Large pictures", "tile"}, {"List", "scene-file"}}
var assetSorts = [...]string{"Name", "Kind", "Size", "Changed"}

const (
	assetListH = 24 // a row of the list
	assetHeadH = 22 // the titles of its columns
)

// kindWords name one file of a kind.
var kindWords = [...]string{sceneKind: "Scene", prefabKind: "Prefab", modelKind: "Model", materialKind: "Material", imageKind: "Image", soundKind: "Sound",
	screenKind: "Screen", characterKind: "Character", otherKind: "File"}

type assetFact struct {
	size int64
	mod  time.Time
}

// assetFacts reads the size and date of the files. It runs on a worker.
func assetFacts(ctx context.Context, root *os.Root, items []browser.Item) map[string]assetFact {
	out := make(map[string]assetFact, len(items))
	for _, it := range items {
		if ctx.Err() != nil {
			break
		}
		if info, err := root.Lstat(it.Path); err == nil {
			out[it.Path] = assetFact{info.Size(), info.ModTime()}
		}
	}
	return out
}

// technical reports whether a file is only for programs: nobody opens it, and
// it goes along with a file that people do open.
func technical(name string) bool {
	switch strings.ToLower(path.Ext(name)) {
	case ".bin", ".json":
		return true
	}
	return name == project.SettingsFile
}

// hides reports whether the panel leaves a file out. The selected file shows,
// so that a link from elsewhere can lead to it.
func (ui *assetPanel) hides(name string) bool {
	return technical(name) && !ui.keep.Technical && !ui.picked(name)
}

func (ui *assetPanel) sortEntries(list []assetEntry) {
	if ui.kind == recentKind {
		return // the last one first
	}
	k := ui.keep
	names := make(map[string]string, len(list))
	for _, a := range list {
		names[a.path] = strings.ToLower(path.Base(a.path))
	}
	slices.SortStableFunc(list, func(a, b assetEntry) int {
		if a.folder != b.folder {
			if a.folder {
				return -1
			}
			return 1
		}
		by := 0
		if !a.folder {
			x, y := ui.facts[a.path], ui.facts[b.path]
			switch k.Sort {
			case sortKind:
				by = cmp.Compare(kindOf(a.path), kindOf(b.path))
			case sortSize:
				by = cmp.Compare(x.size, y.size)
			case sortDate:
				by = x.mod.Compare(y.mod)
			}
		}
		if by == 0 {
			by = cmp.Or(strings.Compare(names[a.path], names[b.path]), strings.Compare(a.path, b.path))
			if k.Sort != sortName && !a.folder {
				return by // equal ones stay in the order of their names
			}
		}
		if k.Down {
			return -by
		}
		return by
	})
}

// sortAssets sorts by a column, or turns the order around when it is that
// column already.
func (e *studio) sortAssets(by assetSort) {
	k := &e.assetKeep
	if k.Sort == by {
		k.Down = !k.Down
	} else {
		// The newest and the largest files are what people look for.
		k.Sort, k.Down = by, by == sortDate || by == sortSize
	}
	e.assetPanel.list.reveal = e.assetPanel.file != ""
	e.saveAssetKeep()
}

// setAssetMode keeps the current file in view after the columns change.
func (e *studio) setAssetMode(mode assetMode) {
	e.assetKeep.Mode = mode
	e.assetPanel.list.top, e.assetPanel.list.reveal = 0, true
	e.saveAssetKeep()
}

// assetViewMenu holds how the panel looks.
func (e *studio) assetViewMenu(at image.Point) {
	k := &e.assetKeep
	var items []popupItem
	for i, m := range assetModes {
		items = append(items, popupItem{action{icon: m.icon, label: m.name, mark: k.Mode == assetMode(i)}, func() { e.setAssetMode(assetMode(i)) }})
	}
	for i, name := range assetSorts {
		a := action{icon: noIcon, label: "Sort by " + strings.ToLower(name), mark: k.Sort == assetSort(i), rule: i == 0}
		if assetSort(i) == sortDate {
			a.label = "Sort by date"
		}
		if a.mark {
			a.key = map[bool]string{false: "↑", true: "↓"}[k.Down]
		}
		items = append(items, popupItem{a, func() { e.sortAssets(assetSort(i)) }})
	}
	items = append(items,
		popupItem{action{icon: "hierarchy", label: "Show folders at the left", mark: e.folderTreeShown(), rule: true}, e.toggleAssetTree},
		popupItem{action{icon: "settings", label: "Show technical files", mark: k.Technical}, func() {
			k.Technical = !k.Technical
			e.saveAssetKeep()
		}})
	e.assetMenu("View", at, items)
}

// tileSize is the size of a tile and of the picture on it, for an area that
// is h high. A row of large pictures shrinks to fit a low panel.
func (e *studio) tileSize(h int) (w, tall, pic int) {
	if e.assetKeep.Mode != largeMode {
		return assetTileW, assetTileH, assetPic
	}
	tall = max(assetTileH, min(assetPicL+assetTileH-assetPic, h))
	pic = tall - assetTileH + assetPic
	return max(assetTileW, pic+36), tall, pic
}

// nameLines breaks a file name into two lines, after a word if it can.
func (p painter) nameLines(name string, width int) []string {
	p = p.own()
	if p.width(name, theme.Small, false) <= width {
		return []string{name}
	}
	r := []rune(name)
	n, soft := 0, 0
	for n < len(r) && p.width(string(r[:n+1]), theme.Small, false) <= width {
		n++
		if n > 3 && strings.ContainsRune(" _-.", r[n-1]) {
			if soft = n; r[n-1] == '.' {
				soft = n - 1 // the ending keeps its dot
			}
		}
	}
	if soft > n/3 {
		n = soft
	}
	n = max(1, n)
	return []string{strings.TrimSpace(string(r[:n])), strings.TrimSpace(string(r[n:]))}
}

func fileSize(n int64) string {
	switch {
	case n < 1000:
		return fmt.Sprintf("%d B", n)
	case n < 1e6:
		return fmt.Sprintf("%.0f KB", float64(n)/1e3)
	case n < 1e9:
		return fmt.Sprintf("%.1f MB", float64(n)/1e6)
	}
	return fmt.Sprintf("%.1f GB", float64(n)/1e9)
}

// assetColumns are the left edges of the kind, the size and the date in a
// list, or 0 for a column that has no room.
func assetColumns(r image.Rectangle) (kind, size, date int) {
	x := r.Max.X
	if r.Dx() >= 340 {
		x -= 122
		date = x
	}
	if r.Dx() >= 260 {
		x -= 74
		size = x
	}
	if r.Dx() >= 460 {
		x -= 96
		kind = x
	}
	return kind, size, date
}

// paintAssetHead draws the titles of the columns. A click sorts.
func (e *studio) paintAssetHead(p painter, r image.Rectangle) {
	k := &e.assetKeep
	recent := e.assetPanel.kind == recentKind // it has its own order
	kind, size, date := assetColumns(r)
	p.hline(r.Min.X, r.Max.X, r.Max.Y-1, theme.Seam)
	end := r.Max.X
	for _, c := range []struct {
		by assetSort
		x  int
	}{{sortDate, date}, {sortSize, size}, {sortKind, kind}, {sortName, r.Min.X}} {
		if c.x == 0 {
			continue
		}
		cell := image.Rect(c.x, r.Min.Y, end-4, r.Max.Y-1)
		end = c.x
		ink := uint32(theme.Quiet)
		if recent {
			p.text(image.Rect(cell.Min.X+6, cell.Min.Y, cell.Max.X, cell.Max.Y), assetSorts[c.by], theme.Small, ink, false)
			continue
		}
		if k.Sort == c.by || p.over(cell) {
			ink = theme.Bright
		}
		x := p.text(image.Rect(cell.Min.X+6, cell.Min.Y, cell.Max.X-14, cell.Max.Y), assetSorts[c.by], theme.Small, ink, k.Sort == c.by)
		b := button{name: "Sort by " + strings.ToLower(assetSorts[c.by]), field: "assets/sort/" + strings.ToLower(assetSorts[c.by]), selected: k.Sort == c.by, do: func() { e.sortAssets(c.by) }}
		if k.Sort == c.by {
			b.value = "ascending"
			arrow := "↑"
			if k.Down {
				b.value, arrow = "descending", "↓"
			}
			p.text(image.Rect(x+4, cell.Min.Y, cell.Max.X, cell.Max.Y), arrow, theme.Small, theme.Jade, true)
		}
		p.register(cell, b)
	}
}

// paintAssetRow draws a file as a row of the list.
func (e *studio) paintAssetRow(p painter, r image.Rectangle, a assetEntry, i int) {
	ui := e.assetPanel
	name := path.Base(a.path)
	picked := !a.folder && ui.picked(a.path)
	fg := e.paintAssetBack(p, r, a, picked)
	mid := (r.Min.Y + r.Max.Y) / 2
	pic := image.Rect(r.Min.X+4, mid-10, r.Min.X+24, mid+10)
	switch {
	case a.folder:
		p.icon("assets", (pic.Min.X+pic.Max.X)/2, mid, 16, theme.Soft)
	case kindOf(a.path) == soundKind:
		e.paintPlayMark(p, pic, a.path)
	default:
		e.paintThumb(p, pic, a.path)
	}
	kind, size, date := assetColumns(r)
	end := r.Max.X
	for _, x := range []int{date, size, kind} {
		if x > 0 {
			end = x
		}
	}
	x := pic.Max.X + 8
	if a.broken != "" {
		p.icon("warning", x+6, mid, 12, theme.Danger)
		x += 18
	}
	stop := end - 6
	if !a.folder && e.assetKeep.favourite([]string{a.path}) {
		stop -= 18
		p.icon("favorite", stop+10, mid, 12, theme.Orange)
	}
	x = p.own().text(image.Rect(x, r.Min.Y, stop, r.Max.Y), name, theme.Small, fg, false)
	if ui.searching() && stop-x > 40 {
		p.own().text(image.Rect(x+10, r.Min.Y, stop, r.Max.Y), path.Dir(a.path), theme.Small, theme.Quiet, false)
	}
	if a.folder {
		if kind > 0 {
			p.text(image.Rect(kind+6, r.Min.Y, size-6, r.Max.Y), "Folder", theme.Small, theme.Quiet, false)
		}
	} else {
		fact, known := ui.facts[a.path]
		if kind > 0 {
			p.text(image.Rect(kind+6, r.Min.Y, size-6, r.Max.Y), kindWords[kindOf(a.path)], theme.Small, theme.Quiet, false)
		}
		if size > 0 && known {
			p.own().text(image.Rect(size+6, r.Min.Y, size+72, r.Max.Y), fileSize(fact.size), theme.Small, theme.Quiet, false)
		}
		if date > 0 && known {
			p.own().text(image.Rect(date+6, r.Min.Y, r.Max.X, r.Max.Y), fact.mod.Format("2006-01-02 15:04"), theme.Small, theme.Quiet, false)
		}
	}
	e.registerAsset(p, r, a, i, picked)
}
