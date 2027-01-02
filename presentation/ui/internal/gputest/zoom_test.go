//go:build !nogpu

package gputest

import (
	"fmt"
	"math"
	"testing"

	"github.com/gogpu/gpucontext"
	"github.com/gogpu/gputypes"
	"github.com/trogonengine/trogon/presentation/ui/app"
	"github.com/trogonengine/trogon/presentation/ui/desktop"
	"github.com/trogonengine/trogon/presentation/ui/drawing/primitives"
	"github.com/trogonengine/trogon/presentation/ui/geometry"
	"github.com/trogonengine/trogon/presentation/ui/input/event"
	"github.com/trogonengine/trogon/presentation/ui/widget"
)

// stripes fills its place with lines of 10 units, black and white.
type stripes struct{ widget.WidgetBase }

func (s *stripes) Layout(_ widget.Context, c geometry.Constraints) geometry.Size {
	return c.Biggest()
}

func (s *stripes) Event(widget.Context, event.Event) bool { return false }

func (s *stripes) Draw(_ widget.Context, canvas widget.Canvas) {
	b := s.Bounds()
	for i, x := 0, b.Min.X; x < b.Max.X; i, x = i+1, x+10 {
		color := widget.ColorBlack
		if i%2 == 1 {
			color = widget.ColorWhite
		}
		canvas.DrawRect(geometry.NewRect(x, b.Min.Y, 10, b.Height()), color)
	}
}

// The interface is sharp and covers every pixel of the window when a unit has a
// broken number of pixels, in the root as well as in a boundary of its own whose
// height is a fraction, and after the scale has changed.
func TestRendererZoom(t *testing.T) {
	p := hardwareDevice(t)
	const w, h = 301, 43
	tg := newTarget(t, p.device, w, h)

	inner := &stripes{}
	inner.SetRepaintBoundary(true)
	outer := &stripes{}
	uiApp := app.New(app.WithWindowProvider(&gpucontext.NullWindowProvider{W: w, H: h, SF: 1}))
	uiApp.SetRoot(primitives.VBox(
		primitives.Expanded(inner), primitives.Expanded(outer),
	).CrossAlign(primitives.CrossAxisStretch))
	r, err := desktop.NewRenderer(p, uiApp)
	if err != nil {
		t.Fatalf("NewRenderer: %v", err)
	}
	defer r.Close()

	for _, zoom := range []float32{1, 1.1, 1.3, 1.5, 2, 1.1} {
		t.Run(fmt.Sprint(zoom), func(t *testing.T) {
			uiApp.SetScale(zoom)
			if err := r.Draw(desktop.Target{
				View: tg.handle(), Width: w, Height: h,
				LoadOp: gputypes.LoadOpClear, ClearColor: gputypes.Color{G: 1, A: 1},
			}); err != nil {
				t.Fatalf("Draw: %v", err)
			}
			data, line := pixels(t, p.device, tg), int(math.Round(float64(zoom)*10))
			seam := int(inner.Bounds().Max.Y * zoom) // smoothed edges on both sides
			for y := range h {
				if y >= seam-1 && y <= seam+1 {
					continue
				}
				for x := range w {
					want := [4]byte{0, 0, 0, 255}
					if x/line%2 == 1 {
						want = [4]byte{255, 255, 255, 255}
					}
					if got := rgba(data, w, x, y); !near(got, want) {
						t.Fatalf("pixel (%d, %d) is %v, want %v", x, y, got, want)
					}
				}
			}
		})
	}
}
