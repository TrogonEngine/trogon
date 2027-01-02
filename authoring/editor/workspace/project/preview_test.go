package project_test

import (
	"crypto/sha256"
	"errors"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"uuid"

	"github.com/trogonengine/trogon/authoring/editor/workspace/document"
	"github.com/trogonengine/trogon/authoring/editor/workspace/project"
	"github.com/trogonengine/trogon/foundation/core"
	"github.com/trogonengine/trogon/foundation/core/contracts/world"
)

// files reads every file under dir, such as a project's journals.
func files(t *testing.T, dir string) map[string]string {
	t.Helper()
	out := map[string]string{}
	err := filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		data, err := os.ReadFile(p)
		out[p] = string(data)
		return err
	})
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		t.Fatal(err)
	}
	return out
}

// TestPreviewIsolation changes the running copy and then ends it by Stop,
// by a step error and by a step panic. Each leaves the authored digest,
// revision, undo history and journal as they were, and the document
// accepts edits again.
func TestPreviewIsolation(t *testing.T) {
	for _, exit := range []string{"stop", "error", "panic"} {
		t.Run(exit, func(t *testing.T) {
			app, root, _ := fixture(t)
			scene, err := project.Open(app, root, "test.scene", document.Recovery{})
			must(t, err)
			defer func() { must(t, scene.Document.Close()) }()
			doc := scene.Document
			id := uuid.MustParse(entity)
			must(t, doc.Edit("move", core.SetField(id, world.TransformComponentID, 1, core.Vec3Value([3]float32{2, 0, 0}))))
			digest := func() [32]byte {
				t.Helper()
				data, err := doc.Snapshot()
				must(t, err)
				return sha256.Sum256(data)
			}
			authored, revision, journal := digest(), doc.Revision(), files(t, filepath.Join(root, ".engine"))
			if len(journal) == 0 {
				t.Fatal("the edit wrote no journal")
			}

			p, err := scene.StartPreview(func(st world.Store, tick uint64) error {
				e, _ := st.Lookup(id)
				st.Get(e, world.TransformComponentID).(*world.Transform).Position[0] += 1
				if _, err := st.Spawn(uuid.NewV4()); err != nil {
					return err
				}
				switch {
				case tick == 3 && exit == "error":
					return errors.New("door script failed")
				case tick == 3 && exit == "panic":
					panic("door script fault")
				}
				return nil
			})
			must(t, err)
			w := p.World
			for range 2 {
				must(t, p.Step())
			}
			e, _ := p.Store().Lookup(id)
			if x := p.Store().Get(e, world.TransformComponentID).(*world.Transform).Position[0]; x != 4 || p.Store().Len() != 3 {
				t.Fatal("preview did not run", x, p.Store().Len())
			}
			if exit == "stop" {
				must(t, p.Stop())
				must(t, p.Stop())
			} else {
				err := p.Step()
				want := map[string]string{"error": "door script failed", "panic": "door script fault"}[exit]
				if err == nil || p.Failure == nil || !strings.Contains(err.Error(), "preview tick 3") || !strings.Contains(err.Error(), want) {
					t.Fatal("failure not reported", err)
				}
				if exit == "panic" && !strings.Contains(p.Failure.Error(), "goroutine") {
					t.Fatal("panic without its stack", p.Failure)
				}
				if !errors.Is(p.Step(), p.Failure) || p.Tick != 2 {
					t.Fatal("a failed preview kept running")
				}
			}
			if w.Alive() || p.World != nil || len(app.Worlds()) != 1 {
				t.Fatal("running copy survived", len(app.Worlds()))
			}
			if digest() != authored || doc.Revision() != revision || !maps.Equal(files(t, filepath.Join(root, ".engine")), journal) {
				t.Fatal("preview reached the authored scene or its journal")
			}
			must(t, doc.Undo())
			must(t, doc.Redo())
			if digest() != authored {
				t.Fatal("undo history changed")
			}
			must(t, doc.Edit("move", core.SetField(id, world.TransformComponentID, 1, core.Vec3Value([3]float32{3, 0, 0}))))
			if digest() == authored {
				t.Fatal("document stopped accepting edits")
			}
		})
	}
}
