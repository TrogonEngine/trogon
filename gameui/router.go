package gameui

import (
	"fmt"
	"iter"
	"time"
)

// Layer configures a screen the router can stack, such as a HUD, a pause
// menu or an options page.
//
// A modal layer takes every new press and pauses gameplay while it is on
// the stack. A non-modal layer such as a HUD passes input to the game,
// except Pause, which opens [Options.Pause].
type Layer struct {
	Name string
	// Default is focused when the layer opens. Without it, or when it is
	// disabled, focus starts at the first enabled control.
	Default ID
	Modal   bool
	// Remember reopens the layer on the control focused when it closed.
	Remember bool
	// Open and Close are the transition lengths. Zero is instant.
	Open, Close time.Duration
}

// Options configures a [Router].
type Options struct {
	// Pause names the layer that Pause opens over gameplay. Empty passes
	// Pause through to the game.
	Pause string
	// Glide is how long the focus highlight takes to move between controls.
	// Zero or negative is instant.
	Glide time.Duration
	// ReducedMotion makes every transition and glide instant.
	ReducedMotion bool
}

// Result tells the host whether the game may see an input. Event.Action
// is set when the input activated a control.
type Result struct {
	Consumed bool
	Event    Event
}

// View is the drawable state of one stacked layer.
type View struct {
	Name  string
	Frame *Frame
	// Open goes from 0 (hidden) to 1 (fully shown) and back while closing.
	Open    float64
	Closing bool
	Focus   ID
	// Highlight is the focus highlight, gliding between the previous and
	// the current focused control. It is empty without focus.
	Highlight Rect
}

type owner uint8

const (
	byGame owner = iota + 1
	byUI
)

type layerDef struct {
	Layer
	frame *Frame
	last  ID
}

type entry struct {
	def         *layerDef
	open        float64
	closing     bool
	focus, prev ID
	glide       float64
}

func (e *entry) moving() bool { return e.closing || e.open < 1 }

// Router stacks screens, sends keyboard and gamepad input to the top one
// and tells the host which inputs belong to gameplay.
//
// Every release and repeat goes to whoever took the matching press. A
// press the UI consumed, such as the Confirm that resumes the game, stays
// with the UI until released, so the game never sees its repeats or its
// release. A control the game was holding when a menu opened still gets
// its release passed through, so the game sees balanced pairs.
//
// Time only moves in [Router.Advance], so the same inputs and steps
// always produce the same views.
type Router struct {
	opts  Options
	defs  map[string]*layerDef
	stack []*entry
	held  map[Control]owner
}

// NewRouter returns an empty router; gameplay gets all input until a layer
// is pushed.
func NewRouter(opts Options) *Router {
	return &Router{opts: opts, defs: map[string]*layerDef{}, held: map[Control]owner{}}
}

// Define registers a layer with its current frame. A layer on the stack
// cannot be redefined.
func (r *Router) Define(l Layer, f *Frame) error {
	if l.Name == "" || f == nil || l.Open < 0 || l.Close < 0 {
		return fmt.Errorf("layer %q: missing name or frame, or negative duration", l.Name)
	}
	if r.find(l.Name) != nil {
		return fmt.Errorf("layer %q is on the stack", l.Name)
	}
	r.defs[l.Name] = &layerDef{Layer: l, frame: f}
	return nil
}

// SetFrame replaces a layer's frame after a relayout or recompile. Focus
// stays on the same ID while it is enabled. Otherwise it moves to the
// nearest surviving control after it in the old order, then before it,
// then to the default or first control.
func (r *Router) SetFrame(name string, f *Frame) error {
	d, ok := r.defs[name]
	if !ok || f == nil {
		return fmt.Errorf("layer %q: unknown or missing frame", name)
	}
	old := d.frame
	d.frame = f
	if e := r.find(name); e != nil {
		e.focus = d.reconcile(old, e.focus)
	}
	return nil
}

func (d *layerDef) reconcile(old *Frame, id ID) ID {
	usable := func(id ID) bool {
		item, ok := d.frame.Lookup(id)
		return ok && item.interactive()
	}
	if usable(id) {
		return id
	}
	if i, ok := old.screen.index[id]; ok {
		for j := i + 1; j < len(old.items); j++ {
			if usable(old.items[j].ID) {
				return old.items[j].ID
			}
		}
		for j := i - 1; j >= 0; j-- {
			if usable(old.items[j].ID) {
				return old.items[j].ID
			}
		}
	}
	if usable(d.Default) {
		return d.Default
	}
	return d.frame.Focus("", false)
}

func (r *Router) find(name string) *entry {
	for _, e := range r.stack {
		if e.def.Name == name {
			return e
		}
	}
	return nil
}

func (r *Router) duration(d time.Duration) time.Duration {
	if r.opts.ReducedMotion || d < 0 {
		return 0
	}
	return d
}

// Push opens a defined layer on top and focuses its default control, or
// its last control if it remembers one.
func (r *Router) Push(name string) error {
	d, ok := r.defs[name]
	if !ok {
		return fmt.Errorf("unknown layer %q", name)
	}
	if r.find(name) != nil {
		return fmt.Errorf("layer %q is already on the stack", name)
	}
	e := &entry{def: d, glide: 1}
	if d.Remember && d.last != "" {
		e.focus = d.reconcile(d.frame, d.last)
	} else if item, ok := d.frame.Lookup(d.Default); ok && item.interactive() {
		e.focus = d.Default
	} else {
		e.focus = d.frame.Focus("", false)
	}
	if r.duration(d.Open) == 0 {
		e.open = 1
	}
	r.stack = append(r.stack, e)
	return nil
}

// target is the topmost layer that is not closing.
func (r *Router) target() *entry {
	for i := len(r.stack) - 1; i >= 0; i-- {
		if !r.stack[i].closing {
			return r.stack[i]
		}
	}
	return nil
}

func (r *Router) close(e *entry) {
	e.closing = true
	e.def.last = e.focus
	if r.duration(e.def.Close) == 0 {
		r.remove(e)
	}
}

func (r *Router) remove(e *entry) {
	for i, s := range r.stack {
		if s == e {
			r.stack = append(r.stack[:i], r.stack[i+1:]...)
			return
		}
	}
}

// Pop starts closing the top layer. The layer below gets input again with
// the focus it had. Pop reports false when nothing is open.
func (r *Router) Pop() bool {
	e := r.target()
	if e == nil {
		return false
	}
	r.close(e)
	return true
}

// Resume closes every modal layer, returning to gameplay once they finish
// closing.
func (r *Router) Resume() {
	for _, e := range append([]*entry(nil), r.stack...) {
		if e.def.Modal && !e.closing {
			r.close(e)
		}
	}
}

// Paused reports whether a modal layer is on the stack, including one
// still opening or closing.
func (r *Router) Paused() bool {
	for _, e := range r.stack {
		if e.def.Modal {
			return true
		}
	}
	return false
}

// blocked reports whether a modal transition is running. New presses are
// consumed and ignored until it ends.
func (r *Router) blocked() bool {
	for _, e := range r.stack {
		if e.def.Modal && e.moving() {
			return true
		}
	}
	return false
}

// Top names the layer receiving input, or "" during gameplay.
func (r *Router) Top() string {
	if e := r.target(); e != nil {
		return e.def.Name
	}
	return ""
}

// Focused returns the focused control of the top layer.
func (r *Router) Focused() ID {
	if e := r.target(); e != nil {
		return e.focus
	}
	return ""
}

// Held reports whether the game owns a control that is down. Games that
// poll held state should use it instead of raw device state.
func (r *Router) Held(c Control) bool { return r.held[c] == byGame }

// Advance moves every transition and glide forward by dt. A negative step
// counts as zero.
func (r *Router) Advance(dt time.Duration) {
	dt = max(dt, 0)
	step := func(p *float64, d time.Duration) {
		if d = r.duration(d); d == 0 {
			*p = 1
		} else {
			*p = min(1, *p+float64(dt)/float64(d))
		}
	}
	for _, e := range append([]*entry(nil), r.stack...) {
		step(&e.glide, r.opts.Glide)
		if !e.closing {
			step(&e.open, e.def.Open)
			continue
		}
		left := 1 - e.open
		step(&left, e.def.Close)
		if e.open = 1 - left; e.open <= 0 {
			e.open = 0
			r.remove(e)
		}
	}
}

// Layers yields stacked layers from bottom to top, including closing ones.
func (r *Router) Layers() iter.Seq[View] {
	return func(yield func(View) bool) {
		for _, e := range r.stack {
			v := View{Name: e.def.Name, Frame: e.def.frame, Open: e.open, Closing: e.closing, Focus: e.focus}
			if to, ok := e.def.frame.Lookup(e.focus); ok {
				v.Highlight = to.Bounds
				if from, ok := e.def.frame.Lookup(e.prev); ok && e.glide < 1 {
					v.Highlight = lerp(from.Bounds, to.Bounds, e.glide)
				}
			}
			if !yield(v) {
				return
			}
		}
	}
}

func lerp(a, b Rect, t float64) Rect {
	at := func(x, y float64) float64 { return x + (y-x)*t }
	return Rect{at(a.Left, b.Left), at(a.Top, b.Top), at(a.Right, b.Right), at(a.Bottom, b.Bottom)}
}

func (r *Router) move(e *entry, dir Button) {
	next := e.def.frame.Navigate(e.focus, dir)
	if next == e.focus {
		return
	}
	e.prev, e.focus, e.glide = e.focus, next, 0
	if r.duration(r.opts.Glide) == 0 {
		e.glide = 1
	}
}

// Handle routes one input edge. Inputs with Consumed false belong to the
// game. Passed-through releases can arrive while paused; apply them to
// held state so no control stays stuck. A release or repeat without a
// tracked press, and a repeat of a game control while paused, is consumed.
// A second press of a held control counts as a repeat.
func (r *Router) Handle(in Input) Result {
	c := in.Control
	o, down := r.held[c]
	switch in.Phase {
	case Release:
		delete(r.held, c)
		return Result{Consumed: !down || o != byGame}
	case Repeat:
		if !down {
			return Result{Consumed: true}
		}
		if o == byGame {
			return Result{Consumed: r.Paused()}
		}
		if e := r.target(); e != nil && e.def.Modal && !r.blocked() {
			if d := in.Buttons.direction(); d != 0 {
				r.move(e, d)
			}
		}
		return Result{Consumed: true}
	case Press:
		if down {
			in.Phase = Repeat
			return r.Handle(in)
		}
		res := r.press(in)
		r.held[c] = byGame
		if res.Consumed {
			r.held[c] = byUI
		}
		return res
	}
	return Result{Consumed: true}
}

func (r *Router) press(in Input) Result {
	if r.blocked() {
		return Result{Consumed: true}
	}
	e := r.target()
	if e == nil || !e.def.Modal {
		if r.Paused() {
			return Result{Consumed: true}
		}
		if in.Buttons&Pause != 0 && r.opts.Pause != "" && r.Push(r.opts.Pause) == nil {
			return Result{Consumed: true}
		}
		return Result{}
	}
	switch b := in.Buttons; {
	case b.direction() != 0:
		r.move(e, b.direction())
	case b&Confirm != 0:
		ev, _ := e.def.frame.Activate(e.focus)
		return Result{Consumed: true, Event: ev}
	case b&Cancel != 0:
		r.close(e)
	case b&Pause != 0:
		r.Resume()
	}
	return Result{Consumed: true}
}
