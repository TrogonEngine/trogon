package integration_test

import (
	"bytes"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
	"uuid"

	"github.com/go-gl/mathgl/mgl32"

	assetsplugin "github.com/trogonengine/trogon/content/assets"
	"github.com/trogonengine/trogon/content/assets/bake"
	"github.com/trogonengine/trogon/foundation/core"
	"github.com/trogonengine/trogon/foundation/core/contracts/assets"
	"github.com/trogonengine/trogon/foundation/core/contracts/world"
	"github.com/trogonengine/trogon/foundation/core/store"
)

// Scene hot reload end to end, as a dev build runs it: the world plugin's
// scene importer runs in the bake library (bake.Adapt), an edit world is
// bound to a baked scene (store.BindScene), and saving the scene
// file, or a prefab it instances, re-bakes it, reloads the asset and
// rebuilds the world at the next frame's safe point. The M2 exit gate is
// scene hot reload in under 200 ms, measured here from the save to the
// rebuilt world.
const sceneReloadGate = 200 * time.Millisecond

var (
	roomGUID  = assets.MustParseGUID("6c1b5f0e-0d1e-4a4e-9f43-0a5d2a3c7b01")
	chairGUID = assets.MustParseGUID("6c1b5f0e-0d1e-4a4e-9f43-0a5d2a3c7b02")
	lampGUID  = assets.MustParseGUID("6c1b5f0e-0d1e-4a4e-9f43-0a5d2a3c7b03")
)

// sceneID returns the stable ID of test entity n.
func sceneID(n uint64) uuid.UUID { return world.DeriveID(0x5CE7E, n) }

func xform(x, y, z float32) string {
	return fmt.Sprintf(`"world.transform": {"position": [%g, %g, %g], "rotation": [0, 0, 0, 1], "scale": [1, 1, 1]}`, x, y, z)
}

// lampJSON is a prefab of one entity.
func lampJSON() string {
	return fmt.Sprintf(`{"schema_version": 1, "entities": [
  {"id": %q, "components": {"world.name": {"text": "lamp"}, %s}}
]}
`, sceneID(30), xform(0, 1, 0))
}

// chairJSON is a prefab: a seat, a back parented to it, and a lamp on the
// back. seatY places the seat.
func chairJSON(seatY float32) string {
	return fmt.Sprintf(`{"schema_version": 1, "entities": [
  {"id": %[1]q, "components": {"world.name": {"text": "seat"}, %[3]s}},
  {"id": %[2]q, "components": {"world.name": {"text": "back"}, "world.parent": {"entity": %[1]q}, %[4]s}}
], "instances": [
  {"id": %[5]q, "prefab": %[6]q, "parent": %[2]q}
]}
`, sceneID(20), sceneID(21), xform(0, seatY, 0), xform(0, 0.5, -0.2), sceneID(22), lampGUID)
}

// roomJSON is the scene: a floor named floorName at height floorY, and two
// chairs on it, the second moved by an override.
func roomJSON(floorName string, floorY float32) string {
	return fmt.Sprintf(`{"schema_version": 1, "entities": [
  {"id": %[1]q, "components": {"world.name": {"text": %[2]q}, "world.editor_info": {"folder": 2}, %[3]s}}
], "instances": [
  {"id": %[4]q, "prefab": %[6]q, "parent": %[1]q},
  {"id": %[5]q, "prefab": %[6]q, "parent": %[1]q, "overrides": [
    {"entity": %[7]q, "component": "world.transform", "field": "position", "value": [2, 0, 0]}
  ]}
]}
`, sceneID(1), floorName, xform(0, floorY, 0), sceneID(2), sceneID(3), chairGUID, sceneID(20))
}

type sceneRig struct {
	t     *testing.T
	root  string
	app   *core.App
	baker *bake.Baker
	w     *core.World
	s     world.Store
	clock struct {
		start time.Time
		frame int
	}
}

func writeSceneFile(t *testing.T, root, p, data string) {
	t.Helper()
	full := filepath.Join(root, filepath.FromSlash(p))
	if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
		t.Fatal(err)
	}
	// Save the way editors do: a temporary file renamed over the old one.
	tmp := full + ".tmp"
	if err := os.WriteFile(tmp, []byte(data), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(tmp, full); err != nil {
		t.Fatal(err)
	}
}

// newSceneRig writes the room, its prefabs and their .meta files, starts
// an App with the world and asset plugins on a watching baker, and binds
// an edit world to the room.
func newSceneRig(t *testing.T, mode assetsplugin.WatchMode) *sceneRig {
	t.Helper()
	root := t.TempDir()
	files := map[string]string{
		"levels/room.scene":    roomJSON("floor", 0),
		"prefabs/chair.prefab": chairJSON(0.5),
		"prefabs/lamp.prefab":  lampJSON(),
	}
	guids := map[string]assets.GUID{"levels/room.scene": roomGUID, "prefabs/chair.prefab": chairGUID, "prefabs/lamp.prefab": lampGUID}
	for p, data := range files {
		writeSceneFile(t, root, p, data)
		meta, err := (&bake.Meta{SchemaVersion: bake.MetaSchemaVersion, GUID: guids[p], Importer: "world.scene"}).Marshal()
		if err != nil {
			t.Fatal(err)
		}
		writeSceneFile(t, root, p+bake.MetaExt, string(meta))
	}
	quiet := slog.New(slog.DiscardHandler)
	wp := store.NewPlugin()
	b, err := bake.Open(bake.Config{
		Root:      root,
		Importers: append(bake.DefaultImporters(), bake.Adapt(wp.SceneImporter())),
		Log:       quiet,
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = b.Close() })
	ap := assetsplugin.NewPlugin(assetsplugin.Config{
		Source:      b,
		Watch:       true,
		WatchConfig: assetsplugin.WatchConfig{Mode: mode},
		Log:         quiet,
	})
	app := core.NewApp(wp, ap)
	if err := app.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := app.Shutdown(); err != nil {
			t.Error(err)
		}
	})
	select {
	case <-ap.Watcher().Ready():
	case <-time.After(5 * time.Second):
		t.Fatal("watcher not ready")
	}
	w, err := app.CreateWorld(core.WorldConfig{Name: "edit:room", Mode: core.WorldEdit})
	if err != nil {
		t.Fatal(err)
	}
	s, _ := world.StoreOf(w)
	r := &sceneRig{t: t, root: root, app: app, baker: b, w: w, s: s}
	if err := store.BindScene(w, roomGUID); err != nil {
		t.Fatal(err)
	}
	r.waitBuild(0, time.Now())
	return r
}

// step runs one frame and waits for the next 60 Hz frame boundary.
func (r *sceneRig) step() {
	if err := (core.ManualDriver{}).Step(r.app); err != nil {
		r.t.Fatal(err)
	}
	r.clock.frame++
	if d := time.Until(r.clock.start.Add(time.Duration(r.clock.frame) * time.Second / 60)); d > 0 {
		time.Sleep(d)
	}
}

func (r *sceneRig) status() store.SceneState {
	st, ok := store.SceneStatus(r.w)
	if !ok {
		r.t.Fatal("the world is not bound to a scene")
	}
	return st
}

// waitBuild runs frames from start until the world has been built more
// than builds times, and returns the time since start. The world is
// rebuilt at a frame's safe point, so it is checked after each frame.
func (r *sceneRig) waitBuild(builds uint64, start time.Time) time.Duration {
	r.t.Helper()
	r.clock.start, r.clock.frame = start, 0
	for {
		if st := r.status(); st.Builds > builds {
			if st.Err != nil {
				r.t.Fatalf("built with an error: %v", st.Err)
			}
			return time.Since(start)
		}
		if time.Since(start) > 5*time.Second {
			r.t.Fatalf("world not rebuilt: %+v", r.status())
		}
		r.step()
	}
}

// save saves a file and runs frames until the world is rebuilt; it
// returns the time from the save to the rebuilt world.
func (r *sceneRig) save(p, data string) time.Duration {
	r.t.Helper()
	builds := r.status().Builds
	start := time.Now()
	writeSceneFile(r.t, r.root, p, data)
	return r.waitBuild(builds, start)
}

// jsonWorld loads the scene files on disk the direct way, without the
// bake library: parse, expand with prefabs read by their .meta GUIDs,
// instantiate.
func (r *sceneRig) jsonWorld() world.Store {
	r.t.Helper()
	types := r.app.MustResource[*world.Types]()
	read := func(p string) []byte {
		b, err := os.ReadFile(filepath.Join(r.root, filepath.FromSlash(p)))
		if err != nil {
			r.t.Fatal(err)
		}
		return b
	}
	byGUID := map[uuid.UUID]string{}
	for _, p := range []string{"levels/room.scene", "prefabs/chair.prefab", "prefabs/lamp.prefab"} {
		m, err := bake.ParseMeta(read(p + bake.MetaExt))
		if err != nil {
			r.t.Fatal(err)
		}
		byGUID[m.GUID.UUID()] = p
	}
	parse := func(p string) *world.Scene {
		sc, err := world.ParseScene(read(p), types, world.SceneMigrations())
		if err != nil {
			r.t.Fatal(err)
		}
		return sc
	}
	flat, _, err := world.Expand(parse("levels/room.scene"), func(g uuid.UUID) (*world.Scene, bool) {
		p, ok := byGUID[g]
		if !ok {
			return nil, false
		}
		return parse(p), true
	}, types)
	if err != nil {
		r.t.Fatal(err)
	}
	s := store.NewStore(types)
	if _, err := world.Instantiate(s, flat, core.ScenePersist); err != nil {
		r.t.Fatal(err)
	}
	return s
}

func stateHash(s world.Store) uint64 {
	h := core.NewStateHasher(0)
	world.HashStore(s, &h)
	return h.Sum64()
}

// matchesJSON fails unless the world equals the scene files loaded
// directly: the same baked-encoding bytes and the same state hash.
func (r *sceneRig) matchesJSON() {
	r.t.Helper()
	direct := r.jsonWorld()
	if !bytes.Equal(world.AppendWorld(nil, r.s, core.BakedPersist), world.AppendWorld(nil, direct, core.BakedPersist)) {
		r.t.Fatal("the world built from the baked scene differs from the JSON loaded directly")
	}
	if stateHash(r.s) != stateHash(direct) {
		r.t.Fatal("the world built from the baked scene hashes differently from the JSON")
	}
}

func (r *sceneRig) entity(id uuid.UUID) world.Entity {
	r.t.Helper()
	e, ok := r.s.Lookup(id)
	if !ok {
		r.t.Fatalf("entity %s missing", id)
	}
	return e
}

func (r *sceneRig) global(id uuid.UUID) mgl32.Vec3 {
	r.t.Helper()
	g := r.s.Get(r.entity(id), world.GlobalTransformComponentID)
	if g == nil {
		r.t.Fatalf("entity %s has no global transform", id)
	}
	return g.(*world.GlobalTransform).Position
}

// TestSceneHotReload: the world built from the baked scene equals the
// JSON loaded directly, before and after edits; a scene edit and a prefab
// edit each rebuild it, with stable IDs kept so references (the
// hierarchy) resolve; a bad scene file keeps the last good world and
// reports the error, and fixing it rebuilds.
func TestSceneHotReload(t *testing.T) {
	r := newSceneRig(t, assetsplugin.WatchAuto)
	r.matchesJSON()
	if r.s.Len() != 7 { // floor + 2 × (seat, back, lamp)
		t.Fatalf("%d entities, want 7", r.s.Len())
	}
	// The lamps: room instance -> chair instance 22 -> lamp entity 30.
	// The floor is at 0, a seat 0.5 up, its back 0.5 up and 0.2 back, the
	// lamp 1 up. The second chair's seat is overridden to (2, 0, 0).
	lamp := world.SubID(sceneID(2), world.SubID(sceneID(22), sceneID(30)))
	lamp2 := world.SubID(sceneID(3), world.SubID(sceneID(22), sceneID(30)))
	if got, want := r.global(lamp), (mgl32.Vec3{0, 2, -0.2}); !got.ApproxEqual(want) {
		t.Fatalf("lamp at %v, want %v", got, want)
	}
	if got, want := r.global(lamp2), (mgl32.Vec3{2, 1.5, -0.2}); !got.ApproxEqual(want) {
		t.Fatalf("second lamp at %v, want %v", got, want)
	}
	if r.s.Has(r.entity(sceneID(1)), world.EditorInfoComponentID) {
		t.Error("an editor-only component reached the baked world")
	}
	old := r.entity(lamp)
	epoch := r.w.Epoch()

	// A scene edit: the floor moves up and is renamed.
	r.save("levels/room.scene", roomJSON("ground", 1))
	r.matchesJSON()
	if got, want := r.global(lamp), (mgl32.Vec3{0, 3, -0.2}); !got.ApproxEqual(want) {
		t.Fatalf("after the scene edit the lamp is at %v, want %v", got, want)
	}
	if name := r.s.Get(r.entity(sceneID(1)), world.NameComponentID).(*world.Name).Text.String(); name != "ground" {
		t.Fatalf("floor named %q after the edit", name)
	}
	if r.s.Alive(old) {
		t.Error("a handle from before the rebuild is still alive")
	}
	if r.w.Epoch() == epoch {
		t.Error("the rebuild did not start a new world epoch")
	}

	// A prefab edit propagates to the scene: every chair's seat rises.
	r.save("prefabs/chair.prefab", chairJSON(1.5))
	r.matchesJSON()
	if got, want := r.global(lamp), (mgl32.Vec3{0, 4, -0.2}); !got.ApproxEqual(want) {
		t.Fatalf("after the prefab edit the lamp is at %v, want %v", got, want)
	}

	// A nested prefab edit propagates through the chair.
	r.save("prefabs/lamp.prefab", strings.Replace(lampJSON(), "[0, 1, 0]", "[0, 2, 0]", 1))
	r.matchesJSON()
	if got, want := r.global(lamp), (mgl32.Vec3{0, 5, -0.2}); !got.ApproxEqual(want) {
		t.Fatalf("after the nested prefab edit the lamp is at %v, want %v", got, want)
	}

	// A bad scene file: the reload fails, the world keeps the last good
	// scene and the binding reports the error.
	good := world.AppendWorld(nil, r.s, core.BakedPersist)
	st := r.status()
	start := time.Now()
	writeSceneFile(t, r.root, "levels/room.scene", `{"schema_version": 1, "entities": [{"id": "not-a-uuid"}]}`)
	r.clock.start, r.clock.frame = start, 0
	for r.status().Err == nil {
		if time.Since(start) > 5*time.Second {
			t.Fatal("a bad scene file reported no error")
		}
		r.step()
	}
	for range 10 { // a few more frames: nothing rebuilds
		r.step()
	}
	bad := r.status()
	if bad.Builds != st.Builds || bad.Revision != st.Revision {
		t.Fatalf("a bad scene file rebuilt the world: %+v, was %+v", bad, st)
	}
	if !strings.Contains(bad.Err.Error(), "room.scene") || !strings.Contains(bad.Err.Error(), "not-a-uuid") {
		t.Errorf("the error does not say what is wrong: %v", bad.Err)
	}
	if !bytes.Equal(world.AppendWorld(nil, r.s, core.BakedPersist), good) {
		t.Fatal("a bad scene file changed the world")
	}
	// Fixing the file rebuilds the world.
	r.save("levels/room.scene", roomJSON("floor", 0))
	r.matchesJSON()
	if got, want := r.global(lamp), (mgl32.Vec3{0, 4, -0.2}); !got.ApproxEqual(want) {
		t.Fatalf("after the fix the lamp is at %v, want %v", got, want)
	}
}

// TestScenePrefabCycleKeepsWorld: editing a prefab into a cycle fails the
// scene's re-bake with the cycle named, and the world is kept.
func TestScenePrefabCycleKeepsWorld(t *testing.T) {
	r := newSceneRig(t, assetsplugin.WatchAuto)
	good := world.AppendWorld(nil, r.s, core.BakedPersist)
	builds := r.status().Builds
	start := time.Now()
	writeSceneFile(t, r.root, "prefabs/lamp.prefab", fmt.Sprintf(`{"schema_version": 1, "entities": [], "instances": [{"id": %q, "prefab": %q}]}`, sceneID(40), chairGUID))
	r.clock.start, r.clock.frame = start, 0
	for r.status().Err == nil {
		if time.Since(start) > 5*time.Second {
			t.Fatal("a prefab cycle reported no error")
		}
		r.step()
	}
	if st := r.status(); st.Builds != builds || !strings.Contains(st.Err.Error(), "contains itself") {
		t.Fatalf("after a prefab cycle: %+v", st)
	}
	if !bytes.Equal(world.AppendWorld(nil, r.s, core.BakedPersist), good) {
		t.Fatal("a prefab cycle changed the world")
	}
	r.save("prefabs/lamp.prefab", lampJSON())
	r.matchesJSON()
}

func testSceneReloadLatency(t *testing.T, mode assetsplugin.WatchMode) {
	if testing.Short() {
		t.Skip("timing test")
	}
	r := newSceneRig(t, mode)
	var sceneLat, prefabLat []time.Duration
	for i := range 5 {
		sceneLat = append(sceneLat, r.save("levels/room.scene", roomJSON(fmt.Sprintf("floor %d", i), float32(i+1))))
		if name := r.s.Get(r.entity(sceneID(1)), world.NameComponentID).(*world.Name).Text.String(); name != fmt.Sprintf("floor %d", i) {
			t.Fatalf("floor named %q after edit %d", name, i)
		}
		prefabLat = append(prefabLat, r.save("prefabs/chair.prefab", chairJSON(float32(i)+0.25)))
	}
	r.matchesJSON()
	med := func(d []time.Duration) time.Duration {
		s := slices.Clone(d)
		slices.Sort(s)
		return s[len(s)/2]
	}
	t.Logf("save-to-world-rebuilt latency: scene %v (median %v), prefab %v (median %v)", sceneLat, med(sceneLat), prefabLat, med(prefabLat))
	if m := med(sceneLat); m > sceneReloadGate {
		t.Errorf("scene hot reload median %v, over the %v gate", m, sceneReloadGate)
	}
	if m := med(prefabLat); m > sceneReloadGate {
		t.Errorf("prefab hot reload median %v, over the %v gate", m, sceneReloadGate)
	}
}

// TestSceneReloadLatencyEvents is the M2 gate "scene hot reload < 200
// ms", from the file save to the rebuilt world, with file events.
func TestSceneReloadLatencyEvents(t *testing.T) { testSceneReloadLatency(t, assetsplugin.WatchAuto) }

// TestSceneReloadLatencyPolling is the same with the polling watcher.
func TestSceneReloadLatencyPolling(t *testing.T) { testSceneReloadLatency(t, assetsplugin.WatchPoll) }
