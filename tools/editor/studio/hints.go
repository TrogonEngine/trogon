package studio

import (
	"image"
	"strings"

	theme "github.com/trogonengine/trogon/presentation/ui/style/studio"
)

// An empty place says what belongs there and what to do next.

// emptyLog is what the log shows without lines.
func (o *output) emptyLog() string {
	switch {
	case o.find.text != "":
		return "Try fewer words or clear the filters."
	case o.level != logInfo:
		return "Choose another level or clear the filters."
	}
	return "Press Play to see messages from the game."
}

// emptySheet is what a list with a search field shows when nothing matches.
func (s *sheet) emptySheet() string {
	if strings.TrimSpace(s.text) != "" {
		return "Nothing found. Try another word, or only a part of it."
	}
	return "Nothing here yet"
}

// Offer the same searchable object menu in the empty canvas as in the
// hierarchy. Leave a small viewport to the view controls and tutorial.
func (e *studio) paintEmptyView(p painter) {
	if len(e.nodes) != 0 || e.graph != nil || !e.canLook() || !e.canMenu() || e.menu != nil || e.drag != nil {
		return
	}
	v := e.viewRect(p.size)
	if e.flow.next.on || e.tourShown() {
		v.Max.Y -= 156
	}
	if v.Dx() < 240 || v.Dy() < 240 {
		return
	}
	mid := v.Min.Add(v.Size().Div(2))
	a := action{icon: "add", label: "Add object", key: "Shift+A"}
	if p.actionWidth(a) > v.Dx()-2*pad {
		a.key = ""
	}
	w := p.actionWidth(a)
	r := image.Rect(mid.X-w/2, mid.Y+4, mid.X-w/2+w, mid.Y+4+ctlH)
	// Back the text with an opaque surface: the game can clear to any colour.
	w = max(w, p.width("This scene is empty", theme.Title, true)) + 2*pad
	box := image.Rect(mid.X-w/2, mid.Y-48, mid.X-w/2+w, r.Max.Y+16)
	if !e.flat && e.stats.on && box.Min.Y < v.Min.Y+128 {
		return
	}
	for _, b := range e.buttons {
		if b.bounds.Overlaps(box) {
			return
		}
	}
	p.box(box, 8, theme.Rail, theme.Bevel)
	p.put(image.Rect(v.Min.X, mid.Y-36, v.Max.X, mid.Y-4), "This scene is empty", theme.Title, theme.Bright, true, alignMid)
	p.button(r, a, button{field: "empty/add", do: func() { e.addMenu(r.Min) }})
}
