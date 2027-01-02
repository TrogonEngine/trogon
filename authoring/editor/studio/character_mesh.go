package studio

import (
	"fmt"
	"image"
	"image/color"
	"math"
	"time"

	"github.com/trogonengine/trogon/authoring/editor/panels/character"
)

// Keep decoded parts, the bind-pose framing and raster storage across
// ticks. A new assembly replaces them, including after undo or a swap.
type characterMesh struct {
	assembly               *character.Assembly
	sources                []*meshSource
	center, extent, target vec
	portraitExtent         vec
	camera, lastCamera     meshCamera
	issue                  error
	panelErr               error
	img                    *image.RGBA
	depth                  []float32
	blend                  meshBlend
	lighting               *meshLighting
	lastLighting           meshLighting
	version                int
	aud                    *character.Audition
	cursor                 time.Duration
	targets                map[string]meshTarget // by slot, "" for the portrait
}

func (m *characterMesh) paint(root string, asm *character.Assembly, a *character.Audition, weights map[string]float64, p painter, r image.Rectangle) bool {
	panel := p.px(r)
	size := panel.Size()
	if m.panelErr = panelIssue(size); panel.Empty() || m.panelErr != nil {
		return false
	}
	if !m.prepare(root, asm) {
		return false
	}
	var cursor time.Duration
	if a != nil {
		cursor = a.Cursor()
	}
	lighting := m.lighting.settings()
	if m.img == nil || size != m.img.Rect.Size() || a != m.aud || cursor != m.cursor || lighting != m.lastLighting || m.camera != m.lastCamera {
		// Keep the decoded mesh after a frame-specific failure. A camera change,
		// resize or new pose can bring an overdrawn frame back within budget.
		m.issue = nil
		if m.img == nil || size != m.img.Rect.Size() {
			m.img = image.NewRGBA(image.Rectangle{Max: size})
			m.depth = make([]float32, size.X*size.Y)
		}
		if m.pose(a, weights, false) && m.draw() {
			m.version++
		}
		m.aud, m.cursor, m.lastLighting, m.lastCamera = a, cursor, lighting, m.camera
	}
	if m.issue != nil {
		return false
	}
	p.dst.image(panel, m.img, m.version)
	return true
}

// prepare reads the parts of asm unless they are loaded, and fits them.
func (m *characterMesh) prepare(root string, asm *character.Assembly) bool {
	if m.assembly != asm {
		*m = characterMesh{assembly: asm, lighting: m.lighting, camera: m.camera}
		src, err := readCharacterMesh(root, asm)
		if err != nil {
			m.issue = err
			return false
		}
		if len(src) == 0 {
			m.issue = fmt.Errorf("no worn mesh parts")
			return false
		}
		m.sources = src
		if !m.pose(nil, nil, true) {
			if m.issue == nil {
				m.issue = fmt.Errorf("%s: empty front bounds", src[0].parts[0].source)
			}
			m.sources = nil
		}
	}
	return len(m.sources) > 0
}

// poseNodes places the skeleton. With bind it stands in the bind pose.
func (m *characterMesh) poseNodes(a *character.Audition, bind bool) {
	for _, src := range m.sources {
		for _, i := range src.order {
			n := &src.nodes[i]
			n.world = n.bind
			if n.joint && !bind {
				if a != nil {
					n.world = a.JointTransform(n.name, n.bind)
				} else if m.assembly != nil {
					if offset, ok := m.assembly.Offsets[n.name]; ok {
						n.world = offset.Apply(n.bind)
					}
				}
			}
			if n.parent >= 0 {
				n.world = src.nodes[n.parent].world.Mul4(n.world)
			}
		}
	}
}

// Apply named local-space displacements first. For a skinned primitive
// the weighted joint matrices already produce world positions. Unskinned
// attachments use their mesh node's full chain instead.
func (m *characterMesh) pose(a *character.Audition, weights map[string]float64, fit bool) bool {
	lo, hi := vec{1e8, 1e8, 1e8}, vec{-1e8, -1e8, -1e8}
	m.poseNodes(a, fit)
	for _, src := range m.sources {
		for _, part := range src.parts {
			for j, bone := range part.skin {
				part.skin[j].matrix = src.nodes[bone.node].world.Mul4(bone.inverse)
			}
			for i, v := range part.base {
				part.posed[i] = v
			}
			for _, target := range part.targets {
				if w := float32(weights[target.name]); w != 0 {
					for i, d := range target.delta {
						part.posed[i] = part.posed[i].Add(vec(d).Mul(w))
					}
				}
			}
			for i, local := range part.posed {
				var v vec
				if len(part.skin) == 0 {
					v = src.nodes[part.node].world.Mul4x1(local.Vec4(1)).Vec3()
				} else {
					for j, w := range part.weights[i] {
						if w == 0 {
							continue
						}
						mat := part.skin[part.joints[i][j]].matrix
						v = v.Add(mat.Mul4x1(local.Vec4(1)).Vec3().Mul(w))
					}
				}
				for k, x := range v {
					if !(x >= -1e8 && x <= 1e8) {
						m.issue = fmt.Errorf("%s: vertex coordinate %g outside ±1e8", part.source, x)
						return false
					}
					if fit {
						lo[k], hi[k] = min(lo[k], x), max(hi[k], x)
					}
				}
				part.posed[i] = v
			}
		}
	}
	if fit {
		m.center, m.extent = lo.Add(hi).Mul(.5), hi.Sub(lo)
		_, m.portraitExtent = m.focusBounds("", true)
		m.fitTargets()
		if !m.canPortrait() && m.camera.portrait {
			m.camera = meshCamera{}
		}
		return m.extent[0] > 1e-6 && m.extent[1] > 1e-6
	}
	return true
}

func (m *characterMesh) draw() bool {
	size := m.img.Rect.Size()
	for i := range m.depth {
		m.depth[i] = -math.MaxFloat32
	}
	for y := range size.Y {
		f := float32(y) / float32(size.Y)
		bg := color.RGBA{R: uint8(42 - 15*f), G: uint8(46 - 16*f), B: uint8(50 - 17*f), A: 255}
		row := m.img.Pix[y*m.img.Stride:][:m.img.Stride]
		row[0], row[1], row[2], row[3] = bg.R, bg.G, bg.B, bg.A
		for n := 4; n < len(row); n *= 2 {
			copy(row[n:], row[:n])
		}
	}
	w, h := float32(size.X), float32(size.Y)
	m.target = m.pivot()
	projection := m.projection(w, h)
	// Bound overdraw as well as the number of triangles. A malformed
	// stacked mesh must not freeze the editor.
	budget := max(8000000, 32*size.X*size.Y)
	work := budget
	lamp := m.lighting.settings().light()
	// Complete opaque and cutout depth first, regardless of part order.
	transparent := false
	for _, src := range m.sources {
		for i := range src.parts {
			part := &src.parts[i]
			if part.hidden {
				continue
			}
			for i, v := range part.posed {
				v = projection.project(v)
				part.posed[i] = vec{w/2 + v[0], h/2 - v[1], v[2]}
			}
			if part.blend {
				transparent = true
				continue
			}
			if !m.drawPart(part, lamp, &work, budget) {
				return false
			}
		}
	}
	if transparent {
		// Cap sampling work even for maps whose texels are all clear.
		budget = min(work, 24000000)
		work = budget
		m.blend.reset(len(m.depth))
		for _, src := range m.sources {
			for i := range src.parts {
				part := &src.parts[i]
				if part.blend && !part.hidden && !m.drawPart(part, lamp, &work, budget) {
					return false
				}
			}
		}
		m.blend.resolve(m.img.Pix)
	}
	return true
}

func (m *characterMesh) drawPart(part *meshPart, lamp meshLight, work *int, budget int) bool {
	for i := 0; i < len(part.indices); i += 3 {
		idx := part.indices[i : i+3]
		a, b, c := part.posed[idx[0]], part.posed[idx[1]], part.posed[idx[2]]
		cost := m.triangle(a, b, c, part, idx, lamp)
		if cost < 0 {
			return false
		}
		if cost > *work {
			m.issue = fmt.Errorf("%s: %w", part.source, meshLimit("raster samples", budget-*work+cost, budget))
			return false
		}
		*work -= cost
	}
	return true
}

// Orthographic depth and lighting use the actual deformed triangle.
// Both windings are visible in this two-sided inspection view.
func (m *characterMesh) triangle(a, b, c vec, part *meshPart, idx []uint32, lamp meshLight) int {
	u, v := b.Sub(a), c.Sub(a)
	n := u.Cross(v)
	if !(n[2] > 1e-6 || n[2] < -1e-6) {
		return 0
	}
	size := m.img.Rect.Size()
	x0, y0 := int(max(0, min(a[0], b[0], c[0]))), int(max(0, min(a[1], b[1], c[1])))
	x1, y1 := int(min(float32(size.X-1), max(a[0], b[0], c[0]))), int(min(float32(size.Y-1), max(a[1], b[1], c[1])))
	if x0 > x1 || y0 > y1 {
		return 0
	}
	light := 1.0
	if !part.unlit {
		if n[2] < 0 {
			n = n.Mul(-1)
		}
		light = lamp.intensity(n.Normalize())
	}
	col := shade(part.color, light)
	inv := 1 / (u[0]*v[1] - u[1]*v[0])
	var uv meshUV
	if part.texture != nil {
		uv = part.texture.project(idx, u, v, inv)
	}
	for y := y0; y <= y1; y++ {
		dy := float32(y) + .5 - a[1]
		for x := x0; x <= x1; x++ {
			dx := float32(x) + .5 - a[0]
			s, t := (dx*v[1]-dy*v[0])*inv, (dy*u[0]-dx*u[1])*inv
			if part.blend {
				if s < -1e-5 || t < -1e-5 || s+t > 1.00001 || !meshCovers(a, b, c, x, y, inv < 0) {
					continue
				}
			} else if s < 0 || t < 0 || s+t > 1 {
				continue
			}
			z := a[2] + s*u[2] + t*v[2]
			i := y*size.X + x
			if z <= m.depth[i] {
				continue
			}
			alpha := part.alpha
			if part.texture != nil {
				rgb, sampledAlpha, visible := part.texture.sample(uv, s, t)
				alpha = sampledAlpha
				if !visible {
					continue
				}
				col = shade(rgb, light)
			}
			if part.blend {
				if alpha > 0 {
					if err := m.blend.add(i, z, col, alpha); err != nil {
						m.issue = fmt.Errorf("%s: %w", part.source, err)
						return -1
					}
				}
				continue
			}
			m.depth[i] = z
			pix := m.img.Pix[i*4:][:4]
			pix[0], pix[1], pix[2], pix[3] = col.R, col.G, col.B, 255
		}
	}
	return (x1 - x0 + 1) * (y1 - y0 + 1)
}
