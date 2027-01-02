package main

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/trogonengine/trogon/cmd/newgame/template/game"
	"github.com/trogonengine/trogon/content/assets"
	"github.com/trogonengine/trogon/content/assets/pak"
	"github.com/trogonengine/trogon/content/mods/manager"
	modruntime "github.com/trogonengine/trogon/content/mods/runtime"
	"github.com/trogonengine/trogon/foundation/core"
	contract "github.com/trogonengine/trogon/foundation/core/contracts/assets"
	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
	"github.com/trogonengine/trogon/foundation/core/contracts/platform"
	"github.com/trogonengine/trogon/foundation/core/store"
	"github.com/trogonengine/trogon/graphics/render"
	"github.com/trogonengine/trogon/graphics/render/backend/null"
	"github.com/trogonengine/trogon/graphics/render/scene/scenerender"
	"github.com/trogonengine/trogon/graphics/render/scene/shapes"
	"github.com/trogonengine/trogon/simulation/physics"
	"github.com/trogonengine/trogon/testing/trogontest"
)

func testBody(t *testing.T) manager.Options {
	t.Helper()
	o := optionsFor(t.TempDir())
	dir := filepath.Join(o.Dir, "body")
	if err := os.Mkdir(dir, 0755); err != nil {
		t.Fatal(err)
	}
	meshID := contract.MustParseGUID("0193f000-0000-7000-8000-000000000001")
	modelID := contract.MustParseGUID("0193f000-0000-7000-8000-000000000002")
	mesh := shapes.MeshAsset(shapes.CubeMesh())
	node := contract.ModelNode{Parent: -1, Rotation: [4]float32{0, 0, 0, 1}, Scale: [3]float32{1, 1, 1}}
	b := contract.Binding{Node: 0, Joints: []uint32{1}, InverseBind: [][16]float32{mgl32.Ident4()}}
	for range mesh.VertexCount {
		b.Vertices = append(b.Vertices, contract.Influence{Weights: [4]float32{1}})
	}
	model := contract.Model{Nodes: []contract.ModelNode{node, node}, Bindings: []contract.Binding{b}}
	model.Nodes[0].Mesh = meshID
	model.Nodes[1].Name = "body:root"
	var pack bytes.Buffer
	if err := pak.Write(&pack, []pak.Entry{
		{GUID: meshID, Data: contract.EncodeMesh(meshID, mesh)},
		{GUID: modelID, Data: contract.EncodeModel(modelID, &model)},
	}); err != nil {
		t.Fatal(err)
	}
	const data = `{"records":[
		{"kind":"joint","id":"body:root","fields":{"x":0}},
		{"kind":"rig","id":"body:bones","fields":{"joints":["body:root"]}},
		{"kind":"bone_key","id":"body:start","fields":{"time":0}},
		{"kind":"bone_key","id":"body:end","fields":{"time":1,"x":1}},
		{"kind":"channel","id":"body:wave","fields":{"joint":"body:root","keys":["body:start","body:end"]}},
		{"kind":"motion","id":"body:walk","fields":{"rig":"body:bones","channels":["body:wave"],"loop":true}},
		{"kind":"appearance","id":"body:skin","fields":{"rig":"body:bones","mesh":"0193f000-0000-7000-8000-000000000001","skin":"0193f000-0000-7000-8000-000000000002"}},
		{"kind":"player","id":"@game:player","fields":{"appearance":"body:skin","walk_motion":"body:walk"}}
	]}`
	for file, contents := range map[string][]byte{"mod.json": []byte(`{"id":"body"}`), "records.json": []byte(data), "assets.pak": pack.Bytes()} {
		if err := os.WriteFile(filepath.Join(dir, file), contents, 0600); err != nil {
			t.Fatal(err)
		}
	}
	return o
}

// Run the real plugin schedule and uploads on a validating device. Inspect the
// published frame, including frames after renderer replacement.
func TestSkinAfterExtraction(t *testing.T) {
	o := testBody(t)
	source := assets.NewMemSource()
	for _, b := range shapes.Assets() {
		if err := source.Put(b); err != nil {
			t.Fatal(err)
		}
	}
	g := new(game.Game)
	v := &view{game: g, follow: true}
	r := render.NewPlugin(render.Config{ShadowSize: 64, ProbeSize: 16})
	app := core.NewApp(null.NewPlugin(null.Config{}), r, store.NewPlugin(), assets.NewPlugin(assets.Config{Source: source}), physics.NewPlugin(),
		scenerender.NewPlugin(scenerender.Config{World: game.WorldName, Width: 256, Height: 144}), g, v, modruntime.NewPlugin(o))
	if err := app.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := app.Shutdown(); err != nil {
			t.Error(err)
		}
	}()
	app.Input().Push(core.InputEvent{Kind: core.InputPress, Device: core.DeviceKeyboard, Code: platform.KeyD})
	for pass := range 2 {
		if pass == 1 {
			app.Input().Push(core.InputEvent{Kind: core.InputRelease, Device: core.DeviceKeyboard, Code: platform.KeyD})
			if err := r.Rebuild(app, nil); err != nil {
				t.Fatal(err)
			}
		}
		// Assets load and upload on other goroutines, so run frames until
		// the player is drawn rather than a fixed number of them.
		frames := 0
		trogontest.FrameUntil(t, app, time.Second/60+1, fmt.Sprint("animated player, pass ", pass), func() bool {
			frames++
			if r.Err() != nil {
				t.Fatal(r.Err())
			}
			pk, published := app.MustResource[*gfx.Packets]().Front()
			if !published || len(pk.Palettes) != 1 || len(pk.Joints) != 1 || frames <= 10 {
				return false
			}
			for _, in := range pk.Instances {
				if in.Entity != v.actor.id {
					continue
				}
				if in.Palette != 1 || in.Mesh != v.actor.mesh || v.actor.renderer != app.MustResource[gfx.Renderer]() {
					t.Fatal("stale player mesh")
				}
				if pass == 0 && pk.Joints[0][12] <= 0 || pass == 1 && pk.Joints[0][12] != 0 {
					t.Fatal("motion not reflected in palette", pass, pk.Joints)
				}
				return true
			}
			return false
		})
		if v.actor.warned {
			t.Fatal("warned while drawing the animated player", pass)
		}
	}
}

func TestBadSkinReplacementRejected(t *testing.T) {
	o := testBody(t)
	modelID := contract.MustParseGUID("0193f000-0000-7000-8000-000000000002")
	var pack bytes.Buffer
	if err := pak.Write(&pack, []pak.Entry{{GUID: modelID, Data: contract.EncodeBlob(modelID, []byte("wrong type"))}}); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(o.Dir, "z.pak"), pack.Bytes(), 0600); err != nil {
		t.Fatal(err)
	}
	m, err := manager.Open(o)
	if err != nil {
		t.Fatal(err)
	}
	defer m.Close()
	if m.Verify() == nil || m.List()[0].Order != 1 || m.List()[1].Problem == "" {
		t.Fatal(m.List())
	}
	data, ok, err := m.Read(modelID)
	if err != nil || !ok {
		t.Fatal(err)
	}
	if _, _, err = contract.DecodeModel(data, contract.DefaultLimits()); err != nil {
		t.Fatal("bad pack escaped staged validation", err)
	}
}
