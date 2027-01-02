package studio

import (
	"errors"
	"fmt"
	"path"
	"path/filepath"
	"strings"

	"github.com/trogonengine/trogon/authoring/editor/workspace/project"
	"github.com/trogonengine/trogon/foundation/core"
)

func (e *studio) readComponents(a *core.App) error {
	next, err := project.ScanComponents(e.root)
	if err != nil {
		return err
	}
	if next.Same(e.componentSet) {
		return nil
	}
	if err := next.CheckPresent(e.componentSet); err != nil {
		return err
	}
	if err := next.Register(a); err != nil {
		return err
	}
	e.componentSet = next
	return nil
}

func (e *studio) pollGoComponents() {
	if !e.componentScanPending || e.scene == nil || e.canNewComponent() != nil {
		return
	}
	if e.drag != nil || e.sheet != nil || e.menu != nil || e.saving != nil {
		return
	}
	e.componentScanPending = false
	e.refreshComponents(false)
}

func (e *studio) refreshComponents(announce bool) {
	if e.scene == nil || e.play != nil || e.game.host != nil || e.program != nil {
		return
	}
	e.waitSave()
	previous := e.componentSet
	if err := e.readComponents(e.scene.Document.World().App()); err != nil {
		e.fail(fmt.Errorf("Go components: %w", err))
		return
	}
	if announce || !e.componentSet.Same(previous) {
		e.status = fmt.Sprintf("Go components in Add component: %d", e.componentSet.Len())
		e.redraw()
	}
}

func (e *studio) canNewComponent() error {
	switch {
	case e.play != nil || e.game.host != nil:
		return errors.New("stop Play first")
	case e.program != nil:
		return errors.New("this scene comes from code")
	case e.start || e.root == "":
		return errors.New("open a project first")
	}
	return nil
}

func (e *studio) askNewComponent() {
	if err := e.canNewComponent(); err != nil {
		e.fail(err)
		return
	}
	e.showSheet(&sheet{name: "newcomponent", title: "New Go component", note: "A component of your own, with a rule that runs in the game", ask: "Name, such as Health", done: "Create",
		foot: []popupItem{{action{label: "Cancel", key: "Esc"}, e.closeSheet}},
		enter: func(text string) error {
			file, err := project.NewComponent(e.root, text)
			if err != nil {
				return err
			}
			full := filepath.Join(e.root, filepath.FromSlash(file))
			e.toCode(full, 1)()
			e.refreshComponents(false)
			e.showNewComponent(file, full)
			e.redraw()
			return nil
		}})
}

// showNewComponent says what is left to do, which Studio cannot do itself.
func (e *studio) showNewComponent(file, full string) {
	pkg := strings.TrimSuffix(path.Base(file), ".go")
	use := "2. Register it with starter.Main(" + pkg + ".New())"
	if project.ManagedComponents(e.root) {
		use = "2. The starter includes it automatically in Go preview and builds."
	} else if programs, err := project.Programs(e.root); err == nil && len(programs) == 0 {
		use = fmt.Sprintf("2. Add %s.New() to the plugins of your game's program.", pkg)
	}
	steps := []string{
		"1. Select an object and choose Add component to attach it.",
		use,
		"3. Save new fields and return to Studio to refresh the Inspector.",
	}
	e.showSheet(&sheet{name: "madecomponent", title: "Your component is ready", note: file, rows: func(string) []sheetRow {
		var rows []sheetRow
		for _, s := range steps {
			rows = append(rows, sheetRow{heading: true, label: s})
		}
		return rows
	}, foot: []popupItem{
		{action{icon: "text", label: "Open the file", primary: true}, e.toCode(full, 1)},
		{action{label: "Close", key: "Esc"}, e.closeSheet},
	}})
}
