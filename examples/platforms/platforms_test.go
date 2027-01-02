package main

import (
	"image/png"
	"os"
	"path/filepath"
	"testing"
	"uuid"

	"github.com/go-gl/mathgl/mgl32"

	"github.com/trogonengine/trogon/foundation/core"
	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
	"github.com/trogonengine/trogon/foundation/core/contracts/world"
	"github.com/trogonengine/trogon/foundation/core/store"
)

// The plugins need no window or GPU: this is how to test gameplay.
func TestPlatformMovesAndReports(t *testing.T) {
	lift := uuid.MustParse("0193a000-0000-7000-8000-00000000beef")
	stops := &Stops{}
	app := core.NewApp(store.NewPlugin(), &Platforms{Tracks: []Track{{Entity: lift, To: mgl32.Vec3{0, 4, 0}, Ticks: 4}}}, stops)
	if err := app.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := app.Shutdown(); err != nil {
			t.Error(err)
		}
	}()
	w, err := app.CreateWorld(core.WorldConfig{Name: "play:test", Mode: core.WorldPlay})
	if err != nil {
		t.Fatal(err)
	}
	s, _ := world.StoreOf(w)
	e, err := s.Spawn(lift)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.Add(e, world.TransformComponentID); err != nil {
		t.Fatal(err)
	}
	for tick, want := range []float32{1, 2, 3, 4, 3, 2, 1, 0, 1} {
		if err := (core.ManualDriver{}).Step(app); err != nil {
			t.Fatal(err)
		}
		if y := s.Get(e, world.TransformComponentID).(*world.Transform).Position[1]; y != want {
			t.Fatalf("tick %d: y=%g, want %g", tick+1, y, want)
		}
	}
	// Arrivals at ticks 4 and 8, each seen one tick later.
	if stops.Count[lift] != 2 {
		t.Fatalf("arrivals: %d", stops.Count[lift])
	}
}

func TestRenderedFrameChanges(t *testing.T) {
	if testing.Short() {
		t.Skip("renders two frames on the CPU")
	}
	var frames [2][]byte
	for i, ticks := range []int{1, 90} {
		path := filepath.Join(t.TempDir(), "frame.png")
		if err := run(path, ticks, gfx.BackendSoftware); err != nil {
			t.Fatal(err)
		}
		f, err := os.Open(path)
		if err != nil {
			t.Fatal(err)
		}
		img, err := png.Decode(f)
		f.Close()
		if err != nil {
			t.Fatal(err)
		}
		// The sphere rises out of the middle of the frame.
		b := img.Bounds()
		r, g, bl, _ := img.At(b.Dx()/2, b.Dy()*2/5).RGBA()
		frames[i] = []byte{byte(r >> 8), byte(g >> 8), byte(bl >> 8)}
	}
	if string(frames[0]) == string(frames[1]) {
		t.Fatalf("the platforms did not move on screen: %v", frames[0])
	}
}
