package ui

import (
	"image"

	"github.com/gogpu/ui/offscreen"
	"github.com/gogpu/ui/primitives"
	"github.com/gogpu/ui/widget"

	"github.com/trogonengine/trogon/contracts/ui"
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

func renderDocument(p ui.Panel) *image.RGBA {
	d := p.Document
	ink, paper, brass := widget.Hex(0x102f31), widget.Hex(0xfff5dd), widget.Hex(0xf3be68)
	header := primitives.VBox(
		primitives.Text(p.Title).FontSize(32).Bold().Color(paper),
		primitives.Text(p.Subtitle).FontSize(16).Color(brass),
	).Height(docHeader).Gap(6)
	var lines, buttons []widget.Widget
	for i, item := range p.Items[:d.Visible] {
		label := primitives.Text(item.Text).FontSize(21).Color(ink)
		if i+d.Offset == 0 {
			label.Bold()
		}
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
		buttons = append(buttons, primitives.HBox(primitives.Text(item.Text).FontSize(16).Color(fg)).Width(docButton).Height(docButtonHeight).PaddingXY(12, 12).Background(bg).Rounded(4))
	}
	footer := primitives.HBox(buttons...).Gap(docGap)
	root := primitives.VBox(header, body, footer).Padding(docMargin).Width(docWidth + 2*docMargin).Background(ink)
	r := offscreen.NewRenderer(docWidth+2*docMargin, 2*docMargin+docHeader+int(height)+docFooter+docButtonHeight, offscreen.WithBackground(ink))
	r.Render(root)
	return r.Image()
}
