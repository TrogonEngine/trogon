package studio

import (
	"errors"
	"slices"
	"uuid"

	"github.com/trogonengine/trogon/authoring/editor/workspace/project"
	"github.com/trogonengine/trogon/foundation/core"
	"github.com/trogonengine/trogon/foundation/core/contracts/world"
	"github.com/trogonengine/trogon/foundation/core/gameplay"
)

func (e *studio) linkedScript(id uuid.UUID) string {
	st := e.store()
	if h, ok := st.Lookup(id); ok {
		if link, ok := st.Get(h, gameplay.ScriptComponentID).(*gameplay.Script); ok {
			return link.File.String()
		}
	}
	return ""
}

func (e *studio) canEntityScript() error {
	if e.scene == nil || e.scene.Document == nil {
		return errors.New("open a scene first")
	}
	if err := e.partsBlocked(); err != nil {
		return err
	}
	if _, ok := e.store().Types().ByID(gameplay.ScriptComponentID); !ok {
		return errors.New("this host has no entity scripts")
	}
	if e.play != nil {
		if len(e.subjects()) != 1 || e.play.Scripts == nil || e.linkedScript(e.subject().id) == "" {
			return errors.New("select one scripted object during Play")
		}
		return nil
	}
	return e.partsFixed()
}

// entityScripts follows the inspector, including its locked selection. A
// newly chosen file is validated before any document change.
func (e *studio) entityScripts() {
	if err := e.canEntityScript(); err != nil {
		e.fail(err)
		return
	}
	scene, play, ids := e.scene, e.play, e.subjects()
	revision := scene.Document.Revision()
	valid := func() error {
		if scene != e.scene || play != e.play || scene.Document.Revision() != revision || !slices.Equal(ids, e.subjects()) {
			return errors.New("scene changed. Choose the script again")
		}
		return e.canEntityScript()
	}
	s := &sheet{name: "entity-script", title: "Entity script (.tmod)", note: "Choose one script for the selection. Each object has its own state."}
	files, err := project.EntityScripts(e.root)
	if err != nil {
		s.problem = sentence(err)
	}
	var rows []sheetRow
	var current string
	var issue error
	if len(ids) == 1 {
		current = e.linkedScript(ids[0])
	}
	if current != "" {
		s.note = current
		if play != nil {
			issue = play.Scripts.Fault(ids[0])
		} else {
			issue = e.checkController(current, e.out.controllers[current]).err
		}
		if issue != nil {
			s.problem = sentence(issue)
		}
		if slices.Contains(files, current) {
			rows = append(rows, sheetRow{label: "Open script in editor", icon: "text", do: func() {
				if err := valid(); err != nil {
					s.problem = sentence(err)
					return
				}
				e.openController(current, issue)()
			}})
		}
	}
	s.rows = func(string) []sheetRow { return rows }
	if play != nil {
		rows = append(rows, sheetRow{label: "Reload this instance", note: "Keep matching variables", do: func() {
			if err := valid(); err != nil {
				s.problem = sentence(err)
				return
			}
			next, err := project.ReadEntityScript(e.root, current)
			if err == nil {
				err = play.Scripts.Reload(ids[0], next)
			}
			if err != nil {
				issue = err
				s.problem = sentence(err)
				return
			}
			e.closeSheet()
			e.refresh(e.current().id)
			e.redraw()
			e.status = "Reloaded " + current
		}})
		e.showSheet(s)
		return
	}

	apply := func(file string) error {
		if err := valid(); err != nil {
			return err
		}
		if _, err := project.ReadEntityScript(e.root, file); err != nil {
			return err
		}
		value, err := core.NewText(file)
		if err != nil {
			return err
		}
		ct, _ := e.store().Types().ByID(gameplay.ScriptComponentID)
		e.closeSheet()
		e.changeParts("Attached "+file, func(w entityEdit) error {
			w.put(world.SceneComponent{Name: ct.Name(), Fields: []world.SceneField{{ID: 1, Value: core.TextValue(value)}}})
			return nil
		})
		delete(e.parts.folded, ct.ID())
		e.showPart(ct)
		return nil
	}
	rows = append(rows, sheetRow{label: "Create and attach", note: "Start with a moving lift", icon: "add", do: func() {
		q := &sheet{name: "new-entity-script", title: "Create and attach", ask: "Script name", done: "Create", note: "Saved in scripts/. Undo removes the link and keeps the file.", back: e.entityScripts}
		q.enter = func(text string) error {
			if err := valid(); err != nil {
				return err
			}
			file, err := project.CreateEntityScript(e.root, text)
			if err != nil {
				return err
			}
			return apply(file)
		}
		e.showSheet(q)
	}})
	if slices.ContainsFunc(ids, func(id uuid.UUID) bool { return e.linkedScript(id) != "" }) {
		rows = append(rows, sheetRow{label: "Detach script", note: "Keep the file", icon: "trash", do: func() {
			if err := valid(); err != nil {
				s.problem = sentence(err)
				return
			}
			ct, _ := e.store().Types().ByID(gameplay.ScriptComponentID)
			e.closeSheet()
			e.removePart(ct)
		}})
	}
	if len(files) > 0 {
		rows = append(rows, sheetRow{label: "Project scripts", heading: true})
	}
	for _, file := range files {
		rows = append(rows, sheetRow{label: file, raw: true, mark: file == current, do: func() {
			if err := apply(file); err != nil {
				s.problem = sentence(err)
			}
		}})
	}
	rows = append(rows, sheetRow{label: "Refresh script list", do: e.entityScripts})
	e.showSheet(s)
}
