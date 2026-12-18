//go:build !nullbackend

package main

import (
	"fmt"
	"image"
	"image/color"
	"strings"

	"github.com/trogonengine/core/contracts/gfx"
	"github.com/trogonengine/render/scene2d"
	"github.com/trogonengine/worlds/life"
	"golang.org/x/image/font/basicfont"
	"golang.org/x/image/math/fixed"
)

// Keep the HUD in output pixels. Merge each glyph's horizontal ink runs.
type overlay struct {
	mapItems             []life.Item
	quads                []scene2d.Quad
	width, height, scale int
	glyphs               map[rune][]image.Rectangle
}

const (
	panel = 0x122335
	white = 0xfff6dd
	gold  = 0xffcf56
	mint  = 0x84e5bd
)

func (u *overlay) begin(w, h uint32) {
	u.width, u.height = int(w), int(h)
	u.scale = max(1, min(u.width/600, u.height/330))
	u.quads = u.quads[:0]
	if u.glyphs == nil {
		u.glyphs = make(map[rune][]image.Rectangle)
	}
}
func (u *overlay) rect(x, y, w, h int, c uint32) {
	u.quads = append(u.quads, scene2d.Quad{Rect: image.Rect(x, y, x+w, y+h), Color: color.NRGBA{R: uint8(c >> 16), G: uint8(c >> 8), B: uint8(c), A: 255}})
}
func (u *overlay) glyph(r rune) []image.Rectangle {
	if runs, ok := u.glyphs[r]; ok {
		return runs
	}
	face := basicfont.Face7x13
	dr, mask, origin, _, ok := face.Glyph(fixed.P(0, 11), r)
	var runs []image.Rectangle
	if ok {
		for y := 0; y < dr.Dy(); y++ {
			start := -1
			for x := 0; x <= dr.Dx(); x++ {
				var alpha uint32
				if x < dr.Dx() {
					_, _, _, alpha = mask.At(origin.X+x, origin.Y+y).RGBA()
				}
				if alpha > 0 && start < 0 {
					start = x
				}
				if alpha == 0 && start >= 0 {
					runs = append(runs, image.Rect(start, y, x, y+1).Add(dr.Min))
					start = -1
				}
			}
		}
	}
	u.glyphs[r] = runs
	return runs
}
func (u *overlay) text(x, y int, msg string, c uint32) {
	s := u.scale
	for _, r := range msg {
		for _, b := range u.glyph(r) {
			u.rect(x+b.Min.X*s, y+b.Min.Y*s, b.Dx()*s, s, c)
		}
		x += 7 * s
	}
}
func (u *overlay) label(camera gfx.View, pos vec, name string) {
	ndc := camera.Proj.Mul4(camera.View).Mul4x1(pos.Add(vec{0, 1.95, 0}).Vec4(1))
	if ndc[3] <= 0 {
		return
	}
	s := u.scale
	x := int((1 + ndc[0]/ndc[3]) * float32(u.width) / 2)
	y := int((1 - ndc[1]/ndc[3]) * float32(u.height) / 2)
	if x < 20*s || x > u.width-20*s || y < 65*s || y > u.height-60*s {
		return
	}
	u.rect(x-14*s, y-8*s, 29*s, 17*s, panel)
	u.text(x-10*s, y-7*s, name, white)
}
func (u *overlay) draw(g *game) {
	s := u.scale
	u.rect(8*s, 8*s, 184*s, 43*s, panel)
	u.rect(8*s, 8*s, 3*s, 43*s, gold)
	u.text(18*s, 13*s, "PINEFORD", gold)
	clock := g.town.Time()
	status := "Explore the valley"
	if g.options.Errands || g.options.Roaming || g.options.Routines {
		status = fmt.Sprintf("Day %d  %02d:%02d", 1+clock/life.Day, (clock/3600)%24, (clock/60)%60)
		if g.options.Errands {
			status += fmt.Sprintf("  /  %d coin", g.rewards)
		}
	}
	u.text(18*s, 31*s, status, white)
	if g.options.PersistentDrops {
		it, _ := g.town.FindItem(tools[g.selected])
		msg := "Bag  /  " + it.Kind
		c := uint32(mint)
		if it.Holder == "" {
			msg = fmt.Sprintf("%s  X%+d Z%+d", it.Kind, it.Placement.Cell.X-g.player.X, it.Placement.Cell.Z-g.player.Z)
			c = gold
		}
		u.rect(8*s, 54*s, 184*s, 20*s, panel)
		u.text(18*s, 57*s, msg, c)
	}
	// One dot per road cell. North is up, matching W and the follow camera.
	side := 48 * 2 * s
	x, y := u.width-side-15*s, 15*s
	u.rect(x-4*s, y-4*s, side+8*s, side+8*s, panel)
	dot := func(at cell, size int, c uint32) {
		u.rect(x+int(at.X-g.net.Region.MinX)*2*s-size*s/2, y+int(at.Z-g.net.Region.MinZ)*2*s-size*s/2, size*s, size*s, c)
	}
	for _, r := range g.net.Roads {
		for _, a := range r.Cells {
			dot(a, 2, 0x796d59)
		}
	}
	for _, l := range g.net.Landmarks {
		if g.town.RoadBlocked(l.Cell) {
			dot(l.Cell, 5, 0xeb553e)
		} else {
			dot(l.Cell, 4, white)
		}
	}
	job, active := g.active()
	for _, r := range cast {
		if a, ok := g.town.Lookup(r.ID); ok {
			dot(a.Position, 4, mint)
		}
	}
	u.mapItems = g.town.AppendGroundItems(u.mapItems[:0], g.net.Region)
	for _, it := range u.mapItems {
		dot(it.Placement.Cell, 4, 0xf19353)
	}
	if active {
		a, _ := g.town.Lookup(job.To)
		dot(a.Position, 7, gold)
		u.rect(x-4*s, y+side+6*s, side+8*s, 19*s, panel)
		u.text(x+2*s, y+side+9*s, "Letter to "+job.To, gold)
	}
	dot(g.player, 5, 0x539aff)
	msg := ""
	for _, r := range cast {
		if a, ok := g.town.Lookup(r.ID); ok && nearby(g.player, a.Position) {
			msg = r.ID + "  /  " + strings.ToUpper(activity(a))
			if g.options.Errands && (!active || job.To == a.ID) {
				if active {
					msg += "  /  E Deliver"
				} else {
					msg += "  /  E Talk"
				}
			}
			break
		}
	}
	if g.pending != nil {
		msg = fmt.Sprintf("%s to %s  /  E Accept   X Decline", g.pending.From, g.pending.To)
	}
	if g.ttl > 0 {
		msg = g.message
	}
	if msg != "" {
		w := (len(msg)*7 + 16) * s
		u.rect((u.width-w)/2, u.height-72*s, w, 22*s, panel)
		u.text((u.width-w)/2+8*s, u.height-68*s, msg, gold)
	}
	keys := []string{"WASD Move"}
	if g.options.Errands {
		keys = append(keys, "E Talk   Q Offer")
	}
	if g.options.PersistentDrops {
		keys = append(keys, "Tab Item", "G Drop", "F Pick up")
	}
	if g.options.Routines {
		keys = append(keys, "B Bell   H Warn")
	}
	u.rect(0, u.height-43*s, u.width, 43*s, panel)
	u.text(12*s, u.height-38*s, strings.Join(keys, "   "), white)
	second := "F5 Save   F9 Load   Esc Quit"
	if g.options.Roaming || g.options.Routines || g.options.Errands {
		second = "T Wait 4h   " + second
	}
	u.text(12*s, u.height-20*s, second, mint)
}
