package render

import (
	"cmp"
	"math"
	"slices"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
)

type tileSplat struct {
	index, x, y uint32
	depth       float32
}

type splatTiles struct {
	buffer   gfx.BufferID
	capacity int
	items    []tileSplat
	data     []byte
	size     uint32
}

func (b *splatTiles) free(r *Renderer) {
	r.Defer(b.buffer.Resource())
	*b = splatTiles{}
}

// Grow the grid spacing on highly overlapping clouds instead of
// allocating an unbounded number of tile records.
func (r *Renderer) splatTileLimit(id gfx.TextureID) (int, int) {
	stride := instanceStride
	if id != 0 {
		stride = 16
	}
	return stride, int(min(r.limits.MaxBufferSize, 64<<20)) / stride
}

func (r *Renderer) prepareSplatTiles(p *gfx.FramePacket) bool {
	if r.cfg.SplatTileSize == 0 || len(p.Billboards) == 0 || r.cfg.OrderIndependentTransparency {
		return false
	}
	id := p.Billboards[0].PackedCloud
	_, limit := r.splatTileLimit(id)
	if len(p.Billboards) > limit {
		return false
	}
	lit := false
	for i := range p.Billboards {
		q := &p.Billboards[i]
		lit = lit || q.GaussianMaterial != 0
		if q.PackedCloud != id || q.GaussianDepth <= 0 || q.Layer != 0 || q.Look != 0 || q.Emitter != 0 {
			return false
		}
	}
	key := r.sceneKey(particleKey(quadShader, lit, gfx.ParticleAlpha), false)
	if id != 0 {
		key = r.packedKey()
		key.Features |= 2
		key.VertexLayout = 1
	}
	group := r.looks.texture(r, &gfx.ParticleLook{Texture: id})
	r.quadOrder = r.quadOrder[:0]
	r.compactQuads = true
	for j := range p.Views {
		r.looks.soft[j] = true
		r.quadRuns = append(r.quadRuns, quadRun{key: key, view: j, look: group, size: uint32(len(p.Billboards)), tiled: true})
	}
	return true
}

type tileEllipsoid struct {
	center mgl32.Vec3
	axis   [3]mgl32.Vec3
	scale  mgl32.Vec3
}

func tileShape(f *gpuFrame, q *gfx.Billboard) tileEllipsoid {
	e := tileEllipsoid{center: f.View.Mul4x1(q.Position.Vec4(1)).Vec3(), scale: mgl32.Vec3{q.HalfSize[0], q.HalfSize[1], q.GaussianDepth}}
	for k, v := range [3]mgl32.Vec3{q.Right, q.Up, q.Right.Cross(q.Up)} {
		e.axis[k] = f.View.Mul4x1(v.Vec4(0)).Vec3()
	}
	return e
}

// Match the vertex shader's low-pass footprint and conservative
// perspective bound. Raster clipping to a tile happens in the shader.
func (e *tileEllipsoid) rect(f *gpuFrame, w, h int) (int, int, int, int) {
	clip := f.Proj.Mul4x1(e.center.Vec4(1))
	var ws mgl32.Vec3
	var axis [3]mgl32.Vec4
	for k := range 3 {
		axis[k] = f.Proj.Mul4x1(e.axis[k].Mul(e.scale[k]).Vec4(0))
		ws[k] = axis[k][3]
	}
	reach := 3 * ws.Len()
	if clip[3]+reach <= 0 {
		return 0, 0, 0, 0
	}
	if clip[3] <= reach+.00001 {
		return 0, 0, w, h
	}
	bounds := func(k, limit int, sign float32) (int, int) {
		half := float32(limit) * .5
		mid := clip[k] / clip[3]
		center := half * (1 + sign*mid)
		variance := float32(.3)
		for i := range 3 {
			r := (axis[i][k] - mid*ws[i]) * half / clip[3]
			variance += r * r
		}
		extent := 3*float32(math.Sqrt(float64(variance)))*clip[3]/(clip[3]-reach) + .01
		return int(max(0, min(float32(limit), center-extent))), int(math.Ceil(float64(max(0, min(float32(limit), center+extent)))))
	}
	a, c := bounds(0, w, 1)
	b, d := bounds(1, h, -1)
	return a, b, c, d
}

// Depth of the peak density on the ray through the tile centre.
func (e *tileEllipsoid) depth(inv mgl32.Mat4, x, y float32) float32 {
	near := inv.Mul4x1(mgl32.Vec4{x, y, 1, 1})
	mid := inv.Mul4x1(mgl32.Vec4{x, y, .5, 1})
	start := near.Vec3().Mul(1 / near[3])
	step := mid.Vec3().Mul(1 / mid[3]).Sub(start)
	delta := e.center.Sub(start)
	var ab, bb float32
	for i := range 3 {
		scale := max(e.scale[i], 1e-12)
		a, b := e.axis[i].Dot(delta)/scale, e.axis[i].Dot(step)/scale
		ab += a * b
		bb += b * b
	}
	return -start[2] - step[2]*ab/max(bb, 1e-30)
}

func (b *splatTiles) bin(r *Renderer, ctx *gfx.PassContext, size, limit int) bool {
	b.items = b.items[:0]
	w, h := int(ctx.Width), int(ctx.Height)
	c := cameraFrustum(r.frame.ViewProj, false)
	for i := range ctx.Packet.Billboards {
		q := &ctx.Packet.Billboards[i]
		if !c.contains(q.Position.Vec4(quadRadius(q, &r.frame.View))) {
			continue
		}
		e := tileShape(&r.frame, q)
		x0, y0, x1, y1 := e.rect(&r.frame, w, h)
		if x0 >= x1 || y0 >= y1 {
			continue
		}
		for y := y0 / size * size; y < y1; y += size {
			for x := x0 / size * size; x < x1; x += size {
				if len(b.items) >= limit {
					return false
				}
				sx := float32(x+min(x+size, w))/float32(w) - 1
				sy := 1 - float32(y+min(y+size, h))/float32(h)
				b.items = append(b.items, tileSplat{uint32(i), uint32(x), uint32(y), e.depth(r.frame.InvProj, sx, sy)})
			}
		}
	}
	slices.SortFunc(b.items, func(a, b tileSplat) int {
		return cmp.Or(cmp.Compare(a.y, b.y), cmp.Compare(a.x, b.x), cmp.Compare(b.depth, a.depth), cmp.Compare(a.index, b.index))
	})
	return true
}

func (b *splatTiles) build(r *Renderer, ctx *gfx.PassContext) error {
	p := ctx.Packet
	id := p.Billboards[0].PackedCloud
	stride, limit := r.splatTileLimit(id)
	size := int(min(r.cfg.SplatTileSize, max(ctx.Width, ctx.Height)))
	for !b.bin(r, ctx, size, limit) {
		size *= 2
	}
	b.size = uint32(size)
	n := len(b.items) * stride
	if n == 0 {
		return nil
	}
	b.data = slices.Grow(b.data[:0], n)[:n]
	eye := r.frame.CameraPos.Vec3()
	for i, item := range b.items {
		q := &p.Billboards[item.index]
		dst := b.data[stride*i:][:stride]
		tile := mgl32.Vec3{float32(item.x), float32(item.y), float32(size)}
		if id != 0 {
			putU32(dst, q.PackedIndex)
			putFloats(dst[4:], tile[:])
			continue
		}
		putBillboard(dst, q, mgl32.Vec4{0, tile[0], tile[1], tile[2]}, 0, 1<<29)
		if q.GaussianMaterial != 0 {
			putSplatMaterial(dst, p, q)
		} else if q.GaussianSH.Count > 0 {
			direction := q.Position.Sub(eye)
			if r.frame.Proj[15] != 0 {
				direction = r.frame.View.Row(2).Vec3().Mul(-1)
			}
			color := gaussianColor(q, p.GaussianSH, direction)
			putFloats(dst[20:], color[:])
		}
	}
	if b.capacity < n {
		capacity := min(stride*limit, n+n/2) &^ 3
		buffer, err := r.dev.CreateBuffer(&gfx.BufferDesc{Label: "splat.tiles", Size: uint64(capacity), Usage: gfx.BufferVertex | gfx.BufferCopyDst, Tag: gfx.MemInstance})
		if err != nil {
			return err
		}
		r.Defer(b.buffer.Resource())
		b.capacity, b.buffer = capacity, buffer
	}
	return r.dev.WriteBuffer(b.buffer, 0, b.data)
}
