package scenerender

import (
	"log/slog"
	"testing"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/trogonengine/trogon/foundation/core/contracts/assets"
	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
	"github.com/trogonengine/trogon/foundation/core/contracts/world"
	"github.com/trogonengine/trogon/graphics/render"
	"github.com/trogonengine/trogon/graphics/render/backend/null"
	"uuid"
)

func TestScheduledCut(t *testing.T) {
	const limit = 2 * 4 * 130 * 130
	run := func(forecast bool) (late int) {
		dev := null.New(null.Config{Lag: 2})
		defer dev.Close()
		r, err := render.New(dev, render.Config{GeometryStreaming: true, VirtualTextures: true, DisableRayTracing: true, ShadowSize: 64, ProbeSize: 16})
		if err != nil {
			t.Fatal(err)
		}
		defer r.Close()
		m := gridAsset(80)
		reg := &streamingAssets{roomAssets: roomAssets{t: t, held: map[assets.Handle]bool{}, meshes: meshes{mesh: m, rev: 1}, mat: assets.DefaultMaterial(), tex: assets.Texture{Name: "mural", Format: assets.TexRGBA8SRGB, Width: 2048, Height: 2048, Mips: [][]byte{make([]byte, 2048*2048*4)}}}}
		reg.mat.Textures[assets.SlotBaseColor].Texture = assets.GUID{15: 3}
		_, _, store := morphScene(t, m)
		obj := gfx.DefaultMeshInstance()
		obj.Mesh, obj.Material = uuid.UUID{15: 1}, uuid.UUID{15: 2}
		e := store.at(mgl32.Vec3{}, gfx.MeshInstanceComponentID, &obj)
		e[world.GlobalTransformComponentID].(*world.GlobalTransform).Scale = mgl32.Vec3{4, 4, 1}
		p := NewPlugin(Config{SharedUploadBytes: limit, VirtualFadeFrames: 3, GeometryTransitionFrames: 3})
		p.reg, p.log, p.r, p.publishing = reg, slog.New(slog.DiscardHandler), r, 1
		defer p.Shutdown(nil)
		v := gfx.View{Width: 512, Height: 512, Proj: gfx.PerspectiveReverseZ(1, 1, .1), View: mgl32.Translate3D(0, 0, -2)}
		away := v
		away.View = mgl32.Translate3D(-40, 0, -2)
		var geo, tiles, peak int
		draw := func(view gfx.View) bool {
			packet := &gfx.FramePacket{Views: []gfx.View{view}}
			p.draw(nil, r, store, packet)
			p.sweep(1)
			if len(packet.Views) != 1 || len(packet.Instances) == 0 {
				t.Fatal("forecast leaked into output")
			}
			g, c := p.GeometryStats().UploadedBytes, p.TileUploadBytes()
			geo += g
			tiles += c
			peak = max(peak, g+c)
			if peak > limit {
				t.Fatal("combined budget", peak)
			}
			return p.pending > 0
		}
		draw(away)
		if forecast {
			if err = p.SetUpcomingViews(v); err != nil {
				t.Fatal(err)
			}
			for range 100 {
				if !draw(away) {
					break
				}
			}
			if geo == 0 || tiles == 0 {
				t.Fatal("forecast skipped a resource", geo, tiles)
			}
			if err = p.SetUpcomingViews(); err != nil {
				t.Fatal(err)
			}
		}
		for late < 100 && draw(v) {
			late++
		}
		if late >= 100 || geo == 0 || tiles == 0 {
			t.Fatal("did not converge", late, geo, tiles)
		}
		t.Log("forecast", forecast, "late frames", late, "mesh", geo, "tiles", tiles, "peak", peak)
		return late
	}
	if cold, warm := run(false), run(true); cold <= 0 || warm != 0 {
		t.Fatal("cut", cold, warm)
	}
}

func TestTransferValue(t *testing.T) {
	var b jointBudget
	var mesh, tile streamDemand
	for _, big := range []bool{false, true} {
		value := 1.
		if big {
			value = 100
		}
		b.offers = []transferOffer{{demand: &mesh, benefit: value, cost: 200, units: 1}, {demand: &tile, benefit: 10, cost: 100, units: 2, tile: true}}
		b.allocate(200)
		if (mesh.allowance > 0) != big || (tile.allowance > 0) == big {
			t.Fatal(mesh, tile)
		}
	}
}
