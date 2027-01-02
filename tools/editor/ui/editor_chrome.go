package ui

import (
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"math"
	"sort"
	"strconv"
	"strings"
	"sync"

	"github.com/trogonengine/trogon/foundation/core/contracts/ui"
	"github.com/trogonengine/trogon/presentation/text/shape"
	"github.com/trogonengine/trogon/presentation/ui/style"
	"github.com/trogonengine/trogon/presentation/ui/style/studio"
)

// The docks share the existing pixel grid with the viewport. Keep their
// inner bevels and all hit targets entirely on the UI side of each split.
const (
	coal       = studio.Coal
	rail       = studio.Rail
	steel      = studio.Steel
	raised     = studio.Raised
	bevel      = studio.Bevel
	edge       = studio.Edge
	typeBright = studio.Bright
	typeSoft   = studio.Soft
	typeQuiet  = studio.Quiet
	cyan       = studio.Jade
	selected   = studio.Selected
	orange     = studio.Orange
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

// Flat rounded control with a one-pixel border. The lip is the border
// colour unless it is the dark edge, in which case the foot is used, so a
// recessed field reads by its outline and an active one by its accent.
func (d chrome) mount(b image.Rectangle, bg, lip, foot uint32) {
	if b.Dx() < 6 || b.Dy() < 5 {
		return
	}
	border := lip
	if lip == edge {
		border = foot
	}
	look := studio.Default().Button(false, 0)
	look.Fill = style.Solid(style.RGB(bg))
	look.Border.Color = style.RGB(border)
	// Recessed fields and dock dividers stay flush with their panel.
	look.Shadow = style.Shadow{}
	d.paintControl(b, look)
}

// The Studio palette only uses built-in brushes. Game material names never
// pass through this path. Clip to the editor surface at narrow dock sizes.
func (d chrome) paintControl(b image.Rectangle, look style.Style) {
	if err := style.Draw(d.RGBA, b, d.Bounds(), look, nil); err != nil {
		// Keep commands legible if a future theme references an unavailable material.
		d.fill(b, packed(look.Fill.Top))
	}
}

func packed(c color.NRGBA) uint32 {
	return uint32(c.R)<<16 | uint32(c.G)<<8 | uint32(c.B)
}

// round fills b with rounded corners of radius r. Corner pixels are
// blended by coverage, so the shape also sits cleanly over the
// transparent viewport.
func (d chrome) round(b image.Rectangle, r int, c uint32) {
	if b.Empty() {
		return
	}
	if r <= 0 {
		d.fill(b, c)
		return
	}
	d.fill(image.Rect(b.Min.X+r, b.Min.Y, b.Max.X-r, b.Max.Y), c)
	d.fill(image.Rect(b.Min.X, b.Min.Y+r, b.Min.X+r, b.Max.Y-r), c)
	d.fill(image.Rect(b.Max.X-r, b.Min.Y+r, b.Max.X, b.Max.Y-r), c)
	rf := float64(r)
	for j := range r {
		for i := range r {
			// Distance from the pixel centre to the corner circle centre.
			dx, dy := rf-float64(i)-.5, rf-float64(j)-.5
			a := rf + .5 - math.Sqrt(dx*dx+dy*dy)
			if a <= 0 {
				continue
			}
			alpha := uint8(255)
			if a < 1 {
				alpha = uint8(a * 255)
			}
			for _, pt := range [4]image.Point{
				{b.Min.X + i, b.Min.Y + j}, {b.Max.X - 1 - i, b.Min.Y + j},
				{b.Min.X + i, b.Max.Y - 1 - j}, {b.Max.X - 1 - i, b.Max.Y - 1 - j},
			} {
				d.blend(pt, c, alpha)
			}
		}
	}
}

func (d chrome) blend(pt image.Point, c uint32, a uint8) {
	if !pt.In(d.Rect) {
		return
	}
	if a == 255 {
		d.SetRGBA(pt.X, pt.Y, color.RGBA{R: uint8(c >> 16), G: uint8(c >> 8), B: uint8(c), A: 255})
		return
	}
	src := color.NRGBA{R: uint8(c >> 16), G: uint8(c >> 8), B: uint8(c), A: a}
	draw.Draw(d.RGBA, image.Rectangle{pt, pt.Add(image.Pt(1, 1))}, image.NewUniform(src), image.Point{}, draw.Over)
}

// Labels are shaped once and kept while consecutive frames show them, so
// changing the selection cannot grow the cache. They are drawn last, over
// whatever is behind them.
type labelKey struct {
	txt       string
	sz, width int
	fg, bg    uint32
	bold      bool
}
type labelBatch struct {
	previous, current map[labelKey]*image.RGBA
	places            []labelPlace
}
type labelPlace struct {
	key labelKey
	at  image.Point
}

// label queues one line of text, cut with an ellipsis at width. bg is the
// surface it lies on.
func (d chrome) label(x, y, width int, txt string, sz int, fg, bg uint32, bold bool) {
	if width <= 0 || txt == "" {
		return
	}
	b := &d.painter.labels
	b.places = append(b.places, labelPlace{labelKey{txt, sz, width, fg, bg, bold}, image.Pt(x, y)})
}

func (d chrome) flushLabels() {
	b := &d.painter.labels
	if b.current == nil {
		b.current = make(map[labelKey]*image.RGBA, 64)
	}
	for _, p := range b.places {
		img := b.current[p.key]
		if img == nil {
			if img = b.previous[p.key]; img == nil {
				img = textImage(p.key)
			}
			b.current[p.key] = img
		}
		draw.Draw(d.RGBA, img.Rect.Add(p.at), img, image.Point{}, draw.Over)
	}
	clear(b.places)
	b.places = b.places[:0]
	clear(b.previous)
	b.previous, b.current = b.current, b.previous
}

// textImage draws a label on a transparent cell, its line box at the top.
func textImage(k labelKey) *image.RGBA {
	txt := fitText(k.txt, k.sz, k.width, k.bold)
	line := labelShaper.Layout(txt, float64(k.sz), k.bold).(*shape.Line)
	ascent, _, _, _ := line.Box()
	w := min(k.width, int(math.Ceil(line.Width()))+1)
	return line.Render(max(1, w), k.sz+6, 0, math.Round(ascent), solid(k.fg).At(0, 0))
}

// fitText shortens txt with an ellipsis until it is at most width wide.
func fitText(txt string, sz, width int, bold bool) string {
	if textWidth(txt, sz, bold) <= width {
		return txt
	}
	r := []rune(txt)
	n := sort.Search(len(r), func(n int) bool { return textWidth(string(r[:n+1])+"…", sz, bold) > width })
	return strings.TrimRight(string(r[:n]), " ") + "…"
}

func (d chrome) symbol(s symbol, x, y int, c uint32) { d.painter.icon(d.RGBA, s, x, y, c) }

// textWidths keeps measured labels. Frames repeat nearly all of them.
var (
	labelShaper shape.Shaper
	textWidths  struct {
		sync.Mutex
		px map[labelKey]int
	}
)

// textWidth is a label's advance in pixels, rounded up.
func textWidth(txt string, sz int, bold bool) int {
	k := labelKey{txt: txt, sz: sz, bold: bold}
	textWidths.Lock()
	defer textWidths.Unlock()
	w, ok := textWidths.px[k]
	if !ok {
		if len(textWidths.px) > 4096 || textWidths.px == nil {
			textWidths.px = map[labelKey]int{}
		}
		w = int(math.Ceil(labelShaper.Layout(txt, float64(sz), bold).Width()))
		textWidths.px[k] = w
	}
	return w
}

func keyWidth(key string) int { return textWidth(key, 11, false) + 16 }

// keycap draws a shortcut chip ending at right and returns its left edge.
func (d chrome) keycap(right, y int, key string, bg uint32) int {
	w := keyWidth(key)
	box := image.Rect(right-w, y, right, y+22)
	d.mount(box, mixRGB(bg, coal), bevel, bevel)
	d.label(box.Min.X+7, y+3, w-8, key, 11, typeQuiet, mixRGB(bg, coal), false)
	return box.Min.X
}

// button paints a Studio action with an optional shortcut chip.
func (d chrome) button(b image.Rectangle, txt, key string, primary bool) {
	look := studio.Default().Button(primary, 0)
	d.paintControl(b, look)
	bg, fg := packed(look.Fill.Top), packed(look.Text.Color)
	sz := int(look.Text.Size)
	tw := textWidth(txt, sz, look.Text.Bold)
	right := b.Max.X - 6
	x, icon := b.Min.X+look.Padding.X, true
	if key != "" {
		// Keep the shortcut visible in a narrow dock by dropping the plus.
		spare := b.Dx() - tw - keyWidth(key) - 22
		if spare >= 0 {
			right = d.keycap(right, b.Min.Y+(b.Dy()-22)/2, key, bg) - 6
			icon = spare >= 17
		}
	} else {
		x = b.Min.X + max(6, (b.Dx()-tw-22)/2)
	}
	cy := b.Min.Y + b.Dy()/2
	plusColor := uint32(orange)
	if primary {
		plusColor = coal
	}
	if icon {
		d.symbol(plus, x+7, cy, plusColor)
		x += 17
	}
	d.label(x, cy-9, right-x, txt, sz, fg, bg, look.Text.Bold)
}

func (d chrome) top(p ui.Editor, c ui.EditorControls) {
	d.fill(image.Rect(0, 0, p.Width, ui.EditorTop), rail)
	d.line(0, ui.EditorTop-1, p.Width, bevel)
	d.symbol(logo, 25, 27, 0)
	d.label(42, 17, 62, "Trogon", 15, typeBright, rail, true)
	mission := p.Lab != nil && p.Lab.Mission != nil
	for i, g := range p.Menu.Groups {
		if mission && ui.MenuStart+(i+1)*ui.MenuTab > p.MissionControls().Goal.Min.X {
			break
		}
		x := ui.MenuStart + i*ui.MenuTab
		bg, fg := uint32(rail), uint32(typeSoft)
		if p.Menu.Title == g {
			bg, fg = raised, typeBright
			d.mount(image.Rect(x+2, 11, x+ui.MenuTab-2, 43), bg, bg, bg)
		}
		d.label(x+max(8, (ui.MenuTab-textWidth(g, 14, false))/2), 17, ui.MenuTab-12, g, 14, fg, bg, false)
	}
	if b := c.Playtests; !b.Empty() {
		d.mount(b, selected, cyan, bevel)
		label, key := "Agents", "Ctrl+K"
		if mission {
			label, key = "Playtests", "Ctrl+G"
		}
		d.label(b.Min.X+10, 17, min(68, b.Dx()-12), label, 14, cyan, selected, true)
		if b.Dx() > 120 {
			d.keycap(b.Max.X-5, 16, key, selected)
		}
	}
	if b := c.Palette; !b.Empty() && !mission {
		d.mount(b, coal, bevel, bevel)
		d.symbol(search, b.Min.X+19, 27, typeQuiet)
		if b.Dx() > 48 {
			text := "Commands"
			if b.Dx() >= 300 {
				text = "Search commands…"
			}
			d.label(b.Min.X+36, 18, b.Dx()-130, text, 13, typeQuiet, coal, false)
			d.label(b.Max.X-88, 19, 82, "Ctrl+Shift+P", 11, typeQuiet, coal, false)
		}
	}
	for i, b := range [2]image.Rectangle{c.Undo, c.Redo} {
		if !b.Empty() {
			d.mount(b, rail, rail, rail)
			d.symbol([2]symbol{undo, redo}[i], b.Min.X+b.Dx()/2, b.Min.Y+b.Dy()/2, typeSoft)
		}
	}
	if !c.Redo.Empty() {
		d.fill(image.Rect(c.Redo.Max.X+8, 16, c.Redo.Max.X+9, 38), bevel)
	}
	d.viewBars(p, c)
	if b := c.Play; !b.Empty() {
		d.paintControl(b, studio.Default().Button(true, 0))
		d.symbol(play, b.Min.X+20, 27, coal)
		d.label(b.Min.X+36, 17, 36, "Play", 14, coal, orange, true)
		d.label(b.Min.X+75, 18, 22, "F5", 12, studio.OnOrange, orange, true)
	}
}

// viewBars paints the document tab strip and the viewport toolbar
// between the top bar and the scene, then the view pill inside it.
func (d chrome) viewBars(p ui.Editor, c ui.EditorControls) {
	l, r, _ := p.Dock.Sizes(p.Width, p.Height)
	x0, x1 := l, p.Width-r
	d.fill(image.Rect(x0, ui.EditorTop, x1, ui.EditorTop+ui.ViewTabs), coal)
	d.fill(image.Rect(x0, ui.EditorTop+ui.ViewTabs, x1, ui.ViewTop), rail)
	d.line(x0, ui.EditorTop+ui.ViewTabs-1, x1-x0, bevel)
	d.line(x0, ui.ViewTop-1, x1-x0, bevel)
	if t := c.Tab; !t.Empty() {
		w := min(t.Dx(), 64+textWidth(p.Document, 13, true))
		t.Max.X = t.Min.X + w
		d.mount(image.Rect(t.Min.X, t.Min.Y, t.Max.X, t.Max.Y+6), rail, bevel, bevel)
		d.fill(image.Rect(t.Min.X+1, t.Max.Y-1, t.Max.X-1, t.Max.Y+6), rail)
		d.fill(image.Rect(t.Min.X+6, t.Min.Y, t.Max.X-6, t.Min.Y+2), orange)
		d.symbol(sheet, t.Min.X+17, t.Min.Y+15, cyan)
		d.label(t.Min.X+30, t.Min.Y+5, t.Dx()-52, p.Document, 13, typeBright, rail, true)
		if p.Dirty {
			d.round(image.Rect(t.Max.X-17, t.Min.Y+12, t.Max.X-10, t.Min.Y+19), 3, orange)
		}
	}
	if !c.Tools[0].Empty() {
		g := image.Rect(c.Tools[0].Min.X-3, c.Tools[0].Min.Y-3, c.Tools[3].Max.X+3, c.Tools[0].Max.Y+3)
		d.mount(g, coal, bevel, bevel)
		for i, b := range c.Tools {
			fg := uint32(typeSoft)
			if i == p.ToolIndex {
				d.mount(b, selected, mixRGB(cyan, selected), mixRGB(cyan, selected))
				fg = cyan
			}
			d.symbol([4]symbol{cursor, move, turn, resize}[i], b.Min.X+b.Dx()/2, b.Min.Y+b.Dy()/2, fg)
		}
	}
	chip := func(b image.Rectangle, icon symbol, txt, key string, fg uint32) {
		d.mount(b, rail, bevel, bevel)
		d.symbol(icon, b.Min.X+16, b.Min.Y+b.Dy()/2, fg)
		right := b.Max.X - 6
		if key != "" {
			right = d.keycap(right, b.Min.Y+3, key, rail) - 4
		}
		d.label(b.Min.X+30, b.Min.Y+5, right-b.Min.X-30, txt, 13, fg, rail, false)
	}
	if b := c.Space; !b.Empty() {
		space := "World"
		if strings.Contains(p.Tool, "Local") {
			space = "Local"
		}
		chip(b, globe, space, "X", typeBright)
	}
	if b := c.Snap; !b.Empty() {
		chip(b, gridSnap, "Snap 0.25 m · 15°", "Ctrl", typeQuiet)
	}
	if b := c.Frame; !b.Empty() {
		chip(b, shortcut, "Frame", "F", typeBright)
	}
	if b := c.Info; !b.Empty() {
		parts := []string{"Perspective", "Lit", "Grid 1 m"}
		w := 16
		for i, s := range parts {
			w += textWidth(s, 12, false) + 6
			if i > 0 {
				w += 14
			}
		}
		b.Max.X = min(b.Max.X, b.Min.X+w)
		d.mount(b, rail, bevel, bevel)
		x := b.Min.X + 10
		for i, s := range parts {
			if i > 0 {
				d.round(image.Rect(x+3, b.Min.Y+12, x+7, b.Min.Y+16), 2, typeQuiet)
				x += 14
			}
			tw := textWidth(s, 12, false) + 6
			d.label(x, b.Min.Y+5, min(tw, b.Max.X-4-x), s, 12, typeSoft, rail, false)
			x += tw
		}
	}
}

// center draws a label centred on mid, clipped to the span [lo, hi).
func (d chrome) center(mid, lo, hi, y int, txt string, sz int, fg, bg uint32, bold bool) {
	w := textWidth(txt, sz, bold)
	x := max(lo, mid-w/2)
	d.label(x, y, min(w+2, hi-x), txt, sz, fg, bg, bold)
}

func (d chrome) headingBar(x, w int) {
	d.fill(image.Rect(x, ui.EditorTop, x+w, ui.EditorFirst), rail)
	d.line(x, ui.EditorFirst-1, w, bevel)
}

// section draws a collapsible-style heading: a chevron and a bold title.
func (d chrome) section(x, y, w int, title string) {
	d.symbol(chevron, x+8, y+10, typeQuiet)
	d.label(x+22, y, w-22, title, 13, typeBright, rail, true)
}

func (d chrome) tree(p ui.Editor, c ui.EditorControls) {
	l, _, b := p.Dock.Sizes(p.Width, p.Height)
	d.fill(image.Rect(0, ui.EditorTop, l, p.Height-b), rail)
	d.headingBar(0, l)
	x, size := 14, 14
	if l >= 216 {
		d.symbol(stack, 24, 81, typeQuiet)
		x, size = 42, 15
	}
	right := l - 12
	if !c.AddBlock.Empty() {
		right = c.AddBlock.Min.X - 8
	}
	d.label(x, 62, right-x, "Hierarchy", size, typeBright, rail, true)
	n := max(p.RowCount, len(p.Rows))
	count := fmt.Sprintf("%d items", n)
	if n == 1 {
		count = "1 item"
	}
	if p.Filter != "" {
		count = fmt.Sprintf("%d matching", n)
	}
	d.label(x, 83, right-x, count, 11, typeQuiet, rail, false)
	if a := c.AddBlock; !a.Empty() {
		d.paintControl(a, studio.Default().Button(true, 0))
		if a.Dx() >= 56 {
			d.symbol(plus, a.Min.X+16, 81, coal)
			d.label(a.Min.X+28, 72, a.Dx()-30, "Add", 13, coal, orange, true)
		} else {
			d.symbol(plus, a.Min.X+a.Dx()/2, 81, coal)
		}
	}
	if a := c.Rooms; !a.Empty() {
		bg, fg := uint32(rail), uint32(typeQuiet)
		if p.LevelView {
			bg, fg = selected, cyan
		}
		d.mount(a, bg, bevel, bevel)
		d.symbol(branch, a.Min.X+a.Dx()/2, 81, fg)
	}
	if f := c.Filter; !f.Empty() {
		d.fill(image.Rect(0, ui.EditorFirst, l, ui.HierarchyFirst), rail)
		d.line(0, ui.HierarchyFirst-1, l, bevel)
		border := uint32(bevel)
		if p.FilterFocus {
			border = cyan
		}
		d.mount(f, coal, border, border)
		d.symbol(search, f.Max.X-14, f.Min.Y+f.Dy()/2, typeQuiet)
		text, fg := p.Filter, uint32(typeBright)
		if text == "" && !p.FilterFocus {
			text, fg = "Filter entities…", typeQuiet
		}
		if p.FilterFocus {
			text += "|"
		}
		room := f.Dx() - 38
		if runes := []rune(text); len(runes) > room/7 {
			text = "…" + string(runes[len(runes)-max(1, room/7-1):])
		}
		d.label(f.Min.X+10, f.Min.Y+5, room, text, 13, fg, coal, false)
		if p.Filter != "" && n == 0 && p.Height-ui.HierarchyFirst > 80 {
			d.center(l/2, 8, l-8, ui.HierarchyFirst+24, "No entities match", 13, typeQuiet, rail, false)
		}
	}
	if card := c.EmptyCard; !card.Empty() {
		d.mount(card, steel, bevel, bevel)
		mid := (card.Min.X + card.Max.X) / 2
		icon := image.Rect(mid-22, card.Min.Y+20, mid+22, card.Min.Y+64)
		d.mount(icon, rail, bevel, bevel)
		d.symbol(cube, mid, icon.Min.Y+22, typeSoft)
		d.round(image.Rect(icon.Max.X-6, icon.Min.Y-3, icon.Max.X+3, icon.Min.Y+6), 4, orange)
		d.round(image.Rect(icon.Min.X-4, icon.Max.Y-5, icon.Min.X+4, icon.Max.Y+3), 4, cyan)
		lo, hi := card.Min.X+4, card.Max.X-4
		d.center(mid, lo, hi, card.Min.Y+76, "Hierarchy is empty", 14, typeBright, steel, true)
		for i, line := range []string{"Add a block, or drag a", "mesh in from Assets."} {
			d.center(mid, lo, hi, card.Min.Y+101+i*18, line, 12, typeQuiet, steel, false)
		}
		if b := c.EmptyBlock; !b.Empty() {
			d.button(b, "Block", "", true)
		}
		if b := c.EmptyAssets; !b.Empty() {
			d.mount(b, rail, bevel, bevel)
			w := textWidth("Assets", 13, true) + 24
			x := b.Min.X + max(6, (b.Dx()-w)/2)
			d.symbol(folder, x+8, b.Min.Y+16, typeQuiet)
			d.label(x+22, b.Min.Y+7, b.Max.X-x-24, "Assets", 13, typeBright, rail, true)
		}
	}
}
func (d chrome) footer(p ui.Editor) {
	_, _, b := p.Dock.Sizes(p.Width, p.Height)
	y := p.Height - b
	d.fill(image.Rect(0, y, p.Width, p.Height), coal)
	d.fill(image.Rect(0, y, p.Width, y+36), rail)
	d.line(0, y+35, p.Width, bevel)
	for i, s := range []symbol{console, shortcut, folder} {
		idx := i
		if i < 2 && p.Dock.SelectionFirst {
			idx = 1 - i
		}
		x := idx * ui.DockTabWidth
		active := p.Browsing && i == 2 || !p.Browsing && (i == 1 && p.Dock.SelectionTab || i == 0 && !p.Dock.SelectionTab)
		fg := uint32(typeQuiet)
		if active {
			fg = typeBright
			d.fill(image.Rect(x+10, y+33, x+ui.DockTabWidth-10, y+35), orange)
		}
		d.symbol(s, x+22, y+18, fg)
		d.label(x+36, y+9, 80, []string{"Console", "Selection", "Assets"}[i], 13, fg, rail, active)
	}
	caption := fmt.Sprintf("Revision %d", p.Revision)
	if p.Browsing {
		caption = p.AssetStatus
	}
	d.label(3*ui.DockTabWidth+18, y+9, p.Width-396, caption, 13, typeQuiet, rail, false)
	if p.Browsing {
		return
	}
	status := b >= 84
	bodyY := y + 36 + (b-36-20)/2
	if status {
		bodyY = y + 36 + (b-36-24-20)/2
	}
	body := p.Status
	if p.Dock.SelectionTab {
		if p.Empty {
			body = "No selection"
		} else {
			body = fmt.Sprintf("%d selected    /    %s    /    %s    /    %s", p.SelectionCount, p.Name, p.ID, p.Document)
		}
	}
	d.symbol(console, 22, bodyY+10, orange)
	d.label(42, bodyY, p.Width-60, body, 14, typeBright, coal, false)
	if !status {
		return
	}
	sy := p.Height - 24
	d.fill(image.Rect(0, sy, p.Width, p.Height), rail)
	d.line(0, sy, p.Width, bevel)
	state, dot := "Ready", uint32(studio.Good)
	if p.Playing {
		state, dot = "Playing", orange
	}
	d.round(image.Rect(14, sy+8, 22, sy+16), 4, dot)
	d.label(30, sy+3, 80, state, 12, typeQuiet, rail, false)
	right := p.Width - 14
	entities := fmt.Sprintf("Entities %d", max(p.RowCount, len(p.Rows)))
	if p.Empty {
		entities = "Entities 0"
	}
	for i, item := range []string{fmt.Sprintf("Revision %d", p.Revision), entities, p.Tool} {
		item = strings.Join(strings.Fields(item), " ")
		if item == "" {
			continue
		}
		w := textWidth(item, 12, false) + 8
		if right-w < 140 {
			break
		}
		if i > 0 {
			d.fill(image.Rect(right+7, sy+7, right+8, sy+18), bevel)
		}
		d.label(right-w, sy+3, w, item, 12, typeQuiet, rail, false)
		right -= w + 14
	}
}

func (d chrome) inspector(p ui.Editor, c ui.EditorControls) {
	_, r, b := p.Dock.Sizes(p.Width, p.Height)
	x, end := p.Width-r, p.Height-b
	d.RGBA = d.SubImage(image.Rect(x, ui.EditorTop, p.Width, end)).(*image.RGBA)
	d.fill(d.Rect, rail)
	d.headingBar(x, r)
	d.symbol(sliders, x+24, 81, typeQuiet)
	d.label(x+42, 71, 90, "Inspector", 15, typeBright, rail, true)
	if p.Empty {
		box := image.Rect(x+16, 122, x+58, 164)
		d.mount(box, steel, bevel, bevel)
		d.symbol(cube, x+37, 143, typeQuiet)
		d.label(x+70, 121, r-84, "Empty scene", 16, typeBright, rail, true)
		chip := image.Rect(x+70, 145, x+70+textWidth("Scene root", 11, false)+18, 165)
		d.mount(chip, steel, bevel, bevel)
		d.label(chip.Min.X+9, 147, chip.Dx()-10, "Scene root", 11, typeQuiet, steel, false)
		d.line(x, 180, r, bevel)
		if c.FirstBlock.Empty() {
			return
		}
		if c.FirstBlock.Min.Y >= 300 {
			d.section(x+12, 196, r-24, "Scene")
			for i, row := range [][2]string{{"Document", p.Document}, {"Entities", "0"}, {"Revision", fmt.Sprint(p.Revision)}} {
				y := 228 + i*38
				d.label(x+16, y+6, 80, row[0], 13, typeQuiet, rail, false)
				field := image.Rect(x+100, y, p.Width-16, y+30)
				d.mount(field, coal, bevel, bevel)
				d.label(field.Min.X+10, y+5, field.Dx()-14, row[1], 13, typeBright, coal, false)
			}
			d.line(x, c.FirstBlock.Min.Y-14, r, bevel)
		}
		d.button(c.FirstBlock, "Add block", "Ctrl+Shift+N", false)
		return
	}
	if a := c.Fields; !a.Empty() {
		d.mount(a, steel, bevel, bevel)
		d.label(a.Min.X+9, a.Min.Y+7, 42, "Fields", 13, typeBright, steel, true)
		if a.Dx() >= 90 {
			d.label(a.Min.X+54, a.Min.Y+8, 40, "Ctrl+I", 11, typeQuiet, steel, false)
		}
	}
	s, tint := typeIcon(p.ActiveIcon)
	d.mount(image.Rect(x+16, 118, x+56, 158), steel, bevel, bevel)
	d.symbol(s, x+36, 138, tint)
	d.label(x+64, 113, r-74, p.Name, 17, typeBright, rail, true)
	id := p.ID
	if p.SelectionCount > 1 {
		id = fmt.Sprintf("%d selected", p.SelectionCount)
	}
	d.label(x+64, 137, r-76, id, 12, typeQuiet, rail, false)
	d.line(x, 164, r, bevel)
	title := "Transform  /  local"
	if p.InspectorFirst >= 3 {
		title = "LIGHT   /   linear RGB"
	}
	d.symbol(chevron, x+20, 180, typeQuiet)
	d.label(x+34, 171, r-90, title, 12, typeBright, rail, true)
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
		if index < 3 {
			d.transformRow(p, index, index-p.InspectorFirst, r)
			continue
		}
		if index == ui.LightTypeRow {
			for j, name := range []string{"Point", "Spot"} {
				cell := image.Rect(line.Min.X+j*line.Dx()/2, y, line.Min.X+(j+1)*line.Dx()/2-1, line.Max.Y)
				bg, fg := uint32(steel), uint32(typeQuiet)
				if !p.LightTypeMixed && (j == 1) == p.LightSpot {
					bg, fg = selected, cyan
				}
				d.mount(cell, bg, bevel, bevel)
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
			fg = [3]uint32{studio.AxisX, studio.AxisY, studio.AxisZ}[index]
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
		border := uint32(bevel)
		if active {
			border = mixRGB(cyan, bevel)
		}
		if active && p.NumberFocus {
			border = cyan
		}
		d.mount(line, coal, border, border)
		cut := line.Min.X + 34
		if index >= 3 {
			cut = line.Min.X + min(102, line.Dx()/2)
		}
		d.fill(image.Rect(cut, y+7, cut+1, line.Max.Y-7), bevel)
		d.label(line.Min.X+11, y+7, cut-line.Min.X-13, name, 13, fg, coal, true)
		d.label(cut+12, y+6, line.Max.X-cut-25, value, 14, typeBright, coal, false)
		if index != ui.LightShadowsRow {
			for j := range 3 {
				d.line(line.Max.X-13, y+12+4*j, 4, bevel)
			}
		}
	}
	if p.HasLight {
		y := ui.NumberTop + (rows-p.InspectorFirst)*ui.NumberStride
		for i, hint := range [][2]string{{"Ctrl+R", "Reset light"}, {"Ctrl+Shift+L", "Remove light"}} {
			if y+i*28+22 > end-6 {
				break
			}
			d.keycap(x+16+keyWidth(hint[0]), y+i*28, hint[0], rail)
			d.label(x+24+keyWidth(hint[0]), y+i*28+2, r-40-keyWidth(hint[0]), hint[1], 12, typeQuiet, rail, false)
		}
		if p.InspectorLimit() > 0 {
			d.fill(image.Rect(p.Width-6, ui.NumberTop, p.Width-3, end-5), coal)
			step := (end - 5 - ui.NumberTop) / ui.LightRows
			y := ui.NumberTop + step*p.InspectorFirst
			d.fill(image.Rect(p.Width-6, y, p.Width-3, y+step*(ui.LightRows-p.InspectorLimit())), cyan)
		}
		return
	}
	if a := c.Light; !a.Empty() {
		d.button(a, "Add light", "Ctrl+L", false)
	}
	if c.Light.Empty() {
		return
	}
	y := c.Light.Max.Y + 16
	if y+24 > end-6 {
		return
	}
	d.line(x, y, r, bevel)
	y += 12
	if p.Lab != nil && p.Lab.Mission != nil {
		d.section(x+12, y, r-24, "Proposal guardrails")
		y += 33
		scope := "Selection only"
		if p.Lab.Mission.Attach {
			scope = "Selection + test"
		}
		for _, pair := range [][2]string{{"Edit scope", "One entity"}, {"Approval", "Required"}, {"Model input", scope}, {"Changes", "Undoable"}} {
			if y+26 > end-5 {
				break
			}
			d.label(x+16, y, 87, pair[0], 13, typeQuiet, rail, false)
			d.label(x+107, y, r-117, pair[1], 13, cyan, rail, true)
			y += 28
		}
		if y+62 < end {
			d.line(x, y, r, bevel)
			d.keycap(x+76, y+16, "Ctrl+K", rail)
			d.label(x+90, y+18, r-106, "Focus goal", 13, typeQuiet, rail, false)
			d.keycap(x+76, y+44, "Esc", rail)
			d.label(x+90, y+46, r-106, "Manual editing", 13, typeQuiet, rail, false)
		}
		return
	}
	d.section(x+12, y, r-24, "Shortcuts")
	y += 30
	for _, hint := range [][2]string{{"Drag", "Adjust value"}, {"X", "Change space"}, {"Ctrl", "Snap"}, {"Shift+Drag", "Box select"}, {"Middle", "Orbit"}, {"Wheel", "Zoom"}, {"RMB+WASD", "Fly"}, {"Q / E", "Lift"}} {
		if y+22 > end-6 {
			break
		}
		d.keycap(x+16+keyWidth(hint[0]), y, hint[0], rail)
		d.label(x+112, y+2, r-120, hint[1], 12, typeQuiet, rail, false)
		y += 28
	}
}

// transformRow paints one of the position, rotation and scale rows: a
// label, then an X, Y and Z cell, the edited one with a caret.
func (d chrome) transformRow(p ui.Editor, index, row, r int) {
	y := ui.NumberTop + row*ui.NumberStride
	name := [3]string{"Position", "Rotation", "Scale"}[index]
	d.label(p.Width-r+16, y+7, ui.TransformLabelWidth-6, name, 13, typeQuiet, rail, false)
	tool := max(0, p.ToolIndex-1)
	for col := range 3 {
		cell := ui.TransformCell(p.Width, r, row, col)
		v := p.Transform[index][col]
		value := strings.TrimSuffix(strconv.FormatFloat(float64(v), 'f', 2, 32), ".00")
		if index == 1 {
			value = strings.TrimSuffix(strconv.FormatFloat(float64(v), 'f', 1, 32), ".0") + "°"
		}
		if p.TransformMixed[index][col] {
			value = "—"
		}
		focus := p.NumberFocus && p.LightFocus == 0 && p.NumberRow == index && p.Axis == col
		if focus {
			value = strings.TrimSuffix(p.NumberText, " delta") + "|"
			if strings.HasSuffix(p.NumberText, " delta") {
				value = "Δ" + value
			}
		}
		border := uint32(bevel)
		if index == tool && col == p.Axis && p.LightFocus == 0 {
			border = mixRGB(cyan, bevel)
		}
		if focus {
			border = cyan
		}
		d.mount(cell, coal, border, border)
		fg := [3]uint32{studio.AxisX, studio.AxisY, studio.AxisZ}[col]
		d.label(cell.Min.X+6, y+8, 10, string("XYZ"[col]), 11, fg, coal, true)
		room := cell.Dx() - 19
		if !focus {
			// A digit less tells more than an ellipsis.
			for textWidth(value, 12, false) > room && strings.Contains(value, ".") {
				value = strings.TrimSuffix(value, "°")
				value = strings.TrimSuffix(value[:len(value)-1], ".")
			}
		}
		d.label(cell.Min.X+17, y+7, room, value, 12, typeBright, coal, false)
	}
}

func (d chrome) outline(b image.Rectangle, c uint32) {
	d.line(b.Min.X, b.Min.Y, b.Dx(), c)
	d.line(b.Min.X, b.Max.Y-1, b.Dx(), c)
	d.fill(image.Rect(b.Min.X, b.Min.Y+1, b.Min.X+1, b.Max.Y-1), c)
	d.fill(image.Rect(b.Max.X-1, b.Min.Y+1, b.Max.X, b.Max.Y-1), c)
}

// shadow falls around b, a little below it, following rounded corners.
// Do not blur or read back the 3D texture under a menu.
func (d chrome) shadow(b image.Rectangle) {
	const reach, drop, corner = 20, 5, 10
	at := b.Add(image.Pt(0, drop))
	core := at.Inset(corner)
	if b.Empty() || core.Empty() {
		return
	}
	for y := max(at.Min.Y-reach, d.Rect.Min.Y); y < min(at.Max.Y+reach, d.Rect.Max.Y); y++ {
		dy := float64(max(core.Min.Y-y, 0, y-core.Max.Y+1))
		for x := max(at.Min.X-reach, d.Rect.Min.X); x < min(at.Max.X+reach, d.Rect.Max.X); x++ {
			// What stands on the shadow hides it, but for its corners.
			if x == b.Min.X+corner && y >= b.Min.Y && y < b.Max.Y {
				x = b.Max.X - corner
			}
			dx := float64(max(core.Min.X-x, 0, x-core.Max.X+1))
			fall := 1 - max(0, math.Sqrt(dx*dx+dy*dy)-corner)/reach
			if fall > 0 {
				d.blend(image.Pt(x, y), 0, uint8(110*fall*fall))
			}
		}
	}
}

// Average channels independently, without carrying between colour lanes.
func mixRGB(a, b uint32) uint32 { return a&b + ((a^b)&0xfefefe)>>1 }
