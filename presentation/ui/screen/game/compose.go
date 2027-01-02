package game

import (
	"image"
	"image/color"
	"image/draw"
	"slices"

	"github.com/trogonengine/trogon/presentation/ui/drawing/glass"
	"github.com/trogonengine/trogon/presentation/ui/drawing/primitives"
	"github.com/trogonengine/trogon/presentation/ui/widget"
)

// Layer is one of the pictures that are the user interface. See
// [UI.Layers].
type Layer struct {
	// Image is as large as the window, with premultiplied alpha. The next
	// change draws into the same one.
	Image *image.RGBA
	// Changed is whether Image is another one than last time.
	Changed bool
	// Opacity is from 0 to 1.
	Opacity float32
	// Panes are the glass behind Image, from the back to the front. They have
	// the opacity and what the player changed in them.
	Panes []glass.Pane
	// Plain is whether the player wants no glass: draw plain plates, such as
	// those of [glass.DrawPlain].
	Plain bool
}

// Layers returns what there is to draw over the frame of the game, from the
// back to the front, for a game that has its frame on the graphics card. For
// each layer, draw its Panes, for example with [glass.Shader], and then its
// Image. A pane shows everything that was drawn before it. Other games use
// [UI.DrawOver] or [UI.Image].
func (u *UI) Layers() []Layer {
	u.syncDisplay()
	u.applyStyle()
	var all []Layer
	stale := u.stale
	full := stale || u.edit != nil
	u.stale = false
	if u.edit != nil { // the parts stand out from the game
		dim := u.marks == nil || u.marks.Rect.Max != u.size
		if dim {
			u.marks, u.dim = image.NewRGBA(image.Rectangle{Max: u.size}), image.NewRGBA(image.Rectangle{Max: u.size})
			draw.Draw(u.dim, u.dim.Rect, image.NewUniform(color.NRGBA{A: 110}), image.Point{}, draw.Src)
		}
		all = append(all, Layer{Image: u.dim, Changed: dim, Opacity: 1})
	}
	shown, paned := u.composed[:0:0], false
	for l := range u.drawn() {
		picture, changed := l.window.Draw()
		u.pending = u.pending.Union(l.window.Damage())
		alpha := float32(1)
		if l.shown < u.o.Fade {
			alpha = float32(l.shown) / float32(u.o.Fade)
		}
		if l.hud {
			alpha *= u.hud.opacity()
		}
		panes := primitives.Panes(l.screen, float32(l.window.ScaleFactor()))
		for i := range panes {
			panes[i].Opacity *= alpha
			panes[i].Material = u.adjust.Apply(panes[i].Material)
		}
		stale, paned = stale || changed, paned || len(panes) > 0
		shown = append(shown, shownLayer{l, uint8(255 * alpha)})
		all = append(all, Layer{Image: picture, Changed: changed, Opacity: alpha, Panes: panes, Plain: u.adjust.Solid})
	}
	if u.edit != nil {
		if stale {
			clear(u.marks.Pix)
			u.outline(u.marks)
		}
		all = append(all, Layer{Image: u.marks, Changed: stale, Opacity: 1})
	} else {
		u.marks, u.dim = nil, nil
	}
	// Only a part changes if the same screens show as before, and no glass is
	// or was behind them.
	if full || paned || u.paned || !slices.Equal(shown, u.composed) {
		u.pending = image.Rectangle{Max: u.size}
	}
	u.composed, u.paned = shown, paned
	u.changed = u.changed || stale
	return all
}

// draw draws the part r of the layer over a picture. Panes draw all of it.
func (l *Layer) draw(dst *image.RGBA, r image.Rectangle, pane func(*image.RGBA, glass.Pane), op draw.Op) {
	for i := range l.Panes {
		pane(dst, l.Panes[i])
		op = draw.Over
	}
	composite(dst, r, l.Image, r.Min.Sub(dst.Rect.Min), uint8(255*l.Opacity), op)
}

// DrawOver draws all screens over a frame of the game, with their glass. Give
// it a new frame each time. The frame is opaque and has the size of
// [UI.Resize].
func (u *UI) DrawOver(frame *image.RGBA) {
	for _, l := range u.Layers() {
		pane := func(dst *image.RGBA, p glass.Pane) { glass.Draw(dst, p) }
		if l.Plain {
			pane = plain
		}
		l.draw(frame, frame.Rect, pane, draw.Over)
	}
}

// plain draws a plate that hides more than one does with a game behind it
// that nobody has chosen to hide.
func plain(dst *image.RGBA, p glass.Pane) {
	p.Plate.A = max(p.Plate.A, 240)
	glass.DrawPlain(dst, p)
}

// Image returns the picture of all screens, to draw over the game, and
// whether it has changed since the last call. It is transparent where there
// is nothing, and nil without screens. Its alpha is premultiplied. The next
// change draws into the same image; [UI.Damage] tells where.
//
// What is made of glass is a plain plate in it, as the frame of the game is
// not there.
func (u *UI) Image() (img *image.RGBA, changed bool) {
	u.damage = image.Rectangle{}
	layers := u.Layers()
	changed, u.changed = u.changed, false
	if len(layers) == 0 {
		return nil, changed
	}
	if !changed && u.img != nil {
		return u.img, false
	}
	damage := u.pending
	u.pending = image.Rectangle{}
	if u.img == nil || u.img.Rect.Max != u.size {
		u.img = image.NewRGBA(image.Rectangle{Max: u.size})
		damage = u.img.Rect
	} else if len(layers[0].Panes) > 0 {
		clear(u.img.Pix)
	}
	if damage = damage.Intersect(u.img.Rect); damage.Empty() {
		return u.img, true // drawn the same again
	}
	op := draw.Src
	for i := range layers {
		pane := glass.DrawPlain
		if layers[i].Plain {
			pane = plain
		}
		layers[i].draw(u.img, damage, pane, op)
		op = draw.Over
	}
	u.damage = damage
	return u.img, true
}

// Damage returns the part of the picture that the last [UI.Image] changed,
// to upload only that. It is empty if nothing changed.
func (u *UI) Damage() image.Rectangle { return u.damage }

// applyStyle shows the look that was chosen. It waits for a frame, as a
// control that chooses it is gone afterwards.
func (u *UI) applyStyle() {
	if !u.restyle {
		return
	}
	u.restyle = false
	for l := range u.layers() {
		focus := l.window.Window().FocusManager()
		at := -1
		for i, w := range focusable(l.screen) {
			if w == focus.Focused() {
				at = i
			}
		}
		_ = l.screen.SetLook(u.o.Look) // Err has it
		l.window.Draw()
		// The screen has the focus back if it has an id. Others are where they
		// were, as the file is the same.
		if all := focusable(l.screen); at >= 0 && at < len(all) && !slices.Contains(all, focus.Focused()) {
			focus.Focus(all[at])
		}
		l.window.RequestRedraw()
	}
}

func focusable(w widget.Widget) []widget.Focusable {
	var all []widget.Focusable
	if f, ok := w.(widget.Focusable); ok && f.IsFocusable() {
		all = append(all, f)
	}
	for _, c := range w.Children() {
		all = append(all, focusable(c)...)
	}
	return all
}
