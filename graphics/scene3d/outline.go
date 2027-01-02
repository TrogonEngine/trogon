package scene3d

import (
	"errors"
	"slices"
	"sort"
	"strings"

	ggtext "github.com/trogonengine/canvas/text"
	"github.com/trogonengine/trogon/presentation/text/shape"
)

// Extrude accepts a simple polygon in either winding order.
func Extrude(polygon []Vec2, depth float32) (*Geometry, error) {
	return ExtrudeContours([][]Vec2{polygon}, depth)
}

// ExtrudeContours fills nonintersecting closed outlines with the even-odd
// rule, including holes and nested islands. Do not repeat the closing point.
func ExtrudeContours(contours [][]Vec2, depth float32) (*Geometry, error) {
	g := new(Geometry)
	if err := g.outline(contours, depth, false); err != nil {
		return nil, err
	}
	return g, nil
}

type edge2 struct{ a, b Vec2 }

func (e edge2) at(y float32) float32 {
	if y == e.a[1] {
		return e.a[0]
	}
	if y == e.b[1] {
		return e.b[0]
	}
	return e.a[0] + (e.b[0]-e.a[0])*((y-e.a[1])/(e.b[1]-e.a[1]))
}

func (g *Geometry) outline(contours [][]Vec2, depth float32, glyph bool) error {
	bad := errors.New("scene3d: invalid extrusion outline or depth")
	if len(contours) == 0 || !finite(depth) || depth <= 0 {
		return bad
	}
	var ys []float32
	var edges []edge2
	for _, ring := range contours {
		if len(ring) < 3 || len(ring) > 8192-len(ys) {
			return bad
		}
		for i, a := range ring {
			b := ring[(i+1)%len(ring)]
			if a == b || !finite(a[0]) || !finite(a[1]) {
				return bad
			}
			ys = append(ys, a[1])
			edges = append(edges, edge2{a, b})
		}
	}
	if glyph {
		return g.glyphBands(edges, ys, depth)
	}
	slices.Sort(ys)
	ys = slices.Compact(ys)
	if len(ys) < 2 {
		return bad
	}
	// Within each horizontal band, successive pairs of edges bound filled
	// trapezoids. Their winding also tells us which way to orient the walls.
	var active []int
	forward := make([]bool, len(edges))
	var start int
	for _, ring := range contours {
		area := float64(0)
		for i := range ring {
			a, b := edges[start+i].a, edges[start+i].b
			area += float64(a[0])*float64(b[1]) - float64(a[1])*float64(b[0])
		}
		if area == 0 {
			return bad
		}
		layers := 0
		p := ring[0]
		for j, e := range edges {
			if j >= start && j < start+len(ring) {
				continue
			}
			if (e.a[1] > p[1]) != (e.b[1] > p[1]) && e.at(p[1]) > p[0] {
				layers++
			}
		}
		for i := range ring {
			forward[start+i] = (area > 0) == (layers%2 == 0)
		}
		start += len(ring)
	}
	for j, y := range ys[1:] {
		low := ys[j]
		active = active[:0]
		for k, e := range edges {
			if min(e.a[1], e.b[1]) <= low && max(e.a[1], e.b[1]) >= y {
				active = append(active, k)
			}
		}
		mid := low + (y-low)*.5
		sort.Slice(active, func(i, j int) bool { return edges[active[i]].at(mid) < edges[active[j]].at(mid) })
		if len(active)%2 != 0 || len(g.vertices)/stride+len(active)*6 > 2_000_000 {
			return bad
		}
		for i := 1; i < len(active); i++ {
			l, r := edges[active[i-1]], edges[active[i]]
			a, b, c, d := Vec2{l.at(low), low}, Vec2{r.at(low), low}, Vec2{r.at(y), y}, Vec2{l.at(y), y}
			if a[0] > b[0] || d[0] > c[0] || a == b && d == c {
				return bad
			}
			if i%2 == 1 {
				g.capTriangle(a, b, c, depth)
				g.capTriangle(a, c, d, depth)
			}
		}
	}
	for i, e := range edges {
		a, b := e.a, e.b
		if !forward[i] {
			a, b = b, a
		}
		g.outlineWall(a, b, depth)
	}
	return nil
}

// TextGeometry shapes each line of TrueType or OpenType text using the
// same fallback faces and bidirectional layout as the UI. Size is one em
// in world units. Baselines descend by 1.2 em, starting at Y=0.
func TextGeometry(data []byte, text string, size, depth float32) (*Geometry, error) {
	if !finite(size) || size <= 0 || !finite(depth) || depth <= 0 {
		return nil, errors.New("scene3d: invalid text size or depth")
	}
	var fonts shape.Fonts
	if err := fonts.Register("mesh", data); err != nil {
		return nil, err
	}
	shaper := shape.Shaper{Fonts: &fonts}
	g := new(Geometry)
	const em = 1024
	y := float32(0)
	for row := range strings.SplitSeq(strings.ReplaceAll(text, "\r\n", "\n"), "\n") {
		if row != "" {
			line := shaper.LayoutFont(row, em, shape.Font{Family: "mesh"})
			if err := g.extrudeLine(line, size/em, y, depth); err != nil {
				return nil, err
			}
		}
		y -= 1.2 * size
	}
	if len(g.indices) == 0 {
		return nil, errors.New("scene3d: no visible glyphs")
	}
	return g, nil
}

// TextLineGeometry extrudes a previously shaped line, including custom
// family, weight and script choices. Scale converts layout units to metres.
func TextLineGeometry(line *shape.Line, scale, depth float32) (*Geometry, error) {
	if line == nil || !finite(scale) || scale <= 0 || !finite(depth) || depth <= 0 {
		return nil, errors.New("scene3d: invalid shaped line, scale or depth")
	}
	g := new(Geometry)
	if err := g.extrudeLine(line, scale, 0, depth); err != nil {
		return nil, err
	}
	if len(g.indices) == 0 {
		return nil, errors.New("scene3d: no visible glyphs")
	}
	return g, nil
}

func (g *Geometry) extrudeLine(line *shape.Line, scale, baseline, depth float32) error {
	return line.WalkOutlines(func(x, y float64, segments []ggtext.OutlineSegment) error {
		var rings [][]Vec2
		var ring []Vec2
		flush := func() {
			ring = slices.Compact(ring)
			if len(ring) > 1 && ring[0] == ring[len(ring)-1] {
				ring = ring[:len(ring)-1]
			}
			if len(ring) > 2 {
				rings = append(rings, ring)
			}
			ring = nil
		}
		for _, seg := range segments {
			point := func(i int) Vec2 {
				v := seg.Points[i]
				return Vec2{(float32(x) + v.X) * scale, baseline - (float32(y)+v.Y)*scale}
			}
			switch seg.Op {
			case ggtext.OutlineOpMoveTo:
				flush()
				ring = append(ring, point(0))
			case ggtext.OutlineOpLineTo:
				ring = append(ring, point(0))
			case ggtext.OutlineOpQuadTo, ggtext.OutlineOpCubicTo:
				if len(ring) == 0 {
					return errors.New("scene3d: malformed glyph")
				}
				a, b, c := ring[len(ring)-1], point(0), point(1)
				for j := 1; j <= 8; j++ {
					t := float32(j) / 8
					u := 1 - t
					p := a.Mul(u * u).Add(b.Mul(2 * u * t)).Add(c.Mul(t * t))
					if seg.Op == ggtext.OutlineOpCubicTo {
						p = Bezier(a.Vec3(0), b.Vec3(0), c.Vec3(0), point(2).Vec3(0), t).Vec2()
					}
					ring = append(ring, p)
				}
			}
		}
		flush()
		if len(rings) > 0 {
			if err := g.outline(rings, depth, true); err != nil {
				return err
			}
		}
		return nil
	})
}

func (g *Geometry) capTriangle(a, b, c Vec2, depth float32) {
	if a == b || b == c || a == c {
		return
	}
	for _, s := range []float32{1, -1} {
		offset := uint32(len(g.vertices) / stride)
		for _, p := range []Vec2{a, b, c} {
			g.vertex(p.Vec3(s*depth*.5), Vec3{0, 0, s}, p, Vec3{1, 0, 0}, s)
		}
		if s > 0 {
			g.indices = append(g.indices, offset, offset+1, offset+2)
		} else {
			g.indices = append(g.indices, offset, offset+2, offset+1)
		}
	}
}

func (g *Geometry) outlineWall(a, b Vec2, depth float32) {
	if a == b {
		return
	}
	t := b.Sub(a).Vec3(0).Normalize()
	normal := Vec3{t[1], -t[0], 0}
	k := uint32(len(g.vertices) / stride)
	for j, p := range []Vec2{a, b, b, a} {
		uv := [4]Vec2{{0, 0}, {1, 0}, {1, 1}, {0, 1}}[j]
		g.vertex(p.Vec3((uv[1]-.5)*depth), normal, uv, t, 1)
	}
	g.quad(k, k+1, k+2, k+3)
}
