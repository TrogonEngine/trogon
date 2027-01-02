package ui

import (
	"image"

	"github.com/trogonengine/trogon/presentation/ui/drawing/primitives"
	"github.com/trogonengine/trogon/presentation/ui/offscreen"
	"github.com/trogonengine/trogon/presentation/ui/widget"

	"github.com/trogonengine/trogon/foundation/core/contracts/ui"
)

const (
	docMargin       = 28
	docWidth        = 688
	docGap          = 8
	docButton       = (docWidth - 2*docGap) / 3
	docHeader       = 92
	docLine         = 40
	docFooter       = 24
	docButtonHeight = 46
)

// Keep the document view separate from ordinary vertical menu navigation.
func isDocument(p ui.Panel) bool {
	d := p.Document
	if d.Visible < 1 || d.Visible > len(p.Items)-3 || d.Visible+3 != p.Count || d.Offset < 0 || d.Total < d.Visible || d.Offset > d.Total-d.Visible {
		return false
	}
	for i, item := range p.Items[:p.Count] {
		if i < d.Visible && item.Kind != ui.Label || i >= d.Visible && item.Kind != ui.Button {
			return false
		}
	}
	return true
}

func documentHit(p ui.Panel, x, y float32) int {
	x -= docMargin
	y -= float32(docMargin + docHeader + docLine*p.Document.Visible + docFooter)
	if x < 0 || x >= docWidth || y < 0 || y >= docButtonHeight {
		return -1
	}
	col := int(x) / (docButton + docGap)
	row := p.Document.Visible + col
	if int(x)%(docButton+docGap) >= docButton || !p.Items[row].Interactive() {
		return -1
	}
	return row
}

// docText shapes right-to-left and combining-mark text, aligned to the
// paragraph's start edge within width. Other text keeps the UI's own text
// widget, so English and Portuguese pages render as before.
func docText(sh ui.TextShaper, s string, size float32, bold bool, fg widget.Color, width float32) widget.Widget {
	if needsShaping(sh, s) {
		return shapedLabel(sh, s, size, bold, fg, width)
	}
	t := primitives.Text(s).FontSize(size).Color(fg)
	if bold {
		t.Bold()
	}
	return t
}

func renderDocument(sh ui.TextShaper, p ui.Panel) *image.RGBA {
	d := p.Document
	ink, paper, brass := widget.Hex(0x102f31), widget.Hex(0xfff5dd), widget.Hex(0xf3be68)
	header := primitives.VBox(
		docText(sh, p.Title, 32, true, paper, docWidth),
		docText(sh, p.Subtitle, 16, false, brass, docWidth),
	).Height(docHeader).Gap(6)
	var lines, buttons []widget.Widget
	for i, item := range p.Items[:d.Visible] {
		label := docText(sh, item.Text, 21, i+d.Offset == 0, ink, docWidth-6-36)
		lines = append(lines, primitives.HBox(label).Height(docLine).PaddingXY(18, 6))
	}
	height := float32(docLine * d.Visible)
	thumb := max(6, height*float32(d.Visible)/float32(d.Total))
	shift := (height - thumb) * float32(d.Offset) / float32(max(1, d.Total-d.Visible))
	track := primitives.VBox(primitives.Box().Width(6).Height(thumb).Background(brass)).PaddingTop(shift).Width(6).Height(height).Background(widget.Hex(0x366363))
	body := primitives.HBox(primitives.VBox(lines...).Width(docWidth-6).Height(height).Background(paper), track).Height(height + docFooter)
	for _, item := range p.Items[d.Visible:p.Count] {
		fg, bg := paper, widget.Hex(0x245456)
		if item.Disabled {
			fg, bg = widget.Hex(0x93aeaa), widget.Hex(0x193f41)
		} else if item.Hovered {
			fg, bg = ink, brass
		}
		buttons = append(buttons, primitives.HBox(docText(sh, item.Text, 16, false, fg, docButton-24)).Width(docButton).Height(docButtonHeight).PaddingXY(12, 12).Background(bg).Rounded(4))
	}
	footer := primitives.HBox(buttons...).Gap(docGap)
	root := primitives.VBox(header, body, footer).Padding(docMargin).Width(docWidth + 2*docMargin).Background(ink)
	r := offscreen.NewRenderer(docWidth+2*docMargin, 2*docMargin+docHeader+int(height)+docFooter+docButtonHeight, offscreen.WithBackground(ink))
	r.Render(root)
	return r.Image()
}
