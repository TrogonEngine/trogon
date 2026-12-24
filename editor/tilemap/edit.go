package tilemap

// The brush operations change one layer in place and return how many
// cells changed. Cells outside the map are skipped, so a stroke or a
// rectangle may start or end off the map.

// Set puts tile t in cell p of layer l.
func (m *Map) Set(l int, p Point, t Tile) int {
	if l < 0 || l >= len(m.Layers) || !m.Contains(p) {
		return 0
	}
	c := &m.Layers[l].cells[p.Y*m.Width+p.X]
	if *c == t {
		return 0
	}
	*c = t
	return 1
}

// Line puts tile t in every cell of the straight line from a to b, ends
// included, so that a fast stroke leaves no gaps between pointer samples.
func (m *Map) Line(l int, a, b Point, t Tile) int {
	dx, dy := abs(b.X-a.X), -abs(b.Y-a.Y)
	sx, sy := sign(b.X-a.X), sign(b.Y-a.Y)
	n, e := 0, dx+dy
	for {
		n += m.Set(l, a, t)
		if a == b {
			return n
		}
		if e2 := 2 * e; e2 >= dy {
			e += dy
			a.X += sx
		}
		if e2 := 2 * e; e2 <= dx {
			e += dx
			a.Y += sy
		}
	}
}

// Rect puts tile t in every cell of the rectangle with corners a and b,
// both included.
func (m *Map) Rect(l int, a, b Point, t Tile) int {
	if l < 0 || l >= len(m.Layers) {
		return 0
	}
	x0, x1 := max(0, min(a.X, b.X)), min(m.Width-1, max(a.X, b.X))
	y0, y1 := max(0, min(a.Y, b.Y)), min(m.Height-1, max(a.Y, b.Y))
	n := 0
	for y := y0; y <= y1; y++ {
		row := m.Layers[l].cells[y*m.Width : (y+1)*m.Width]
		for x := x0; x <= x1; x++ {
			if row[x] != t {
				row[x] = t
				n++
			}
		}
	}
	return n
}

// Flood puts tile t in the cell at and in every cell joined to it along
// rows and columns that holds the same tile as it did. It fills a row's
// span at a time from an explicit stack, so its memory is bounded by the
// map and not by the call stack.
func (m *Map) Flood(l int, at Point, t Tile) int {
	if l < 0 || l >= len(m.Layers) || !m.Contains(at) {
		return 0
	}
	w, cells := m.Width, m.Layers[l].cells
	from := cells[at.Y*w+at.X]
	if from == t {
		return 0
	}
	n := 0
	stack := []Point{at}
	for len(stack) > 0 {
		p := stack[len(stack)-1]
		stack = stack[:len(stack)-1]
		row := cells[p.Y*w : (p.Y+1)*w]
		if row[p.X] != from {
			continue
		}
		x0, x1 := p.X, p.X
		for x0 > 0 && row[x0-1] == from {
			x0--
		}
		for x1 < w-1 && row[x1+1] == from {
			x1++
		}
		for x := x0; x <= x1; x++ {
			row[x] = t
		}
		n += x1 - x0 + 1
		// Push one seed per run of matching cells in the rows around.
		for _, y := range [2]int{p.Y - 1, p.Y + 1} {
			if y < 0 || y >= m.Height {
				continue
			}
			next, inside := cells[y*w:(y+1)*w], false
			for x := x0; x <= x1; x++ {
				match := next[x] == from
				if match && !inside {
					stack = append(stack, Point{x, y})
				}
				inside = match
			}
		}
	}
	return n
}

// Pick is the eyedropper: the tile in cell p of layer l, or when that is
// empty the tile of the topmost shown layer that has one there, with the
// layer it came from. It returns l and Empty where no layer has a tile.
func (m *Map) Pick(l int, p Point) (int, Tile) {
	if t := m.At(l, p); t != Empty {
		return l, t
	}
	for i := len(m.Layers) - 1; i >= 0; i-- {
		if t := m.At(i, p); t != Empty && !m.Layers[i].Hidden {
			return i, t
		}
	}
	return l, Empty
}

func abs(v int) int { return max(v, -v) }

func sign(v int) int {
	switch {
	case v > 0:
		return 1
	case v < 0:
		return -1
	}
	return 0
}
