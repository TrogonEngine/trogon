package screen

import (
	"cmp"
	"errors"
	"io/fs"
	"path"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/trogonengine/trogon/presentation/ui/drawing/primitives"
	"github.com/trogonengine/trogon/presentation/ui/geometry"
	"github.com/trogonengine/trogon/presentation/ui/widget"
)

// Screen is a widget that shows a screen file, and can read it again while
// the program runs:
//
//	s := screen.Open("pause.screen", screen.Options{Files: os.DirFS("ui"), Data: data})
//	s.Watch(250 * time.Millisecond) // while developing
//	window.SetRoot(s)
//
// If the file has mistakes, it keeps showing what worked last, and
// [Screen.Err] returns them.
type Screen struct {
	*primitives.BoxWidget

	// OnLoad is called after each [Screen.Reload], with its error, and when a
	// new size brings other widgets, such as to find widgets by id again.
	OnLoad func(error)

	name      string
	options   Options
	view      *View
	views     []*View // all that were made since the file was read, for other sizes
	err       error
	resizeErr error          // building a new size can read forms changed since load
	ctx       widget.Context // while it is in a window

	every   time.Duration
	stop    func()
	changed atomic.Bool
	seen    string // state of the files when they were last read
}

// Open makes a screen from a file. [Screen.Err] tells whether it worked.
func Open(name string, o Options) *Screen {
	if o.Library == nil {
		o.Library = NewLibrary()
	}
	if o.Look == nil {
		o.Look = DefaultLook()
	}
	s := &Screen{BoxWidget: primitives.Stack(), name: name, options: o}
	s.SetSelf(s)
	_ = s.load() // Err has it
	return s
}

// View returns the widgets that are shown, or nil if the file has never
// worked. A reload replaces it, and so does a size of the screen for which the
// file has other values.
func (s *Screen) View() *View { return s.view }

// Widget returns the widget with an id, or nil.
func (s *Screen) Widget(id string) widget.Widget {
	if s.view == nil {
		return nil
	}
	return s.view.Widget(id)
}

// Err returns why the file could not be shown the last time it was read.
func (s *Screen) Err() error {
	if s.resizeErr != nil {
		return s.resizeErr
	}
	return s.err
}

// Name returns the name of the file.
func (s *Screen) Name() string { return s.name }

// Options returns what the screen was opened with.
func (s *Screen) Options() Options { return s.options }

// Reload reads the files again and replaces the widgets. Values of the
// program stay as they are, and so does the keyboard focus if the widget
// that has it still exists and has an id. Use it from the goroutine of the
// user interface.
func (s *Screen) Reload() error { return s.load() }

// SetData replaces the values, actions and texts, such as after a change of
// the language, and reloads.
func (s *Screen) SetData(d Data) error {
	s.options.Data = d
	return s.Reload()
}

// SetLook changes the look and reloads.
func (s *Screen) SetLook(l *Look) error {
	s.options.Look = l
	return s.Reload()
}

func (s *Screen) load() error {
	s.changed.Store(false)
	s.seen = s.stamp()
	v, err := Load(s.name, s.options)
	s.err, s.resizeErr = err, nil
	switch {
	case err == nil:
		s.views = []*View{v}
		s.show(v)
		s.seen = s.stamp() // now with the forms and pictures it uses
	case s.view == nil:
		// Nothing has worked yet, so say why instead of showing nothing.
		s.ClearChildren()
		s.AddChild(primitives.Sized(
			primitives.Text(err.Error()).FontSize(14).Color(widget.Hex(0xFF8A80)),
			primitives.Fill(), primitives.Hug()).Offset(16, 16))
	}
	if s.OnLoad != nil {
		s.OnLoad(err)
	}
	return err
}

// show replaces the widgets. The one with the same id gets the focus.
func (s *Screen) show(v *View) {
	focus := ""
	if s.ctx != nil && s.view != nil {
		for id, w := range s.view.ids {
			if s.ctx.IsFocused(w) {
				focus = id
			}
		}
	}
	s.view = v
	s.ClearChildren()
	s.AddChild(v.Root)
	if w := v.ids[focus]; w != nil {
		s.ctx.RequestFocus(w)
	}
}

// Layout shows what the file has for the size that the screen gets. The
// widgets for a size stay as they are while others are shown, so that what was
// typed or scrolled is still there when the size comes back.
func (s *Screen) Layout(ctx widget.Context, c geometry.Constraints) geometry.Size {
	if size := geometry.Sz(c.MaxWidth, c.MaxHeight); size.Width >= 1 && size.Height >= 1 {
		s.suit(ctx, size)
	}
	return s.BoxWidget.Layout(ctx, c)
}

func (s *Screen) suit(ctx widget.Context, size geometry.Size) {
	// What has no end, as in a scroll view, changes nothing.
	if size.Width >= geometry.Infinity {
		size.Width = cmp.Or(s.options.Size.Width, defaultSize.Width)
	}
	if size.Height >= geometry.Infinity {
		size.Height = cmp.Or(s.options.Size.Height, defaultSize.Height)
	}
	s.options.Size = size
	if s.view == nil || s.view.Suits(size) {
		return
	}
	i := slices.IndexFunc(s.views, func(v *View) bool { return v.Suits(size) })
	if i < 0 {
		v, err := build(s.name, s.view.File, s.options)
		if err != nil {
			// A form may have changed since the last successful load.
			s.resizeErr = err
			s.notifyLoad(err)
			return
		}
		i, s.views = len(s.views), append(s.views, v)
	} else {
		refill(ctx, s.views[i].Root)
	}
	s.resizeErr = nil
	s.show(s.views[i])
	s.notifyLoad(s.err)
}

func (s *Screen) notifyLoad(err error) {
	if s.OnLoad != nil {
		s.OnLoad(err)
	}
}

// Watch reloads the screen soon after its file, or a form or picture it
// uses, is saved. It looks at the files as often as given while the screen
// is in a window, and 0 turns it off. Use it while developing. Files that
// are part of the program have no times, and never change.
func (s *Screen) Watch(every time.Duration) *Screen {
	s.unwatch()
	s.every = every
	s.watch()
	return s
}

func (s *Screen) watch() {
	if s.ctx == nil {
		return
	}
	sched := s.ctx.Scheduler()
	if s.every <= 0 || s.stop != nil || sched == nil || s.options.Files == nil {
		return
	}
	s.stop = watch(s.options.Files, s.name, s.files(), s.seen, s.every, func() {
		// The frame that this causes reloads, in TickAnimation.
		s.changed.Store(true)
		sched.MarkDirty(s)
	})
}

// WatchFiles calls changed once, from another goroutine, when the screen
// file, another one in its folder or one of the others is different from
// now. It looks at them as often as given until stop is called.
func WatchFiles(files fs.FS, name string, others []string, every time.Duration, changed func()) (stop func()) {
	return watch(files, name, others, stamp(files, name, others), every, changed)
}

func watch(files fs.FS, name string, others []string, seen string, every time.Duration, changed func()) (stop func()) {
	done := make(chan struct{})
	go func() {
		tick := time.NewTicker(every)
		defer tick.Stop()
		for {
			select {
			case <-done:
				return
			case <-tick.C:
			}
			if stamp(files, name, others) != seen {
				changed()
				return
			}
		}
	}()
	return sync.OnceFunc(func() { close(done) })
}

func (s *Screen) unwatch() {
	if s.stop != nil {
		s.stop()
		s.stop = nil
	}
}

// Mount starts watching the files.
func (s *Screen) Mount(ctx widget.Context) {
	s.BoxWidget.Mount(ctx)
	s.ctx = ctx
	s.watch()
}

// Unmount stops watching the files.
func (s *Screen) Unmount() {
	s.unwatch()
	s.ctx = nil
	s.BoxWidget.Unmount()
}

// TickAnimation reloads after a change, before the frame is laid out.
func (s *Screen) TickAnimation(widget.Context) {
	if s.changed.Load() {
		s.unwatch()
		_ = s.load() // Err has it
		s.watch()
	}
}

// files returns the forms and pictures of the last view that worked.
func (s *Screen) files() []string {
	if s.view == nil {
		return nil
	}
	return s.view.files
}

func (s *Screen) stamp() string { return stamp(s.options.Files, s.name, s.files()) }

// stamp sums up the screen files next to name, and the other files.
func stamp(files fs.FS, name string, others []string) string {
	if files == nil {
		return ""
	}
	names, _ := fs.Glob(files, path.Join(path.Dir(name), "*"+Ext))
	names = append(names, others...)
	slices.Sort(names)
	var b strings.Builder
	for _, n := range slices.Compact(names) {
		b.WriteString(n)
		if info, err := fs.Stat(files, n); err == nil {
			b.WriteString(" " + strconv.FormatInt(info.ModTime().UnixNano(), 36) + " " + strconv.FormatInt(info.Size(), 36))
		} else if !errors.Is(err, fs.ErrNotExist) {
			b.WriteString(" " + err.Error())
		}
		b.WriteByte('\n')
	}
	return b.String()
}

var (
	_ widget.Lifecycle       = (*Screen)(nil)
	_ widget.AnimationTicker = (*Screen)(nil)
)
