package studio

import (
	"context"
	"errors"
	"fmt"
	"image"
	"os"
	"path"
	"slices"
	"strings"

	"github.com/trogonengine/trogon/editor/browser"
	"github.com/trogonengine/trogon/editor/document"
	"github.com/trogonengine/trogon/editor/project"
)

func (e *studio) canCopyScene() error {
	if err := e.canSwitchScene(); err != nil {
		return err
	}
	if e.scene == nil {
		return errors.New("open a scene first")
	}
	return e.scene.Document.CanCopy()
}

// copyScene writes the scene from, with its unsaved edits if it is open, to
// a new file. An empty to picks a free name.
func (e *studio) copyScene(from, to string) (string, error) {
	if to != "" {
		if taken, err := e.nameTaken(to); err != nil {
			return "", err
		} else if taken != "" {
			return "", fmt.Errorf("%s exists already", taken)
		}
	}
	root, err := os.OpenRoot(e.root)
	if err != nil {
		return "", err
	}
	defer root.Close()
	var data []byte
	if i := slices.IndexFunc(e.open, func(s *project.Scene) bool { return s.Path == from }); i >= 0 {
		d := e.open[i].Document
		if err := d.CanCopy(); err != nil {
			return "", err
		}
		data, err = d.Snapshot()
	} else {
		data, err = root.ReadFile(from)
	}
	if err != nil {
		return "", err
	}
	st := e.store()
	if st == nil {
		return "", errors.New("open a scene first")
	}
	it, err := browser.CopyScene(context.Background(), root, from, to, data, st.Types())
	return it.Path, err
}

// duplicateScene copies a scene beside itself and opens the copy.
func (e *studio) duplicateScene(from string) {
	if err := e.canSwitchScene(); err != nil {
		e.fail(err)
		return
	}
	name, err := e.copyScene(from, "")
	if err == nil {
		err = e.openScene(name)
	}
	if err != nil {
		e.fail(err)
	} else {
		e.status = "Duplicated    /    " + name
	}
	e.rereadAssets()
	e.redraw()
}

// rereadAssets makes the assets panel find a file that was made elsewhere.
func (e *studio) rereadAssets() {
	ui := e.assetPanel
	switch {
	case ui == nil:
	case ui.done != nil:
		ui.outdated = true // the scan that runs can miss it
	default:
		e.assetOp("Reading the project…", func(context.Context, *os.Root, *assetResult, func(assetStep)) error { return nil })
	}
}

// askSaveAs moves the work in front to a new file. The old file stays as it
// was saved last, and closes. Changes of the user from Play that wait for an
// answer would go with it, so it asks about them first.
func (e *studio) askSaveAs() {
	old := e.scene
	n := e.playedIn(old)
	if n == 0 {
		e.saveAsSheet(old)
		return
	}
	e.showSheet(&sheet{name: "saveas-played", title: "Save " + path.Base(old.Path) + " as", note: "The new file gets no change from Play. You made " + plural(n, "change") + " there", rows: func(string) []sheetRow {
		return []sheetRow{
			e.reviewPlayed(old.Path),
			{icon: "save", label: "Save without them", do: func() { e.closeSheet(); e.saveAsSheet(old) }},
			{icon: "undo", label: "Keep it open", do: e.closeSheet},
		}
	}})
}

func (e *studio) saveAsSheet(old *project.Scene) {
	folder := path.Dir(old.Path)
	e.showSheet(&sheet{name: "saveas", title: "Save " + path.Base(old.Path) + " as", note: "Goes into " + folderName(folder) + ". " + path.Base(old.Path) + " stays as you saved it last",
		ask: "New name of the scene", text: strings.TrimSuffix(path.Base(old.Path), ".scene"), done: "Save",
		foot: []popupItem{{action{label: "Cancel", key: "Esc"}, e.closeSheet}},
		enter: func(text string) error {
			name, err := project.SceneName(text, folder)
			if err != nil {
				return err
			}
			if err := e.canCopyScene(); err != nil {
				return err
			}
			e.waitSave()
			if _, err := e.copyScene(old.Path, name); err != nil {
				return err
			}
			e.closeSheet()
			err = e.openScene(name)
			// The edits are in the new file now, so the old scene can go.
			if err == nil && old.Document.Dirty() {
				err = document.DiscardChanges(old.Document)
			}
			if err != nil {
				e.fail(err)
			} else {
				e.dropScene(old)
				e.status = "Saved as    /    " + name
			}
			e.rereadAssets()
			e.redraw()
			return nil
		}})
}

// startsHere reports whether the game opens with the scene name.
func (e *studio) startsHere(name string) bool {
	return e.shared != nil && e.shared.Values.GameScene == name
}

func (e *studio) canStartHere() error {
	if e.program != nil || e.scene == nil {
		return errors.New("open a project first")
	}
	return nil
}

// startHere makes name the scene that the game opens with.
func (e *studio) startHere(name string) {
	err := e.canStartHere()
	if err == nil && e.shared == nil {
		e.shared, err = project.ReadProfile(e.root, e.profileName)
	}
	if err == nil {
		s := e.shared.Values
		s.GameScene = name
		err = e.shared.Save(s)
	}
	if err != nil {
		e.fail(err)
	} else {
		e.status = "The game starts in " + name + "    /    Project settings saved"
	}
	e.painted = image.Point{}
}

// sceneItems are the rows about a scene file, for the menu of its tab and of
// its file in the assets panel.
func (e *studio) sceneItems(name string) []popupItem {
	start := popupItem{action{icon: "flag", label: "Start the game here", off: e.canStartHere() != nil}, func() { e.startHere(name) }}
	if e.startsHere(name) {
		start.action = action{icon: "check", label: "The game starts here", off: true}
	}
	return []popupItem{start, {action{icon: "group", label: "Duplicate scene", off: e.canSwitchScene() != nil}, func() { e.duplicateScene(name) }}}
}
