package main

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/trogonengine/trogon/content/assets/bake"
	"github.com/trogonengine/trogon/content/assets/pak"
	"github.com/trogonengine/trogon/foundation/core"
	"github.com/trogonengine/trogon/foundation/core/contracts/assets"
	cw "github.com/trogonengine/trogon/foundation/core/contracts/world"
	"github.com/trogonengine/trogon/foundation/core/store"
	"github.com/trogonengine/trogon/graphics/render/scene/scenerender"
	"github.com/trogonengine/trogon/simulation/physics"
)

type componentHost struct{ core.BasePlugin }

func (componentHost) ID() string                  { return "test.components" }
func (componentHost) Requires() []core.Capability { return []core.Capability{cw.Capability} }
func (componentHost) Build(app *core.App) error   { return scenerender.RegisterComponents(app) }

// Every component the default plugins register has to be here, or a release
// refuses the scenes that use it.
func TestSceneTypesMatchPlugins(t *testing.T) {
	app := core.NewApp(store.NewPlugin(), physics.NewPlugin(), componentHost{})
	if err := app.Start(); err != nil {
		t.Fatal(err)
	}
	defer app.Shutdown()
	want, ok := app.Resource[*cw.Types]()
	if !ok {
		t.Fatal("no component types")
	}
	got, err := sceneTypes()
	if err != nil {
		t.Fatal(err)
	}
	for i := range want.Len() {
		w := want.At(i).Schema()
		if g, ok := got.ByID(w.ID); !ok {
			t.Errorf("missing %s", w.Name)
		} else if !reflect.DeepEqual(g.Schema(), w) {
			t.Errorf("%s differs", w.Name)
		}
	}
	if got.Len() != want.Len() {
		t.Errorf("%d types, the plugins register %d", got.Len(), want.Len())
	}

	// Release checks and -entry have to see every asset a component names.
	refs, err := bake.SceneReferenceTypes()
	if err != nil {
		t.Fatal(err)
	}
	for i := range got.Len() {
		s := got.At(i).Schema()
		for _, f := range s.Fields {
			if _, ok := refs.ByID(s.ID); !ok && strings.HasPrefix(f.Reference, "asset:") {
				t.Errorf("references of %s.%s are not followed", s.Name, f.Name)
			}
			// The game itself resolves the name of a video.
			if f.Kind == core.KindUUID && f.Reference == "" && s.Name != "gfx.video" {
				t.Errorf("%s.%s does not say what it refers to", s.Name, f.Name)
			}
		}
	}
}

// A map with painted clouds takes their picture along.
func TestPakClouds(t *testing.T) {
	root, dst := t.TempDir(), filepath.Join(t.TempDir(), "game.pak")
	writePakTree(t, root)
	scene := filepath.Join(root, "sky.scene")
	writeSidecar(t, scene, "world.scene")
	b, err := os.ReadFile(filepath.Join(root, "t.png"+bake.MetaExt))
	if err != nil {
		t.Fatal(err)
	}
	picture, err := bake.ParseMeta(b)
	if err != nil {
		t.Fatal(err)
	}
	write := func(id assets.GUID) {
		t.Helper()
		if err := os.WriteFile(scene, fmt.Appendf(nil, `{"schema_version":1,"entities":[
			{"id":"12340000-0000-4000-8000-000000000001","components":{"gfx.clouds":{"map":"%s"}}},
			{"id":"12340000-0000-4000-8000-000000000002","components":{"gfx.grass":{}}}]}`, id), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	args := []string{"pak", "-root", root, "-out", dst, "-entry", "sky.scene"}
	write(picture.GUID)
	if err := run(args, io.Discard); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(dst)
	if err != nil {
		t.Fatal(err)
	}
	p, err := pak.OpenBytes(data, pak.DefaultLimits())
	if err != nil || p.Len() != 2 {
		t.Fatalf("expected the scene and its cloud map, got %d entries, %v", p.Len(), err)
	}
	missing := assets.MustParseGUID("12340000-0000-4000-8000-000000000009")
	write(missing)
	if err := run(args, io.Discard); err == nil || !strings.Contains(err.Error(), "refers to missing asset") {
		t.Fatalf("a missing cloud map: %v", err)
	}
}

// A map takes its colour table and its smoke along too, whose sources have no
// material or mesh between them and the scene.
func TestPakBlobs(t *testing.T) {
	for name, field := range map[string]string{"warm.cube": `"gfx.post_volume":{"table":"%s"}`, "smoke.vdb": `"gfx.volume":{"volume":"%s"}`} {
		root, dst := t.TempDir(), filepath.Join(t.TempDir(), "game.pak")
		scene, file := filepath.Join(root, "level.scene"), filepath.Join(root, name)
		data := []byte("LUT_3D_SIZE 2\n0 0 0\n1 0 0\n0 1 0\n1 1 0\n0 0 1\n1 0 1\n0 1 1\n1 1 1\n")
		if name == "smoke.vdb" {
			var err error
			if data, err = os.ReadFile("../../content/assets/bake/vdb/testdata/float_0003.vdb"); err != nil {
				t.Fatal(err)
			}
		}
		if err := os.WriteFile(file, data, 0o600); err != nil {
			t.Fatal(err)
		}
		writeSidecar(t, scene, "world.scene")
		writeSidecar(t, file, "")
		b, err := os.ReadFile(file + bake.MetaExt)
		if err != nil {
			t.Fatal(err)
		}
		meta, err := bake.ParseMeta(b)
		if err != nil {
			t.Fatal(err)
		}
		write := func(id assets.GUID) {
			t.Helper()
			if err := os.WriteFile(scene, fmt.Appendf(nil, `{"schema_version":1,"entities":[{"id":"12340000-0000-4000-8000-000000000001","components":{`+field+`}}]}`, id), 0o600); err != nil {
				t.Fatal(err)
			}
		}
		args := []string{"pak", "-root", root, "-out", dst, "-entry", "level.scene"}
		write(meta.GUID)
		if err := run(args, io.Discard); err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if data, err = os.ReadFile(dst); err != nil {
			t.Fatal(err)
		}
		p, err := pak.OpenBytes(data, pak.DefaultLimits())
		if err != nil || p.Len() != 2 {
			t.Fatalf("%s: expected the scene and the file, got %d entries, %v", name, p.Len(), err)
		}
		write(assets.MustParseGUID("12340000-0000-4000-8000-000000000009"))
		if err := run(args, io.Discard); err == nil || !strings.Contains(err.Error(), "refers to missing asset") {
			t.Errorf("%s: a missing file: %v", name, err)
		}
	}
}
