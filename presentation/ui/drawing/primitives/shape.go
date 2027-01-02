package primitives

import (
	"errors"
	"image"
	"math"
	"strings"

	gg "github.com/trogonengine/canvas"
	"github.com/trogonengine/trogon/presentation/ui/geometry"
	"github.com/trogonengine/trogon/presentation/ui/internal/render"
	"github.com/trogonengine/trogon/presentation/ui/widget"
)

// ShapeFrom is where the part of a [Shape] that shows begins.
type ShapeFrom uint8

// Places where a part begins.
const (
	ShapeWhole      ShapeFrom = iota // all of it shows, whatever the Value is
	ShapeFromStart                   // of the path, which is for lines
	ShapeFromLeft                    // of the ViewBox, as the others
	ShapeFromRight                   //
	ShapeFromTop                     //
	ShapeFromBottom                  // such as what is left in a bottle
)

// Shape is a drawing in one color: an area, or a line along its edge. Several
// over each other make a picture, such as a dial and its needle.
type Shape struct {
	// Path has the commands of the attribute d of a path in an SVG file.
	Path string
	// ViewBox is the space that the numbers in Path are for. It is drawn as
	// large as it fits, in the middle.
	ViewBox geometry.Size
	Color   widget.Color
	// Line is the width of the line, in units of the ViewBox. 0 fills the
	// area.
	Line float32
	// Flat makes the ends and corners of a line sharp instead of round.
	Flat bool
	// Turn is in degrees clockwise, around the middle of the ViewBox.
	Turn float32
	// Value is how much shows, from 0 to 1, unless From is ShapeWhole.
	Value float32
	From  ShapeFrom
}

// maxShapeSide is the most pixels of a picture. Larger ones are nothing that
// a window shows.
const maxShapeSide = 16384

// DrawShape draws a shape into bounds. Nothing is painted outside. The error
// is for a path that cannot be read, and then nothing is drawn.
//
//	err := primitives.DrawShape(canvas, bounds, primitives.Shape{
//		Path: "M50 0 L60 50 L50 40 L40 50 Z", ViewBox: geometry.Sz(100, 100), Color: widget.ColorWhite, Turn: heading,
//	})
func DrawShape(canvas widget.Canvas, bounds geometry.Rect, s Shape) error {
	path, err := parsePath(s.Path)
	if err != nil {
		return err
	}
	value := s.Value
	if s.From == ShapeWhole {
		value = 1
	}
	if s.ViewBox.IsEmpty() || bounds.IsEmpty() || s.Color.IsTransparent() || path.NumVerbs() == 0 || !(value > 0) || !(s.Line >= 0) {
		return nil
	}
	if !canvas.ClipBounds().Intersects(bounds.Translate(canvas.TransformOffset())) {
		return nil
	}
	scale := float32(1)
	out, sharp := canvas.(widget.ScaledImageDrawer)
	if sharp {
		scale = out.DeviceScale()
	}

	// The picture begins on a whole pixel, so that nothing moves by a part of
	// one.
	at := canvas.TransformOffset().Add(bounds.Min)
	corner := geometry.Pt(floorTo(at.X, scale), floorTo(at.Y, scale))
	inset := at.Sub(corner)
	width := int(math.Ceil(float64((inset.X + bounds.Width()) * scale)))
	height := int(math.Ceil(float64((inset.Y + bounds.Height()) * scale)))
	if width > maxShapeSide || height > maxShapeSide {
		return nil
	}

	picture, err := s.picture(path, width, height, geometry.FromPointSize(geometry.Pt(inset.X*scale, inset.Y*scale), geometry.Sz(bounds.Width()*scale, bounds.Height()*scale)), value)
	if err != nil {
		return err
	}
	corner = corner.Sub(canvas.TransformOffset())
	if sharp {
		out.DrawScaledImage(picture, corner, scale)
	} else {
		canvas.DrawImage(picture, corner)
	}
	return nil
}

// picture paints the shape into bounds, which is in pixels as the size of the
// picture.
func (s *Shape) picture(path *gg.Path, width, height int, bounds geometry.Rect, value float32) (*image.RGBA, error) {
	dc := gg.NewContextForPixmap(gg.NewPixmap(width, height))
	defer func() { _ = dc.Close() }()
	// On the processor: a GPU would have to give the small picture back.
	dc.SetRasterizerMode(gg.RasterizerAnalytic)
	dc.ClipRect(float64(bounds.Min.X), float64(bounds.Min.Y), float64(bounds.Width()), float64(bounds.Height()))
	fit := float64(min(bounds.Width()/s.ViewBox.Width, bounds.Height()/s.ViewBox.Height))
	w, h := float64(s.ViewBox.Width), float64(s.ViewBox.Height)
	dc.Translate(float64(bounds.Center().X), float64(bounds.Center().Y))
	dc.Scale(fit, fit)
	if turn := math.Mod(float64(s.Turn), 360); !math.IsNaN(turn) {
		dc.Rotate(turn * math.Pi / 180)
	}
	dc.Translate(-w/2, -h/2)
	if value < 1 {
		v := float64(value)
		switch s.From {
		case ShapeFromStart:
			path = firstPart(path, v)
		case ShapeFromLeft:
			clipShape(dc, 0, 0, w*v, h)
		case ShapeFromRight:
			clipShape(dc, w*(1-v), 0, w*v, h)
		case ShapeFromTop:
			clipShape(dc, 0, 0, w, h*v)
		case ShapeFromBottom:
			clipShape(dc, 0, h*(1-v), w, h*v)
		}
	}
	dc.SetRGBA(float64(s.Color.R), float64(s.Color.G), float64(s.Color.B), float64(s.Color.A))
	if s.Line == 0 {
		if err := dc.FillPath(path); err != nil {
			return nil, err
		}
		return render.ToRGBA(dc.Image()), nil
	}
	dc.SetLineWidth(float64(s.Line))
	if !s.Flat {
		dc.SetLineCap(gg.LineCapRound)
		dc.SetLineJoin(gg.LineJoinRound)
	}
	if err := dc.StrokePath(path); err != nil {
		return nil, err
	}
	return render.ToRGBA(dc.Image()), nil
}

// CheckPath returns what is wrong with the Path of a [Shape].
func CheckPath(path string) error {
	_, err := parsePath(path)
	return err
}

func parsePath(d string) (*gg.Path, error) {
	path, err := gg.ParseSVGPath(d)
	if err != nil {
		return nil, errors.New(strings.TrimPrefix(err.Error(), "gg: ParseSVGPath: "))
	}
	if path.NumVerbs() > 0 && path.Verbs()[0] != gg.MoveTo {
		return nil, errors.New("a path begins with M")
	}
	for _, v := range path.Coords() {
		if math.Abs(v) > 1e6 || math.IsNaN(v) {
			return nil, errors.New("a number is too large")
		}
	}
	return path, nil
}

func floorTo(v, scale float32) float32 {
	return float32(math.Floor(float64(v*scale))) / scale
}

func clipShape(dc *gg.Context, x, y, w, h float64) {
	dc.DrawRectangle(x, y, w, h)
	dc.Clip()
}

// firstPart returns a path up to a part of its length, as lines that are too
// short to see.
func firstPart(path *gg.Path, part float64) *gg.Path {
	lines := polylines(path)
	total := 0.0
	for _, line := range lines {
		for i := 1; i < len(line); i++ {
			total += line[i].Distance(line[i-1])
		}
	}
	left := total * part
	out := gg.NewPath()
	for _, line := range lines {
		if left <= 0 {
			break
		}
		out.MoveTo(line[0].X, line[0].Y)
		for i := 1; i < len(line) && left > 0; i++ {
			d := line[i].Distance(line[i-1])
			to := line[i]
			if d > left {
				to = line[i-1].Lerp(line[i], left/d)
			}
			out.LineTo(to.X, to.Y)
			left -= d
		}
	}
	return out
}

// polylines returns each piece of a path as points.
func polylines(path *gg.Path) [][]gg.Point {
	const steps = 32 // of a curve
	var all [][]gg.Point
	var line []gg.Point
	end := func() {
		if len(line) > 1 {
			all = append(all, line)
		}
		line = nil
	}
	path.Iterate(func(verb gg.PathVerb, c []float64) {
		switch verb {
		case gg.MoveTo:
			end()
			line = []gg.Point{gg.Pt(c[0], c[1])}
		case gg.LineTo:
			line = append(line, gg.Pt(c[0], c[1]))
		case gg.QuadTo:
			a, b, d := line[len(line)-1], gg.Pt(c[0], c[1]), gg.Pt(c[2], c[3])
			for i := 1; i <= steps; i++ {
				t := float64(i) / steps
				line = append(line, a.Lerp(b, t).Lerp(b.Lerp(d, t), t))
			}
		case gg.CubicTo:
			a, b, d, e := line[len(line)-1], gg.Pt(c[0], c[1]), gg.Pt(c[2], c[3]), gg.Pt(c[4], c[5])
			for i := 1; i <= steps; i++ {
				t := float64(i) / steps
				m := b.Lerp(d, t)
				line = append(line, a.Lerp(b, t).Lerp(m, t).Lerp(m.Lerp(d.Lerp(e, t), t), t))
			}
		case gg.Close:
			start := line[0]
			line = append(line, start)
			end()
			line = []gg.Point{start} // a path can go on from here
		}
	})
	end()
	return all
}
