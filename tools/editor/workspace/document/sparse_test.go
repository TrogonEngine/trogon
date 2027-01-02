package document

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"

	"github.com/trogonengine/trogon/foundation/core"
	"github.com/trogonengine/trogon/foundation/core/contracts/world"
)

func TestSparseFieldHistory(t *testing.T) {
	for _, explicit := range []bool{false, true} {
		name := "omitted"
		if explicit {
			name = "explicit"
		}
		t.Run(name, func(t *testing.T) {
			a, root, scene := fixture(t)
			if !explicit {
				scene = bytes.Replace(scene, []byte(",\n          \"scale\": [1, 1, 1]"), nil, 1)
				must(t, os.WriteFile(filepath.Join(root, "room.scene"), scene, 0600))
			}
			d := openRoom(t, a, root, false)
			initial := snapshot(t, d)
			if bytes.Contains(initial, []byte(`"scale": [1, 1, 1]`)) != explicit {
				t.Fatal("invalid fixture")
			}
			scale := func(v float32) core.Command {
				return core.SetField(move(0).Field.Entity, world.TransformComponentID, 3, core.Vec3Value([3]float32{v, v, v}))
			}
			must(t, d.Edit("resize", scale(2), scale(4)))
			changed := snapshot(t, d)
			must(t, d.Save())
			must(t, d.Close())
			d = openRoom(t, a, root, false)
			must(t, d.Undo())
			if !bytes.Equal(snapshot(t, d), initial) {
				t.Fatal("undo after save and reopen changed field presence")
			}
			must(t, d.Close())
			d = openRoom(t, a, root, true)
			if !bytes.Equal(snapshot(t, d), initial) {
				t.Fatal("recovery of undo changed field presence")
			}
			must(t, d.Redo())
			if !bytes.Equal(snapshot(t, d), changed) {
				t.Fatal("redo changed saved scene")
			}
			must(t, d.Undo())
			must(t, d.Edit("unrelated", move(42)))
			if bytes.Contains(snapshot(t, d), []byte(`"scale": [1, 1, 1]`)) != explicit {
				t.Fatal("unrelated edit changed field presence")
			}
			must(t, d.Save())
			must(t, d.Close())
			d = openRoom(t, a, root, false)
			must(t, d.Undo())
			if !bytes.Equal(snapshot(t, d), initial) {
				t.Fatal("branch lost intent")
			}
			must(t, d.Close())
		})
	}
}
