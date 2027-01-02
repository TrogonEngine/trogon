package app

import (
	"testing"
	"unsafe"

	"github.com/gogpu/gpucontext"
	"github.com/trogonengine/trogon/presentation/ui/core/gpuview"
	"github.com/trogonengine/trogon/presentation/ui/drawing/compositor"
	"github.com/trogonengine/trogon/presentation/ui/drawing/primitives"
	"github.com/trogonengine/trogon/presentation/ui/geometry"
	"github.com/trogonengine/trogon/presentation/ui/widget"
)

// TestGPUView_TextureFollowsLayout runs a GPUView through the render loop's
// paint and layer-tree steps. The view prefers 320x240 but its column is
// 200 wide, at scale 2 inside a padded boundary panel: the texture must be
// 400 physical pixels wide and composited 200 logical pixels wide at the
// view's own position.
func TestGPUView_TextureFollowsLayout(t *testing.T) {
	prev := widget.GetSceneRecorderFactory()
	widget.RegisterSceneRecorder(testSceneRecorder)
	defer widget.RegisterSceneRecorder(prev)

	var allocated [][2]int
	var dummy int
	ctx := widget.NewContext()
	ctx.SetScale(2)
	ctx.SetOnInvalidateRect(func(geometry.Rect) {})
	ctx.SetOnCreateGPUTexture(func(w, h int) (any, func()) {
		allocated = append(allocated, [2]int{w, h})
		return gpucontext.NewTextureView(unsafe.Pointer(&dummy)), func() {}
	})

	view := gpuview.New(gpuview.Size(320, 240))
	panel := primitives.VBox(view).Padding(10)
	panel.SetRepaintBoundary(true)
	root := primitives.VBox(panel).Padding(20)
	root.SetRepaintBoundary(true)
	widget.LayoutChild(root, ctx, geometry.Tight(geometry.Sz(260, 600)))
	root.SetScreenOrigin(geometry.Point{})

	PaintBoundaryLayersWithContext(root, nil, ctx)

	if len(allocated) != 1 || allocated[0] != [2]int{400, 480} {
		t.Fatalf("allocated %v, want one 400x480 texture", allocated)
	}
	var exts []*compositor.ExternalTextureLayer
	collectExternalTextureLayers(UpdateLayerTree(root, nil), &exts)
	if len(exts) != 1 {
		t.Fatalf("got %d ExternalTextureLayers, want 1", len(exts))
	}
	ext := exts[0]
	if ext.X() != 30 || ext.Y() != 30 || ext.Width() != 200 || ext.Height() != 240 {
		t.Errorf("texture composited at (%.0f, %.0f) %dx%d, want (30, 30) 200x240",
			ext.X(), ext.Y(), ext.Width(), ext.Height())
	}
}
