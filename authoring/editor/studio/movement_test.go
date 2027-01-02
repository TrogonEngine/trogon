package studio

import (
	"image/png"
	"math"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/trogonengine/trogon/authoring/editor/design/map2d"
	"github.com/trogonengine/trogon/foundation/core"
	"github.com/trogonengine/trogon/foundation/core/contracts/platform"
)

func TestMovementInspector(t *testing.T) {
	root := platformMap(t)
	var base, edited map2d.Result
	t.Run("author", func(t *testing.T) {
		a := openPlatform(t, root)
		base = a.play()
		s := a.s
		d := s.scene.Document
		invalid := map2d.DefaultMovement()
		invalid.Speed = float32(math.NaN())
		if map2d.SetMovement(d, s.current().id, invalid) == nil || d.Dirty() {
			t.Fatal("invalid edit")
		}
		a.nudge("movement/open", 0, 1)
		if d.Dirty() {
			t.Fatal("opening panel changed scene")
		}
		a.nudge("movement/jump_speed", 1, 1)
		if dir := os.Getenv("TROGON_MOVEMENT_OUT"); dir != "" {
			f, err := os.Create(filepath.Join(dir, "movement.png"))
			if err != nil {
				t.Fatal(err)
			}
			defer f.Close()
			if err := png.Encode(f, s.layer); err != nil {
				t.Fatal(err)
			}
		}
		edited = a.play()
		if edited.Profile.JumpSpeed != 8.5 || edited.Hash == base.Hash {
			t.Fatal("take-off", base, edited, s.status)
		}
		a.nudge("movement/reset", 0, 1)
		if got := a.play(); got != base {
			t.Fatal("reset", got)
		}
		a.key(platform.KeyZ, true, 1)
		if got := a.play(); got != edited {
			t.Fatal("undo reset", got)
		}
		a.key(platform.KeyS, true, 1)
		if d.Dirty() {
			t.Fatal(s.status)
		}
	})
	t.Run("reopen", func(t *testing.T) {
		a := openPlatform(t, root)
		if got := a.play(); got != edited {
			t.Fatal("reopen", got)
		}
		a.key(platform.KeyZ, true, 1)
		if got := a.play(); got != base {
			t.Fatal("undo attachment", got)
		}
		a.key(platform.KeyY, true, 1)
		if got := a.play(); got != edited {
			t.Fatal("redo attachment", got)
		}
	})
}

func TestMovementRecording(t *testing.T) {
	a := openPlatform(t, platformMap(t))
	s := a.s
	app := s.scene.Document.World().App()
	jump := func() float32 {
		a.nudge("route/record", 0, 1)
		var peak float32
		for tick := 1; tick <= 120; tick++ {
			if tick == 2 {
				for _, kind := range []core.InputKind{core.InputPress, core.InputRelease} {
					if !app.Input().Push(core.InputEvent{Kind: kind, Device: core.DeviceKeyboard, Code: platform.KeySpace}) {
						t.Fatal("input rejected")
					}
				}
			}
			if err := (core.ManualDriver{}).Step(app); err != nil {
				t.Fatal(err)
			}
			if s.recording == nil {
				t.Fatal(s.status)
			}
			s.recording.sample(app.Input().Snapshot())
			s.advance(1)
			peak = max(peak, s.route.Result().Y)
		}
		recorded := s.route.Result()
		a.key(keyPlay, false, 1)
		if !strings.Contains(s.status, recorded.Profile.String()) {
			t.Fatal(s.status)
		}
		recorded.Done = true
		if replay := a.play(); replay != recorded {
			t.Fatal("replay differs", recorded, replay)
		}
		t.Logf("recorded and replayed %s, peak %.6f m, hash %x", recorded.Profile, peak, recorded.Hash)
		return peak
	}
	original := jump()
	a.nudge("movement/open", 0, 1)
	a.nudge("movement/jump_speed", 1, 4)
	a.nudge("movement/back", 0, 1)
	if higher := jump(); higher <= original {
		t.Fatal("take-off", original, higher)
	}
}
