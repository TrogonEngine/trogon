package game

import (
	"errors"
	"testing"
)

// A HUD and a menu at 1080p, where one item of the menu changes.
func BenchmarkImageOneChange(b *testing.B) {
	w := start(b)
	w.Resize(1920, 1080)
	if err := errors.Join(w.Show("hud"), w.Open("bag")); err != nil {
		b.Fatal(err)
	}
	for range 5 {
		w.Image()
	}
	items := w.items.Get()
	b.ReportAllocs()
	b.ResetTimer()
	i := 0
	for b.Loop() {
		i++
		w.items.Set(items[:5+i%2])
		w.Image()
	}
}
