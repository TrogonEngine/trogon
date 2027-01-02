// Command distribute composes a level-design tool into the app as a plugin
// and runs it on a scratch copy of a project containing a crooked fence.
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"uuid"

	"github.com/trogonengine/trogon/authoring/editor/extension"
	"github.com/trogonengine/trogon/authoring/editor/studio"
	"github.com/trogonengine/trogon/authoring/editor/workspace/document"
	"github.com/trogonengine/trogon/authoring/editor/workspace/project"
	"github.com/trogonengine/trogon/foundation/core"
	"github.com/trogonengine/trogon/foundation/core/contracts/world"
	"github.com/trogonengine/trogon/foundation/core/store"
)

const scenePath = "scenes/fence.scene"

// The posts in the order a designer would pick them, end to end.
var posts = []uuid.UUID{
	uuid.MustParse("e9f748e7-0ba9-4abd-becb-f3834598f755"),
	uuid.MustParse("325bb583-3a3d-402e-8732-46c255f2b327"),
	uuid.MustParse("1c55a97f-56f0-4f21-9537-e0cd9bf13fa9"),
	uuid.MustParse("76583772-bce1-40bc-9b73-27d32f67c7d1"),
	uuid.MustParse("a8e46191-cb98-4b20-840b-3d1b6d4f5ba7"),
}

// Distribute is the tool. It holds no state: the app owns it as a resource,
// and any panel or command that has the app can fetch it and call Apply.
type Distribute struct{ core.BasePlugin }

func (*Distribute) ID() string                  { return "example.distribute" }
func (*Distribute) Requires() []core.Capability { return []core.Capability{world.Capability} }

// Build also registers the tool as an editor command, so an editor that has
// the plugin lists "Distribute" and runs it on the selection.
func (d *Distribute) Build(app *core.App) error {
	app.SetResource(d)
	return extension.Commands(app).Register(extension.Command{
		ID: d.ID(), Label: "Distribute",
		Run: func(c extension.Context) error { return d.Apply(c.Document, c.Selection) },
	})
}

// Apply keeps the first and last entity where they are and spaces the ones
// between evenly on the line that joins them, in the order given. All moves
// go into one Edit, so one undo puts every entity back.
func (*Distribute) Apply(doc *document.Document, ids []uuid.UUID) error {
	if len(ids) < 3 {
		return errors.New("distribute needs at least three entities")
	}
	at, parent, err := placement(doc.World(), ids)
	if err != nil {
		return err
	}
	// Positions are local to the parent, so a line through them only means
	// something when every entity has the same one.
	for i := range ids {
		if parent[i] != parent[0] {
			return fmt.Errorf("distribute: %s and %s have different parents", ids[0], ids[i])
		}
	}
	first, last := at[0], at[len(at)-1]
	moves := make([]core.Command, 0, len(ids)-2)
	for i := 1; i < len(ids)-1; i++ {
		t := float32(i) / float32(len(ids)-1)
		var p [3]float32
		for axis := range p {
			p[axis] = first[axis] + (last[axis]-first[axis])*t
		}
		moves = append(moves, core.SetField(ids[i], world.TransformComponentID, 1, core.Vec3Value(p)))
	}
	return doc.Edit("Distribute", moves...)
}

func main() {
	runtime.LockOSThread() // the Studio window needs the main thread
	root := flag.String("project", ".", "directory containing "+scenePath)
	window := flag.Bool("studio", false, "open the scratch copy in Studio with the tool as a command")
	flag.Parse()
	result, err := "", error(nil)
	if *window {
		err = openStudio(*root)
	} else {
		result, err = run(*root)
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	if result != "" {
		fmt.Println(result)
	}
}

// openStudio composes the plugin into Studio. The window edits a scratch
// copy, which is deleted when it closes.
func openStudio(source string) (err error) {
	root, err := scratch(source)
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, os.RemoveAll(root)) }()
	return studio.Run(context.Background(), studio.Config{Project: root, Scenes: scenePath, OptionalPlugins: []core.Plugin{&Distribute{}}})
}

// scratch copies the fence scene into a new temporary project.
func scratch(source string) (root string, err error) {
	root, err = os.MkdirTemp("", "distribute-")
	if err != nil {
		return "", err
	}
	defer func() {
		if err != nil {
			err = errors.Join(err, os.RemoveAll(root))
		}
	}()
	if err := os.Mkdir(filepath.Join(root, "scenes"), 0700); err != nil {
		return "", err
	}
	for _, file := range []string{scenePath, scenePath + ".meta"} {
		data, err := os.ReadFile(filepath.Join(source, file))
		if err != nil {
			return "", err
		}
		if err := os.WriteFile(filepath.Join(root, file), data, 0600); err != nil {
			return "", err
		}
	}
	return root, nil
}

func run(source string) (result string, err error) {
	root, err := scratch(source)
	if err != nil {
		return "", err
	}
	defer func() { err = errors.Join(err, os.RemoveAll(root)) }()

	app := core.NewApp(store.NewPlugin(), &Distribute{})
	if err := app.Start(); err != nil {
		return "", err
	}
	defer func() { err = errors.Join(err, app.Shutdown()) }()
	scene, err := project.Open(app, root, scenePath, document.Recovery{})
	if err != nil {
		return "", err
	}
	before, after, err := edit(app, scene.Document)
	if err := errors.Join(err, scene.Document.Close()); err != nil {
		return "", err
	}
	reopened, err := project.Open(app, root, scenePath, document.Recovery{})
	if err != nil {
		return "", err
	}
	defer func() { err = errors.Join(err, reopened.Document.Close()) }()
	if reopened.GUID != scene.GUID || reopened.Document.Dirty() {
		return "", errors.New("scene identity or save marker changed on reopen")
	}
	if err := check(reopened.Document.World(), after); err != nil {
		return "", err
	}
	return report(before, after), nil
}

func edit(app *core.App, doc *document.Document) (before, after [][3]float32, err error) {
	tool, ok := app.Resource[*Distribute]()
	if !ok {
		return nil, nil, errors.New("distribute plugin is not in the app")
	}
	if before, _, err = placement(doc.World(), posts); err != nil {
		return nil, nil, err
	}
	if err := tool.Apply(doc, posts); err != nil {
		return nil, nil, err
	}
	if after, _, err = placement(doc.World(), posts); err != nil {
		return nil, nil, err
	}
	if err := doc.Undo(); err != nil {
		return nil, nil, err
	}
	if err := check(doc.World(), before); err != nil {
		return nil, nil, err
	}
	if err := doc.Redo(); err != nil {
		return nil, nil, err
	}
	if err := check(doc.World(), after); err != nil {
		return nil, nil, err
	}
	return before, after, doc.Save()
}

// placement reads each entity's local position and parent.
func placement(w *core.World, ids []uuid.UUID) (at [][3]float32, parent []uuid.UUID, err error) {
	s, _ := world.StoreOf(w)
	for _, id := range ids {
		e, ok := s.Lookup(id)
		if !ok || !s.Has(e, world.TransformComponentID) {
			return nil, nil, fmt.Errorf("%s: no transform for %s", w.Name(), id)
		}
		at = append(at, s.Get(e, world.TransformComponentID).(*world.Transform).Position)
		var p uuid.UUID
		if s.Has(e, world.ParentComponentID) {
			p = s.Get(e, world.ParentComponentID).(*world.Parent).Entity
		}
		parent = append(parent, p)
	}
	return at, parent, nil
}

func check(w *core.World, want [][3]float32) error {
	got, _, err := placement(w, posts)
	if err != nil {
		return err
	}
	for i := range want {
		if got[i] != want[i] {
			return fmt.Errorf("%s: post %d at %v, want %v", w.Name(), i, got[i], want[i])
		}
	}
	return nil
}

func report(before, after [][3]float32) string {
	var b strings.Builder
	for i := range before {
		fmt.Fprintf(&b, "post %d  %v -> %v\n", i, before[i], after[i])
	}
	b.WriteString("Distributed in one undo step. Undo, redo, save and reopen passed.")
	return b.String()
}
