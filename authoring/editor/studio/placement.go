package studio

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"slices"
	"strings"
	"uuid"

	"github.com/trogonengine/trogon/authoring/editor/design/placement"
	"github.com/trogonengine/trogon/authoring/editor/workspace/document"
)

type placementRecording struct {
	doc    *document.Document
	before map[uuid.UUID]bool
}

func (e *studio) canUsePlacements() error {
	if err := e.canNewComponent(); err != nil {
		return err
	}
	if e.scene == nil || e.conflict != nil {
		return errors.New("open a scene and resolve conflicts first")
	}
	return e.canSwitchScene()
}

func (e *studio) startPlacementRecording() {
	st := e.store()
	r := &placementRecording{doc: e.scene.Document, before: make(map[uuid.UUID]bool, st.Len())}
	for i := range st.Len() {
		r.before[st.ID(st.At(i))] = true
	}
	e.placementRecording = r
	e.closeSheet()
	e.status = "Recording new objects. Return to Go placement tools to save."
}

func (e *studio) recordedPlacements() (string, error) {
	r := e.placementRecording
	if r == nil || r.doc != e.scene.Document {
		return "", errors.New("return to the scene where you started recording")
	}
	st := e.store()
	var added []uuid.UUID
	for i := range st.Len() {
		id := st.ID(st.At(i))
		if !r.before[id] {
			added = append(added, id)
		}
	}
	objects, err := r.doc.Capture(added)
	if err != nil {
		return "", err
	}
	return placement.Record(st.Types(), objects)
}

func (e *studio) savePlacement(source string, recorded bool) {
	e.showSheet(&sheet{name: "placement-new", title: "Save Go placement tool", ask: "Tool name", note: "Creates tools/placements/<name>/main.go", done: "Create", back: e.placementTools, enter: func(text string) error {
		file, err := placement.Create(e.root, strings.TrimSpace(text), source)
		if err != nil {
			return err
		}
		if recorded {
			e.placementRecording = nil
		}
		e.closeSheet()
		e.status = "Saved " + file
		return nil
	}})
}

func (e *studio) placementTools() {
	if err := e.canUsePlacements(); err != nil {
		e.fail(err)
		return
	}
	s := &sheet{name: "placements", title: "Go placement tools", note: "Preview runs Go code with your permissions. Only run tools you trust."}
	var rows []sheetRow
	add := func(label, note string, fn func()) { rows = append(rows, sheetRow{label: label, note: note, do: fn}) }
	if e.placementRecording == nil {
		add("Start recording placements", "Capture the final state of new scene objects", e.startPlacementRecording)
	} else {
		add("Save recorded placements", "Finish the recording as a reusable Go tool", func() {
			src, err := e.recordedPlacements()
			if err != nil {
				s.problem = sentence(err)
				return
			}
			e.savePlacement(src, true)
		})
		add("Cancel recording", "Leave the scene unchanged", func() { e.placementRecording = nil; e.placementTools() })
	}
	add("New Go tool", "Create an editable row of four markers", func() { e.savePlacement(placement.Example, false) })
	names, err := placement.List(e.root)
	if err != nil {
		s.problem = sentence(err)
	}
	if len(names) > 0 {
		rows = append(rows, sheetRow{label: "Project tools", heading: true})
	}
	for _, name := range names {
		add("Run and preview "+name, placement.SourceFile(name), func() {
			if err := e.previewPlacements(name); err != nil {
				s.problem = sentence(err)
			}
		})
		file := filepath.Join(e.root, placement.Dir, placement.SourceFile(name))
		add("Edit "+name, "Open source", func() { e.closeSheet(); e.toCode(file, 1)() })
	}
	s.rows = func(string) []sheetRow { return rows }
	e.showSheet(s)
}

func (e *studio) previewPlacements(name string) error {
	return e.previewPlacementInputs(name, nil, nil)
}

func (e *studio) previewPlacementInputs(name string, plan *placement.Plan, inputs placement.Inputs) error {
	if err := e.canUsePlacements(); err != nil {
		return err
	}
	app, jobs := e.view.w.App(), e.buildJobs()
	root, doc, rev, previous := e.root, e.scene.Document, e.scene.Document.Revision(), e.sheet
	ctx, cancel := context.WithCancel(jobs.Context())
	back := func() {
		if previous != nil {
			e.showSheet(previous)
		} else {
			e.placementTools()
		}
	}
	busy := &sheet{name: "placement-running", title: "Preview " + name, note: "Building and running the Go tool", back: back, leavePreview: cancel,
		foot: []popupItem{{action{icon: "stop", label: "Stop", key: "Esc"}, back}},
	}
	e.showSheet(busy)
	if e.sheet != busy {
		cancel()
		return errors.New("close the current dialog first")
	}
	err := jobs.Go("placement", func(context.Context) error {
		var p *placement.Plan
		var err error
		if plan == nil {
			p, err = placement.InProject(ctx, root, name)
		} else {
			p, err = plan.WithInputs(ctx, root, inputs)
		}
		postUntil(ctx, app, func() {
			if ctx.Err() != nil || e.sheet != busy {
				return
			}
			if err == nil {
				err = e.canUsePlacements()
			}
			if err == nil && (e.root != root || e.scene.Document != doc || doc.Revision() != rev) {
				err = errors.New("scene changed. Preview the tool again")
			}
			if err == nil {
				err = e.showPlacement(p)
			}
			if err != nil {
				back()
				if e.sheet != nil {
					e.sheet.problem = sentence(err)
				}
			}
		})
		return nil
	})
	if err != nil {
		back()
	}
	return err
}

func (e *studio) showPlacement(p *placement.Plan) error {
	name := p.Name
	objects, err := p.Entities(e.store())
	if err != nil {
		return err
	}
	doc := e.scene.Document
	rev := doc.Revision()
	var ids []uuid.UUID
	var rows []sheetRow
	for i, cmd := range p.Commands {
		ids = append(ids, cmd.Entity)
		label := cmd.Name
		if label == "" {
			label = fmt.Sprintf("Object %d", i+1)
		}
		note := string(cmd.Components["world.transform"]["position"])
		var names []string
		for k := range cmd.Components {
			if k != "world.transform" {
				names = append(names, k)
			}
		}
		slices.Sort(names)
		rows = append(rows, sheetRow{label: label, note: strings.TrimSpace(note + "   " + strings.Join(names, ", ")), heading: true})
	}
	s := &sheet{name: "placement-preview", title: "Place " + name, note: fmt.Sprintf("%d new objects. Positions are relative to their parents.", len(objects)), back: e.placementTools, rows: func(string) []sheetRow { return rows }}
	if len(p.Parameters) > 0 {
		rows = append(e.placementFields(s, p), rows...)
	}
	apply := func() {
		if err := e.canUsePlacements(); err != nil {
			s.problem = sentence(err)
			return
		}
		if e.scene.Document != doc || doc.Revision() != rev {
			s.problem = "Scene changed. Preview the tool again."
			return
		}
		if err := p.Check(e.root); err != nil {
			s.problem = sentence(err)
			return
		}
		err := doc.Insert("Place "+name, doc, objects)
		if err != nil && doc.Revision() == rev {
			s.problem = sentence(err)
			return
		}
		e.closeSheet()
		e.group = ids
		e.refresh(ids[0])
		e.status = fmt.Sprintf("Added %d objects from %s", len(ids), name)
		if err != nil {
			e.fail(err)
		}
	}
	s.foot = []popupItem{{action{label: "Apply", primary: true}, apply}, {action{label: "Cancel", key: "Esc"}, e.closeSheet}}
	e.showSheet(s)
	return nil
}
