package studio

import (
	"errors"
	"image"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"uuid"

	"github.com/trogonengine/trogon/authoring/editor/extension"
	"github.com/trogonengine/trogon/foundation/core"
	"github.com/trogonengine/trogon/foundation/core/contracts/platform"
	"github.com/trogonengine/trogon/foundation/core/contracts/world"
	"github.com/trogonengine/trogon/foundation/core/store"
)

// lift is a plugin tool: it raises every selected entity in one edit.
type lift struct {
	core.BasePlugin
	got []uuid.UUID
}

func (*lift) ID() string { return "test.lift" }
func (p *lift) Build(a *core.App) error {
	r := extension.Commands(a)
	if err := r.Register(extension.Command{ID: "test.lift", Label: "Lift", Run: func(c extension.Context) error {
		p.got = c.Selection
		st, _ := world.StoreOf(c.Document.World())
		var moves []core.Command
		for _, id := range c.Selection {
			obj, _ := st.Lookup(id)
			pos := st.Get(obj, world.TransformComponentID).(*world.Transform).Position
			pos[1] += 2
			moves = append(moves, core.SetField(id, world.TransformComponentID, 1, core.Vec3Value(pos)))
		}
		return c.Document.Edit("Lift", moves...)
	}}); err != nil {
		return err
	}
	return r.Register(extension.Command{ID: "test.refuse", Label: "Refuse", Run: func(extension.Context) error {
		return errors.New("refuse: nothing to do")
	}})
}

func TestExtensionCommands(t *testing.T) {
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	tool := &lift{}
	a := core.NewApp(store.NewPlugin(), previewTypes{}, tool)
	must(a.Start())
	defer func() { must(a.Shutdown()) }()
	s := &studio{root: t.TempDir(), path: "marker.scene"}
	for _, suffix := range []string{"", ".meta"} {
		data, err := os.ReadFile(filepath.Join("../examples/minimal/scenes", s.path+suffix))
		must(err)
		must(os.WriteFile(filepath.Join(s.root, s.path+suffix), data, 0600))
	}
	must(s.Init(a))
	defer func() { must(s.scene.Document.Close()) }()
	s.execute(platform.KeyN, true)
	s.execute(platform.KeyN, true)
	if len(s.nodes) != 3 {
		t.Fatal(s.nodes, s.status)
	}
	size := image.Pt(1280, 800)
	s.paint(size)
	var rows, tools []button
	for _, b := range s.buttons {
		switch {
		case b.extend != nil:
			tools = append(tools, b)
		case b.key == 0 && b.do == nil:
			rows = append(rows, b)
		}
	}
	if len(tools) != 2 || tools[0].extend.Label != "Lift" || tools[1].extend.Label != "Refuse" || len(rows) != 3 {
		t.Fatal("extension buttons", tools, rows)
	}
	for _, b := range append(rows, s.buttons[len(s.buttons)-2:]...) {
		if b.bounds.Overlaps(tools[0].bounds) || b.bounds.Overlaps(tools[1].bounds) {
			t.Fatal("extension button overlaps", b.bounds)
		}
	}
	click := func(b button, ctrl bool) {
		t.Helper()
		s.hit(b.bounds.Min.Add(image.Pt(4, 4)), size, ctrl)
	}

	// Ctrl+click builds the selection in click order.
	click(rows[2], false)
	click(rows[0], true)
	first, last, rest := rows[0].index, rows[2].index, rows[1].index
	want := []uuid.UUID{s.nodes[last].id, s.nodes[first].id}
	if !slices.Equal(s.selection(), want) || s.selected != first {
		t.Fatal("selection", s.selection(), s.selected)
	}
	height := func(i int) float32 { return s.nodes[i].local[1] }
	click(tools[0], false)
	if !slices.Equal(tool.got, want) || height(first) != 2 || height(rest) != 0 || height(last) != 2 || s.status != "Lift    /    2 selected" {
		t.Fatal("lift", tool.got, s.nodes, s.status)
	}
	if !slices.Equal(s.selection(), want) {
		t.Fatal("a command must keep the selection", s.selection())
	}
	// The command's edit is one step of the normal undo.
	s.execute(platform.KeyZ, true)
	if height(first) != 0 || height(last) != 0 || len(s.nodes) != 3 {
		t.Fatal("undo", s.nodes, s.status)
	}
	s.execute(platform.KeyY, true)
	if height(first) != 2 || height(last) != 2 {
		t.Fatal("redo", s.nodes, s.status)
	}

	// An error goes to the status line, like any other command's.
	click(tools[1], false)
	if s.status != "refuse: nothing to do" {
		t.Fatal(s.status)
	}

	if !slices.Equal(s.selection(), want) || height(first) != 2 || height(last) != 2 {
		t.Fatal("a refused command changed the selection or scene", s.selection(), s.nodes)
	}

	// Ctrl+click on a picked row removes it; a plain click starts over.
	click(rows[0], true)
	if got := s.selection(); len(got) != 1 || got[0] != want[0] || s.selected != last {
		t.Fatal("deselect", got, s.selected)
	}
	click(rows[1], false)
	if got := s.selection(); len(got) != 1 || got[0] != s.nodes[rest].id {
		t.Fatal("single selection", got)
	}

	// Play edits a disposable copy, so commands are hidden and refused.
	s.execute(keyPlay, false)
	s.extend(*tools[0].extend)
	if s.play == nil || s.status != "stop Play before editing the document" || height(rest) != 0 {
		t.Fatal("ran during play", s.status)
	}
	s.paint(size)
	for _, b := range s.buttons {
		if b.extend != nil {
			t.Fatal("extension button shown during play")
		}
	}
	s.execute(keyPlay, false)
}

func TestHierarchyRoomForCommands(t *testing.T) {
	s, _ := libraryStudio(t, nil)
	s.library.models = []string{"a.glb", "b.glb", "c.glb", "d.glb", "e.glb", "f.glb", "g.glb"}
	s.commands = &extension.Registry{}
	for _, id := range []string{"lift", "drop", "distribute", "align"} {
		if err := s.commands.Register(extension.Command{ID: id, Label: id, Run: func(extension.Context) error { return nil }}); err != nil {
			t.Fatal(err)
		}
	}
	size := image.Pt(960, 600)
	seen := map[string]bool{}
	for range 4 {
		s.paint(size)
		var next image.Rectangle
		for i, b := range s.buttons {
			if b.extend != nil {
				seen[b.extend.ID] = true
			}
			if b.field == "extensions/next" {
				next = b.bounds
			}
			for _, o := range s.buttons[:i] {
				if b.bounds.Overlaps(o.bounds) {
					t.Fatalf("%v overlaps %v", b.bounds, o.bounds)
				}
			}
		}
		if next.Empty() {
			break
		}
		s.hit(center(next), size, false)
	}
	if len(seen) != 4 {
		t.Fatalf("only reached %v", seen)
	}
}
