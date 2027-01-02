package studio

import (
	"fmt"
	"image"

	"github.com/trogonengine/trogon/actors/animation/entity"
	"github.com/trogonengine/trogon/foundation/core"
	theme "github.com/trogonengine/trogon/presentation/ui/style/studio"
)

func curveField(k core.ValueKind) bool {
	switch k {
	case core.KindVec2, core.KindVec3, core.KindVec4, core.KindQuat, core.KindFloat32, core.KindFloat64:
		return true
	}
	return false
}

// Dragging here edits a private segment until Apply. The time axis
// includes the whole interval from the current key to the next one.
func (d *clipDesk) editCurve(i int) {
	d.pause()
	keys := d.track().Keys
	curve := entity.Curve{X1: 1.0 / 3, X2: 2.0 / 3, Y2: 1}
	if keys[i].Curve != nil {
		curve = *keys[i].Curve
	}
	back := func() { d.e.showSheet(d.s); d.preview() }
	s := &sheet{name: "animation-curve", title: fmt.Sprintf("Easing · Frames %d–%d", keys[i].Frame, keys[i+1].Frame), note: "Drag either handle. Time runs left to right and progress rises from 0 to 100%.", chart: 222, back: back}
	var layer *image.RGBA
	var box image.Rectangle
	point := func(x, y float64) axisPoint {
		return axisPoint{float32(box.Min.X) + float32(x)*float32(box.Dx()), float32(box.Max.Y) - float32(y)*float32(box.Dy())}
	}
	s.paintChart = func(p painter, r image.Rectangle) {
		s.canvas = r
		box = r.Inset(12)
		if box.Empty() {
			return
		}
		l := p.axisLayer(r)
		for j := range 5 {
			f := float64(j) / 4
			l.stroke(point(f, 0), point(f, 1), 1, theme.Steel, 155)
			l.stroke(point(0, f), point(1, f), 1, theme.Steel, 155)
		}
		a, b := point(curve.X1, curve.Y1), point(curve.X2, curve.Y2)
		l.stroke(point(0, 0), a, 1.5, theme.Orange, 210)
		l.stroke(point(1, 1), b, 1.5, theme.Jade, 210)
		prev := point(0, 0)
		for j := 1; j <= 100; j++ {
			x := float64(j) / 100
			next := point(x, curve.At(x))
			l.stroke(prev, next, 2, theme.Bright, 255)
			prev = next
		}
		l.square(a, 6, theme.Orange)
		l.square(b, 6, theme.Jade)
		l.draw(&layer)
	}
	var second bool
	s.stroke = func(pt image.Point, first bool) {
		if box.Empty() {
			return
		}
		if first {
			pos := axisAt(pt)
			second = pos.Sub(point(curve.X2, curve.Y2)).LenSqr() < pos.Sub(point(curve.X1, curve.Y1)).LenSqr()
		}
		x := min(1, max(0, float64(pt.X-box.Min.X)/float64(box.Dx())))
		y := min(1, max(0, float64(box.Max.Y-pt.Y)/float64(box.Dy())))
		if second {
			curve.X2, curve.Y2 = x, y
		} else {
			curve.X1, curve.Y1 = x, y
		}
		d.e.redraw()
	}
	s.rows = func(string) []sheetRow {
		return []sheetRow{
			{label: fmt.Sprintf("Start %.2f, %.2f     End %.2f, %.2f", curve.X1, curve.Y1, curve.X2, curve.Y2), heading: true},
			{label: "Ease in", do: func() { curve = entity.Curve{X1: .42, X2: 1, Y2: 1} }},
			{label: "Ease out", do: func() { curve = entity.Curve{X2: .58, Y2: 1} }},
			{label: "Ease in and out", do: func() { curve = entity.Curve{X1: .42, X2: .58, Y2: 1} }},
		}
	}
	apply := func() {
		if err := d.change(false, func() {
			key := &d.track().Keys[i]
			c := curve
			key.Ease, key.Curve = "curve", &c
		}); err != nil {
			s.problem = sentence(err)
			return
		}
		back()
	}
	s.foot = []popupItem{{action{label: "Apply", primary: true}, apply}, {action{label: "Cancel", key: "Esc"}, back}}
	d.e.showSheet(s)
}
