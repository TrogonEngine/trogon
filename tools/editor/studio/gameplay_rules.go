package studio

import (
	"fmt"
	"image"
	"slices"

	"github.com/trogonengine/trogon/foundation/core/gameplay"
	"github.com/trogonengine/trogon/foundation/core/gameplay/code"
	theme "github.com/trogonengine/trogon/presentation/ui/style/studio"
)

// The graph is a view of the lines in the scene. An inline conditional
// expands to several operations, all of which select the same source row.
func (e *studio) paintRules(p painter, dock image.Rectangle, y int, g gameplay.Graph) {
	ui := &e.logic
	x, z := dock.Min.X+pad, dock.Max.X-pad
	if len(ui.nodes) == 0 {
		p.paragraph(x, z, y, "No rules yet. Press Edit steps, choose a step and press Add.", theme.Soft, 3)
		return
	}
	current := ui.line[ui.selected]
	rows, activeRow := len(ui.rules), current
	if e.program != nil {
		rows, activeRow = len(ui.nodes), ui.selected
	}
	// A rule's send operation is also relevant when selecting its trigger.
	ch := -1
	for i, n := range ui.nodes {
		if ui.line[i] == current && n.HasChannel() {
			ch = i
			if i == ui.selected {
				break
			}
		}
	}
	bottom := dock.Max.Y - 70
	if ch >= 0 {
		bottom = dock.Max.Y - 127
	}
	// Always include the selected line, even for very long programs.
	first := activeRow
	for first > 0 && (activeRow-first+2)*64 <= bottom-y {
		first--
	}
	for i := first; i < rows && y+30 <= bottom; i++ {
		active := activeRow == i
		ink, edge := uint32(theme.Soft), uint32(theme.Quiet)
		if active {
			ink, edge = theme.Bright, theme.Orange
		}
		room := bottom - y
		if i < activeRow {
			room = 64
		}
		lines := max(1, (room-13)/17)
		var start int
		var label string
		if e.program != nil {
			start, label = i, code.Call(ui.nodes[i])
		} else {
			start, label = slices.Index(ui.line, i), ui.rules[i]
		}
		p.text(image.Rect(x+3, y+4, x+24, y+22), fmt.Sprint(i+1), theme.Small, edge, true)
		end := p.paragraph(x+26, z-3, y+5, label, ink, lines) + 5
		p.vline(x+19, y+4, end-3, edge)
		p.register(image.Rect(x, y, z, end), button{
			field: fmt.Sprintf("gameplay/rule/%d", i+1), role: "listitem", name: fmt.Sprintf("Rule %d", i+1),
			value: label, selected: active, do: func() { ui.selected = start },
		})
		y = end + 5
	}
	if ch >= 0 {
		e.paintSignalLinks(p, dock, y, ui.nodes[ch], ch, g)
		return
	}
	y = p.section(dock, y+3, "Local position", "m")
	v := e.current().local
	p.text(image.Rect(x, y, z, y+20), fmt.Sprintf("X %.2f   Y %.2f   Z %.2f", v[0], v[1], v[2]), theme.Small, theme.Soft, false)
	if lamp := e.current().light; lamp != nil && y+42 <= dock.Max.Y {
		p.pair(x, z, y+21, "Light intensity", fmt.Sprintf("%g", lamp.Intensity), theme.Jade)
	}
}
