// Package ui renders the game's retained menu surfaces with gogpu/ui.
// Rasterization only runs on changes to the screen packet.
package ui

import (
	"image"
	"image/draw"
	"math"
	"strconv"

	"github.com/trogonengine/trogon/presentation/ui/drawing/primitives"
	"github.com/trogonengine/trogon/presentation/ui/offscreen"
	"github.com/trogonengine/trogon/presentation/ui/widget"

	"github.com/trogonengine/trogon/foundation/core/contracts/ui"
)

// TextWidget.Layout estimates width by rune count. Use the same canvas
// as the eventual draw to measure all the lines in a single pass.
type lineMeasure struct {
	text    string
	size    float32
	bold    bool
	padding int
}

type textMeasure struct {
	*primitives.TextWidget
	sh     ui.TextShaper
	lines  []lineMeasure
	width  int
	items  []ui.Item
	speech *speechBreaks
}

func (m *textMeasure) Draw(_ widget.Context, c widget.Canvas) {
	for _, line := range m.lines {
		if line.text == "" {
			continue
		}
		m.width = max(m.width, line.width(m.sh, c))
	}
	if m.speech != nil {
		m.width = m.speech.layout(m.sh, c, m.items, m.width)
	}
}

func (line lineMeasure) width(sh ui.TextShaper, c widget.Canvas) int {
	var advance float32
	if needsShaping(sh, line.text) {
		advance = float32(sh.Layout(line.text, float64(line.size), line.bold).Width())
	} else if pos, ok := c.(widget.TextCaretPositioner); ok {
		offsets := pos.CaretOffsets(line.text, line.size, line.bold)
		if len(offsets) > 0 {
			advance = offsets[len(offsets)-1]
		}
	}
	if advance <= 0 {
		advance = c.MeasureText(line.text, line.size, line.bold)
	}
	// The advance excludes glyph overhang and pixel grid rounding.
	return line.padding + int(math.Ceil(float64(advance+line.size/2)))
}

func measureWidth(sh ui.TextShaper, minWidth int, lines []lineMeasure) int {
	return (&textMeasure{sh: sh, TextWidget: primitives.Text(" "), lines: lines, width: minWidth}).measure()
}

func (probe *textMeasure) measure() int {
	offscreen.NewRenderer(1, 1).Render(probe)
	// Stay within 94% of the minimum 1280 px canvas. Even widths avoid
	// sampling half pixels when centered on an even-sized surface.
	return min(1200, (probe.width+1)&^1)
}

// Hover, focus and control values can change the paint without changing
// the required width. Measure only when the translated labels change.
func (h *Host) panelWidth(p ui.Panel) int {
	if h.pixels != nil && h.last.Document.Total == 0 && h.last.Title == p.Title && h.last.Subtitle == p.Subtitle && h.last.Count == p.Count {
		same := true
		for i, item := range p.Items[:p.Count] {
			if item.Text != h.last.Items[i].Text || item.Kind != h.last.Items[i].Kind {
				same = false
				break
			}
		}
		if same {
			return h.pixels.Bounds().Dx()
		}
	}

	lines := []lineMeasure{{p.Title, 32, true, 48}, {p.Subtitle, 16, false, 48}}
	for _, item := range p.Items[:p.Count] {
		// Reserve the wider control states so a click cannot move a row.
		text := item.Text
		switch item.Kind {
		case ui.RichText:
			continue
		case ui.Slider:
			text += "    888%"
		case ui.Toggle:
			item.Value = 1
			text = rowLabel(item)
		}
		lines = append(lines, lineMeasure{text, 19, false, 80})
	}
	probe := &textMeasure{sh: h.Shaper, TextWidget: primitives.Text(" "), lines: lines, width: 400, items: p.Items[:p.Count], speech: &h.speech}
	return probe.measure()
}

func rowLabel(item ui.Item) string {
	switch item.Kind {
	case ui.Slider:
		return item.Text + "    " + strconv.Itoa(int(item.Value*100+.5)) + "%"
	case ui.Toggle:
		if item.Value != 0 {
			return "[x]  " + item.Text
		}
		return "[ ]  " + item.Text
	}
	return item.Text
}

type Host struct {
	Shaper ui.TextShaper
	packet ui.Packet
	packed bool
	last   ui.Panel
	pixels *image.RGBA
	speech speechBreaks
}

func (h *Host) Image() *image.RGBA { return h.pixels }

func (h *Host) ShowPacket(p *ui.Packet) {
	if h.packed && h.packet == *p {
		return
	}
	h.Show(p.Panel())
	h.packed = true
	h.packet = *p
}

func (h *Host) Show(p ui.Panel) {
	h.packed = false
	if h.last == p {
		return
	}
	if p.Count == 0 && p.Title == "" {
		h.last = p
		h.pixels = nil
		return
	}
	if isDocument(p) {
		h.last = p
		h.pixels = renderDocument(h.Shaper, p)
		return
	}
	width := h.panelWidth(p)
	h.last = p
	ink := widget.Hex(0x102f31)
	cream := widget.Hex(0xfff5dd)
	brass := widget.Hex(0xf3be68)
	lines := []widget.Widget{
		label(h.Shaper, p.Title, 32, true, cream, float32(width-48)),
	}
	if p.Subtitle != "" {
		lines = append(lines, label(h.Shaper, p.Subtitle, 16, false, brass, float32(width-48)))
	}
	height := 100 + 54*p.Count
	for i, item := range p.Items[:p.Count] {
		if item.Kind == ui.RichText {
			lines = append(lines, speechRow(h.Shaper, item.Text, h.speech[i], width, cream))
			height += h.speech.extra(i)
			continue
		}
		if item.Kind == ui.Progress {
			span := float32(width - 48)
			var fill []widget.Widget
			if item.Value > 0 {
				fill = append(fill, primitives.Box().Width(span*min(1, item.Value)).Height(16).Background(brass))
			}
			track := primitives.HBox(fill...).Width(span).Height(16).Background(widget.Hex(0x1f4949))
			lines = append(lines, primitives.VBox(track).PaddingTop(14).Height(45))
			continue
		}
		fg, bg := cream, widget.Hex(0x1f4949)
		if item.Kind == ui.Label {
			bg = ink
		} else if item.Disabled {
			fg = widget.Hex(0x89a19b)
		} else if i == p.Focus {
			fg, bg = ink, brass
		} else if item.Hovered {
			bg = widget.Hex(0x336564)
		}
		row := primitives.HBox(label(h.Shaper, rowLabel(item), 19, false, fg, float32(width-80))).Width(float32(width-48)).Height(45).PaddingXY(16, 10).Background(bg).Rounded(5)
		lines = append(lines, row)
	}
	root := primitives.VBox(lines...).Width(float32(width)).Padding(24).Gap(9).Background(ink)
	if p.Subtitle != "" {
		height += 30
	}
	r := offscreen.NewRenderer(width, height, offscreen.WithBackground(ink))
	r.Render(root)
	h.pixels = r.Image()
}

// Hit returns a row index in panel pixel coordinates. The title, gaps
// and disabled controls are not interactive.
func (h *Host) Hit(x, y float32) int {
	if h.pixels != nil && isDocument(h.last) {
		return documentHit(h.last, x, y)
	}
	if h.pixels == nil || x < 24 || x >= float32(h.pixels.Bounds().Dx()-24) {
		return -1
	}
	y -= 24 + 32*1.2 + 9
	if h.last.Subtitle != "" {
		y -= 16*1.2 + 9
	}
	if y < 0 {
		return -1
	}
	for i := range h.last.Count {
		height := float32(45 + h.speech.extra(i))
		if y < height {
			if !h.last.Items[i].Interactive() {
				return -1
			}
			return i
		}
		y -= height + 9
		if y < 0 {
			return -1
		}
	}
	return -1
}

// Prompt owns the localized, pre-rendered objectives for one game session.
type Prompt struct {
	ids    []map[string]ui.StringID
	images [][]*image.RGBA
	hud    hudComposite
	shaper ui.TextShaper
}

// SetShaper installs the shaper of the next Load. Without one every line
// keeps the toolkit's own text.
func (p *Prompt) SetShaper(sh ui.TextShaper) { p.shaper = sh }

// Load shares equal messages across variants and keeps a single texture
// size so changing device or objective never resizes the HUD.
func (p *Prompt) Load(keys []string, format func(string, int, map[string]string) string, icons []*image.RGBA, variants ...map[string]string) {
	if len(variants) == 0 {
		variants = []map[string]string{nil}
	}
	p.ids = make([]map[string]ui.StringID, len(variants))
	unique := make(map[string]ui.StringID)
	var lines []lineMeasure
	for i, args := range variants {
		ids := make(map[string]ui.StringID, len(keys))
		p.ids[i] = ids
		for _, key := range keys {
			msg := format(key, 0, args)
			if msg == "" {
				continue
			}
			if unique[msg] == 0 {
				lines = append(lines, lineMeasure{msg, 17, false, 80})
				unique[msg] = ui.StringID(len(lines))
			}
			ids[key] = unique[msg]
		}
	}
	p.images = make([][]*image.RGBA, len(lines)+1)
	width := measureWidth(p.shaper, 440, lines)
	p.hud = newHUDComposite(width, icons)
	for i, line := range lines {
		msg := line.text
		bg := widget.Hex(0x102f31)
		root := primitives.HBox(label(p.shaper, msg, 17, false, widget.Hex(0xfff5dd), 0)).PaddingXY(20, 13).Background(bg)
		r := offscreen.NewRenderer(width, hudLineHeight, offscreen.WithBackground(bg))
		r.Render(root)
		base := r.Image()
		images := make([]*image.RGBA, max(1, len(icons)))
		images[0] = base
		for j, icon := range icons {
			if j == 0 || icon == nil {
				continue
			}
			dst := image.NewRGBA(base.Bounds())
			copy(dst.Pix, base.Pix)
			draw.Draw(dst, image.Rect(width-48, 10, width-16, 42), icon, icon.Rect.Min, draw.Over)
			images[j] = dst
		}
		p.images[i+1] = images
	}
}

func (p *Prompt) ID(key string) ui.StringID { return p.Variant(key, 0) }
func (p *Prompt) Variant(key string, index int) ui.StringID {
	if index < 0 || index >= len(p.ids) {
		return 0
	}
	return p.ids[index][key]
}
func (p *Prompt) Image(id ui.StringID) *image.RGBA {
	return p.surface(id, 0)
}

// Surface only selects immutable textures. The renderer caches uploads by pointer.
func (p *Prompt) Surface(packet *ui.Packet) *image.RGBA {
	return p.surface(packet.Objective, packet.Carried)
}
func (p *Prompt) surface(id ui.StringID, icon ui.IconID) *image.RGBA {
	if int(id) >= len(p.images) || int(icon) >= len(p.images[id]) {
		return nil
	}
	return p.images[id][icon]
}
