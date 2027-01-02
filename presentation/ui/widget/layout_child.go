package widget

import (
	"fmt"
	"os"

	"github.com/trogonengine/trogon/presentation/ui/geometry"
)

// layoutDebugEnabled turns on the layout-cache verifier (ADR-032 Phase 1c).
// Enable with GOGPU_DEBUG_LAYOUT=1. Tests flip it via [SetLayoutDebug].
var layoutDebugEnabled = os.Getenv("GOGPU_DEBUG_LAYOUT") == "1"

// SetLayoutDebug toggles the layout-cache verifier at runtime and returns the
// previous value. Intended for tests (so CI can exercise the verifier without
// an env var); production code uses GOGPU_DEBUG_LAYOUT.
func SetLayoutDebug(on bool) bool {
	prev := layoutDebugEnabled
	layoutDebugEnabled = on
	return prev
}

// layoutVerifying is set to true while the debug verifier re-runs a child's
// Layout to check the cached result. Test widgets should check
// [IsLayoutVerifying] and skip side effects (e.g. incrementing call counters)
// during verification, so GOGPU_DEBUG_LAYOUT=1 can be a global CI flag without
// double-counting (Flutter's debugCheckingIntrinsics pattern).
var layoutVerifying bool

// IsLayoutVerifying reports whether the layout-cache debug verifier is
// currently re-running a Layout call. Test widgets use this to avoid counting
// verification passes as real layout calls.
func IsLayoutVerifying() bool {
	return layoutVerifying
}

// layoutCacheable is implemented by any widget embedding [WidgetBase] (the
// cache lives on WidgetBase). Widgets that don't embed it simply never cache.
type layoutCacheable interface {
	layoutCacheLookup(geometry.Constraints) (geometry.Size, bool)
	layoutCacheStore(geometry.Constraints, geometry.Size)
}

// LayoutChild measures a child widget through the layout cache (ADR-032).
//
// Container widgets should call this instead of child.Layout(ctx, constraints)
// directly, mirroring how [DrawChild] wraps child.Draw. On a cache hit the
// child's Layout is skipped entirely; on a miss the result is cached and the
// child's nearest RepaintBoundary is marked dirty (GAP-1: paint propagation
// happens here, on the miss path, after Layout has run — not in
// MarkNeedsLayout).
//
// It returns the child's size only; positioning (SetBounds) remains the
// parent's responsibility, exactly as today.
//
// A child that does not embed [WidgetBase] (and so cannot cache) is laid out
// directly every time — same behavior as a plain child.Layout call.
func LayoutChild(child Widget, ctx Context, constraints geometry.Constraints) geometry.Size {
	if child == nil {
		return geometry.Size{}
	}

	cacher, ok := child.(layoutCacheable)
	if !ok {
		return child.Layout(ctx, constraints)
	}

	if size, hit := cacher.layoutCacheLookup(constraints); hit {
		if layoutDebugEnabled {
			verifyLayoutCacheHit(child, ctx, constraints, size)
		}
		return size
	}

	// Cache miss: run layout, cache it, and mark the subtree's boundary dirty
	// so it repaints (only changed subtrees miss, so only they repaint).
	size := child.Layout(ctx, constraints)
	cacher.layoutCacheStore(constraints, size)
	if r, ok := child.(interface{ SetNeedsRedraw(bool) }); ok {
		r.SetNeedsRedraw(true)
	}
	// MarkNeedsLayout has already set the redraw flag of the widget it was
	// called on, and SetNeedsRedraw does nothing for a flagged widget, so a
	// boundary would keep the recording it made before the change.
	if b, ok := child.(interface{ InvalidateScene() }); ok {
		b.InvalidateScene()
	}
	return size
}

// MeasureChild returns the size a child has for the constraints, for
// containers that try one size before they settle on another. Unlike the
// hits of [LayoutChild], a size from an earlier layout may be returned while
// the child is laid out for other constraints; current tells whether it is
// laid out for these. If not, or if the container chooses other constraints,
// it must call [LayoutChild] before it is done.
//
// With the last two results remembered, a child that did not change is not laid out
// again, however often its container is.
func MeasureChild(child Widget, ctx Context, constraints geometry.Constraints) (size geometry.Size, current bool) {
	m, ok := child.(interface {
		measureLookup(geometry.Constraints) (size geometry.Size, current, ok bool)
	})
	if ok {
		if size, current, hit := m.measureLookup(constraints); hit && (!current || !layoutDebugEnabled) {
			return size, current
		}
	}
	return LayoutChild(child, ctx, constraints), true
}

// verifyLayoutCacheHit re-runs the child's Layout and asserts the result
// matches the cached value. A mismatch means a layout-affecting change was made
// without a corresponding MarkNeedsLayout() call — the exact bug class the
// cache risks. Flutter performs the equivalent assertion in debug builds.
func verifyLayoutCacheHit(child Widget, ctx Context, c geometry.Constraints, cached geometry.Size) {
	layoutVerifying = true
	defer func() { layoutVerifying = false }()

	fresh := child.Layout(ctx, c)
	if fresh != cached {
		panic(fmt.Sprintf(
			"layout cache stale for %T: cached %v but recomputed %v for constraints %v — "+
				"a layout-affecting mutation is missing a MarkNeedsLayout() call",
			child, cached, fresh, c))
	}
}
