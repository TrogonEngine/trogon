package browser

import (
	"errors"
	"os"
	"strings"
	"testing"

	"github.com/trogonengine/trogon/foundation/core/contracts/assets"
)

const woodDoc = `<?xml version="1.0"?>
<!-- type="filename" value="unused.png" -->
<materialx version="1.38" xmlns:xi="http://www.w3.org/2001/XInclude" fileprefix="tex/">
 <xi:include href="stdlib_defs.mtlx"/>
 <xi:include href='parts.mtlx'/>
 <image name="img" type="color3"><input value = 'a &amp; b.png' name="file" type="filename"/></image>
 <image name="abs" type="color3"><input name="file" type="filename" value="/wood.png"/></image>
 <image name="udim" type="color3"><input name="file" type="filename" value="w.&lt;UDIM&gt;.png"/></image>
 <standard_surface name="s1" type="surfaceshader"><input name="base_color" type="color3" nodename="img"/><input name="specular_color" type="color3" nodename="abs"/></standard_surface>
 <standard_surface name="s2" type="surfaceshader"><input name="base_color" type="color3" value="1,0,0"/></standard_surface>
 <surfacematerial name="Wood" type="material"><input name="surfaceshader" type="surfaceshader" nodename="s1"/></surfacematerial>
 <surfacematerial name="Red" type="material"><input name="surfaceshader" type="surfaceshader" nodename="s2"/></surfacematerial>
</materialx>`

const partsDoc = `<materialx version="1.38"><image name="grain" type="color3"><input name="file" type="filename" value="grain.png"/></image></materialx>`

// materialX makes a project with a document, one that it includes, and the
// images of both.
func materialX(t *testing.T) (*os.Root, Item) {
	t.Helper()
	r, png := setup(t)
	linkOK(t, r.MkdirAll("assets/tex", 0o755))
	linkOK(t, r.MkdirAll("assets/new", 0o755))
	for _, name := range []string{"assets/tex/a & b.png", "assets/wood.png", "assets/grain.png", "assets/unused.png"} {
		_, err := Import(t.Context(), r, name, png)
		linkOK(t, err)
	}
	linkOK(t, r.WriteFile("assets/parts.mtlx", []byte(partsDoc), 0o644))
	item, err := importRooted(t, r, "assets/wood.mtlx", woodDoc)
	linkOK(t, err)
	return r, item
}

// importRooted imports a document that names files from the asset folder.
func importRooted(t *testing.T, r *os.Root, name, doc string) (Item, error) {
	t.Helper()
	dir, err := r.OpenRoot("assets")
	linkOK(t, err)
	defer dir.Close()
	item, err := Import(t.Context(), dir, strings.TrimPrefix(name, "assets/"), []byte(doc))
	item.Path = name
	return item, err
}

// checkMaterialX imports the document again where it is now.
func checkMaterialX(t *testing.T, r *os.Root, name string) {
	t.Helper()
	dir, err := r.OpenRoot("assets")
	linkOK(t, err)
	defer dir.Close()
	m, err := meta(r, name)
	linkOK(t, err)
	rel := strings.TrimPrefix(name, "assets/")
	_, warnings, err := decodeWarn(t.Context(), dir, importer(name), rel, m, contents(t, r, name))
	linkOK(t, err)
	for _, w := range warnings {
		if strings.Contains(w, ".png") || strings.Contains(w, "parts.mtlx") {
			t.Fatal(w)
		}
	}
}

func TestMaterialXLinks(t *testing.T) {
	r, _ := materialX(t)
	g, err := Inspect(t.Context(), r)
	linkOK(t, errors.Join(err, g.Complete()))
	for name, want := range map[string]int{"assets/tex/a & b.png": 1, "assets/wood.png": 1, "assets/parts.mtlx": 1, "assets/grain.png": 1, "assets/unused.png": 0} {
		if got := len(g.Consumers[name]); got != want {
			t.Errorf("%s is used %d times, want %d", name, got, want)
		}
	}
	if len(g.Broken) != 0 {
		t.Error(g.Broken)
	}
	var by *UsedError
	if _, err := TrashAll(t.Context(), r, []Item{{Path: "assets/wood.png"}}, nil); !errors.As(err, &by) || by.By != "assets/wood.mtlx" {
		t.Error("trashed an image of a material:", err)
	}
	doc := "assets/wood.mtlx"
	for _, m := range []Moved{
		{"assets/tex/a & b.png", "assets/tex/c & d.png"}, // still below the prefix
		{"assets/tex/c & d.png", "assets/new/a & b.png"},
		{"assets/wood.png", "assets/new/wood.png"},
		{"assets/parts.mtlx", "assets/new/parts.mtlx"},
		{"assets/wood.mtlx", "assets/new/oak.mtlx"},
		{"assets/grain.png", "assets/tex/grain.png"},
	} {
		linkOK(t, MoveAll(t.Context(), r, []Moved{m}, nil, nil))
		if m.From == doc {
			doc = m.To
		}
		checkMaterialX(t, r, doc)
		g, err := Inspect(t.Context(), r)
		linkOK(t, errors.Join(err, g.Complete()))
		if len(g.Broken) != 0 || len(g.Direct[doc]) != 3 || m.To != doc && len(g.Consumers[m.To]) != 1 {
			t.Fatal(m, g.Broken, g.Direct, string(contents(t, r, doc)))
		}
	}
	if text := string(contents(t, r, doc)); !strings.Contains(text, `<!-- type="filename" value="unused.png" -->`) || !strings.Contains(text, `value = "/new/a &amp; b.png"`) {
		t.Fatal(text)
	}
}

// The later frames of a volume go where the first one goes.
func TestVolumeFrames(t *testing.T) {
	r, _ := setup(t)
	linkOK(t, r.MkdirAll("new", 0o755))
	for _, name := range []string{"fire_08.vdb", "fire_09.vdb", "fire_10.vdb", "fire_11.vdb"} {
		linkOK(t, r.WriteFile(name, []byte(name), 0o644))
	}
	linkOK(t, r.WriteFile("fire_08.vdb.meta", []byte(`{"schema_version":1,"guid":"`+assets.NewGUID().String()+`","importer":"vdb","settings":{"frames":3}}`), 0o644))
	g, err := Inspect(t.Context(), r)
	linkOK(t, errors.Join(err, g.Complete()))
	if len(g.Consumers["fire_09.vdb"]) != 1 || len(g.Consumers["fire_10.vdb"]) != 1 || len(g.Consumers["fire_11.vdb"]) != 0 {
		t.Fatal(g.Consumers)
	}
	var by *UsedError
	if _, err := TrashAll(t.Context(), r, []Item{{Path: "fire_10.vdb"}}, nil); !errors.As(err, &by) {
		t.Error("trashed a frame:", err)
	}
	all := []Moved{{"fire_08.vdb", "new/fire_08.vdb"}, {"fire_09.vdb", "new/fire_09.vdb"}, {"fire_10.vdb", "new/fire_10.vdb"}}
	if err := MoveAll(t.Context(), r, all[1:2], nil, nil); err == nil || !strings.Contains(err.Error(), "together") {
		t.Error("moved a frame alone:", err)
	}
	linkOK(t, MoveAll(t.Context(), r, all, nil, nil))
	if g, err = Inspect(t.Context(), r); err != nil || len(g.Consumers["new/fire_10.vdb"]) != 1 {
		t.Fatal(g.Consumers, err)
	}
}

// Every material of a document belongs to it, and not only the first.
func TestMaterialXParts(t *testing.T) {
	r, item := materialX(t)
	linkOK(t, r.MkdirAll("scenes", 0o755))
	red := assets.DeriveGUID(item.ID, assets.KindMaterial, "Red").String()
	linkOK(t, r.WriteFile("scenes/a.scene", []byte(`{"schema_version":1,"entities":[{"id":"00000000-0000-7000-8000-0000000000a1","components":{"gfx.mesh_instance":{"material":"`+red+`"}}}]}`), 0o644))
	g, err := Inspect(t.Context(), r)
	linkOK(t, errors.Join(err, g.Complete()))
	if len(g.Broken) != 0 || len(g.Consumers[item.Path]) != 1 {
		t.Fatal(g.Broken, g.Consumers[item.Path])
	}
	var by *UsedError
	if _, err := TrashAll(t.Context(), r, []Item{item}, nil); !errors.As(err, &by) || by.By != "scenes/a.scene" {
		t.Error("trashed a material in use:", err)
	}
	if _, err := Archive(t.Context(), r, item, nil); err == nil || !strings.Contains(err.Error(), "referenced by scenes/a.scene") {
		t.Error("archived a material in use:", err)
	}
	linkOK(t, r.Remove("scenes/a.scene"))
	if _, err := TrashAll(t.Context(), r, []Item{item}, nil); err != nil {
		t.Error(err)
	}
}
