// Run from integrated with GOWORK="$PWD/go.work" go test -v ../plano-trogon/workflows/two_writers_test.go.
// Only public APIs are used, with independent applications and journal directories.
package workflows

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"uuid"

	"github.com/trogonengine/core"
	"github.com/trogonengine/core/contracts/world"
	store "github.com/trogonengine/core/world"
	"github.com/trogonengine/editor/document"
	"github.com/trogonengine/editor/merge"
)

type writer struct {
	doc  *document.Document
	path string
}

func must(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

func open(t *testing.T, base []byte) writer {
	t.Helper()
	root := t.TempDir()
	path := filepath.Join(root, "room.scene")
	must(t, os.WriteFile(path, base, 0600))
	app := core.NewApp(store.New())
	must(t, app.Start())
	t.Cleanup(func() {
		if err := app.Shutdown(); err != nil {
			t.Error(err)
		}
	})
	d, err := document.Open(app, root, "room.scene", false)
	must(t, err)
	t.Cleanup(func() {
		if err := d.Close(); err != nil {
			t.Error(err)
		}
	})
	return writer{d, path}
}

func (w writer) saved(t *testing.T) []byte {
	t.Helper()
	data, err := os.ReadFile(w.path)
	must(t, err)
	st, _ := world.StoreOf(w.doc.World())
	_, err = world.ParseScene(data, st.Types(), world.SceneMigrations())
	must(t, err)
	return data
}

func (w writer) snapshot(t *testing.T) []byte {
	t.Helper()
	data, err := w.doc.Snapshot()
	must(t, err)
	return data
}

func TestTwoWriters(t *testing.T) {
	base, err := os.ReadFile(filepath.Join(filepath.Dir(os.Getenv("GOWORK")), "editor-src/document/testdata/room.scene"))
	must(t, err)
	parent := uuid.MustParse("605d5733-5305-8f06-ac0d-941349190ef3")
	child := uuid.MustParse("1faee284-1ae1-86cb-b362-d299c4288579")
	type edit func(*document.Document) error
	move := func(id uuid.UUID, x float32) edit {
		return func(d *document.Document) error {
			return d.Edit("Move", core.SetField(id, world.TransformComponentID, 1, core.Vec3Value([3]float32{x, 0, 0})))
		}
	}
	detach := func(d *document.Document) error {
		_, err := d.Reparent([]uuid.UUID{child}, uuid.UUID{})
		return err
	}
	remove := func(d *document.Document) error {
		_, err := d.ApplyBatch(document.Batch{AgentID: "other", SessionID: 1, Label: "Remove", Remove: []uuid.UUID{child}})
		return err
	}
	for _, tc := range []struct {
		name     string
		a, b     edit
		conflict bool
	}{
		{"independent-fields", move(parent, 4), move(child, 7), false},
		{"independent-delete", move(parent, 4), remove, false},
		{"independent-reparent", move(parent, 4), detach, false},
		{"competing-field", move(parent, 4), move(parent, 7), true},
		{"reparent-delete", detach, remove, true},
		{"edit-delete", move(child, 4), remove, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var merged []byte
			for _, order := range [][2]edit{{tc.a, tc.b}, {tc.b, tc.a}} {
				first, second := open(t, base), open(t, base)
				must(t, order[0](first.doc))
				must(t, order[1](second.doc))
				local := second.snapshot(t)
				must(t, first.doc.Save())
				incoming := first.saved(t)
				// Synchronize just the authored file as a checkout would.
				must(t, os.WriteFile(second.path, incoming, 0600))
				err := second.doc.Save()
				if !tc.conflict {
					must(t, err)
					got := second.saved(t)
					if !bytes.Equal(got, second.snapshot(t)) || bytes.Equal(got, local) || bytes.Equal(got, incoming) {
						t.Fatal("lost an independent change")
					}
					if merged != nil && !bytes.Equal(merged, got) {
						t.Fatalf("save order changed result: %s vs %s", merged, got)
					}
					merged = got
					continue
				}
				var conflict *document.Conflict
				if !errors.As(err, &conflict) || len(conflict.Fields) == 0 {
					t.Fatalf("missing conflict: %v", err)
				}
				for _, f := range conflict.Fields {
					if len(f.Base) == 0 || bytes.Equal(f.Ours, f.Theirs) {
						t.Fatalf("lost conflict inputs: %+v", f)
					}
				}
				// Dismiss the choice. A second save still requires a decision.
				if !errors.As(second.doc.Save(), &conflict) || !bytes.Equal(second.saved(t), incoming) ||
					!bytes.Equal(second.snapshot(t), local) || !second.doc.Dirty() {
					t.Fatal("dismissal lost a candidate")
				}
				conflict.Choose(merge.Ours)
				resolve := func() error {
					return document.SaveResolved([]*document.Document{second.doc}, map[*document.Document]document.Resolution{second.doc: conflict.Resolution})
				}
				if tc.name == "competing-field" {
					// A choice made before the first writer's next save has expired.
					must(t, move(parent, 9)(first.doc))
					must(t, first.doc.Save())
					fresh := first.saved(t)
					must(t, os.WriteFile(second.path, fresh, 0600))
					if !errors.As(resolve(), &conflict) || len(conflict.Resolution.Choices) != 0 ||
						!bytes.Equal(second.saved(t), fresh) || !bytes.Equal(second.snapshot(t), local) {
						t.Fatal("stale decision overwrote newer edits")
					}
					conflict.Choose(merge.Ours)
				}
				must(t, resolve())
				if !bytes.Equal(second.saved(t), local) || second.doc.Dirty() {
					t.Fatal("explicit decision lost local version")
				}
			}
		})
	}
}
