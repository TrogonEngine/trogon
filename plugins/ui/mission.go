package ui

import (
	"fmt"
	"github.com/gogpu/ui/primitives"
	"github.com/gogpu/ui/widget"
	"github.com/trogonengine/trogon/contracts/ui"
	"image"
)

func (d chrome) mission(p ui.Editor, paint func(int, int, int, int, widget.Color, widget.Widget)) {
	m := p.Lab
	a := m.Mission
	b := p.MissionControls()
	g := b.Goal
	border := uint32(0x347779)
	if a.Focus {
		border = cyan
	}
	d.mount(g, 0x101e27, border, edge)
	d.symbol(search, g.Min.X+17, 27, cyan)
	x := g.Min.X + 34
	if m.Prompt == "" {
		text := "Describe a change to the selection…"
		if g.Dx() < 336 {
			text = "Scene goal…"
		}
		d.label(x, 17, g.Dx()-100, text, 14, typeQuiet, 0x101e27, false)
		d.keycap(g.Max.X-6, 16, "Ctrl+K", 0x101e27)
	} else if a.Focus && p.Shaper != nil {
		field := shapedField(p.Shaper, m.Prompt, m.Caret, m.Anchor, 14, float32(g.Dx()-46), widget.Hex(typeBright), widget.Hex(coal))
		paint(x, 16, g.Dx()-44, 24, widget.Hex(0x101e27), primitives.HBox(field))
	} else {
		d.label(x, 17, g.Dx()-42, trimEditor(m.Prompt, max(5, (g.Dx()-45)/8)), 14, typeBright, 0x101e27, false)
	}
	title := "Propose"
	if m.Busy {
		title = "Cancel"
	}
	d.labButton(b.Submit, title, false, m.Busy || m.Available && !m.Reviewing)
	l := b.Left.Dx()
	d.fill(b.Left, rail)
	d.line(0, ui.EditorTop, l, edge)
	d.fill(image.Rect(l-1, ui.EditorTop, l, b.Bottom.Min.Y), bevel)
	d.label(14, 65, l-24, "Agent workspace", 16, typeBright, rail, true)
	for i, r := range []image.Rectangle{b.Agents, b.Hierarchy, b.Assets} {
		fg := uint32(typeQuiet)
		if i == 0 {
			fg = cyan
			d.fill(image.Rect(r.Min.X, r.Max.Y-2, r.Max.X, r.Max.Y), cyan)
		}
		d.center(r.Min.X+r.Dx()/2, r.Min.X, r.Max.X, r.Min.Y+7, []string{"Agents", "Hierarchy", "Assets"}[i], 13, fg, rail, i == 0)
	}
	d.labButton(b.Codex, "Codex", m.Provider == "Codex", !m.Busy && !m.Reviewing)
	d.labButton(b.Claude, "Claude Code", m.Provider == "Claude Code", !m.Busy && !m.Reviewing)
	if !m.Reviewing {
		d.label(14, 193, l-28, "Automated playtests", 14, typeBright, rail, true)
		d.labButton(b.Run, "Run suite", true, !m.Busy)
		d.labButton(b.Sweep, "Step sweep", false, !m.Busy)
		card, tint, border := uint32(selected), uint32(cyan), uint32(0x29585d)
		if a.Failure {
			card, tint, border = 0x32231e, orange, 0x925329
		}
		d.mount(b.Result, card, border, edge)
		d.label(23, 273, l-42, trimEditor(a.Result, max(10, (l-43)/8)), 14, tint, card, true)
		d.label(23, 295, l-42, trimEditor(a.Status, max(10, (l-43)/7)), 12, typeBright, card, false)
		d.labButton(b.Explain, "Ask "+m.Provider, false, a.HasResult && !m.Busy && m.Available)
	} else {
		d.label(14, 193, l-28, fmt.Sprintf("Proposal %d of %d", m.Selected+1, len(m.Rows)), 14, cyan, rail, true)
		d.mount(image.Rect(12, 218, l-12, 256), selected, 0x29585d, edge)
		d.label(21, 227, l-44, trimEditor(m.Rows[m.Selected].Name, max(8, (l-42)/9)), 14, typeBright, selected, true)
		d.labButton(b.Prev, "‹", false, !m.Busy && m.Selected > 0)
		d.labButton(b.Next, "›", false, !m.Busy && m.Selected+1 < len(m.Rows))
		d.center(l/2, 52, l-52, 273, "Alternatives", 13, typeQuiet, rail, false)
		d.labButton(b.Compare, m.Primary, true, !m.Busy)
		d.labButton(b.Original, m.Secondary, false, !m.Busy)
		if !b.Accept.Empty() {
			d.fill(image.Rect(b.Accept.Min.X-5, b.Accept.Min.Y-5, b.Reject.Max.X+5, b.Reject.Max.Y+5), coal)
			d.labButton(b.Accept, "Apply edit", true, m.CanApply && !m.Busy)
			d.labButton(b.Reject, "Discard", false, !m.Busy)
		}
	}
	toggle := func(r image.Rectangle, text string, on, enabled bool) {
		if r.Empty() {
			return
		}
		fg, bg := uint32(typeQuiet), uint32(raised)
		if enabled {
			fg = typeBright
		}
		if on {
			bg = cyan
		}
		d.label(r.Min.X+2, r.Min.Y+7, r.Dx()-47, text, 13, fg, rail, false)
		x, y := r.Max.X-36, r.Min.Y+7
		d.mount(image.Rect(x, y, x+35, y+19), bg, bg, edge)
		if on {
			x += 16
			fg = coal
		}
		d.mount(image.Rect(x+3, y+3, x+16, y+16), fg, fg, fg)
	}
	if !m.Reviewing {
		toggle(b.Attach, "Attach result", a.Attach, a.HasResult)
	}
	toggle(b.Auto, "Auto-compare", a.Auto, true)
	if !b.Detail.Empty() {
		if b.Detail.Min.Y >= 546 {
			d.mount(image.Rect(12, 471, l-12, b.Detail.Min.Y-14), steel, bevel, edge)
			d.label(23, 483, l-42, "Scene target", 13, typeQuiet, steel, true)
			d.label(23, 506, l-42, trimEditor(a.Target, max(6, (l-44)/9)), 15, typeBright, steel, true)
			if b.Detail.Min.Y >= 595 {
				d.label(23, 537, l-42, "Approval required", 13, cyan, steel, false)
				d.label(23, 558, l-42, "One undoable edit", 13, typeQuiet, steel, false)
			}
		}
		d.labButton(b.Detail, "Open playtest lab", false, !m.Busy)
	}
	if a.Pivot != (image.Point{}) && a.Pivot.In(p.Dock.Viewport(p.Width, p.Height).Inset(8)) {
		v := p.Dock.Viewport(p.Width, p.Height).Inset(8)
		text := trimEditor(a.Target, 21)
		if m.Reviewing && m.CanApply {
			text = m.Provider + " preview"
		}
		w := textWidth(text, 13, true) + 22
		x0, y0 := a.Pivot.X+50, a.Pivot.Y-73
		tag := image.Rect(x0, y0, x0+w, y0+28)
		if tag.In(v) {
			for i := 0; i < 28; i++ {
				xx, yy := x0-i, y0+26+i
				d.fill(image.Rect(xx, yy, xx+2, yy+2), cyan)
			}
			d.mount(tag, selected, cyan, edge)
			d.label(x0+10, y0+5, w-13, text, 13, typeBright, selected, true)
		}
	}
	d.missionTrace(p, b)
}

func (d chrome) missionTrace(p ui.Editor, b ui.MissionLayout) {
	m := p.Lab
	a := m.Mission
	d.fill(b.Bottom, rail)
	d.fill(b.Feed, coal)
	d.line(0, b.Bottom.Min.Y, p.Width, bevel)
	for i, r := range b.Tabs {
		fg := uint32(typeQuiet)
		if i == a.Tab {
			fg = typeBright
			d.fill(image.Rect(r.Min.X, r.Max.Y-2, r.Max.X-12, r.Max.Y), cyan)
		}
		d.label(r.Min.X+6, r.Min.Y+8, 125, []string{"Agent trace", "Test results", "Changes"}[i], 14, fg, rail, i == a.Tab)
	}
	d.label(447, b.Bottom.Min.Y+9, p.Width-466, m.Summary, 13, cyan, rail, false)
	for i, s := range a.Trace {
		y := b.Body.Min.Y + i*21
		if y+18 > b.Body.Max.Y {
			break
		}
		color := uint32(cyan)
		if i == 0 && (m.Busy || a.Failure && a.Tab == 1) {
			color = orange
		}
		d.fill(image.Rect(18, y+6, 24, y+12), color)
		d.label(37, y, p.Width-56, s, 14, typeBright, coal, false)
	}
	d.label(14, p.Height-22, p.Width-236, m.Notice, 13, typeBright, rail, false)
	status := "CLI detected"
	if !m.Available {
		status = "CLI unavailable"
	}
	if m.Busy {
		status = "Working"
	}
	d.label(p.Width-211, p.Height-22, 202, m.Provider+"   /   "+status, 13, cyan, rail, true)
}
