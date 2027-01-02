package ui

import (
	"github.com/trogonengine/trogon/foundation/core/contracts/ui"
	"github.com/trogonengine/trogon/presentation/ui/drawing/primitives"
	"github.com/trogonengine/trogon/presentation/ui/widget"
	"image"
)

func (d chrome) labButton(b image.Rectangle, s string, active, enabled bool) {
	bg, fg, border := uint32(raised), uint32(typeBright), uint32(bevel)
	if active {
		bg, fg, border = cyan, coal, cyan
	}
	if !enabled {
		bg, fg, border = steel, typeQuiet, bevel
	}
	d.mount(b, bg, border, edge)
	d.center(b.Min.X+b.Dx()/2, b.Min.X+4, b.Max.X-4, b.Min.Y+(b.Dy()-19)/2, s, 14, fg, bg, true)
}

func (d chrome) lab(p ui.Editor, paint func(int, int, int, int, widget.Color, widget.Widget)) {
	m := p.Lab
	if m.Mission != nil {
		d.mission(p, paint)
		return
	}
	b := ui.LabBounds(p.Width, p.Height, m.Editing)
	x, y, w := b.Tests.Min.X, b.Panel.Min.Y, b.List.Dx()
	d.fill(b.Panel, rail)
	d.fill(image.Rect(x-16, y, x-14, p.Height), bevel)
	d.fill(image.Rect(x-16, y, x-12, y+48), orange)
	d.label(x, y+12, w-216, "Playtest lab", 19, typeBright, rail, true)
	d.labButton(b.Provider, m.Provider+"  ▾", false, !m.Busy && !m.Reviewing)
	d.labButton(b.Close, "Esc", false, true)
	for i, r := range []image.Rectangle{b.Tests, b.Edits} {
		on := (i == 1) == m.Editing
		bg, fg := uint32(steel), uint32(typeQuiet)
		if on {
			bg, fg = selected, cyan
		}
		d.fill(r, bg)
		if on {
			d.fill(image.Rect(r.Min.X, r.Max.Y-2, r.Max.X, r.Max.Y), cyan)
		}
		d.center(r.Min.X+r.Dx()/2, r.Min.X, r.Max.X, r.Min.Y+8, []string{"Playtests", "Scene edits"}[i], 14, fg, bg, true)
	}
	if p.Height >= 545 {
		d.label(x, y+97, w, m.Context, 13, typeQuiet, rail, false)
	}
	if r := b.Prompt; !r.Empty() {
		d.mount(r, coal, cyan, edge)
		if m.Prompt == "" {
			d.label(x+12, r.Min.Y+9, w-24, "Describe a change to this entity…", 14, typeQuiet, coal, false)
		} else if p.Shaper == nil || m.Reviewing {
			d.label(x+12, r.Min.Y+9, w-24, m.Prompt, 14, typeBright, coal, false)
		} else {
			field := shapedField(p.Shaper, m.Prompt, m.Caret, m.Anchor, 14, float32(w-24), widget.Hex(typeBright), widget.Hex(coal))
			paint(x+12, r.Min.Y+7, w-24, 25, widget.Hex(coal), primitives.HBox(field))
		}
	}
	d.labButton(b.Primary, m.Primary, !m.Busy, m.Busy || !m.Editing || m.Reviewing || m.Available)
	d.labButton(b.Secondary, m.Secondary, false, !m.Busy)
	d.label(x, b.List.Min.Y-29, w, m.Summary, 14, typeBright, rail, true)
	d.fill(b.List, coal)
	for i := max(0, m.First); i < min(len(m.Rows), m.First+b.Page()); i++ {
		row := m.Rows[i]
		yy := b.List.Min.Y + (i-m.First)*ui.LabRowHeight
		bg, fg, status := uint32(steel), uint32(typeBright), uint32(typeQuiet)
		if i == m.Selected {
			bg = selected
		}
		if row.Status == "PASS" || row.Status == "VIEW" || row.Status == "ON" {
			status = cyan
		}
		if row.Status == "FAIL" || row.Status == "MISS" {
			status = orange
		}
		d.fill(image.Rect(x, yy, x+w, yy+ui.LabRowHeight-1), bg)
		if i == m.Selected {
			d.fill(image.Rect(x, yy, x+3, yy+ui.LabRowHeight-1), cyan)
		}
		d.label(x+11, yy+7, 48, row.Status, 12, status, bg, true)
		d.label(x+66, yy+6, w-183, row.Name, 14, fg, bg, i == m.Selected)
		d.label(x+w-106, yy+7, 96, row.Value, 13, typeQuiet, bg, false)
	}
	d.labScroll(b.List, len(m.Rows), b.Page(), m.First)
	if r := b.Detail; !r.Empty() {
		d.mount(r, coal, bevel, edge)
		for i := max(0, m.Scroll); i < min(len(m.Details), m.Scroll+b.Lines()); i++ {
			fg := uint32(typeBright)
			if i == 0 {
				fg = cyan
			}
			d.label(x+11, r.Min.Y+7+(i-m.Scroll)*ui.LabLineHeight, w-22, m.Details[i], 14, fg, coal, i == 0)
		}
		d.labScroll(r, len(m.Details), b.Lines(), m.Scroll)
		if band := b.RangeStrip(m); !band.Empty() {
			n := len(m.Rows)
			d.line(band.Min.X, band.Min.Y-12, band.Dx(), bevel)
			for i, row := range m.Rows {
				x0, x1 := band.Min.X+i*band.Dx()/n, band.Min.X+(i+1)*band.Dx()/n
				color, height := uint32(orange), 11
				if row.Status == "PASS" {
					color, height = cyan, 22
				}
				if i == m.Selected {
					d.fill(image.Rect(x0, band.Min.Y-2, x1-2, band.Max.Y+3), typeBright)
					x0 += 2
					x1 -= 2
				}
				d.fill(image.Rect(x0, band.Max.Y-height, x1-2, band.Max.Y), color)
			}
			d.label(band.Min.X, band.Max.Y+6, 65, m.Rows[0].Name, 12, typeQuiet, coal, false)
			d.label(band.Max.X-38, band.Max.Y+6, 45, m.Rows[n-1].Name, 12, typeQuiet, coal, false)
			d.center(band.Min.X+band.Dx()/2, band.Min.X+66, band.Max.X-66, band.Max.Y+6, "Select a step height", 12, typeQuiet, coal, false)
		}
	}
	d.labButton(b.Action, m.Action, m.Editing, !m.Busy && (m.CanApply || m.CanSend))
	d.labButton(b.Copy, m.Copy, false, !m.Busy && (m.Editing || m.CanSend))
	if m.Editing {
		d.labButton(b.Back, "Back", false, !m.Busy)
	}
	d.label(x, p.Height-36, w, m.Notice, 13, typeQuiet, rail, false)
}

func (d chrome) labScroll(b image.Rectangle, total, page, first int) {
	if page <= 0 || total <= page {
		return
	}
	h := max(10, b.Dy()*page/total)
	top := b.Min.Y + (b.Dy()-h)*first/(total-page)
	d.fill(image.Rect(b.Max.X-4, top, b.Max.X-1, top+h), typeQuiet)
}
