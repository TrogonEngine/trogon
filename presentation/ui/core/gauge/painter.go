package gauge

import (
	"math"

	"github.com/trogonengine/trogon/presentation/ui/geometry"
	"github.com/trogonengine/trogon/presentation/ui/widget"
)

// Painter draws a gauge in a style of its own, such as that of a game. The
// gauge keeps its size, and says when to draw.
type Painter interface {
	PaintGauge(canvas widget.Canvas, state PaintState)
}

// PaintState is what a gauge shows now.
type PaintState struct {
	Value     float64 // from 0 to 1
	Shape     Shape
	Bounds    geometry.Rect
	Thickness float32 // how high a bar is, and how wide the line of the round shapes
	Segments  int     // at least 1
	Color     widget.Color
	Track     widget.Color // of the rest
	Low       bool         // whether Color is the one of a low value
}

// DefaultPainter draws plain shapes. Another painter can use it for those that
// it does not draw itself.
type DefaultPainter struct{}

// PaintGauge draws the gauge.
func (DefaultPainter) PaintGauge(canvas widget.Canvas, p PaintState) {
	if p.Shape == Circle || p.Shape == Arc {
		p.drawRound(canvas)
	} else {
		p.drawStraight(canvas)
	}
}

const segmentGap = 3

// drawStraight draws a bar, from the left or from the bottom.
func (p *PaintState) drawStraight(canvas widget.Canvas) {
	b, up := p.Bounds, p.Shape == Column
	long, across := b.Width(), b.Height()
	if up {
		long, across = across, long
	}
	thick := min(p.Thickness, across)
	n := float32(p.Segments)
	each := (long - segmentGap*(n-1)) / n
	if each <= 0 {
		n, each = 1, long
	}
	// piece returns what is between two distances from the start.
	piece := func(from, length float32) geometry.Rect {
		if up {
			return geometry.NewRect(b.Min.X+(across-thick)/2, b.Max.Y-from-length, thick, length)
		}
		return geometry.NewRect(b.Min.X+from, b.Min.Y+(across-thick)/2, length, thick)
	}
	for i := range int(n) {
		from := float32(i) * (each + segmentGap)
		r, radius := piece(from, each), min(thick, each)/2
		canvas.DrawRoundRect(r, p.Track, radius)
		part := filled(p.Value, i, int(n))
		if part <= 0 {
			continue
		}
		// The end stays round, and a little value is a narrow piece of it.
		canvas.PushClipRoundRect(r, radius)
		canvas.DrawRoundRect(piece(from, each*part), p.Color, min(radius, each*part/2))
		canvas.PopClip()
	}
}

// filled returns how full one of n segments is.
func filled(value float64, i, n int) float32 {
	return float32(min(max(value*float64(n)-float64(i), 0), 1))
}

func (p *PaintState) drawRound(canvas widget.Canvas) {
	d := min(p.Bounds.Width(), p.Bounds.Height())
	thick := min(p.Thickness, d/2)
	radius := (d - thick) / 2
	start, sweep, gaps := -math.Pi/2, 2*math.Pi, p.Segments // one gap after each
	if p.Shape == Arc {
		start, sweep, gaps = .75*math.Pi, 1.5*math.Pi, p.Segments-1
	}
	if p.Segments == 1 {
		gaps = 0
	}
	gap := segmentGap / float64(radius)
	each := (sweep - gap*float64(gaps)) / float64(p.Segments)
	n := p.Segments
	if each <= 0 {
		n, gap, each = 1, 0, sweep
	}
	for i := range n {
		from := start + float64(i)*(each+gap)
		arc(canvas, p.Bounds.Center(), radius, from, each, p.Track, thick)
		if part := filled(p.Value, i, n); part > 0 {
			arc(canvas, p.Bounds.Center(), radius, from, each*float64(part), p.Color, thick)
		}
	}
}

func arc(canvas widget.Canvas, center geometry.Point, radius float32, from, sweep float64, color widget.Color, thick float32) {
	if s, ok := canvas.(widget.ArcStroker); ok {
		s.StrokeArcStyled(center, radius, from, sweep, color, thick, widget.LineCapButt)
		return
	}
	canvas.StrokeArc(center, radius, from, sweep, color, thick)
}
