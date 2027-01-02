package window

import (
	"slices"
	"testing"

	gogpu "github.com/trogonengine/platform"
)

func TestFileDrops(t *testing.T) {
	p := &Plugin{gp: gogpu.NewApp(gogpu.DefaultConfig())}
	p.bindDrops(p.gp)
	if got := p.TakeFileDrops(); got != nil {
		t.Fatalf("drops before any: %v", got)
	}
	paths := []string{"/a/tree.png", "/a/rock.gltf"}
	p.drops.enter(paths, 10, 20)
	paths[0] = "changed"
	if d, ok := p.FileDrag(); !ok || d.X != 10 || d.Y != 20 || d.Paths[0] != "/a/tree.png" {
		t.Fatalf("drag after enter = %+v, %v", d, ok)
	}
	p.drops.move(30, 40)
	if d, _ := p.FileDrag(); d.X != 30 || d.Y != 40 {
		t.Fatalf("drag after move = %+v", d)
	}
	p.drops.leave()
	if _, ok := p.FileDrag(); ok {
		t.Fatal("drag still over after leave")
	}
	p.drops.move(1, 1) // a stray move after leave starts nothing
	if _, ok := p.FileDrag(); ok {
		t.Fatal("move after leave started a drag")
	}

	p.drops.enter(nil, 0, 0) // Windows: no paths before the drop
	p.drops.drop([]string{"/b/song.ogg"}, 5, 6)
	p.drops.drop(nil, 0, 0) // nothing dropped
	if _, ok := p.FileDrag(); ok {
		t.Fatal("drag still over after drop")
	}
	got := p.TakeFileDrops()
	if len(got) != 1 || !slices.Equal(got[0].Paths, []string{"/b/song.ogg"}) || got[0].X != 5 || got[0].Y != 6 {
		t.Fatalf("drops = %+v", got)
	}
	if p.TakeFileDrops() != nil {
		t.Fatal("drops not cleared by take")
	}
}

// dragHost is a window on a display with scale 2.
type dragHost struct {
	*gogpu.App
	enter, drop func([]string, float64, float64)
	move        func(float64, float64)
}

func (h *dragHost) OnDragEnter(f func([]string, float64, float64)) *gogpu.App {
	h.enter = f
	return h.App
}
func (h *dragHost) OnDragMove(f func(float64, float64)) *gogpu.App { h.move = f; return h.App }
func (h *dragHost) OnDragDrop(f func([]string, float64, float64)) *gogpu.App {
	h.drop = f
	return h.App
}
func (*dragHost) ScaleFactor() float64 { return 2 }

// The places of a drag are in the units of the mouse pointer.
func TestFileDropsAreInPhysicalPixels(t *testing.T) {
	p := NewPlugin(Config{})
	h := &dragHost{App: p.gp}
	p.bindDrops(h)
	h.enter([]string{"/a"}, 10, 20)
	if d, _ := p.FileDrag(); d.X != 20 || d.Y != 40 {
		t.Errorf("enters at %v, %v", d.X, d.Y)
	}
	h.move(30, 40)
	if d, _ := p.FileDrag(); d.X != 60 || d.Y != 80 {
		t.Errorf("moves to %v, %v", d.X, d.Y)
	}
	h.drop([]string{"/a"}, 600, 300)
	if d := p.TakeFileDrops(); len(d) != 1 || d[0].X != 1200 || d[0].Y != 600 {
		t.Errorf("dropped %+v", d)
	}
}

func TestFileDropsKeepNewest(t *testing.T) {
	var d fileDrops
	for i := range maxDrops + 3 {
		d.drop([]string{string(rune('a' + i%26))}, float64(i), 0)
	}
	got := d.take()
	if len(got) != maxDrops || got[0].X != 3 || got[maxDrops-1].X != maxDrops+2 {
		t.Fatalf("kept %d drops, first x %v", len(got), got[0].X)
	}
}
