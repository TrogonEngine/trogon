package designer

import (
	"io/fs"
	"sync/atomic"
	"time"

	"github.com/trogonengine/trogon/presentation/ui/drawing/primitives"
	"github.com/trogonengine/trogon/presentation/ui/input/event"
	"github.com/trogonengine/trogon/presentation/ui/screen"
	"github.com/trogonengine/trogon/presentation/ui/widget"
)

// Designer is the whole editor as one widget. Make one with [New].
type Designer struct {
	*primitives.BoxWidget

	ed      *Editor
	canvas  *Canvas
	ctx     widget.Context
	every   time.Duration
	stop    func()
	changed atomic.Bool
}

// Canvas returns the view of the screen.
func (d *Designer) Canvas() *Canvas { return d.canvas }

// Watch shows changes that others make to the files, such as in a text
// editor, as often as given. A change of the screen itself is one step of
// undo. It is ignored while there are changes that are not saved; saving
// decides what happens then.
func (d *Designer) Watch(every time.Duration) *Designer {
	d.every = every
	d.watch()
	return d
}

func (d *Designer) watch() {
	if d.stop != nil {
		d.stop()
		d.stop = nil
	}
	files := d.ed.folder()
	if d.ctx == nil || d.ctx.Scheduler() == nil || d.every <= 0 || files == nil {
		return
	}
	sched := d.ctx.Scheduler()
	var others []string
	if d.ed.view != nil {
		others = d.ed.view.Files()
	}
	d.stop = screen.WatchFiles(files, d.ed.name, others, d.every, func() {
		d.changed.Store(true)
		sched.MarkDirty(d)
	})
}

// Mount starts watching the files.
func (d *Designer) Mount(ctx widget.Context) {
	d.BoxWidget.Mount(ctx)
	d.ctx = ctx
	d.watch()
}

// Unmount stops watching them.
func (d *Designer) Unmount() {
	d.ctx = nil
	d.watch()
	d.BoxWidget.Unmount()
}

// TickAnimation takes over a change of the files before the frame is laid
// out.
func (d *Designer) TickAnimation(widget.Context) {
	if !d.changed.Swap(false) {
		return
	}
	if text, err := fs.ReadFile(d.ed.options.Files, d.ed.name); err == nil && string(text) != d.ed.saved && !d.ed.Dirty() {
		d.ed.SetText(string(text))
		d.ed.Saved(string(text))
	} else {
		d.ed.Refresh() // a form or a picture
	}
	d.watch()
}

// Event gives keys that no control wants to the canvas, so that Ctrl+Z and
// Delete work wherever the focus is.
func (d *Designer) Event(ctx widget.Context, e event.Event) bool {
	if d.BoxWidget.Event(ctx, e) {
		return true
	}
	k, ok := e.(*event.KeyEvent)
	return ok && k.KeyType != event.KeyRelease && d.canvas.key(k)
}

var (
	_ widget.Lifecycle       = (*Designer)(nil)
	_ widget.AnimationTicker = (*Designer)(nil)
)
