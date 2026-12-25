package mixer

// Breadth-first search first minimizes hops, then closed doors among
// equal-length paths. Recompute only when the listener changes rooms or
// a door opens or shuts.
const rooms = 32

type graph struct {
	links  [rooms][rooms]uint8 // 0 absent, 1 open, 2 closed
	closed [rooms]uint8
}

func (g *graph) update(origin uint8) {
	var queue, depth [rooms]uint8
	for i := range depth {
		depth[i] = 255
		g.closed[i] = 2
	}
	queue[0] = origin
	depth[origin] = 0
	g.closed[origin] = 0
	for head, tail := 0, 1; head < tail; head++ {
		r := queue[head]
		for i, edge := range g.links[r] {
			if edge == 0 {
				continue
			}
			if depth[i] == 255 {
				queue[tail] = uint8(i)
				tail++
				depth[i] = depth[r] + 1
			}
			if depth[i] == depth[r]+1 {
				g.closed[i] = min(g.closed[i], g.closed[r]+edge-1)
			}
		}
	}
}
