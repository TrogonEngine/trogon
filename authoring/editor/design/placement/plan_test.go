package placement

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/fstest"
	"uuid"

	"github.com/trogonengine/trogon/foundation/core"
	"github.com/trogonengine/trogon/foundation/core/contracts/world"
	"github.com/trogonengine/trogon/foundation/core/store"
)

func testStore(t *testing.T) world.Store {
	t.Helper()
	a := core.NewApp(store.NewPlugin())
	if err := a.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = a.Shutdown() })
	w, err := a.CreateWorld(core.WorldConfig{Name: "tools", Mode: core.WorldEdit})
	if err != nil {
		t.Fatal(err)
	}
	st, _ := world.StoreOf(w)
	return st
}

func TestHelperFiles(t *testing.T) {
	dir := t.TempDir()
	main, err := Create(dir, "stairs", `package main
import (
 "fmt"
 "github.com/trogonengine/trogon/authoring/editor/design/placement/tool"
)
func main(){
 tool.Run(func(p *tool.Builder) {
  for i:=1;i<=4;i++{
   floor:=p.Place(fmt.Sprintf("Floor %d",i),1,step(i),3)
   floor.Components="{\"world.transform\":{\"scale\":[2,1,1]}}"
  }
 })
}`)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := Create(dir, "stairs", Example); err == nil {
		t.Fatal("overwrote tool")
	}
	if _, err := Create(dir, "../stairs", Example); err == nil {
		t.Fatal("escaped tool folder")
	}
	file := filepath.Join(filepath.Dir(main), "steps.go")
	if err := os.WriteFile(filepath.Join(dir, file), []byte(`package main
func step(n int) float64 {
 if n==1 {return 0}
 return 2+step(n-1)
}`), 0644); err != nil {
		t.Fatal(err)
	}
	if got, err := List(dir); err != nil || len(got) != 1 || got[0] != "stairs" {
		t.Fatal(got, err)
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
	if err := os.WriteFile(filepath.Join(dir, file), []byte("package main"), 0644); err != nil {
		t.Fatal(err)
	}
	if p.Check(dir) == nil {
		t.Fatal("accepted stale helper")
	}
	if _, err := p.WithInputs(t.Context(), dir, nil); err == nil || !strings.Contains(err.Error(), "changed") {
		t.Fatalf("field edit should require a fresh preview, got %v", err)
	}
}

func TestRecordReferences(t *testing.T) {
	st := testStore(t)
	child, parent := uuid.NewV7(), uuid.NewV7()
	const title = "Ship `  \" \n New"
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
	p, err := Run(t.Context(), fstest.MapFS{SourceFile("scene"): {Data: []byte(source)}}, "scene")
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

func TestFailedToolDoesNotProduceCommands(t *testing.T) {
	for _, body := range []string{
		`panic("stop")`,
		`p.Place("far",1e300,0,0)`,
		`for range 1025 {p.Place("",0,0,0)}`,
		`p.Spawn("a","{\"world.parent\":{\"entity\":{\"$ref\":\"a\"}}}")`,
		`p.Bool("x",true); p.Bool("x",false)`,
	} {
		source := `package main
import "github.com/trogonengine/trogon/authoring/editor/design/placement/tool"
func main(){
 tool.Run(func(p *tool.Builder){
  p.Place("first",0,0,0)
  ` + body + `
 })
}`
		p, err := Run(t.Context(), fstest.MapFS{SourceFile("bad"): {Data: []byte(source)}}, "bad")
		if err == nil || p != nil || strings.Contains(err.Error(), "build placement tool") {
			t.Fatalf("body %q: %v, %v", body, p, err)
		}
	}
}
