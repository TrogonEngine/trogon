package render

import (
	"image"
	stdcolor "image/color"
	"math"
	"slices"
	"sync"

	"github.com/gogpu/gpucontext"
	gg "github.com/trogonengine/canvas"
	"github.com/trogonengine/canvas/scene"
	"github.com/trogonengine/canvas/text"
	"github.com/trogonengine/trogon/presentation/text/fonts"
	"github.com/trogonengine/trogon/presentation/ui/geometry"
	"github.com/trogonengine/trogon/presentation/ui/widget"
)

// Canvas implements [widget.Canvas] using gogpu/gg as the 2D drawing backend.
//
// Canvas wraps a gg.Context and provides all drawing operations required by
// the widget system. It manages clip and transform stacks internally.
//
// Canvas is NOT thread-safe. All drawing operations must occur on the main/UI
// thread during the Draw phase.
type Canvas struct {
	dc     *gg.Context
	width  int
	height int

	// Clip stack: stores previous clip bounds for each PushClip
	clipStack []geometry.Rect
	// Current clip bounds (intersection of all pushed clips)
	currentClip geometry.Rect

	// Transform stack: stores cumulative offsets for each PushTransform
	transformStack []geometry.Point
	// Current cumulative transform offset
	currentOffset geometry.Point

	screenOriginBase geometry.Point

	// Fonts of text that names none, and fallback for all text.
	textFonts widget.TextFonts

	// directBoundaries makes repaint boundaries draw their widgets here,
	// see SetDrawBoundariesDirectly.
	directBoundaries bool

	// frame is what waits to be drawn, see BeginFrame. It is nil when
	// everything is drawn at once.
	frame *frameRecord
}

// SetDrawBoundariesDirectly makes repaint boundaries draw their widgets into
// this canvas, as other widgets do, instead of recording a scene and
// replaying it. Without a GPU that is faster: the replay paints every glyph
// as an outline, and draws all of a boundary although only a part is seen.
// It implements [widget.DirectBoundaryCanvas].
func (c *Canvas) SetDrawBoundariesDirectly(direct bool) {
	c.directBoundaries = direct
}

// DrawsBoundariesDirectly reports what SetDrawBoundariesDirectly set.
func (c *Canvas) DrawsBoundariesDirectly() bool {
	return c.directBoundaries
}

// NewCanvas creates a new Canvas wrapping the given gg.Context.
//
// The width and height specify the canvas dimensions in logical pixels.
// The gg.Context should already be created with matching dimensions.
func NewCanvas(dc *gg.Context, width, height int) *Canvas {
	// NOTE: SetLCDLayout removed — it clears the shared GlyphMask atlas,
	// breaking GPU text in offscreen contexts (RepaintBoundary).
	// LCD layout should be set once at app init if needed.

	return &Canvas{
		dc:             dc,
		width:          width,
		height:         height,
		clipStack:      make([]geometry.Rect, 0, 8),
		currentClip:    geometry.NewRect(0, 0, float32(width), float32(height)),
		transformStack: make([]geometry.Point, 0, 8),
		currentOffset:  geometry.Point{},
	}
}

// Width returns the canvas width in logical pixels.
func (c *Canvas) Width() int {
	return c.width
}

// Height returns the canvas height in logical pixels.
func (c *Canvas) Height() int {
	return c.height
}

// Context returns the underlying gg.Context.
//
// This is provided for advanced use cases where direct access to gg
// functionality is needed. Use with caution as it bypasses Canvas state.
func (c *Canvas) Context() *gg.Context {
	c.drawWhole()
	return c.dc
}

// Clear fills the entire canvas with the given color.
func (c *Canvas) Clear(color widget.Color) {
	c.drawWhole()
	c.dc.ClearWithColor(ToGGColor(color))
}

// DrawRect fills a rectangle with the given color.
func (c *Canvas) DrawRect(r geometry.Rect, color widget.Color) {
	c.drawWhole()
	// Apply current transform
	r = c.applyTransform(r)

	// Skip if outside clip bounds
	if !c.isVisible(r) {
		return
	}

	c.dc.SetRGBA(float64(color.R), float64(color.G), float64(color.B), float64(color.A))
	c.dc.DrawRectangle(
		float64(r.Min.X),
		float64(r.Min.Y),
		float64(r.Width()),
		float64(r.Height()),
	)
	c.dc.Fill()
	c.dc.ClearPath()
}

// FillRectDirect fills a rectangle directly on the CPU pixmap, bypassing the
// GPU shape accelerator. This prevents SDF shapes from being queued on the
// compositor canvas, enabling the non-MSAA blit-only fast path (ADR-016).
func (c *Canvas) FillRectDirect(r geometry.Rect, color widget.Color) {
	c.drawWhole()
	r = c.applyTransform(r)
	if !c.isVisible(r) {
		return
	}
	c.dc.FillRectCPU(
		float64(r.Min.X), float64(r.Min.Y),
		float64(r.Width()), float64(r.Height()),
		gg.RGBA{R: float64(color.R), G: float64(color.G), B: float64(color.B), A: float64(color.A)},
	)
}

// StrokeRect draws the outline of a rectangle.
func (c *Canvas) StrokeRect(r geometry.Rect, color widget.Color, strokeWidth float32) {
	c.drawWhole()
	// Apply current transform
	r = c.applyTransform(r)

	// Skip if outside clip bounds (with stroke width consideration)
	expanded := r.Expand(strokeWidth / 2)
	if !c.isVisible(expanded) {
		return
	}

	c.setOutline(color, strokeWidth)
	c.dc.DrawRectangle(
		float64(r.Min.X),
		float64(r.Min.Y),
		float64(r.Width()),
		float64(r.Height()),
	)
	c.dc.Stroke()
	c.dc.ClearPath()
}

// DrawRoundRect fills a rounded rectangle with the given color.
func (c *Canvas) DrawRoundRect(r geometry.Rect, color widget.Color, radius float32) {
	c.drawWhole()
	// Apply current transform
	r = c.applyTransform(r)

	// Skip if outside clip bounds
	if !c.isVisible(r) {
		return
	}

	c.dc.SetRGBA(float64(color.R), float64(color.G), float64(color.B), float64(color.A))
	c.dc.DrawRoundedRectangle(
		float64(r.Min.X),
		float64(r.Min.Y),
		float64(r.Width()),
		float64(r.Height()),
		float64(radius),
	)
	c.dc.Fill()
	c.dc.ClearPath()
}

// setOutline sets the color and the width of a closed outline. One thinner
// than a pixel of the screen, as at a scale below 1, becomes a fainter one of
// a pixel: gg draws thinner closed paths with a line across them.
func (c *Canvas) setOutline(color widget.Color, width float32) {
	w, a := float64(width), float64(color.A)
	if on := w * c.dc.DeviceScale(); on > 0 && on < 1 {
		w, a = 1.001/c.dc.DeviceScale(), a*on // a bit more, so that rounding keeps it a pixel
	}
	c.dc.SetRGBA(float64(color.R), float64(color.G), float64(color.B), a)
	c.dc.SetLineWidth(w)
}

// StrokeRoundRect draws the outline of a rounded rectangle.
func (c *Canvas) StrokeRoundRect(r geometry.Rect, color widget.Color, radius float32, strokeWidth float32) {
	c.drawWhole()
	// Apply current transform
	r = c.applyTransform(r)

	// Skip if outside clip bounds (with stroke width consideration)
	expanded := r.Expand(strokeWidth / 2)
	if !c.isVisible(expanded) {
		return
	}

	c.setOutline(color, strokeWidth)
	c.dc.DrawRoundedRectangle(
		float64(r.Min.X),
		float64(r.Min.Y),
		float64(r.Width()),
		float64(r.Height()),
		float64(radius),
	)
	c.dc.Stroke()
	c.dc.ClearPath()
}

// DrawCircle fills a circle with the given color.
func (c *Canvas) DrawCircle(center geometry.Point, radius float32, color widget.Color) {
	c.drawWhole()
	// Apply current transform to center
	center = c.applyTransformPoint(center)

	// Create bounding rect for visibility check
	bounds := geometry.NewRect(
		center.X-radius,
		center.Y-radius,
		radius*2,
		radius*2,
	)
	if !c.isVisible(bounds) {
		return
	}

	c.dc.SetRGBA(float64(color.R), float64(color.G), float64(color.B), float64(color.A))
	c.dc.DrawCircle(float64(center.X), float64(center.Y), float64(radius))
	c.dc.Fill()
	c.dc.ClearPath()
}

// StrokeCircle draws the outline of a circle.
func (c *Canvas) StrokeCircle(center geometry.Point, radius float32, color widget.Color, strokeWidth float32) {
	c.drawWhole()
	// Apply current transform to center
	center = c.applyTransformPoint(center)

	// Create bounding rect for visibility check (with stroke consideration)
	bounds := geometry.NewRect(
		center.X-radius-strokeWidth/2,
		center.Y-radius-strokeWidth/2,
		(radius+strokeWidth/2)*2,
		(radius+strokeWidth/2)*2,
	)
	if !c.isVisible(bounds) {
		return
	}

	c.dc.SetRGBA(float64(color.R), float64(color.G), float64(color.B), float64(color.A))
	c.dc.SetLineWidth(float64(strokeWidth))
	c.dc.DrawCircle(float64(center.X), float64(center.Y), float64(radius))
	c.dc.Stroke()
	c.dc.ClearPath()
}

// StrokeArc draws a circular arc outline from startAngle with the given sweep.
// Angles are in radians. startAngle=0 is 3 o'clock, positive is counterclockwise.
// Uses gg.DrawArc which approximates arcs with cubic Bézier curves.
func (c *Canvas) StrokeArc(center geometry.Point, radius float32,
	startAngle, sweepAngle float64, color widget.Color, strokeWidth float32) {
	c.drawWhole()
	if sweepAngle == 0 {
		return
	}

	center = c.applyTransformPoint(center)

	// Visibility check using the arc bounding box (conservative: full circle).
	bounds := geometry.NewRect(
		center.X-radius-strokeWidth/2,
		center.Y-radius-strokeWidth/2,
		(radius+strokeWidth/2)*2,
		(radius+strokeWidth/2)*2,
	)
	if !c.isVisible(bounds) {
		return
	}

	c.dc.SetRGBA(float64(color.R), float64(color.G), float64(color.B), float64(color.A))
	c.dc.SetLineWidth(float64(strokeWidth))
	// gg.DrawArc takes absolute start and end angles.
	c.dc.DrawArc(float64(center.X), float64(center.Y), float64(radius),
		startAngle, startAngle+sweepAngle)
	c.dc.Stroke()
	c.dc.ClearPath()
}

// StrokeArcStyled draws a circular arc with the specified line cap style.
func (c *Canvas) StrokeArcStyled(center geometry.Point, radius float32,
	startAngle, sweepAngle float64, color widget.Color, strokeWidth float32, lineCap widget.LineCap) {
	c.drawWhole()
	if sweepAngle == 0 {
		return
	}

	center = c.applyTransformPoint(center)

	bounds := geometry.NewRect(
		center.X-radius-strokeWidth/2,
		center.Y-radius-strokeWidth/2,
		(radius+strokeWidth/2)*2,
		(radius+strokeWidth/2)*2,
	)
	if !c.isVisible(bounds) {
		return
	}

	c.dc.SetRGBA(float64(color.R), float64(color.G), float64(color.B), float64(color.A))
	c.dc.SetLineWidth(float64(strokeWidth))
	oldCap := c.dc.GetStroke().Cap
	c.dc.SetLineCap(toGGLineCap(lineCap))
	c.dc.DrawArc(float64(center.X), float64(center.Y), float64(radius),
		startAngle, startAngle+sweepAngle)
	c.dc.Stroke()
	c.dc.ClearPath()
	c.dc.SetLineCap(oldCap)
}

// DrawLine draws a line between two points.
func (c *Canvas) DrawLine(from, to geometry.Point, color widget.Color, strokeWidth float32) {
	c.drawWhole()
	// Apply current transform
	from = c.applyTransformPoint(from)
	to = c.applyTransformPoint(to)

	// Create bounding rect for visibility check
	bounds := geometry.FromMinMax(from, to).Expand(strokeWidth / 2)
	if !c.isVisible(bounds) {
		return
	}

	c.dc.SetRGBA(float64(color.R), float64(color.G), float64(color.B), float64(color.A))
	c.dc.SetLineWidth(float64(strokeWidth))
	c.dc.DrawLine(float64(from.X), float64(from.Y), float64(to.X), float64(to.Y))
	c.dc.Stroke()
	c.dc.ClearPath()
}

// PushClip pushes a clipping rectangle onto the clip stack.
//
// All subsequent drawing operations will be clipped to this rectangle
// intersected with any parent clip rectangles.
func (c *Canvas) PushClip(r geometry.Rect) {
	// Apply current transform to clip rect
	r = c.applyTransform(r)

	// Save current clip bounds
	c.clipStack = append(c.clipStack, c.currentClip)

	// Compute new clip as intersection with current
	c.currentClip = c.currentClip.Intersection(r)

	// Set clip on gg context. Currently gg uses this for CPU-side
	// ClipCoverage masking. Once gg implements GPU scissor rect (Phase 1),
	// this will also drive hardware scissor for GPU rendering.
	c.dc.Push()
	clip := c.currentClip
	c.dc.ClipRect(float64(clip.Min.X), float64(clip.Min.Y),
		float64(clip.Width()), float64(clip.Height()))
	c.recordClip(clip, 0)
}

// PushClipRoundRect pushes a rounded rectangle clipping region.
//
// Uses gg.ClipRoundRect which activates GPU SDF-based clipping for
// rounded rectangles. All subsequent draw operations will be clipped
// to the rounded rect shape.
func (c *Canvas) PushClipRoundRect(r geometry.Rect, radius float32) {
	r = c.applyTransform(r)
	c.clipStack = append(c.clipStack, c.currentClip)
	c.currentClip = c.currentClip.Intersection(r)

	c.dc.Push()
	c.dc.ClipRoundRect(
		float64(r.Min.X), float64(r.Min.Y),
		float64(r.Width()), float64(r.Height()),
		float64(radius),
	)
	c.recordClip(r, radius)
}

// PopClip removes the most recently pushed clipping region.
//
// Must be called for each PushClip or PushClipRoundRect call.
func (c *Canvas) PopClip() {
	if len(c.clipStack) == 0 {
		return
	}

	// Restore previous clip bounds
	lastIdx := len(c.clipStack) - 1
	c.currentClip = c.clipStack[lastIdx]
	c.clipStack = c.clipStack[:lastIdx]

	// Restore gg context state
	c.dc.Pop()
	if c.frame != nil && c.frame.clip != nil {
		c.frame.clip = c.frame.clip.outer
	}
}

// PushTransform pushes a translation transform onto the transform stack.
//
// All subsequent drawing operations will be offset by the given point.
func (c *Canvas) PushTransform(offset geometry.Point) {
	// Save current offset
	c.transformStack = append(c.transformStack, c.currentOffset)

	// Add new offset to current cumulative offset
	c.currentOffset = c.currentOffset.Add(offset)
}

// PopTransform removes the most recently pushed transform.
//
// Must be called for each PushTransform call.
func (c *Canvas) PopTransform() {
	if len(c.transformStack) == 0 {
		return
	}

	// Restore previous offset
	lastIdx := len(c.transformStack) - 1
	c.currentOffset = c.transformStack[lastIdx]
	c.transformStack = c.transformStack[:lastIdx]
}

// ClipBounds returns the current clip bounds.
//
// This is useful for widgets that want to optimize drawing by skipping
// elements outside the visible area.
func (c *Canvas) ClipBounds() geometry.Rect {
	return c.currentClip
}

// TransformOffset returns the current cumulative transform offset.
//
// This is useful for converting between local and global coordinates.
func (c *Canvas) TransformOffset() geometry.Point {
	return c.currentOffset
}

// ScreenOriginBase returns the screen-space base offset for this canvas.
// For the main window canvas this is (0,0).
func (c *Canvas) ScreenOriginBase() geometry.Point { return c.screenOriginBase }

// SetScreenOriginBase sets where the canvas is in the window, if it is a
// picture inside of it.
func (c *Canvas) SetScreenOriginBase(p geometry.Point) { c.screenOriginBase = p }

// ClipDepth returns the current depth of the clip stack.
func (c *Canvas) ClipDepth() int {
	return len(c.clipStack)
}

// TransformDepth returns the current depth of the transform stack.
func (c *Canvas) TransformDepth() int {
	return len(c.transformStack)
}

// Reset clears the clip and transform stacks, restoring initial state.
func (c *Canvas) Reset() {
	c.clipStack = c.clipStack[:0]
	c.currentClip = geometry.NewRect(0, 0, float32(c.width), float32(c.height))
	c.transformStack = c.transformStack[:0]
	c.currentOffset = geometry.Point{}
}

// default font sources, loaded lazily.
var (
	defaultFontsOnce sync.Once
	defaultRegular   *text.FontSource
	defaultBold      *text.FontSource
)

func ensureDefaultFonts() {
	defaultFontsOnce.Do(func() {
		defaultRegular, _ = text.NewFontSource(fonts.InterRegular)
		defaultBold, _ = text.NewFontSource(fonts.InterBold)
	})
}

// SetTextFonts implements [widget.TextFontSetter].
func (c *Canvas) SetTextFonts(f widget.TextFonts) { c.textFonts = f }

// TextFonts implements [widget.TextFontSetter].
func (c *Canvas) TextFonts() widget.TextFonts { return c.textFonts }

// DrawText draws text within the given bounding rectangle, in the family and
// with the fallback of [Canvas.TextFonts].
func (c *Canvas) DrawText(s string, bounds geometry.Rect, fontSize float32, color widget.Color, bold bool, align widget.TextAlign) {
	c.drawWhole()
	c.DrawStyledText(s, bounds, widget.TextStyle{FontSize: fontSize, Bold: bold, Color: color, Align: align})
}

// MeasureText returns the width in pixels of the given text string
// when rendered at the specified font size and weight.
func (c *Canvas) MeasureText(s string, fontSize float32, bold bool) float32 {
	return c.MeasureStyledText(s, widget.TextStyle{FontSize: fontSize, Bold: bold})
}

// CaretOffsets implements [widget.TextCaretPositioner]. It returns the caret
// offset before each rune of s plus a final entry after the last rune, taken
// from the shaped form of the whole string so the caret agrees with the glyphs
// this canvas draws.
func (c *Canvas) CaretOffsets(s string, fontSize float32, bold bool) []float32 {
	return resolveTextFaces(widget.TextStyle{FontSize: fontSize, Bold: bold}, c.textFonts).caretOffsets(s)
}

// RuneBoxes implements [widget.TextBoxPositioner].
func (c *Canvas) RuneBoxes(s string, style widget.TextStyle) ([]widget.RuneBox, float32, bool) {
	return resolveTextFaces(style, c.textFonts).runeBoxes(s)
}

// DrawStyledText draws text within the given bounding rectangle using
// fonts resolved from the global [FontRegistry]. This enables rendering
// with custom fonts (CJK, icon fonts, etc.) loaded via the plugin system.
//
// An empty FontFamily means the one in [Canvas.TextFonts]. If no family is
// chosen or it is not registered, the default Inter font is used.
//
// With a custom shaper installed (text.SetShaper), the shaped glyphs are drawn.
func (c *Canvas) DrawStyledText(s string, bounds geometry.Rect, style widget.TextStyle) {
	c.drawWhole()
	if s == "" {
		return
	}

	bounds = c.applyTransform(bounds)
	if !c.isVisible(bounds) {
		return
	}

	faces := resolveTextFaces(style, c.textFonts)
	if faces.face == nil {
		return
	}
	runs, rtl := faces.lineRuns(s)
	x, baseline := faces.origin(float64(bounds.Min.X), float64(bounds.Min.Y),
		float64(bounds.Width()), float64(bounds.Height()), drawnWidth(runs), style.Align.Resolve(rtl))

	c.dc.SetRGBA(float64(style.Color.R), float64(style.Color.G), float64(style.Color.B), float64(style.Color.A))
	shaped := customShaper()
	for i, run := range runs {
		c.dc.SetFont(run.face)
		if shaped {
			c.drawShaped(run, x, baseline)
		} else {
			c.dc.DrawString(run.text, x, baseline)
		}
		if i < len(runs)-1 {
			x += run.drawnWidth()
		}
	}
}

// drawShaped draws the glyphs the installed shaper produces for a run.
func (c *Canvas) drawShaped(run textRun, x, baseline float64) {
	c.dc.DrawShapedGlyphs(text.Shape(run.text, run.face), run.face, x, baseline)

	// Unlike DrawString, DrawShapedGlyphs does not report damage.
	m := run.face.Metrics()
	c.dc.TrackDamageRect(image.Rect(
		int(math.Floor(x)), int(math.Floor(baseline-m.Ascent)),
		int(math.Ceil(x+run.shapedWidth()))+1, int(math.Ceil(baseline+m.Descent))+1,
	))
}

// drawnWidth returns the width [Canvas] paints the runs with.
func drawnWidth(runs []textRun) float64 {
	var w float64
	for _, run := range runs {
		w += run.drawnWidth()
	}
	return w
}

// MeasureStyledText returns the width in pixels of the given text string
// when rendered with the specified [widget.TextStyle]. Fonts are resolved as
// [Canvas.DrawStyledText] does.
func (c *Canvas) MeasureStyledText(s string, style widget.TextStyle) float32 {
	if s == "" {
		return 0
	}
	faces := resolveTextFaces(style, c.textFonts)
	if faces.face == nil {
		return float32(len([]rune(s))) * style.FontSize * approxCharWidthRatio
	}
	runs, _ := faces.lineRuns(s)
	return float32(drawnWidth(runs))
}

// DrawImage draws an image at the specified position.
//
// The image is composited using source-over blending via gg.DrawImage.
// The position is adjusted by the current transform offset and snapped
// to the pixel grid.
func (c *Canvas) DrawImage(img image.Image, at geometry.Point) {
	c.drawWhole()
	if img == nil {
		return
	}

	// Apply current transform and snap to pixel grid.
	at = c.applyTransformPoint(at)

	// Create bounding rect for visibility check.
	bounds := img.Bounds()
	imgW := float32(bounds.Dx())
	imgH := float32(bounds.Dy())
	drawRect := geometry.NewRect(at.X, at.Y, imgW, imgH)
	if !c.isVisible(drawRect) {
		return
	}

	c.dc.DrawImage(c.imageBuf(img), float64(at.X), float64(at.Y))
}

// imageBuf copies an image into the form that gg draws. Without a GPU, gg
// takes the pixels for straight alpha, whatever the format says, and paints
// translucent ones of an *image.RGBA too dark.
func (c *Canvas) imageBuf(img image.Image) *gg.ImageBuf {
	if rgba, ok := img.(*image.RGBA); ok && c.dc.GPURenderContext() == nil {
		img = &image.NRGBA{Pix: straightAlpha(rgba.Pix), Stride: rgba.Stride, Rect: rgba.Rect}
	}
	return gg.ImageBufFromImage(img)
}

// straightAlpha returns premultiplied pixels with straight alpha: a copy, or
// the same ones if none is translucent.
func straightAlpha(pix []byte) []byte {
	first := 3
	for first < len(pix) && (pix[first] == 0 || pix[first] == 255) {
		first += 4
	}
	if first >= len(pix) {
		return pix
	}
	out := slices.Clone(pix)
	for i := first; i < len(out); i += 4 {
		if a := uint32(out[i]); a != 0 && a != 255 {
			p := out[i-3 : i : i]
			for j, v := range p {
				p[j] = uint8(min((uint32(v)*255+a/2)/a, 255))
			}
		}
	}
	return out
}

// DeviceScale returns how many pixels of the display a point has.
func (c *Canvas) DeviceScale() float32 { return float32(c.dc.DeviceScale()) }

// DrawScaledImage draws an image with scale pixels for each point, its corner
// on the pixel of the display nearest to at.
func (c *Canvas) DrawScaledImage(img image.Image, at geometry.Point, scale float32) {
	c.drawWhole()
	if img == nil || scale <= 0 {
		return
	}
	r := scaledImageRect(img, at.Add(c.currentOffset), scale, c.DeviceScale())
	if !c.isVisible(r) {
		return
	}
	size := img.Bounds().Size()
	c.dc.DrawImageEx(c.imageBuf(img), gg.DrawImageOptions{
		X: snapTo(r.Min.X, c.DeviceScale()), Y: snapTo(r.Min.Y, c.DeviceScale()),
		DstWidth: float64(size.X) / float64(scale), DstHeight: float64(size.Y) / float64(scale),
		Interpolation: gg.InterpNearest,
	})
	// On a GPU, gg does not report the damage.
	c.dc.TrackDamageRect(image.Rect(
		int(math.Floor(float64(r.Min.X))), int(math.Floor(float64(r.Min.Y))),
		int(math.Ceil(float64(r.Max.X))), int(math.Ceil(float64(r.Max.Y))),
	))
}

// scaledImageRect returns where an image of scale pixels for each point is
// drawn if its corner is snapped to the pixels of the display.
func scaledImageRect(img image.Image, at geometry.Point, scale, device float32) geometry.Rect {
	size := img.Bounds().Size()
	return geometry.NewRect(float32(snapTo(at.X, device)), float32(snapTo(at.Y, device)), float32(size.X)/scale, float32(size.Y)/scale)
}

// snapTo returns the nearest place that is on a whole pixel of the display. A
// half goes up, also below zero, so that places that are whole pixels apart
// stay so.
func snapTo(v, device float32) float64 {
	return math.Floor(float64(v)*float64(device)+.5) / float64(device)
}

// DrawGPUTexture composites a pre-existing GPU texture view as a textured quad
// at the given position. The texture is drawn with dimensions width x height.
//
// This is the GPU layer compositing path used by RepaintBoundary — zero CPU
// readback, zero pixel upload. The view must originate from the same GPU device
// (typically obtained via gg.Context.CreateOffscreenTexture).
//
// The position is adjusted by the current transform offset and snapped to the
// pixel grid, consistent with DrawImage behavior.
func (c *Canvas) DrawGPUTexture(view gpucontext.TextureView, x, y float64, width, height int) {
	c.drawWhole()
	// Apply canvas transform offset.
	offset := c.currentOffset
	x += float64(offset.X)
	y += float64(offset.Y)

	// Snap to pixel grid.
	x = math.Round(x)
	y = math.Round(y)

	c.dc.DrawGPUTexture(view, x, y, width, height)
}

// snapF rounds a float32 to the nearest integer for pixel-perfect rendering.
// Sub-pixel coordinates cause blurry lines, asymmetric AA on circles, and
// fuzzy text. Snapping to the pixel grid eliminates these artifacts.
func snapF(v float32) float32 {
	return float32(math.Round(float64(v)))
}

// applyTransform applies the current transform offset to a rectangle
// and snaps the result to the pixel grid for crisp rendering.
func (c *Canvas) applyTransform(r geometry.Rect) geometry.Rect {
	r = r.Translate(c.currentOffset)
	r.Min.X = snapF(r.Min.X)
	r.Min.Y = snapF(r.Min.Y)
	r.Max.X = snapF(r.Max.X)
	r.Max.Y = snapF(r.Max.Y)
	return r
}

// applyTransformPoint applies the current transform offset to a point
// and snaps the result to the pixel grid for crisp rendering.
func (c *Canvas) applyTransformPoint(p geometry.Point) geometry.Point {
	p = p.Add(c.currentOffset)
	p.X = snapF(p.X)
	p.Y = snapF(p.Y)
	return p
}

// isVisible returns true if the rectangle intersects with the current clip bounds.
func (c *Canvas) isVisible(r geometry.Rect) bool {
	return c.currentClip.Intersects(r)
}

// FillSVGPath fills an SVG path within the given bounds.
func (c *Canvas) FillSVGPath(svgData string, viewBox float32, bounds geometry.Rect, color widget.Color) {
	c.drawWhole()
	if svgData == "" || viewBox <= 0 {
		return
	}

	bounds = c.applyTransform(bounds)
	if !c.isVisible(bounds) {
		return
	}

	path, err := gg.ParseSVGPath(svgData)
	if err != nil {
		return
	}

	// Scale path to fit bounds.
	scale := float64(bounds.Width()) / float64(viewBox)
	scaleY := float64(bounds.Height()) / float64(viewBox)
	if scaleY < scale {
		scale = scaleY
	}

	c.dc.Push()
	c.dc.Translate(float64(bounds.Min.X), float64(bounds.Min.Y))
	c.dc.Scale(scale, scale)
	c.dc.SetRGBA(float64(color.R), float64(color.G), float64(color.B), float64(color.A))
	c.dc.SetFillRule(gg.FillRuleEvenOdd)
	c.dc.FillPath(path)
	c.dc.Pop()
}

// ReplayScene renders a previously recorded scene display list into
// this canvas. The scene commands are decoded and routed through gg.Context's
// GPU accelerator, which auto-selects GPU or CPU rendering per shape.
//
// This is the retained-mode replay path (ADR-007): RepaintBoundary caches
// child drawing as a scene.Scene and replays it on cache hit instead of
// re-executing child.Draw().
func (c *Canvas) ReplayScene(s widget.SceneCache) {
	if s == nil {
		return
	}
	sc, ok := s.(*scene.Scene)
	if !ok || sc.IsEmpty() {
		return
	}
	// Apply current canvas offset so the scene renders at the correct
	// position within the parent. The scene was recorded in local
	// coordinates (0,0 based by SceneCanvas). We translate the gg.Context
	// to the current offset before replay, then restore after.
	//
	// We don't use GPUSceneRenderer here because it calls dc.Identity()
	// on TagTransform, which resets the parent transform. Instead, use
	// scene.Renderer (tile-parallel with GPU auto-select) which renders
	// the scene to a pixmap, then blit the result.
	//
	// For now, use the direct GPU renderer with Push/Pop + Translate
	// to position the scene output correctly.
	c.dc.Push()
	defer c.dc.Pop()
	// On whole pixels of the display, or pictures in the scene would blur.
	c.dc.Translate(snapTo(c.currentOffset.X, c.DeviceScale()), snapTo(c.currentOffset.Y, c.DeviceScale()))
	if r := c.frame; r != nil {
		r.scenes = append(r.scenes, frameScene{sc, c.dc.GetTransform(), r.clip})
		return
	}
	c.renderScene(sc)
}

// renderScene draws a scene where the context is.
func (c *Canvas) renderScene(sc *scene.Scene) {
	if c.dc.GPURenderContext() == nil {
		// As in imageBuf. The scene gets its own pixels back.
		images := sc.Images()
		defer copy(images, slices.Clone(images))
		for i, img := range images {
			if img != nil {
				images[i] = &scene.Image{Width: img.Width, Height: img.Height, Data: straightAlpha(img.Data)}
			}
		}
	}
	renderer := scene.NewGPUSceneRenderer(c.dc)
	_ = renderer.RenderScene(sc)
}

// SetDamageTracking enables or disables damage tracking on the underlying gg.Context.
// Implements widget.DamageController for retained-mode optimization.
func (c *Canvas) SetDamageTracking(enabled bool) {
	c.dc.SetDamageTracking(enabled)
}

// RenderSVG renders full SVG XML within the given bounds with color override.
// Uses gg/svg.Document.RenderToWithColor to draw directly into the gg.Context.
// Documents are parsed once, see [iconCache].
func (c *Canvas) RenderSVG(svgXML []byte, bounds geometry.Rect, color widget.Color) {
	c.drawWhole()
	if len(svgXML) == 0 {
		return
	}

	bounds = c.applyTransform(bounds)
	if !c.isVisible(bounds) {
		return
	}

	doc := globalIconCache.getDoc(svgXML)
	if doc == nil {
		return
	}

	r8, g8, b8, a8 := color.RGBA8()
	svgColor := stdcolor.NRGBA{R: r8, G: g8, B: b8, A: a8}
	doc.RenderToWithColor(c.dc, float64(bounds.Min.X), float64(bounds.Min.Y),
		float64(bounds.Width()), float64(bounds.Height()), svgColor)
}

// SetTextMode sets the text rendering strategy on the underlying gg.Context.
// Implements widget.TextModeController.
func (c *Canvas) SetTextMode(mode widget.TextMode) {
	c.drawWhole()
	c.dc.SetTextMode(gg.TextMode(mode))
}

// TextMode returns the current text rendering strategy.
// Implements widget.TextModeController.
func (c *Canvas) TextMode() widget.TextMode {
	return widget.TextMode(c.dc.TextMode())
}

// toGGLineCap converts widget.LineCap to gg.LineCap.
func toGGLineCap(lc widget.LineCap) gg.LineCap {
	switch lc {
	case widget.LineCapRound:
		return gg.LineCapRound
	case widget.LineCapSquare:
		return gg.LineCapSquare
	default:
		return gg.LineCapButt
	}
}

// Verify Canvas implements widget.Canvas.
var _ widget.Canvas = (*Canvas)(nil)

// Verify Canvas implements widget.ArcStroker.
var _ widget.ArcStroker = (*Canvas)(nil)

// Verify Canvas implements widget.StyledTextDrawer.
var _ widget.StyledTextDrawer = (*Canvas)(nil)

// Verify Canvas implements widget.TextFontSetter.
var _ widget.TextFontSetter = (*Canvas)(nil)
