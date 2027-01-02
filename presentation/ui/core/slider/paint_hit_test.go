package slider_test

import (
	"testing"

	"github.com/trogonengine/trogon/presentation/ui/core/slider"
	"github.com/trogonengine/trogon/presentation/ui/geometry"
	"github.com/trogonengine/trogon/presentation/ui/input/event"
	"github.com/trogonengine/trogon/presentation/ui/theme/cupertino"
	"github.com/trogonengine/trogon/presentation/ui/theme/devtools"
	"github.com/trogonengine/trogon/presentation/ui/widget"
)

// Capture the center drawn by the painter independently of the event math.
// These two painters render a single circle when there are no marks.
type thumbCenterProbe struct {
	recordingCanvas
	center  geometry.Point
	circles int
}

func (p *thumbCenterProbe) DrawCircle(center geometry.Point, _ float32, _ widget.Color) {
	p.center = center
	p.circles++
}

func TestClickAtPaintedThumbPreservesValue(t *testing.T) {
	for _, tc := range []struct {
		name    string
		painter slider.Painter
	}{
		{"DevTools", devtools.SliderPainter{}},
		{"Cupertino", cupertino.SliderPainter{}},
	} {
		for _, orientation := range []slider.Orientation{slider.Horizontal, slider.Vertical} {
			t.Run(tc.name+"/"+orientation.String(), func(t *testing.T) {
				ctx := widget.NewContext()
				// At the midpoint different thumb radii give the same center.
				w := slider.New(
					slider.Value(25),
					slider.OrientationOpt(orientation),
					slider.PainterOpt(tc.painter),
					slider.OnChange(func(v float32) { t.Errorf("click without dragging changed 25 to %v", v) }),
					slider.OnCommit(func(v float32) { t.Errorf("click without dragging committed %v", v) }),
				)
				bounds := geometry.NewRect(12, 18, 200, 40)
				if orientation == slider.Vertical {
					bounds = geometry.NewRect(12, 18, 40, 200)
				}
				w.SetBounds(bounds)
				canvas := &thumbCenterProbe{}
				w.Draw(ctx, canvas)
				pt := canvas.center
				if canvas.circles != 1 || !bounds.Contains(pt) {
					t.Fatalf("expected one visible thumb, got %d circles, last center %v", canvas.circles, pt)
				}
				press := event.NewMouseEvent(event.MousePress, event.ButtonLeft, event.ButtonStateLeft, pt, pt, event.ModNone)
				release := event.NewMouseEvent(event.MouseRelease, event.ButtonLeft, 0, pt, pt, event.ModNone)
				if !w.Event(ctx, press) || !w.Event(ctx, release) {
					t.Fatal("slider did not handle click on its own thumb")
				}
			})
		}
	}
}
