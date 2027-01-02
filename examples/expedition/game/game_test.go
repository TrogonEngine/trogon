package main

import (
	"image"
	"testing"

	"github.com/trogonengine/trogon/content/plugin/trail"
	"github.com/trogonengine/trogon/simulation/navigation"
)

func TestCourier(t *testing.T) {
	g := &game{}
	b := trail.Board{Request: initial(2), Tiles: make([]byte, cols*rows)}
	g.commit(b, []nav.Cell{b.Start, b.Goal}, true)
	for range 10 {
		g.step()
	}
	x := g.x
	if x <= 1 || x >= 2 {
		t.Fatal(x)
	}
	b = g.current()
	b.Goal = nav.Cell{X: 2, Z: 1}
	g.commit(b, []nav.Cell{b.Start, b.Goal}, false)
	if g.x != x || g.remaining[0] != b.Start {
		t.Fatal("lost mid-cell position")
	}
	// The cached route must finish even with no workers attached.
	for range 250 {
		g.step()
	}
	if g.x != 2 || g.z != 1 || len(g.remaining) > 0 {
		t.Fatal(g)
	}
}

func TestViewport(t *testing.T) {
	for _, size := range []image.Point{{X: 640, Y: 360}, {X: 781, Y: 596}} {
		l := fit(image.Rectangle{Max: size})
		for z := range rows {
			for x := range cols {
				c, ok := l.cell(l.x+x*l.size+l.size/2, l.y+z*l.size+l.size/2)
				if !ok || c.X != x || c.Z != z {
					t.Fatal(x, z, c)
				}
			}
		}
		if _, ok := l.cell(l.x-1, l.y); ok {
			t.Fatal("outside left")
		}
		if _, ok := l.cell(l.x, l.y+l.size*rows); ok {
			t.Fatal("outside bottom")
		}
	}
}
