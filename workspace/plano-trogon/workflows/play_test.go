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
	"github.com/trogonengine/editor/project"
)

func TestTemporaryPlayEntity(t *testing.T) {
	for _, exit := range []string{"stop", "error", "panic"} {
		t.Run(exit, func(t *testing.T) {
			root := t.TempDir()
			for _, file := range []string{"marker.scene", "marker.scene.meta"} {
				data, err := os.ReadFile(filepath.Join(filepath.Dir(os.Getenv("GOWORK")), "editor-src/examples/minimal/scenes", file))
				must(t, err)
				must(t, os.WriteFile(filepath.Join(root, file), data, 0600))
			}
			app := core.NewApp(store.New())
			must(t, app.Start())
			defer func() { must(t, app.Shutdown()) }()
			scene, err := project.Open(app, root, "marker.scene", document.Recovery{})
			must(t, err)
			d := scene.Document
			actor := uuid.MustParse("1269395b-d83c-464f-8ce8-1c42d19b59be")
			original, err := d.Snapshot()
			must(t, err)
			must(t, d.Edit("Move", core.SetField(actor, world.TransformComponentID, 1, core.Vec3Value([3]float32{2, 0, 0}))))
			authored, err := d.Snapshot()
			must(t, err)
			temporary := uuid.NewV4()
			preview, err := scene.StartPreview(func(s world.Store, tick uint64) error {
				if tick == 1 {
					e, err := s.Spawn(temporary)
					if err != nil {
						return err
					}
					_, err = s.Add(e, world.TransformComponentID)
					return err
				}
				switch exit {
				case "panic":
					panic("preview script")
				case "error":
					return errors.New("preview script")
				}
				return nil
			})
			must(t, err)
			must(t, preview.Step())
			if _, ok := preview.Store().Lookup(temporary); !ok {
				t.Fatal("missing simulation entity")
			}
			if exit == "stop" {
				must(t, preview.Stop())
			} else if preview.Step() == nil || preview.Failure == nil {
				t.Fatal("missing preview failure")
			}
			if preview.World != nil || len(app.Worlds()) != 1 {
				t.Fatal("preview world leaked")
			}
			must(t, d.Save())
			saved, err := os.ReadFile(filepath.Join(root, "marker.scene"))
			must(t, err)
			if !bytes.Equal(saved, authored) {
				t.Fatalf("preview changed saved entities: %s", saved)
			}
			must(t, d.Undo())
			restored, err := d.Snapshot()
			must(t, err)
			if !bytes.Equal(restored, original) {
				t.Fatal("undo lost original position")
			}
			must(t, d.Close())
		})
	}
}
