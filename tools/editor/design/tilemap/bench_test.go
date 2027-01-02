package tilemap

import "testing"

// BenchmarkStroke paints a long stroke on a 512 by 512 map: 4096 pointer
// samples that sweep the map in a zigzag, each joined to the last.
func BenchmarkStroke(b *testing.B) {
	m := newMap(b, 512, 512)
	pts := make([]Point, 4096)
	for i := range pts {
		pts[i] = Point{X: i % 512, Y: (i / 512 * 64) + (i%2)*7}
	}
	b.ResetTimer()
	for i := range b.N {
		tile := Tile(i % 2)
		for j := 1; j < len(pts); j++ {
			m.Line(0, pts[j-1], pts[j], tile)
		}
	}
}

// BenchmarkFlood fills all of an empty 512 by 512 map, then refills it.
func BenchmarkFlood(b *testing.B) {
	m := newMap(b, 512, 512)
	b.ResetTimer()
	for i := range b.N {
		if m.Flood(0, Point{X: 256, Y: 256}, Tile(i%2)) != 512*512 {
			b.Fatal("partial fill")
		}
	}
}

// BenchmarkFloodMaze fills a 512 by 512 serpentine, the fill's worst case
// for seeds: one region that turns back on every other row.
func BenchmarkFloodMaze(b *testing.B) {
	m := newMap(b, 512, 512)
	for y := 1; y < 512; y += 2 {
		gap := 0
		if y%4 == 1 {
			gap = 511
		}
		m.Rect(0, Point{X: 0, Y: y}, Point{X: 511, Y: y}, 9)
		m.Set(0, Point{X: gap, Y: y}, Empty)
	}
	b.ResetTimer()
	for i := range b.N {
		m.Flood(0, Point{X: 0, Y: 0}, Tile(i%2))
	}
}

// BenchmarkWrite is the cost a finished stroke adds on top of painting:
// encoding a busy 512 by 512 map, two layers, and reading it back.
func BenchmarkWrite(b *testing.B) {
	m := newMap(b, 512, 512)
	m.AddLayer("Detail")
	for y := range 512 {
		for x := range 512 {
			m.Set(0, Point{X: x, Y: y}, Tile((x/3+y/5)%7))
		}
	}
	m.Rect(1, Point{X: 100, Y: 100}, Point{X: 300, Y: 200}, 4)
	b.ResetTimer()
	for range b.N {
		data, err := m.Marshal()
		if err != nil {
			b.Fatal(err)
		}
		if _, err := Unmarshal(data); err != nil {
			b.Fatal(err)
		}
	}
}
