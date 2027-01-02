package studio

import (
	"bytes"
	"github.com/trogonengine/trogon/foundation/core"
	"github.com/trogonengine/trogon/foundation/core/contracts/platform"
	"github.com/trogonengine/trogon/foundation/core/contracts/world"
	"github.com/trogonengine/trogon/foundation/core/store"
	"image"
	"image/png"
	"os"
	"path/filepath"
	"testing"
)

func TestPrefabInspector(t *testing.T) {
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	a := core.NewApp(store.NewPlugin(), previewTypes{})
	must(a.Start())
	defer func() { must(a.Shutdown()) }()
	s := &studio{root: t.TempDir(), path: "lamps.scene"}
	must(os.CopyFS(s.root, os.DirFS("../examples/prefabs")))
	must(s.Init(a))
	for _, n := range s.nodes {
		if n.name == "Source" {
			s.refresh(n.id)
			break
		}
	}
	if len(s.nodes) != 3 || s.current().name != "Source" {
		t.Fatal("missing source", s.current().name, len(s.nodes))
	}
	size := image.Pt(960, 600)
	click := func(label string, step int) {
		t.Helper()
		s.paint(size)
		for _, b := range s.buttons {
			if b.field == "prefab/"+label && b.step == step {
				if b.disabled || !b.bounds.In(image.Rectangle{Max: size}) {
					t.Fatal(label, b.bounds, b.disabled, s.status)
				}
				s.hit(center(b.bounds), size, false)
				return
			}
		}
		for _, b := range s.buttons {
			if b.field != "" {
				t.Log(b.field, b.step, b.bounds)
			}
		}
		t.Fatal("missing", label, s.status)
	}
	capture := func(name string) {
		s.paint(size)
		if out := os.Getenv("TROGON_PREFAB_OUT"); out != "" {
			file, err := os.Create(filepath.Join(out, name+".png"))
			must(err)
			must(png.Encode(file, s.layer))
			must(file.Close())
		}
	}
	source := func() []byte { raw, err := os.ReadFile(filepath.Join(s.root, "lamp.prefab")); must(err); return raw }
	before := source()
	click("open", 0)
	const red = "gfx.mesh_instance / color/R"
	click(red, -1)
	capture("property")
	click("revert", 0)
	if s.prefabProperties(s.current().id)[0].value.Overridden {
		t.Fatal("revert")
	}
	typer := numberTyper{t, s, size}
	typer.set("prefab/"+red, ".25/2")
	if s.current().mesh.Color[0] != .125 {
		t.Fatal("typed", s.current().mesh.Color)
	}
	s.execute(platform.KeyZ, true)
	if s.prefabProperties(s.current().id)[0].value.Overridden {
		t.Fatal("typed number is not one undo step")
	}
	click(red, -1)
	click("review", 0)
	if s.prefab.plan == nil || len(s.prefab.plan.Instances) != 3 {
		t.Fatal("missing review", s.status)
	}
	for _, v := range s.prefab.plan.Instances {
		if v.Name == "" || v.Name == "Nested" && v.Before == v.After || v.Name == "Custom" && v.Before != v.After {
			t.Fatal(v)
		}
	}
	capture("review")
	click("cancel", 0)
	if s.prefab.plan != nil || !bytes.Equal(before, source()) {
		t.Fatal("cancel changed source")
	}
	size = image.Pt(1280, 800)
	click("review", 0)
	click("apply", 0)
	if !bytes.Equal(before, source()) || s.prefabProperties(s.current().id)[0].value.Overridden {
		t.Fatal("promotion", s.status)
	}
	colors := func() map[string]float32 {
		m := map[string]float32{}
		for _, n := range s.nodes {
			m[n.name] = n.mesh.Color[0]
		}
		return m
	}
	c := colors()
	if c["Nested"] != c["Source"] || c["Source"] >= .8 || c["Custom"] != .12 {
		t.Fatal(c)
	}
	s.execute(keyPlay, false)
	if s.play == nil || colors()["Nested"] != c["Source"] {
		t.Fatal("play", s.status)
	}
	s.execute(platform.KeyEscape, false)
	s.execute(platform.KeyS, true)
	if bytes.Equal(before, source()) || s.scene.Document.Dirty() {
		t.Fatal("save", s.status)
	}
	s.execute(platform.KeyZ, true)
	if colors()["Nested"] != .8 || colors()["Source"] != c["Source"] {
		t.Fatal("undo", colors(), s.status)
	}
	s.execute(platform.KeyS, true)
	if !bytes.Equal(before, source()) {
		t.Fatal("restore source", s.status)
	}
	t.Log("confirmed red channel", c, "and restored source")
	for _, name := range []string{"lamps.scene", "lamp.prefab", "group.prefab"} {
		data, err := os.ReadFile(filepath.Join("../examples/prefabs", name))
		must(err)
		types := a.MustResource[*world.Types]()
		sc, err := world.ParseScene(data, types, world.SceneMigrations())
		must(err)
		sc.Sort()
		canonical, err := world.MarshalScene(sc, types)
		must(err)
		if !bytes.Equal(data, canonical) {
			if out := os.Getenv("TROGON_PREFAB_OUT"); out != "" {
				must(os.WriteFile(filepath.Join(out, name), canonical, 0600))
			}
			t.Error("noncanonical", name)
		}
	}
}
