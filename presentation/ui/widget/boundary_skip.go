package widget

import (
	"github.com/trogonengine/trogon/presentation/ui/geometry"
)

// A recording leaves out the repaint boundaries that it comes by: they have
// scenes of their own, drawn on top. It notes where each of them is, and that
// must follow when the recording is shown again somewhere else.

// skippedBoundaries is what a widget with a recorded scene knows of the
// boundaries that are not in it.
type skippedBoundaries struct {
	all    []skippedBoundary
	at     geometry.Point // where the widget was when everything below it was placed
	clip   geometry.Rect  // and its own clip then
	placed bool
}

// skippedBoundary is a boundary that a recording came by.
type skippedBoundary struct {
	boundary placedBoundary
	origin   geometry.Point // from the corner of the recorded widget
	clip     geometry.Rect  // of the containers in between, from there too
}

// placedBoundary is a boundary of which a place on the screen is noted.
type placedBoundary interface {
	ScreenOrigin() geometry.Point
	SetScreenOrigin(geometry.Point)
	IsScreenOriginValid() bool
	HasCompositorClip() bool
	CompositorClip() geometry.Rect
	SetCompositorClip(geometry.Rect)
}

// recordedWidget is implemented by [WidgetBase].
type recordedWidget interface {
	placedBoundary
	Parent() Widget
	Bounds() geometry.Rect
	skippedBoundaries() skippedBoundaries
	setSkippedBoundaries(skippedBoundaries)
}

func (w *WidgetBase) skippedBoundaries() skippedBoundaries {
	w.mu.RLock()
	defer w.mu.RUnlock()
	return w.skipped
}

func (w *WidgetBase) setSkippedBoundaries(s skippedBoundaries) {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.skipped = s
}

// everywhere is the clip of a boundary that no container clips.
var everywhere = geometry.Rect{Min: geometry.Pt(-1e9, -1e9), Max: geometry.Pt(1e9, 1e9)}

// RecordSkippedBoundaries calls draw, which records the scene of w, and
// remembers the boundaries that it left out. The screen origin of w must be
// set. [PlaceSkippedBoundaries] is called afterwards, and whenever the scene is
// used again.
func RecordSkippedBoundaries(w Widget, draw func()) {
	// Those that the recording does not come by again are hidden.
	eachChildBoundary(w, nil, func(_ Widget, b boundaryWidget, _ Context) {
		if c, ok := b.(placedBoundary); ok && c.HasCompositorClip() {
			c.SetCompositorClip(geometry.Rect{})
		}
	})
	draw()
	r, ok := w.(recordedWidget)
	if !ok {
		return
	}
	s := skippedBoundaries{at: r.ScreenOrigin()}
	eachChildBoundary(w, nil, func(_ Widget, b boundaryWidget, _ Context) {
		c, ok := b.(placedBoundary)
		if ok && c.HasCompositorClip() && !c.CompositorClip().IsEmpty() {
			s.all = append(s.all, skippedBoundary{c, c.ScreenOrigin().Sub(s.at), c.CompositorClip().Translate(s.at.Negate())})
		}
	})
	r.setSkippedBoundaries(s)
}

// PlaceSkippedBoundaries tells the boundaries that the scene of w leaves out
// where they are, after w was recorded or moved, and clips them like w itself.
// Everything else in w moves along.
func PlaceSkippedBoundaries(w Widget) {
	r, ok := w.(recordedWidget)
	if !ok {
		return
	}
	s, origin := r.skippedBoundaries(), r.ScreenOrigin()
	clip := everywhere
	if r.HasCompositorClip() {
		clip = r.CompositorClip()
	} else if r.Parent() == nil {
		clip = geometry.FromPointSize(origin, r.Bounds().Size()) // it fills the window
	}
	d := origin.Sub(s.at)
	if s.placed && d == (geometry.Point{}) && clip == s.clip {
		return
	}
	if d != (geometry.Point{}) {
		moveBelow(w, d)
	}
	s.at, s.clip, s.placed = origin, clip, true
	r.setSkippedBoundaries(s)
	for _, b := range s.all {
		b.boundary.SetScreenOrigin(origin.Add(b.origin))
		b.boundary.SetCompositorClip(b.clip.Translate(origin).Intersection(clip))
	}
}

// moveBelow moves everything in w. What is in a boundary moves when that is
// placed.
func moveBelow(w Widget, by geometry.Point) {
	for _, child := range w.Children() {
		if child == nil {
			continue
		}
		if p, ok := child.(placedBoundary); ok {
			if p.IsScreenOriginValid() {
				p.SetScreenOrigin(p.ScreenOrigin().Add(by))
			}
			if b, ok := child.(boundaryWidget); ok && b.IsRepaintBoundary() && p.HasCompositorClip() {
				continue
			}
		}
		if r, ok := child.(recordedWidget); ok {
			s := r.skippedBoundaries()
			s.at = s.at.Add(by)
			r.setSkippedBoundaries(s)
		}
		moveBelow(child, by)
	}
}

// DrawSkippedBoundaries places the boundaries that the scene of w leaves out,
// and draws them on top of it unless canvas records too: the recording then
// passes them on. w, which was just drawn on canvas, is no repaint boundary of
// its own. replayed tells that the scene is an old one.
func DrawSkippedBoundaries(w Widget, ctx Context, canvas Canvas, replayed bool) {
	stampCompositorClip(w, canvas)
	if r, ok := w.(recordedWidget); ok {
		// The boundary around w has hidden them while it records.
		s := r.skippedBoundaries()
		s.placed = false
		r.setSkippedBoundaries(s)
	}
	PlaceSkippedBoundaries(w)
	drawChildBoundaries(w, ctx, canvas, nil, replayed)
}

// eachChildBoundary calls fn for the closest boundaries below w, with the
// context that they are drawn with.
func eachChildBoundary(w Widget, ctx Context, fn func(Widget, boundaryWidget, Context)) {
	ctx = scopeContext(w, ctx)
	for _, child := range w.Children() {
		if v, ok := child.(interface{ IsVisible() bool }); child == nil || ok && !v.IsVisible() {
			continue
		}
		if bw, ok := child.(boundaryWidget); ok && bw.IsRepaintBoundary() {
			fn(child, bw, ctx)
			continue
		}
		eachChildBoundary(child, ctx, fn)
	}
}

// drawChildBoundaries draws the boundaries below w on top of its scene, which
// leaves them out, where its recording came by them. A canvas that records
// leaves them to the compositor. replayed tells that the scene is an old one.
func drawChildBoundaries(w Widget, ctx Context, canvas Canvas, stats *DrawStats, replayed bool) {
	if br, ok := canvas.(BoundaryRecorder); ok && br.IsBoundaryRecording() {
		return
	}
	visible := canvas.ClipBounds().Translate(canvas.TransformOffset().Negate())
	eachChildBoundary(w, ctx, func(child Widget, bw boundaryWidget, ctx Context) {
		c, ok := child.(placedBoundary)
		if !ok || !c.IsScreenOriginValid() {
			return // never shown, such as on a tab that was not opened yet
		}
		here := canvas.TransformOffset().Add(canvas.ScreenOriginBase())
		place := geometry.FromPointSize(c.ScreenOrigin().Sub(here), bw.Bounds().Size())
		if c.HasCompositorClip() {
			clip := c.CompositorClip().Translate(here.Negate()).Intersection(visible)
			if clip.IsEmpty() || !clip.Intersects(place) && !clip.Intersects(place.Inset(PaintOverflow(child).Negate())) {
				return // also keeps what is animated there from running
			}
			canvas.PushClip(clip)
			defer canvas.PopClip()
		} else if !replayed || !bw.IsSceneDirty() {
			return // its container drew it into the scene of w
		}
		canvas.PushTransform(place.Min.Sub(bw.Bounds().Min))
		drawBoundaryWidget(child, ctx, canvas, stats)
		canvas.PopTransform()
	})
}
