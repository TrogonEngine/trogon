package gameui

import "testing"

// iterators is a frame with controls and a router that stacks two of them.
func iterators(tb testing.TB) (*Frame, *Router) {
	tb.Helper()
	s, err := Compile(&Widget{ID: "root", Box: Fill(0), Children: []*Widget{
		{ID: "play", Box: Fill(0), Action: "play"}, {ID: "quit", Box: Fill(0), Action: "quit"},
	}})
	if err != nil {
		tb.Fatal(err)
	}
	f, err := s.Layout(Viewport{Width: 100, Height: 80, Scale: 1}, nil)
	if err != nil {
		tb.Fatal(err)
	}
	r := NewRouter(Options{})
	for _, name := range []string{"hud", "pause"} {
		if err := r.Define(Layer{Name: name}, f); err != nil {
			tb.Fatal(err)
		}
		if err := r.Push(name); err != nil {
			tb.Fatal(err)
		}
	}
	return f, r
}

func TestFrameItemsAllocs(t *testing.T) {
	f, _ := iterators(t)
	n := 0
	if a := testing.AllocsPerRun(100, func() {
		for range f.Items() {
			n++
		}
	}); a != 0 || n != 101*3 {
		t.Errorf("%v allocations and %d items, want 0 and %d", a, n, 101*3)
	}
}

func TestRouterLayersAllocs(t *testing.T) {
	_, r := iterators(t)
	n := 0
	if a := testing.AllocsPerRun(100, func() {
		for range r.Layers() {
			n++
		}
	}); a != 0 || n != 101*2 {
		t.Errorf("%v allocations and %d layers, want 0 and %d", a, n, 101*2)
	}
}

func BenchmarkFrameItems(b *testing.B) {
	f, _ := iterators(b)
	b.ReportAllocs()
	for b.Loop() {
		for range f.Items() {
		}
	}
}

func BenchmarkRouterLayers(b *testing.B) {
	_, r := iterators(b)
	b.ReportAllocs()
	for b.Loop() {
		for range r.Layers() {
		}
	}
}
