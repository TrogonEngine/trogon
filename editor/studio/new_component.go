package studio

import (
	"errors"
	"fmt"
	"path"
	"path/filepath"
	"strings"

	"github.com/trogonengine/trogon/editor/project"
)

// Studio knows the component types it was built with. A component of the game
// is Go code, so Studio can write its file and open it, but cannot show it in
// the Inspector: the types of the engine are Go types and need a new program.
// The sheets here say so.

func (e *studio) canNewComponent() error {
	switch {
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
			e.showNewComponent(file, full)
			e.redraw()
			return nil
		}})
}

// showNewComponent says what is left to do, which Studio cannot do itself.
func (e *studio) showNewComponent(file, full string) {
	pkg := strings.TrimSuffix(path.Base(file), ".go")
	use := "2. Give it to your game: starter.Main(" + pkg + ".New())"
	if programs, err := project.Programs(e.root); err == nil && len(programs) == 0 {
		use = fmt.Sprintf("2. Add %s.New() to the plugins of your game's program.", pkg)
	}
	steps := []string{
		"1. Write what it holds and what it does.",
		use,
		"3. After a change of its fields, run: go generate ./...",
		"Studio's Add component does not list it, because Studio was built without it.",
		"Give it to objects in your Go code.",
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
