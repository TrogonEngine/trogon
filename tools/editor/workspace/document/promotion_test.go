package document

import (
	"bytes"
	"errors"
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

var (
	redLamp   = core.Vec3Value([3]float32{1, 0, 0})
	blueLamp  = core.Vec3Value([3]float32{0, 0, 1})
	greenLamp = core.Vec3Value([3]float32{0, 1, 0})
)

func prefabRoom(t *testing.T) (*core.App, string, []core.FieldRef) {
	a := core.NewApp(store.NewPlugin(), labPlugin{})
	must(t, a.Start())
	t.Cleanup(func() { must(t, a.Shutdown()) })
	root := t.TempDir()
	write := func(name, data string) { must(t, os.WriteFile(filepath.Join(root, name), []byte(data), 0600)) }
	id := worldtest.ID
	meta := func(i int) string {
		return fmt.Sprintf(`{"schema_version":1,"guid":"%s","importer":"world.prefab"}`, id(i))
	}
	write("lamp.prefab.meta", meta(4))
	write("lamp.prefab", fmt.Sprintf(`{"schema_version":1,"entities":[{"id":"%s","components":{"gfx.light":{"color":[1,0,0],"intensity":3},"custom.payload":{"x":7},"world.transform":{}}}]}`, partID))
	write("group.prefab.meta", meta(6))
	write("group.prefab", fmt.Sprintf(`{"schema_version":1,"entities":[],"instances":[{"id":"%s","prefab":"%s"}]}`, id(7), prefabID))
	write("room.scene", fmt.Sprintf(`{"schema_version":1,"entities":[],"instances":[
 {"id":"%s","prefab":"%s"},
 {"id":"%s","prefab":"%s","overrides":[{"entity":"%s","component":"gfx.light","field":"color","value":[0,1,0]}]},
 {"id":"%s","prefab":"%s"}]}`, instID, prefabID, id(8), prefabID, partID, id(9), id(6)))
	write("hall.scene", fmt.Sprintf(`{"schema_version":1,"entities":[],"instances":[{"id":"%s","prefab":"%s"}]}`, id(10), prefabID))
	var refs []core.FieldRef
	for _, i := range []int{3, 8, 9, 10} {
		local := partID
		if i == 9 {
			local = world.SubID(id(7), local)
		}
		refs = append(refs, core.SetField(world.SubID(id(i), local), gfx.SceneLightComponentID, 2, blueLamp).Field)
	}
	return a, root, refs
}

func assertLamp(t *testing.T, d *Document, r core.FieldRef, base, value core.Value, overridden bool) {
	t.Helper()
	f, ok := d.PrefabField(r)
	if !ok || !f.Editable || f.Base != base || f.Resolved != value || f.Overridden != overridden || overridden && f.Local != value || !overridden && f.Local != (core.Value{}) {
		t.Fatalf("unexpected prefab field %+v, ok %v", f, ok)
	}
}

func editLamp(t *testing.T, d *Document, r core.FieldRef) Promotion {
	t.Helper()
	must(t, d.Edit("blue", core.SetField(r.Entity, r.Component, r.Field, blueLamp)))
	p, err := d.ReviewPromotion(r)
	must(t, err)
	return p
}

func TestPrefabPromotion(t *testing.T) {
	a, root, refs := prefabRoom(t)
	path := filepath.Join(root, "lamp.prefab")
	initial, err := os.ReadFile(path)
	must(t, err)
	d := openRoom(t, a, root, false)
	p := editLamp(t, d, refs[0])
	if len(p.Instances) != 4 || p.Path != "lamp.prefab" {
		t.Fatal(p)
	}
	for _, v := range p.Instances {
		t.Logf("%s %s %s -> %s selected=%t", v.Scene, v.Entity, world.AppendJSONValue(nil, v.Before), world.AppendJSONValue(nil, v.After), v.Selected)
		if v.Entity == refs[1].Entity {
			if v.Before != greenLamp || v.After != greenLamp {
				t.Fatal("exception lost")
			}
		} else if v.After != blueLamp {
			t.Fatal("incomplete impact")
		}
	}
	assertLamp(t, d, refs[0], redLamp, blueLamp, true)
	assertLamp(t, d, refs[2], redLamp, redLamp, false)
	must(t, d.Promote(p))
	assertLamp(t, d, refs[0], blueLamp, blueLamp, false)
	assertLamp(t, d, refs[1], blueLamp, greenLamp, true)
	assertLamp(t, d, refs[2], blueLamp, blueLamp, false)
	if got, _ := os.ReadFile(path); !bytes.Equal(got, initial) {
		t.Fatal("source changed before save")
	}
	must(t, d.Save())
	must(t, d.Close())
	data, err := os.ReadFile(path)
	must(t, err)
	if !bytes.Contains(data, []byte("custom.payload")) || bytes.Equal(initial, data) {
		t.Fatal("wrong source edit")
	}
	d = openRoom(t, a, root, false)
	assertLamp(t, d, refs[0], blueLamp, blueLamp, false)
	assertLamp(t, d, refs[2], blueLamp, blueLamp, false)
	peer, err := Open(a, root, "hall.scene", false)
	must(t, err)
	assertLamp(t, peer, refs[3], blueLamp, blueLamp, false)
	must(t, Navigate([]*Document{d, peer}, false))
	assertLamp(t, d, refs[0], redLamp, blueLamp, true)
	assertLamp(t, d, refs[1], redLamp, greenLamp, true)
	assertLamp(t, d, refs[2], redLamp, redLamp, false)
	assertLamp(t, peer, refs[3], redLamp, redLamp, false)
	must(t, SaveAll([]*Document{peer, d}))
	if got, _ := os.ReadFile(path); !bytes.Equal(initial, got) {
		t.Fatal("undo did not restore source bytes")
	}
	must(t, d.Close())
	d = openRoom(t, a, root, false)
	must(t, d.Redo())
	assertLamp(t, peer, refs[3], blueLamp, blueLamp, false)
	must(t, d.Revert(refs[1]))
	assertLamp(t, d, refs[1], blueLamp, blueLamp, false)
	must(t, d.Undo())
	assertLamp(t, d, refs[1], blueLamp, greenLamp, true)
	must(t, d.Save())
	must(t, peer.Close())
	must(t, d.Close())
}

func TestPrefabRecoveryAndVariant(t *testing.T) {
	a, root, refs := prefabRoom(t)
	d := openRoom(t, a, root, false)
	p := editLamp(t, d, refs[2])
	if p.Path != "group.prefab" || len(p.Instances) != 1 {
		t.Fatal(p)
	}
	must(t, d.Promote(p))
	must(t, d.Close())
	d = openRoom(t, a, root, true)
	assertLamp(t, d, refs[0], redLamp, redLamp, false)
	assertLamp(t, d, refs[2], blueLamp, blueLamp, false)
	must(t, d.Save())
	must(t, d.Close())
	d = openRoom(t, a, root, false)
	must(t, d.Undo())
	assertLamp(t, d, refs[2], redLamp, blueLamp, true)
	must(t, d.Close())
}

func TestPrefabStaleReview(t *testing.T) {
	a, root, refs := prefabRoom(t)
	d := openRoom(t, a, root, false)
	p := editLamp(t, d, refs[0])
	must(t, os.Rename(filepath.Join(root, "hall.scene"), filepath.Join(root, "other.scene")))
	if err := d.Promote(p); !errors.Is(err, ErrExternal) {
		t.Fatal(err)
	}
	assertLamp(t, d, refs[0], redLamp, blueLamp, true)
	p, err := d.ReviewPromotion(refs[0])
	must(t, err)
	must(t, d.Promote(p))
	source := filepath.Join(root, "lamp.prefab")
	must(t, os.WriteFile(source, []byte("external edit"), 0600))
	if err := d.Save(); !errors.Is(err, ErrExternal) {
		t.Fatal(err)
	}
	if now, _ := os.ReadFile(source); string(now) != "external edit" {
		t.Fatal("overwrote source")
	}
	must(t, d.Close())
}

func TestPrefabMissing(t *testing.T) {
	a, root, _ := prefabRoom(t)
	original, _ := os.ReadFile(filepath.Join(root, "room.scene"))
	must(t, os.Rename(filepath.Join(root, "lamp.prefab"), filepath.Join(root, "missing")))
	if _, err := Open(a, root, "room.scene", false); err == nil || !strings.Contains(err.Error(), prefabID.String()) {
		t.Fatal(err)
	}
	if now, _ := os.ReadFile(filepath.Join(root, "room.scene")); !bytes.Equal(now, original) || len(a.Worlds()) != 0 {
		t.Fatal("lost scene or leaked edit world")
	}
}

func TestPrefabInterruptedSave(t *testing.T) {
	for _, scenePublished := range []bool{false, true} {
		t.Run(fmt.Sprint("scene=", scenePublished), func(t *testing.T) {
			a, root, refs := prefabRoom(t)
			d := openRoom(t, a, root, false)
			must(t, d.Promote(editLamp(t, d, refs[0])))
			w := d.prefabWrites[prefabID]
			scene := snapshot(t, d)
			must(t, d.Close())
			// Stop between publishing the source, the scene and the commit marker.
			must(t, w.publish())
			if scenePublished {
				must(t, os.WriteFile(filepath.Join(root, "room.scene"), scene, 0600))
			}
			d = openRoom(t, a, root, true)
			assertLamp(t, d, refs[0], blueLamp, blueLamp, false)
			assertLamp(t, d, refs[2], blueLamp, blueLamp, false)
			if len(d.prefabWrites) != 0 || d.Dirty() == scenePublished {
				t.Fatal("wrong publication state", len(d.prefabWrites), d.Dirty())
			}
			must(t, d.Save())
			must(t, d.Undo())
			must(t, d.Save())
			got, err := os.ReadFile(w.path)
			must(t, err)
			if !bytes.Equal(got, w.before) {
				t.Fatal("incorrect recovered source")
			}
			must(t, d.Close())
		})
	}
}

func TestPrefabMatchingOverride(t *testing.T) {
	a, root, refs := prefabRoom(t)
	d := openRoom(t, a, root, false)
	peer, err := Open(a, root, "hall.scene", false)
	must(t, err)
	editLamp(t, peer, refs[3])
	p := editLamp(t, d, refs[0])
	must(t, d.Promote(p))
	assertLamp(t, peer, refs[3], blueLamp, blueLamp, true)
	must(t, SaveAll([]*Document{d, peer}))
	must(t, peer.Close())
	peer, err = Open(a, root, "hall.scene", false)
	must(t, err)
	assertLamp(t, peer, refs[3], blueLamp, blueLamp, true)
	must(t, d.Undo())
	assertLamp(t, peer, refs[3], redLamp, blueLamp, true)
	must(t, d.Save())
	must(t, peer.Close())
	must(t, d.Close())
}

func TestPrefabWorkspaceSource(t *testing.T) {
	a, root, refs := prefabRoom(t)
	d := openRoom(t, a, root, false)
	ws, err := d.Fork("ws:prefab")
	must(t, err)
	defer ws.Discard()
	ref := refs[0]
	_, err = ws.World().Commands().Apply(&core.Batch{Author: core.Author{Kind: core.AuthorAgent, ID: 1}, Commands: []core.Command{core.SetField(ref.Entity, ref.Component, ref.Field, blueLamp)}})
	must(t, err)
	path := filepath.Join(root, "lamp.prefab")
	old, err := os.ReadFile(path)
	must(t, err)
	must(t, os.WriteFile(path, bytes.Replace(old, []byte("[1,0,0]"), []byte("[0,1,0]"), 1), 0600))
	_, err = d.Merge(ws, Batch{AgentID: "artist", SessionID: 1, IdempotencyKey: "review"})
	if !errors.Is(err, ErrExternal) || d.Dirty() {
		t.Fatal("stale merge", err)
	}
	assertLamp(t, d, ref, redLamp, redLamp, false)
	must(t, d.Close())
}

func TestPrefabInterruptedUndo(t *testing.T) {
	a, root, refs := prefabRoom(t)
	d := openRoom(t, a, root, false)
	must(t, d.Promote(editLamp(t, d, refs[0])))
	ref := refs[0]
	must(t, d.Edit("green", core.SetField(ref.Entity, ref.Component, ref.Field, greenLamp)))
	p, err := d.ReviewPromotion(ref)
	must(t, err)
	must(t, d.Promote(p))
	w := d.prefabWrites[prefabID]
	must(t, d.Close())
	must(t, w.publish())
	d = openRoom(t, a, root, true)
	assertLamp(t, d, refs[2], greenLamp, greenLamp, false)
	must(t, d.Save())
	must(t, d.Undo())
	w = d.prefabWrites[prefabID]
	must(t, d.Close())
	must(t, w.publish())
	d = openRoom(t, a, root, true)
	assertLamp(t, d, refs[0], blueLamp, greenLamp, true)
	assertLamp(t, d, refs[2], blueLamp, blueLamp, false)
	must(t, d.Save())
	must(t, d.Close())
}

// A promotion is saved even when the scene holds no prefab any more.
func TestPromotionWithoutInstances(t *testing.T) {
	a, root, refs := prefabRoom(t)
	d, err := Open(a, root, "hall.scene", false)
	must(t, err)
	room := openRoom(t, a, root, false)
	docs := []*Document{d, room}
	path := filepath.Join(root, "lamp.prefab")
	initial := readPart(t, path)
	must(t, d.Promote(editLamp(t, d, refs[3])))
	promoted := d.prefabWrites[prefabID].after
	_, err = d.Delete([]uuid.UUID{refs[3].Entity})
	must(t, err)
	must(t, SaveAll(docs))
	if !bytes.Equal(readPart(t, path), promoted) {
		t.Fatal("the promoted value was not written")
	}
	must(t, room.Edit("bright", core.SetField(refs[1].Entity, refs[1].Component, 3, core.Float32Value(9))))
	must(t, SaveAll(docs))
	for range 3 {
		must(t, Navigate(docs, false))
	}
	must(t, SaveAll(docs))
	if !bytes.Equal(readPart(t, path), initial) {
		t.Fatal("undo did not restore the prefab")
	}
}

// Closing a scene takes the promotion it did not save out of the others.
func TestPromotionClosedUnsaved(t *testing.T) {
	for _, discard := range []bool{true, false} {
		t.Run(fmt.Sprint("discard=", discard), func(t *testing.T) {
			a, root, refs := prefabRoom(t)
			room := openRoom(t, a, root, false)
			hall, err := Open(a, root, "hall.scene", false)
			must(t, err)
			must(t, room.Promote(editLamp(t, room, refs[0])))
			bright := core.SetField(refs[3].Entity, refs[3].Component, 3, core.Float32Value(9))
			must(t, hall.Edit("bright", bright))
			assertLamp(t, hall, refs[3], blueLamp, blueLamp, false)
			if discard {
				must(t, DiscardChanges(room))
			}
			must(t, room.Close())
			assertLamp(t, hall, refs[3], redLamp, redLamp, false)
			must(t, hall.CheckPrefabs())
			must(t, SaveAll([]*Document{hall}))
			if f, _ := hall.PrefabField(bright.Field); f.Resolved != bright.Value {
				t.Fatal("lost the edit of the other scene", f.Resolved)
			}
			room = openRoom(t, a, root, true)
			if discard {
				assertLamp(t, room, refs[0], redLamp, redLamp, false)
				return
			}
			assertLamp(t, hall, refs[3], blueLamp, blueLamp, false)
			must(t, SaveAll([]*Document{hall, room}))
		})
	}
}

// A save that stopped after writing the prefab is recovered in any order of
// the scenes: one that opens first already holds the promoted value.
func TestInterruptedPromotionOrder(t *testing.T) {
	for published := 1; published < 3; published++ {
		t.Run(fmt.Sprint(published), func(t *testing.T) {
			a, root, refs := prefabRoom(t)
			hall, err := Open(a, root, "hall.scene", false)
			must(t, err)
			room := openRoom(t, a, root, false)
			must(t, hall.Promote(editLamp(t, hall, refs[3])))
			stopSave(t, published, room, hall)

			b := core.NewApp(store.NewPlugin(), labPlugin{})
			must(t, b.Start())
			t.Cleanup(func() { must(t, b.Shutdown()) })
			room = openRoom(t, b, root, true)
			hall, err = Open(b, root, "hall.scene", true)
			must(t, err)
			assertLamp(t, room, refs[0], blueLamp, blueLamp, false)
			assertLamp(t, room, refs[1], blueLamp, greenLamp, true)
			assertLamp(t, hall, refs[3], blueLamp, blueLamp, false)
			docs := []*Document{room, hall}
			must(t, SaveAll(docs))
			must(t, Navigate(docs, false))
			assertLamp(t, room, refs[0], redLamp, redLamp, false)
			must(t, SaveAll(docs))
		})
	}
}

// Undo gives a field back as it was, overridden or inherited, also where the
// override held the same value as the prefab.
func TestUndoKeepsOverrides(t *testing.T) {
	a, root, refs := prefabRoom(t)
	d := openRoom(t, a, root, false)
	set := func(d *Document, r core.FieldRef, v ...core.Value) {
		t.Helper()
		var cmds []core.Command
		for _, v := range v {
			cmds = append(cmds, core.SetField(r.Entity, r.Component, r.Field, v))
		}
		must(t, d.Edit("color", cmds...))
	}
	states := [][]byte{snapshot(t, d)}
	step := func() { states = append(states, snapshot(t, d)) }
	set(d, refs[0], redLamp, greenLamp)
	step()
	p, err := d.ReviewPromotion(refs[0])
	must(t, err)
	must(t, d.Promote(p))
	assertLamp(t, d, refs[1], greenLamp, greenLamp, true)
	step()
	set(d, refs[1], blueLamp, redLamp)
	step()
	must(t, d.Revert(refs[1]))
	assertLamp(t, d, refs[1], greenLamp, greenLamp, false)
	step()
	walk := func(what string) {
		t.Helper()
		for i := len(states) - 2; i >= 0; i-- {
			must(t, d.Undo())
			if got := snapshot(t, d); !bytes.Equal(got, states[i]) {
				t.Fatalf("%s: undo to step %d:\n%s\nwant\n%s", what, i, got, states[i])
			}
		}
		if what == "live" && d.Dirty() {
			t.Fatal("dirty at the start")
		}
		for i := 1; i < len(states); i++ {
			must(t, d.Redo())
			if got := snapshot(t, d); !bytes.Equal(got, states[i]) {
				t.Fatalf("%s: redo to step %d:\n%s\nwant\n%s", what, i, got, states[i])
			}
		}
	}
	walk("live")
	must(t, d.Close())
	d = openRoom(t, a, root, true)
	walk("recovered")
	must(t, d.Save())
	must(t, d.Close())
	d = openRoom(t, a, root, false)
	walk("saved")
	must(t, d.Close())
}

// Replay keeps an override that a promotion of another scene matches by now,
// and an undo gives a field what the prefab holds by now.
func TestReplayedOverrideMatchesPromotion(t *testing.T) {
	a, root, refs := prefabRoom(t)
	hall, err := Open(a, root, "hall.scene", false)
	must(t, err)
	editLamp(t, hall, refs[3])
	room := openRoom(t, a, root, false)
	must(t, room.Promote(editLamp(t, room, refs[0])))
	must(t, hall.Close())
	hall, err = Open(a, root, "hall.scene", true)
	must(t, err)
	assertLamp(t, hall, refs[3], blueLamp, blueLamp, true)
	must(t, hall.Undo())
	assertLamp(t, hall, refs[3], blueLamp, blueLamp, false)
	must(t, hall.Redo())
	assertLamp(t, hall, refs[3], blueLamp, blueLamp, true)
	must(t, hall.Undo())
	must(t, DiscardChanges(room))
	must(t, room.Close())
	assertLamp(t, hall, refs[3], redLamp, redLamp, false)
	if hall.Dirty() {
		t.Fatal("dirty after undoing everything")
	}
}
