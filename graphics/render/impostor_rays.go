package render

import (
	"errors"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
)

// The raster grid has no area until its vertex shader positions it. Give
// the BLAS fixed cutouts through three perpendicular (or nearest available)
// views. Keep only those atlas cells in the ray tile and coverage buffers.
func (d *ImpostorData) rayProxy() (*gfx.MeshData, ImpostorTextures, error) {
	c := d.Config
	n, side := c.Size, c.Views
	if c.Layers < 1 || c.Layers > 4 || n < 16 || n > 512 || side < 2 || side > 16 || d.Radius <= 0 {
		return nil, ImpostorTextures{}, errors.New("render: invalid ray impostor dimensions")
	}
	cells := [3][2]int{{side - 1, 0}, {side - 1, side - 1}, {side / 2, side / 2}}
	width, height := len(cells)*n, c.Layers*n
	m := &gfx.MeshData{Label: "impostor.rays", Format: gfx.MeshPosNormalUVTangent}
	var maps ImpostorTextures
	type tile struct {
		src *gfx.TextureData
		dst **gfx.TextureData
	}
	copyMaps := []tile{{d.BaseColor, &maps.BaseColor}, {d.Orm, &maps.MetallicRoughness}, {d.Emissive, &maps.Emissive}}
	for _, src := range []*gfx.TextureData{d.BaseColor, d.Normal, d.Orm, d.Emissive} {
		if src != nil && (len(src.Mips) < 1 || int(src.Width) < n*side || int(src.Height) < n*side*c.Layers || uint64(len(src.Mips[0])) < 4*uint64(src.Width)*uint64(src.Height)) {
			return nil, ImpostorTextures{}, errors.New("render: incomplete ray impostor atlas")
		}
	}
	for _, a := range copyMaps {
		if a.src != nil {
			*a.dst = &gfx.TextureData{Label: a.src.Label + ".rays", Width: uint32(width), Height: uint32(height), Format: a.src.Format, Mips: [][]byte{make([]byte, width*height*4)}}
		}
	}
	for k, cell := range cells {
		dir := impostorDirection(cell[0], cell[1], side)
		right, up := impostorAxes(dir)
		for l := range c.Layers {
			var sum, weight float64
			for y := range n {
				srcX, srcY := n*cell[0], (l*side+cell[1])*n+y
				at := 4 * ((l*n+y)*width + k*n)
				for _, a := range copyMaps {
					if a.src == nil {
						continue
					}
					from := 4 * (srcY*int(a.src.Width) + srcX)
					copy((*a.dst).Mips[0][at:at+4*n], a.src.Mips[0][from:from+4*n])
				}
				for x := range n {
					alpha := float64(maps.BaseColor.Mips[0][at+x*4+3])
					z := d.Normal.Mips[0][4*(srcY*int(d.Normal.Width)+srcX+x)+3]
					weight += alpha
					sum += alpha * (2*float64(z)/255 - 1)
				}
			}
			if weight == 0 {
				continue
			}
			origin := d.Center.Add(dir.Mul(float32(sum/weight) * d.Radius))
			base := uint32(len(m.Vertices) / 12)
			for _, q := range [4]mgl32.Vec2{{0, 0}, {1, 0}, {1, 1}, {0, 1}} {
				x, y := 2*q[0]-1, 1-2*q[1]
				p := origin.Add(right.Mul(x * d.Radius)).Add(up.Mul(y * d.Radius))
				u, v := (float32(k)+q[0])/float32(len(cells)), (float32(l)+q[1])/float32(c.Layers)
				m.Vertices = append(m.Vertices, p[0], p[1], p[2], dir[0], dir[1], dir[2], u, v, right[0], right[1], right[2], -1)
			}
			m.Indices = append(m.Indices, base, base+2, base+1, base, base+3, base+2)
		}
	}
	if len(m.Indices) == 0 {
		return nil, ImpostorTextures{}, nil
	}
	return m, maps, nil
}
