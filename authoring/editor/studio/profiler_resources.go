package studio

import (
	"fmt"
	"image"
	"slices"
	"strconv"
	"strings"

	"github.com/trogonengine/trogon/foundation/diagnostics/sceneprofile"
	theme "github.com/trogonengine/trogon/presentation/ui/style/studio"
)

func profileLabel(e *studio, a sceneprofile.Resource) string {
	if a.Asset == "" {
		if a.Name == "Text" || a.Name == "Array" {
			return e.say(a.Name)
		}
		return a.Name
	}
	if a.Missing {
		return e.say(a.Name)
	}
	kind, name, _ := strings.Cut(a.Name, " · ")
	if kind != "" {
		kind = e.say(strings.ToUpper(kind[:1]) + kind[1:])
	}
	if name == "" {
		return kind
	}
	return kind + " · " + name
}

// Each row shows one full asset. Follow the GUID back to the object list
// so indirect users are included even when two assets have the same name.
func (v *profilerPanel) resources(e *studio) {
	back := func() { e.showSheet(v.sheet) }
	s := &sheet{name: "profiler-resources", title: "Scene resources", width: 850, chart: 30, rowHeight: 50, minRows: 7,
		note: "Each resource is counted once. Select a row to see which objects use it.",
		ask:  "Search by resource name or ID", back: back, dismiss: back,
		foot: []popupItem{{action{label: "Back", key: "Esc"}, back}}}
	columns := []usageColumnSpec{{"name", "Resource"}, {"ram", "Data"}, {"gpu", "Upload"}, {"owners", "Objects"}}
	if v.sample.report.Changes != nil {
		columns = append(columns, usageColumnSpec{"growth", "Δ data"})
	}
	items := slices.Clone(v.sample.report.Assets)
	byID := make(map[string]sceneprofile.Resource, len(items))
	for _, a := range items {
		byID[a.Asset] = a
	}
	column, ascending := 1, false
	sceneprofile.SortAssets(items, "ram")
	var cached []sheetRow
	var query string
	var language int
	s.paintChart = func(p painter, r image.Rectangle) {
		paintUsageColumns(p, r, columns, column, ascending, func(i int, asc bool) {
			column, ascending = i, asc
			key := columns[i].key
			sceneprofile.SortAssets(items, key)
			if asc != (key == "name") {
				slices.Reverse(items)
			}
			cached = nil
			e.editSheet(s.text)
		})
	}
	s.rows = func(q string) []sheetRow {
		if cached != nil && query == q && language == e.options().Language {
			return cached
		}
		language = e.options().Language
		query, cached = q, make([]sheetRow, 0, len(items))
		for _, a := range items {
			label := profileLabel(e, a)
			if a.Partial {
				label += " · " + e.say("Partial")
			}
			if q != "" && !matches(q, label+" "+a.Name+" "+a.Asset) {
				continue
			}
			note := fmt.Sprintf("%s · %s %d", a.Asset, e.say("Objects"), a.Owners)
			if !a.Missing {
				note += " · " + e.say("Data") + " " + e.profileMB(a.RAM) + " · " + e.say("Upload") + " " + e.profileMB(a.GPU)
			}
			cached = append(cached, sheetRow{id: a.Asset, raw: true, label: label, note: note, do: func() {
				back()
				v.assetFilter, v.cached = a, nil
				e.editSheet("")
			}})
		}
		return cached
	}
	s.paintDetail = func(p painter, r image.Rectangle, row sheetRow, fg uint32) {
		a := byID[row.id]
		first := usageColumn(r, 0, len(columns))
		mid := r.Min.Y + r.Dy()/2
		p.own().text(image.Rect(first.Min.X+5, r.Min.Y+2, first.Max.X, mid+2), row.label, theme.Body, fg, false)
		p.own().text(image.Rect(first.Min.X+5, mid, first.Max.X, r.Max.Y-2), row.id, theme.Small, theme.Quiet, false)
		values := [4]string{"—", "—", strconv.Itoa(a.Owners)}
		if v.sample.report.Changes != nil {
			values[3] = e.deltaMB(a.RAMChange)
			if a.OwnerChange != 0 {
				values[2] += fmt.Sprintf(" (%+d)", a.OwnerChange)
			}
		}
		if !a.Missing {
			values[0], values[1] = e.profileMB(a.RAM), e.profileMB(a.GPU)
		}
		for i, value := range values[:len(columns)-1] {
			ink := fg
			if column == i+1 {
				ink = theme.Jade
			}
			paintUsageValue(p, usageColumn(r, i+1, len(columns)), value, ink, column == i+1)
		}
	}
	e.showSheet(s)
}
