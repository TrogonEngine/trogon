package studio

import (
	"image"
	"path"
	"strconv"
	"strings"

	"github.com/trogonengine/trogon/editor/project"
	theme "github.com/trogonengine/ui/style/studio"
)

type sceneFilter int

const (
	scenesAll sceneFilter = iota
	scenesOpen
	scenesUnsaved
)

func (e *studio) showScenePicker(ready, bare []string, filter sceneFilter) {
	// Follow tab order. Even if a file was moved on disk while editing,
	// its open document must still appear in the list of unsaved work.
	open := make(map[string]*project.Scene, len(e.open))
	names := make([]string, 0, len(ready))
	for _, scene := range e.open {
		open[scene.Path] = scene
		names = append(names, scene.Path)
	}
	for _, name := range ready {
		if open[name] == nil {
			names = append(names, name)
		}
	}
	s := &sheet{name: "files", title: "Open scene", ask: "Find a scene", chart: 32, rowHeight: 44,
		foot: []popupItem{{action{icon: "add", label: "New scene"}, e.askNewScene}}}
	var counts [3]int
	s.rows = func(query string) []sheetRow {
		counts = [3]int{}
		var rows []sheetRow
		for _, name := range names {
			if !matches(query, name) {
				continue
			}
			current := open[name]
			counts[scenesAll]++
			if current != nil {
				counts[scenesOpen]++
				if current.Document.Dirty() {
					counts[scenesUnsaved]++
				} else if filter == scenesUnsaved {
					continue
				}
			} else if filter != scenesAll {
				continue
			}
			row := sheetRow{id: name, label: path.Base(name), raw: true, note: name, mark: current != nil && current == e.scene, do: func() {
				e.closeSheet()
				if err := e.openScene(name); err != nil {
					e.fail(err)
				}
				e.redraw()
			}, side: &popupItem{action{icon: "copy", label: "Duplicate"}, func() { e.closeSheet(); e.duplicateScene(name) }}}
			rows = append(rows, row)
		}
		for _, name := range bare {
			if open[name] == nil && matches(query, name) {
				counts[scenesAll]++
				if filter == scenesAll {
					rows = append(rows, sheetRow{id: name, label: path.Base(name), raw: true, off: "its .meta file is missing"})
				}
			}
		}
		return rows
	}
	s.paintChart = func(p painter, r image.Rectangle) {
		x, y := r.Min.X, r.Min.Y
		for i, tab := range []struct{ label, id string }{{"All scenes", "all"}, {"Open scenes", "open"}, {"Unsaved scenes", "unsaved"}} {
			label := tab.label
			number := strconv.Itoa(counts[i])
			w := p.width(label, theme.Small, true) + p.width(number, theme.Small, true) + 30
			box := image.Rect(x, y, x+w, r.Max.Y)
			ink := uint32(theme.Soft)
			active := filter == sceneFilter(i)
			if active {
				ink = theme.Jade
				p.box(box, 5, theme.Selected, theme.Selected)
			} else if p.over(box) {
				p.box(box, 5, theme.Raised, theme.Raised)
			}
			p.text(image.Rect(x+10, y, x+w, r.Max.Y), label, theme.Small, ink, true)
			p.put(image.Rect(x, y, x+w-10, r.Max.Y), number, theme.Small, ink, true, alignRight)
			p.register(box, button{name: label, role: "tab", selected: active, value: number, field: "sheet/files/filter/" + tab.id, do: func() {
				filter = sceneFilter(i)
				e.editSheet(s.text)
			}})
			x += w + 4
		}
		if filter != scenesAll || strings.TrimSpace(s.text) != "" {
			a := action{label: "Clear filters"}
			p.button(image.Rect(r.Max.X-p.actionWidth(a), y, r.Max.X, r.Max.Y), a, button{field: "sheet/files/clear", do: func() {
				filter = scenesAll
				e.editSheet("")
			}})
		}
	}
	s.paintDetail = func(p painter, r image.Rectangle, it sheetRow, fg uint32) {
		right, mid := r.Max.X, (r.Min.Y+r.Max.Y)/2
		tint := uint32(theme.Quiet)
		if it.off != "" {
			right = p.sceneStatus(r, right, "Missing .meta", theme.Warn)
		} else {
			if scene := open[it.id]; scene != nil {
				if scene.Document.Dirty() {
					right = p.sceneStatus(r, right, "Unsaved", theme.Warn)
				}
				if it.mark {
					right = p.sceneStatus(r, right, "Current", theme.Jade)
					tint = theme.Jade
				} else {
					right = p.sceneStatus(r, right, "In tabs", theme.Soft)
				}
			}
			if e.startsHere(it.id) {
				right = p.sceneStatus(r, right, "Startup scene", theme.Soft)
			}
		}
		p.icon("scene-file", r.Min.X+8, mid, 16, tint)
		p.own().text(image.Rect(r.Min.X+26, mid-20, right, mid+1), it.label, theme.Body, fg, it.mark)
		dir := path.Dir(it.id)
		if dir == "." {
			dir = e.say("Project folder")
		}
		p.own().text(image.Rect(r.Min.X+26, mid, right, mid+18), dir, theme.Small, theme.Quiet, false)
	}
	e.showSheet(s)
}

func (p painter) sceneStatus(r image.Rectangle, right int, label string, ink uint32) int {
	left := right - p.width(label, theme.Small, true)
	p.text(image.Rect(left, r.Min.Y, right, r.Max.Y), label, theme.Small, ink, true)
	return left - 16
}

func (p painter) paintEmptyScenes(r image.Rectangle) {
	mid := (r.Min.Y + r.Max.Y) / 2
	p.icon("search", (r.Min.X+r.Max.X)/2, mid-30, 22, theme.Quiet)
	p.put(image.Rect(r.Min.X, mid-8, r.Max.X, mid+16), "No matching scenes", theme.Body, theme.Bright, true, alignMid)
	p.put(image.Rect(r.Min.X, mid+16, r.Max.X, mid+38), "Try another name or clear the filters.", theme.Small, theme.Quiet, false, alignMid)
}
