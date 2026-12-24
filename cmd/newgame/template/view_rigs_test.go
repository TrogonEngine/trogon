package main

import (
	"testing"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/trogonengine/trogon/cmd/newgame/template/game"
	"github.com/trogonengine/trogon/core/contracts/gfx"
	"github.com/trogonengine/trogon/core/contracts/world"
	worldplugin "github.com/trogonengine/trogon/core/world"
	"github.com/trogonengine/trogon/mods/manager"
	"github.com/trogonengine/trogon/mods/placements"
	"github.com/trogonengine/trogon/mods/records"
	"github.com/trogonengine/trogon/mods/rigs"
	"github.com/trogonengine/trogon/render/testscene"
)

func TestPlayerSocket(t *testing.T) {
	types := world.NewTypes()
	for _, component := range []world.ComponentType{world.Define(world.IdentityTransform()), world.Define(gfx.MeshInstance{})} {
		if err := types.Add(component); err != nil {
			t.Fatal(err)
		}
	}
	store := worldplugin.NewStore(types)
	player, err := store.Spawn(placements.EntityID("@game:player"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := store.Add(player, world.TransformComponentID); err != nil {
		t.Fatal(err)
	}
	if err := draw(store, player, testscene.ShapeCube, dark); err != nil {
		t.Fatal(err)
	}
	store.Get(player, world.TransformComponentID).(*world.Transform).Position = mgl32.Vec3{3, 2, 1}

	kinds := rigs.Schema()
	base := []records.Record{
		{Kind: "joint", ID: "@game:root", Fields: map[string]any{"roll": 90}},
		{Kind: "rig", ID: "@game:rig", Fields: map[string]any{"joints": []string{"@game:root"}}},
		{Kind: "attachment", ID: "@game:lamp", Fields: map[string]any{
			"slot": "lantern", "joint": "@game:root", "mesh": testscene.MeshGUID(testscene.ShapeCube).String(), "x": 1.8, "scale": .5,
		}},
		{Kind: "appearance", ID: "@game:look", Fields: map[string]any{
			"rig": "@game:rig", "mesh": testscene.MeshGUID(testscene.ShapeSphere).String(), "blue": .6, "attachments": []string{"@game:lamp"},
		}},
	}
	m, err := manager.Base(manager.Options{Content: &records.Definition{Schema: kinds, Base: base}})
	if err != nil {
		t.Fatal(err)
	}
	defer m.Close()
	lib, err := rigs.New(m)
	if err != nil {
		t.Fatal(err)
	}
	v := view{game: &game.Game{Player: player, Rigs: lib, Appearance: "@game:look"}}
	if err := v.initRig(store); err != nil {
		t.Fatal(err)
	}
	body := store.Get(player, gfx.MeshInstanceComponentID).(*gfx.MeshInstance)
	if len(v.parts) != 1 || body.Color[2] != .6 || body.Mesh != testscene.MeshGUID(testscene.ShapeSphere).UUID() {
		t.Fatal(body, v.parts)
	}
	socket := store.Get(v.parts[0], world.TransformComponentID).(*world.Transform)
	axis := socket.Rotation.Rotate(mgl32.Vec3{1, 0, 0})
	if !socket.Position.ApproxEqual(mgl32.Vec3{3, 2.9, 1}) || !socket.Scale.ApproxEqual(mgl32.Vec3{.25, .25, .25}) ||
		axis.Sub(mgl32.Vec3{0, 1, 0}).Len() > 1e-5 {
		t.Fatal(socket)
	}
}
