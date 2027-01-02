package starter

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"

	"github.com/trogonengine/trogon/authoring/editor/workspace/project"
	"github.com/trogonengine/trogon/content/assets"
	"github.com/trogonengine/trogon/foundation/core"
	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
	"github.com/trogonengine/trogon/foundation/core/contracts/platform"
	"github.com/trogonengine/trogon/foundation/core/contracts/world"
	"github.com/trogonengine/trogon/foundation/core/store"
	"github.com/trogonengine/trogon/simulation/physics"
)

// cameraType registers what the renderer does in the game.
type cameraType struct{ core.BasePlugin }

func (cameraType) ID() string                  { return "test.camera" }
func (cameraType) Requires() []core.Capability { return []core.Capability{world.Capability} }
func (cameraType) Build(a *core.App) error {
	return world.Register(a, world.Define[gfx.Camera](gfx.DefaultCamera()))
}

// The player of the first person template stands on the floor, walks where the
// keys say, jumps and turns.
func TestFirstPersonTemplate(t *testing.T) {
	root := filepath.Join(t.TempDir(), "game")
	if err := project.CreateFrom(root, "Game", "first-person"); err != nil {
		t.Fatal(err)
	}
	if got, err := find(root); err != nil || got != root {
		t.Fatal(got, err)
	}
	src, err := openFiles(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	g := &game{root: root, scene: project.FirstScene}
	a := core.NewApp(store.NewPlugin(), types{}, cameraType{}, assets.NewPlugin(assets.Config{Source: src}), physics.NewPlugin(), g)
	if err := a.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := a.Shutdown(); err != nil {
			t.Error(err)
		}
	}()
	st, _ := world.StoreOf(g.world)
	player, eyes, ok := findPlayer(st)
	if !ok || eyes == (world.Entity{}) {
		t.Fatal("no player with a camera")
	}
	if _, ok := camera(st, 1.5); !ok {
		t.Fatal("no camera")
	}
	at := func() [3]float32 { return st.Get(player, world.TransformComponentID).(*world.Transform).Position }
	run := func(ticks int) {
		t.Helper()
		for range ticks {
			if err := a.Frame(time.Second / 60); err != nil {
				t.Fatal(err)
			}
		}
	}
	key := func(k platform.Key, down bool) {
		kind := core.InputRelease
		if down {
			kind = core.InputPress
		}
		a.Input().Push(core.InputEvent{Kind: kind, Device: core.DeviceKeyboard, Code: k})
	}
	run(60)
	from := at()
	if from[1] < -.1 || from[1] > .1 {
		t.Fatal("not on the floor", from)
	}
	key(platform.KeyW, true)
	run(60)
	key(platform.KeyW, false)
	if to := at(); from[2]-to[2] < 2 {
		t.Fatal("W must walk forward", from, to)
	}
	key(platform.KeySpace, true)
	run(12)
	key(platform.KeySpace, false)
	if up := at(); up[1] < .5 {
		t.Fatal("Space must jump", up)
	}
	run(90)
	if down := at(); down[1] > .1 {
		t.Fatal("and land", down)
	}
	// A controller does the same.
	pad := func(kind core.InputKind, code uint16, x float32) {
		a.Input().Push(core.InputEvent{Kind: kind, Device: core.DeviceGamepad, Pad: 1, Code: code, X: x})
	}
	from = at()
	pad(core.InputAxis, platform.PadLeftY, 1)
	run(30)
	pad(core.InputAxis, platform.PadLeftY, 0)
	if to := at(); to[2]-from[2] < 1 {
		t.Fatal("the stick must walk back", from, to)
	}
	pad(core.InputPress, platform.PadSouth, 0)
	run(12)
	pad(core.InputRelease, platform.PadSouth, 0)
	if up := at(); up[1] < .5 {
		t.Fatal("the button must jump", up)
	}
	run(90)
	turned := func() float32 { return heading(st.Get(player, world.TransformComponentID).(*world.Transform).Rotation) }
	pad(core.InputAxis, platform.PadRightX, -1)
	run(6)
	pad(core.InputAxis, platform.PadRightX, 1)
	run(6)
	pad(core.InputAxis, platform.PadRightX, 0)
	run(1)
	if yaw := turned(); yaw < -.01 || yaw > .01 {
		t.Fatal("the stick must turn both ways alike", yaw)
	}
	// A drag to the right with the right button turns right.
	mouse := func(kind core.InputKind, x float32) {
		a.Input().Push(core.InputEvent{Kind: kind, Device: core.DeviceMouse, Code: platform.MouseRight, X: x})
	}
	a.Input().Push(core.InputEvent{Kind: core.InputPointer, X: 100})
	mouse(core.InputPress, 0)
	run(1)
	a.Input().Push(core.InputEvent{Kind: core.InputPointer, X: 200})
	run(1)
	if yaw := heading(st.Get(player, world.TransformComponentID).(*world.Transform).Rotation); yaw > -.2 || yaw < -.4 {
		t.Fatal("turn", yaw)
	}
}

func TestFindRefusesOtherFolders(t *testing.T) {
	t.Chdir(t.TempDir())
	if _, err := find(""); err == nil {
		t.Fatal("this is no project")
	}
	if _, err := firstScene(t.TempDir(), project.Settings{}); err == nil {
		t.Fatal("no scene here")
	}
}

// The program of the template builds from the checkout that made it.
func TestTemplateProgramBuilds(t *testing.T) {
	if testing.Short() {
		t.Skip("runs the Go tool")
	}
	root := filepath.Join(t.TempDir(), "game")
	if err := project.CreateFrom(root, "Game", "first-person"); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(root, "go.work")); errors.Is(err, os.ErrNotExist) {
		t.Skip("not built from a checkout")
	}
	cmd := exec.Command("go", "build", "-buildvcs=false", "-mod=readonly", "-o", filepath.Join(t.TempDir(), "game"), "./game")
	cmd.Dir = root
	cmd.Env = append(os.Environ(), "GOWORK=", "GOFLAGS=", "GOPROXY=off")
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
}
