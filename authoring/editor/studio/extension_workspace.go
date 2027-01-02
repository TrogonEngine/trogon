package studio

import (
	"errors"
	"image"
	"slices"

	"github.com/trogonengine/trogon/authoring/editor/extension"
)

func (e *studio) canOpenWorkspace() error {
	if len(e.workspaces) == 0 {
		return errors.New("no workspace plugins are installed")
	}
	if e.scene == nil || e.conflict != nil {
		return errors.New("open a scene and resolve conflicts first")
	}
	return e.canSwitchScene()
}

func (e *studio) chooseWorkspace() {
	if err := e.canOpenWorkspace(); err != nil {
		e.fail(err)
		return
	}
	s := &sheet{name: "workspaces", title: "Extension workspaces"}
	var rows []sheetRow
	for _, w := range e.workspaces {
		rows = append(rows, sheetRow{label: w.Label, note: w.ID, do: func() {
			if err := e.openWorkspace(w); err != nil {
				s.problem = sentence(err)
			}
		}})
	}
	s.rows = func(string) []sheetRow { return rows }
	e.showSheet(s)
}

func (e *studio) releaseWorkspace() {
	p := e.activeWorkspace
	e.activeWorkspace = nil
	if p != nil && p.Close != nil {
		p.Close()
	}
}

func (e *studio) openWorkspace(w extension.Workspace) error {
	if err := e.canOpenWorkspace(); err != nil {
		return err
	}
	doc := e.scene.Document
	panel, err := w.Open(extension.Context{Document: doc, Selection: slices.Clone(e.selection())})
	if err != nil {
		return err
	}
	if panel == nil {
		return errors.New("workspace returned no panel")
	}
	e.releaseWorkspace()
	e.activeWorkspace = panel
	s := &sheet{name: "extension-workspace", title: w.Label, note: panel.Note, full: true, animate: panel.Tick}
	close := func() {
		e.releaseWorkspace()
		e.closeSheet()
		e.refresh(e.current().id)
		e.remember()
		e.redraw()
	}
	s.back = close
	s.foot = []popupItem{{action{label: "Close", key: "Esc"}, close}}
	update := func(err error) {
		s.problem = ""
		if err != nil {
			s.problem = sentence(err)
		}
		s.stale = true
		e.redraw()
	}
	if panel.Canvas != nil {
		s.chart = 240
		s.paintChart = func(p painter, b image.Rectangle) {
			s.canvas = b
			if img := panel.Canvas(b.Size()); img != nil && !img.Bounds().Empty() {
				if sz := p.px(b).Size(); sz != img.Rect.Size() {
					img = scaleImage(img, sz)
				}
				p.picture(b, img)
			}
		}
		if panel.Stroke != nil {
			s.stroke = func(pt image.Point, first bool) { update(panel.Stroke(pt.Sub(s.canvas.Min), first)) }
		}
	}
	s.rows = func(string) []sheetRow {
		if panel.Controls == nil {
			return nil
		}
		var rows []sheetRow
		for _, c := range panel.Controls() {
			r := sheetRow{label: c.Label, note: c.Value, off: c.Disabled, raw: true}
			switch {
			case c.Set != nil:
				r.do = func() {
					back := func() { e.showSheet(s) }
					e.showSheet(&sheet{name: "extension-field", title: w.Label, ask: c.Label, note: c.Hint, text: c.Value, done: "Apply", back: back, dismiss: back, enter: func(v string) error {
						if err := c.Set(v); err != nil {
							return err
						}
						update(nil)
						back()
						return nil
					}})
				}
			case c.Run != nil:
				r.do = func() { update(c.Run()) }
			default:
				r.heading = true
			}
			rows = append(rows, r)
		}
		return rows
	}
	e.showSheet(s)
	return nil
}
