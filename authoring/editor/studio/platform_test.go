package studio

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/trogonengine/trogon/authoring/editor/design/map2d"
	"github.com/trogonengine/trogon/foundation/core/contracts/platform"
)

func TestPlatformSwitch(t *testing.T) {
	root := platformMap(t)
	var after map2d.Result
	check := func(a author, on bool) {
		t.Helper()
		n := a.s.current()
		if n.oneWay != on || n.name != "Floor A" {
			t.Fatal("selected floor", n.name, n.oneWay, a.s.status)
		}
		for _, b := range a.s.buttons {
			if b.field == "platform/one_way" && b.selected == on && b.role == "switch" {
				return
			}
		}
		t.Fatal("missing one-way switch")
	}
	t.Run("edit", func(t *testing.T) {
		a := openPlatform(t, root)
		a.pick(1, -.5)
		check(a, false)
		c := sprite(a.s.current()).Color
		a.nudge("platform/one_way", 0, 1)
		check(a, true)
		if c == sprite(a.s.current()).Color {
			t.Fatal("missing one-way map colour")
		}
		a.key(platform.KeyZ, true, 1)
		check(a, false)
		if a.s.scene.Document.Dirty() {
			t.Fatal("undo did not restore clean document")
		}
		a.key(platform.KeyY, true, 1)
		check(a, true)
		after = a.play()
		a.key(platform.KeyS, true, 1)
		if a.s.scene.Document.Dirty() {
			t.Fatal(a.s.status)
		}
	})
	t.Run("reopen", func(t *testing.T) {
		a := openPlatform(t, root)
		a.pick(1, -.5)
		check(a, true)
		if result := a.play(); result != after {
			t.Fatal("replay changed after save", result, after)
		}
		a.pick(1, -.5)
		a.nudge("platform/one_way", 0, 1)
		check(a, false)
		a.key(platform.KeyZ, true, 1)
		check(a, true)
	})
}

func openMapExample(t *testing.T, file string) author {
	t.Helper()
	root := t.TempDir()
	for _, suffix := range []string{"", ".meta"} {
		data, err := os.ReadFile(filepath.Join("../examples/minimal/scenes", file+suffix))
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(root, "platform.scene"+suffix), data, 0600); err != nil {
			t.Fatal(err)
		}
	}
	return openPlatform(t, root)
}

func TestLedgeExample(t *testing.T) {
	a := openMapExample(t, "ledge.scene")
	a.key(keyPlay, false, 1)
	a.s.advance(61)
	if got := a.s.route.Result(); got.Ticks != 61 || got.Y < 1.25 || got.Y > 1.26 {
		t.Fatal("did not land", got)
	}
	a.s.advance(30)
	if got := a.s.route.Result(); got.Done || got.Y < 1.25 || got.X < 1.99 {
		t.Fatal("did not walk over the goal", got)
	}
	a.s.advance(46)
	got := a.s.route.Result()
	if !got.Reached || got.GoalTick <= 91 || got.Y > .5 {
		t.Fatal("did not drop to goal", got)
	}
	a.key(keyPlay, false, 1)
	if replay := a.play(); replay != got {
		t.Fatal("replay mismatch", replay, got)
	}
}
