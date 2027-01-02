package ui

import (
	"image"
	"image/color"
	"image/draw"

	"github.com/trogonengine/trogon/foundation/core/contracts/ui"
)

const (
	hudLines      = 4
	hudLineHeight = 52
	hudGap        = 4
	hudStep       = hudLineHeight + hudGap
	hudHeight     = hudLines*hudStep - hudGap
)

type hudComposite struct {
	front, back *image.RGBA
	rows        [hudLines]*image.RGBA
	icons       []*image.RGBA
}

// Reserve both upload buffers at load time. A standalone item uses a
// square tile so the unused area of its bottom row stays transparent.
func newHUDComposite(width int, icons []*image.RGBA) hudComposite {
	bounds := image.Rect(0, 0, width, hudHeight)
	h := hudComposite{front: image.NewRGBA(bounds), back: image.NewRGBA(bounds), icons: make([]*image.RGBA, len(icons))}
	for i, icon := range icons {
		if i == 0 || icon == nil {
			continue
		}
		row := image.NewRGBA(image.Rect(0, 0, width, hudLineHeight))
		x := (width - hudLineHeight) / 2
		tile := image.Rect(x, 0, x+hudLineHeight, hudLineHeight)
		draw.Draw(row, tile, image.NewUniform(color.RGBA{0x10, 0x2f, 0x31, 255}), image.Point{}, draw.Src)
		draw.Draw(row, tile.Inset(10), icon, icon.Rect.Min, draw.Over)
		h.icons[i] = row
	}
	return h
}

// Composite stacks occupied lines from top to bottom, anchored to the bottom
// edge. Call on the serial draw thread. The previous image remains valid
// through one change. Fade belongs to the shader and never triggers an upload.
func (p *Prompt) Composite(packet *ui.Packet) *image.RGBA {
	if packet == nil || !packet.HasHUD() {
		return nil
	}
	h := &p.hud
	var rows [hudLines]*image.RGBA
	count := 0
	icon := packet.Carried
	for _, id := range [...]ui.StringID{packet.Objective, packet.Prompt, packet.Subtitle, packet.Caption} {
		if id == 0 {
			continue
		}
		row := p.surface(id, icon)
		if row == nil {
			row = p.Image(id)
		}
		if row != nil {
			rows[count] = row
			count++
			icon = 0
		}
	}
	if count == 0 {
		if int(icon) >= len(h.icons) || h.icons[icon] == nil {
			return nil
		}
		rows[0] = h.icons[icon]
		count = 1
	}
	if rows == h.rows {
		return h.front
	}
	dst := h.back
	clear(dst.Pix)
	for i, row := range rows[:count] {
		y := (hudLines - count + i) * hudStep
		copy(dst.Pix[y*dst.Stride:], row.Pix)
	}
	h.front, h.back, h.rows = dst, h.front, rows
	return dst
}
