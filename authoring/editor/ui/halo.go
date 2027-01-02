package ui

import (
	"image"
	"image/color"
	"image/draw"
	"math"

	"github.com/trogonengine/trogon/foundation/core/contracts/ui"
	"github.com/trogonengine/trogon/presentation/ui/style/studio"
)

// Each agent keeps one colour. The first is the studio's accent.
var agentTints = [...]uint32{orange, studio.Violet, studio.AxisZ, 0xff9cc2}

func agentTint(i int) uint32 {
	n := len(agentTints)
	return agentTints[(i%n+n)%n]
}

const (
	haloReach  = 16 // falloff of the glow outside the outline
	haloStrong = 26 // the same just after a change
	haloInner  = 5  // and inside it, where the object must stay readable
	haloBorder = 20 // falloff of the working viewport's border
)

// halos draws what the agents point at, under the human's markers and
// handles, and the glowing border while one works.
func (d chrome) halos(p ui.Editor) {
	view := p.Dock.Viewport(p.Width, p.Height).Intersect(d.Rect)
	if p.Playing || view.Empty() {
		return
	}
	if a := p.Agents; a != nil && !a.Paused {
		d.glowBorder(view, agentTint(a.Agent))
	}
	var ink haloInk
	for i := range agentTints {
		var dirty image.Rectangle
		for _, h := range p.Halos {
			if agentTint(h.Agent) != agentTints[i] {
				continue
			}
			if ink.tint == nil {
				ink = haloInk{image.NewAlpha(view), image.NewAlpha(view)}
			}
			dirty = dirty.Union(ink.stroke(h))
		}
		// The casing keeps the line apart from a surface of its own colour.
		for _, layer := range []struct {
			mask *image.Alpha
			c    uint32
		}{{ink.casing, coal}, {ink.tint, agentTints[i]}} {
			if dirty.Empty() {
				break
			}
			draw.DrawMask(d.RGBA, dirty, solid(layer.c), image.Point{}, layer.mask, dirty.Min, draw.Over)
			for y := dirty.Min.Y; y < dirty.Max.Y; y++ {
				clear(layer.mask.Pix[layer.mask.PixOffset(dirty.Min.X, y):layer.mask.PixOffset(dirty.Max.X, y)])
			}
		}
	}
}

// haloInk is the coverage of one agent's halos: their lines and glow, and
// the dark casing under the lines.
type haloInk struct{ tint, casing *image.Alpha }

// stroke adds h, keeping the stronger value where halos meet, and returns
// the pixels it may have touched.
func (k haloInk) stroke(h ui.Halo) image.Rectangle {
	reach, glow := float64(haloReach), 110.0
	if h.Strong {
		reach, glow = haloStrong, 190
	}
	// The edges the clip adds stay further outside than the glow reaches.
	poly := clipHalo(h.Outline, k.tint.Rect.Inset(-int(reach)-2))
	var dirty image.Rectangle
	for i, a := range poly {
		dirty = dirty.Union(k.edge(poly, a, poly[(i+1)%len(poly)], reach, glow))
	}
	return dirty
}

func (k haloInk) edge(poly [][2]float64, a, b [2]float64, reach, glow float64) image.Rectangle {
	if a[1] > b[1] {
		a, b = b, a
	}
	dx, dy := b[0]-a[0], b[1]-a[1]
	length := dx*dx + dy*dy
	box := image.Rect(int(math.Floor(min(a[0], b[0])-reach)), int(math.Floor(a[1]-reach)),
		int(math.Ceil(max(a[0], b[0])+reach))+1, int(math.Ceil(b[1]+reach))+1).Intersect(k.tint.Rect)
	raise := func(pix []uint8, at int, v float64) {
		if v := uint8(max(0, min(255, v))); v > pix[at] {
			pix[at] = v
		}
	}
	for y := box.Min.Y; y < box.Max.Y; y++ {
		// Only the part of the edge within reach of this row can light it.
		py := float64(y) + .5
		x0, x1 := a[0], b[0]
		if dy > 0 {
			x0 = a[0] + dx*max(0, min(1, (py-reach-a[1])/dy))
			x1 = a[0] + dx*max(0, min(1, (py+reach-a[1])/dy))
		}
		from := max(box.Min.X, int(math.Floor(min(x0, x1)-reach)))
		to := min(box.Max.X, int(math.Ceil(max(x0, x1)+reach))+1)
		in0, in1 := rowSpan(poly, py)
		for x := from; x < to; x++ {
			px := float64(x) + .5
			t := 0.0
			if length > 0 {
				t = max(0, min(1, ((px-a[0])*dx+(py-a[1])*dy)/length))
			}
			ex, ey := px-a[0]-t*dx, py-a[1]-t*dy
			square := ex*ex + ey*ey
			if square >= reach*reach {
				continue
			}
			dist := math.Sqrt(square)
			at := k.tint.PixOffset(x, y)
			fall := 1 - dist/reach
			if px > in0 && px < in1 {
				fall = max(0, 1-dist/haloInner)
			}
			raise(k.tint.Pix, at, max(glow*fall*fall, 255*min(1, 1.75-dist)))
			raise(k.casing.Pix, at, 170*min(1, 3.25-dist))
		}
	}
	return box
}

// rowSpan is where the line at y crosses a convex polygon; empty, with the
// start above the end, where it misses.
func rowSpan(poly [][2]float64, y float64) (from, to float64) {
	from, to = math.Inf(1), math.Inf(-1)
	for i, a := range poly {
		b := poly[(i+1)%len(poly)]
		if (a[1] > y) == (b[1] > y) {
			continue
		}
		x := a[0] + (b[0]-a[0])*(y-a[1])/(b[1]-a[1])
		from, to = min(from, x), max(to, x)
	}
	return from, to
}

// clipHalo cuts a convex outline to b, so a surface that passes behind the
// camera costs no more than one in view. An outline with a coordinate that
// is not finite is dropped.
func clipHalo(outline [][2]float32, b image.Rectangle) [][2]float64 {
	poly := make([][2]float64, 0, len(outline)+4)
	for _, p := range outline {
		x, y := float64(p[0]), float64(p[1])
		if math.IsNaN(x-x) || math.IsNaN(y-y) {
			return nil
		}
		poly = append(poly, [2]float64{x, y})
	}
	for side := range 4 {
		axis, sign := side&1, 1.0
		limit := [4]int{b.Min.X, b.Min.Y, b.Max.X, b.Max.Y}[side]
		if side >= 2 {
			sign = -1
		}
		inside := func(p [2]float64) float64 { return sign * (p[axis] - float64(limit)) }
		var next [][2]float64
		for i, p := range poly {
			q := poly[(i+1)%len(poly)]
			dp, dq := inside(p), inside(q)
			if dp >= 0 {
				next = append(next, p)
			}
			if dp >= 0 != (dq >= 0) {
				t := dp / (dp - dq)
				next = append(next, [2]float64{p[0] + t*(q[0]-p[0]), p[1] + t*(q[1]-p[1])})
			}
		}
		poly = next
	}
	return poly
}

// haloTags names the agents, over the handles of the same entity.
func (d chrome) haloTags(p ui.Editor) {
	if p.Playing {
		return
	}
	view := p.Dock.Viewport(p.Width, p.Height).Intersect(d.Rect)
	for _, h := range p.Halos {
		d.haloTag(view, h, p.Handles)
	}
}

// haloTag names the agent above the top of its outline, inside the view
// and beside the tips of the human's handles.
func (d chrome) haloTag(view image.Rectangle, h ui.Halo, handles [3]ui.Handle) {
	const height = 24
	room := view.Inset(6)
	if h.Label == "" || room.Dx() < 80 || room.Dy() < height {
		return
	}
	poly := clipHalo(h.Outline, view)
	if len(poly) == 0 {
		return
	}
	// The middle of the top, which may be a corner or an edge.
	high := math.Inf(1)
	for _, p := range poly {
		high = min(high, p[1])
	}
	from, to := math.Inf(1), math.Inf(-1)
	for _, p := range poly {
		if p[1] <= high+2 {
			from, to = min(from, p[0]), max(to, p[0])
		}
	}
	top := [2]float64{(from + to) / 2, high}
	tint := agentTint(h.Agent)
	name := fitText(h.Label, 12, min(220, room.Dx()-18), true)
	w := textWidth(name, 12, true) + 18
	x := max(room.Min.X, min(room.Max.X-w, int(top[0])-w/2))
	y := max(room.Min.Y, min(room.Max.Y-height, int(top[1])-height-9))
	for _, g := range handles {
		tip := image.Pt(int(g.To[0]), int(g.To[1]))
		if g.Visible && image.Rect(x, y, x+w, y+height).Overlaps(image.Rect(-16, -16, 17, 17).Add(tip)) {
			x = max(room.Min.X, tip.X-20-w)
		}
	}
	box := image.Rect(x, y, x+w, y+height)
	d.round(box.Inset(-1), 8, coal)
	d.round(box, 7, tint)
	d.label(x+9, y+3, w-9, name, 12, coal, tint, true)
}

// glowBorder fades tint inwards from the edges of view, behind a line.
func (d chrome) glowBorder(view image.Rectangle, tint uint32) {
	for i := range haloBorder {
		r := view.Inset(i)
		if r.Empty() {
			return
		}
		a := uint8(95 * (haloBorder - i) * (haloBorder - i) / (haloBorder * haloBorder))
		// The dock dividers cover the first pixel.
		if i == 1 || i == 2 {
			a = 235
		}
		c := image.NewUniform(color.NRGBA{R: uint8(tint >> 16), G: uint8(tint >> 8), B: uint8(tint), A: a})
		for _, strip := range []image.Rectangle{
			image.Rect(r.Min.X, r.Min.Y, r.Max.X, r.Min.Y+1),
			image.Rect(r.Min.X, r.Max.Y-1, r.Max.X, r.Max.Y),
			image.Rect(r.Min.X, r.Min.Y+1, r.Min.X+1, r.Max.Y-1),
			image.Rect(r.Max.X-1, r.Min.Y+1, r.Max.X, r.Max.Y-1),
		} {
			draw.Draw(d.RGBA, strip, c, image.Point{}, draw.Over)
		}
	}
}

// agentBar says who works here and at what, and holds the button that
// pauses them.
func (d chrome) agentBar(p ui.Editor, c ui.EditorControls) {
	b, a := c.AgentBar, p.Agents
	if a == nil || b.Empty() {
		return
	}
	tint, action := agentTint(a.Agent), "Pause"
	if a.Paused {
		tint, action = typeQuiet, "Resume"
	}
	d.shadow(b)
	d.round(b, 12, mixRGB(tint, rail))
	d.round(b.Inset(1), 11, rail)
	mid := b.Min.Y + b.Dy()/2
	dot := image.Pt(b.Min.X+20, mid)
	if !a.Paused {
		d.round(image.Rect(-8, -8, 8, 8).Add(dot), 8, mixRGB(mixRGB(tint, rail), rail))
	}
	d.round(image.Rect(-4, -4, 4, 4).Add(dot), 4, tint)
	x, end := b.Min.X+36, c.AgentPause.Min.X-10
	// The name keeps at least half; the detail takes what is left.
	name := fitText(a.Name, 13, max((end-x)/2, end-x-10-textWidth(a.Detail, 13, false)), true)
	w := textWidth(name, 13, true)
	d.label(x, mid-9, w+2, name, 13, typeBright, rail, true)
	x += w + 10
	d.label(x, mid-9, end-x, fitText(a.Detail, 13, end-x, false), 13, typeQuiet, rail, false)

	q, bg, fg := c.AgentPause, uint32(raised), uint32(typeBright)
	if a.Paused {
		bg, fg = cyan, coal
	}
	d.round(q, 7, bg)
	tw := textWidth(action, 13, true)
	x = q.Min.X + (q.Dx()-tw-16)/2
	if a.Paused {
		for i := range 5 {
			d.fill(image.Rect(x+2*i, mid-5+i, x+2*i+2, mid+5-i), fg)
		}
	} else {
		d.fill(image.Rect(x, mid-5, x+3, mid+5), fg)
		d.fill(image.Rect(x+6, mid-5, x+9, mid+5), fg)
	}
	d.label(x+16, mid-9, tw+2, action, 13, fg, bg, true)
}
