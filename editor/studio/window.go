package studio

import (
	"errors"
	"image"
	"reflect"
	"strings"
	"sync/atomic"

	"github.com/trogonengine/trogon/core"
	"github.com/trogonengine/trogon/core/contracts/platform"
	"github.com/trogonengine/trogon/editor/document"
	theme "github.com/trogonengine/ui/style/studio"
)

type windowState struct {
	requested    uint32
	closing      *closePrompt
	quitApproved bool
	maximized    bool
	sizeSet      [2]int // the size in the settings when the window opened
}

type closePrompt struct {
	failure string
}

// The native callback can run on the window thread. Veto the immediate
// shutdown and decide at the safe point after all queued edits have run.
func (w *windowState) deferClose() bool {
	atomic.StoreUint32(&w.requested, 1)
	return false
}

func (w *windowState) closePending() bool { return atomic.LoadUint32(&w.requested) != 0 }

func (e *studio) projectChanged() bool {
	d := e.draft
	return d != nil && d.file != nil && !reflect.DeepEqual(d.values, d.file.Values)
}

func (e *studio) lookChanged() bool {
	if e.design.s == nil {
		return false
	}
	_, dirty := e.design.s.LookDraft()
	return dirty
}

func (e *studio) finishClose() bool {
	if atomic.SwapUint32(&e.requested, 0) == 0 || e.closing != nil || e.quitApproved {
		return e.quitApproved
	}
	e.waitSave()
	if e.drag != nil {
		e.drag = nil
		e.refresh(e.current().id)
		e.redraw()
	}
	if e.design.button {
		e.designEvent(core.InputEvent{Kind: core.InputReset}, e.mouse)
	}
	if !e.unsaved() && !e.projectChanged() && !e.lookChanged() {
		e.quitApproved = true
		return true
	}
	e.dropModifiers() // the question takes their release
	e.design.held = 0
	e.closing = &closePrompt{}
	e.buttons, e.painted = e.buttons[:0], image.Point{}
	return false
}

func (e *studio) closeInput(ev core.InputEvent, x, y float32) {
	if e.closing == nil || e.quitApproved {
		return
	}
	switch {
	case ev.Kind == core.InputPointer:
		if pt, _, ok := e.logicalAt(x, y); ok {
			e.hover(pt)
		}
	case ev.Kind == core.InputPress && ev.Device == core.DeviceMouse && ev.Code == platform.MouseLeft:
		e.click(x, y, false)
	case ev.Kind == core.InputPress && ev.Device == core.DeviceKeyboard:
		e.closeKey(ev.Code)
	}
}

func (e *studio) closeKey(key platform.Key) {
	if e.closing == nil || e.quitApproved {
		return
	}
	switch key {
	case platform.KeyEscape:
		e.cancelClose()
	case platform.KeyEnter, platform.KeyNumpadEnter:
		e.confirmClose(false)
	}
}

func (e *studio) cancelClose() {
	e.next = ""
	e.closing, e.buttons, e.painted = nil, e.buttons[:0], image.Point{}
}

func (e *studio) confirmClose(discard bool) {
	if e.closing == nil || e.quitApproved {
		return
	}
	var err error
	if discard {
		err = e.discardOnClose()
	} else {
		err = e.saveOnClose()
	}
	if err != nil {
		e.closing.failure = err.Error()
		e.painted = image.Point{}
		return
	}
	e.quitApproved = true
}

func (e *studio) discardOnClose() error {
	e.waitSave()
	docs := e.docs()
	if s := e.design.s; s != nil {
		if err := s.Record(); err != nil {
			return err
		}
		docs = append(docs, s.JournalDocument())
	}
	if c := e.char.ed; c != nil {
		docs = append(docs, c.JournalDocument())
	}
	return document.DiscardChanges(docs...)
}

func (e *studio) saveOnClose() error {
	if d := e.previewDoc; d != nil && d.dirty {
		if err := d.save(e.root); err != nil {
			return err
		}
	}
	if e.surfaceEditor != nil {
		if err := e.surfaceEditor.doc.Save(); err != nil {
			return err
		}
	}
	if e.projectChanged() {
		d := e.draft
		if d.mode == "import" {
			return errors.New("finish reviewing the import in Project settings before saving")
		}
		picker := d.picker
		d.picker = nil
		e.applyProject()
		if e.draft != nil {
			d.picker = picker
			return errors.New(d.message)
		}
	}
	if e.lookChanged() {
		if err := e.design.s.WriteLook(); err != nil {
			return err
		}
	}
	// The guarded save path skips unused templates and never acknowledges
	// an external screen change just because the user tried closing twice.
	return e.saveAll(true)
}

// changeCount says how much of d would be lost, such as " (3 changes)".
func changeCount(d *document.Document) string {
	if n := d.Changes(); n > 0 {
		return " (" + plural(n, "change") + ")"
	}
	return ""
}

func (e *studio) pendingFiles() string {
	var files []string
	if d := e.previewDoc; d != nil && d.dirty {
		files = append(files, d.name)
	}
	if u := e.surfaceEditor; u != nil && u.doc.Dirty() {
		files = append(files, u.doc.Path())
	}
	for _, s := range e.open {
		if s.Document.Dirty() {
			files = append(files, s.Path+changeCount(s.Document))
		}
	}
	if s := e.design.s; s != nil {
		if s.Edited() && s.Text() != s.SavedText() {
			files = append(files, s.Path()+changeCount(s.JournalDocument()))
		}
		if look, dirty := s.LookDraft(); dirty {
			files = append(files, look.Name)
		}
	}
	if c := e.char.ed; c != nil && c.Dirty() {
		files = append(files, c.Path()+changeCount(c.JournalDocument()))
	}
	if e.projectChanged() {
		files = append(files, "Project settings")
	}
	return strings.Join(files, "   ·   ")
}

func (e *studio) paintClose(p painter) {
	p.fill(image.Rectangle{Max: p.size}, theme.Edge)
	e.paintWindowControls(p, topH)
	width, height := 544, 229
	if e.closing.failure != "" {
		height += 76
	}
	x, y := (p.size.X-width)/2, (p.size.Y-height)/2
	left, right, bottom := x+26, x+width-26, y+height-24
	p.box(image.Rect(x, y, x+width, y+height), 12, theme.Rail, theme.Bevel)
	p.icon("trogon-logo", left+13, y+38, 26, 0)
	p.text(image.Rect(left+38, y+20, right, y+56), "Save changes before closing Studio?", theme.Title, theme.Bright, true)
	p.paragraph(left, right, y+68, e.pendingFiles(), theme.Soft, 3)
	p.text(image.Rect(left, y+121, right, y+147), "Discard closes Studio without saving your remaining changes.", theme.Small, theme.Quiet, false)
	if msg := e.closing.failure; msg != "" {
		p.paragraph(left, right, y+155, "Studio stayed open. "+msg, theme.Danger, 4)
	}
	p.hline(left, right, bottom-54, theme.Seam)
	p.button(image.Rect(left, bottom-36, left+96, bottom), action{icon: "close", label: "Discard", tint: theme.Danger}, button{field: "close/discard", do: func() { e.confirmClose(true) }})
	p.button(image.Rect(right-264, bottom-36, right-160, bottom), action{label: "Cancel", key: "Esc"}, button{field: "close/cancel", do: e.cancelClose})
	p.button(image.Rect(right-148, bottom-36, right, bottom), action{icon: "save", label: "Save and close", primary: true}, button{field: "close/save", do: func() { e.confirmClose(false) }})
}

// paintWindowControls returns the right edge available for editor commands.
// Settings can leave as little as 26 logical points above the panel.
func (e *studio) paintWindowControls(p painter, height int) int {
	mid, half := height/2, min(17, height/2-1)
	start := p.size.X - 122
	zoom := "maximize"
	e.maximized = e.win != nil && e.win.IsMaximized()
	if e.maximized {
		zoom = "restore"
	}
	for i, name := range []string{"minimize", zoom, "close"} {
		cx := start + i*38 + 18
		r := image.Rect(cx-18, mid-half, cx+18, mid+half)
		fg := uint32(theme.Soft)
		if p.over(r) {
			bg := uint32(theme.Raised)
			if name == "close" {
				bg = 0xb83239
			}
			p.box(r, 5, bg, bg)
			fg = theme.Bright
		}
		switch name {
		case "minimize":
			p.hline(cx-6, cx+6, mid+3, fg)
		case "maximize":
			outline(p.fill, image.Rect(cx-6, mid-6, cx+6, mid+6), fg, 1)
		case "restore":
			p.hline(cx-3, cx+6, mid-6, fg)
			p.vline(cx+5, mid-6, mid+3, fg)
			outline(p.fill, image.Rect(cx-6, mid-3, cx+4, mid+7), fg, 1)
		case "close":
			p.icon("close", cx, mid, 16, fg)
		}
		p.register(r, button{name: humanize(name) + " window", field: "window/" + name, do: func() {
			if name == "close" {
				e.deferClose()
			} else if e.win != nil {
				if name == "minimize" {
					e.win.Minimize()
				} else {
					e.win.ToggleMaximize()
				}
			}
		}})
	}
	if e.closing == nil && !e.panelOpen {
		p.vline(start-8, mid-11, mid+11, theme.Bevel)
	}
	return start - 22
}
