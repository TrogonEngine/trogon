package ui

import (
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"strings"

	"github.com/gogpu/ui/offscreen"
	"github.com/gogpu/ui/primitives"
	"github.com/gogpu/ui/widget"

	"github.com/trogonengine/trogon/contracts/ui"
)

// The docks share the existing pixel grid with the viewport. Keep their
// inner bevels and all hit targets entirely on the UI side of each split.
const (
	coal       = 0x0e1319
	rail       = 0x171e27
	steel      = 0x26323e
	raised     = 0x344555
	bevel      = 0x485c6c
	edge       = 0x091016
	typeBright = 0xf2f6fa
	typeQuiet  = 0xb3c3d2
	cyan       = 0x55e8d4
	selected   = 0x125356
	orange     = 0xff9a47
)

func solid(c uint32) *image.Uniform {
	return image.NewUniform(color.RGBA{R: uint8(c >> 16), G: uint8(c >> 8), B: uint8(c), A: 255})
}

type chrome struct {
	*image.RGBA
	painter *EditorPainter
}

func (d chrome) fill(b image.Rectangle, c uint32) {
	draw.Draw(d.RGBA, b, solid(c), image.Point{}, draw.Src)
}
func (d chrome) line(x, y, w int, c uint32) {
	d.fill(image.Rect(x, y, x+w, y+1), c)
}

// Cut two pixels off the corners. A bright upper lip catches light on
// buttons and the lower lip does the same on recessed fields.
func (d chrome) mount(b image.Rectangle, bg, lip, foot uint32) {
	if b.Dx() < 6 || b.Dy() < 5 {
		return
	}
	x, y, r, f := b.Min.X, b.Min.Y, b.Max.X, b.Max.Y
	d.fill(image.Rect(x, y+2, r, f-2), edge)
	d.fill(image.Rect(x+1, y+1, r-1, f-1), bg)
	d.line(x+2, y, r-x-4, lip)
	d.line(x+2, f-1, r-x-4, foot)
	if lip != edge {
		d.line(x+2, y+1, r-x-4, mixRGB(bg, lip))
		d.line(x+2, f-2, r-x-4, mixRGB(bg, foot))
	}
}

// Group the labels into one gogpu/ui layout pass. Keep only the previous
// frame's shaped cells, so changing the selection cannot grow the cache.
type labelKey struct {
	txt       string
	sz, width int
	fg, bg    uint32
	bold      bool
}
type labelBatch struct {
	previous, current map[labelKey]*image.RGBA
	rows              []widget.Widget
	places            []labelPlace
}
type labelPlace struct {
	key    labelKey
	bounds image.Rectangle
}

func (d chrome) label(x, y, width int, txt string, sz int, fg, bg uint32, bold bool) {
	if width <= 0 || txt == "" {
		return
	}
	width = min(width, len(txt)*sz+4)
	bounds := image.Rect(x, y, x+width, y+sz+6).Intersect(d.Rect)
	if bounds.Empty() {
		return
	}
	key := labelKey{txt, sz, width, fg, bg, bold}
	b := &d.painter.labels
	if b.current == nil {
		b.current = make(map[labelKey]*image.RGBA, 64)
	}
	if img := b.previous[key]; img != nil {
		draw.Draw(d.RGBA, bounds, img, image.Point{}, draw.Src)
		b.current[key] = img
		return
	}
	el := primitives.Text(txt).FontSize(float32(sz)).Color(widget.Hex(fg))
	if bold {
		el.Bold()
	}
	b.rows = append(b.rows, primitives.HBox(el).CrossAlign(primitives.CrossAxisStart).Width(float32(width)).Height(float32(sz+6)).Background(widget.Hex(bg)))
	b.places = append(b.places, labelPlace{key, bounds})
}
func (d chrome) flushLabels() {
	b := &d.painter.labels
	if len(b.rows) > 0 {
		w, h := 0, 0
		for _, p := range b.places {
			h += p.key.sz + 6
			w = max(w, p.key.width)
		}
		r := offscreen.NewRenderer(w, h)
		r.Render(primitives.VBox(b.rows...))
		top := 0
		for _, p := range b.places {
			cell := image.NewRGBA(image.Rect(0, 0, p.key.width, p.key.sz+6))
			draw.Draw(cell, cell.Rect, r.Image(), image.Pt(0, top), draw.Src)
			top += p.key.sz + 6
			draw.Draw(d.RGBA, p.bounds, cell, image.Point{}, draw.Src)
			b.current[p.key] = cell
		}
		clear(b.rows)
		clear(b.places)
		b.rows, b.places = b.rows[:0], b.places[:0]
	}
	clear(b.previous)
	b.previous, b.current = b.current, b.previous
}

func (d chrome) symbol(s symbol, x, y int, c uint32) { d.painter.icon(d.RGBA, s, x, y, c) }

func (d chrome) top(p ui.Editor, c ui.EditorControls) {
	d.fill(image.Rect(0, 0, p.Width, ui.EditorTop), rail)
	d.line(0, 0, p.Width, bevel)
	d.line(0, ui.EditorTop-2, p.Width, edge)
	d.line(0, ui.EditorTop-1, p.Width, coal)
	// Two offset industrial plates form the editor mark.
	for i := range 20 {
		x := 17 + (19-i)/3
		d.line(x, 17+i, 6, orange)
		d.line(x+9, 17+i, 6, cyan)
	}
	d.label(44, 14, 59, "GOD3", 19, typeBright, rail, true)
	for i, g := range p.Menu.Groups {
		x := ui.MenuStart + i*ui.MenuTab
		bg, fg := uint32(rail), uint32(typeBright)
		if p.Menu.Title == g {
			bg, fg = steel, cyan
			d.mount(image.Rect(x+2, 9, x+ui.MenuTab-5, 45), bg, bevel, edge)
		}
		d.label(x+14, 17, ui.MenuTab-21, g, 14, fg, bg, false)
	}
	if b := c.Document; !b.Empty() {
		d.fill(image.Rect(b.Min.X, b.Min.Y+6, b.Min.X+1, b.Max.Y-6), bevel)
		d.symbol(sheet, b.Min.X+23, 27, cyan)
		file := p.Document
		if p.Dirty {
			file = "* " + file
		}
		d.label(b.Min.X+38, 18, b.Dx()-40, trimEditor(file, max(2, (b.Dx()-40)/8)), 13, typeQuiet, rail, false)
	}
	if b := c.Palette; !b.Empty() {
		d.mount(b, coal, edge, bevel)
		d.symbol(search, b.Min.X+17, 27, typeQuiet)
		if b.Dx() > 48 {
			d.label(b.Min.X+34, 18, 76, "Commands", 13, typeBright, coal, false)
			d.label(b.Min.X+118, 19, 76, "Ctrl+Shift+P", 11, typeQuiet, coal, false)
		}
	}
	if b := c.Play; !b.Empty() {
		d.mount(b, orange, 0xffc790, 0x9e4d1c)
		d.symbol(play, b.Min.X+19, 27, coal)
		d.label(b.Min.X+35, 17, 36, "Play", 14, coal, orange, true)
		d.label(b.Min.X+74, 18, 25, "F5", 13, 0x462810, orange, true)
	}
}
func (d chrome) heading(x, w int, s symbol, title string) {
	d.fill(image.Rect(x, ui.EditorTop, x+w, ui.EditorFirst), steel)
	d.line(x, ui.EditorTop, w, bevel)
	d.line(x, ui.EditorFirst-1, w, edge)
	d.symbol(s, x+23, 81, orange)
	d.label(x+41, 70, min(82, w-53), title, 15, typeBright, steel, true)
}
func (d chrome) tree(p ui.Editor, c ui.EditorControls) {
	l, _, b := p.Dock.Sizes(p.Width, p.Height)
	d.fill(image.Rect(0, ui.EditorTop, l, p.Height-b), rail)
	d.heading(0, l, stack, "Hierarchy")
	if l >= 206 {
		d.label(130, 72, l-180, fmt.Sprint(max(p.RowCount, len(p.Rows))), 13, typeQuiet, steel, false)
	}
	if a := c.Rooms; !a.Empty() {
		bg, fg := uint32(raised), uint32(typeBright)
		if p.LevelView {
			bg, fg = selected, cyan
		}
		d.mount(a, bg, bevel, edge)
		d.symbol(branch, a.Min.X+a.Dx()/2, 81, fg)
	}
}
func (d chrome) footer(p ui.Editor) {
	_, _, b := p.Dock.Sizes(p.Width, p.Height)
	y := p.Height - b
	d.fill(image.Rect(0, y, p.Width, p.Height), coal)
	d.fill(image.Rect(0, y, p.Width, y+36), steel)
	d.line(0, y+35, p.Width, edge)
	for i, s := range []symbol{console, shortcut, folder} {
		idx := i
		if i < 2 && p.Dock.SelectionFirst {
			idx = 1 - i
		}
		x := idx * ui.DockTabWidth
		active := p.Browsing && i == 2 || !p.Browsing && (i == 1 && p.Dock.SelectionTab || i == 0 && !p.Dock.SelectionTab)
		bg, fg := uint32(steel), uint32(typeQuiet)
		if active {
			bg, fg = coal, cyan
			d.fill(image.Rect(x, y, x+ui.DockTabWidth, y+36), bg)
			d.fill(image.Rect(x, y+1, x+ui.DockTabWidth, y+3), cyan)
		}
		d.symbol(s, x+20, y+19, fg)
		d.label(x+35, y+10, 83, []string{"Console", "Selection", "Assets"}[i], 13, fg, bg, active)
	}
	caption := fmt.Sprintf("Revision %d", p.Revision)
	if p.Browsing {
		caption = p.AssetStatus
	}
	d.label(3*ui.DockTabWidth+18, y+10, p.Width-396, trimEditor(caption, max(4, (p.Width-396)/8)), 13, typeQuiet, steel, false)
	if p.Browsing {
		return
	}
	body := p.Status
	if p.Dock.SelectionTab {
		body = fmt.Sprintf("%d selected    /    %s    /    %s    /    %s", p.SelectionCount, p.Name, p.ID, p.Document)
	}
	d.symbol(console, 22, y+61, orange)
	d.label(42, y+51, p.Width-60, trimEditor(body, max(8, (p.Width-60)/8)), 14, typeBright, coal, false)
}

func (d chrome) inspector(p ui.Editor, c ui.EditorControls) {
	_, r, b := p.Dock.Sizes(p.Width, p.Height)
	x, end := p.Width-r, p.Height-b
	d.RGBA = d.SubImage(image.Rect(x, ui.EditorTop, p.Width, end)).(*image.RGBA)
	d.fill(d.Rect, rail)
	d.heading(x, r, sliders, "Inspector")
	if a := c.Fields; !a.Empty() {
		d.mount(a, raised, 0x536c80, edge)
		d.label(a.Min.X+8, a.Min.Y+7, 42, "Fields", 13, typeBright, raised, true)
		if a.Dx() >= 90 {
			d.label(a.Min.X+54, a.Min.Y+8, 40, "Ctrl+I", 11, typeQuiet, raised, false)
		}
	}
	s, tint := typeIcon(p.ActiveIcon)
	d.mount(image.Rect(x+16, 119, x+53, 156), steel, bevel, edge)
	d.symbol(s, x+34, 137, tint)
	d.label(x+64, 113, r-74, trimEditor(p.Name, max(6, (r-78)/10)), 17, typeBright, rail, true)
	id := p.ID
	if p.SelectionCount > 1 {
		id = fmt.Sprintf("%d selected", p.SelectionCount)
	}
	d.label(x+64, 137, r-76, id, 12, typeQuiet, rail, false)
	d.line(x+16, 163, r-32, bevel)
	title := strings.ReplaceAll(p.TransformLabel, "    /    ", "  /  ")
	if p.InspectorFirst >= 3 {
		title = "LIGHT   /   linear RGB"
	}
	d.label(x+16, 171, r-72, title, 12, typeQuiet, rail, true)
	if p.HasLight && !p.LightMixed[2] && !p.LightMixed[3] && !p.LightMixed[4] {
		v := p.LightRGB
		d.mount(image.Rect(p.Width-51, 172, p.Width-17, 187), uint32(v[0])<<16|uint32(v[1])<<8|uint32(v[2]), edge, bevel)
	}
	rows := 3
	if p.HasLight {
		rows = ui.LightRows
	}
	for index := p.InspectorFirst; index < rows; index++ {
		y := ui.NumberTop + (index-p.InspectorFirst)*ui.NumberStride
		if y+ui.EditorRow > end-4 {
			break
		}
		line := image.Rect(x+16, y, p.Width-16, y+ui.EditorRow)
		if index == ui.LightTypeRow {
			for j, name := range []string{"Point", "Spot"} {
				cell := image.Rect(line.Min.X+j*line.Dx()/2, y, line.Min.X+(j+1)*line.Dx()/2-1, line.Max.Y)
				bg, fg := uint32(steel), uint32(typeQuiet)
				if !p.LightTypeMixed && (j == 1) == p.LightSpot {
					bg, fg = selected, cyan
				}
				d.mount(cell, bg, bevel, edge)
				d.label(cell.Min.X+11, y+7, cell.Dx()-16, name, 13, fg, bg, true)
			}
			continue
		}
		var name, value string
		var active, mixed bool
		fg := uint32(typeQuiet)
		if index < 3 {
			name = string("XYZ"[index])
			value = fmt.Sprintf("%+.3f", p.XYZ[index])
			fg = [3]uint32{0xff8578, 0x74e6a1, 0x82bcff}[index]
			mixed = p.Mixed[index]
			active = index == p.Axis && p.LightFocus == 0
		} else if index == ui.LightShadowsRow {
			name = "Shadows"
			mixed = p.LightShadowsMixed
			value = "Off"
			if p.LightShadows {
				value = "On"
				fg = cyan
			}
		} else {
			k := index - 3
			if index >= ui.LightInnerRow {
				k = index - ui.LightInnerRow + 5
			}
			name = []string{"Range (m)", "Intensity", "Red", "Green", "Blue", "Inner (rad)", "Outer (rad)"}[k]
			value = fmt.Sprintf("%.3f", p.Light[k])
			mixed = p.LightMixed[k]
			active = p.LightFocus == k+1
		}
		if mixed {
			value = "Mixed"
		}
		if active && p.NumberFocus {
			value = p.NumberText + "|"
		}
		lip, foot := uint32(edge), uint32(raised)
		if active {
			foot = cyan
		}
		if active && p.NumberFocus {
			lip = cyan
		}
		d.mount(line, coal, lip, foot)
		cut := line.Min.X + 34
		if index >= 3 {
			cut = line.Min.X + min(102, line.Dx()/2)
		}
		d.fill(image.Rect(line.Min.X+1, y+1, cut, line.Max.Y-1), steel)
		d.label(line.Min.X+11, y+7, cut-line.Min.X-13, name, 13, fg, steel, true)
		d.label(cut+13, y+6, line.Max.X-cut-25, trimEditor(value, max(4, (line.Max.X-cut-28)/9)), 14, typeBright, coal, false)
		if index != ui.LightShadowsRow {
			for j := range 3 {
				d.line(line.Max.X-13, y+12+4*j, 4, bevel)
			}
		}
	}
	if p.HasLight {
		y := ui.NumberTop + (rows-p.InspectorFirst)*ui.NumberStride
		d.label(x+16, y, r-24, "Ctrl+R   Reset light", 13, typeQuiet, rail, false)
		d.label(x+16, y+25, r-24, "Ctrl+Shift+L   Remove light", 13, typeQuiet, rail, false)
		if p.InspectorLimit() > 0 {
			d.fill(image.Rect(p.Width-6, ui.NumberTop, p.Width-3, end-5), coal)
			step := (end - 5 - ui.NumberTop) / ui.LightRows
			y := ui.NumberTop + step*p.InspectorFirst
			d.fill(image.Rect(p.Width-6, y, p.Width-3, y+step*(ui.LightRows-p.InspectorLimit())), cyan)
		}
		return
	}
	if a := c.Light; !a.Empty() {
		d.mount(a, steel, bevel, edge)
		d.symbol(plus, a.Min.X+19, a.Min.Y+17, orange)
		d.label(a.Min.X+39, a.Min.Y+8, a.Dx()-94, "Add light", 13, typeBright, steel, true)
		d.label(a.Max.X-51, a.Min.Y+9, 48, "Ctrl+L", 12, typeQuiet, steel, false)
	}
	if c.Tools[0].Empty() {
		return
	}
	y := c.Tools[0].Min.Y
	d.line(x+16, y-34, r-32, bevel)
	d.label(x+16, y-25, r-30, p.Tool, 13, typeBright, rail, true)
	for i, rect := range c.Tools {
		bg, fg := uint32(steel), uint32(typeQuiet)
		if i == p.ToolIndex {
			bg, fg = selected, cyan
		}
		d.mount(rect, bg, bevel, edge)
		d.symbol([4]symbol{cursor, move, turn, resize}[i], rect.Min.X+15, y+17, fg)
		d.label(rect.Max.X-20, y+9, 17, string("QWER"[i]), 12, fg, bg, true)
	}
	y += 56
	for _, hint := range [][2]string{{"Drag value", "Adjust"}, {"X", "Change space"}, {"Ctrl", "Snap"}, {"Shift + drag", "Box select"}, {"Middle drag", "Orbit"}, {"Wheel", "Zoom"}, {"Right + WASD", "Fly"}, {"Q / E", "Lift"}} {
		if y+20 > end-6 {
			break
		}
		d.label(x+16, y, 90, hint[0], 12, typeQuiet, rail, false)
		d.label(x+113, y, r-116, hint[1], 12, typeBright, rail, false)
		y += 26
	}
}

func (d chrome) outline(b image.Rectangle, c uint32) {
	d.line(b.Min.X, b.Min.Y, b.Dx(), c)
	d.line(b.Min.X, b.Max.Y-1, b.Dx(), c)
	d.fill(image.Rect(b.Min.X, b.Min.Y+1, b.Min.X+1, b.Max.Y-1), c)
	d.fill(image.Rect(b.Max.X-1, b.Min.Y+1, b.Max.X, b.Max.Y-1), c)
}

// Paint only the visible rings of the offset shadow. Do not blur or
// read back the 3D texture under a menu.
func (d chrome) shadow(b image.Rectangle) {
	for i := 1; i <= 18; i++ {
		r := b.Inset(-i).Add(image.Pt(0, 5))
		c := image.NewUniform(color.NRGBA{R: 2, G: 6, B: 10, A: uint8((19 - i) * (19 - i) * 110 / 324)})
		for _, strip := range []image.Rectangle{
			image.Rect(r.Min.X, r.Min.Y, r.Max.X, r.Min.Y+1),
			image.Rect(r.Min.X, r.Max.Y-1, r.Max.X, r.Max.Y),
			image.Rect(r.Min.X, r.Min.Y+1, r.Min.X+1, r.Max.Y-1),
			image.Rect(r.Max.X-1, r.Min.Y+1, r.Max.X, r.Max.Y-1),
		} {
			draw.Draw(d.RGBA, strip, c, image.Point{}, draw.Over)
		}
	}
}

// Average channels independently, without carrying between colour lanes.
func mixRGB(a, b uint32) uint32 { return a&b + ((a^b)&0xfefefe)>>1 }
