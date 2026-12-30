package studio

import (
	"bytes"
	"errors"
	"fmt"
	"maps"
	"math"
	"slices"
	"strconv"
	"time"
)

// The store stays untouched during a preview. transformEdit.show places
// descendants in the viewport using the same hierarchy as a gizmo drag.
func (e *studio) previewTool(tool *transformScript) error {
	if err := e.canEditObjects(); err != nil {
		return err
	}
	ids := e.selection()
	edit, err := e.transformObjects(ids)
	if err != nil {
		return err
	}
	if err = tool.evaluate(edit, ids); err != nil {
		return err
	}
	doc, focus := e.scene.Document, e.current().id
	s := &sheet{name: "transform-preview", title: tool.name, side: true, note: "Preview only. Esc cancels changes."}
	s.back = func() { e.closeSheet(); e.transformTools() }
	s.leavePreview = func() {
		if e.scene.Document == doc && e.play == nil {
			e.refresh(focus)
			e.redraw()
		}
	}
	valid := func() error {
		if e.scene.Document != doc || doc.Revision() != edit.revision || !slices.Equal(ids, e.selection()) || e.play != nil || e.conflict != nil {
			return errors.New("scene changed. Reopen the preview")
		}
		return nil
	}
	apply := func() {
		if err := valid(); err != nil {
			s.problem = sentence(err)
			return
		}
		if !tool.builtin {
			src, err := readTool(e.root, tool.name)
			if err != nil || !bytes.Equal(tool.source, src) {
				s.problem = "File changed. Review the new preview first."
				return
			}
		}
		if err := e.canEditObjects(); err != nil {
			s.problem = sentence(err)
			return
		}
		if _, err := e.transformObjects(ids); err != nil {
			s.problem = sentence(err)
			return
		}
		if err := edit.commit(e, tool.name); err != nil {
			s.problem = sentence(err)
			return
		}
		e.closeSheet()
		e.status = "Applied " + tool.name
		e.remember()
	}
	// Re-read project files only while their preview is visible. Invalid
	// edits leave the last good preview on screen, with Apply unavailable.
	var blocked string
	var next time.Time
	if !tool.builtin {
		s.animate = func(now time.Time) bool {
			if now.Before(next) {
				return false
			}
			next = now.Add(500 * time.Millisecond)
			err := valid()
			var source []byte
			if err == nil {
				source, err = readTool(e.root, tool.name)
			}
			if err == nil && !bytes.Equal(source, tool.source) {
				var updated *transformScript
				updated, err = compileTool(tool.name, false, source)
				if err == nil {
					err = updated.evaluate(edit, ids)
					if err == nil {
						tool = updated
						edit.show(e.nodes)
						e.redraw()
						s.problem, blocked = "", ""
						return true
					}
				}
			}
			var problem string
			if err != nil {
				problem = sentence(err)
			}
			if problem == blocked {
				return false
			}
			blocked, s.problem = problem, problem
			return true
		}
	}
	s.rows = func(string) []sheetRow {
		var details []sheetRow
		for _, r := range edit.roots {
			if r.from == r.to {
				continue
			}
			n, _ := e.find(r.id)
			details = append(details, sheetRow{label: n.name, heading: true, raw: true})
			if r.from.Position != r.to.Position {
				details = append(details, sheetRow{label: "Position", note: fmt.Sprintf("%.3g", [3]float32(r.to.Position))})
			}
			if r.from.Scale != r.to.Scale {
				details = append(details, sheetRow{label: "Scale", note: fmt.Sprintf("%.3g", [3]float32(r.to.Scale))})
			}
			if r.from.Rotation != r.to.Rotation {
				details = append(details, sheetRow{label: "Rotation", note: "Local Y axis"})
			}
		}
		reason := blocked
		if len(details) == 0 && reason == "" {
			reason = "No changes"
		}
		rows := []sheetRow{{label: "Apply in one undo step", icon: "check", off: reason, do: apply}}
		if len(tool.params) > 0 {
			rows = append(rows, sheetRow{label: "Parameters", heading: true})
			for _, name := range slices.Sorted(maps.Keys(tool.params)) {
				rows = append(rows, sheetRow{label: name, raw: true, note: formatParam(tool.params[name]), do: func() {
					if err := valid(); err != nil {
						s.problem = sentence(err)
						return
					}
					e.toolParam(tool, name)
				}})
			}
		}
		if tool.builtin {
			rows = append(rows, sheetRow{label: "Copy original to tools/", do: func() {
				if err := tool.copyTo(e.root); err != nil {
					s.problem = sentence(err)
					return
				}
				e.status = "Created tools/" + tool.name
				s.back()
			}})
		} else {
			rows = append(rows, sheetRow{heading: true, label: "Watching tools/" + tool.name})
		}
		rows = append(rows, sheetRow{label: "Choose another tool", do: s.back})
		if len(details) == 0 {
			rows = append(rows, sheetRow{label: "No changes", heading: true})
		}
		return append(rows, details...)
	}
	e.showSheet(s)
	if e.sheet == s {
		edit.show(e.nodes)
		e.redraw()
	}
	return nil
}

func formatParam(v float64) string { return strconv.FormatFloat(v, 'g', -1, 64) }

func (e *studio) toolParam(tool *transformScript, name string) {
	back := func() {
		if err := e.previewTool(tool); err != nil {
			e.closeSheet()
			e.fail(err)
		}
	}
	title := "Set " + name
	q := &sheet{name: "transform-value", title: title, ask: title, text: formatParam(tool.params[name]), done: "Preview", back: back, dismiss: back, note: "Changes the preview. The source file stays unchanged."}
	q.enter = func(text string) error {
		value, err := strconv.ParseFloat(text, 64)
		if err != nil || math.IsNaN(value) || math.IsInf(value, 0) {
			return errors.New("enter a finite number")
		}
		changed := *tool
		changed.params = maps.Clone(tool.params)
		changed.params[name] = value
		return e.previewTool(&changed)
	}
	e.showSheet(q)
}
