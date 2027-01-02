package studio

import (
	"bytes"
	"image"
	"image/color"
	"math"

	"github.com/go-gl/mathgl/mgl32"
	theme "github.com/trogonengine/trogon/presentation/ui/style/studio"
	"golang.org/x/image/vector"
)

func axisColor(axis int) uint32 {
	return [3]uint32{theme.AxisX, theme.AxisY, theme.AxisZ}[axis]
}

// Keep sloping edges smooth on both the CPU and canvas paths. Each widget
// records a single small picture, clipped to the viewport at output scale.
type axisLayer struct {
	p      painter
	bounds image.Rectangle
	img    *image.RGBA
	mask   vector.Rasterizer
}

func (p painter) axisLayer(bounds image.Rectangle) *axisLayer {
	pixels := p.px(bounds)
	return &axisLayer{p: p, bounds: pixels, img: image.NewRGBA(image.Rectangle{Max: pixels.Size()})}
}

func (l *axisLayer) draw(previous **image.RGBA) {
	// A recorded picture is compared by identity. Preserve that identity
	// across unrelated paints without mutating a frame the GPU still uses.
	if l.p.e.gpu != nil {
		if old := *previous; old != nil && old.Rect == l.img.Rect && bytes.Equal(old.Pix, l.img.Pix) {
			l.img = old
		} else {
			*previous = l.img
		}
	}
	l.p.dst.picture(l.bounds.Min, l.img)
}

type axisPoint = mgl32.Vec2

func axisPixel(pt axisPoint) image.Point {
	return image.Pt(int(math.Round(float64(pt[0]))), int(math.Round(float64(pt[1]))))
}

func axisAt(p image.Point) axisPoint { return axisPoint{float32(p.X), float32(p.Y)} }

// Limit rasterization to the primitive's own bounds and reuse the mask.
func (l *axisLayer) polygon(ink uint32, alpha uint8, pts ...axisPoint) {
	sx, sy := float32(l.p.out.X)/float32(l.p.size.X), float32(l.p.out.Y)/float32(l.p.size.Y)
	low, high := l.bounds.Max, l.bounds.Min
	for _, pt := range pts {
		x, y := int(math.Floor(float64(pt[0]*sx))), int(math.Floor(float64(pt[1]*sy)))
		low.X, low.Y = min(low.X, x), min(low.Y, y)
		high.X, high.Y = max(high.X, x+1), max(high.Y, y+1)
	}
	r := image.Rectangle{Min: low, Max: high}.Intersect(l.bounds)
	if r.Empty() {
		return
	}
	l.mask.Reset(r.Dx(), r.Dy())
	for i, pt := range pts {
		x, y := pt[0]*sx-float32(r.Min.X), pt[1]*sy-float32(r.Min.Y)
		if i == 0 {
			l.mask.MoveTo(x, y)
		} else {
			l.mask.LineTo(x, y)
		}
	}
	l.mask.ClosePath()
	c := rgba(l.p.tint(ink))
	l.mask.Draw(l.img, r.Sub(l.bounds.Min), image.NewUniform(color.NRGBA{R: c.R, G: c.G, B: c.B, A: alpha}), image.Point{})
}

func (l *axisLayer) stroke(a, b axisPoint, width float32, ink uint32, alpha uint8) {
	d := b.Sub(a)
	if d.LenSqr() < .01 {
		return
	}
	n := axisPoint{-d[1], d[0]}.Normalize().Mul(width / 2)
	l.polygon(ink, alpha, a.Add(n), b.Add(n), b.Sub(n), a.Sub(n))
}

// Centre the head over the existing drag target, even for a short axis
// pointing almost directly at the camera.
func (l *axisLayer) arrow(start, end image.Point, ink uint32, hot bool) {
	a, b := axisAt(start), axisAt(end)
	d := b.Sub(a)
	if d.Len() < 1 {
		return
	}
	dir := d.Normalize()
	normal := axisPoint{-dir[1], dir[0]}
	head := min(float32(5), d.Len()*.4)
	width := float32(.82)
	if hot {
		width = 1.2
	}
	for _, outer := range []float32{.7, 0} {
		c, alpha := ink, uint8(255)
		if outer > 0 {
			c, alpha = theme.Edge, 148
		}
		tip := b.Add(dir.Mul(head + outer*2))
		neck := b.Sub(dir.Mul(head + outer))
		wing := normal.Mul(3.6 + outer*1.4)
		stem := normal.Mul(width + outer)
		l.polygon(c, alpha, a.Add(stem), neck.Add(stem), neck.Add(wing), tip, neck.Sub(wing), neck.Sub(stem), a.Sub(stem))
	}
}

const cubeHalf = 14

// Use a fixed shade for each pair of faces so a camera turn is readable
// even when the scene's own lighting changes.
func (l *axisLayer) cubeFace(center axisPoint, basis [3]axisPoint, side int, hot bool) {
	s := sides[side]
	at := center.Add(basis[s.axis].Mul(cubeHalf * s.sign))
	a, b := basis[(s.axis+1)%3].Mul(cubeHalf), basis[(s.axis+2)%3].Mul(cubeHalf)
	ink := [3]uint32{0x65717b, 0xe2e7eb, 0xa4b0bc}[s.axis]
	if hot {
		ink = theme.Jade
	}
	corners := [4]axisPoint{at.Sub(a).Sub(b), at.Add(a).Sub(b), at.Add(a).Add(b), at.Sub(a).Add(b)}
	l.polygon(ink, 255, corners[:]...)
	for i, pt := range corners {
		l.stroke(pt, corners[(i+1)%4], 1, theme.Edge, 202)
	}
}

// Short neutral ticks appear only while using the cube.
func (l *axisLayer) viewTick(center, at axisPoint, hot bool) {
	dir := at.Sub(center).Normalize()
	n := axisPoint{-dir[1], dir[0]}
	ink := uint32(theme.Soft)
	if hot {
		ink = theme.Jade
	}
	for _, sign := range []float32{-1, 1} {
		a, b := at.Add(dir.Mul(1.5)), at.Sub(dir.Mul(1.5)).Add(n.Mul(4*sign))
		l.stroke(a, b, 3.3, theme.Edge, 156)
		l.stroke(a, b, 1.5, ink, 255)
	}
}

func (l *axisLayer) square(at axisPoint, r float32, ink uint32) {
	a, b := axisPoint{r, r}, axisPoint{r, -r}
	l.polygon(ink, 255, at.Add(a), at.Add(b), at.Sub(a), at.Sub(b))
}

func (l *axisLayer) plane(path handlePath, hot bool) {
	ink, alpha := axisColor(path.axis), uint8(38)
	if hot {
		ink, alpha = theme.Orange, 114
	}
	var corners [4]axisPoint
	mid := axisAt(path.points[0]).Add(axisAt(path.points[2])).Mul(.5)
	for i := range corners {
		corners[i] = mid.Add(axisAt(path.points[i]).Sub(mid).Mul(.78))
	}
	l.polygon(ink, alpha, corners[:]...)
	for i, a := range corners {
		b := corners[(i+1)%4]
		l.stroke(a, b, 2, theme.Edge, 105)
		l.stroke(a, b, 1, ink, 230)
	}
}

// Sweep the projected ring with a constant screen-space width. The inner
// contour winds backwards, leaving the object visible in the middle.
func (l *axisLayer) rotationRing(pts [ringSteps]axisPoint, ink uint32, hot bool) {
	var normals [ringSteps]axisPoint
	for i := range pts {
		d := pts[(i+1)%ringSteps].Sub(pts[(i+ringSteps-1)%ringSteps])
		if d.LenSqr() > 1e-6 {
			normals[i] = axisPoint{-d[1], d[0]}.Normalize()
		}
	}
	stroke := func(radius float32, c uint32, a uint8) {
		var loop [2 * (ringSteps + 1)]axisPoint
		for i := 0; i <= ringSteps; i++ {
			j := i % ringSteps
			n := normals[j].Mul(radius)
			loop[i] = pts[j].Add(n)
			loop[len(loop)-1-i] = pts[j].Sub(n)
		}
		l.polygon(c, a, loop[:]...)
	}
	radius := float32(.85)
	if hot {
		radius = 1.35
	}
	stroke(radius+.7, theme.Edge, 155)
	stroke(radius, ink, 255)
}
