// Command minimal exercises editing and headless Play on a scratch copy of
// a project containing a single marker.
package main

import (
	"errors"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"uuid"

	"github.com/trogonengine/trogon/authoring/editor/workspace/document"
	"github.com/trogonengine/trogon/authoring/editor/workspace/project"
	"github.com/trogonengine/trogon/foundation/core"
	"github.com/trogonengine/trogon/foundation/core/contracts/world"
	"github.com/trogonengine/trogon/foundation/core/store"
)

const scenePath = "scenes/marker.scene"

var marker = uuid.MustParse("1269395b-d83c-464f-8ce8-1c42d19b59be")

func main() {
	root := flag.String("project", ".", "directory containing "+scenePath)
	flag.Parse()
	if err := run(*root); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	fmt.Println("Marker moved from x=1 to x=3. Undo, redo, one Play tick, save and reopen passed.")
}

func run(source string) (err error) {
	root, err := os.MkdirTemp("", "minimal-")
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, os.RemoveAll(root)) }()
	if err := os.Mkdir(filepath.Join(root, "scenes"), 0700); err != nil {
		return err
	}
	for _, file := range []string{scenePath, scenePath + ".meta"} {
		data, err := os.ReadFile(filepath.Join(source, file))
		if err != nil {
			return err
		}
		if err := os.WriteFile(filepath.Join(root, file), data, 0600); err != nil {
			return err
		}
	}

	app := core.NewApp(store.NewPlugin())
	if err := app.Start(); err != nil {
		return err
	}
	defer func() { err = errors.Join(err, app.Shutdown()) }()
	scene, err := project.Open(app, root, scenePath, document.Recovery{})
	if err != nil {
		return err
	}
	if err := errors.Join(edit(scene), scene.Document.Close()); err != nil {
		return err
	}
	reopened, err := project.Open(app, root, scenePath, document.Recovery{})
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, reopened.Document.Close()) }()
	if reopened.GUID != scene.GUID || reopened.Document.Dirty() {
		return errors.New("scene identity or save marker changed on reopen")
	}
	return checkMarker(reopened.Document.World(), 3)
}

func edit(scene *project.Scene) error {
	doc := scene.Document
	move := core.SetField(marker, world.TransformComponentID, 1, core.Vec3Value([3]float32{3, 0, 0}))
	if err := doc.Edit("Move marker", move); err != nil {
		return err
	}
	if err := doc.Undo(); err != nil {
		return err
	}
	if err := checkMarker(doc.World(), 1); err != nil {
		return err
	}
	if err := doc.Redo(); err != nil {
		return err
	}
	play, err := scene.Play()
	if err != nil {
		return err
	}
	app := play.App()
	if err := (core.ManualDriver{}).Step(app); err != nil {
		return errors.Join(err, app.DestroyWorld(play))
	}
	if err := errors.Join(checkMarker(play, 3), app.DestroyWorld(play)); err != nil {
		return err
	}
	return doc.Save()
}

func checkMarker(w *core.World, want float32) error {
	s, _ := world.StoreOf(w)
	e, ok := s.Lookup(marker)
	if !ok || !s.Has(e, world.TransformComponentID) {
		return errors.New("missing marker transform")
	}
	if x := s.Get(e, world.TransformComponentID).(*world.Transform).Position[0]; x != want {
		return fmt.Errorf("%s: marker at x=%g, want %g", w.Name(), x, want)
	}
	return nil
}
