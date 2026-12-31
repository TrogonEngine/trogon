package core

import (
	"reflect"
	"sync"
	"testing"
	"time"
)

func TestFrameSliceHalfLifetime(t *testing.T) {
	a := NewApp()
	var update, draw []*int
	x := 7
	if err := a.AddSystem(Update, System{Name: "scratch.prepare", Run: func(c *SystemCtx) {
		next := c.FrameSlice[*int](4)
		if len(next) != 4 || cap(next) != 4 || next[0] != nil || update != nil && &update[0] != &next[0] {
			t.Fatal("update page was not cleared and reused")
		}
		update = next
		update[0] = &x
		other := c.FrameSlice[*int](1)
		other[0] = nil
		if update[0] != &x {
			t.Fatal("overlapping update reservations")
		}
	}}); err != nil {
		t.Fatal(err)
	}
	if err := a.AddSystem(Render, System{Name: "scratch.draw", Run: func(c *SystemCtx) {
		if update[0] != &x {
			t.Fatal("update storage expired before draw")
		}
		next := a.FrameSlice[*int](3)
		if next[0] != nil || draw != nil && &draw[0] != &next[0] {
			t.Fatal("redraw scratch was not cleared and reused")
		}
		draw = next
		draw[0] = &x
	}}); err != nil {
		t.Fatal(err)
	}
	if err := a.Start(); err != nil {
		t.Fatal(err)
	}
	for range 3 {
		if err := a.FrameUpdate(time.Millisecond); err != nil {
			t.Fatal(err)
		}
		for range 3 {
			if err := a.FrameDraw(); err != nil {
				t.Fatal(err)
			}
		}
	}
	if err := a.Shutdown(); err != nil {
		t.Fatal(err)
	}
	if a.frame.updateScratch.types != nil || a.frame.drawScratch.types != nil {
		t.Fatal("pages retained by stopped app")
	}
}

func TestSceneSliceEpoch(t *testing.T) {
	a := NewApp()
	if err := a.Start(); err != nil {
		t.Fatal(err)
	}
	defer a.Shutdown()
	w, err := a.CreateWorld(WorldConfig{Name: "level", Mode: WorldPlay})
	if err != nil {
		t.Fatal(err)
	}
	first := w.SceneSlice[string](2)
	first[0] = "level one"
	second := w.SceneSlice[string](4096)
	if second[0] != "" || first[0] != "level one" {
		t.Fatal("page growth reused live storage")
	}
	w.Restarted()
	if w.scratch.types != nil {
		t.Fatal("old pages retained")
	}
	next := w.SceneSlice[string](2)
	if next[0] != "" || &next[0] == &first[0] {
		t.Fatal("cross-epoch alias")
	}
	if err := a.DestroyWorld(w); err != nil {
		t.Fatal(err)
	}
	if w.scratch.types != nil {
		t.Fatal("dead world owns pages")
	}
	defer func() {
		if recover() == nil {
			t.Fatal("reserved on dead world")
		}
	}()
	w.SceneSlice[int](1)
}

func TestScratchConcurrentAndBounded(t *testing.T) {
	var s scratchArena
	var wg sync.WaitGroup
	var got [32][]int
	for i := range got {
		wg.Go(func() {
			got[i] = s.take[int](101)
			got[i][0] = i + 1
		})
	}
	wg.Wait()
	for i, r := range got {
		if r[0] != i+1 {
			t.Fatal("overlap", i)
		}
	}
	s.take[byte](2 << 20)
	s.reset()
	if len(s.types[reflect.TypeFor[byte]()].(*pages[byte]).blocks) != 0 {
		t.Fatal("retained a large spike")
	}
	if n := testing.AllocsPerRun(100, func() {
		s.take[int](101)
		s.reset()
	}); n != 0 {
		t.Fatalf("warm reservations allocated %v", n)
	}
}

func BenchmarkFrameScratch(b *testing.B) {
	var s scratchArena
	b.ReportAllocs()
	for b.Loop() {
		for range 32 {
			s.take[[4]float32](32)
		}
		s.reset()
	}
}
