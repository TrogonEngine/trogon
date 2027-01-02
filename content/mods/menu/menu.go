// Package menu adds an optional F1 mod manager to windowed Trogon games.
// It previews the next launch without changing the current simulation.
package menu

import (
	"context"
	"errors"
	"image"
	"log/slog"
	"slices"

	"github.com/trogonengine/trogon/content/mods/manager"
	"github.com/trogonengine/trogon/foundation/core"
	"github.com/trogonengine/trogon/foundation/core/contracts/platform"
)

// Surface is the panel subset of the Trogon window plugin.
type Surface interface {
	DrawPanel(*image.RGBA) error
	PanelPoint(*image.RGBA, float32, float32) (float32, float32)
}

// Menu is a plugin. Set Visible before startup to open directly in the menu.
type Menu struct {
	core.BasePlugin
	Visible       bool
	win           Surface
	options       manager.Options
	items         []manager.Info
	selected, top int
	wheel         float32 // part of a row that a fine wheel has turned
	message       string
	failed        bool
	fonts         faces
	panel         *image.RGBA
	hover         platform.Key
	queued        []input
	waiting       []core.InputEvent
	early         early
	held          [9]bool // by place in keys
	x, y          float32 // of the pointer
	tasks         *core.TaskGroup
	done          chan result
	loading       bool // until the result is taken
}

// result is what a look at the mods has found.
type result struct {
	items  []manager.Info
	keep   string // the file to select
	change bool   // of the preferences, before the look
	saved  bool   // the change, if there was one
	err    error
}

type input struct {
	key   platform.Key
	x, y  float32
	click bool
}

// keys are the ones the menu uses. Key 0 stands for the mouse button.
func keys() [9]platform.Key {
	return [...]platform.Key{0, platform.KeyF1, platform.KeyEscape, platform.KeyUp, platform.KeyDown, platform.KeyEnter, platform.KeyPageUp, platform.KeyPageDown, platform.KeyR}
}

// early is what the menu has read of the events that wait for the next tick,
// which has them again. Presses and releases stay as they are there, but the
// turns of the wheel add up in one event.
type early struct {
	buttons int
	scroll  float32
}

// New accepts the same directory and script API as the asset plugin.
func New(win Surface, o manager.Options) *Menu {
	return &Menu{win: win, options: o, done: make(chan result, 1), tasks: core.NewTaskGroup(context.Background(), "modmenu", nil)}
}
func (*Menu) ID() string { return "modmenu" }

func (m *Menu) Build(app *core.App) error {
	// Capture edges even when several simulation ticks share a frame. Keep
	// filesystem operations entirely in the presentation stage.
	if err := app.AddSystem(core.FixedUpdate, core.System{
		Name: "modmenu.input", ReadsRes: core.Types(core.T[*core.InputSnapshot]()),
		Run: func(ctx *core.SystemCtx) {
			m.read(ctx.MustResource[*core.InputSnapshot]().Events())
			m.early = early{}
		},
	}); err != nil {
		return err
	}
	if err := app.AddSystem(core.Update, core.System{Name: "modmenu.update", Run: func(*core.SystemCtx) {
		select {
		case r := <-m.done:
			m.show(r)
		default:
		}
		// No tick takes the input while the clock is paused.
		m.waiting = app.Input().AppendPending(m.waiting[:0])
		m.early = m.read(m.waiting)
		if m.Visible && !m.loading {
			m.queued = append(m.queued, input{x: m.x, y: m.y})
		}
		taken := 0
		for _, in := range m.queued {
			if m.loading && m.Visible && in.key != platform.KeyF1 && in.key != platform.KeyEscape {
				break // it is for the list that comes
			}
			taken++
			if in.key != 0 {
				m.key(in.key)
				continue
			}
			if m.Visible && m.panel == nil && in.click {
				// An input before this one in the frame changed the list, such
				// as a turn of the wheel. The click must not be lost.
				m.panel = m.paint()
			}
			if m.Visible && m.panel != nil {
				x, y := m.win.PanelPoint(m.panel, in.x, in.y)
				m.pointer(image.Pt(int(x), int(y)), in.click)
			}
		}
		m.queued = slices.Delete(m.queued, 0, taken)
		if m.Visible && m.panel == nil {
			m.panel = m.paint()
		}
	}}); err != nil {
		return err
	}
	return app.AddSystem(core.Render, core.System{Name: "modmenu.draw", After: []string{"render.draw"}, Run: func(*core.SystemCtx) {
		if m.Visible {
			if err := m.win.DrawPanel(m.panel); err != nil {
				slog.Warn("mod menu draw failed", "err", err)
				m.Visible = false
			}
		}
	}})
}

// read queues what is new in events, which start with those of m.early, and
// returns what they hold.
func (m *Menu) read(events []core.InputEvent) (all early) {
	for _, ev := range events {
		if ev.Kind == core.InputScroll {
			all.scroll += ev.Y
		}
	}
	if d := all.scroll - m.early.scroll; m.Visible && d != 0 && all.scroll != 0 {
		for m.wheel += min(max(d, -20), 20); m.wheel >= 1; m.wheel-- {
			m.queued = append(m.queued, input{key: platform.KeyUp})
		}
		for ; m.wheel <= -1; m.wheel++ {
			m.queued = append(m.queued, input{key: platform.KeyDown})
		}
	}
	for _, ev := range events {
		switch ev.Kind {
		case core.InputPointer:
			m.x, m.y = ev.X, ev.Y
		case core.InputPress, core.InputRelease, core.InputFocus, core.InputReset:
			if all.buttons++; all.buttons > m.early.buttons {
				m.button(ev)
			}
		}
	}
	return all
}

func (m *Menu) button(ev core.InputEvent) {
	if ev.Kind == core.InputReset || ev.Kind == core.InputFocus {
		if ev.Kind == core.InputReset || ev.X == 0 {
			clear(m.held[:])
		}
		return
	}
	keys, i := keys(), 0
	if ev.Device == core.DeviceKeyboard {
		i = slices.Index(keys[1:], ev.Code) + 1
	}
	if i == 0 && (ev.Device != core.DeviceMouse || ev.Code != platform.MouseLeft) {
		return
	}
	down := ev.Kind == core.InputPress
	if down && !m.held[i] { // and not the repeat of a key that is held
		m.queued = append(m.queued, input{key: keys[i], x: m.x, y: m.y, click: i == 0})
	}
	m.held[i] = down
}

func (m *Menu) Init(*core.App) error {
	if err := m.fonts.open(); err != nil {
		return err
	}
	if m.Visible {
		m.load(nil, "")
		m.settle()
	}
	return nil
}

func (m *Menu) Shutdown(*core.App) error {
	m.settle() // a change must reach the disk
	m.fonts.close()
	return nil
}

// load looks at the mods beside the frames, as many mods take a while. The
// change of the preferences, if any, comes first. The list before stays until
// the new one is there.
func (m *Menu) load(change func() error, keep string) {
	m.loading = true
	m.panel = nil
	m.failed = false
	m.message = "Reading the mods."
	o := m.options
	if err := m.tasks.Go("load", func(context.Context) error {
		r := result{keep: keep, change: change != nil, err: errors.New("reading the mods panicked")}
		defer func() { m.done <- r }()
		if change != nil {
			if r.err = change(); r.err != nil {
				return nil // the menu shows it
			}
			r.saved = true
		}
		next, err := manager.Open(o)
		if r.err = err; err == nil {
			r.items, r.err = next.List(), next.Close()
		}
		return nil
	}); err != nil {
		m.done <- result{err: err}
	}
}

// settle waits for the look under way, if any.
func (m *Menu) settle() {
	if m.loading {
		m.show(<-m.done)
	}
}

func (m *Menu) show(r result) {
	m.loading = false
	m.panel = nil
	m.message = ""
	if !r.change || r.saved {
		m.items = r.items
		m.selected = max(0, slices.IndexFunc(r.items, func(c manager.Info) bool { return c.File == r.keep }))
		m.scroll()
	}
	if r.err != nil {
		m.problem(r.err)
	} else if r.saved {
		m.message = "Saved. Restart the game to apply changes."
	}
}

func (m *Menu) problem(err error) {
	m.failed = true
	m.message = err.Error()
	m.panel = nil
}

const visibleRows = 6

func (m *Menu) scroll() {
	m.top = max(0, min(m.top, len(m.items)-visibleRows))
	if m.selected < m.top {
		m.top = m.selected
	}
	if m.selected >= m.top+visibleRows {
		m.top = m.selected - visibleRows + 1
	}
}

func (m *Menu) key(key platform.Key) {
	if key == platform.KeyF1 {
		m.Visible = !m.Visible
		if m.Visible && !m.loading {
			m.load(nil, "")
		}
		return
	}
	if !m.Visible {
		return
	}
	if key == platform.KeyEscape {
		m.Visible = false
		return
	}
	if key == platform.KeyR {
		m.load(nil, "")
		return
	}
	if len(m.items) == 0 {
		return
	}
	c := m.items[m.selected]
	var change func() error
	switch key {
	case platform.KeyUp, platform.KeyDown:
		step := 1
		if key == platform.KeyUp {
			step = -1
		}
		m.selected = max(0, min(m.selected+step, len(m.items)-1))
		m.scroll()
		m.panel = nil
		return
	case platform.KeyEnter:
		if c.ID == "" {
			return
		}
		change = func() error { return m.options.SetEnabled(c.ID, c.Disabled) }
	case platform.KeyPageUp, platform.KeyPageDown:
		if c.ID == "" {
			return
		}
		step := 1
		if key == platform.KeyPageUp {
			step = -1
		}
		other := m.selected + step
		if other < 0 || other >= len(m.items) {
			return
		}
		ids := make([]string, 0, len(m.items))
		for _, item := range m.items {
			if item.ID == "" || slices.Contains(ids, item.ID) {
				m.message = "Resolve invalid or duplicate IDs before reordering."
				m.failed = true
				m.panel = nil
				return
			}
			ids = append(ids, item.ID)
		}
		ids[other], ids[m.selected] = ids[m.selected], ids[other]
		change = func() error { return m.options.SetOrder(ids) }
	default:
		return
	}
	m.load(change, c.File)
}

func (m *Menu) pointer(pt image.Point, click bool) {
	var hit platform.Key
	for _, btn := range m.buttons() {
		if btn.enabled && pt.In(btn.box) {
			hit = btn.key
		}
	}
	if hit != m.hover {
		m.hover = hit
		m.panel = nil
	}
	if !click {
		return
	}
	if hit != 0 {
		m.key(hit)
		return
	}
	for i := 0; i < visibleRows && i+m.top < len(m.items); i++ {
		if pt.In(row(i)) {
			m.selected = m.top + i
			m.panel = nil
			return
		}
	}
}
