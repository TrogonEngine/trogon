package studio

import "image/color"

// Store only visible transparent fragments, using one-based indices so
// clear(head) starts a frame. The layer limit also bounds sorting work.
const (
	maxBlendFragments = 2 << 20
	maxBlendLayers    = 32
)

type meshBlend struct {
	head      []uint32
	counts    []uint8
	fragments []meshFragment
}

type meshFragment struct {
	z, alpha float32
	color    color.NRGBA
	next     uint32
}

func (b *meshBlend) reset(pixels int) {
	if cap(b.head) < pixels {
		b.head = make([]uint32, pixels)
		b.counts = make([]uint8, pixels)
	} else {
		b.head = b.head[:pixels]
		clear(b.head)
		b.counts = b.counts[:pixels]
		clear(b.counts)
	}
	b.fragments = b.fragments[:0]
}

func (b *meshBlend) add(i int, z float32, col color.NRGBA, alpha float32) error {
	// Check during insertion so the offending part is still known.
	if err := meshLimit("layers per pixel", int(b.counts[i])+1, maxBlendLayers); err != nil {
		return err
	}
	if err := meshLimit("visible fragments", len(b.fragments)+1, maxBlendFragments); err != nil {
		return err
	}
	b.counts[i]++
	b.fragments = append(b.fragments, meshFragment{z, alpha, col, b.head[i]})
	b.head[i] = uint32(len(b.fragments))
	return nil
}

// Sort per pixel so even intersecting triangles composite back to front.
// Lists start with the last fragment drawn. Insert before equal depths
// to preserve the authored order for coincident surfaces.
func (b *meshBlend) resolve(pix []byte) {
	var layers [maxBlendLayers]meshFragment
	for i, link := range b.head {
		if link == 0 {
			continue
		}
		count := 0
		for link != 0 {
			f := b.fragments[link-1]
			link = f.next
			j := count
			for j > 0 && layers[j-1].z >= f.z {
				layers[j] = layers[j-1]
				j--
			}
			layers[j] = f
			count++
		}
		dst := pix[4*i:][:3]
		r, g, blue := meshLinear[dst[0]], meshLinear[dst[1]], meshLinear[dst[2]]
		for _, f := range layers[:count] {
			r += f.alpha * (meshLinear[f.color.R] - r)
			g += f.alpha * (meshLinear[f.color.G] - g)
			blue += f.alpha * (meshLinear[f.color.B] - blue)
		}
		dst[0] = uint8(meshSRGB[int(r*4096+.5)])
		dst[1] = uint8(meshSRGB[int(g*4096+.5)])
		dst[2] = uint8(meshSRGB[int(blue*4096+.5)])
	}
}

// The top-left rule assigns a shared edge to just one triangle. Without
// this, the diagonal of a translucent quad gets composited twice.
func meshCovers(a, b, c vec, x, y int, reverse bool) bool {
	if reverse {
		b, c = c, b
	}
	edge := func(p, q vec) bool {
		dx, dy := float64(q[0])-float64(p[0]), float64(q[1])-float64(p[1])
		cross := dx*(float64(y)+.5-float64(p[1])) - dy*(float64(x)+.5-float64(p[0]))
		return cross > 0 || (cross == 0 && (dy < 0 || dy == 0 && dx > 0))
	}
	return edge(a, b) && edge(b, c) && edge(c, a)
}
