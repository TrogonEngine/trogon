package studio

import (
	"errors"
	"image"

	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
	"github.com/trogonengine/trogon/graphics/render"
)

// The live agent sees a new rendering of the active game view. Never copy
// the window layer, which can contain dialogs, file paths and other projects.
type runtimeView struct{ e *studio }

func (v runtimeView) Size() image.Point {
	return v.e.viewRect(v.e.layerSize()).Size()
}

func (v runtimeView) Capture(size image.Point) (*image.RGBA, error) {
	img, err := v.draw(size)
	if l := v.e.runtimeMCP; l != nil && img != nil && err == nil {
		v.e.captureReplay(l, true, img)
	}
	return img, err
}

func (v runtimeView) draw(size image.Point) (*image.RGBA, error) {
	e := v.e
	if !e.canShareRuntime() || e.playFlat != e.flat {
		return nil, errors.New("switch back to the view where Play started to take a picture")
	}
	if e.flat {
		img := image.NewRGBA(image.Rectangle{Max: size})
		p := painter{e: e, dst: raster{layer: img}, size: size, out: size}
		p.fill(img.Rect, 0x1f2225)
		e.drawFlatScene(p, img.Rect)
		return img, nil
	}
	app := e.view.w.App()
	renderer, _ := app.Resource[gfx.Renderer]()
	r, _ := renderer.(*render.Renderer)
	packets, _ := app.Resource[*gfx.Packets]()
	if r == nil || packets == nil {
		return nil, errors.New("the 3D view has no active renderer")
	}
	src, ok := packets.Front()
	if !ok || src == nil || e.pendingPick != nil {
		return nil, nil
	}
	img, ready, err := e.scenePicture(r, src, size)
	if err != nil || !ready {
		return nil, err
	}
	return img, nil
}
