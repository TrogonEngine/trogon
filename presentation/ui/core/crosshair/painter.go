package crosshair

import (
	"github.com/trogonengine/trogon/presentation/ui/geometry"
	"github.com/trogonengine/trogon/presentation/ui/widget"
)

// Painter draws a crosshair in a style of its own, such as that of a game. The
// crosshair keeps its size, and says when to draw.
type Painter interface {
	PaintCrosshair(canvas widget.Canvas, state PaintState)
}

// PaintState is what a crosshair looks like now.
type PaintState struct {
	Shape     Shape
	Bounds    geometry.Rect // around the center
	Open      float32       // from the center to the lines and the circle, with the spread
	Length    float32       // of the lines
	Thickness float32       // of the lines, and the radius of the dot
	Outline   float32       // width of the edge
	Color     widget.Color
}

// DefaultPainter draws plain shapes with a dark edge, or a bright one around a
// dark crosshair. Another painter can use
// it for those that it does not draw itself.
type DefaultPainter struct{}

// PaintCrosshair draws the edge and then the crosshair.
func (DefaultPainter) PaintCrosshair(canvas widget.Canvas, p PaintState) {
	if p.Outline > 0 {
		edge := widget.RGBA(0, 0, 0, .7*p.Color.A)
		if .3*p.Color.R+.59*p.Color.G+.11*p.Color.B < .25 {
			edge = widget.RGBA(1, 1, 1, .7*p.Color.A)
		}
		p.draw(canvas, p.Outline, edge)
	}
	p.draw(canvas, 0, p.Color)
}

// draw draws all pieces, larger by an edge.
func (p *PaintState) draw(canvas widget.Canvas, edge float32, color widget.Color) {
	center, open, thick, half := p.Bounds.Center(), p.Open, p.Thickness, p.Thickness/2
	line := func(x, y, width, height float32) {
		canvas.DrawRect(geometry.NewRect(center.X+x, center.Y+y, width, height).Expand(edge), color)
	}
	switch p.Shape {
	case Cross, CrossDot, Tee:
		line(open, -half, p.Length, thick)
		line(-open-p.Length, -half, p.Length, thick)
		line(-half, open, thick, p.Length)
		if p.Shape != Tee {
			line(-half, -open-p.Length, thick, p.Length)
		}
	case Circle, CircleDot:
		canvas.StrokeCircle(center, open+half, color, thick+2*edge)
	}
	switch p.Shape {
	case Dot, CrossDot, CircleDot:
		canvas.DrawCircle(center, thick+edge, color)
	}
}
