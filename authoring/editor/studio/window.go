package studio

import (
	"errors"
	"fmt"
	"image"
	"reflect"
	"strings"
	"sync/atomic"

	"github.com/trogonengine/trogon/authoring/editor/workspace/document"
	"github.com/trogonengine/trogon/foundation/core"
	"github.com/trogonengine/trogon/foundation/core/contracts/platform"
	theme "github.com/trogonengine/trogon/presentation/ui/style/studio"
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
	page    int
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
	case platform.KeyPageUp:
		e.pagePending(-1)
	case platform.KeyPageDown:
		e.pagePending(1)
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

type pendingFile struct {
	name     string
	changes  int
	settings bool
}

func (e *studio) pendingList() []pendingFile {
	var files []pendingFile
	if d := e.previewDoc; d != nil && d.dirty {
		files = append(files, pendingFile{name: d.name})
	}
	if u := e.surfaceEditor; u != nil && u.doc.Dirty() {
		files = append(files, pendingFile{name: u.doc.Path()})
	}
	for _, s := range e.open {
		if s.Document.Dirty() {
			files = append(files, pendingFile{name: s.Path, changes: s.Document.Changes()})
		}
	}
	if s := e.design.s; s != nil {
		if s.Edited() && s.Text() != s.SavedText() {
			files = append(files, pendingFile{name: s.Path(), changes: s.JournalDocument().Changes()})
		}
		if look, dirty := s.LookDraft(); dirty {
			files = append(files, pendingFile{name: look.Name})
		}
	}
	if c := e.char.ed; c != nil && c.Dirty() {
		files = append(files, pendingFile{name: c.Path(), changes: c.JournalDocument().Changes()})
	}
	if e.projectChanged() {
		files = append(files, pendingFile{name: "Project settings", settings: true})
	}
	return files
}

func (e *studio) pendingFiles() string {
	var names []string
	for _, f := range e.pendingList() {
		name := f.name
		if f.changes > 0 {
			name += " (" + plural(f.changes, "change") + ")"
		}
		names = append(names, name)
	}
	return strings.Join(names, "   ·   ")
}

const pendingPageSize = 6

func (e *studio) pagePending(delta int) {
	last := max(0, len(e.pendingList())-1) / pendingPageSize
	e.closing.page = min(last, max(0, e.closing.page+delta))
	e.painted = image.Point{}
}

func (p painter) pendingRow(r image.Rectangle, f pendingFile) {
	x, mid := r.Min.X, (r.Min.Y+r.Max.Y)/2
	icon, name := "scene-file", f.name
	if f.settings {
		icon, name = "settings", p.say(name)
	}
	p.icon(icon, x+20, mid, 16, theme.Soft)
	count := "Unsaved edits"
	if f.changes > 0 {
		count = plural(f.changes, "change")
	}
	right := p.sceneStatus(r, r.Max.X-14, count, theme.Warn)
	p.folderPath(image.Rect(x+38, r.Min.Y, right, r.Max.Y), name)
}

func (e *studio) paintClose(p painter) {
	p.fill(image.Rectangle{Max: p.size}, theme.Edge)
	e.paintWindowControls(p, topH)
	files := e.pendingList()
	last := max(0, len(files)-1) / pendingPageSize
	e.closing.page = min(last, e.closing.page)
	from := e.closing.page * pendingPageSize
	to := min(len(files), from+pendingPageSize)
	const width, pitch = 620, 40
	height := 186 + pitch*min(pendingPageSize, len(files))
	if e.closing.failure != "" {
		height += 76
	}
	x, y := (p.size.X-width)/2, (p.size.Y-height)/2
	left, right, bottom := x+24, x+width-24, y+height-20
	p.box(image.Rect(x, y, x+width, y+height), 12, theme.Rail, theme.Bevel)
	p.icon("trogon-logo", left+13, y+36, 26, 0)
	p.text(image.Rect(left+38, y+18, right, y+54), "Save changes before closing Studio?", theme.Title, theme.Bright, true)
	p.text(image.Rect(left, y+54, right-164, y+86), "Unsaved edits", theme.Small, theme.Soft, true)
	if last > 0 {
		p.put(image.Rect(left, y+54, right-88, y+86), fmt.Sprintf("%d–%d / %d", from+1, to, len(files)), theme.Small, theme.Soft, false, alignRight)
		p.button(image.Rect(right-76, y+54, right-42, y+84), action{label: "‹", off: from == 0}, button{field: "close/prev", do: func() { e.pagePending(-1) }})
		p.button(image.Rect(right-34, y+54, right, y+84), action{label: "›", off: to == len(files)}, button{field: "close/next", do: func() { e.pagePending(1) }})
	}
	top := y + 92
	p.box(image.Rect(left, top, right, top+(to-from)*pitch), 6, theme.Coal, theme.Seam)
	for i, f := range files[from:to] {
		if i > 0 {
			p.hline(left+12, right-12, top, theme.Seam)
		}
		p.pendingRow(image.Rect(left, top, right, top+pitch), f)
		top += pitch
	}
	p.text(image.Rect(left, top+4, right, top+32), "Discard closes Studio without saving your remaining changes.", theme.Small, theme.Quiet, false)
	if msg := e.closing.failure; msg != "" {
		p.paragraph(left, right, top+36, "Studio stayed open. "+msg, theme.Danger, 4)
	}
	discard := action{icon: "close", label: "Discard", tint: theme.Danger}
	cancel := action{label: "Cancel", key: "Esc"}
	save := action{icon: "save", label: "Save and close", primary: true}
	saveAt := right - p.actionWidth(save)
	p.button(image.Rect(left, bottom-36, left+p.actionWidth(discard), bottom), discard, button{field: "close/discard", do: func() { e.confirmClose(true) }})
	p.button(image.Rect(saveAt-10-p.actionWidth(cancel), bottom-36, saveAt-10, bottom), cancel, button{field: "close/cancel", do: e.cancelClose})
	p.button(image.Rect(saveAt, bottom-36, right, bottom), save, button{field: "close/save", do: func() { e.confirmClose(false) }})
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
