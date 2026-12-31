package placement

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/fstest"
	"time"
	"uuid"

	"github.com/trogonengine/trogon/core"
	"github.com/trogonengine/trogon/core/contracts/world"
	"github.com/trogonengine/trogon/core/store"
)

func testStore(t *testing.T) world.Store {
	t.Helper()
	a := core.NewApp(store.NewPlugin())
	if err := a.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = a.Shutdown() })
	w, err := a.CreateWorld(core.WorldConfig{Name: "lua", Mode: core.WorldEdit})
	if err != nil {
		t.Fatal(err)
	}
	st, _ := world.StoreOf(w)
	return st
}

func TestModules(t *testing.T) {
	dir := t.TempDir()
	if _, err := Create(dir, "stairs", `
local step = require("steps")
assert(step == require("steps"))
for i = 1, 4 do
 place("Floor " .. i, 1, step(i), 3, [=[{"world.transform":{"scale":[2,1,1]}}]=])
end`); err != nil {
		t.Fatal(err)
	}
	file, err := Create(dir, "steps", `local function step(n) if n == 1 then return 0 end return 2 + step(n-1) end return step`)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := Create(dir, "steps", "return 0"); err == nil {
		t.Fatal("overwrote module")
	}
	p, err := InProject(t.Context(), dir, "stairs")
	if err != nil {
		t.Fatal(err)
	}
	if len(p.Commands) != 4 || p.Commands[3].Name != "Floor 4" || string(p.Commands[3].Components["world.transform"]["position"]) != "[1,6,3]" {
		t.Fatal(p.Commands)
	}
	if _, err := p.Entities(testStore(t)); err != nil {
		t.Fatal(err)
	}
	if err := p.Check(dir); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, file), []byte("return 1"), 0644); err != nil {
		t.Fatal(err)
	}
	if p.Check(dir) == nil {
		t.Fatal("accepted stale import")
	}
}

func TestRecordReferences(t *testing.T) {
	st := testStore(t)
	child, parent := uuid.NewV7(), uuid.NewV7()
	const title = "Ship ]] ]=] \" \n New"
	source, err := Record(st.Types(), []world.SceneEntity{
		{ID: child, Components: []world.SceneComponent{
			{Name: "world.name", Fields: []world.SceneField{{ID: 1, Value: core.TextValue(core.MustText(title))}}},
			{Name: "world.transform", Fields: []world.SceneField{{ID: 1, Value: core.Vec3Value([3]float32{1, 2, 3})}}},
			{Name: "world.parent", Fields: []world.SceneField{{ID: 1, Value: core.UUIDValue(parent)}}},
		}},
		{ID: parent, Components: []world.SceneComponent{{Name: "world.transform"}}},
	})
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(source, parent.String()) {
		t.Fatal("kept original parent", source)
	}
	p, err := Run(t.Context(), fstest.MapFS{"scene.lua": {Data: []byte(source)}}, "scene")
	if err != nil {
		t.Fatal(err, source)
	}
	if !p.Batch("edit").DryRun || p.Commands[1].Parent != p.Commands[0].Entity || p.Commands[0].Entity == parent || p.Commands[1].Name != title {
		t.Fatal("lost parent or name", source, p.Commands)
	}
	if _, err := p.Entities(st); err != nil {
		t.Fatal(err)
	}
}

func TestFailedScriptDoesNotProduceCommands(t *testing.T) {
	for _, script := range []string{`require("bad")`, `require("../else")`, `place("a",0,0,0) error("stop")`, `dofile("bad")`, `place("a",0/0,0,0)`, `for i=1,1025 do place("",0,0,0) end`, `place("",0,0,0,[=[{"world.parent":{"entity":{"$ref":"a"}}}]=],"a")`, `while true do end`} {
		ctx, cancel := context.WithTimeout(t.Context(), 100*time.Millisecond)
		p, err := Run(ctx, fstest.MapFS{"bad.lua": {Data: []byte(script)}}, "bad")
		cancel()
		if err == nil || p != nil {
			t.Fatalf("accepted %q", script)
		}
	}
}
