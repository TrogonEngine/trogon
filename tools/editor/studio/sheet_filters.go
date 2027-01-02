package studio

import (
	"image"
	"strconv"
	"strings"

	theme "github.com/trogonengine/trogon/presentation/ui/style/studio"
)

type filterTab struct{ label, id string }

// Counts describe matches before filtering, so an empty filter never
// hides the other categories or the way back to the full list.
type sheetFilters struct {
	tabs     [3]filterTab
	counts   [3]int
	selected int
}

func (bar *sheetFilters) paint(p painter, r image.Rectangle) {
	e, s := p.e, p.e.sheet
	x, y := r.Min.X, r.Min.Y
	for i, tab := range bar.tabs {
		label := tab.label
		number := strconv.Itoa(bar.counts[i])
		w := p.width(label, theme.Small, true) + p.width(number, theme.Small, true) + 30
		box := image.Rect(x, y, x+w, r.Max.Y)
		ink := uint32(theme.Soft)
		active := bar.selected == i
		if active {
			ink = theme.Jade
			p.box(box, 5, theme.Selected, theme.Selected)
		} else if p.over(box) {
			p.box(box, 5, theme.Raised, theme.Raised)
		}
		p.text(image.Rect(x+10, y, x+w, r.Max.Y), label, theme.Small, ink, true)
		p.put(image.Rect(x, y, x+w-10, r.Max.Y), number, theme.Small, ink, true, alignRight)
		p.register(box, button{name: label, role: "tab", selected: active, value: number, field: "sheet/" + s.name + "/filter/" + tab.id, do: func() {
			bar.selected = i
			e.editSheet(s.text)
		}})
		x += w + 4
	}
	if bar.selected != 0 || strings.TrimSpace(s.text) != "" {
		a := action{label: "Clear filters"}
		p.button(image.Rect(r.Max.X-p.actionWidth(a), y, r.Max.X, r.Max.Y), a, button{field: "sheet/" + s.name + "/clear", do: func() {
			bar.selected = 0
			e.editSheet("")
		}})
	}
}
