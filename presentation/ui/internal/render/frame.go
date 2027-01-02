package render

import (
	"encoding/binary"
	"hash/maphash"
	"image"
	"math"
	"slices"

	gg "github.com/trogonengine/canvas"
	"github.com/trogonengine/canvas/scene"
	"github.com/trogonengine/canvas/text"
	"github.com/trogonengine/trogon/presentation/ui/geometry"
	"github.com/trogonengine/trogon/presentation/ui/widget"
)

// Frames remembers what the last frame drew, so that the next one can draw
// only where it differs. It serves a canvas in memory: see
// [Canvas.BeginFrame].
type Frames struct {
	last       []drawnCommand
	valid      bool
	size       image.Point
	background widget.Color

	seed   maphash.Seed
	buf    []byte
	glyphs map[glyphKey]text.Rect
}

// NewFrames returns a memory of no frame: the first one is drawn whole.
func NewFrames() *Frames {
	return &Frames{seed: maphash.MakeSeed(), glyphs: map[glyphKey]text.Rect{}}
}

// drawnCommand identifies what a command draws. Two frames that share a
// command and all it lies on have the same pixels where it is.
type drawnCommand struct {
	hash   uint64
	bounds image.Rectangle // in pixels, of all it can touch
}

type glyphKey struct {
	source *text.FontSource
	glyph  text.GlyphID
}

// glyphEm is the size at which the bounds of glyphs are kept.
const glyphEm = 1000

const (
	// maxFrameRects is how many places a frame redraws separately. More of
	// them are joined.
	maxFrameRects = 8
	// frameMargin is how many pixels around a changed place are drawn again
	// but not used, so that the edge of the clip never shows.
	frameMargin = 2
)

// frameRecord is a frame that has not been drawn yet.
type frameRecord struct {
	frames     *Frames
	background widget.Color
	scenes     []frameScene
	clip       *frameClip // of the next scene
}

type frameScene struct {
	scene  *scene.Scene
	matrix gg.Matrix
	clip   *frameClip
}

// frameClip is a clip inside of another. A nil clip is the whole canvas.
type frameClip struct {
	outer  *frameClip
	depth  int
	matrix gg.Matrix
	path   *gg.Path // nil for a rectangle
	x, y   float64
	w, h   float64
	radius float64
	hash   uint64
	bounds geometry.Rect // in pixels, with those of outer

	// A clip that is not a rectangle is kept as a mask, which begins at the
	// corner of the clip around it. To have the same mask, what is drawn of
	// a frame begins at the same part of a pixel.
	soft   bool            // it, or one around it, has a mask
	corner gg.Point        // in pixels, of what is inside of all rectangles
	masks  []gg.Point      // the corners at which masks up to here begin
	uneven image.Rectangle // of the outermost one that ends inside of a pixel
}

// pixelPart is a place in a pixel, from 0 to 1, along each axis.
type pixelPart struct{ x, y axisPart }

type axisPart struct {
	at    float64
	known bool // or any will do
	mixed bool // there are several
}

func (p axisPart) join(o axisPart) axisPart {
	if !p.known {
		return o
	}
	p.mixed = p.mixed || o.known && (o.mixed || o.at != p.at)
	return p
}

// before returns the last place before v that is in this part of a pixel.
func (p axisPart) before(v int) float64 { return p.at + math.Floor(float64(v)-p.at) }

func (p pixelPart) join(o pixelPart) pixelPart { return pixelPart{p.x.join(o.x), p.y.join(o.y)} }

func (p pixelPart) mixed() bool { return p.x.mixed || p.y.mixed }

// part returns where in a pixel the drawing of a place has to begin to have
// the masks of the whole frame. Those that begin inside of it do so anyway.
func (k *frameClip) part(at image.Rectangle) (p pixelPart) {
	if k == nil || !k.soft {
		return p
	}
	for _, m := range k.masks {
		p = p.join(partOf(m, at))
	}
	return p.join(partOf(k.corner, at))
}

func partOf(m gg.Point, at image.Rectangle) (p pixelPart) {
	if m.X < float64(at.Min.X-1) {
		p.x = axisPart{at: m.X - math.Floor(m.X), known: true}
	}
	if m.Y < float64(at.Min.Y-1) {
		p.y = axisPart{at: m.Y - math.Floor(m.Y), known: true}
	}
	return p
}

type frameCommandKind uint8

const (
	frameFill frameCommandKind = iota
	frameRoundRect
	frameStroke
	frameText
	frameImage
	frameLayer
)

// frameCommand is one command of a scene with all the state it needs.
type frameCommand struct {
	drawnCommand
	kind      frameCommandKind
	matrix    gg.Matrix
	clip      *frameClip
	antiAlias bool
	color     gg.RGBA
	evenOdd   bool
	path      *gg.Path
	rect      scene.Rect
	radius    float64
	stroke    scene.StrokeStyle
	font      *text.FontSource
	fontSize  float64
	glyphs    []text.ShapedGlyph
	x, y      float64
	image     *scene.Image
	place     scene.Affine
	blend     gg.BlendMode
	alpha     float64
	inside    []frameCommand
}

func (cmd *frameCommand) part(at image.Rectangle) pixelPart {
	p := cmd.clip.part(at)
	for i := range cmd.inside {
		p = p.join(cmd.inside[i].part(at))
	}
	return p
}

// BeginFrame starts a frame on background. What is drawn until [Canvas.EndFrame]
// may wait until then. A canvas that draws with a GPU cannot do this.
func (c *Canvas) BeginFrame(f *Frames, background widget.Color) {
	c.frame = &frameRecord{frames: f, background: background}
}

// EndFrame draws the frame. If whole is false, only the pixels in changed are
// those of the frame, and all others are as in the frame before: the canvas
// does not hold them.
func (c *Canvas) EndFrame() (changed []image.Rectangle, whole bool) {
	r := c.frame
	if r == nil { // something had to be drawn at once
		return nil, true
	}
	f := r.frames
	size := image.Pt(c.dc.PixelWidth(), c.dc.PixelHeight())
	commands, ok := c.commands(r)
	if ok && f.valid && f.size == size && f.background == r.background {
		if changed, ok = f.changes(commands, image.Rectangle{Max: size}); ok {
			c.frame = nil
			for _, at := range changed {
				c.drawPart(r, commands, at)
			}
			f.keep(commands)
			return changed, false
		}
		ok = true
	}
	c.drawWhole()
	if ok {
		f.keep(commands)
		f.valid, f.size, f.background = true, size, r.background
	}
	return nil, true
}

func (f *Frames) keep(commands []frameCommand) {
	f.last = f.last[:0]
	for i := range commands {
		f.last = append(f.last, commands[i].drawnCommand)
	}
}

// drawWhole draws what waits, and all that follows at once. Every method that
// draws other than by replaying a scene calls it first.
func (c *Canvas) drawWhole() {
	r := c.frame
	if r == nil {
		return
	}
	c.frame = nil
	r.frames.valid = false
	c.Clear(r.background)
	if len(r.scenes) == 0 {
		return
	}
	c.dc.Push()
	for _, s := range r.scenes {
		c.dc.Push()
		c.dc.ResetClip()
		c.clipTo(s.clip)
		c.dc.SetTransform(s.matrix)
		c.renderScene(s.scene)
		c.dc.Pop()
	}
	c.dc.Pop()
}

// clipTo clips to what clip has inside of the clips there are.
func (c *Canvas) clipTo(clip *frameClip) {
	if clip == nil {
		return
	}
	c.clipTo(clip.outer)
	c.pushFrameClip(clip)
}

func (c *Canvas) pushFrameClip(clip *frameClip) {
	c.dc.SetTransform(clip.matrix)
	switch {
	case clip.path != nil:
		c.dc.DrawPath(clip.path)
		c.dc.Clip()
		c.dc.ClearPath()
	case clip.radius > 0:
		c.dc.ClipRoundRect(clip.x, clip.y, clip.w, clip.h, clip.radius)
	default:
		c.dc.ClipRect(clip.x, clip.y, clip.w, clip.h)
	}
}

// drawPart draws the frame at a place, and maybe a little around it.
func (c *Canvas) drawPart(r *frameRecord, commands []frameCommand, at image.Rectangle) {
	scale := c.dc.DeviceScale()
	around := at.Inset(-frameMargin)
	c.dc.Push()
	defer c.dc.Pop()
	c.dc.Identity()
	c.dc.ResetClip()
	c.dc.FillRectCPU(float64(around.Min.X)/scale, float64(around.Min.Y)/scale,
		float64(around.Dx())/scale, float64(around.Dy())/scale, ToGGColor(r.background))
	for len(commands) > 0 {
		n := 0
		var part pixelPart
		for ; n < len(commands); n++ {
			if !commands[n].bounds.Overlaps(around) {
				continue
			}
			own := commands[n].part(at)
			next := part.join(own)
			if next.mixed() && !own.mixed() && !part.mixed() {
				break
			}
			part = next
		}
		// At least one pixel more than at, from the same part of a pixel.
		x, y := part.x.before(at.Min.X-1), part.y.before(at.Min.Y-1)
		w, h := math.Ceil(float64(at.Max.X+1)-x), math.Ceil(float64(at.Max.Y+1)-y)
		c.dc.Push()
		c.dc.Identity()
		c.dc.ClipRect(x/scale, y/scale, w/scale, h/scale)
		c.drawCommands(commands[:n], nil, around)
		c.dc.Pop()
		commands = commands[n:]
	}
}

// drawCommands draws the commands that reach into at. The clip there is
// belongs to outside.
func (c *Canvas) drawCommands(commands []frameCommand, outside *frameClip, at image.Rectangle) {
	current := outside
	pops := 0
	for i := range commands {
		cmd := &commands[i]
		if !cmd.bounds.Overlaps(at) {
			continue
		}
		for current != outside && !current.holds(cmd.clip) {
			c.dc.Pop()
			pops--
			current = current.outer
		}
		pops += c.enterClips(current, cmd.clip)
		current = cmd.clip
		c.drawCommand(cmd, at)
	}
	for ; pops > 0; pops-- {
		c.dc.Pop()
	}
}

// enterClips adds the clips of to that are inside of from, and returns how
// many.
func (c *Canvas) enterClips(from, to *frameClip) int {
	if to == from || to == nil {
		return 0
	}
	n := c.enterClips(from, to.outer)
	c.dc.Push()
	c.pushFrameClip(to)
	return n + 1
}

// holds reports whether o is this clip or inside of it.
func (k *frameClip) holds(o *frameClip) bool {
	for o != nil && o.depth > k.depth {
		o = o.outer
	}
	return o == k
}

func (c *Canvas) drawCommand(cmd *frameCommand, at image.Rectangle) {
	dc := c.dc
	dc.SetTransform(cmd.matrix)
	dc.SetAntiAlias(cmd.antiAlias)
	dc.SetRGBA(cmd.color.R, cmd.color.G, cmd.color.B, cmd.color.A)
	dc.SetFillRule(gg.FillRuleNonZero)
	if cmd.evenOdd {
		dc.SetFillRule(gg.FillRuleEvenOdd)
	}
	switch cmd.kind {
	case frameFill:
		_ = dc.FillPath(cmd.path)
	case frameRoundRect:
		r := cmd.rect
		dc.DrawRoundedRectangle(float64(r.MinX), float64(r.MinY), float64(r.MaxX-r.MinX), float64(r.MaxY-r.MinY), cmd.radius)
		_ = dc.Fill()
	case frameStroke:
		dc.SetLineWidth(float64(cmd.stroke.Width))
		dc.SetLineCap(gg.LineCap(cmd.stroke.Cap))
		dc.SetLineJoin(gg.LineJoin(cmd.stroke.Join))
		dc.SetMiterLimit(float64(cmd.stroke.MiterLimit))
		_ = dc.StrokePath(cmd.path)
	case frameText:
		dc.DrawShapedGlyphs(cmd.glyphs, cmd.font.Face(cmd.fontSize), cmd.x, cmd.y)
	case frameImage:
		img := cmd.image
		buf := gg.ImageBufFromImage(&image.RGBA{Pix: straightAlpha(img.Data), Stride: img.Width * 4, Rect: image.Rect(0, 0, img.Width, img.Height)})
		dc.DrawImageEx(buf, gg.DrawImageOptions{
			X: float64(cmd.place.C), Y: float64(cmd.place.F),
			DstWidth:  math.Abs(float64(cmd.place.A) * float64(img.Width)),
			DstHeight: math.Abs(float64(cmd.place.E) * float64(img.Height)),
		})
	case frameLayer:
		dc.PushLayer(cmd.blend, cmd.alpha)
		c.drawCommands(cmd.inside, cmd.clip, at)
		dc.PopLayer()
	}
}

// commands returns what the scenes of the frame draw, or false if they have
// something that is not known here.
func (c *Canvas) commands(r *frameRecord) ([]frameCommand, bool) {
	p := frameParser{f: r.frames, scale: c.dc.DeviceScale(), canvas: image.Rect(0, 0, c.dc.PixelWidth(), c.dc.PixelHeight())}
	var all []frameCommand
	for _, s := range r.scenes {
		enc := s.scene.Encoding()
		if enc == nil || len(enc.Tags()) == 0 {
			continue
		}
		p.scene, p.dec = s.scene, scene.NewDecoder(enc)
		p.state = frameState{matrix: s.matrix, clip: s.clip, antiAlias: true}
		p.base = s.matrix
		p.saved = p.saved[:0]
		p.path = gg.NewPath()
		commands, ok := p.parse(all, false)
		if !ok {
			return nil, false
		}
		all = commands
	}
	return all, true
}

type frameState struct {
	matrix    gg.Matrix
	clip      *frameClip
	antiAlias bool
}

type frameParser struct {
	f      *Frames
	scale  float64
	canvas image.Rectangle
	scene  *scene.Scene
	dec    *scene.Decoder
	base   gg.Matrix
	path   *gg.Path
	state  frameState
	saved  []frameState
}

// parse appends the commands up to the end of the scene, or of the layer. It
// follows [scene.GPUSceneRenderer.RenderScene].
func (p *frameParser) parse(out []frameCommand, layer bool) ([]frameCommand, bool) { //nolint:gocyclo,gocognit,cyclop // one case for each tag
	d := p.dec
	depth := len(p.saved)
	for d.Next() {
		switch d.Tag() {
		case scene.TagTransform:
			a := d.Transform()
			p.state.matrix = p.base.Multiply(gg.Matrix{
				A: float64(a.A), B: float64(a.B), C: float64(a.C),
				D: float64(a.D), E: float64(a.E), F: float64(a.F),
			})
		case scene.TagBeginPath:
			p.path = gg.NewPath()
		case scene.TagMoveTo:
			x, y := d.MoveTo()
			p.path.MoveTo(float64(x), float64(y))
		case scene.TagLineTo:
			x, y := d.LineTo()
			p.path.LineTo(float64(x), float64(y))
		case scene.TagQuadTo:
			cx, cy, x, y := d.QuadTo()
			p.path.QuadraticTo(float64(cx), float64(cy), float64(x), float64(y))
		case scene.TagCubicTo:
			c1x, c1y, c2x, c2y, x, y := d.CubicTo()
			p.path.CubicTo(float64(c1x), float64(c1y), float64(c2x), float64(c2y), float64(x), float64(y))
		case scene.TagClosePath:
			p.path.Close()
		case scene.TagEndPath:
		case scene.TagFill:
			brush, style := d.Fill()
			if brush.Kind != scene.BrushSolid {
				return nil, false
			}
			cmd := p.command(frameFill, brush.Color)
			cmd.evenOdd, cmd.path = style == scene.FillEvenOdd, p.path
			p.path = gg.NewPath()
			p.hashPath(cmd.path)
			out = p.add(out, &cmd, pathBounds(cmd.path), 0)
		case scene.TagFillRoundRect:
			brush, style, rect, rx, ry := d.FillRoundRect()
			if brush.Kind != scene.BrushSolid {
				return nil, false
			}
			cmd := p.command(frameRoundRect, brush.Color)
			cmd.evenOdd, cmd.rect, cmd.radius = style == scene.FillEvenOdd, rect, float64(max(rx, ry))
			p.floats(float64(rect.MinX), float64(rect.MinY), float64(rect.MaxX), float64(rect.MaxY), cmd.radius)
			out = p.add(out, &cmd, geometry.Rect{Min: geometry.Pt(rect.MinX, rect.MinY), Max: geometry.Pt(rect.MaxX, rect.MaxY)}, 0)
		case scene.TagStroke:
			brush, style := d.Stroke()
			if brush.Kind != scene.BrushSolid || style == nil || style.Width <= 0 || style.MiterLimit <= 0 {
				return nil, false
			}
			cmd := p.command(frameStroke, brush.Color)
			cmd.stroke, cmd.path = *style, p.path
			p.path = gg.NewPath()
			p.hashPath(cmd.path)
			p.floats(float64(style.Width), float64(style.MiterLimit), float64(style.Cap), float64(style.Join))
			reach := float64(style.Width) / 2 * math.Sqrt2
			if style.Join == scene.LineJoinMiter {
				reach = float64(style.Width) / 2 * max(math.Sqrt2, float64(style.MiterLimit))
			}
			out = p.add(out, &cmd, pathBounds(cmd.path), reach)
		case scene.TagText:
			run, glyphs, _, brush := d.Text()
			font := p.scene.FontRegistry()[run.FontSourceID]
			if run.GlyphCount == 0 || font == nil {
				continue
			}
			if brush.Kind != scene.BrushSolid || len(glyphs) == 0 {
				return nil, false
			}
			out = p.addText(out, run, glyphs, font, brush.Color)
		case scene.TagImage:
			index, place := d.Image()
			images := p.scene.Images()
			if int(index) >= len(images) {
				continue
			}
			img := images[index]
			if img == nil || img.Width <= 0 || img.Height <= 0 {
				continue
			}
			if !img.Texture.IsNil() {
				return nil, false
			}
			if len(img.Data) < img.Width*img.Height*4 {
				continue
			}
			cmd := p.command(frameImage, gg.RGBA{})
			cmd.image, cmd.place = img, place
			// The pixels may change in place, so the image is no identity.
			p.floats(float64(place.A), float64(place.B), float64(place.C), float64(place.D), float64(place.E), float64(place.F),
				float64(img.Width), float64(img.Height))
			p.f.buf = binary.LittleEndian.AppendUint64(p.f.buf, maphash.Bytes(p.f.seed, img.Data))
			w, h := float32(math.Abs(float64(place.A)*float64(img.Width))), float32(math.Abs(float64(place.E)*float64(img.Height)))
			out = p.add(out, &cmd, geometry.NewRect(place.C, place.F, w, h), 0)
		case scene.TagPushLayer:
			blend, alpha := d.PushLayer()
			cmd := frameCommand{kind: frameLayer, matrix: p.state.matrix, clip: p.state.clip, antiAlias: p.state.antiAlias,
				blend: gg.BlendMode(blend), alpha: float64(alpha)}
			inside, ok := p.parse(nil, true)
			if !ok {
				return nil, false
			}
			cmd.inside = inside
			p.f.buf = append(p.f.buf[:0], byte(frameLayer), byte(blend))
			p.floats(float64(alpha))
			for i := range inside {
				p.f.buf = binary.LittleEndian.AppendUint64(p.f.buf, inside[i].hash)
				cmd.bounds = cmd.bounds.Union(inside[i].bounds)
			}
			if cmd.blend != gg.BlendNormal {
				cmd.bounds = p.canvas // some change what the layer leaves clear
			}
			if !cmd.bounds.Empty() {
				cmd.hash = maphash.Bytes(p.f.seed, p.f.buf)
				out = append(out, cmd)
			}
		case scene.TagPopLayer:
			// A clip that ends in another layer than it began is not nested.
			return out, layer && len(p.saved) == depth
		case scene.TagBeginClip:
			p.saved = append(p.saved, p.state)
			p.beginClip()
		case scene.TagEndClip:
			if len(p.saved) == depth {
				return nil, false
			}
			p.state = p.saved[len(p.saved)-1]
			p.saved = p.saved[:len(p.saved)-1]
		case scene.TagSetAntiAlias:
			p.state.antiAlias = d.AntiAlias()
		default:
			return nil, false
		}
	}
	return out, !layer && len(p.saved) == depth
}

func (p *frameParser) beginClip() {
	k := &frameClip{outer: p.state.clip, matrix: p.state.matrix}
	path := p.path
	p.path = gg.NewPath()
	bounds := pathBounds(path)
	if s := gg.DetectShape(path); s.Kind == gg.ShapeRect {
		k.x, k.y, k.w, k.h = s.CenterX-s.Width/2, s.CenterY-s.Height/2, s.Width, s.Height
	} else {
		k.path = path
	}
	k.finish(p.f, p.scale, bounds)
	p.state.clip = k
}

// finish sets what follows from the shape of the clip, which has bounds.
func (k *frameClip) finish(f *Frames, scale float64, bounds geometry.Rect) {
	f.buf = append(f.buf[:0], 'c')
	k.bounds = pixelBounds(k.matrix, scale, bounds, 0)
	if k.outer != nil {
		k.depth = k.outer.depth
		k.bounds = k.bounds.Intersection(k.outer.bounds)
		f.buf = binary.LittleEndian.AppendUint64(f.buf, k.outer.hash)
	}
	k.depth++
	k.soft = k.path != nil || k.radius > 0
	if o := k.outer; o != nil {
		k.soft = k.soft || o.soft
		k.corner, k.masks, k.uneven = o.corner, o.masks, o.uneven
	}
	if k.path != nil {
		k.masks = append(slices.Clip(k.masks), k.corner)
	} else {
		if k.uneven.Empty() && !wholePixels(k.matrix, scale, bounds) {
			k.uneven = outerPixels(k.bounds)
		}
		m := gg.Scale(scale, scale).Multiply(k.matrix)
		a, b := m.TransformPoint(gg.Pt(k.x, k.y)), m.TransformPoint(gg.Pt(k.x+k.w, k.y+k.h))
		k.corner = gg.Pt(max(k.corner.X, min(a.X, b.X)), max(k.corner.Y, min(a.Y, b.Y)))
	}
	f.buf = appendMatrix(f.buf, k.matrix)
	f.buf = appendFloats(f.buf, k.x, k.y, k.w, k.h, k.radius)
	if k.path != nil {
		f.buf = appendPath(f.buf, k.path)
	}
	k.hash = maphash.Bytes(f.seed, f.buf)
}

// command starts a command, and its hash.
func (p *frameParser) command(kind frameCommandKind, color gg.RGBA) frameCommand {
	s := p.state
	p.f.buf = append(p.f.buf[:0], byte(kind))
	if s.antiAlias {
		p.f.buf[0] |= 0x80
	}
	if s.clip != nil {
		p.f.buf = binary.LittleEndian.AppendUint64(p.f.buf, s.clip.hash)
	}
	p.f.buf = appendMatrix(p.f.buf, s.matrix)
	p.floats(color.R, color.G, color.B, color.A)
	return frameCommand{kind: kind, matrix: s.matrix, clip: s.clip, antiAlias: s.antiAlias, color: color}
}

func (p *frameParser) floats(v ...float64) { p.f.buf = appendFloats(p.f.buf, v...) }

func (p *frameParser) hashPath(path *gg.Path) { p.f.buf = appendPath(p.f.buf, path) }

// add finishes a command that draws in bounds and up to reach around it. One
// that cannot be seen is left out.
func (p *frameParser) add(out []frameCommand, cmd *frameCommand, bounds geometry.Rect, reach float64) []frameCommand {
	if cmd.evenOdd {
		p.f.buf = append(p.f.buf, 'e')
	}
	at := pixelBounds(cmd.matrix, p.scale, bounds, reach)
	if cmd.clip != nil {
		at = at.Intersection(cmd.clip.bounds)
	}
	if at.Max.X <= at.Min.X || at.Max.Y <= at.Min.Y {
		return out
	}
	cmd.bounds = outerPixels(at).Intersect(p.canvas)
	if cmd.bounds.Empty() {
		return out
	}
	cmd.hash = maphash.Bytes(p.f.seed, p.f.buf)
	return append(out, *cmd)
}

func (p *frameParser) addText(out []frameCommand, run scene.GlyphRunData, glyphs []scene.GlyphEntry, font *text.FontSource, color gg.RGBA) []frameCommand {
	cmd := p.command(frameText, color)
	cmd.font, cmd.fontSize = font, float64(run.FontSize)
	cmd.x, cmd.y = float64(run.OriginX), float64(run.OriginY)
	cmd.glyphs = make([]text.ShapedGlyph, len(glyphs))
	p.f.buf = binary.LittleEndian.AppendUint64(p.f.buf, maphash.Comparable(p.f.seed, font))
	p.floats(cmd.fontSize, cmd.x, cmd.y)
	cjk := run.Flags&scene.TextFlagCJK != 0
	var bounds geometry.Rect
	em := cmd.fontSize / glyphEm
	for i, g := range glyphs {
		cmd.glyphs[i] = text.ShapedGlyph{GID: g.GlyphID, X: float64(g.X), Y: float64(g.Y), IsCJK: cjk}
		p.f.buf = binary.LittleEndian.AppendUint16(p.f.buf, uint16(g.GlyphID))
		p.floats(float64(g.X), float64(g.Y))
		b := p.f.glyphBounds(font, g.GlyphID)
		x, y := cmd.x+float64(g.X), cmd.y+float64(g.Y)
		at := geometry.Rect{
			Min: geometry.Pt(float32(x+b.MinX*em), float32(y+b.MinY*em)),
			Max: geometry.Pt(float32(x+b.MaxX*em), float32(y+b.MaxY*em)),
		}
		if i == 0 {
			bounds = at
		} else {
			bounds = joinRects(bounds, at)
		}
	}
	return p.add(out, &cmd, bounds, cmd.fontSize/16)
}

// glyphBounds returns the bounds of a glyph at glyphEm. One without any, such
// as a space, gets those of a wide letter: a font may not know them.
func (f *Frames) glyphBounds(font *text.FontSource, glyph text.GlyphID) text.Rect {
	key := glyphKey{font, glyph}
	b, ok := f.glyphs[key]
	if !ok {
		if b = font.Parsed().GlyphBounds(uint16(glyph), glyphEm); b.MaxX <= b.MinX || b.MaxY <= b.MinY {
			b = text.Rect{MinX: 0, MinY: -glyphEm, MaxX: glyphEm, MaxY: glyphEm / 3}
		}
		f.glyphs[key] = b
	}
	return b
}

// outerPixels returns the whole pixels that r is in.
func outerPixels(r geometry.Rect) image.Rectangle {
	const far = 1 << 24
	limit := func(v float32) float64 { return float64(min(max(v, -far), far)) }
	return image.Rect(
		int(math.Floor(limit(r.Min.X))), int(math.Floor(limit(r.Min.Y))),
		int(math.Ceil(limit(r.Max.X))), int(math.Ceil(limit(r.Max.Y))),
	)
}

// wholePixels reports whether r begins and ends between pixels.
func wholePixels(m gg.Matrix, scale float64, r geometry.Rect) bool {
	a, b := m.TransformPoint(gg.Pt(float64(r.Min.X), float64(r.Min.Y))), m.TransformPoint(gg.Pt(float64(r.Max.X), float64(r.Max.Y)))
	for _, v := range [4]float64{a.X, a.Y, b.X, b.Y} {
		if v *= scale; v != math.Floor(v) {
			return false
		}
	}
	return m.B == 0 && m.D == 0
}

func joinRects(a, b geometry.Rect) geometry.Rect {
	return geometry.Rect{
		Min: geometry.Pt(min(a.Min.X, b.Min.X), min(a.Min.Y, b.Min.Y)),
		Max: geometry.Pt(max(a.Max.X, b.Max.X), max(a.Max.Y, b.Max.Y)),
	}
}

// pathBounds returns the bounds of the points of a path, which hold its curves.
func pathBounds(path *gg.Path) geometry.Rect {
	c := path.Coords()
	if len(c) < 2 {
		return geometry.Rect{}
	}
	r := geometry.Rect{Min: geometry.Pt(float32(c[0]), float32(c[1])), Max: geometry.Pt(float32(c[0]), float32(c[1]))}
	for i := 2; i+1 < len(c); i += 2 {
		p := geometry.Pt(float32(c[i]), float32(c[i+1]))
		r = joinRects(r, geometry.Rect{Min: p, Max: p})
	}
	return r
}

// pixelBounds returns the pixels that r, and what is up to reach around it, is
// drawn in, with one more for its soft edge.
func pixelBounds(m gg.Matrix, scale float64, r geometry.Rect, reach float64) geometry.Rect {
	x0, y0, x1, y1 := float64(r.Min.X)-reach, float64(r.Min.Y)-reach, float64(r.Max.X)+reach, float64(r.Max.Y)+reach
	var out geometry.Rect
	for i, at := range [4]gg.Point{{X: x0, Y: y0}, {X: x1, Y: y0}, {X: x0, Y: y1}, {X: x1, Y: y1}} {
		at = m.TransformPoint(at)
		p := geometry.Pt(float32(at.X*scale), float32(at.Y*scale))
		if i == 0 {
			out = geometry.Rect{Min: p, Max: p}
		} else {
			out = joinRects(out, geometry.Rect{Min: p, Max: p})
		}
	}
	out.Min.X--
	out.Min.Y--
	out.Max.X++
	out.Max.Y++
	return out
}

func appendFloats(b []byte, v ...float64) []byte {
	for _, x := range v {
		b = binary.LittleEndian.AppendUint64(b, math.Float64bits(x))
	}
	return b
}

func appendMatrix(b []byte, m gg.Matrix) []byte {
	return appendFloats(b, m.A, m.B, m.C, m.D, m.E, m.F)
}

func appendPath(b []byte, path *gg.Path) []byte {
	for _, v := range path.Verbs() {
		b = append(b, byte(v))
	}
	return appendFloats(b, path.Coords()...)
}

// changes returns where commands draw something else than the last frame, or
// false if that is most of the canvas.
//
// Commands that both frames have in the same order draw the same wherever
// nothing else changed, so the places of all others are enough.
func (f *Frames) changes(commands []frameCommand, canvas image.Rectangle) ([]image.Rectangle, bool) {
	old := f.last
	first := 0
	for first < len(old) && first < len(commands) && old[first] == commands[first].drawnCommand {
		first++
	}
	endOld, endNew := len(old), len(commands)
	for endOld > first && endNew > first && old[endOld-1] == commands[endNew-1].drawnCommand {
		endOld--
		endNew--
	}
	var rects []image.Rectangle
	add := func(r image.Rectangle) { rects = addRect(rects, r) }
	places := map[uint64][]int{}
	for i := first; i < endOld; i++ {
		places[old[i].hash] = append(places[old[i].hash], i)
	}
	next := first // the first command of old that is not passed yet
	for i := first; i < endNew; i++ {
		found := -1
		for at := places[commands[i].hash]; len(at) > 0; at = at[1:] {
			if at[0] >= next {
				found = at[0]
				break
			}
		}
		if found < 0 {
			add(commands[i].bounds)
			continue
		}
		for ; next < found; next++ {
			add(old[next].bounds)
		}
		next = found + 1
	}
	for ; next < endOld; next++ {
		add(old[next].bounds)
	}
	rects = wholeClips(rects, commands)
	area := 0
	for i, r := range rects {
		rects[i] = r.Intersect(canvas)
		area += rects[i].Dx() * rects[i].Dy()
	}
	return rects, area*10 <= canvas.Dx()*canvas.Dy()*7
}

// wholeClips extends the places where masks begin at different parts of a
// pixel to all of the clips that do.
func wholeClips(rects []image.Rectangle, commands []frameCommand) []image.Rectangle {
	for {
		grown := false
		for _, r := range rects {
			more := r
			for i := range commands {
				if cmd := &commands[i]; cmd.bounds.Overlaps(r.Inset(-frameMargin)) && cmd.part(r).mixed() {
					more = more.Union(cmd.unevenClips())
				}
			}
			if more != r {
				rects, grown = addRect(rects, more), true
				break
			}
		}
		if !grown {
			return rects
		}
	}
}

func (cmd *frameCommand) unevenClips() (r image.Rectangle) {
	if cmd.clip != nil {
		r = cmd.clip.uneven
	}
	for i := range cmd.inside {
		r = r.Union(cmd.inside[i].unevenClips())
	}
	return r
}

// addRect adds a place to redraw, joined with those that it touches.
func addRect(rects []image.Rectangle, r image.Rectangle) []image.Rectangle {
	for i := 0; i < len(rects); {
		if rects[i].Overlaps(r.Inset(-2 * frameMargin)) {
			r = r.Union(rects[i])
			rects[i] = rects[len(rects)-1]
			rects = rects[:len(rects)-1]
			i = 0
			continue
		}
		i++
	}
	if len(rects) < maxFrameRects {
		return append(rects, r)
	}
	best, grown := 0, math.MaxInt
	for i, o := range rects {
		u := o.Union(r)
		if g := u.Dx()*u.Dy() - o.Dx()*o.Dy(); g < grown {
			best, grown = i, g
		}
	}
	r = r.Union(rects[best])
	rects[best] = rects[len(rects)-1]
	return addRect(rects[:len(rects)-1], r)
}

// recordClip notes a clip that was just pushed for the scenes in it.
func (c *Canvas) recordClip(r geometry.Rect, radius float32) {
	if c.frame == nil {
		return
	}
	k := &frameClip{outer: c.frame.clip, matrix: c.dc.GetTransform(), x: float64(r.Min.X), y: float64(r.Min.Y),
		w: float64(r.Width()), h: float64(r.Height()), radius: float64(radius)}
	k.finish(c.frame.frames, c.dc.DeviceScale(), r)
	c.frame.clip = k
}
