package terrain

import (
	"math"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/trogonengine/core/contracts/gfx"
	"github.com/trogonengine/procedural"
	"github.com/trogonengine/worlds"
)

// The ground texture of a patch covers the patch and border texels on each
// side of it. What a texel shows follows from its place in the world only,
// and both the patch and the border are whole multiples of the texels of
// every level but the last, whose edge texel is centred on the patch's
// edge. So two neighbours filter the same colours along the edge they
// share, at every level, and no line shows there. Colours come from the
// vertices' texture coordinates alone, so they do not depend on the mesh's
// detail level.
const (
	texelsPerMetre = 4
	border         = 4 // texels: the metre of samples a patch has around it
	mipLevels      = 4 // at the last, the border is half a texel
)

func textureSize(patch int32) int32 { return patch*texelsPerMetre + 2*border }

// texcoord is the texture coordinate of a place in a patch, metres from its
// lowest corner.
func texcoord(metres float32, patch int32) float32 {
	return (metres*texelsPerMetre + border) / float32(textureSize(patch))
}

// groundTexture paints a patch: the colours of the four samples around
// each texel, blended, and darker or lighter in spots of a texel and of
// some two metres.
func (c *Config) groundTexture(p *worlds.Patch, cell procedural.Cell, size int32, seed uint64) *gfx.TextureData {
	n := textureSize(size)
	x0, z0 := cell.X*size*texelsPerMetre-border, cell.Z*size*texelsPerMetre-border
	lin := make([]mgl32.Vec3, n*n)
	// Texel centres lie between samples, at the same four places of every
	// metre.
	for j := range n {
		z, v := (z0+j)>>2, (float32((z0+j)&3)+0.5)/texelsPerMetre
		for i := range n {
			x, u := (x0+i)>>2, (float32((x0+i)&3)+0.5)/texelsPerMetre
			_, b00 := p.At(x, z)
			_, b10 := p.At(x+1, z)
			_, b01 := p.At(x, z+1)
			_, b11 := p.At(x+1, z+1)
			col := c.Colors[b00]
			if b00 != b10 || b00 != b01 || b00 != b11 {
				col = col.Mul((1 - u) * (1 - v)).Add(c.Colors[b10].Mul(u * (1 - v))).
					Add(c.Colors[b01].Mul((1 - u) * v)).Add(c.Colors[b11].Mul(u * v))
			}
			spot := spots(seed, x0+i, z0+j)
			lin[j*n+i] = col.Mul(1 + c.Variation*spot)
		}
	}
	t := &gfx.TextureData{Label: "terrain", Width: uint32(n), Height: uint32(n), Format: gfx.FormatRGBA8UnormSRGB}
	for w := n; ; w /= 2 {
		t.Mips = append(t.Mips, encode(lin[:w*w]))
		if len(t.Mips) == mipLevels {
			return t
		}
		h := w / 2
		for j := range h {
			for i := range h {
				a, b := lin[2*j*w+2*i:], lin[(2*j+1)*w+2*i:]
				lin[j*h+i] = a[0].Add(a[1]).Add(b[0]).Add(b[1]).Mul(0.25)
			}
		}
	}
}

// spots is the ground's variation at a texel of the world, from -1 to 1.
func spots(seed uint64, x, z int32) float32 {
	at := func(salt uint64, x, z int32) float32 {
		h := (seed+salt)*0x9E3779B97F4A7C15 ^ (uint64(uint32(x))|uint64(uint32(z))<<32)*0xD6E8FEB86659FD93
		h = (h ^ h>>30) * 0xBF58476D1CE4E5B9
		h = (h ^ h>>27) * 0x94D049BB133111EB
		return float32((h^h>>31)>>40)/(1<<23) - 1
	}
	const coarse = 8 // texels
	i, j := x>>3, z>>3
	u, v := (float32(x&7)+0.5)/coarse, (float32(z&7)+0.5)/coarse
	u, v = u*u*(3-2*u), v*v*(3-2*v)
	low := at(1, i, j)*(1-u) + at(1, i+1, j)*u
	high := at(1, i, j+1)*(1-u) + at(1, i+1, j+1)*u
	return 0.4*at(2, x, z) + 0.6*(low*(1-v)+high*v)
}

// srgb encodes linear values in steps of 1/4095.
var srgb = func() (t [4096]byte) {
	for i := range t {
		x := float64(i) / 4095
		if x <= 0.0031308 {
			x *= 12.92
		} else {
			x = 1.055*math.Pow(x, 1/2.4) - 0.055
		}
		t[i] = byte(x*255 + 0.5)
	}
	return t
}()

func encode(lin []mgl32.Vec3) []byte {
	out := make([]byte, 4*len(lin))
	for i, c := range lin {
		for k, x := range c {
			out[4*i+k] = srgb[int(min(max(x, 0), 1)*4095+0.5)]
		}
		out[4*i+3] = 255
	}
	return out
}
