package scene3d

import (
	"errors"

	"github.com/trogonengine/trogon/graphics/scene3d/internal/subdiv"
)

// A shared texture coordinate is continuous only where both endpoints
// match across an edge. Split face corners into connected charts before
// applying boundary rules. Different UV sets can have different seams.
func subdivisionChart(cage subdiv.Cage, a usdAttr, mode string, opt *subdiv.Options) (subdiv.Cage, []int, error) {
	var chart subdiv.Cage
	switch mode {
	case "":
		mode = "cornersPlus1"
	case "all", "none", "boundaries", "cornersOnly", "cornersPlus1", "cornersPlus2":
	default:
		return chart, nil, errors.New("invalid face-varying interpolation rule")
	}
	type pair struct{ point, row int }
	type side struct{ a, b int }
	var corners []pair
	var parent []int
	find := func(i int) int {
		for i != parent[i] {
			parent[i] = parent[parent[i]]
			i = parent[i]
		}
		return i
	}
	sides := make(map[subdiv.Edge]side)
	splits := make(map[int]int)
	for f, face := range cage.Faces {
		start := len(corners)
		for _, v := range face {
			row, err := a.at(v, len(corners), f)
			if err != nil {
				return chart, nil, err
			}
			parent = append(parent, len(corners))
			corners = append(corners, pair{v, row})
		}
		for i, v := range face {
			j := (i + 1) % len(face)
			edge := subdiv.Pair(v, face[j])
			current := side{start + i, start + j}
			if v != edge[0] {
				current.a, current.b = current.b, current.a
			}
			other, ok := sides[edge]
			if !ok {
				sides[edge] = current
				continue
			}
			if corners[current.a] == corners[other.a] && corners[current.b] == corners[other.b] {
				parent[find(current.a)] = find(other.a)
				parent[find(current.b)] = find(other.b)
			} else {
				splits[edge[0]]++
				splits[edge[1]]++
			}
		}
	}
	chart.Corners = map[int]float64{}
	chart.Creases = map[subdiv.Edge]float64{}
	mapping := make(map[int]int)
	values := map[int]int{}
	var rows, points []int
	uses := make(map[subdiv.Edge]int)
	valence := make(map[int]int)
	index := 0
	for _, face := range cage.Faces {
		ids := make([]int, len(face))
		for i, v := range face {
			group := find(index)
			id, ok := mapping[group]
			if !ok {
				id = len(rows)
				mapping[group] = id
				values[v]++
				rows = append(rows, corners[index].row)
				points = append(points, v)
			}
			valence[id]++
			index++
			ids[i] = id
		}
		chart.Faces = append(chart.Faces, ids)
		for i, v := range ids {
			j := (i + 1) % len(face)
			edge := subdiv.Pair(v, ids[j])
			uses[edge]++
			if sharp := cage.Creases[subdiv.Pair(face[i], face[j])]; sharp > 0 {
				chart.Creases[edge] = sharp
			}
		}
	}
	chart.Vertices = len(rows)
	corner := map[int]bool{}
	for id, n := range valence {
		if n == 1 {
			corner[points[id]] = true
		}
	}
	for id, v := range points {
		if sharp := cage.Corners[v]; sharp > 0 {
			chart.Corners[id] = sharp
		}
		if (mode == "cornersPlus1" || mode == "cornersPlus2") && values[v] >= 3 ||
			mode == "cornersPlus2" && (splits[v] == 1 || corner[v]) {
			chart.Corners[id] = 10
		}
	}
	if mode == "boundaries" {
		for e, n := range uses {
			if n == 1 {
				chart.Corners[e[0]] = 10
				chart.Corners[e[1]] = 10
			}
		}
	}
	if mode == "all" && opt.Scheme != "loop" {
		// Bilinear and Catmull-Clark have the same child topology.
		// Skip compiling smooth stencils for a fully linear channel.
		opt.Scheme = "bilinear"
	}
	if mode == "none" {
		opt.Boundary = "edgeOnly"
	} else {
		opt.Boundary = "edgeAndCorner"
	}
	return chart, rows, nil
}
