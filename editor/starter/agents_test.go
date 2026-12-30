//go:build agentapi

package starter

import (
	"os"
	"path/filepath"
	"reflect"
	"testing"
	"time"

	"github.com/trogonengine/trogon/agents/attach"
	"github.com/trogonengine/trogon/assets"
	"github.com/trogonengine/trogon/core"
	"github.com/trogonengine/trogon/core/contracts/agent"
	"github.com/trogonengine/trogon/core/contracts/platform"
	"github.com/trogonengine/trogon/core/gameplay"
	"github.com/trogonengine/trogon/core/store"
	"github.com/trogonengine/trogon/editor/internal/runtimeplay"
	"github.com/trogonengine/trogon/editor/project"
	"github.com/trogonengine/trogon/mods/scripting"
	"github.com/trogonengine/trogon/physics"
)

func TestStarterRuntime(t *testing.T) {
	dir, err := os.MkdirTemp("", "game")
	if err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(dir)
	root := filepath.Join(t.TempDir(), "game")
	if err := project.CreateFrom(root, "Game", "first-person"); err != nil {
		t.Fatal(err)
	}
	src, err := openFiles(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer src.close()
	host, err := attach.New(attach.Config{Dir: dir, Window: true})
	if err != nil {
		t.Fatal(err)
	}
	g := &game{root: root, scene: project.FirstScene}
	a := core.NewApp(store.NewPlugin(), types{}, cameraType{}, assets.NewPlugin(assets.Config{Source: src}), physics.NewPlugin(), gameplay.Plugin{Before: []string{scripting.UpdateSystem}}, scripting.NewPlugin(), g, host)
	if err := g.offerRuntime(a, host); err != nil {
		t.Fatal(err)
	}
	if err := a.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := a.Shutdown(); err != nil {
			t.Fatal(err)
		}
	}()
	p := a.MustResource[*agent.Playable]()
	code, ok := p.Controls.FirstBinding("", "forward", core.DeviceKeyboard)
	if !ok || code != platform.KeyUp {
		t.Fatalf("wrong forward key %d", code)
	}
	before := p.See().(runtimeplay.State)
	restore, err := p.Mark()
	if err != nil {
		t.Fatal(err)
	}
	a.Input().Push(core.InputEvent{Source: core.SourceAgent, Kind: core.InputPress, Device: core.DeviceKeyboard, Code: code})
	for range 30 {
		if err := a.Frame(time.Second / 60); err != nil {
			t.Fatal(err)
		}
	}
	now := p.See().(runtimeplay.State)
	if now.Position[2] >= before.Position[2] || now.Tick <= before.Tick || now.Scene != project.FirstScene {
		t.Fatal(now)
	}
	for range 2 {
		if err := restore(); err != nil {
			t.Fatal(err)
		}
		if got := p.See(); !reflect.DeepEqual(got, before) {
			t.Fatal("did not restore spawn", got)
		}
		for range 30 {
			if err := a.Frame(time.Second / 60); err != nil {
				t.Fatal(err)
			}
		}
		if got := p.See(); !reflect.DeepEqual(got, now) {
			t.Fatal("different physics after restore", got)
		}
	}
	if err := g.change(a, project.FirstScene); err != nil {
		t.Fatal(err)
	}
	after := p.See().(runtimeplay.State)
	if err := restore(); err != nil {
		t.Fatal(err)
	}
	if got := p.See(); !reflect.DeepEqual(got, before) {
		t.Fatal("did not rebind the new world", got)
	}
	if after.Position != before.Position {
		t.Fatal("stale world", after.Position)
	}
}
