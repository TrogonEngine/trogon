//go:build !nogpu

package rastertest

import (
	"testing"

	"github.com/gogpu/gpucontext"
	"github.com/trogonengine/trogon/presentation/ui/app"
	"github.com/trogonengine/trogon/presentation/ui/desktop"
	"github.com/trogonengine/trogon/presentation/ui/drawing/primitives"
)

// BenchmarkStaticPanelFrame draws frames in which a small widget changes
// next to a static panel of 500 shapes in a RepaintBoundary: every frame
// re-renders the layer that holds both.
func BenchmarkStaticPanelFrame(b *testing.B) {
	const w, h = 256, 160
	tg := newTarget(b, w, h)
	tk := newTicker()
	p := newPanel(benchShapes)
	uiApp := app.New(app.WithWindowProvider(&gpucontext.NullWindowProvider{W: w, H: h, SF: 1}))
	uiApp.SetRoot(primitives.VBox(
		tk,
		primitives.Expanded(primitives.NewRepaintBoundary(p)),
	).CrossAlign(primitives.CrossAxisStretch))
	r, err := desktop.NewRenderer(provider{}, uiApp)
	if err != nil {
		b.Fatalf("NewRenderer: %v", err)
	}
	defer r.Close()
	for range 8 { // past promotion
		tk.tick()
		tg.draw(b, r)
	}
	b.ReportAllocs()
	b.ResetTimer()
	for b.Loop() {
		tk.tick()
		tg.draw(b, r)
	}
}

var benchShapes = 500
