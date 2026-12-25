package studio

import (
	"image"
	"strings"

	theme "github.com/trogonengine/ui/style/studio"
)

// An empty place says what belongs there and what to do next.

// emptyLog is what the log shows without lines.
func (o *output) emptyLog() string {
	switch {
	case o.find.text != "":
		return "No line has these words. Try fewer, or press Esc to show all lines."
	case o.level != logInfo:
		return "No lines of this kind. Press the button at the top right to show all."
	}
	return "Nothing here yet. Press Play: what the game prints shows here."
}

const emptyProblems = "No problems found. Broken files and failed scripts show here, with a button to go to them."

// emptySheet is what a list with a search field shows when nothing matches.
func (s *sheet) emptySheet() string {
	if strings.TrimSpace(s.text) != "" {
		return "Nothing found. Try another word, or only a part of it."
	}
	return "Nothing here yet"
}

// paintEmptyView says in the middle of a view without objects how to add one.
func (e *studio) paintEmptyView(p painter) {
	if len(e.nodes) > 0 || e.scene == nil || e.play != nil || e.graph != nil || !e.canLook() || !e.canMenu() {
		return
	}
	v := e.viewRect(p.size)
	mid := (v.Min.Y + v.Max.Y) / 2
	at := func(dy int) image.Rectangle { return image.Rect(v.Min.X+8, mid+dy, v.Max.X-8, mid+dy+22) }
	line := "Press " + e.tourKeys("add.open") + " or right-click here to add an object"
	w := min(v.Dx()-16, p.width(line, theme.Small, false)+32)
	p.box(image.Rect((v.Min.X+v.Max.X-w)/2, mid-32, (v.Min.X+v.Max.X+w)/2, mid+30), 6, theme.Coal, theme.Seam)
	p.put(at(-24), "This scene is empty", theme.Body, theme.Bright, true, alignMid)
	p.put(at(0), line, theme.Small, theme.Soft, false, alignMid)
}
