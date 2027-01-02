package project

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestStarterGeneratedComponents(t *testing.T) {
	root := t.TempDir()
	if err := CreateFrom(root, "Test", "lift"); err != nil {
		t.Fatal(err)
	}
	if !ManagedComponents(root) {
		t.Fatal("starter missing component bindings")
	}
	file, err := NewComponent(root, "Rotor")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := NewComponent(root, "Spinner"); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(root, file)
	old, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	src := strings.Replace(string(old), "Speed float32", "Active bool `god3:\"id=2,name=active,class=authored\"`\n Speed float32", 1)
	src = strings.Replace(src, "Speed float32", "Moves [2]Move `god3:\"id=100,group=move,stride=10\"`\n Speed float32", 1)
	src = strings.Replace(src, "Speed: 1", "Speed: 1, Moves: [2]Move{{Power: 5}, {Power: 8}}", 1)
	src += "\ntype Move struct {\nPower int32 `god3:\"id=1,name=power,class=authored\"`\n Times core.Array `god3:\"id=2,name=times,class=authored,element=float32,items=8\"`\n}\n"
	if err := os.WriteFile(path, []byte(src), 0644); err != nil {
		t.Fatal(err)
	}
	writeFiles(t, root, map[string]string{"components/stats/stats.go": "package stats\n//god3:component name=game.stats id=1000031 version=1\ntype Stats struct { Points uint32 `god3:\"id=1,name=points,class=authored\"` }\n"})
	set, err := ScanComponents(root)
	if err != nil {
		t.Fatal(err)
	}
	if set.FieldGroup(firstGameID, 112) != "Moves[1]" || set.definitions[0].Defaults[4].Int() != 8 {
		t.Fatalf("record defaults: %+v", set.definitions)
	}
	if err := SyncComponents(root); err != nil {
		t.Fatal(err)
	}
	for name, want := range map[string]string{
		"components/rotor/schema_gen.go": "c.Active",
		componentList:                    "mygame/components/rotor",
	} {
		b, err := os.ReadFile(filepath.Join(root, name))
		if err != nil || !strings.Contains(string(b), want) {
			t.Fatal(name, err, string(b))
		}
	}
	if testing.Short() || engineCheckout() == "" {
		t.Skip("remaining checks compile a real project")
	}
	// Run the generated starter bindings without opening a desktop window.
	writeFiles(t, root, map[string]string{"game/check_test.go": `package main
import (
 "testing"
 "time"
 "mygame/components/rotor"
 "mygame/components/stats"
 "github.com/trogonengine/trogon/actors/animation/entity"
 "github.com/trogonengine/trogon/foundation/core"
 "github.com/trogonengine/trogon/foundation/core/contracts/world"
 "github.com/trogonengine/trogon/foundation/core/gameplay"
 "github.com/trogonengine/trogon/foundation/core/store"
)
func TestGame(t *testing.T){
 plugins:=append([]core.Plugin{store.NewPlugin(),gameplay.Plugin{}},projectComponents()...)
 a:=core.NewApp(plugins...)
 if err:=a.Start();err!=nil{t.Fatal(err)}
 defer a.Shutdown()
 w,err:=a.CreateWorld(core.WorldConfig{Name:"example",Mode:core.WorldPlay})
 if err!=nil{t.Fatal(err)}
 st,_:=world.StoreOf(w)
 data:=[]byte(` + "\x60" + `{"schema_version":1,"entities":[{"id":"0193a000-0000-7000-8000-000000000001","components":{"world.transform":{},"game.rotor":{"speed":3,"active":true,"move2_times":[0.125,0.5],"move1_power":7},"game.stats":{"points":42}}}]}` + "\x60" + `)
 sc,err:=world.ParseScene(data,st.Types(),world.SceneMigrations())
 if err!=nil{t.Fatal(err)}
 if skipped,err:=world.Instantiate(st,sc,core.ScenePersist);err!=nil||skipped!=0{t.Fatal(err,skipped)}
 obj:=st.At(0)
 if st.Get(obj,stats.StatsComponentID).(*stats.Stats).Points!=42{t.Fatal("data-only plugin")}
 r:=st.Get(obj,rotor.RotorComponentID).(*rotor.Rotor)
 if r.Speed!=3||!r.Active||r.Moves[0].Power!=7||r.Moves[1].Power!=8||r.Moves[1].Times.At(1).Float32()!=0.5{t.Fatal(r)}
 before:=st.Get(obj,world.TransformComponentID).(*world.Transform).Rotation
 if err:=a.Frame(time.Second/30);err!=nil{t.Fatal(err)}
 if st.Get(obj,world.TransformComponentID).(*world.Transform).Rotation==before{t.Fatal("the registered rule did not run")}
 clip:=entity.Clip{FPS:10,Frames:11,Tracks:[]entity.Track{
  {Component:"game.rotor",Field:"speed",Keys:[]entity.Key{{Frame:0,Value:[]byte("3")},{Frame:10,Value:[]byte("9")}}},
  {Component:"game.rotor",Field:"move1_power",Keys:[]entity.Key{{Frame:0,Value:[]byte("14")}}},
 }}
 motion,err:=clip.Bind(st.Types())
 if err!=nil{t.Fatal(err)}
 if _,err:=motion.Submit(w,st.ID(obj),time.Second/2,false);err!=nil{t.Fatal(err)}
 if err:=a.Frame(time.Second/30);err!=nil{t.Fatal(err)}
 r=st.Get(obj,rotor.RotorComponentID).(*rotor.Rotor)
 if r.Speed!=6||r.Moves[0].Power!=14{t.Fatalf("animated Go fields: %+v",r)}
}
`})
	cmd := exec.Command("go", "test", "-count=1", "./game")
	cmd.Dir, cmd.Env = root, append(os.Environ(), "GOWORK=", "GOPROXY=off", "GOFLAGS=")
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("starter: %v\n%s", err, out)
	}
}

func TestSyncComponentsPreservesHandwrittenFiles(t *testing.T) {
	root := t.TempDir()
	if _, err := NewComponent(root, "Health"); err != nil {
		t.Fatal(err)
	}
	name := filepath.Join(root, "components/health/schema_gen.go")
	const custom = "package health\n// Maintained by the game.\n"
	if err := os.WriteFile(name, []byte(custom), 0644); err != nil {
		t.Fatal(err)
	}
	if err := SyncComponents(root); err == nil {
		t.Fatal("overwrote hand-maintained schema")
	}
	if b, err := os.ReadFile(name); err != nil || string(b) != custom {
		t.Fatal(err, string(b))
	}
}
