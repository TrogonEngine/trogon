//go:build !nullbackend

package main

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"

	"github.com/trogonengine/core"
	"github.com/trogonengine/core/contracts/platform"
)

func TestWorkPose(t *testing.T) {
	pose := func(f float32, work bool) model {
		var m model
		m.walker(vec{}, vec{}, f, 0x177553, false, work)
		return m
	}
	start, later := pose(0, true), pose(.25, true)
	idle, idleLater := pose(0, false), pose(.25, false)
	for i, part := range start.instances {
		arm := i == 2 || i == 3 || i == 6 || i == 7
		if (part.Transform != later.instances[i].Transform) != arm ||
			idle.instances[i].Transform != idleLater.instances[i].Transform {
			t.Fatal("unexpected motion at part", i)
		}
	}
}

func TestEngineKeysAndMidFallReload(t *testing.T) {
	p := plugin{g: start(t, allOptions), slot: filepath.Join(t.TempDir(), "game.save")}
	app := core.NewApp()
	if err := app.AddSystem(core.FixedUpdate, core.System{
		Name:     "village.controls",
		ReadsRes: core.Types(core.T[*core.InputSnapshot]()),
		Run:      func(ctx *core.SystemCtx) { p.input(ctx.MustResource[*core.InputSnapshot](), app.RequestQuit) },
	}); err != nil {
		t.Fatal(err)
	}
	if err := app.Start(); err != nil {
		t.Fatal(err)
	}
	defer app.Shutdown()
	key := func(k platform.Key) {
		if k != 0 {
			for _, kind := range []core.InputKind{core.InputPress, core.InputRelease} {
				if !app.Input().Push(core.InputEvent{Device: core.DeviceKeyboard, Code: uint16(k), Kind: kind}) {
					t.Fatal(k)
				}
			}
		}
		if err := (core.ManualDriver{}).Step(app); err != nil {
			t.Fatal(err)
		}
	}
	key(platform.KeyE)
	key(platform.KeyTab)
	key(platform.KeyG)
	key(platform.KeyF1 + 4)
	checkpoint := encoded(t, p.g)
	if _, active := p.g.active(); !active || !p.g.town.Airborne(tools[1]) {
		t.Fatal("keyboard actions missing")
	}
	key(platform.KeyF)
	if len(p.g.town.GroundItems(p.g.net.Region)) != 1 {
		t.Fatal("picked up before landing")
	}
	key(platform.KeyT)
	key(platform.KeyF)
	if len(p.g.town.GroundItems(p.g.net.Region)) != 0 {
		t.Fatal("pickup failed")
	}
	key(platform.KeyF1 + 8)
	if !bytes.Equal(checkpoint, encoded(t, p.g)) {
		t.Fatal("mid-air state lost")
	}
	for range stepsPerSecond / 2 {
		key(0)
	}
	key(platform.KeyF)
	if len(p.g.town.GroundItems(p.g.net.Region)) != 0 {
		t.Fatal("pickup failed after load")
	}
}

// TestRenderRoundTrip is opt-in because it needs an available graphics backend.
func TestRenderRoundTrip(t *testing.T) {
	if os.Getenv("PINEFORD_RENDER_TEST") != "1" {
		t.Skip("set PINEFORD_RENDER_TEST=1 to exercise the renderer")
	}
	g := start(t, allOptions)
	g.talk()
	g.drop()
	g.tick(0, 1)
	for range 8 {
		g.tick(0, 0)
	}
	g.ttl = 0
	a, err := capture(g, 640, 360)
	if err != nil {
		t.Fatal(err)
	}
	restored := start(t, allOptions)
	if err := restored.decode(encoded(t, g)); err != nil {
		t.Fatal(err)
	}
	b, err := capture(restored, 640, 360)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(a.Pix, b.Pix) {
		t.Fatal("render changed after mid-step restore")
	}
	// Verify world content beneath the header, not just a matching clear.
	shades := map[uint32]bool{}
	for y := 80; y < 290; y += 3 {
		for x := 120; x < 500; x += 3 {
			c := a.NRGBAAt(x, y)
			shades[uint32(c.R)<<16|uint32(c.G)<<8|uint32(c.B)] = true
		}
	}
	if len(shades) < 50 {
		t.Fatal("missing world content")
	}
}
