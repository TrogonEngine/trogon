package studio

import (
	"image"
	"image/color"

	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
	"github.com/trogonengine/trogon/graphics/render"
	"github.com/trogonengine/trogon/graphics/render/scene/scene2d"
)

// mapLayer sends the same rounded, tinted rectangles as the UI painter to
// the panel's render pass. Coordinates in the pass are local to the panel,
// even on a fractional scale display. The chrome stays in the window layer.
type mapLayer struct {
	target
	owner *render.Renderer
	pass  *scene2d.Pass
	panel image.Rectangle
	quads []scene2d.Quad
}

func (l *mapLayer) fill(r image.Rectangle, c uint32) {
	r = r.Intersect(l.panel)
	if r.Empty() {
		return
	}
	l.quads = append(l.quads, scene2d.Quad{Rect: r.Sub(l.panel.Min), Color: color.NRGBA(rgba(c))})
}

func (l *mapLayer) open(r *render.Renderer, format gfx.TextureFormat) error {
	l.owner = r
	pass, err := scene2d.Register(r)
	if err != nil {
		return err
	}
	if err = pass.Prewarm(format); err != nil {
		pass.Close()
		return err
	}
	l.pass = pass
	return nil
}

func (l *mapLayer) close() {
	if l.pass != nil {
		l.pass.Close()
	}
	*l = mapLayer{}
}

func (e *studio) mapVisible() bool {
	return e.game.host == nil && e.flat && !e.panelOpen && !e.design.on && !e.char.on
}

// Prepare the map before render.draw, including on the first frame after
// an edit or a resize. The old device owns all handles after a device loss.
func (e *studio) prepareMap(r *render.Renderer, out image.Point) {
	if e.mapLayer.owner != nil && r != e.mapLayer.owner {
		e.mapLayer = mapLayer{}
		e.painted = image.Point{}
	}
	if r == nil {
		return
	}
	if e.mapVisible() && e.mapLayer.owner == nil {
		if s, ok := r.Device().(gfx.SurfaceDevice); ok {
			if err := e.mapLayer.open(r, s.SurfaceFormat()); err != nil {
				e.log.Warn("studio: drawing 2D map in the UI layer", "err", err)
			}
		}
	}
	if e.mapLayer.pass != nil {
		e.ensureLayout(out, e.win.ScaleFactor())
	}
}
