package browser

import (
	"errors"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	projectcfg "github.com/trogonengine/trogon/authoring/editor/workspace/project"
	"github.com/trogonengine/trogon/presentation/ui/screen"
)

// The names in a glTF are percent-encoded: they lead to the file, and a move
// writes them encoded again.
func TestEncodedModelLinks(t *testing.T) {
	r, png := setup(t)
	linkOK(t, r.MkdirAll("models", 0700))
	linkOK(t, r.WriteFile("old wood.png", png, 0600))
	linkOK(t, r.WriteFile("tábua.png", png, 0600))
	linkOK(t, r.WriteFile("kit.gltf", []byte(`{"asset":{"version":"2.0"},"images":[{"uri":"old%20wood.png"},{"uri":"t%C3%A1bua.png"},{"uri":"tábua.png"}]}`), 0600))
	g, err := Inspect(t.Context(), r)
	linkOK(t, err)
	if len(g.Broken) != 0 || len(g.Consumers["old wood.png"]) != 1 || len(g.Consumers["tábua.png"]) != 2 {
		t.Fatal(g.Broken, g.Consumers)
	}
	p, err := ReviewMove(t.Context(), r, "old wood.png", "models/100% new.png")
	linkOK(t, err)
	linkOK(t, ConfirmMove(t.Context(), r, p.From, p.To, p.Token))
	if data := string(contents(t, r, "kit.gltf")); !strings.Contains(data, `{"uri":"models/100%25%20new.png"},{"uri":"t%C3%A1bua.png"}`) {
		t.Fatal(data)
	}
	if g, err = Inspect(t.Context(), r); err != nil || len(g.Broken) != 0 || len(g.Consumers["models/100% new.png"]) != 1 {
		t.Fatal(g.Broken, g.Consumers, err)
	}
}

// A named profile of the project uses files as the default setup does.
func TestProfileLinks(t *testing.T) {
	r, _ := setup(t)
	dir := r.Name()
	linkOK(t, projectcfg.Create(dir, "Game"))
	linkOK(t, projectcfg.CreateScene(dir, "scenes/arena.scene"))
	f, err := projectcfg.ReadSettings(dir)
	linkOK(t, err)
	p := f.Values.Snapshot()
	p.GameScene, p.Startup.Scenes = "scenes/arena.scene", []string{"scenes/arena.scene"}
	f.Values.Profiles = map[string]projectcfg.Profile{"Arena ~1": p}
	linkOK(t, f.Save(f.Values))
	linkOK(t, r.Mkdir("levels", 0o755))
	var by *UsedError
	if _, err := TrashAll(t.Context(), r, []Item{{Path: "scenes/arena.scene"}}, nil); !errors.As(err, &by) || by.By != projectcfg.SettingsFile {
		t.Error("trashed a scene that a profile starts with:", err)
	}
	linkOK(t, MoveAll(t.Context(), r, []Moved{{"scenes/arena.scene", "levels/arena.scene"}}, nil, nil))
	f, err = projectcfg.ReadProfile(dir, "Arena ~1")
	linkOK(t, err)
	if v := f.Values; v.GameScene != "levels/arena.scene" || !slices.Equal(v.Startup.Scenes, []string{"levels/arena.scene"}) {
		t.Error(v.GameScene, v.Startup.Scenes)
	}
	linkOK(t, f.Values.CheckFiles(dir))
}

// The settings cannot hold every name that a file may have.
func TestMoveKeepsSettingsReadable(t *testing.T) {
	r, _ := setup(t)
	dir := r.Name()
	linkOK(t, projectcfg.CreateScene(dir, "boss.scene"))
	free := func(name string) {
		t.Helper()
		linkOK(t, MoveAll(t.Context(), r, []Moved{{"boss.scene", name}}, nil, nil))
		linkOK(t, MoveAll(t.Context(), r, []Moved{{name, "boss.scene"}}, nil, nil))
	}
	free("Boss, final.scene") // the settings do not name it yet
	f, err := projectcfg.ReadSettings(dir)
	linkOK(t, err)
	f.Values.GameScene = "boss.scene"
	linkOK(t, f.Save(f.Values))
	for _, name := range []string{"Boss, final.scene", "boss 2.SCENE"} {
		if _, err := ReviewMove(t.Context(), r, "boss.scene", name); err == nil {
			t.Errorf("a move to %s breaks the settings", name)
		}
		if err := MoveAll(t.Context(), r, []Moved{{"boss.scene", name}}, nil, nil); err == nil {
			t.Errorf("moved to %s", name)
		}
	}
	free("Boss - final.scene")
	f, err = projectcfg.ReadSettings(dir)
	linkOK(t, err)
	linkOK(t, f.Values.CheckFiles(dir))
}

// screens makes a folder ui with a screen that shows some pictures of it.
func screens(t *testing.T) *os.Root {
	t.Helper()
	r, png := setup(t)
	for _, dir := range []string{"ui/icons", "menus/icons", "other"} {
		linkOK(t, r.MkdirAll(dir, 0o755))
	}
	for _, name := range []string{"ui/back.png", "ui/icons/rope.png", "ui/icons/map.png", "ui/small.png", "ui/unused.png"} {
		linkOK(t, r.WriteFile(name, png, 0o644))
	}
	linkOK(t, r.WriteFile("ui/hud.screen", []byte(`// source: "unused.png" is only a comment
Stack {
    Image { source: "back.png"; alt: "source: unused.png"; when width < 720 { source: "small.png" } }
    Image { source: item.picture }
    Image { source: "{item.picture}.png" }
    Text { text: "unused.png" }
    GridView {
        icons: ["icons/rope.png", "",
            "icons/map.png", "icons/rope.png"]
        items: ["unused.png"]
    }
}
`), 0o644))
	return r
}

func TestScreenPictures(t *testing.T) {
	r := screens(t)
	g, err := Inspect(t.Context(), r)
	linkOK(t, errors.Join(err, g.Complete()))
	for name, want := range map[string]int{"ui/back.png": 1, "ui/small.png": 1, "ui/icons/rope.png": 2, "ui/icons/map.png": 1, "ui/unused.png": 0} {
		if got := len(g.Consumers[name]); got != want || slices.Contains(g.Orphans, name) != (want == 0) {
			t.Errorf("%s is used %d times, want %d, unused: %v", name, got, want, g.Orphans)
		}
	}
	if len(g.Broken) != 0 {
		t.Error(g.Broken)
	}
	// It cannot go to the trash without the screen.
	used := []Item{{Path: "ui/icons/rope.png"}}
	var by *UsedError
	if _, err := TrashAll(t.Context(), r, used, nil); !errors.As(err, &by) || by.By != "ui/hud.screen" {
		t.Error("trashed a picture that a screen shows:", err)
	}
	if _, err := TrashAll(t.Context(), r, append(used, Item{Path: "ui/hud.screen"}), nil); err != nil {
		t.Error(err)
	}

	// A missing picture is reported, and a file that ends early stops a delete.
	linkOK(t, r.WriteFile("ui/hud.screen", []byte(`Image { source: "gone.png" }`), 0o644))
	if g, err = Inspect(t.Context(), r); err != nil || len(g.Broken) != 1 || g.Complete() != nil {
		t.Error(g.Broken, err)
	}
	linkOK(t, r.WriteFile("ui/hud.screen", []byte("Text {}\nImage { source: \"back"), 0o644))
	if g, err = Inspect(t.Context(), r); err != nil || g.Complete() == nil || !strings.Contains(g.Complete().Error(), "line 2") {
		t.Error(g.Complete(), err)
	}
}

func TestMoveScreenPictures(t *testing.T) {
	r := screens(t)
	old := string(contents(t, r, "ui/hud.screen"))
	p, err := ReviewMove(t.Context(), r, "ui/icons/rope.png", "ui/thick rope.png")
	linkOK(t, err)
	linkOK(t, ConfirmMove(t.Context(), r, p.From, p.To, p.Token))
	if got := string(contents(t, r, "ui/hud.screen")); got != strings.ReplaceAll(old, "icons/rope.png", "thick rope.png") {
		t.Fatal(got)
	}
	linkOK(t, MoveAll(t.Context(), r, []Moved{{p.To, p.From}}, nil, nil))
	if got := string(contents(t, r, "ui/hud.screen")); got != old {
		t.Fatal(got)
	}

	// A screen opens no picture outside its folder.
	before := linksSnapshot(t, r)
	for _, m := range []Moved{{"ui/back.png", "other/back.png"}, {"ui/hud.screen", "other/hud.screen"}} {
		if _, err := ReviewMove(t.Context(), r, m.From, m.To); err == nil || !strings.Contains(err.Error(), "own folder") {
			t.Error(m, err)
		}
		if err := MoveAll(t.Context(), r, []Moved{{"ui/unused.png", "other/unused.png"}, m}, nil, nil); err == nil || !strings.Contains(err.Error(), "own folder") {
			t.Error(m, err)
		}
	}
	if !maps.Equal(before, linksSnapshot(t, r)) {
		t.Error("a refused move changed files")
	}

	// Together they move, in any order.
	all := []Moved{{"ui/icons/map.png", "menus/icons/map.png"}, {"ui/back.png", "menus/back.png"}, {"ui/hud.screen", "menus/hud.screen"}, {"ui/small.png", "menus/small.png"}, {"ui/icons/rope.png", "menus/icons/rope.png"}}
	linkOK(t, MoveAll(t.Context(), r, all, nil, nil))
	if got := string(contents(t, r, "menus/hud.screen")); got != old {
		t.Error(got)
	}
	if g, err := Inspect(t.Context(), r); err != nil || len(g.Broken) != 0 || len(g.Consumers["menus/icons/rope.png"]) != 2 {
		t.Error(g.Broken, g.Consumers, err)
	}
}

// A screen uses another one of its folder as a widget, by the name of the file.
func TestScreenForms(t *testing.T) {
	r, _ := setup(t)
	linkOK(t, r.MkdirAll("menus", 0o755))
	linkOK(t, r.MkdirAll("ui", 0o755))
	text := []byte("Text { text: \"hello\" }\n")
	for _, name := range []string{"Card", "Botão", "Unused", "Old", "portrait", "gap"} {
		linkOK(t, r.WriteFile("ui/"+name+".screen", text, 0o644))
	}
	// The toolkit has a Text, so this file is no form.
	linkOK(t, r.WriteFile("ui/Text.screen", text, 0o644))
	linkOK(t, r.WriteFile("ui/hud.screen", []byte(`Column {
    gap: 4
    Card {} // Unused {}
    /* Old {
    } it's "old */
    Botão
    {}
    Text { text: "Unused {}"; when portrait and width < 720 { size: 12 } }
    Column { Card { visible: true } }
}
`), 0o644))
	load := func(name string) error {
		_, err := screen.Load(name, screen.Options{Files: r.FS()})
		return err
	}
	linkOK(t, load("ui/hud.screen"))
	g, err := Inspect(t.Context(), r)
	linkOK(t, errors.Join(err, g.Complete()))
	for name, want := range map[string]int{"Card": 2, "Botão": 1, "Unused": 0, "Old": 0, "portrait": 0, "gap": 0, "Text": 0} {
		file := "ui/" + name + ".screen"
		if got := len(g.Consumers[file]); got != want || slices.Contains(g.Orphans, file) != (want == 0) {
			t.Errorf("%s is used %d times, want %d", name, got, want)
		}
	}
	if len(g.Broken) != 0 {
		t.Error(g.Broken)
	}

	var by *UsedError
	if _, err := TrashAll(t.Context(), r, []Item{{Path: "ui/Card.screen"}}, nil); !errors.As(err, &by) || by.By != "ui/hud.screen" {
		t.Error("trashed a form that a screen uses:", err)
	}
	before := linksSnapshot(t, r)
	for _, m := range []Moved{{"ui/hud.screen", "menus/hud.screen"}, {"ui/Card.screen", "menus/Card.screen"}, {"ui/Card.screen", "ui/Badge.screen"}} {
		if _, err := ReviewMove(t.Context(), r, m.From, m.To); err == nil || !strings.Contains(err.Error(), "by its name") {
			t.Error(m, err)
		}
		if err := MoveAll(t.Context(), r, []Moved{m}, nil, nil); err == nil || !strings.Contains(err.Error(), "by its name") {
			t.Error(m, err)
		}
	}
	if !maps.Equal(before, linksSnapshot(t, r)) {
		t.Error("a refused move changed files")
	}

	// The screen itself can get another name, and all can go together.
	linkOK(t, MoveAll(t.Context(), r, []Moved{{"ui/hud.screen", "ui/top.screen"}}, nil, nil))
	linkOK(t, MoveAll(t.Context(), r, []Moved{{"ui/Card.screen", "menus/Card.screen"}, {"ui/top.screen", "menus/hud.screen"}, {"ui/Botão.screen", "menus/Botão.screen"}}, nil, nil))
	linkOK(t, load("menus/hud.screen"))
}

// The screens of the example show all of its pictures.
func TestExampleScreenPictures(t *testing.T) {
	r, _ := setup(t)
	linkOK(t, os.CopyFS(r.Name(), os.DirFS("../../examples/minimal/screens")))
	g, err := Inspect(t.Context(), r)
	linkOK(t, errors.Join(err, g.Complete()))
	pictures := 0
	for _, it := range g.Items {
		if strings.HasSuffix(it.Path, ".png") {
			if pictures++; len(g.Consumers[it.Path]) == 0 {
				t.Error("nothing uses", it.Path)
			}
		}
	}
	if pictures == 0 || len(g.Broken) != 0 {
		t.Error(pictures, g.Broken)
	}
}

// A model from outside the project brings the files it names.
func TestImportEncodedModel(t *testing.T) {
	r, png := setup(t)
	dir := t.TempDir()
	linkOK(t, os.WriteFile(filepath.Join(dir, "old wood.png"), png, 0600))
	linkOK(t, os.WriteFile(filepath.Join(dir, "kit.gltf"), []byte(`{"asset":{"version":"2.0"},"images":[{"uri":"old%20wood.png"}]}`), 0600))
	_, err := ImportFile(t.Context(), r, ".", filepath.Join(dir, "kit.gltf"))
	linkOK(t, err)
	contents(t, r, "old wood.png")
}

// A form shows a picture that it gets through a property.
func TestFormPictures(t *testing.T) {
	r := screens(t)
	linkOK(t, r.WriteFile("ui/Item.screen", []byte(`Stack {
    property icon: "small.png"
    property label: "nothing.png"
    Image { source: icon }
    Text { text: "back.png" }
}
`), 0o644))
	linkOK(t, r.WriteFile("ui/hud.screen", []byte(`Column {
    Text { text: "unused.png"; when width < 720 { text: "unused.png" } }
    Item { icon: "icons/rope.png"; label: "Rope"; when width < 720 { icon: "icons/map.png" } }
    Slot { icon: "back.png" }
    Text { text: "unused.png" }
}
`), 0o644))
	g, err := Inspect(t.Context(), r)
	linkOK(t, errors.Join(err, g.Complete()))
	for name, want := range map[string]int{"ui/back.png": 1, "ui/small.png": 1, "ui/icons/rope.png": 1, "ui/icons/map.png": 1, "ui/unused.png": 0} {
		if got := len(g.Consumers[name]); got != want {
			t.Errorf("%s is used %d times, want %d: %v", name, got, want, g.Consumers[name])
		}
	}
	if len(g.Broken) != 0 {
		t.Error(g.Broken)
	}
	var by *UsedError
	if _, err := TrashAll(t.Context(), r, []Item{{Path: "ui/icons/rope.png"}}, nil); !errors.As(err, &by) || by.By != "ui/hud.screen" {
		t.Error("trashed a picture that a form shows:", err)
	}
	linkOK(t, MoveAll(t.Context(), r, []Moved{{"ui/icons/rope.png", "ui/cord.png"}}, nil, nil))
	if text := string(contents(t, r, "ui/hud.screen")); !strings.Contains(text, `Item { icon: "cord.png"; label`) {
		t.Error(text)
	}
}
