package studio

import (
	"errors"
	"fmt"
	"image"
	"path"
	"slices"
	"strings"

	"github.com/trogonengine/trogon/authoring/editor/workspace/document"
	theme "github.com/trogonengine/trogon/presentation/ui/style/studio"
)

// historySteps is how many steps the undo history shows each way.
const historySteps = 100

func (e *studio) canShowHistory() error {
	if e.design.on {
		return errors.New("not in UI Design yet. Ctrl+Z still works there")
	}
	return e.canSwitchScene()
}

// historyDocs are the documents that the undo of the view in front walks.
func (e *studio) historyDocs() []*document.Document {
	if e.char.on {
		return []*document.Document{e.char.ed.JournalDocument()}
	}
	return e.docs()
}

// openHistory lists the undo steps beside the scene. A click goes to one.
func (e *studio) openHistory() {
	var undo, redo []document.Step
	var seen string
	s := &sheet{name: "history", title: "Undo history", side: true, rowHeight: 46, paintDetail: paintHistoryStep}
	read := func() {
		docs := e.historyDocs()
		key := ""
		for _, d := range docs {
			key += fmt.Sprintf("%p/%d ", d, d.Revision())
		}
		if key == seen {
			return
		}
		var err error
		if undo, redo, err = document.Steps(docs, historySteps); err != nil {
			s.problem = sentence(err)
			return // try again with the next paint
		}
		seen = key
	}
	jump := func(back, forward int) func() {
		return func() {
			s.problem = ""
			if err := e.travel(back, forward); err != nil {
				s.problem = sentence(err)
			}
			seen, s.placed, s.stale = "", false, true
		}
	}
	s.rows = func(string) []sheetRow {
		read()
		s.foot = []popupItem{
			{action{icon: "redo", label: "Redo", off: len(redo) == 0}, jump(0, 1)},
			{action{icon: "undo", label: "Undo", off: len(undo) == 0}, jump(1, 0)},
		}
		first := sheetRow{id: "start", icon: "flag", label: "Start", mark: len(undo) == 0, do: jump(len(undo), 0)}
		if len(undo) == historySteps {
			first = sheetRow{id: "start", icon: "flag", label: "Older steps", off: "undo to reach them"}
		}
		rows := []sheetRow{first}
		row := func(step document.Step, id int) sheetRow {
			r := sheetRow{id: fmt.Sprint(id), label: humanize(step.Label)}
			if r.label == "" {
				r.label = "Change"
			}
			if len(e.open) > 1 && !e.char.on {
				r.note = path.Base(strings.TrimPrefix(step.Document, "edit:"))
			}
			return r
		}
		for i, step := range slices.Backward(undo) {
			r := row(step, len(rows))
			r.icon, r.mark, r.do = "check", i == 0, jump(i, 0)
			rows = append(rows, r)
		}
		for i, step := range redo {
			r := row(step, len(rows))
			r.icon, r.dim, r.do = "redo", true, jump(0, i+1)
			rows = append(rows, r)
		}
		return rows
	}
	e.showSheet(s)
}

func paintHistoryStep(p painter, r image.Rectangle, it sheetRow, fg uint32) {
	x, mid := r.Min.X+8, (r.Min.Y+r.Max.Y)/2
	ink := uint32(theme.Soft)
	if it.dim {
		ink = theme.Quiet
	}
	if it.id != "start" {
		p.vline(x, r.Min.Y-1, mid-5, theme.Bevel)
	}
	if rows := p.e.sheet.all; it.id != rows[len(rows)-1].id {
		p.vline(x, mid+5, r.Max.Y+1, theme.Bevel)
	}
	right := r.Max.X
	if it.mark {
		p.box(image.Rect(x-5, mid-5, x+5, mid+5), 5, theme.Jade, theme.Jade)
		right = p.sceneStatus(r, right, "Current", theme.Jade)
	} else {
		p.box(image.Rect(x-4, mid-4, x+4, mid+4), 4, theme.Coal, ink)
	}
	title := image.Rect(x+18, r.Min.Y, right, r.Max.Y)
	if it.note != "" || it.off != "" {
		title.Max.Y = mid + 2
		note := image.Rect(x+18, mid+1, right, mid+19)
		if it.off != "" {
			p.text(note, sentence(errorText(it.off)), theme.Small, theme.Quiet, false)
		} else {
			p.own().text(note, it.note, theme.Small, theme.Quiet, false)
		}
	}
	p.text(title, it.label, theme.Body, fg, it.mark)
}

// travel undoes back steps and then redoes forward ones, as Ctrl+Z and
// Ctrl+Y would, and shows the result once.
func (e *studio) travel(back, forward int) error {
	var err error
	for i := 0; i < back+forward && err == nil; i++ {
		redo := i >= back
		switch {
		case e.char.on && redo:
			err = e.char.ed.Redo()
		case e.char.on:
			err = e.char.ed.Undo()
		default:
			_, err = e.navigate(redo)
		}
	}
	e.char.problem = ""
	e.refresh(e.current().id)
	switch {
	case back > 0:
		e.status = fmt.Sprintf("Undo    /    %s", plural(back, "step"))
	case forward > 0:
		e.status = fmt.Sprintf("Redo    /    %s", plural(forward, "step"))
	}
	e.painted = image.Point{}
	e.remember()
	e.redraw()
	return err
}

func plural(n int, what string) string {
	if n == 1 {
		return "1 " + what
	}
	return fmt.Sprintf("%d %ss", n, what)
}
