package studio

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/trogonengine/trogon/authoring/editor/workspace/project"
	"github.com/trogonengine/trogon/foundation/core"
	"github.com/trogonengine/trogon/foundation/core/contracts/world"
	"github.com/trogonengine/trogon/foundation/core/contracts/world/worldtest"
	"github.com/trogonengine/trogon/foundation/core/store"
)

func TestProjectComponentWorkflow(t *testing.T) {
	s := partStudio(t)
	file, err := project.NewComponent(s.root, "Health")
	if err != nil {
		t.Fatal(err)
	}
	file = filepath.Join(s.root, file)
	original, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	// Read the designer's hand edit even though schema_gen.go is still stale.
	write := func(src string) {
		t.Helper()
		if err := os.WriteFile(file, []byte(src), 0644); err != nil {
			t.Fatal(err)
		}
	}
	src := strings.Replace(string(original), ",unit=rad/s", "", 1)
	write(src)
	selectObjects(t, s, 3)
	clickField(t, s, "part/add")
	l := s.menu.body.(*listBox)
	i := slices.IndexFunc(l.items, func(it listItem) bool { return it.words == "game.health" })
	if i < 0 {
		t.Fatal("missing game component", s.status)
	}
	s.menu = nil
	l.items[i].do()
	read := func(st world.Store, id core.FieldID) core.Value {
		t.Helper()
		ct, ok := st.Types().ByName("game.health")
		if !ok {
			t.Fatal("unknown type")
		}
		ent, _ := st.Lookup(worldtest.ID(3))
		p := st.Get(ent, ct.ID())
		if p == nil {
			t.Fatal("missing component", s.status)
		}
		v, ok := ct.GetField(p, id)
		if !ok {
			t.Fatal("missing field", id, s.status)
		}
		return v
	}
	if got := read(s.store(), 1).Float32(); got != 1 {
		t.Fatal("lost initial value", got)
	}
	typePart(t, s, "part/game.health/speed", "15")
	if got := read(s.store(), 1).Float32(); got != 15 {
		t.Fatal("edit", got, s.status)
	}
	undoOne(t, s)
	if got := read(s.store(), 1).Float32(); got != 1 {
		t.Fatal("undo", got)
	}
	typePart(t, s, "part/game.health/speed", "22")
	extended := strings.Replace(src, "Speed float32", "Enabled bool `god3:\"id=2,name=enabled,class=authored\"`\n Speed float32", 1)
	extended = strings.Replace(extended, "Speed: 1", "Speed: 2, Enabled: true", 1)
	write(extended)
	s.refreshComponents(true)
	if got := read(s.store(), 1).Float32(); got != 22 || !read(s.store(), 2).Bool() {
		t.Fatal("refresh", got, s.status)
	}
	pressPart(t, s, "part/game.health/enabled")
	if read(s.store(), 2).Bool() {
		t.Fatal("checkbox", s.status)
	}
	write(strings.Replace(extended, "Enabled bool", "Enabled float64", 1))
	s.refreshComponents(true)
	if !strings.Contains(s.status, "Go components") || read(s.store(), 2).Bool() {
		t.Fatal("bad refresh lost the last working version", s.status)
	}
	write(extended)
	s.execute(keyPlay, false)
	if s.play == nil {
		t.Fatal(s.status)
	}
	if got := read(s.play.Store(), 1).Float32(); got != 22 {
		t.Fatal("Play", got)
	}
	s.execute(keyPlay, false)
	if err := s.scene.Document.Save(); err != nil {
		t.Fatal(err)
	}
	if err := s.scene.Document.Close(); err != nil {
		t.Fatal(err)
	}
	a := core.NewApp(store.NewPlugin(), previewTypes{}, logicTypes{}, partTypes{})
	if err := a.Start(); err != nil {
		t.Fatal(err)
	}
	defer a.Shutdown()
	next := &studio{root: s.root, path: "marker.scene"}
	if err := next.Init(a); err != nil {
		t.Fatal(err)
	}
	defer next.scene.Document.Close()
	if got := read(next.store(), 1).Float32(); got != 22 || read(next.store(), 2).Bool() {
		t.Fatal("reopen", got)
	}
}

func TestInspectorNestedList(t *testing.T) {
	s := partStudio(t)
	dir := filepath.Join(s.root, "components", "kit")
	if err := os.MkdirAll(dir, 0755); err != nil {
		t.Fatal(err)
	}
	code := "package kit\nimport (\n\"uuid\"\n\"github.com/trogonengine/trogon/foundation/core\"\n)\n" +
		"//god3:component name=game.kit id=1000010 version=1\ntype Kit struct {\nSlots [2]Slot `god3:\"id=100,group=slot,stride=10\"`\n}\n" +
		"type Slot struct {\nTarget uuid.UUID `god3:\"id=1,name=target,class=authored,ref=entity\"`\nCosts core.Array `god3:\"id=2,name=costs,class=authored,element=uint,items=3\"`\n}\n"
	if err := os.WriteFile(filepath.Join(dir, "kit.go"), []byte(code), 0644); err != nil {
		t.Fatal(err)
	}
	s.refreshComponents(true)
	selectObjects(t, s, 3)
	addTestPart(t, s, 1000010)
	partAt(t, s, "part/game.kit/slot1_target")
	const group = "part/game.kit/group/Slots[1]"
	pressPart(t, s, group)
	if !s.parts.groups[group] {
		t.Fatal("group did not fold")
	}
	pressPart(t, s, group)
	const costs = "part/game.kit/slot2_costs"
	pressPart(t, s, costs+"/add")
	typePart(t, s, costs+"#1", "4")
	pressPart(t, s, costs+"#1/options")
	menuPress(t, s, "Duplicate item")
	typePart(t, s, costs+"#2", "9")
	pressPart(t, s, costs+"#2/options")
	menuPress(t, s, "Move up")
	ct, _ := s.store().Types().ByName("game.kit")
	read := func(field core.FieldID) core.Array {
		obj, _ := s.store().Lookup(worldtest.ID(3))
		v, _ := ct.GetField(s.store().Get(obj, ct.ID()), field)
		return v.Array()
	}
	if got := read(112); read(102).Len() != 0 || got.Len() != 2 || got.At(0).Uint() != 9 || got.At(1).Uint() != 4 {
		t.Fatal("list order", got, s.status)
	}
	undoOne(t, s)
	if read(112).At(0).Uint() != 4 {
		t.Fatal("undo list reorder")
	}
}
