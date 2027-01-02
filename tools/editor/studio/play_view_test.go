package studio

import (
	"bytes"
	"image"
	"slices"
	"strings"
	"testing"
	"uuid"

	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
	"github.com/trogonengine/trogon/foundation/core/contracts/physics"
	"github.com/trogonengine/trogon/foundation/core/contracts/platform"
	"github.com/trogonengine/trogon/foundation/core/contracts/world"
	"github.com/trogonengine/trogon/foundation/core/contracts/world/worldtest"
)

func hasField(s *studio, field string) bool {
	s.paint(testSize)
	return slices.ContainsFunc(s.buttons, func(b button) bool { return b.field == field })
}

func TestPlaySaysWhyNothingMoves(t *testing.T) {
	s := hierarchyStudio(t)
	s.execute(keyPlay, false)
	if s.playing.still == "" || !strings.Contains(s.status, "Nothing moves") || !hasField(s, "play/still/card") {
		t.Fatal("no reason", s.status)
	}
	clickField(t, s, "play/still/close")
	if hasField(s, "play/still/card") {
		t.Fatal("the card stays")
	}
	s.execute(keyPlay, false)

	// Physics runs in 3D. In the 2D view a body moves only in the game
	// program, and the reason says so.
	s = partStudio(t)
	selectObjects(t, s, 3)
	addTestPart(t, s, physics.RigidBodyComponentID)
	s.execute(keyPlay, false)
	if s.playing.still != "" {
		t.Fatal(s.playing.still)
	}
	s.execute(keyPlay, false)
	s.show(1)
	s.execute(keyPlay, false)
	if !strings.Contains(s.playing.still, "In the 2D view") {
		t.Fatal(s.playing.still)
	}
	s.execute(keyPlay, false)
	s.script = func(world.Store, uint64) error { return nil }
	s.execute(keyPlay, false)
	if s.play == nil || s.playing.still != "" {
		t.Fatal("something moves here", s.playing.still)
	}
}

func TestPlayHidesIconsAndGrid(t *testing.T) {
	s := hierarchyStudio(t)
	drawn := func() (grid, boxes int) {
		st := s.view.store()
		for _, g := range s.view.grid {
			if st.Get(g, gfx.MeshInstanceComponentID).(*gfx.MeshInstance).Mesh != (uuid.UUID{}) {
				grid++
			}
		}
		for _, g := range s.view.cubes {
			if st.Get(g, gfx.MeshInstanceComponentID).(*gfx.MeshInstance).Mesh != (uuid.UUID{}) {
				boxes++
			}
		}
		return grid, boxes
	}
	s.redraw()
	grid, boxes := drawn()
	if grid == 0 {
		t.Fatal("no grid to hide")
	}
	s.execute(keyPlay, false)
	s.redraw()
	if g, b := drawn(); g != 0 || b != 0 {
		t.Fatal("still there", g, b)
	}
	s.runCommand(findCommand(s.commandList(), "view.playicons"))
	if g, b := drawn(); g != grid || b != boxes {
		t.Fatal("the switch does nothing", g, b)
	}
	s.runCommand(findCommand(s.commandList(), "view.playicons"))
	s.execute(keyPlay, false)
	s.redraw()
	if g, b := drawn(); g != grid || b != boxes {
		t.Fatal("Stop must bring them back", g, b)
	}
}

func TestPlayInWholeWindow(t *testing.T) {
	for _, size := range []image.Point{testSize, {X: 960, Y: 600}, {X: 1100, Y: 700}} {
		s := hierarchyStudio(t)
		s.paint(size)
		before := s.viewRect(s.size)
		s.togglePlayFull()
		if s.viewRect(s.size) != before {
			t.Fatal("only Play may take the window")
		}
		s.execute(keyPlay, false)
		s.paint(size)
		if v := s.viewRect(s.size); v.Dx() != s.size.X || v.Dy() < before.Dy() {
			t.Fatal("view", v)
		}
		for i, b := range s.buttons {
			for _, other := range s.buttons[:i] {
				if b.bounds.Max.Y <= topH && b.bounds.Overlaps(other.bounds) {
					t.Error(size, b.name, "covers", other.name)
				}
			}
			if !b.bounds.In(image.Rectangle{Max: s.size}) {
				t.Error("outside", b.name, b.bounds)
			}
			if strings.HasPrefix(b.field, "part/") {
				t.Error("a panel is still there:", b.name)
			}
		}
		s.execute(keyPlay, false)
		if s.viewRect(s.size) != before {
			t.Fatal("Stop must bring the panels back")
		}
	}
}

func TestSlowMotionAndRestart(t *testing.T) {
	s := hierarchyStudio(t)
	if s.canRestart() == nil {
		t.Fatal("nothing to restart")
	}
	s.execute(keyPlay, false)
	run := func(frames int) uint64 {
		from := s.play.Tick
		for range frames {
			s.advance(s.slowed(1))
		}
		return s.play.Tick - from
	}
	for _, want := range []uint64{8, 4, 2, 8} {
		if got := run(8); got != want {
			t.Fatal("ticks", got, want)
		}
		s.nextSpeed()
	}
	s.playing.slow = 2
	s.hold(true)
	if s.stepPlay(); run(4) != 0 {
		t.Fatal("paused")
	}
	before := docBytes(t, s)
	s.access.shift = true
	s.pressKey(platform.KeyR, true)
	s.access.shift = false
	if s.play == nil || s.play.Tick != 0 || s.held || !bytes.Equal(before, docBytes(t, s)) {
		t.Fatal("restart", s.status)
	}
	if s.playing.slow != 2 {
		t.Fatal("the speed stays")
	}
}

func TestWatchValues(t *testing.T) {
	s := hierarchyStudio(t)
	selectObjects(t, s, 4)
	before := docBytes(t, s)
	s.runCommand(findCommand(s.commandList(), "play.watch"))
	clickField(t, s, "sheet/watch/world.transform/position")
	s.closeSheet()
	if len(s.playing.watch) != 1 || !bytes.Equal(before, docBytes(t, s)) {
		t.Fatal("watch", s.playing.watch)
	}
	value := func() string {
		s.paint(testSize)
		for _, b := range s.buttons {
			if strings.HasPrefix(b.field, "play/watch/") && b.role == "listitem" {
				return b.value
			}
		}
		return ""
	}
	if value() != "" {
		t.Fatal("only during Play")
	}
	s.execute(keyPlay, false)
	if v := value(); v != "-2  1  0" {
		t.Fatal(v)
	}
	st := s.play.Store()
	obj, _ := st.Lookup(worldtest.ID(4))
	st.Get(obj, world.TransformComponentID).(*world.Transform).Position = vec{5, 1, 0}
	if v := value(); v != "5  1  0" {
		t.Fatal(v)
	}
	if err := st.Destroy(obj); err != nil {
		t.Fatal(err)
	}
	if v := value(); v != "–" {
		t.Fatal("gone", v)
	}
	clickField(t, s, "play/watch/"+watchKey(s.playing.watch[0].field)+"/off")
	if len(s.playing.watch) != 0 {
		t.Fatal("still watched")
	}
}

func TestTourWaitsForStop(t *testing.T) {
	s := hierarchyStudio(t)
	s.startTour()
	if !hasField(s, "tour/card") {
		t.Fatal("no tour")
	}
	s.execute(keyPlay, false)
	if hasField(s, "tour/card") {
		t.Fatal("the tour covers the game")
	}
	s.execute(keyPlay, false)
	if !hasField(s, "tour/card") {
		t.Fatal("the tour is gone")
	}
}
