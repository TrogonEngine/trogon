package window

import (
	"fmt"
	"image"
	"slices"
	"time"

	"github.com/gogpu/gpucontext"
	gogpu "github.com/trogonengine/platform"
)

// layer is the texture of one panel or overlay. img is the image it holds, or
// nil when that image has changed since.
type layer struct {
	tex *gogpu.Texture
	img *image.RGBA
}

// beginDraw starts a draw half on dc. Layers the last one did not draw go.
func (p *Plugin) beginDraw(dc *gogpu.Context) {
	p.dc, p.asked, p.gotImage = dc, false, false
	p.freeLayers(p.drawn)
}

// The device is ready in the first draw callback. Reuse the layer on the
// first simulation frame just as for consecutive DrawOverlayRegion calls.
func (p *Plugin) drawStartup(dc *gogpu.Context) {
	if p.cfg.StartupScreen == nil || p.cfg.FrameTiming != nil {
		return
	}
	w, h := dc.SurfaceSize()
	if w == 0 || h == 0 {
		return
	}
	start := time.Now()
	img := p.cfg.StartupScreen(int(w), int(h))
	ready := time.Now()
	p.count(func(s *Stats) { s.ScreenPrepare = ready.Sub(start) })
	if img == nil {
		return
	}
	p.beginDraw(dc)
	err := p.DrawOverlay(img)
	p.dc = nil
	p.count(func(s *Stats) {
		s.ScreenSubmit = time.Since(ready)
		s.StartupScreen = err == nil && p.gotImage
	})
	if err != nil {
		p.log.Warn("window: cannot draw startup screen", "error", err)
	}
}

// freeLayers frees all layers but the first keep, and counts none as drawn.
func (p *Plugin) freeLayers(keep int) {
	for _, l := range p.layers[keep:] {
		l.tex.Destroy()
	}
	clear(p.layers[keep:])
	p.layers, p.drawn = p.layers[:keep], 0
}

// layerOf returns the index of the layer that holds img, or -1.
func (p *Plugin) layerOf(img *image.RGBA) int {
	return slices.IndexFunc(p.layers, func(l layer) bool { return l.img == img })
}

// uploadLayer returns the index of a layer that holds img, uploading it if
// none does. An upload reaches the GPU before all draws of the frame, so it
// never goes to a layer the frame has drawn already.
func (p *Plugin) uploadLayer(img *image.RGBA) (int, error) {
	if i := p.layerOf(img); i >= 0 {
		return i, nil
	}
	w, h := img.Rect.Dx(), img.Rect.Dy()
	if img.Stride != 4*w || w <= 0 || h <= 0 {
		return -1, fmt.Errorf("window: invalid panel size")
	}
	for i := p.drawn; i < len(p.layers); i++ {
		if l := &p.layers[i]; l.tex.Width() == w && l.tex.Height() == h {
			if err := l.tex.UpdateData(img.Pix); err != nil {
				return -1, err
			}
			l.img = img
			return i, nil
		}
	}
	made, err := p.dc.AsTextureDrawer().TextureCreator().NewTextureFromRGBA(w, h, img.Pix)
	if err != nil {
		return -1, err
	}
	tex := made.(*gogpu.Texture)
	tex.SetPremultiplied(true)
	p.panelScratch = nil
	p.layers = append(p.layers, layer{tex, img})
	return len(p.layers) - 1, nil
}

// DrawPanel composites the UI after the 3D pass. The caller supplies a
// packed, immutable RGBA image and reuses it until the panel changes.
// Call only in the draw half. A nil image hides the panel. A frame may draw
// several panels, prompts and overlays, each over the ones before it. Like
// [Plugin.DrawFrame] it draws nothing and returns nil when the frame has no
// image, and in a frame without a scene it draws over black.
func (p *Plugin) DrawPanel(img *image.RGBA) error {
	return p.drawSurface(img, false, false, 0)
}

// DrawOverlay composites a full-window, premultiplied UI layer.
func (p *Plugin) DrawOverlay(img *image.RGBA) error { return p.drawSurface(img, true, false, 0) }

// DrawPrompt anchors a compact interaction prompt at the lower edge.
func (p *Plugin) DrawPrompt(img *image.RGBA) error { return p.drawSurface(img, false, true, 0) }

// DrawPanelAtScale uses a caller-supplied physical scale shared with hit testing.
func (p *Plugin) DrawPanelAtScale(img *image.RGBA, scale float32) error {
	return p.drawSurface(img, false, false, scale)
}

func (p *Plugin) drawSurface(img *image.RGBA, full, bottom bool, dpi float32) error {
	if img == nil {
		return nil
	}
	if p.dc == nil {
		return fmt.Errorf("window: DrawPanel outside FrameDraw")
	}
	w, h := p.dc.SurfaceSize()
	if w == 0 || h == 0 {
		return nil
	}
	at, err := p.uploadLayer(img)
	if err != nil {
		return err
	}
	tex := p.layers[at].tex
	if dpi <= 0 {
		dpi = float32(p.dc.ScaleFactor())
	}
	ox, oy, scale := panelBounds(int(w), int(h), dpi, img)
	width, height := float32(tex.Width())*scale, float32(tex.Height())*scale
	if bottom {
		oy = max(0, float32(h)-height-34*scale)
	}
	if full {
		ox, oy, width, height = 0, 0, float32(w), float32(h)
	}
	if at >= p.drawn {
		// Each layer keeps the place of its call, so an image that changes
		// takes the texture it had and not one that is still to be drawn.
		p.layers[p.drawn], p.layers[at] = p.layers[at], p.layers[p.drawn]
		p.drawn++
	}
	if !p.gotImage {
		if p.asked {
			return nil // the scene got no image: do not present one without it
		}
		if _, _, _, ok := p.Frame(); !ok {
			return nil
		}
		p.dc.Clear(0, 0, 0, 1) // the contents of a new image are undefined
	}
	p.dc.MarkPreserveContent()
	return p.dc.DrawTextureScaled(tex, ox, oy, width, height)
}

// PanelPoint converts physical framebuffer coordinates back to UI pixels.
func (p *Plugin) PanelPoint(img *image.RGBA, x, y float32) (float32, float32) {
	if img == nil {
		return -1, -1
	}
	return p.PanelPointAtScale(img, x, y, float32(p.ScaleFactor()))
}

// PanelPointAtScale is the inverse of DrawPanelAtScale.
func (p *Plugin) PanelPointAtScale(img *image.RGBA, x, y, dpi float32) (float32, float32) {
	if img == nil {
		return -1, -1
	}
	w, h := p.FramebufferSize()
	ox, oy, scale := panelBounds(w, h, dpi, img)
	if scale <= 0 {
		return -1, -1
	}
	return (x - ox) / scale, (y - oy) / scale
}

func panelBounds(w, h int, dpi float32, img *image.RGBA) (x, y, scale float32) {
	iw, ih := float32(img.Rect.Dx()), float32(img.Rect.Dy())
	scale = min(dpi, float32(w)*.94/iw, float32(h)*.94/ih)
	return (float32(w) - iw*scale) / 2, (float32(h) - ih*scale) / 2, scale
}

// DrawOverlayRegion refreshes a changed rectangle in a retained overlay.
// When the surface has no matching cached texture drawSurface uploads it.
func (p *Plugin) DrawOverlayRegion(img *image.RGBA, region image.Rectangle) error {
	if at := p.layerOf(img); img != nil && at >= 0 && !region.Empty() {
		if p.dc == nil || !region.In(img.Rect) {
			return fmt.Errorf("window: invalid overlay update")
		}
		if at < p.drawn {
			// The frame shows this texture as it is: the new picture needs another.
			p.layers[at].img = nil
			return p.DrawOverlay(img)
		}
		data, layout, err := p.overlayData(img, region)
		if err != nil {
			return err
		}
		if err := p.layers[at].tex.UpdateRegion(region, data, layout); err != nil {
			return err
		}
	}
	return p.DrawOverlay(img)
}

// overlayData prepares a non-empty dirty rectangle inside a cached panel.
// The staging belt reserves the entire source pitch for every row. For a
// narrow panel, pack just its texels at GPU row alignment before WriteTexture
// takes its copy. The returned slice is valid until the next upload.
func (p *Plugin) overlayData(img *image.RGBA, region image.Rectangle) ([]byte, gpucontext.ImageDataLayout, error) {
	start := img.PixOffset(region.Min.X, region.Min.Y)
	row := 4 * region.Dx()
	if start < 0 || img.Stride < row || start > len(img.Pix)-row ||
		region.Dy()-1 > (len(img.Pix)-start-row)/img.Stride {
		return nil, gpucontext.ImageDataLayout{}, fmt.Errorf("window: truncated overlay data")
	}
	const align = 256
	pitch := (row + align - 1) &^ (align - 1)
	// Keep the direct path when packing and staging would copy more data.
	if pitch > img.Stride/2 {
		return img.Pix, gpucontext.ImageDataLayout{Offset: start, BytesPerRow: img.Stride}, nil
	}
	size := pitch * region.Dy()
	if cap(p.panelScratch) < size {
		p.panelScratch = make([]byte, size)
	}
	buf := p.panelScratch[:size]
	for y := range region.Dy() {
		i := start + y*img.Stride
		dst := buf[y*pitch : (y+1)*pitch]
		copy(dst, img.Pix[i:i+row])
		clear(dst[row:])
	}
	return buf, gpucontext.ImageDataLayout{BytesPerRow: pitch}, nil
}
