package ui

import (
	"fmt"
	"image"
	"image/color"
	"image/draw"

	"github.com/trogonengine/trogon/presentation/ui/drawing/primitives"
	"github.com/trogonengine/trogon/presentation/ui/offscreen"
	"github.com/trogonengine/trogon/presentation/ui/widget"

	"github.com/trogonengine/trogon/foundation/core/contracts/ui"
	"github.com/trogonengine/trogon/presentation/ui/style/studio"
)

// EditorOverlay leaves the viewport transparent. The caller retains this
// layer until a panel changes or a resize changes the layout.
func EditorOverlay(p ui.Editor) *image.RGBA {
	return new(EditorPainter).Overlay(p)
}

func (cache *EditorPainter) Overlay(p ui.Editor) *image.RGBA {
	dst := image.NewRGBA(image.Rect(0, 0, p.Width, p.Height))
	d := chrome{dst, cache}
	ink, panel, light, muted, teal, accent := widget.Hex(coal), widget.Hex(rail), widget.Hex(typeBright), widget.Hex(typeQuiet), widget.Hex(selected), widget.Hex(cyan)
	paint := func(x, y, w, h int, background widget.Color, root widget.Widget) {
		if w <= 0 || h <= 0 {
			return
		}
		r := offscreen.NewRenderer(w, h, offscreen.WithBackground(background))
		r.Render(root)
		draw.Draw(dst, image.Rect(x, y, x+w, y+h), r.Image(), image.Point{}, draw.Src)
	}
	text := func(s string, sz float32, c widget.Color) widget.Widget {
		return primitives.Text(s).FontSize(sz).Color(c)
	}
	label := func(s string) widget.Widget { return primitives.Text(s).FontSize(13).Color(muted).Bold() }
	// Draw the viewport layer first so axes clip behind the dock.
	d.halos(p)
	for _, m := range p.Markers {
		bg, fg := panel, accent
		if m.Selected {
			bg, fg = accent, ink
		}
		paint(m.Center.X-10, m.Center.Y-10, 21, 21, bg, primitives.HBox(primitives.Text(m.Label).FontSize(13).Bold().Color(fg)).PaddingXY(6, 2))
	}
	if box := p.Marquee; !box.Empty() {
		draw.Draw(dst, box, image.NewUniform(color.NRGBA{R: 115, G: 229, B: 203, A: 45}), image.Point{}, draw.Over)
		edge := image.NewUniform(color.RGBA{R: 115, G: 229, B: 203, A: 255})
		a, b := box.Min, box.Max
		for _, rect := range []image.Rectangle{image.Rect(a.X, a.Y, b.X, a.Y+1), image.Rect(a.X, b.Y-1, b.X, b.Y), image.Rect(a.X, a.Y, a.X+1, b.Y), image.Rect(b.X-1, a.Y, b.X, b.Y)} {
			draw.Draw(dst, rect, edge, image.Point{}, draw.Src)
		}
	}
	d.gizmo(p)
	d.haloTags(p)
	controls := p.Controls()
	d.agentBar(p, controls)
	l, r, b := p.Dock.Sizes(p.Width, p.Height)
	d.top(p, controls)
	d.tree(p, controls)
	cache.rows(dst, p, 0, len(p.Rows))
	d.inspector(p, controls)
	d.footer(p)
	d.flushLabels()
	if p.Browsing {
		y := p.Height - b + 38
		cols := ui.AssetColumns(p.Width)
		for i, card := range p.Assets[:min(len(p.Assets), cols)] {
			x := i*ui.AssetCardWidth + 6
			paint(x, y, ui.AssetCardWidth-4, 48, panel, primitives.VBox(text(trimEditor(card.Name, 16), 14, light), text(card.Kind, 12, muted)).Gap(1).PaddingXY(56, 2))
			if card.Image != nil {
				draw.Draw(dst, image.Rect(x, y, x+48, y+48), card.Image, image.Point{}, draw.Over)
			}
		}
		if p.MoreAssets {
			paint(cols*ui.AssetCardWidth+10, y, 82, 48, teal, primitives.HBox(text("Next  ›", 14, accent)).PaddingXY(10, 12))
		}
	}
	divider := image.NewUniform(color.RGBA{R: 8, G: 13, B: 19, A: 255})
	for _, x := range []int{l, p.Width - r} {
		draw.Draw(dst, image.Rect(x-1, ui.EditorTop, x+1, p.Height-b), divider, image.Point{}, draw.Src)
	}
	draw.Draw(dst, image.Rect(0, p.Height-b-1, p.Width, p.Height-b+1), divider, image.Point{}, draw.Src)
	if m := p.Material; m != nil {
		const w = ui.MaterialWidth
		x := p.Width - w
		name := m.Name
		if m.Dirty {
			name += " *"
		}
		swatch := widget.Hex(uint32(m.RGB[0])<<16 | uint32(m.RGB[1])<<8 | uint32(m.RGB[2]))
		paint(x, ui.EditorTop, w, p.Height-ui.EditorTop, panel, primitives.VBox(label("MATERIAL    /    "+trimEditor(name, 23)), text("Base colour    ·    sRGB", 15, light)).Padding(20).Gap(14))
		if m.Preview != nil {
			pos := image.Pt(x+w-68, ui.MaterialHex-58)
			draw.Draw(dst, m.Preview.Bounds().Add(pos), m.Preview, image.Point{}, draw.Over)
		} else if m.PreviewFailed {
			paint(x+w-134, ui.MaterialHex-50, 120, 38, panel, primitives.VBox(text("No preview", 12, muted), text("Ctrl+R to retry", 12, accent)))
		}
		paint(x+20, ui.MaterialHex, w-40, 36, ink, primitives.HBox(text("#"+m.Hex, 16, accent)).PaddingXY(12, 7))
		paint(x+w-98, ui.MaterialHex, 78, 36, swatch, primitives.HBox())
		for i, v := range m.RGB {
			y := ui.MaterialSlider + ui.MaterialStride*i
			c := widget.Hex([3]uint32{studio.AxisX, studio.AxisY, studio.AxisZ}[i])
			paint(x+18, y, 24, 24, panel, text(string("RGB"[i]), 16, c))
			paint(x+w-42, y, 40, 24, panel, text(fmt.Sprint(v), 14, light))
			paint(x+48, y+7, w-96, 8, ink, primitives.HBox())
			n := int(v) * (w - 96) / 255
			paint(x+48, y+7, n, 8, c, primitives.HBox())
			paint(x+45+n, y+2, 6, 18, light, primitives.HBox())
		}
		texture := m.Texture
		if texture == "" {
			texture = "No project textures"
		}
		paint(x, 360, w, 246, panel, primitives.VBox(
			label("EMISSION    /    LINEAR"), text(fmt.Sprintf("%.2f     %.2f     %.2f", m.Emission[0], m.Emission[1], m.Emission[2]), 15, light), text("Up / Down    Adjust by 0.25", 13, muted),
			label("BASE TEXTURE   /   CTRL+R REFRESH"), text(trimEditor(texture, 32), 14, light), text("Left / Right    Browse     Enter    Bind", 13, muted),
			text("Ctrl+S    Save    Ctrl+Z    Undo    Esc    Back", 13, accent),
		).Padding(18).Gap(10))
	}
	if m := p.Menu; m.Title != "" {
		lines := []widget.Widget{primitives.HBox(text(m.Title, 14, accent)).Height(ui.EditorRow).PaddingXY(16, 6)}
		for i, item := range m.Items {
			bg, fg := panel, light
			if i == m.Selected {
				bg = teal
			}
			if item.Disabled {
				fg = muted
			}
			lines = append(lines, primitives.HBox(primitives.HBox(text(item.Label, 14, fg)).Width(225), text(item.Shortcut, 13, fg)).Width(float32(m.Width)).Height(ui.EditorRow).PaddingXY(16, 6).Background(bg))
		}
		box := image.Rect(m.X, ui.EditorTop, m.X+m.Width, ui.EditorTop+len(lines)*ui.EditorRow)
		d.shadow(box)
		paint(m.X, ui.EditorTop, m.Width, len(lines)*ui.EditorRow, ink, primitives.VBox(lines...))
		d.outline(box, bevel)
	}
	if f := p.Fields; f != nil {
		rect := f.Bounds(p.Width, p.Height)
		w, h := rect.Dx(), rect.Dy()
		title := f.Title
		if title == "" {
			title = "Component fields"
		}
		counter := fmt.Sprintf("%d of %d", min(f.Total, f.First+f.Selected+1), f.Total)
		d.shadow(rect)
		lines := []widget.Widget{primitives.HBox(primitives.HBox(primitives.Text(title).FontSize(18).Color(light).Bold()).Width(float32(max(100, w-202))), text(counter, 14, muted)).Width(float32(w)).Height(ui.FieldTop).PaddingXY(52, 20).Background(widget.Hex(steel))}
		for i, item := range f.Rows {
			bg, fg := panel, light
			value := item.Value
			if i%2 == 1 {
				bg = widget.Hex(raised)
			}
			if item.ReadOnly {
				fg = muted
			}
			n := max(4, (w/2-30)/9)
			if i == f.Selected {
				bg = teal
				if !item.ReadOnly {
					fg = widget.Hex(typeBright)
				}
			}
			limit := n
			if item.HasSwatch && w >= 360 {
				limit = max(4, n-8)
			}
			var content widget.Widget = text(trimEditor(value, limit), 14, fg)
			if f.Title == "Layer mask" && i+f.First > 0 {
				content = text("", 14, fg)
			}
			composing := i == f.Selected && f.Editing && f.Preedit[1] > f.Preedit[0] && p.Shaper != nil
			if (needsShaping(p.Shaper, value) || composing) && f.Title != "Layer mask" {
				// Right-to-left, combining-mark, CJK or composed text, shaped
				// and clipped.
				content = shapedLabel(p.Shaper, value, 14, false, fg, float32(w-w/2-40))
				if i == f.Selected && f.Editing {
					field := shapedField(p.Shaper, value, f.Caret, f.Anchor, 14, float32(w-w/2-40), accent, ink)
					field.preedit, field.noCaret = f.Preedit, f.NoCaret
					content = field
				}
			} else if i == f.Selected && f.Editing {
				before, selected, after := fieldSegments(value, f.Caret, f.Anchor, limit)
				if selected == "" {
					content = text(before+"|"+after, 14, accent)
				} else {
					content = primitives.HBox(text(before, 14, accent),
						primitives.HBox(text(selected, 14, ink)).PaddingXY(4, 0).Background(accent),
						text(after, 14, accent))
				}
			}
			lines = append(lines, primitives.HBox(primitives.HBox(text(trimEditor(item.Label, n), 14, fg)).Width(float32(w/2)), content).Height(ui.EditorRow).Width(float32(w)).PaddingXY(20, 6).Background(bg))
		}
		hint := "Wheel or arrows    Select        Enter    Edit        Esc    Close"
		if f.CanScrub {
			hint = "Drag label    Adjust        Enter    Edit        Esc    Close"
		}
		if f.Editing {
			hint = "Enter    Apply        Ctrl+Z    Undo typing        Esc    Cancel"
		}
		msg, tint := f.Doc, muted
		if f.Message != "" {
			msg, tint = f.Message, widget.Hex(studio.Danger)
		}
		n := max(5, (w-40)/9)
		lines = append(lines, primitives.VBox(text(trimEditor(msg, n), 13, tint), text(trimEditor(hint, n), 14, accent)).Gap(12).PaddingXY(20, 18))
		paint(rect.Min.X, rect.Min.Y, w, h, ink, primitives.VBox(lines...))
		d.outline(rect, bevel)
		d.symbol(sliders, rect.Min.X+29, rect.Min.Y+32, orange)
		d.line(rect.Min.X+1, rect.Min.Y+ui.FieldTop-1, w-2, edge)
		d.line(rect.Min.X+1, rect.Min.Y+ui.FieldTop+len(f.Rows)*ui.EditorRow, w-2, bevel)
		for i, row := range f.Rows {
			y := rect.Min.Y + ui.FieldTop + i*ui.EditorRow
			x := rect.Min.X + w/2
			d.fill(image.Rect(x, y+6, x+1, y+ui.EditorRow-6), bevel)
			if f.Title == "Layer mask" && i+f.First > 0 {
				bg := uint32(coal)
				if row.Value == "[x]" {
					bg = cyan
				}
				d.mount(image.Rect(x+19, y+7, x+37, y+25), bg, edge, bevel)
				if row.Value == "[x]" {
					d.symbol(check, x+28, y+16, coal)
				}
				if row.Value == "[-]" {
					d.fill(image.Rect(x+23, y+15, x+33, y+17), orange)
				}
			}
		}
		if w >= 360 {
			for i, item := range f.Rows {
				if item.HasSwatch {
					y := rect.Min.Y + ui.FieldTop + i*ui.EditorRow + (ui.EditorRow-16)/2
					fieldSwatch(dst, image.Pt(rect.Max.X-68, y), item.Swatch)
				}
			}
		}
	}
	if c := p.Checkout; c != nil {
		w, h := min(760, p.Width), 176+28*len(c.Documents)
		lines := []widget.Widget{text(fmt.Sprintf("Disk changes    /    %d edited scene(s)", c.Total), 18, accent)}
		for i, name := range c.Documents {
			lines = append(lines, text(fmt.Sprintf("%d    %s", i+c.Start+1, trimEditor(name, 72)), 15, light))
		}
		if c.Total > len(c.Documents) {
			lines = append(lines, text("Up / Down    Scroll scenes", 14, muted))
		}
		lines = append(lines, text("Enter    Merge and save listed scenes    /    Esc    Review later", 15, accent), text("Overlapping edits require a choice before saving.", 14, muted))
		d.shadow(image.Rect(0, 0, w, h).Add(image.Pt((p.Width-w)/2, (p.Height-h)/2)))
		paint((p.Width-w)/2, (p.Height-h)/2, w, h, ink, primitives.VBox(lines...).Padding(22).Gap(10))
	}
	if c := p.Conflict; c != nil {
		w, h := min(800, p.Width), 300
		n := max(10, (w-48)/9)
		d.shadow(image.Rect(0, 0, w, h).Add(image.Pt((p.Width-w)/2, (p.Height-h)/2)))
		paint((p.Width-w)/2, (p.Height-h)/2, w, h, ink, primitives.VBox(
			text(fmt.Sprintf("Merge    %d / %d    %s", c.Index, c.Count, trimEditor(c.Document, 38)), 18, accent),
			text(trimEditor(c.Path, n), 14, light),
			text(c.Reason, 14, muted),
			text(trimEditor("Base    "+c.Base, n), 14, muted),
			text(trimEditor("Left     Keep editor    "+c.Ours, n), 15, light),
			text(trimEditor("Right   Keep disk       "+c.Theirs, n), 15, light),
			text("Last choice saves the merge. Esc cancels.", 14, accent),
		).Padding(22).Gap(12))
	}
	if r := p.Recovery; r != nil {
		const w, h = 680, 244
		x, y := (p.Width-w)/2, (p.Height-h)/2
		d.shadow(image.Rect(x, y, x+w, y+h))
		paint(x, y, w, h, ink, primitives.VBox(
			text("Safe recovery    /    "+trimEditor(r.Document, 36), 18, accent),
			text(fmt.Sprintf("%s at record %d.", r.Reason, r.Record), 16, light),
			text(fmt.Sprintf("Restored %d records. The original journal is preserved in", r.Record-1), 14, light),
			text(".engine/journal/archive/", 14, muted),
			text(r.Archive, 13, light),
			text("Press Enter or Esc to continue", 14, accent),
		).Padding(22).Gap(12))
	}
	if p.Lab != nil {
		cache.labels, cache.labLabels = cache.labLabels, cache.labels
		d.lab(p, paint)
		d.flushLabels()
		cache.labels, cache.labLabels = cache.labLabels, cache.labels
	}
	return dst
}

func trimEditor(s string, n int) string {
	r := []rune(s)
	if len(r) > n {
		return string(r[:n-1]) + "…"
	}
	return s
}

func hierarchyRow(p ui.Editor, i int, name string, width int) widget.Widget {
	bg, fg := widget.Hex(rail), widget.Hex(typeBright)
	if i == p.Selected || i < len(p.Marked) && p.Marked[i] {
		bg, fg = widget.Hex(selected), widget.Hex(typeBright)
	}
	text := primitives.Text(trimEditor(name, max(4, (width-80)/8))).FontSize(14).Color(fg)
	return primitives.HBox(text).Width(float32(width)).Height(ui.EditorRow).PaddingXY(40, 6).Background(bg)
}

// ScrollHierarchy shifts the retained rows and paints only the newly
// exposed strip. The caller guarantees the rest of the overlay is clean.
// A large jump or overlapping popup needs a full repaint.
func (cache *EditorPainter) ScrollHierarchy(dst *image.RGBA, p ui.Editor, delta int) image.Rectangle {
	n := len(p.Rows)
	if p.Lab != nil || delta == 0 || delta <= -n || delta >= n || p.Menu.Title != "" || p.Recovery != nil || p.Conflict != nil || p.Checkout != nil || p.Material != nil || p.Fields != nil || !p.Marquee.Empty() {
		return image.Rectangle{}
	}
	l, _, b := p.Dock.Sizes(p.Width, p.Height)
	rows := image.Rect(0, ui.HierarchyFirst, l-1, ui.HierarchyFirst+n*ui.EditorRow)
	if rows.Max.Y >= p.Height-b || dst.Rect != image.Rect(0, 0, p.Width, p.Height) {
		return image.Rectangle{}
	}
	band := image.Pt(0, delta*ui.EditorRow)
	keep := rows.Intersect(rows.Sub(band))
	draw.Draw(dst, keep, dst, keep.Min.Add(band), draw.Src)
	start, end := 0, -delta
	if delta > 0 {
		start, end = n-delta, n
	}
	cache.rows(dst, p, start, end)
	return rows
}

// Keep the moving end of a selection visible in long values.
func fieldSegments(value string, caret, anchor, n int) (string, string, string) {
	r := []rune(value)
	c := len([]rune(value[:max(0, min(caret, len(value)))]))
	a := len([]rune(value[:max(0, min(anchor, len(value)))]))
	start := max(0, min(c-n/2, len(r)-n))
	end := min(len(r), start+n)
	lo, hi := max(start, min(c, a)), min(end, max(c, a))
	return string(r[start:lo]), string(r[lo:hi]), string(r[hi:end])
}
