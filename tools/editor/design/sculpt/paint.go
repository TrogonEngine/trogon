package sculpt

import (
	"encoding/binary"
	"errors"
	"image"
	"image/color"
	"math"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/trogonengine/trogon/foundation/core/contracts/assets"
	"github.com/trogonengine/trogon/graphics/render/resources/virtualtexture"
)

func Model(src *assets.Mesh) (Mesh, error) {
	var m Mesh
	offset, ok := src.Layout.Offset(assets.AttrUV0)
	if !ok || src.VertexCount > 300000 || src.IndexCount() > 600000 || src.IndexCount()%3 != 0 {
		return m, errors.New("choose a triangulated model with UVs and at most 200,000 triangles")
	}
	for i := range src.VertexCount {
		m.Points = append(m.Points, src.Position(int(i)))
		b := src.Vertices[i*src.Layout.Stride()+offset:]
		m.UV = append(m.UV, [2]float32{math.Float32frombits(binary.LittleEndian.Uint32(b)), math.Float32frombits(binary.LittleEndian.Uint32(b[4:]))})
	}
	for i := 0; i < src.IndexCount(); i++ {
		m.Indices = append(m.Indices, src.Index(i))
	}
	return m, nil
}

type Stroke struct {
	UV               [2]float32
	Radius, Strength float32
	Erase            bool
}

// Apply stamps a soft disc in UV0. Each stroke records the brush settings
// so rebuilding after undo and reopening gives exactly the same bitmap.
func (s Stroke) Apply(mask *image.Gray) {
	w, h := float32(mask.Rect.Dx()), float32(mask.Rect.Dy())
	x, y, r := s.UV[0]*w, s.UV[1]*h, s.Radius*w
	if !(r > 0 && r <= w && s.Strength >= 0 && s.Strength <= 1 && x >= 0 && x <= w && y >= 0 && y <= h) {
		return
	}
	target := float32(255)
	if s.Erase {
		target = 0
	}
	for j := max(0, int(y-r)); j <= min(mask.Rect.Max.Y-1, int(y+r)); j++ {
		for i := max(0, int(x-r)); i <= min(mask.Rect.Max.X-1, int(x+r)); i++ {
			dx, dy := (float32(i)+.5-x)/r, (float32(j)+.5-y)/r
			alpha := min(1, max(0, (1-dx*dx-dy*dy)*2)) * s.Strength
			a := float32(mask.GrayAt(i, j).Y)
			mask.SetGray(i, j, color.Gray{Y: uint8(a + (target-a)*alpha + .5)})
		}
	}
}

type Hit struct {
	triangle int
	UV       [2]float32
	Position mgl32.Vec3
	Light    float32
	Covered  bool
}

type Preview struct {
	Width, Height int
	Pixels        []Hit
}

// View is an orthographic depth and UV buffer, shared by shading and picking.
func (m Mesh) View(width, height int, angle float32) Preview {
	out := Preview{width, height, make([]Hit, width*height)}
	if len(m.Points) == 0 {
		return out
	}
	lo, hi := m.Points[0], m.Points[0]
	for _, p := range m.Points {
		for k := range p {
			lo[k] = min(lo[k], p[k])
			hi[k] = max(hi[k], p[k])
		}
	}
	center := lo.Add(hi).Mul(.5)
	rot := mgl32.Rotate3DX(.32).Mul3(mgl32.Rotate3DY(angle))
	var dx, dy float32
	for _, p := range m.Points {
		v := rot.Mul3x1(p.Sub(center))
		dx = max(dx, v[0], -v[0])
		dy = max(dy, v[1], -v[1])
	}
	scale := .46 * min(float32(width)/max(.00001, dx), float32(height)/max(.00001, dy))
	depth := make([]float32, len(out.Pixels))
	light := mgl32.Vec3{-.4, .8, .45}.Normalize()
	for j := 0; j < len(m.Indices); j += 3 {
		f := m.Indices[j : j+3]
		var xy [3][2]float32
		var vs [3]mgl32.Vec3
		for k, i := range f {
			vs[k] = rot.Mul3x1(m.Points[i].Sub(center))
			xy[k] = [2]float32{float32(width)/2 + vs[k][0]*scale, float32(height)/2 - vs[k][1]*scale}
		}
		normal := vs[1].Sub(vs[0]).Cross(vs[2].Sub(vs[0]))
		if normal.Len() == 0 {
			continue
		}
		intensity := .5 + .5*normal.Normalize().Dot(light)
		virtualtexture.Rasterize(image.Rect(0, 0, width, height), xy, func(x, y int, w [3]float32) {
			idx := x + y*width
			z := w[0]*vs[0][2] + w[1]*vs[1][2] + w[2]*vs[2][2]
			if out.Pixels[idx].Covered && z < depth[idx] {
				return
			}
			h := Hit{Covered: true, Light: intensity, triangle: j / 3}
			for k, i := range f {
				h.Position = h.Position.Add(m.Points[i].Mul(w[k]))
				for a := range h.UV {
					h.UV[a] += m.UV[i][a] * w[k]
				}
			}
			out.Pixels[idx] = h
			depth[idx] = z
		})
	}
	return out
}

func (p Preview) Image(mask *image.Gray, boundary float32) *image.RGBA {
	img := image.NewRGBA(image.Rect(0, 0, p.Width, p.Height))
	for i, h := range p.Pixels {
		if !h.Covered {
			continue
		}
		v := byte(65 + 65*h.Light)
		if h.Light >= boundary {
			v += 75
		}
		c := color.RGBA{R: v - 25, G: v, B: v + 17, A: 255}
		if mask != nil {
			s := mask.Rect.Dx()
			a := float32(mask.GrayAt(min(s-1, int(h.UV[0]*float32(s))), min(s-1, int(h.UV[1]*float32(s)))).Y) / 255
			c.R += uint8(float32(255-c.R) * a)
			c.B -= uint8(float32(c.B) * a)
		}
		img.SetRGBA(i%p.Width, i/p.Width, c)
	}
	return img
}
