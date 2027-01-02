package document

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
	"uuid"

	"github.com/trogonengine/trogon/foundation/core"
	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
	"github.com/trogonengine/trogon/foundation/core/contracts/world"
	"github.com/trogonengine/trogon/foundation/core/contracts/world/worldtest"
	"github.com/trogonengine/trogon/foundation/core/store"
)

type labPlugin struct{ core.BasePlugin }

func (labPlugin) ID() string                  { return "test.lab" }
func (labPlugin) Requires() []core.Capability { return []core.Capability{world.Capability} }
func (labPlugin) Build(a *core.App) error {
	return world.Register(a, world.Define(gfx.SceneLight{}), world.Define(worldtest.Body{}))
}

var (
	lampID   = worldtest.ID(1)
	bodyID   = worldtest.ID(2)
	instID   = worldtest.ID(3)
	prefabID = worldtest.ID(4)
	partID   = worldtest.ID(5)
)

func lampIntensity(v float32) core.Command {
	return core.SetField(lampID, gfx.SceneLightComponentID, 3, core.Float32Value(v))
}

// labRoom opens a room with a lamp, a body and one prefab instance. The
// prefab source reads *prefab, so a test can change the prefab's document.
func labRoom(t *testing.T, prefab *string) *Document {
	t.Helper()
	a := core.NewApp(store.NewPlugin(), labPlugin{})
	must(t, a.Start())
	t.Cleanup(func() { must(t, a.Shutdown()) })
	root := t.TempDir()
	scene := fmt.Sprintf(`{"schema_version":1,"entities":[
		{"id":"%s","components":{"gfx.light":{"intensity":1,"range":4},"world.transform":{"position":[0,2,0],"rotation":[0,0,0,1],"scale":[1,1,1]}}},
		{"id":"%s","components":{"worldtest.body":{"position":[0,0,0],"mass":2},"world.transform":{"position":[0,0,0],"rotation":[0,0,0,1],"scale":[1,1,1]}}}
	],"instances":[{"id":"%s","prefab":"%s"}]}`, lampID, bodyID, instID, prefabID)
	must(t, os.WriteFile(filepath.Join(root, "room.scene"), []byte(scene), 0600))
	types := (*world.Types)(nil)
	src := func(g uuid.UUID) (*world.Scene, bool) {
		if g != prefabID {
			return nil, false
		}
		if types == nil {
			st, _ := world.StoreOf(a.Worlds()[0])
			types = st.Types()
		}
		sc, err := world.ParseScene([]byte(*prefab), types, nil)
		return sc, err == nil
	}
	d, err := OpenWithPrefabs(a, root, "room.scene", Recovery{}, src)
	must(t, err)
	return d
}

func prefabDoc(x float32) string {
	return fmt.Sprintf(`{"schema_version":1,"entities":[{"id":"%s","components":{"world.transform":{"position":[%g,0,0],"rotation":[0,0,0,1],"scale":[1,1,1]}}}]}`, partID, x)
}

func snapshot(t *testing.T, d *Document) []byte {
	t.Helper()
	b, err := d.Snapshot()
	must(t, err)
	return b
}

func readField(t *testing.T, w *core.World, ref core.FieldRef) core.Value {
	t.Helper()
	st, _ := world.StoreOf(w)
	v, err := st.(core.CommandTarget).ReadField(ref)
	must(t, err)
	return v
}

// TestWorkspaceForkAt10k forks a 10,000-entity room within the Stage A
// budget and leaves the edit world as it was.
func TestWorkspaceForkAt10k(t *testing.T) {
	a := core.NewApp(store.NewPlugin())
	must(t, a.Start())
	t.Cleanup(func() { must(t, a.Shutdown()) })
	root := t.TempDir()
	var b strings.Builder
	b.WriteString(`{"schema_version":1,"entities":[`)
	for i := range 10_000 {
		if i > 0 {
			b.WriteByte(',')
		}
		fmt.Fprintf(&b, `{"id":"%s","components":{"world.transform":{"position":[%d,0,0],"rotation":[0,0,0,1],"scale":[1,1,1]}}}`, worldtest.ID(i+1), i)
	}
	b.WriteString(`]}`)
	must(t, os.WriteFile(filepath.Join(root, "big.scene"), []byte(b.String()), 0600))
	d, err := Open(a, root, "big.scene", false)
	must(t, err)
	before, rev := snapshot(t, d), d.Revision()

	start := time.Now()
	ws, err := d.Fork("ws:big")
	took := time.Since(start)
	must(t, err)
	t.Logf("fork of 10,000 entities took %s", took)
	if !raceEnabled && took > 250*time.Millisecond {
		t.Fatalf("fork took %s, budget 250ms", took)
	}
	st, _ := world.StoreOf(ws.World())
	if st.Len() != 10_000 {
		t.Fatal("workspace has", st.Len(), "entities")
	}
	move := core.SetField(worldtest.ID(7), world.TransformComponentID, 1, core.Vec3Value([3]float32{99, 0, 0}))
	_, err = ws.World().Commands().Apply(&core.Batch{Author: core.Author{Kind: core.AuthorAgent, ID: 1}, Commands: []core.Command{move}})
	must(t, err)
	play, err := ws.Play("ws:big:play")
	must(t, err)
	must(t, a.DestroyWorld(play))
	if d.Revision() != rev || !bytes.Equal(snapshot(t, d), before) || d.Dirty() {
		t.Fatal("fork or workspace edits touched the edit world")
	}
	cmds, structural, err := ws.Diff()
	must(t, err)
	if len(cmds) != 1 || cmds[0].Field != move.Field || len(structural) != 0 {
		t.Fatal("diff", cmds, structural)
	}
	must(t, ws.Discard())
	if len(a.Worlds()) != 1 {
		t.Fatal("workspace worlds left behind", len(a.Worlds()))
	}
}

// TestWorkspaceMergeAuthoredChanges is the Stage A acceptance for
// authored-change filtering: edit one lamp, simulate 120 ticks with a
// moving body, merge, and only the lamp changed, as one attributed step.
func TestWorkspaceMergeAuthoredChanges(t *testing.T) {
	prefab := prefabDoc(1)
	d := labRoom(t, &prefab)
	before := snapshot(t, d)
	ws, err := d.Fork("ws:1")
	must(t, err)
	defer ws.Discard()
	_, err = ws.World().Commands().Apply(&core.Batch{Author: core.Author{Kind: core.AuthorAgent, ID: 1}, Commands: []core.Command{lampIntensity(7)}})
	must(t, err)

	play, err := ws.Play("ws:1:play")
	must(t, err)
	pst, _ := world.StoreOf(play)
	e, ok := pst.Lookup(bodyID)
	if !ok {
		t.Fatal("body missing from the play copy")
	}
	for tick := range 120 {
		tr := pst.Get(e, world.TransformComponentID).(*world.Transform)
		tr.Position[0] += 0.05
		body := pst.Get(e, worldtest.BodyComponentID).(*worldtest.Body)
		body.Position = tr.Position
		body.Health = float32(tick)
	}
	if got := readField(t, play, core.FieldRef{Entity: bodyID, Component: world.TransformComponentID, Field: 1}); got.Vec3()[0] < 5.9 {
		t.Fatal("body did not move in the play copy", got)
	}
	must(t, d.w.App().DestroyWorld(play))

	cmds, structural, err := ws.Diff()
	must(t, err)
	if len(cmds) != 1 || cmds[0].Field != lampIntensity(0).Field || len(structural) != 0 {
		t.Fatal("diff is more than the lamp", cmds, structural)
	}
	var author core.Author
	d.World().Commands().OnResult(func(r *core.BatchResult) { author = r.Author })
	res, err := d.Merge(ws, Batch{AgentID: "a", IdempotencyKey: "merge-1", SessionID: 1})
	must(t, err)
	if res.Revision == 0 || author != (core.Author{Kind: core.AuthorAgent, ID: 1}) {
		t.Fatal(res, author)
	}
	if got := readField(t, d.World(), lampIntensity(0).Field); got.Float32() != 7 {
		t.Fatal("lamp not merged", got)
	}
	body := core.FieldRef{Entity: bodyID, Component: world.TransformComponentID, Field: 1}
	if got := readField(t, d.World(), body); got.Vec3() != [3]float32{} {
		t.Fatal("simulated motion reached the document", got)
	}
	again, err := d.Merge(ws, Batch{AgentID: "a", IdempotencyKey: "merge-1", SessionID: 1})
	must(t, err)
	if !again.Replayed || again.Revision != res.Revision {
		t.Fatal("retry of the merge was not idempotent", again)
	}
	must(t, d.Undo())
	if !bytes.Equal(snapshot(t, d), before) {
		t.Fatal("merge was not one undo step")
	}
}

func mergeConflicts(t *testing.T, err error) []MergeConflict {
	t.Helper()
	var mc *MergeConflictError
	if core.CodeOf(err) != core.CodeConflict || !errors.As(err, &mc) {
		t.Fatal("want a merge conflict, got", err)
	}
	return mc.Conflicts
}

// TestWorkspaceMergeStalePrefab rejects the whole merge when a prefab the
// room instantiates changed since the fork.
func TestWorkspaceMergeStalePrefab(t *testing.T) {
	prefab := prefabDoc(1)
	d := labRoom(t, &prefab)
	ws, err := d.Fork("ws:1")
	must(t, err)
	defer ws.Discard()
	_, err = ws.World().Commands().Apply(&core.Batch{Author: core.Author{Kind: core.AuthorAgent, ID: 1}, Commands: []core.Command{lampIntensity(7)}})
	must(t, err)
	before := snapshot(t, d)
	prefab = prefabDoc(2)
	_, err = d.Merge(ws, Batch{AgentID: "a", IdempotencyKey: "m", SessionID: 1})
	got := mergeConflicts(t, err)
	if len(got) != 1 || got[0].Reason != "prefab" || got[0].Prefab != prefabID {
		t.Fatal(got)
	}
	if !bytes.Equal(snapshot(t, d), before) || d.Dirty() {
		t.Fatal("a refused merge changed the document")
	}
	prefab = prefabDoc(1)
	_, err = d.Merge(ws, Batch{AgentID: "a", IdempotencyKey: "m", SessionID: 1})
	must(t, err)
}

// TestWorkspaceMergeConflicts lists every entity the editor changed since
// the fork, every reference to a vanished entity and every structural
// change, and applies nothing.
func TestWorkspaceMergeConflicts(t *testing.T) {
	prefab := prefabDoc(1)
	d := labRoom(t, &prefab)
	ws, err := d.Fork("ws:1")
	must(t, err)
	defer ws.Discard()
	target := core.SetField(bodyID, worldtest.BodyComponentID, 5, core.UUIDValue(worldtest.ID(99)))
	_, err = ws.World().Commands().Apply(&core.Batch{Author: core.Author{Kind: core.AuthorAgent, ID: 1}, Commands: []core.Command{lampIntensity(7), target}})
	must(t, err)
	must(t, d.Edit("dim", lampIntensity(0.5)))
	before := snapshot(t, d)
	_, err = d.Merge(ws, Batch{AgentID: "a", IdempotencyKey: "m", SessionID: 1})
	got := mergeConflicts(t, err)
	want := []MergeConflict{{Entity: lampID, Reason: "changed"}}
	if len(got) != len(want) || got[0] != want[0] {
		t.Fatal(got)
	}
	if !bytes.Equal(snapshot(t, d), before) {
		t.Fatal("a refused merge changed the document")
	}
	if _, err := d.Merge(ws, Batch{AgentID: "a", IdempotencyKey: "m2", SessionID: 1}); err == nil {
		t.Fatal("merged over the editor's change")
	}
}

// TestWorkspaceSimCopy: the simulation's play copy is step-only, kept while
// the authored layer is unchanged, remade after it changed, and destroyed
// with the workspace.
func TestWorkspaceSimCopy(t *testing.T) {
	prefab := prefabDoc(1)
	d := labRoom(t, &prefab)
	ws, err := d.Fork("ws:1")
	must(t, err)
	sim, fresh, err := ws.Sim("ws:1~sim", 0)
	must(t, err)
	if !fresh || !sim.StepOnly() || sim.Mode() != core.WorldPlay {
		t.Fatal("sim copy", fresh, sim.StepOnly(), sim.Mode())
	}
	again, fresh, err := ws.Sim("ws:1~sim", 0)
	must(t, err)
	if again != sim || fresh {
		t.Fatal("an unchanged workspace remade its sim copy")
	}
	_, err = ws.World().Commands().Apply(&core.Batch{Author: core.Author{Kind: core.AuthorAgent, ID: 1}, Commands: []core.Command{lampIntensity(7)}})
	must(t, err)
	remade, fresh, err := ws.Sim("ws:1~sim", 1)
	must(t, err)
	if !fresh || readField(t, remade, lampIntensity(0).Field).Float32() != 7 {
		t.Fatal("the sim copy does not follow the authored layer")
	}
	n := len(d.World().App().Worlds())
	must(t, ws.Discard())
	if got := len(d.World().App().Worlds()); got != n-2 {
		t.Fatal("discard left worlds behind", n, got)
	}
}

// spawnInWorkspace adds entities to a workspace the way an agent's
// cmd.batch does, from scene JSON.
func spawnInWorkspace(t *testing.T, ws *Workspace, entities string) {
	t.Helper()
	st, _ := world.StoreOf(ws.World())
	sc, err := world.ParseScene([]byte(`{"schema_version":1,"entities":[`+entities+`]}`), st.Types(), nil)
	must(t, err)
	_, err = world.Instantiate(st, sc, core.ScenePersist)
	must(t, err)
}

// TestWorkspaceMergeAddedEntities: entities a workspace added land with
// their IDs as one agent step; the editor's Ctrl+Z leaves them, and
// history.undo of the merge removes them and only them.
func TestWorkspaceMergeAddedEntities(t *testing.T) {
	prefab := prefabDoc(1)
	d := labRoom(t, &prefab)
	before := snapshot(t, d)
	ws, err := d.Fork("ws:1")
	must(t, err)
	defer ws.Discard()
	newLamp, child := worldtest.ID(20), worldtest.ID(21)
	spawnInWorkspace(t, ws, fmt.Sprintf(`
		{"id":"%s","components":{"gfx.light":{"intensity":9,"range":6},"world.transform":{"position":[3,2,0],"rotation":[0,0,0,1],"scale":[1,1,1]}}},
		{"id":"%s","components":{"world.parent":{"entity":"%s"},"world.transform":{"position":[0,-1,0],"rotation":[0,0,0,1],"scale":[1,1,1]}}}`,
		newLamp, child, newLamp))

	res, err := d.Merge(ws, Batch{AgentID: "a", IdempotencyKey: "merge-1", SessionID: 1, Label: "two lamps"})
	must(t, err)
	if res.Revision == 0 || len(res.Minted) != 2 {
		t.Fatal(res)
	}
	if got := readField(t, d.World(), core.FieldRef{Entity: newLamp, Component: gfx.SceneLightComponentID, Field: 3}); got.Float32() != 9 {
		t.Fatal("added lamp", got)
	}
	again, err := d.Merge(ws, Batch{AgentID: "a", IdempotencyKey: "merge-1", SessionID: 1, Label: "two lamps"})
	must(t, err)
	if !again.Replayed || again.Revision != res.Revision {
		t.Fatal("retry of the merge was not idempotent", again)
	}

	must(t, d.Edit("dim", lampIntensity(0.5)))
	must(t, d.UndoOwn())
	st, _ := world.StoreOf(d.World())
	if _, ok := st.Lookup(newLamp); !ok {
		t.Fatal("the editor's Ctrl+Z took back the agent's entities")
	}
	must(t, d.UndoBatch(res.Revision, "a"))
	if _, ok := st.Lookup(child); ok {
		t.Fatal("history.undo left the agent's entities")
	}
	if !bytes.Equal(snapshot(t, d), before) {
		t.Fatalf("history.undo did not restore the room:\n%s", snapshot(t, d))
	}
	if err := d.UndoBatch(res.Revision, "a"); core.CodeOf(err) != core.CodeNotFound {
		t.Fatal("undid a merge twice", err)
	}
	// The revert is one plain history step.
	must(t, d.Undo())
	if _, ok := st.Lookup(child); !ok {
		t.Fatal("undo of the revert did not bring the entities back")
	}
	must(t, d.Redo())
	if _, ok := st.Lookup(newLamp); ok {
		t.Fatal("redo of the revert left the entities")
	}
}

// TestWorkspaceMergeAddedConflicts refuses added entities whose ID is
// taken or that refer to an entity gone from the room.
func TestWorkspaceMergeAddedConflicts(t *testing.T) {
	prefab := prefabDoc(1)
	d := labRoom(t, &prefab)
	ws, err := d.Fork("ws:1")
	must(t, err)
	defer ws.Discard()
	gone := worldtest.ID(90)
	spawnInWorkspace(t, ws, fmt.Sprintf(`{"id":"%s","components":{"world.parent":{"entity":"%s"},"world.transform":{"position":[0,0,0],"rotation":[0,0,0,1],"scale":[1,1,1]}}}`, worldtest.ID(22), gone))
	_, err = ws.World().Commands().Apply(&core.Batch{Author: core.Author{Kind: core.AuthorAgent, ID: 1}, Commands: []core.Command{lampIntensity(7)}})
	must(t, err)
	before := snapshot(t, d)
	_, err = d.Merge(ws, Batch{AgentID: "a", IdempotencyKey: "m", SessionID: 1})
	got := mergeConflicts(t, err)
	if len(got) != 1 || got[0] != (MergeConflict{Entity: gone, Reason: "reference"}) {
		t.Fatal(got)
	}
	if !bytes.Equal(snapshot(t, d), before) {
		t.Fatal("a refused merge changed the document")
	}

	taken, err := d.Fork("ws:2")
	must(t, err)
	defer taken.Discard()
	spawnInWorkspace(t, taken, fmt.Sprintf(`{"id":"%s","components":{"world.transform":{"position":[0,0,0],"rotation":[0,0,0,1],"scale":[1,1,1]}}}`, worldtest.ID(23)))
	st, _ := world.StoreOf(d.World())
	sc, err := world.ParseScene([]byte(fmt.Sprintf(`{"schema_version":1,"entities":[{"id":"%s","components":{"world.transform":{"position":[1,0,0],"rotation":[0,0,0,1],"scale":[1,1,1]}}}]}`, worldtest.ID(23))), st.Types(), nil)
	must(t, err)
	_, err = d.ApplyBatch(Batch{AgentID: "b", IdempotencyKey: "k", SessionID: 2, Label: "same id",
		Put: sc.Entities})
	must(t, err)
	_, err = d.Merge(taken, Batch{AgentID: "a", IdempotencyKey: "m2", SessionID: 1})
	if got := mergeConflicts(t, err); len(got) != 1 || got[0] != (MergeConflict{Entity: worldtest.ID(23), Reason: "added"}) {
		t.Fatal(got)
	}
}

func TestWorkspaceRebuiltReferences(t *testing.T) {
	for _, external := range []bool{false, true} {
		t.Run(fmt.Sprint("external=", external), func(t *testing.T) {
			app := core.NewApp(store.NewPlugin(), arraysPlugin{})
			must(t, app.Start())
			defer app.Shutdown()
			root := t.TempDir()
			src, dst := worldtest.ID(1), worldtest.ID(2)
			scene := fmt.Sprintf(`{"schema_version":1,"entities":[{"id":"%s","components":{"world.transform":{}}},{"id":"%s","components":{"world.transform":{}}}]}`, src, dst)
			if external {
				scene = fmt.Sprintf(`{"schema_version":1,"entities":[{"id":"%s","components":{"worldtest.arrays":{"targets":["%s"]}}}]}`, src, dst)
			}
			must(t, os.WriteFile(filepath.Join(root, "room.scene"), []byte(scene), 0600))
			d := openRoom(t, app, root, false)
			defer d.Close()
			ws, err := d.Fork("ws:1")
			must(t, err)
			defer ws.Discard()
			s, _ := world.StoreOf(ws.World())
			e, _ := s.Lookup(src)
			if external {
				_, err = s.Add(e, world.TransformComponentID)
				must(t, err)
			} else {
				comp, err := s.Add(e, worldtest.ArraysComponentID)
				must(t, err)
				targets, err := core.NewArray(core.KindUUID, []core.Value{core.UUIDValue(dst)})
				must(t, err)
				must(t, comp.(*worldtest.Arrays).SetField(3, core.ArrayValue(targets)))
				_, err = d.ApplyBatch(Batch{AgentID: "b", IdempotencyKey: "delete", SessionID: 2, Remove: []uuid.UUID{dst}})
				must(t, err)
			}
			_, err = d.Merge(ws, Batch{AgentID: "a", IdempotencyKey: "m", SessionID: 1})
			if external {
				must(t, err)
				return
			}
			if got := mergeConflicts(t, err); len(got) != 1 || got[0] != (MergeConflict{Entity: dst, Reason: "reference"}) {
				t.Fatal(got)
			}
		})
	}
}

// TestWorkspaceMergeParentCycle: the fork hangs the lamp from the body while
// the person hangs the body from the lamp. Each tree is valid alone.
func TestWorkspaceMergeParentCycle(t *testing.T) {
	prefab := prefabDoc(1)
	for _, held := range []bool{false, true} { // have parents before the fork
		d := labRoom(t, &prefab)
		root := worldtest.ID(9)
		if held {
			_, err := d.ApplyBatch(Batch{AgentID: "a", Put: []world.SceneEntity{{ID: root, Components: []world.SceneComponent{{Name: "world.transform"}}}}})
			must(t, err)
			_, err = d.Reparent([]uuid.UUID{lampID, bodyID}, root)
			must(t, err)
		}
		ws, err := d.Fork("ws:1")
		must(t, err)
		st, _ := world.StoreOf(ws.World())
		if !held {
			e, _ := st.Lookup(lampID)
			_, err = st.Add(e, world.ParentComponentID)
			must(t, err)
		}
		hang := core.SetField(lampID, world.ParentComponentID, 1, core.UUIDValue(bodyID))
		_, err = ws.World().Commands().Apply(&core.Batch{Author: core.Author{Kind: core.AuthorAgent, ID: 1}, Commands: []core.Command{hang}})
		must(t, err)
		_, err = d.Reparent([]uuid.UUID{bodyID}, lampID)
		must(t, err)
		before := snapshot(t, d)
		b := Batch{AgentID: "a", IdempotencyKey: "m", SessionID: 1}
		_, err = d.Merge(ws, b)
		if got := mergeConflicts(t, err); len(got) != 2 || !slices.Contains(got, MergeConflict{Entity: lampID, Reason: "cycle"}) || !slices.Contains(got, MergeConflict{Entity: bodyID, Reason: "cycle"}) {
			t.Fatal(held, got)
		}
		if !bytes.Equal(snapshot(t, d), before) {
			t.Fatal("a refused merge changed the scene")
		}
		// Without the person's move the same fork lands.
		must(t, d.Undo())
		_, err = d.Merge(ws, b)
		must(t, err)
	}
}
