package document

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"uuid"

	"github.com/trogonengine/trogon/foundation/core"
	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
	"github.com/trogonengine/trogon/foundation/core/contracts/world"
	"github.com/trogonengine/trogon/foundation/core/contracts/world/worldtest"
	"github.com/trogonengine/trogon/foundation/core/store"
)

type linksPlugin struct{ core.BasePlugin }

func (linksPlugin) ID() string                  { return "test.links" }
func (linksPlugin) Requires() []core.Capability { return []core.Capability{world.Capability} }
func (linksPlugin) Build(a *core.App) error {
	return world.Register(a, world.Define(gfx.DefaultScenePortal()), world.Define(worldtest.NewArrays()))
}

// TestKeepPlayNamedObjects: what is kept never names an object that only the
// copy had, in a field, a list or a new object. Together they get new IDs.
func TestKeepPlayNamedObjects(t *testing.T) {
	a := core.NewApp(store.NewPlugin(), linksPlugin{})
	must(t, a.Start())
	t.Cleanup(func() { must(t, a.Shutdown()) })
	root, id := t.TempDir(), worldtest.ID
	must(t, os.WriteFile(filepath.Join(root, "room.scene"), fmt.Appendf(nil, `{"schema_version":1,"entities":[{"id":"%s","components":{"world.transform":{},"gfx.portal":{},"worldtest.arrays":{}}}]}`, id(1)), 0600))
	d := openRoom(t, a, root, false)
	ws, err := d.Fork("copy")
	must(t, err)
	w, err := ws.Play("play")
	must(t, err)
	play, _ := world.StoreOf(w)
	for _, n := range []int{20, 21} {
		obj, err := play.Spawn(id(n))
		must(t, err)
		_, err = play.Add(obj, world.TransformComponentID)
		must(t, err)
		if n == 21 {
			p, err := play.Add(obj, gfx.ScenePortalComponentID)
			must(t, err)
			p.(*gfx.ScenePortal).Exit = id(20)
		}
	}
	exit := func(to uuid.UUID) core.Command {
		return core.SetField(id(1), gfx.ScenePortalComponentID, 3, core.UUIDValue(to))
	}
	list, err := core.NewArray(core.KindUUID, []core.Value{core.UUIDValue(id(1)), core.UUIDValue(id(20))})
	must(t, err)
	targets := core.SetField(id(1), worldtest.ArraysComponentID, 3, core.ArrayValue(list))

	before, rev := snapshot(t, d), d.Revision()
	for name, c := range map[string]PlayChanges{
		"field":      {Fields: []core.Command{exit(id(20))}},
		"list":       {Fields: []core.Command{targets}},
		"new object": {Spawned: []uuid.UUID{id(21)}},
	} {
		if _, err := d.KeepPlay(play, c); err == nil || !strings.Contains(err.Error(), "keep "+id(20).String()+" as well") {
			t.Errorf("%s: %v", name, err)
		}
	}
	if d.Revision() != rev || !bytes.Equal(before, snapshot(t, d)) {
		t.Fatal("a refused change was kept")
	}

	// An object of another scene is not the copy's.
	ids, err := d.KeepPlay(play, PlayChanges{Fields: []core.Command{exit(id(99))}})
	must(t, err)
	if len(ids) != 0 {
		t.Fatal(ids)
	}
	ids, err = d.KeepPlay(play, PlayChanges{Fields: []core.Command{exit(id(21)), targets}, Spawned: []uuid.UUID{id(20), id(21)}})
	must(t, err)
	read := func(e uuid.UUID, c core.ComponentID, f core.FieldID) core.Value {
		return readField(t, d.World(), core.FieldRef{Entity: e, Component: c, Field: f})
	}
	kept := read(id(1), worldtest.ArraysComponentID, 3).Array()
	if read(id(1), gfx.ScenePortalComponentID, 3).UUID() != ids[id(21)] || read(ids[id(21)], gfx.ScenePortalComponentID, 3).UUID() != ids[id(20)] ||
		kept.Len() != 2 || kept.At(0).UUID() != id(1) || kept.At(1).UUID() != ids[id(20)] {
		t.Fatalf("%s", snapshot(t, d))
	}
}
