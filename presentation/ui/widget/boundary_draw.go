package widget

import (
	"github.com/trogonengine/trogon/presentation/ui/geometry"
	"github.com/trogonengine/trogon/presentation/ui/internal/units"
)

// SceneRecorder creates a recording Canvas that writes draw commands into a
// SceneCache. This is the dependency-injection point for ADR-024 Phase 2:
// the widget package cannot import internal/render (circular dep), so the
// app layer registers a factory function that creates SceneCanvas instances.
//
// The returned Canvas records all drawing operations into the given scene.
// After recording, the scene can be replayed via Canvas.ReplayScene.
//
// Parameters:
//   - s: the SceneCache to record into (must not be nil)
//   - width, height: dimensions of the recording canvas
//
// Returns a Canvas that records into s, and a cleanup function that must
// be called after recording is complete (e.g., SceneCanvas.Close).
type SceneRecorder func(s SceneCache, width, height int) (Canvas, func())

// sceneRecorderFactory holds the registered SceneRecorder factory.
// Set by the app layer during initialization via RegisterSceneRecorder.
var sceneRecorderFactory SceneRecorder

// RegisterSceneRecorder registers the factory function for creating scene
// recording canvases. This must be called by the app layer before any
// boundary draws occur (typically in package init or Window creation).
//
// Example (from app package):
//
//	widget.RegisterSceneRecorder(func(s widget.SceneCache, w, h int) (widget.Canvas, func()) {
//	    recorder := render.NewSceneCanvas(s.(*scene.Scene), w, h)
//	    return recorder, recorder.Close
//	})
func RegisterSceneRecorder(factory SceneRecorder) {
	sceneRecorderFactory = factory
}

// GetSceneRecorderFactory returns the registered SceneRecorder factory.
// Returns nil if no factory has been registered.
func GetSceneRecorderFactory() SceneRecorder {
	return sceneRecorderFactory
}

// DirectBoundaryCanvas is a canvas whose repaint boundaries draw their
// widgets into it as any other widget, without a scene. A canvas in memory
// does so when replaying a scene costs more than drawing again, as without a
// GPU.
type DirectBoundaryCanvas interface {
	DrawsBoundariesDirectly() bool
}

// boundaryWidget is the interface that widgets with WidgetBase boundary
// support must satisfy. All methods are provided by WidgetBase embedding.
type boundaryWidget interface {
	Widget
	IsRepaintBoundary() bool
	IsSceneDirty() bool
	CachedScene() SceneCache
	SetCachedScene(SceneCache)
	ClearSceneDirty()
	SceneCacheSize() (int, int)
	SetSceneCacheSize(int, int)
	SetOnBoundaryDirty(func())
	Bounds() geometry.Rect
}

// drawBoundaryWidget handles the draw pass for a widget that has
// isRepaintBoundary == true. It implements the cache-hit/miss logic:
//
//   - Cache hit (not dirty, scene exists): replay cached scene with damage
//     suppression (clean content hasn't changed, must not inflate damage list).
//   - Cache miss (dirty or first draw): record child Draw into scene, then replay.
//
// This is called from drawTreeRecursive when the widget is a boundary.
// If no SceneRecorder factory is registered, falls back to normal draw.
func drawBoundaryWidget(w Widget, ctx Context, canvas Canvas, stats *DrawStats) { //nolint:gocyclo,cyclop,funlen // boundary recording is inherently complex (cache hit/miss, dirty callback, size change, screen origin, device scale)
	bw, ok := w.(boundaryWidget)
	if !ok || sceneRecorderFactory == nil {
		// Fallback: draw normally without boundary caching.
		w.Draw(ctx, canvas)
		return
	}

	// Wire onBoundaryDirty callback on first Draw so that future
	// SetNeedsRedraw → propagateDirtyUpward → InvalidateScene
	// triggers RequestRedraw on the window. Without this, dirty flags
	// are set but the render loop never wakes up.
	if bw.CachedScene() == nil && bw.IsSceneDirty() && ctx != nil {
		capturedBW := bw
		bw.SetOnBoundaryDirty(func() {
			ctx.InvalidateRect(capturedBW.Bounds())
		})
	}

	// Get widget dimensions from bounds.
	bounds := bw.Bounds()
	width := units.Whole(bounds.Width())
	height := units.Whole(bounds.Height())

	if width <= 0 || height <= 0 {
		// Widget has not been laid out yet (zero bounds). Fall back to normal
		// draw without scene caching. This happens when DrawTo is called before
		// layout (e.g., in tests or host-managed mode before first Frame).
		w.Draw(ctx, canvas)
		return
	}

	if dc, ok := canvas.(DirectBoundaryCanvas); ok && dc.DrawsBoundariesDirectly() {
		drawBoundaryDirectly(w, bw, ctx, canvas)
		return
	}

	// Check for size change — invalidate cache if dimensions changed.
	cw, ch := bw.SceneCacheSize()
	if cw != width || ch != height {
		bw.SetSceneCacheSize(width, height)
		bw.SetCachedScene(nil) // Force re-record on size change.
	}

	// Cache hit: boundary is clean and we have a cached scene.
	if !bw.IsSceneDirty() && bw.CachedScene() != nil {
		if stats != nil {
			stats.CachedWidgets++
		}
		// Stamp screen origin even on cache hit so dirty.Collector gets
		// correct screen positions. Draw is NOT called on cache hit,
		// so StampScreenOrigin inside Draw never runs.
		StampScreenOrigin(w, canvas)
		canvas.PushTransform(bounds.Min.Sub(sceneCorner(w)))
		if dc, ok2 := canvas.(DamageController); ok2 {
			dc.SetDamageTracking(false)
		}
		canvas.ReplayScene(bw.CachedScene())
		if dc, ok2 := canvas.(DamageController); ok2 {
			dc.SetDamageTracking(true)
		}
		canvas.PopTransform()

		PlaceSkippedBoundaries(w)
		drawChildBoundaries(w, ctx, canvas, stats, true)
		return
	}

	// Cache miss: record child drawing into a scene.
	cachedScene := bw.CachedScene()
	if cachedScene == nil {
		cachedScene = NewSceneCache()
	}
	cachedScene.Reset()

	scale := float32(1)
	if ctx != nil {
		scale = ctx.Scale()
	}
	over := UpdateSceneOverflow(w, scale)
	recorder, cleanup := sceneRecorderFactory(cachedScene, width+int(over.Horizontal()), height+int(over.Vertical()))
	// Set screen-space base offset so StampScreenOrigin inside Draw computes
	// correct screen positions for dirty.Collector. Without this, PushTransform
	// (-bounds.Min) shifts TransformOffset to local coords → ScreenOrigin = (0,0)
	// → overlay shows dirty regions at wrong positions.
	// Flutter: PaintingContext carries offset from parent for screen-space mapping.
	screenBase := canvas.TransformOffset().Add(canvas.ScreenOriginBase()).Add(bounds.Min).Sub(over.TopLeft())
	type screenBaseSetter interface{ SetScreenOriginBase(geometry.Point) }
	if sbs, ok := recorder.(screenBaseSetter); ok {
		sbs.SetScreenOriginBase(screenBase)
	}
	// Propagate device scale for HiDPI-aware SVG icon rasterization (ADR-026).
	if ds, ok := recorder.(DeviceScaler); ok {
		ds.SetDeviceScale(scale)
	}
	UseTextFonts(ctx, recorder)
	StampScreenOrigin(w, canvas)
	recorder.PushTransform(over.TopLeft().Sub(bounds.Min))

	// Clear dirty BEFORE Draw so we can detect re-dirtying during Draw.
	// Animated widgets (spinner) call SetNeedsRedraw(true) inside Draw
	// to request the next animation frame. If we cleared AFTER Draw,
	// we'd erase that request → animation freezes at 1fps.
	// Flutter: PaintingContext clears _needsPaint BEFORE calling paint().
	bw.ClearSceneDirty()
	ClearRedrawInTree(w)

	// Suppress boundary dirty callback during Draw recording (see ADR-007
	// AnimationScheduler). Animated widgets defer render via ScheduleAnimationFrame.
	type dirtySuppressor interface{ SetSuppressDirtyCallback(bool) }
	if ds, ok := w.(dirtySuppressor); ok {
		ds.SetSuppressDirtyCallback(true)
	}
	RecordSkippedBoundaries(w, func() { w.Draw(ctx, recorder) })
	if ds, ok := w.(dirtySuppressor); ok {
		ds.SetSuppressDirtyCallback(false)
	}
	recorder.PopTransform()
	cleanup()

	// Store the freshly recorded scene.
	bw.SetCachedScene(cachedScene)

	// Replay the freshly recorded scene into the parent canvas.
	canvas.PushTransform(bounds.Min.Sub(over.TopLeft()))
	canvas.ReplayScene(cachedScene)
	canvas.PopTransform()
	PlaceSkippedBoundaries(w)
	drawChildBoundaries(w, ctx, canvas, stats, false)
}

// sceneCorner returns how far the scene of a boundary begins before its
// bounds.
func sceneCorner(w Widget) geometry.Point {
	if b, ok := w.(interface{ SceneOverflow() geometry.Insets }); ok {
		return b.SceneOverflow().TopLeft()
	}
	return geometry.Point{}
}

// drawBoundaryDirectly draws a boundary as the recording does, but into the
// canvas, and keeps no scene.
func drawBoundaryDirectly(w Widget, bw boundaryWidget, ctx Context, canvas Canvas) {
	bw.SetCachedScene(nil) // what was recorded before is old
	StampScreenOrigin(w, canvas)
	// As for a recording: what becomes dirty while it draws is drawn in the
	// next frame, and asks for that itself.
	bw.ClearSceneDirty()
	ClearRedrawInTree(w)
	type dirtySuppressor interface{ SetSuppressDirtyCallback(bool) }
	if ds, ok := w.(dirtySuppressor); ok {
		ds.SetSuppressDirtyCallback(true)
		defer ds.SetSuppressDirtyCallback(false)
	}
	w.Draw(ctx, canvas)
}
