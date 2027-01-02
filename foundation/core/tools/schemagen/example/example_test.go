package example_test

import (
	"bytes"
	"errors"
	"flag"
	"maps"
	"math"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"uuid"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/trogonengine/trogon/foundation/core"
	"github.com/trogonengine/trogon/foundation/core/tools/schemagen/example"
	"github.com/trogonengine/trogon/foundation/core/tools/schemagen/schemalock"
)

var update = flag.Bool("update", false, "rewrite golden files")

func registry(t testing.TB) *core.SchemaRegistry {
	t.Helper()
	var r core.SchemaRegistry
	if err := example.RegisterSchemas(&r); err != nil {
		t.Fatal(err)
	}
	return &r
}

// TestSchemaExport is the M0 exit gate "schema export", end to end: Go
// structs with schema tags go through go generate into a registry, which
// exports the JSON Schema agents read (schema.components). The output must
// match the checked-in golden file byte for byte.
func TestSchemaExport(t *testing.T) {
	out, err := registry(t).ExportJSONSchema()
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join("testdata", "schema.json")
	if *update {
		if err := os.MkdirAll("testdata", 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, out, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	want, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("%v (run with -update)", err)
	}
	if !bytes.Equal(out, want) {
		t.Errorf("export differs from %s (run with -update to accept):\n%s", path, out)
	}
	for _, s := range []string{`"example.door"`, `"x-god3-class": "runtime"`, `"format": "uuid"`, `"readOnly": true`, `"x-god3-unit": "hp/s"`} {
		if !bytes.Contains(out, []byte(s)) {
			t.Errorf("export lacks %s", s)
		}
	}
}

// TestSchemaLockMatches proves the generated schemas match the checked-in
// lock: same versions, same persisted fingerprints, same field IDs.
func TestSchemaLockMatches(t *testing.T) {
	lf, err := schemalock.Load("schema.lock")
	if err != nil {
		t.Fatal(err)
	}
	if err := lf.Check(registry(t).Components()); err != nil {
		t.Error(err)
	}
}

func sampleDoor() example.Door {
	return example.Door{
		Position: mgl32.Vec3{1, 2, 3},
		Rotation: mgl32.Quat{W: 0.5, V: mgl32.Vec3{0.5, 0.5, 0.5}},
		State:    example.DoorOpening,
		Open:     0.25,
		Locked:   true,
		Folder:   7,
		Swing:    1.5,
		Switch:   uuid.MustParse("0192f3a4-5b6c-7d8e-9fa0-b1c2d3e4f506"),
	}
}

// TestSerializerPersistenceClasses checks the one serializer for its three
// uses: each stores exactly its classes, derived fields are never stored,
// and data for one use is refused by a use that may not hold its fields.
func TestSerializerPersistenceClasses(t *testing.T) {
	d := sampleDoor()
	for _, tt := range []struct {
		name string
		mask core.ClassMask
		want example.Door
	}{
		{"scene", core.ScenePersist, example.Door{Position: d.Position, Rotation: d.Rotation, Locked: true, Folder: 7, Switch: d.Switch}},
		{"save", core.SavePersist, example.Door{Position: d.Position, Rotation: d.Rotation, State: d.State, Open: d.Open, Locked: true, Switch: d.Switch}},
		{"snapshot", core.SnapshotPersist, example.Door{Position: d.Position, Rotation: d.Rotation, State: d.State, Open: d.Open, Locked: true, Switch: d.Switch}},
		{"baked", core.BakedPersist, example.Door{Position: d.Position, Rotation: d.Rotation, Locked: true, Switch: d.Switch}},
	} {
		data := d.AppendState(nil, tt.mask)
		var got example.Door
		if err := got.DecodeState(data, tt.mask); err != nil {
			t.Fatalf("%s: %v", tt.name, err)
		}
		if got != tt.want {
			t.Errorf("%s: got %+v\nwant %+v", tt.name, got, tt.want)
		}
	}
	scene := d.AppendState(nil, core.ScenePersist)
	var into example.Door
	if err := into.DecodeState(scene, core.SavePersist); !errors.Is(err, core.ErrPersistClass) {
		t.Errorf("an editor field in a save: %v", err)
	}
	save := d.AppendState(nil, core.SavePersist)
	if err := into.DecodeState(save, core.ScenePersist); !errors.Is(err, core.ErrPersistClass) {
		t.Errorf("a runtime field in a scene file: %v", err)
	}
	// A retired field in old data is skipped.
	old := core.AppendField(bytes.Clone(save), 99, core.Float32Value(1))
	if err := into.DecodeState(old, core.SavePersist); err != nil {
		t.Errorf("unknown field: %v", err)
	}
}

func TestSetFieldChecks(t *testing.T) {
	var h example.Health
	if err := h.SetField(1, core.IntValue(math.MaxInt16+1)); err == nil {
		t.Error("int16 overflow accepted")
	}
	if err := h.SetField(1, core.Float32Value(1)); err == nil {
		t.Error("kind mismatch accepted")
	}
	if err := h.SetField(9, core.IntValue(1)); err == nil {
		t.Error("unknown field accepted")
	}
	if err := h.SetField(1, core.IntValue(-5)); err != nil || h.Current != -5 {
		t.Errorf("SetField: %v %d", err, h.Current)
	}
	d := sampleDoor()
	for id := core.FieldID(1); id <= 8; id++ {
		v, ok := d.GetField(id)
		var e example.Door
		if !ok || e.SetField(id, v) != nil {
			t.Fatalf("field %d", id)
		}
		if got, _ := e.GetField(id); got != v {
			t.Errorf("field %d: %v, want %v", id, got, v)
		}
	}
}

// doorWorld is a minimal world of doors: the CommandTarget and hash source
// the world plugin will provide in M2, built on the generated code.
type doorWorld struct {
	doors map[uuid.UUID]*example.Door
	ids   []uuid.UUID // sorted: stable-ID order
	revs  map[uuid.UUID]uint64
}

func newDoorWorld(n int) *doorWorld {
	w := &doorWorld{doors: map[uuid.UUID]*example.Door{}, revs: map[uuid.UUID]uint64{}}
	for i := range n {
		var id uuid.UUID
		id[0], id[15] = 0x01, byte(i)
		d := sampleDoor()
		d.Position[0] = float32(i)
		w.doors[id], w.revs[id] = &d, 0
		w.ids = append(w.ids, id)
	}
	slices.SortFunc(w.ids, func(a, b uuid.UUID) int { return bytes.Compare(a[:], b[:]) })
	return w
}

func (w *doorWorld) door(r core.FieldRef) (*example.Door, error) {
	d, ok := w.doors[r.Entity]
	if !ok || r.Component != example.DoorComponentID {
		return nil, core.Codef(core.CodeNotFound, "no door %s", r)
	}
	return d, nil
}

func (w *doorWorld) ReadField(r core.FieldRef) (core.Value, error) {
	d, err := w.door(r)
	if err != nil {
		return core.Value{}, err
	}
	v, _ := d.GetField(r.Field)
	return v, nil
}

func (w *doorWorld) WriteField(r core.FieldRef, v core.Value) error {
	d, err := w.door(r)
	if err != nil {
		return err
	}
	return d.SetField(r.Field, v)
}

func (w *doorWorld) EntityRevision(e uuid.UUID) (uint64, error)    { return w.revs[e], nil }
func (w *doorWorld) SetEntityRevision(e uuid.UUID, r uint64) error { w.revs[e] = r; return nil }

func (w *doorWorld) hash(h *core.StateHasher) {
	for _, id := range w.ids {
		h.UUID(id)
		w.doors[id].HashState(h)
	}
}

// run simulates doors for ticks ticks, applying the batches given per tick
// through the command bus, and returns the state hash of every tick.
func run(t *testing.T, ticks int, batches map[uint64][]core.Command) []uint64 {
	t.Helper()
	dw := newDoorWorld(8)
	app := core.NewApp()
	if err := example.RegisterSchemas(app.Schemas()); err != nil {
		t.Fatal(err)
	}
	if err := app.AddSystem(core.FixedUpdate, core.System{Name: "doors.swing", Run: func(*core.SystemCtx) {
		for _, id := range dw.ids { // stable-ID order, no map iteration
			d := dw.doors[id]
			if d.State == example.DoorOpening && !d.Locked {
				d.Open = float32(min(d.Open+float32(1.0/16), 1))
				if d.Open == 1 {
					d.State = example.DoorOpen
				}
			}
		}
	}}); err != nil {
		t.Fatal(err)
	}
	if err := app.Start(); err != nil {
		t.Fatal(err)
	}
	defer app.Shutdown()
	w, err := app.CreateWorld(core.WorldConfig{Name: "play", Mode: core.WorldPlay, Seed: 3, StateHashInterval: 1})
	if err != nil {
		t.Fatal(err)
	}
	w.Commands().SetTarget(dw)
	if err := w.AddStateHashSource("doors", dw.hash); err != nil {
		t.Fatal(err)
	}
	var hashes []uint64
	w.OnStateHash(func(r core.StateHashRecord) { hashes = append(hashes, r.Hash) })
	for _, tick := range slices.Sorted(maps.Keys(batches)) {
		if _, err := w.Commands().Submit(&core.Batch{Author: core.Author{Kind: core.AuthorReplay}, Tick: tick, Commands: batches[tick]}); err != nil {
			t.Fatal(err)
		}
	}
	for range ticks {
		if err := (core.ManualDriver{}).Step(app); err != nil {
			t.Fatal(err)
		}
	}
	if w.Commands().Rejected() != 0 {
		t.Fatalf("%d batches rejected", w.Commands().Rejected())
	}
	return hashes
}

// TestStateHashDeterminism checks the generated state hasher: the same
// command stream gives the same hash on every tick in two runs, and a
// stream that differs in one field of one command gives a different hash
// from that tick on, and the same hash before it.
func TestStateHashDeterminism(t *testing.T) {
	door := func(i byte) uuid.UUID {
		var id uuid.UUID
		id[0], id[15] = 0x01, i
		return id
	}
	stream := func(lockTick5 bool) map[uint64][]core.Command {
		return map[uint64][]core.Command{
			2: {core.SetField(door(1), example.DoorComponentID, 3, core.UintValue(uint64(example.DoorOpening))),
				core.SetField(door(1), example.DoorComponentID, 4, core.Float32Value(0))},
			5: {core.SetField(door(3), example.DoorComponentID, 5, core.BoolValue(lockTick5))},
			9: {core.SetField(door(3), example.DoorComponentID, 3, core.UintValue(uint64(example.DoorOpening)))},
		}
	}
	a := run(t, 40, stream(false))
	b := run(t, 40, stream(false))
	c := run(t, 40, stream(true))
	if len(a) != 40 || !slices.Equal(a, b) {
		t.Fatalf("two runs of one stream differ:\n%x\n%x", a, b)
	}
	if !slices.Equal(a[:4], c[:4]) {
		t.Error("hashes differ before the changed command applied")
	}
	for i := 4; i < 40; i++ {
		if a[i] == c[i] {
			t.Errorf("tick %d: a one-field change gives the same hash", i+1)
		}
	}
	if len(slices.Compact(slices.Clone(a))) < 10 {
		t.Error("the hash barely changes while doors move")
	}
}

// TestHashStateZeroAllocs checks the generated hasher allocates nothing.
func TestHashStateZeroAllocs(t *testing.T) {
	dw := newDoorWorld(64)
	h := core.NewStateHasher(0)
	if n := testing.AllocsPerRun(100, func() { dw.hash(&h) }); n != 0 {
		t.Errorf("%v allocs", n)
	}
}

// BenchmarkHashState measures the generated hasher per entity.
func BenchmarkHashState(b *testing.B) {
	dw := newDoorWorld(256)
	h := core.NewStateHasher(0)
	for b.Loop() {
		dw.hash(&h)
	}
	_ = h.Sum64()
}

// TestRenamedImport: a field may use a package under a local name, and a named
// type over a quaternion, and both keep their values.
func TestRenamedImport(t *testing.T) {
	want := example.Vane{Top: mgl32.Vec3{1, 2, 3}, Facing: example.Turn{W: 0.5, V: mgl32.Vec3{0.1, 0.2, 0.3}}}
	var got example.Vane
	if err := got.DecodeState(want.AppendState(nil, core.SavePersist), core.SavePersist); err != nil || got != want {
		t.Errorf("got %+v, %v; want %+v", got, err, want)
	}
}
